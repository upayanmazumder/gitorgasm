# Local development

Install Docker, Node.js, and pnpm. Then run:

```bash
git clone https://github.com/upayanmazumder/gitorgasm.git
cd gitorgasm
make env
make up
make smoke
```

This starts the database and app server. The smoke check works without a GitHub account.

To see your organizations, create a development GitHub App. Give it read access to repository contents, pull requests, and issues. Add its details to `.env.local`, then run `make up-github`.

Start the website in another terminal:

```bash
cd web
printf 'API_ORIGIN=http://localhost:8080\n' > .env.local
pnpm install
pnpm dev
```

Open `http://localhost:3000/organizations`. Set these URLs in your development GitHub App:

- Callback URL: `http://localhost:3000/api/v1/auth/callback`.
- Setup URL: `http://localhost:3000/api/v1/auth/login`.
- Enable **Redirect on update**.
- Disable **Request user authorization (OAuth) during installation**. The app starts its own protected sign-in flow after installation.

Sign in, install the app for an organization, then complete sign-in when GitHub returns you to the website.
Use **Refresh GitHub access** after an organization owner approves installation or your access changes.

Run `make test` to check the project. See [CONTRIBUTING.md](../CONTRIBUTING.md) for more commands.

## Runtime database roles

`make db` starts PostgreSQL and runs the idempotent role bootstrap on fresh or
existing volumes. `make up` runs the same bootstrap before migration. Host
`make run-api` / `make run-worker` migrate as the owner, then use their distinct
nonowner runtime logins. Existing `.env.local` files are not rewritten; use the
separate DSNs in `.env.example` when launching a binary directly.

- `DATABASE_URL`: `gitorgasm_api` for API, `gitorgasm_worker` for worker.
- `SYSTEM_DATABASE_URL`: `gitorgasm_system`, required by both processes. Only
  narrow auth-bootstrap, webhook discovery/revocation and maintenance stores
  receive this pool; tenant handlers do not.
- `MIGRATION_DATABASE_URL` / `TEST_DATABASE_URL`: owner/admin connection for
  schema management and isolated test provisioning, never normal runtime traffic.

Local PostgreSQL runs the same major version (18) and digest as production. Its data
lives in the Compose volume `pgdata-18`. An older `pgdata` volume was initialized by
PostgreSQL 19 and does not open under 18; Compose leaves it untouched. Remove it with
`docker volume rm gitorgasm_pgdata` when you no longer need it.

The Compose passwords are local development defaults only. Custom provisioning
uses `scripts/bootstrap-database-roles.sql` with the three
`GITORGASM_{API,WORKER,SYSTEM}_DATABASE_PASSWORD` environment variables. Run it
with an authorized cluster administrator against the shared administration DB.
Provisioning serializes role creation there, enforces role attributes and removes
role memberships. Credential statements disable statement/parameter logging
transaction-locally; the administrator needs permission to set those logging
parameters. No production password belongs in commands, logs or tracked files.

API/worker startup rejects owner, superuser, BYPASSRLS or inherited-role
credentials. System startup requires the separate nonowner BYPASSRLS login.
Migration grants explicit table/sequence rights after both goose and River.
`rotate-key` requires unrestricted owner/system session access and rejects runtime
credentials before counting rows, so RLS cannot produce a false zero remaining.
Production provisioning and encrypted credential updates are a separate reviewed
release prerequisite; see [deployment configuration](../deploy/kustomize/README.md).

## Operator-only Gitorgasm development-data reset

`scripts/reset-development-data.sh` removes **all Gitorgasm application data** and
River runtime state in the `gitorgasm` database of `gitorgasm/postgres-0`. This is
an explicitly authorized development-data operation, not incident recovery or a
production restore procedure. Merging its PR does **not** execute a reset. There
is no deployment hook, Kubernetes Job, service, or automatic reset workflow.
The script does not use Compose; `compose.yaml` and local volumes are unchanged.

### Maintenance and authorization

1. Obtain authorization for the selected environment and data loss. Independently
   establish any required backup/restore evidence before the maintenance window;
   the reset neither creates nor deletes backups and cannot undo a committed reset.
2. Open a **separate reviewed GitOps maintenance PR** setting both API and worker
   Deployments' desired replicas to `0` in the intended overlay. Merge through the
   normal review process and let Argo CD reconcile. Do not use `kubectl scale`,
   patch, apply, or Pod deletion to bypass GitOps.
3. Keep that maintenance change synced until reset completes. Wait for **all**
   API/worker Pods to disappear, including old ReplicaSets' terminating Pods,
   migration init containers, pending Pods, and failed Pods. Stop other database
   clients/writers through their own authorized maintenance procedures. The script
   refuses other sessions or prepared transactions; it never terminates sessions.
   Do not restart clients or merge scale-up concurrently: a Kubernetes read and a
   PostgreSQL transaction cannot atomically exclude a later controller/operator
   change. The operator owns this maintenance exclusion.
