-- +goose Up
-- Enforce single-use administration plans at the database level, tighten public_read policies
-- from FOR ALL to FOR SELECT and align app_installation_actors with app_installation_allowed.

-- Drain in-flight confirmations before deduplicating and match INSERT FK lock order.
LOCK TABLE public.administration_operations IN SHARE ROW EXCLUSIVE MODE;

WITH ranked AS (
    SELECT id,
           row_number() OVER (PARTITION BY plan_of ORDER BY created_at ASC, id ASC) AS rn
    FROM public.administration_operations
    WHERE plan_of IS NOT NULL
)
UPDATE public.administration_operations op
SET plan_of = NULL
FROM ranked
WHERE op.id = ranked.id AND ranked.rn > 1;

DROP INDEX IF EXISTS public.administration_operations_plan_of_idx;
CREATE UNIQUE INDEX administration_operations_plan_of_uidx
    ON public.administration_operations (plan_of)
    WHERE plan_of IS NOT NULL;

DROP POLICY public_read ON public.repositories;
CREATE POLICY public_read ON public.repositories FOR SELECT TO gitorgasm_api, gitorgasm_worker
    USING (NOT private AND deleted_at IS NULL AND public.app_public_installation_allowed(installation_id));

DROP POLICY public_read ON public.contribution_events;
CREATE POLICY public_read ON public.contribution_events FOR SELECT TO gitorgasm_api, gitorgasm_worker
    USING (public.app_public_installation_allowed(installation_id)
        AND EXISTS (SELECT FROM public.repositories r
                    WHERE r.github_id = contribution_events.repository_id
                      AND r.installation_id = contribution_events.installation_id
                      AND NOT r.private AND r.deleted_at IS NULL));

DROP POLICY public_read ON public.score_snapshots;
CREATE POLICY public_read ON public.score_snapshots FOR SELECT TO gitorgasm_api, gitorgasm_worker
    USING (query_key = 'public' AND public.app_public_installation_allowed(installation_id));

DROP POLICY public_read ON public.scoring_state;
CREATE POLICY public_read ON public.scoring_state FOR SELECT TO gitorgasm_api, gitorgasm_worker
    USING (public.app_public_installation_allowed(installation_id));

DROP POLICY public_read ON public.installations;
CREATE POLICY public_read ON public.installations FOR SELECT TO gitorgasm_api, gitorgasm_worker
    USING (public.app_public_installation_allowed(github_id));

DROP POLICY public_read ON public.accounts;
CREATE POLICY public_read ON public.accounts FOR SELECT TO gitorgasm_api, gitorgasm_worker
    USING (EXISTS (SELECT FROM public.installations i
                   WHERE i.account_id = accounts.github_id
                     AND public.app_public_installation_allowed(i.github_id)));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_installation_actors(target_installation bigint)
RETURNS TABLE (user_id bigint, login text, github_id bigint)
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
    SELECT u.id, u.login, u.github_id
    FROM public.users u
    JOIN public.user_installations theirs ON theirs.user_id = u.id AND theirs.installation_id = target_installation
    WHERE public.app_installation_allowed(target_installation)
$function$;
-- +goose StatementEnd

-- +goose Down
DROP INDEX IF EXISTS public.administration_operations_plan_of_uidx;
CREATE INDEX administration_operations_plan_of_idx
    ON public.administration_operations (plan_of)
    WHERE plan_of IS NOT NULL;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_installation_actors(target_installation bigint)
RETURNS TABLE (user_id bigint, login text, github_id bigint)
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
    SELECT u.id, u.login, u.github_id
    FROM public.users u
    JOIN public.user_installations theirs ON theirs.user_id = u.id AND theirs.installation_id = target_installation
    WHERE EXISTS (SELECT FROM public.user_installations mine
                  WHERE mine.installation_id = target_installation
                    AND mine.user_id = NULLIF(current_setting('app.user_id', true), '')::bigint)
$function$;
-- +goose StatementEnd

DROP POLICY public_read ON public.accounts;
CREATE POLICY public_read ON public.accounts FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (EXISTS (SELECT FROM public.installations i
                   WHERE i.account_id = accounts.github_id
                     AND public.app_public_installation_allowed(i.github_id)))
    WITH CHECK (false);

DROP POLICY public_read ON public.installations;
CREATE POLICY public_read ON public.installations FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (public.app_public_installation_allowed(github_id))
    WITH CHECK (false);

DROP POLICY public_read ON public.scoring_state;
CREATE POLICY public_read ON public.scoring_state FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (public.app_public_installation_allowed(installation_id))
    WITH CHECK (false);

DROP POLICY public_read ON public.score_snapshots;
CREATE POLICY public_read ON public.score_snapshots FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (query_key = 'public' AND public.app_public_installation_allowed(installation_id))
    WITH CHECK (false);

DROP POLICY public_read ON public.contribution_events;
CREATE POLICY public_read ON public.contribution_events FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (public.app_public_installation_allowed(installation_id)
        AND EXISTS (SELECT FROM public.repositories r
                    WHERE r.github_id = contribution_events.repository_id
                      AND r.installation_id = contribution_events.installation_id
                      AND NOT r.private AND r.deleted_at IS NULL))
    WITH CHECK (false);

DROP POLICY public_read ON public.repositories;
CREATE POLICY public_read ON public.repositories FOR ALL TO gitorgasm_api, gitorgasm_worker
    USING (NOT private AND deleted_at IS NULL AND public.app_public_installation_allowed(installation_id))
    WITH CHECK (false);
