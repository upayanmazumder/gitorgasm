-- +goose Up
-- Runtime logins are provisioned before migration; the migration owner remains
-- outside RLS for schema administration and the narrow SECURITY DEFINER lookups.
-- River tables are created after app migrations on fresh databases.
SET LOCAL check_function_bodies = false;
-- +goose StatementBegin
CREATE FUNCTION public.app_installation_allowed(wanted bigint) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
    SELECT (
        session_user = 'gitorgasm_worker'
        AND wanted = NULLIF(current_setting('app.installation_id', true), '')::bigint
        AND wanted > 0
    ) OR (
        session_user = 'gitorgasm_api'
        AND (NULLIF(current_setting('app.installation_id', true), '') IS NULL
             OR wanted = NULLIF(current_setting('app.installation_id', true), '')::bigint)
        AND EXISTS (
            SELECT FROM public.user_installations ui
            JOIN public.installations i ON i.github_id = ui.installation_id
            WHERE ui.user_id = NULLIF(current_setting('app.user_id', true), '')::bigint
              AND ui.installation_id = wanted AND i.deleted_at IS NULL
        )
    )
$function$;
-- +goose StatementEnd

-- The uncorrelated policy SELECT evaluates this once per statement, not once per
-- contribution event. Prepared statements re-evaluate transaction-local settings.
-- +goose StatementBegin
CREATE FUNCTION public.app_tenant_allowed() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
    SELECT COALESCE(NULLIF(current_setting('app.installation_id', true), '')::bigint > 0, false)
       AND public.app_installation_allowed(NULLIF(current_setting('app.installation_id', true), '')::bigint)
$function$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION public.app_account_allowed(wanted bigint) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
    SELECT EXISTS (
        SELECT FROM public.installations i
        WHERE i.account_id = wanted AND (
            (session_user = 'gitorgasm_worker'
             AND i.github_id = NULLIF(current_setting('app.installation_id', true), '')::bigint)
            OR (session_user = 'gitorgasm_api' AND i.deleted_at IS NULL
                AND (NULLIF(current_setting('app.installation_id', true), '') IS NULL
                     OR i.github_id = NULLIF(current_setting('app.installation_id', true), '')::bigint)
                AND EXISTS (
                    SELECT FROM public.user_installations ui
                    WHERE ui.installation_id = i.github_id
                      AND ui.user_id = NULLIF(current_setting('app.user_id', true), '')::bigint
                ))
        )
    )
$function$;
-- +goose StatementEnd

-- Receipt RLS intentionally hides other actors and installations. Capacity must
-- nevertheless count those live jobs, under the submitter's existing advisory
-- locks. Return only a boolean, validate the bound actor/tenant and newly inserted
-- receipt, and never expose arbitrary operation rows through this exception.
-- +goose StatementBegin
CREATE FUNCTION public.app_administration_has_capacity(actor bigint, installation bigint, self text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
    SELECT COALESCE(
        actor = NULLIF(current_setting('app.user_id', true), '')::bigint
        AND installation = NULLIF(current_setting('app.installation_id', true), '')::bigint
        AND EXISTS (SELECT FROM public.user_installations ui
                    WHERE ui.user_id = actor AND ui.installation_id = installation)
        AND EXISTS (SELECT FROM public.administration_operations own
                    WHERE own.id = self AND own.actor_user_id = actor
                      AND own.installation_id = installation)
        AND (
            SELECT count(*) FILTER (WHERE o.actor_user_id = actor) < 3
               AND count(*) FILTER (WHERE o.installation_id = installation) < 5
            FROM public.administration_operations o
            LEFT JOIN public.river_job j ON j.id = o.river_job_id
            WHERE o.id <> self AND o.status IN ('queued', 'planning', 'running')
              AND (o.actor_user_id = actor OR o.installation_id = installation)
              AND j.id IS NOT NULL
              AND j.state NOT IN ('cancelled', 'completed', 'discarded')
              AND NOT (j.state = 'running' AND
                  COALESCE(j.attempted_at, o.started_at, o.created_at) < now() - interval '30 minutes')
        ), false)
$function$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.app_installation_allowed(bigint), public.app_tenant_allowed(),
    public.app_account_allowed(bigint), public.app_administration_has_capacity(bigint,bigint,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.app_installation_allowed(bigint), public.app_tenant_allowed(),
    public.app_account_allowed(bigint), public.app_administration_has_capacity(bigint,bigint,text)
    TO gitorgasm_api, gitorgasm_worker;

-- Fresh application migrations precede River. Defer the SQL-function body check
-- above until first use, when River exists; upgrades also add durable tenant IDs
-- to retained administration jobs without changing their replay policy.
SET LOCAL check_function_bodies = true;
-- +goose StatementBegin
DO $jobs$
BEGIN
    IF to_regclass('public.river_job') IS NOT NULL THEN
        UPDATE public.river_job j
        SET args = j.args || jsonb_build_object('installation_id', o.installation_id)
        FROM public.administration_operations o
        WHERE j.kind = 'administer_organization' AND j.args->>'operation_id' = o.id
          AND NOT (j.args ? 'installation_id');
    END IF;
END
$jobs$;
-- +goose StatementEnd

-- Identity is user-scoped even when a worker is acting for a durable actor.
ALTER TABLE users ENABLE ROW LEVEL SECURITY;
CREATE POLICY user_scope ON users TO gitorgasm_api, gitorgasm_worker
    USING (id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint))
    WITH CHECK (id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint));
