# ADR 0004: Single PostgreSQL instance as the only stateful store

- Status: Accepted
- Date: 2026-10-26

## Context

The legacy app used Supabase Postgres and Upstash Redis. Only the dev Supabase project is alive. Redis was a cache only (**Verified** `docs/architecture/database-audit.md`). The cluster has no CloudNativePG, NATS, Valkey, Tempo, or ClickHouse (**Verified** `cluster-audit.md` §3). Memory is the binding constraint. There is one node, so replicas give no real high availability.

## Decision

- Run one PostgreSQL 18 instance (`postgres:18.6-alpine`) as a plain StatefulSet in namespace `gitorgasm` (**Verified** `deploy/kustomize/base/postgres.yaml`).
- Store data on a static hostPath PV at `/srv/data/gitorgasm-postgres` with reclaim policy `Retain`, pinned to node `vps`.
- Back up with the cluster restic mechanism: class A logical `pg_dump` every 30 minutes, hourly copy to Cloudflare R2 (`cluster-audit.md` §6).
- Keep sessions, locks, the job queue (River), webhook deliveries, and caches in Postgres.
- Budget: 100m / 256Mi requests, 1000m / 512Mi limits, `shared_buffers=64MB`, `max_connections=80`, `work_mem=2MB`, `maintenance_work_mem=32MB`, `effective_cache_size=384MB`, `temp_file_limit=512MB` (**Verified** manifest). The api opens at most `DB_MAX_CONNS=8` connections (`deploy/kustomize/base/api.yaml`). The worker uses the config default of 16 (`WORKER_CONCURRENCY + max(2, WORKER_CONCURRENCY) + 8`). PgBouncer holds at most 20 server connections for the api (ADR 0015). The StatefulSet uses `updateStrategy: OnDelete`, so an operator restarts `postgres-0` to apply a change.
- Not now: CNPG, Redis/Valkey, NATS, Temporal, ClickHouse. Search uses `pg_trgm` later. R2 is used for backups only.

## Consequences

- One stateful component to back up, restore, and upgrade.
- No point-in-time recovery. Offsite RPO is up to about 1.5 h (`docs/architecture/reliability.md` §4).
- Major version upgrades need dump and restore by hand (risk R16).
- Add a component only when a measurement shows the need, through a new ADR.

## Alternatives

- CloudNativePG: rejected now. Operator memory and complexity, and replicas on one node add no availability.
- Redis/Valkey for sessions, cache, or queue: rejected. Postgres covers these at current scale. Saves at least one pod.
- NATS for events: rejected. River covers work distribution. Webhook fan-out is not needed.
- Temporal for workflows: rejected. Server cost. River jobs with checkpoints suffice for Stage 4 bulk operations.
- ClickHouse for analytics: rejected. Legacy data is tiny (949 rows in the dev project). Use Postgres aggregates first.
- Reuse the legacy Supabase project: rejected. Only the dev project exists, and the budget forbids paid plans.

## Re-evaluation: Redis for caching (2026-11-02)

Decision: keep PostgreSQL as the only store. Add Redis only when a measurement shows a need.

Measurements on PostgreSQL 18 with 100,000 repositories in one installation:

- A cached score snapshot is 3.6 KB. A read by primary key takes 0.25 ms. All 200 snapshots of one installation use 928 kB.
- The repository list was the slow path. The cursor condition used an `OR`, so the planner read the whole installation and the filter removed 99,000 rows. One page took 26.6 ms and 2,015 buffer reads. Reading all pages took 15.06 s.
- The fix splits the first page and the seek query. The seek uses the existing `repositories_listing_idx` to its full key. One page now takes 0.21 ms and 5 buffer reads. Reading all pages takes 0.30 s. No index was added.
- The only foreign key without a leading index is `repositories.installation_id`. The application soft-deletes installations, so no cascade runs.

A cache in front of a 0.25 ms read gives no latency gain. A Redis pod would use memory on a node where memory is the binding constraint. The session and lock designs in this ADR stay in PostgreSQL.
