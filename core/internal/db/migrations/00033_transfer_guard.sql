-- +goose Up
-- Lists which of the given repositories another installation holds, so a sync can ask GitHub before it releases one.
-- same_account marks a holder of the live target's own account, such as an earlier installation of it, which needs no question.
-- +goose StatementBegin
CREATE FUNCTION public.app_transferred_repository_holders(target_installation bigint, repo_ids bigint[])
RETURNS TABLE (repository_id bigint, holder_installation bigint, same_account boolean)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
BEGIN
    IF target_installation IS NULL OR target_installation <= 0 OR coalesce(cardinality(repo_ids), 0) = 0 THEN
        RETURN;
    END IF;
    IF (
        (session_user = 'gitorgasm_worker'
         AND target_installation = NULLIF(current_setting('app.installation_id', true), '')::bigint)
        OR pg_has_role(session_user, (SELECT c.relowner FROM pg_catalog.pg_class c WHERE c.oid = 'public.repositories'::regclass), 'MEMBER')
    ) IS NOT TRUE THEN
        RAISE EXCEPTION 'permission denied for repository transfer' USING ERRCODE = '42501';
    END IF;
    -- A deleted holder keeps its account_id; a missing holder row or a deleted target counts as another account.
    RETURN QUERY
        SELECT r.github_id, r.installation_id, COALESCE(h.account_id = t.account_id AND t.deleted_at IS NULL, false)
        FROM public.repositories r
        LEFT JOIN public.installations h ON h.github_id = r.installation_id
        LEFT JOIN public.installations t ON t.github_id = target_installation
        WHERE r.github_id = ANY(repo_ids) AND r.installation_id <> target_installation
        ORDER BY r.github_id;
END;
$function$;
-- +goose StatementEnd

-- Releases each confirmed repository only while the installation the sync asked about still holds it.
-- +goose StatementBegin
CREATE FUNCTION public.app_release_confirmed_transfers(target_installation bigint, repo_ids bigint[], holder_installations bigint[])
RETURNS bigint[]
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
DECLARE
    affected bigint[];
    public_affected bigint[];
BEGIN
    IF target_installation IS NULL OR target_installation <= 0 OR coalesce(cardinality(repo_ids), 0) = 0 THEN
        RETURN '{}'::bigint[];
    END IF;
    IF (
        (session_user = 'gitorgasm_worker'
         AND target_installation = NULLIF(current_setting('app.installation_id', true), '')::bigint)
        OR pg_has_role(session_user, (SELECT c.relowner FROM pg_catalog.pg_class c WHERE c.oid = 'public.repositories'::regclass), 'MEMBER')
    ) IS NOT TRUE THEN
        RAISE EXCEPTION 'permission denied for repository transfer' USING ERRCODE = '42501';
    END IF;
    IF cardinality(repo_ids) IS DISTINCT FROM cardinality(holder_installations) THEN
        RAISE EXCEPTION 'each released repository needs its holder' USING ERRCODE = '22023';
    END IF;

    -- DELETE rechecks installation_id on the locked row, so a row that changed holder meanwhile stays.
    WITH wanted AS (
        SELECT DISTINCT t.id, t.holder
        FROM unnest(repo_ids, holder_installations) AS t(id, holder)
        WHERE t.id IS NOT NULL AND t.holder IS NOT NULL AND t.holder <> target_installation
    ), removed AS (
        DELETE FROM public.repositories r
        USING wanted w
        WHERE r.github_id = w.id AND r.installation_id = w.holder
        RETURNING r.installation_id, r.private, r.deleted_at
    )
    SELECT COALESCE(array_agg(DISTINCT installation_id), '{}'::bigint[]),
           COALESCE(array_agg(DISTINCT installation_id) FILTER (WHERE NOT private AND deleted_at IS NULL), '{}'::bigint[])
    INTO affected, public_affected
    FROM removed;

    IF cardinality(affected) > 0 THEN
        -- Take the row a scoring job locks before it publishes, so that job either
        -- committed its snapshot before the delete below or fails its generation check.
        PERFORM 1 FROM public.scoring_state
        WHERE installation_id = ANY(affected) FOR UPDATE;
        UPDATE public.scoring_state
        SET generation = generation + 1
        WHERE installation_id = ANY(affected) AND generation > 0;
    END IF;
    IF cardinality(public_affected) > 0 THEN
        DELETE FROM public.score_snapshots
        WHERE installation_id = ANY(public_affected) AND query_key = 'public';
    END IF;
    RETURN affected;
END;
$function$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.app_transferred_repository_holders(bigint, bigint[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.app_transferred_repository_holders(bigint, bigint[]) TO gitorgasm_worker;
REVOKE ALL ON FUNCTION public.app_release_confirmed_transfers(bigint, bigint[], bigint[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.app_release_confirmed_transfers(bigint, bigint[], bigint[]) TO gitorgasm_worker;

-- +goose Down
DROP FUNCTION public.app_release_confirmed_transfers(bigint, bigint[], bigint[]);
DROP FUNCTION public.app_transferred_repository_holders(bigint, bigint[]);