4. On an authorized workstation with Bash, `kubectl`, and `jq`, verify the
   explicitly selected context. Never rely on the current/default context:

   ```bash
   context='YOUR_AUTHORIZED_DEVELOPMENT_CONTEXT'
   kubectl --context "$context" --namespace gitorgasm get deployments api worker
   kubectl --context "$context" --namespace gitorgasm get pods
   bash scripts/reset-development-data.sh \
     --context "$context" \
     --confirm "RESET gitorgasm DEVELOPMENT DATA on $context"
   ```

   There are no namespace, database, or table override flags. Unknown arguments,
   missing/duplicate options, and any non-exact confirmation are refused. Access
   needed is read Deployments/Pods and exec into container `postgres` in
   `postgres-0`; the script never reads Secrets. It uses the container's existing
   credentials locally without printing them.

5. After a successful commit, open a **separate reviewed GitOps scale-up PR**
   restoring the prior desired replicas. Let Argo reconcile; the ordinary API init
   container runs migrations. Check PostgreSQL/API/worker readiness and normal
   migration startup before ending maintenance. Users must sign in again; mirrors
   and scoring data must be repopulated by normal application flows. Do not replay
   old jobs or webhook payloads from backup implicitly.

### Exact deletion and retention boundary

The policy is intentionally tied to app migrations `00001`–`00013`, goose
`v3.29.0`, and River `v0.51.1` main migrations `1`–`8` (the pinned Go module
sources are authoritative). River migration 7 removed `river_client` and
`river_client_queue`; they are **not** current runtime tables. New schema or
library migrations require a reviewed policy/test update, not a wildcard truncation.

The following `public` tables are emptied in one explicit `TRUNCATE ... RESTART
IDENTITY RESTRICT` inside a PostgreSQL transaction:

- Identity/access: `users`, `sessions`, `session_installations`,
  `github_user_revocations`, `accounts`, `installations`, `user_installations`.
- GitHub mirrors/inbox/audit: `repositories`, `sync_state`,
  `webhook_deliveries`, `audit_events` (including the development audit trail).
- People directory: `teams`, `organization_members`, `team_memberships`,
  `team_repositories`, `organization_invitations`, `people_sync_state`,
  `people_sync_runs`, `people_sync_pages` (including unpublished normalized pages).
- Scoring: `contribution_runs`, `contribution_run_repositories`,
  `staged_contributions`, `contribution_events`, `contribution_commit_details`,
  `contribution_dirty_sources`, `contribution_daily_rollups`, `repository_ingest_state`,
  `scoring_state`, `scoring_presets`, `score_snapshots`.
- Administration: `administration_operations`, `administration_targets`.
- River jobs/runtime: `river_job`, `river_leader`, `river_queue`,
  `river_notification`, including completed jobs, leases, pauses and notifications.

Only the owned application/River data sequences (`users_id_seq`,
`audit_events_id_seq`, `contribution_runs_id_seq`, `people_sync_runs_id_seq`,
`river_job_id_seq`, `river_notification_id_seq`) restart. Schema, constraints, indexes, types,
extensions and functions remain. The exact rows in `public.goose_db_version` and
`public.river_migration`, and the state of `public.goose_db_version_id_seq`, remain
unchanged. Installed GitHub Apps, GitHub organizations/repositories, Kubernetes
resources, Secrets, PVCs/PVs, other databases and backup history are not changed.

Before truncation, the transaction checks database/role/owner identity, no other
database sessions or prepared transactions, the expected `public` schema and its
owner, the complete table/sequence inventory and ownership, and the expected
migration histories. It locks all expected tables, including migration metadata.
Unknown/missing tables, views, foreign/partitioned/inherited tables, other user
schemas, extension-owned relations, user triggers, unexpected functions or modified
RLS policies, and unexpected sequence dependencies cause refusal. The four pinned
tenant helpers require exact signatures, bodies, owner, security attributes,
search path and execution ACLs. Every policy's role list, USING/WITH CHECK
expressions and table RLS flags are checked; missing or broadened policies refuse
the reset. Pinned River and `pg_trgm` functions remain allowed; the only installed
extensions are `plpgsql` and `pg_trgm`. `RESTRICT`, **never CASCADE**, also rejects a foreign
key from retained metadata into a cleared table. No extension or migration table
is automatically selected by a prefix. Lock/statement timeouts or SQL failure roll
back data removal and sequence restarts together. A lost connection near COMMIT
can leave the client uncertain whether commit happened; keep maintenance active
and have the operator inspect the database before deciding what to do next.

### Disposable safety regression

Run this independently of any cluster, from the repository root:

```bash
node --test tests/development-reset/reset.test.mjs
```

Prerequisites: Node.js 22+, Bash, `jq`, Docker, and the Go toolchain declared in
`core/go.mod`; network access may be needed for the pinned image/modules. The
harness creates only a uniquely named, loopback-bound PostgreSQL 18.7 Docker
container with synthetic rows, and removes that container and its anonymous
volume afterward. A strict test-only `kubectl` adapter never contacts Kubernetes
or reads the real kubeconfig. It exercises refusal boundaries, compares real
database state on failures, injects a SQL error after truncation to prove rollback,
checks every listed table and sequence, preserves exact schema/migration history,
policies and grants, rejects modified helper bodies/search paths/ACLs and policy
broadening, and reruns the application's normal migration command. CI's tooling job
runs this regression; it does not execute the operator script against a cluster.
