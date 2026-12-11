-- +goose Up
-- Bump the prior tenant's scoring generation before deleting its public snapshot.
-- Deleting first let a scoring job holding the scoring_state row commit a public
-- snapshot for the old generation after the delete, which kept a transferred
-- repository on the prior tenant's public board.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_release_transferred_repositories(target_installation bigint, repo_ids bigint[])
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

    WITH removed AS (
        DELETE FROM public.repositories r
        WHERE r.github_id = ANY(repo_ids) AND r.installation_id <> target_installation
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

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_release_transferred_repositories(target_installation bigint, repo_ids bigint[])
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

    WITH removed AS (
        DELETE FROM public.repositories r
        WHERE r.github_id = ANY(repo_ids) AND r.installation_id <> target_installation
        RETURNING r.installation_id, r.private, r.deleted_at
    )
    SELECT COALESCE(array_agg(DISTINCT installation_id), '{}'::bigint[]),
           COALESCE(array_agg(DISTINCT installation_id) FILTER (WHERE NOT private AND deleted_at IS NULL), '{}'::bigint[])
    INTO affected, public_affected
    FROM removed;

    IF cardinality(public_affected) > 0 THEN
        DELETE FROM public.score_snapshots
        WHERE installation_id = ANY(public_affected) AND query_key = 'public';
    END IF;
    IF cardinality(affected) > 0 THEN
        UPDATE public.scoring_state
        SET generation = generation + 1
        WHERE installation_id = ANY(affected) AND generation > 0;
    END IF;
    RETURN affected;
END;
$function$;
-- +goose StatementEnd
