-- +goose Up
-- The new foreign keys lock users and installations, and the new columns lock sessions. A
-- sign-in of the previous release writes users and installations before sessions, so both are
-- locked first. Its grant refresh writes sessions before installations, so no single order suits
-- both: each lock wait here ends before PostgreSQL's deadlock check (deadlock_timeout, 1s by
-- default), and Migrate applies the migration again after the other transaction finished.
SET LOCAL lock_timeout = '500ms';
LOCK TABLE public.users, public.installations IN SHARE ROW EXCLUSIVE MODE;
-- Installation grants belong to the session whose GitHub token proved them. A session that has
-- not published its own grants yet re-verifies on its next request; nothing is copied from the
-- user-wide set. user_installations stays readable and writable for the previous release and
-- for background jobs. A transaction that binds no session (the previous release) keeps the
-- user-wide check until a later release removes it. River tables follow app migrations on a
-- fresh database, so the capacity helper's body is checked on first use.
SET LOCAL check_function_bodies = false;
-- grants_read_at is the database time just before GitHub was asked for the grants that the
-- session holds. NULL means a session of the previous release.
ALTER TABLE sessions
    ADD COLUMN session_grants_verified_at TIMESTAMPTZ,
    ADD COLUMN grants_read_at TIMESTAMPTZ,
    ADD COLUMN grants_generation BIGINT NOT NULL DEFAULT 0,
    ADD CONSTRAINT sessions_id_hash_user_id_key UNIQUE (id_hash, user_id);

-- A grant row always names the user of its own session.
CREATE TABLE session_installations (
    session_id_hash BYTEA NOT NULL,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    installation_id BIGINT NOT NULL REFERENCES installations(github_id) ON DELETE CASCADE,
    verified_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id_hash, installation_id),
    FOREIGN KEY (session_id_hash, user_id) REFERENCES sessions(id_hash, user_id) ON DELETE CASCADE
);
CREATE INDEX session_installations_installation_idx ON session_installations (installation_id);
CREATE INDEX session_installations_user_idx ON session_installations (user_id, installation_id);

-- The last GitHub authorization revocation per GitHub user, kept also before a user row exists.
-- Sign-in and grant refresh lock this row first and refuse grants read at or before revoked_at.
-- NULL marks a user with no recorded revocation. No policy: only the system role reads it.
CREATE TABLE github_user_revocations (
    github_id  BIGINT PRIMARY KEY,
    revoked_at TIMESTAMPTZ
);
ALTER TABLE github_user_revocations ENABLE ROW LEVEL SECURITY;

ALTER TABLE session_installations ENABLE ROW LEVEL SECURITY;
CREATE POLICY session_scope ON session_installations TO gitorgasm_api, gitorgasm_worker
    USING (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint)
        AND session_id_hash = (SELECT decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')))
    WITH CHECK (user_id = (SELECT NULLIF(current_setting('app.user_id', true), '')::bigint)
        AND session_id_hash = (SELECT decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_installation_allowed(wanted bigint) RETURNS boolean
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
        AND CASE WHEN NULLIF(current_setting('app.session_id_hash', true), '') IS NULL THEN EXISTS (
            SELECT FROM public.user_installations ui
            JOIN public.installations i ON i.github_id = ui.installation_id
            WHERE ui.user_id = NULLIF(current_setting('app.user_id', true), '')::bigint
              AND ui.installation_id = wanted AND i.deleted_at IS NULL
        ) ELSE EXISTS (
            SELECT FROM public.session_installations si
            JOIN public.sessions s ON s.id_hash = si.session_id_hash AND s.user_id = si.user_id AND s.expires_at > now()
            JOIN public.installations i ON i.github_id = si.installation_id
            WHERE si.session_id_hash = decode(current_setting('app.session_id_hash', true), 'hex')
              AND si.user_id = NULLIF(current_setting('app.user_id', true), '')::bigint
              AND si.installation_id = wanted AND i.deleted_at IS NULL
        ) END
    )
$function$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_account_allowed(wanted bigint) RETURNS boolean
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
                AND CASE WHEN NULLIF(current_setting('app.session_id_hash', true), '') IS NULL THEN EXISTS (
                    SELECT FROM public.user_installations ui
                    WHERE ui.installation_id = i.github_id
                      AND ui.user_id = NULLIF(current_setting('app.user_id', true), '')::bigint
                ) ELSE EXISTS (
                    SELECT FROM public.session_installations si
                    JOIN public.sessions s ON s.id_hash = si.session_id_hash AND s.user_id = si.user_id AND s.expires_at > now()
                    WHERE si.installation_id = i.github_id
                      AND si.session_id_hash = decode(current_setting('app.session_id_hash', true), 'hex')
                      AND si.user_id = NULLIF(current_setting('app.user_id', true), '')::bigint
                ) END)
        )
    )
$function$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_administration_has_capacity(actor bigint, installation bigint, self text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, public, pg_temp
AS $function$
    SELECT COALESCE(
        actor = NULLIF(current_setting('app.user_id', true), '')::bigint
        AND installation = NULLIF(current_setting('app.installation_id', true), '')::bigint
        AND CASE WHEN NULLIF(current_setting('app.session_id_hash', true), '') IS NULL THEN EXISTS (
            SELECT FROM public.user_installations ui
            WHERE ui.user_id = actor AND ui.installation_id = installation
        ) ELSE EXISTS (
            SELECT FROM public.session_installations si
            JOIN public.sessions s ON s.id_hash = si.session_id_hash AND s.user_id = si.user_id AND s.expires_at > now()
            WHERE si.session_id_hash = decode(current_setting('app.session_id_hash', true), 'hex')
              AND si.user_id = actor AND si.installation_id = installation
        ) END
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

-- +goose Down
SET LOCAL check_function_bodies = false;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_installation_allowed(wanted bigint) RETURNS boolean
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_account_allowed(wanted bigint) RETURNS boolean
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.app_administration_has_capacity(actor bigint, installation bigint, self text) RETURNS boolean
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

DROP TABLE github_user_revocations;
DROP TABLE session_installations;
ALTER TABLE sessions DROP CONSTRAINT sessions_id_hash_user_id_key,
    DROP COLUMN grants_generation, DROP COLUMN grants_read_at, DROP COLUMN session_grants_verified_at;
