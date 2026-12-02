# Service boundaries

This document maps the logical domains of Gitorgasm to Go packages that exist now. It defines data ownership, the signals that justify extracting a domain into its own service, and the extraction strategy.

## 1. Decision: modular monolith first

**Decision** (D1): one Go module `core` with one image and three roles (`api`, `worker`, `migrate`). Domains are separated by package and by table ownership, not by process.

### 1.1 Why not seven microservices now

| Reason                                                                                                                                                            | Evidence                                                                                                                                     |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| Memory is the binding cluster constraint. Each service adds at least one pod request (~128Mi in this design). Seven services would need ~900Mi before Postgres.   | cluster-audit.md §2 (~1,508Mi headroom, ~870Mi worst case)                                                                                   |
| No domain has a different scaling profile today. All are I/O-bound on Postgres or GitHub.                                                                         | [workload-model.md](./workload-model.md) §5                                                                                                  |
| Transactional enqueue needs the data change and the job row in one Postgres transaction. Splitting services across databases would need sagas or an outbox relay. | `InsertTx` in `core/internal/httpapi/organization`, `core/internal/httpapi/webhook/deliveries.go`, and `core/internal/httpapi/auth/oauth.go` |
| One operator. Each service adds CI, image, manifests, alerts, and upgrades.                                                                                       | Integrator constraint                                                                                                                        |
| The legacy problems were correctness and security, not deployment coupling.                                                                                       | legacy-audit.md §13                                                                                                                          |
| Domain boundaries are not yet proven. Early splits freeze wrong boundaries into network contracts.                                                                | **Assumption** based on Stage 3–5 being unbuilt                                                                                              |

**Alternative considered**: one service per domain from the start. Rejected for the reasons above.

## 2. Domains and current packages

| Domain             | Responsibility                                                                                 | Go packages now                                                                                                                                                           | Tables owned (write)                                                                                     | State                                       |
| ------------------ | ---------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| identity           | GitHub login, exact-session refresh and versioned token sealing                                | `internal/httpapi/auth`, `internal/authn`, `internal/secure`, `internal/store/identity`                                                                                   | `users`, `sessions`                                                                                      | Implemented                                 |
| tenancy            | Installations, accounts, verified user grants and live access                                  | `internal/httpapi/organization`, `internal/httpapi/internal/access`, `internal/store/tenancy`, `internal/permissions`                                                     | `accounts`, `installations`, `user_installations`                                                        | Implemented; periodic grant re-verification |
| github-integration | App/user tokens, REST calls, pagination and classified errors                                  | `internal/github`, `internal/github/models`, `internal/github/contributions`                                                                                              | none (installation-token cache is in memory)                                                             | Implemented                                 |
| sync               | Repository/people mirrors, resumable contribution collection, webhook hints and reconciliation | `internal/jobs/sync`, `internal/jobs/people`, `internal/jobs/ingest`, `internal/jobs/incremental`, `internal/jobs/webhook`, `internal/jobs/maintenance` and domain stores | repositories, directory mirrors/progress, contribution events/progress/dirty sources, webhook deliveries | Implemented                                 |
| operations         | Typed advisory plans, confirmation, serial mutations, cancellation and receipts                | `internal/administration`, `internal/httpapi/administration`, `internal/jobs/administration`, `internal/store/administration`                                             | `administration_operations`, `administration_targets`                                                    | Implemented; v2 operations, snapshot SSE    |
| scoring            | Active rules, coherent contributor/repository/team computation and cached snapshots            | `internal/scorer`, `internal/httpapi/scores`, `internal/jobs/scoring`, `internal/store/scores`; Rust `scoring` crate                                                      | `scoring_state`, `scoring_presets`, `score_snapshots`                                                    | Implemented                                 |
| analytics          | UTC event aggregates, daily rollups and stable-ID contributor profiles                         | `internal/httpapi/analytics`, `internal/store/analytics`                                                                                                                  | `contribution_daily_rollups`                                                                             | Implemented                                 |
| audit              | Append-only record of security actions                                                         | `internal/store/audit`                                                                                                                                                    | `audit_events`                                                                                           | Exists                                      |

Shared infrastructure packages: `internal/config`, `internal/db`, `internal/obs`, `internal/testdb`, `cmd/gitorgasm`.

Domain subpackages in `core/internal/store/` own SQL for identity, tenancy, contributions, scores, webhooks, maintenance, and audit.
The parent package exposes shared query contracts and errors. Callers import domain packages directly.
Worker packages share durable job contracts through `internal/jobs/queue`. The parent registers workers.
HTTP handlers use `auth`, `organization`, `scores`, and `webhook` packages under `internal/httpapi`.
The parent keeps dependency composition, routes, and probes in separate files.
Shared tenant checks stay in `internal/httpapi/internal/access`.
Middleware uses `security`, `observability`, and `admission` subpackages.
The route integration suite and its shared harness stay in `internal/httpapi/integration`.
JSON responses and request identity remain separate leaf packages.
Rust uses nested `model`, `engine`, and `query` modules with explicit public exports.
The frontend uses feature folders with `index.ts` barrels and direct imports between internal siblings.