ALTER TABLE sessions ENABLE ROW LEVEL SECURITY;
CREATE POLICY user_scope ON sessions TO gitorgasm_api, gitorgasm_worker
    USING (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint))
    WITH CHECK (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint));
ALTER TABLE user_installations ENABLE ROW LEVEL SECURITY;
CREATE POLICY user_scope ON user_installations TO gitorgasm_api, gitorgasm_worker
    USING (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint))
    WITH CHECK (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint));

ALTER TABLE installations ENABLE ROW LEVEL SECURITY;
CREATE POLICY installation_scope ON installations TO gitorgasm_api, gitorgasm_worker
    USING (public.app_installation_allowed(github_id))
    WITH CHECK (public.app_installation_allowed(github_id));
ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;
CREATE POLICY account_scope ON accounts TO gitorgasm_api, gitorgasm_worker
    USING (public.app_account_allowed(github_id))
    WITH CHECK (public.app_account_allowed(github_id));

-- +goose StatementBegin
DO $policies$
DECLARE
    relation text;
    predicate constant text := 'installation_id = (SELECT NULLIF(current_setting(''app.installation_id'', true), '''')::bigint) AND (SELECT public.app_tenant_allowed())';
BEGIN
    FOREACH relation IN ARRAY ARRAY[
        'repositories', 'sync_state', 'contribution_runs', 'scoring_state',
        'scoring_presets', 'score_snapshots', 'contribution_dirty_sources',
        'contribution_commit_details', 'teams', 'organization_members',
        'team_memberships', 'team_repositories', 'organization_invitations',
        'people_sync_state', 'people_sync_runs', 'contribution_daily_rollups'
    ] LOOP
        EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', relation);
        EXECUTE format('CREATE POLICY tenant_scope ON public.%I TO gitorgasm_api, gitorgasm_worker USING (%s) WITH CHECK (%s)', relation, predicate, predicate);
    END LOOP;
END
$policies$;
-- +goose StatementEnd

-- Version-4 event/staging FKs identify two parents independently. Check both;
-- a visible run/installation must never authorize a foreign repository ID.
ALTER TABLE contribution_events ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON contribution_events TO gitorgasm_api, gitorgasm_worker
    USING (installation_id = (SELECT NULLIF(current_setting('app.installation_id', true), '')::bigint)
        AND (SELECT public.app_tenant_allowed())
        AND EXISTS (SELECT FROM public.repositories r WHERE r.github_id = contribution_events.repository_id
                    AND r.installation_id = contribution_events.installation_id))
    WITH CHECK (installation_id = (SELECT NULLIF(current_setting('app.installation_id', true), '')::bigint)
        AND (SELECT public.app_tenant_allowed())
        AND EXISTS (SELECT FROM public.repositories r WHERE r.github_id = contribution_events.repository_id
                    AND r.installation_id = contribution_events.installation_id));

ALTER TABLE contribution_run_repositories ENABLE ROW LEVEL SECURITY;
CREATE POLICY parent_scope ON contribution_run_repositories TO gitorgasm_api, gitorgasm_worker
    USING (EXISTS (SELECT FROM public.contribution_runs r WHERE r.id = contribution_run_repositories.run_id)
       AND EXISTS (SELECT FROM public.repositories r WHERE r.github_id = contribution_run_repositories.repository_id))
    WITH CHECK (EXISTS (SELECT FROM public.contribution_runs r WHERE r.id = contribution_run_repositories.run_id)
       AND EXISTS (SELECT FROM public.repositories r WHERE r.github_id = contribution_run_repositories.repository_id));
ALTER TABLE staged_contributions ENABLE ROW LEVEL SECURITY;
CREATE POLICY parent_scope ON staged_contributions TO gitorgasm_api, gitorgasm_worker
    USING (EXISTS (SELECT FROM public.contribution_runs r WHERE r.id = staged_contributions.run_id)
       AND EXISTS (SELECT FROM public.repositories r WHERE r.github_id = staged_contributions.repository_id))
    WITH CHECK (EXISTS (SELECT FROM public.contribution_runs r WHERE r.id = staged_contributions.run_id)
       AND EXISTS (SELECT FROM public.repositories r WHERE r.github_id = staged_contributions.repository_id));
ALTER TABLE repository_ingest_state ENABLE ROW LEVEL SECURITY;
CREATE POLICY parent_scope ON repository_ingest_state TO gitorgasm_api, gitorgasm_worker
    USING (EXISTS (SELECT FROM public.repositories r WHERE r.github_id = repository_ingest_state.repository_id))
    WITH CHECK (EXISTS (SELECT FROM public.repositories r WHERE r.github_id = repository_ingest_state.repository_id));
ALTER TABLE people_sync_pages ENABLE ROW LEVEL SECURITY;
CREATE POLICY parent_scope ON people_sync_pages TO gitorgasm_api, gitorgasm_worker
    USING (EXISTS (SELECT FROM public.people_sync_runs r WHERE r.id = people_sync_pages.run_id))
    WITH CHECK (EXISTS (SELECT FROM public.people_sync_runs r WHERE r.id = people_sync_pages.run_id));

ALTER TABLE administration_operations ENABLE ROW LEVEL SECURITY;
CREATE POLICY actor_tenant_scope ON administration_operations TO gitorgasm_api, gitorgasm_worker
    USING (installation_id = (SELECT NULLIF(current_setting('app.installation_id', true), '')::bigint)
        AND (SELECT public.app_tenant_allowed())
        AND (session_user = 'gitorgasm_worker'
             OR actor_user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint)))
    WITH CHECK (installation_id = (SELECT NULLIF(current_setting('app.installation_id', true), '')::bigint)
        AND (SELECT public.app_tenant_allowed())
        AND (session_user = 'gitorgasm_worker'
             OR actor_user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint))
        AND EXISTS (SELECT FROM public.installations i WHERE i.github_id = administration_operations.installation_id
                    AND i.account_id = administration_operations.account_id));
ALTER TABLE administration_targets ENABLE ROW LEVEL SECURITY;
CREATE POLICY parent_scope ON administration_targets TO gitorgasm_api, gitorgasm_worker
    USING (EXISTS (SELECT FROM public.administration_operations o WHERE o.id = administration_targets.operation_id))
    WITH CHECK (EXISTS (SELECT FROM public.administration_operations o WHERE o.id = administration_targets.operation_id));

ALTER TABLE audit_events ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON audit_events TO gitorgasm_api, gitorgasm_worker
    USING (installation_id = (SELECT NULLIF(current_setting('app.installation_id', true), '')::bigint)
        AND (SELECT public.app_tenant_allowed()))
    WITH CHECK (installation_id = (SELECT NULLIF(current_setting('app.installation_id', true), '')::bigint)
        AND (SELECT public.app_tenant_allowed())
        AND (session_user = 'gitorgasm_worker'
             OR actor_user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint)));

-- Raw inbox rows have no runtime policy: only narrow system-store operations
-- may discover, insert or purge them, including global revocation deliveries.
ALTER TABLE webhook_deliveries ENABLE ROW LEVEL SECURITY;

-- +goose Down
-- +goose StatementBegin
DO $policies$
DECLARE
    entry record;
    relation text;
BEGIN
    FOR entry IN SELECT c.relname, p.polname FROM pg_catalog.pg_policy p
        JOIN pg_catalog.pg_class c ON c.oid = p.polrelid
        WHERE c.relnamespace = 'public'::regnamespace
          AND p.polname IN ('user_scope', 'installation_scope', 'account_scope', 'tenant_scope', 'parent_scope', 'actor_tenant_scope')
    LOOP
        EXECUTE format('DROP POLICY %I ON public.%I', entry.polname, entry.relname);
    END LOOP;
    FOREACH relation IN ARRAY ARRAY[
        'users', 'sessions', 'user_installations', 'installations', 'accounts',
        'repositories', 'sync_state', 'contribution_runs', 'scoring_state', 'scoring_presets',
        'score_snapshots', 'contribution_dirty_sources', 'contribution_commit_details', 'teams',
        'organization_members', 'team_memberships', 'team_repositories', 'organization_invitations',
        'people_sync_state', 'people_sync_runs', 'contribution_daily_rollups', 'contribution_events',
        'contribution_run_repositories', 'staged_contributions', 'repository_ingest_state',
        'people_sync_pages', 'administration_operations', 'administration_targets', 'audit_events', 'webhook_deliveries'
    ] LOOP
        EXECUTE format('ALTER TABLE public.%I DISABLE ROW LEVEL SECURITY', relation);
    END LOOP;
END
$policies$;
-- +goose StatementEnd
DROP FUNCTION public.app_administration_has_capacity(bigint,bigint,text);
DROP FUNCTION public.app_account_allowed(bigint);
DROP FUNCTION public.app_tenant_allowed();
DROP FUNCTION public.app_installation_allowed(bigint);
