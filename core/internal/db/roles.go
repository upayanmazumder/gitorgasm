package db

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed roles/*.sql
var roleSQL embed.FS

// RolePasswords optionally initializes login credentials; empty values preserve existing passwords.
type RolePasswords struct {
	API    string
	Worker string
	System string
}

// ProvisionRoles serializes cluster role provisioning on the shared administration database.
// Call this before creating isolated test databases, never while connected to an isolated database.
func ProvisionRoles(ctx context.Context, admin *pgx.Conn, passwords RolePasswords) error {
	tx, err := admin.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin role provisioning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	private, err := roleSQL.ReadFile("roles/credentials.sql")
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, string(private)); err != nil {
		return fmt.Errorf("configure private role provisioning: %w", err)
	}
	for role, password := range map[string]string{
		"gitorgasm_api": passwords.API, "gitorgasm_worker": passwords.Worker, "gitorgasm_system": passwords.System,
	} {
		if _, err := tx.Exec(ctx, "SELECT set_config($1, $2, true)", "app.bootstrap_"+role+"_password", password); err != nil {
			return fmt.Errorf("configure role provisioning: %w", err)
		}
	}
	script, err := roleSQL.ReadFile("roles/provision.sql")
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, string(script)); err != nil {
		return fmt.Errorf("provision database roles: %w", err)
	}
	return tx.Commit(ctx)
}

// GrantRoles applies the explicit runtime grants after both application and River migrations.
func GrantRoles(ctx context.Context, pool *pgxpool.Pool) error {
	script, err := roleSQL.ReadFile("roles/grants.sql")
	if err != nil {
		return err
	}
	if _, err := pool.Exec(ctx, string(script)); err != nil {
		return fmt.Errorf("grant database roles: %w", err)
	}
	return nil
}

// ValidateRuntimeRole rejects owner, inherited, or unexpectedly privileged runtime logins.
func ValidateRuntimeRole(ctx context.Context, pool *pgxpool.Pool, expected string) error {
	if expected != "gitorgasm_api" && expected != "gitorgasm_worker" && expected != "gitorgasm_system" {
		return fmt.Errorf("unsupported database runtime role %q", expected)
	}
	var login, current string
	var super, bypass, createDB, createRole, replication, memberships, owner bool
	err := pool.QueryRow(ctx, `SELECT session_user::text, current_user::text,
        r.rolsuper, r.rolbypassrls, r.rolcreatedb, r.rolcreaterole, r.rolreplication,
        EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members m WHERE m.member = r.oid),
        EXISTS (SELECT 1 FROM pg_catalog.pg_database d WHERE d.datname = current_database() AND d.datdba = r.oid)
        OR EXISTS (SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
                   WHERE n.nspname = 'public' AND c.relowner = r.oid)
        OR EXISTS (SELECT 1 FROM pg_catalog.pg_namespace n WHERE n.nspname = 'public' AND n.nspowner = r.oid)
        FROM pg_catalog.pg_roles r WHERE r.rolname = session_user`).Scan(
		&login, &current, &super, &bypass, &createDB, &createRole, &replication, &memberships, &owner)
	if err != nil {
		return fmt.Errorf("inspect database runtime role: %w", err)
	}
	if login != expected || current != expected || super || createDB || createRole || replication || memberships || owner || bypass != (expected == "gitorgasm_system") {
		return fmt.Errorf("database login must be the nonowner %s role with only its prescribed privileges and no role memberships", expected)
	}
	return nil
}

// ValidateRotationRole requires an unrestricted session view before counting or rotating credentials.
func ValidateRotationRole(ctx context.Context, pool *pgxpool.Pool) error {
	var allowed bool
	if err := pool.QueryRow(ctx, `SELECT session_user = current_user AND
        (r.rolsuper OR r.rolbypassrls OR
         (c.relowner = r.oid AND NOT c.relforcerowsecurity))
        AND has_table_privilege(session_user, 'public.sessions', 'SELECT')
        AND has_table_privilege(session_user, 'public.sessions', 'UPDATE')
        FROM pg_catalog.pg_roles r CROSS JOIN pg_catalog.pg_class c
        WHERE r.rolname = session_user AND c.oid = 'public.sessions'::regclass`).Scan(&allowed); err != nil {
		return fmt.Errorf("inspect key rotation database role: %w", err)
	}
	if !allowed {
		return fmt.Errorf("key rotation requires a privileged database login with unrestricted sessions access")
	}
	return nil
}
