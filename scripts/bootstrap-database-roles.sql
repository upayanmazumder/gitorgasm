-- Run with a cluster administrator against the shared administration database.
-- psql "$DATABASE_URL" -f scripts/bootstrap-database-roles.sql
-- Required environment: GITORGASM_API_DATABASE_PASSWORD,
-- GITORGASM_WORKER_DATABASE_PASSWORD, GITORGASM_SYSTEM_DATABASE_PASSWORD.
\set ON_ERROR_STOP on
\set ECHO none
\set ECHO_HIDDEN off
\set VERBOSITY terse
\getenv api_password GITORGASM_API_DATABASE_PASSWORD
\getenv worker_password GITORGASM_WORKER_DATABASE_PASSWORD
\getenv system_password GITORGASM_SYSTEM_DATABASE_PASSWORD
\if :{?api_password}
\else
    \echo 'GITORGASM_API_DATABASE_PASSWORD is required'
    \quit 1
\endif
\if :{?worker_password}
\else
    \echo 'GITORGASM_WORKER_DATABASE_PASSWORD is required'
    \quit 1
\endif
\if :{?system_password}
\else
    \echo 'GITORGASM_SYSTEM_DATABASE_PASSWORD is required'
    \quit 1
\endif
BEGIN;
\ir ../core/internal/db/roles/credentials.sql
SELECT :'api_password' <> '' AND :'worker_password' <> '' AND :'system_password' <> '' AS passwords_present \gset
\if :passwords_present
\else
    \echo 'Database role passwords must not be empty'
    \quit 1
\endif
SELECT set_config('app.bootstrap_gitorgasm_api_password', :'api_password', true),
       set_config('app.bootstrap_gitorgasm_worker_password', :'worker_password', true),
       set_config('app.bootstrap_gitorgasm_system_password', :'system_password', true) \g /dev/null
\ir ../core/internal/db/roles/provision.sql
COMMIT;
