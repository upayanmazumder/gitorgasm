# ADR 0015: PgBouncer in front of the api pool

- Status: Accepted
- Date: 2026-12-05
- Updates: [Single PostgreSQL instance as the only stateful store](0004-single-postgresql-store.md)

## Context

PostgreSQL runs as one pod with `max_connections=80` (ADR 0004). During a rolling update two api pods each open up to `DB_MAX_CONNS=8` connections, and the worker holds 16 plus a system pool of 2 per process. Every api connection is a PostgreSQL backend with its own memory, and memory is the binding constraint on the node.

The api pool needs only transaction-scoped state:

- Tenant binding uses `set_config(..., true)` (`core/internal/store/context.go`).
- Locks are `pg_advisory_xact_lock` (`store/administration`, `store/contributions`, `store/people`, `store/scores`).
- Timeouts inside transactions use `SET LOCAL` (`store/contributions/publish.go`, `store/identity/credentials.go`).

The worker needs session state that a transaction pooler breaks:

- Session advisory locks held across transactions (`core/internal/jobs/internal/execution/lock.go`).
- River's `LISTEN`/`NOTIFY` and leader election.

## Decision

- Run one PgBouncer Deployment (`deploy/kustomize/base/pgbouncer.yaml`, Service `pgbouncer:6432`) in `pool_mode = transaction` with `default_pool_size = 20` and `max_client_conn = 200`.
- Only the api pool (`API_DATABASE_URL`) goes through PgBouncer. The worker, the system pools and the `migrate` init container connect to `postgres:5432` directly.
- `max_prepared_statements = 200` keeps pgx's prepared-statement cache working in transaction mode.
- `db.Open` sends `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout` as startup parameters. PgBouncer ignores them (`ignore_startup_parameters`) and sets the same values on each server connection with `connect_query`. The values match `deploy/kustomize/base/config.env`.
- An init container writes `userlist.txt` from `API_DATABASE_URL` in Secret `gitorgasm-core`. Clients authenticate with SCRAM-SHA-256. No second credential exists.
- NetworkPolicies allow api → PgBouncer on TCP 6432 and PgBouncer → postgres on TCP 5432. The api keeps its direct path to postgres for the system pool.
- The cutover is a SOPS edit: set the `API_DATABASE_URL` host to `pgbouncer:6432`. Until then PgBouncer runs idle and the api stays direct.

## Consequences

- The api holds at most 20 server connections however many api pods run. Short bursts queue in PgBouncer instead of failing at `max_connections`.
- Code in the api pool must not depend on session state: no session advisory locks, no `LISTEN`, no plain `SET`. Use transaction-scoped forms.
- PgBouncer is one more pod (about 16 MiB). If it is down, the api fails readiness. Rolling back means reverting the SOPS edit.

## Alternatives

- Session pooling: rejected. It saves no backends, because pgx holds connections for their whole lifetime.
- PgBouncer for the worker too: rejected. Session advisory locks and River `LISTEN` need a dedicated server connection.
- Raise `max_connections` further instead: rejected. Each backend costs memory on a memory-bound node.
