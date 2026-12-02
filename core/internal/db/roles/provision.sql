-- Shared by the Go bootstrap and scripts/bootstrap-database-roles.sql.
-- The caller holds this transaction-level lock in the shared administration DB.
SELECT pg_advisory_xact_lock(704217803, 8);
DO $roles$
DECLARE
    role_name text;
    parent_role text;
    password_setting text;
BEGIN
    FOREACH role_name IN ARRAY ARRAY['gitorgasm_api', 'gitorgasm_worker', 'gitorgasm_system'] LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = role_name) THEN
            EXECUTE format('CREATE ROLE %I LOGIN', role_name);
        END IF;
        EXECUTE format('ALTER ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION %s',
            role_name, CASE WHEN role_name = 'gitorgasm_system' THEN 'BYPASSRLS' ELSE 'NOBYPASSRLS' END);
        FOR parent_role IN
            SELECT parent.rolname FROM pg_catalog.pg_auth_members membership
            JOIN pg_catalog.pg_roles parent ON parent.oid = membership.roleid
            JOIN pg_catalog.pg_roles member ON member.oid = membership.member
            WHERE member.rolname = role_name
        LOOP
            EXECUTE format('REVOKE %I FROM %I', parent_role, role_name);
        END LOOP;
        password_setting := current_setting('app.bootstrap_' || role_name || '_password', true);
        IF password_setting IS NOT NULL AND password_setting <> '' THEN
            EXECUTE format('ALTER ROLE %I PASSWORD %L', role_name, password_setting);
        END IF;
    END LOOP;
END
$roles$;