## 3. Data ownership rules

- One domain writes each table. Other domains read it through store functions, never by ad hoc SQL in handlers.
- GitHub is the source of truth for mirrored accounts/installations/repositories, members, teams and invitations. Normalized complete-pass publication preserves the last good state on upstream failure.
- Application-owned sessions, audit, presets and durable operation intent/results have no other source and belong in backups.
- Every org-scoped read joins `user_installations` (D9).
- Nonowner runtime roles also enforce migration-13 RLS with LOCAL user/installation bindings. Worker scope is one installation and uses the actual database login, not a caller flag. Scoring keeps these bindings inside its coherent read-only snapshot.
- Privileged auth/bootstrap, webhook discovery/revocation and maintenance SQL live behind dedicated private-pool System stores. Tenant handlers never receive a generic privileged pool or transaction. Production role credentials require reviewed SOPS provisioning; see [deployment configuration](../../deploy/kustomize/README.md#secrets).
- Cross-domain writes in one transaction are allowed inside the monolith only for the outbox pattern (data change + job row).

## 4. Extraction criteria

A domain becomes its own service only when at least one signal is measured, and the cost is accepted in a decision record.

| Signal                           | Threshold (Decision)                                                                                           | How measured                                 |
| -------------------------------- | -------------------------------------------------------------------------------------------------------------- | -------------------------------------------- |
| Different resource profile       | CPU or memory of one job kind exceeds the worker limit (500m / 256Mi) or causes GC pauses that hurt other jobs | Planned River job metrics, container metrics |
| Different scaling need           | One queue's age stays above its target while others are idle, and adding worker replicas does not fix it       | Queue depth and age (workload-model.md §6)   |
| Different language need          | Benchmark rule in [rust-vs-go.md](./rust-vs-go.md) §5 is met                                                   | Benchmark on node `vps`                      |
| Different failure isolation need | A crash or leak in one domain takes down unrelated features more than once                                     | Incident records                             |
| Different release cadence        | One domain changes weekly while others are stable, and deploys conflict                                        | Git history                                  |
| Security isolation               | A domain needs credentials others must not hold (for example `members: write` mutations)                       | Permission manifest (Planned Stage 2)        |

## 5. Extraction strategy per domain

| Domain                   | Likely first?             | Strategy                                                                                                                                                                                                              | Contract                                     |
| ------------------------ | ------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------- |
| scoring                  | Yes (Stage 5, hypothesis) | New Rust service. Reads `signals` and presets. Writes `computed_scores` in one transaction. Claims work from a jobs table with `FOR UPDATE SKIP LOCKED`. Same database, separate role with grants on its tables only. | Postgres tables + job rows. No RPC. No FFI.  |
| operations               | Maybe                     | First as a separate River queue `operations` in the same worker with its own `MaxWorkers`. Then a separate worker Deployment with only that queue enabled. Same image, different flag.                                | River job args (JSON, versioned)             |
| sync                     | Maybe                     | Separate worker Deployment running only the `github` queue. Same image.                                                                                                                                               | River job args                               |
| analytics                | Late                      | Rollups stay in Postgres. A separate store (ClickHouse) only if rollup queries miss targets on real data.                                                                                                             | Change data from Postgres                    |
| webhook ingest           | Unlikely                  | Already minimal: verify, insert, enqueue. Split only if ingress bursts starve api readiness.                                                                                                                          | `webhook_deliveries` + `process_webhook` job |
| identity, tenancy, audit | No                        | Stay in core. They are on every request path.                                                                                                                                                                         | —                                            |

**Decision**: the first extraction step for any Go domain is a **separate Deployment of the same image with a narrower queue set**, not a new codebase. This keeps one contract (River tables) and one build.

```mermaid
flowchart LR
  subgraph now["Now"]
    A1[api] --> PG1[(Postgres)]
    W1[worker: default + github] --> PG1
  end
  subgraph step1["Step 1: queue split, same image (Planned)"]
    A2[api] --> PG2[(Postgres)]
    WS[worker --queues=github] --> PG2
    WO[worker --queues=operations] --> PG2
  end
  subgraph step2["Step 2: new service, table contract (Planned)"]
    SC[scoring Rust] -->|reads signals, writes computed_scores| PG3[(Postgres)]
  end
  now --> step1 --> step2
```

**Planned**: a worker flag or env var to select queues. Today `jobs.NewWorkerClient` enables both `default` and `github` queues with the same concurrency (**Verified**).
