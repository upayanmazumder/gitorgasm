-- +goose Up
-- Anonymous read of public repositories. The api role binds one installation id
-- per read-only transaction (app.public_installation_id); these permissive
-- policies OR with tenant_scope, never authorize writes (WITH CHECK false), and
-- are only honored for gitorgasm_api. See ADR 0017.
-- +goose StatementBegin
CREATE FUNCTION public.app_public_installation_allowed(wanted bigint) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
    SELECT session_user = 'gitorgasm_api' AND wanted > 0
        AND wanted = NULLIF(current_setting('app.public_installation_id', true), '')::bigint
        AND EXISTS (SELECT FROM public.installations i
                    WHERE i.github_id = wanted AND i.deleted_at IS NULL AND i.suspended_at IS NULL)
$function$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.app_public_installation_allowed(bigint) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.app_public_installation_allowed(bigint) TO gitorgasm_api, gitorgasm_worker;

CREATE POLICY public_read ON repositories FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (NOT private AND deleted_at IS NULL AND public.app_public_installation_allowed(installation_id))
    WITH CHECK (false);
CREATE POLICY public_read ON contribution_events FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (public.app_public_installation_allowed(installation_id)
        AND EXISTS (SELECT FROM public.repositories r
                    WHERE r.github_id = contribution_events.repository_id
                      AND r.installation_id = contribution_events.installation_id
                      AND NOT r.private AND r.deleted_at IS NULL))
    WITH CHECK (false);
CREATE POLICY public_read ON score_snapshots FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (query_key = 'public' AND public.app_public_installation_allowed(installation_id))
    WITH CHECK (false);
CREATE POLICY public_read ON scoring_state FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (public.app_public_installation_allowed(installation_id))
    WITH CHECK (false);
CREATE POLICY public_read ON installations FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (public.app_public_installation_allowed(github_id))
    WITH CHECK (false);
CREATE POLICY public_read ON accounts FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (EXISTS (SELECT FROM public.installations i
                   WHERE i.account_id = accounts.github_id
                     AND public.app_public_installation_allowed(i.github_id)))
    WITH CHECK (false);

CREATE TABLE public_reports (
    login_key text PRIMARY KEY CHECK (login_key = lower(login_key) AND length(login_key) BETWEEN 1 AND 39),
    login text NOT NULL,
    account_id bigint,
    status text NOT NULL CHECK (status IN ('queued','collecting','ready','failed')),
    error_code text,
    requested_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    data_as_of timestamptz,
    period_start timestamptz,
    period_end timestamptz,
    overview jsonb,
    repositories jsonb,
    scoreboards jsonb
);
ALTER TABLE public_reports ENABLE ROW LEVEL SECURITY;
CREATE POLICY public_report_scope ON public_reports TO gitorgasm_api, gitorgasm_worker
    USING (true) WITH CHECK (true);

-- +goose Down
DROP POLICY public_report_scope ON public_reports;
DROP TABLE public_reports;
DROP POLICY public_read ON accounts;
DROP POLICY public_read ON installations;
DROP POLICY public_read ON scoring_state;
DROP POLICY public_read ON score_snapshots;
DROP POLICY public_read ON contribution_events;
DROP POLICY public_read ON repositories;
DROP FUNCTION public.app_public_installation_allowed(bigint);
