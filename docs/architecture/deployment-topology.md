# Deployment topology

Status date: 2026-10-26. Labels: **Verified** (with source), **Assumption**, **Decision**, **Alternative considered**, **Proposal/Planned**.

The manifests live in `deploy/kustomize` (`base/` and `overlays/production/`, see `deploy/kustomize/README.md`). The reusable `.github/workflows/manifests.yml` renders the overlay and validates it with kubeconform (`-strict`, Kubernetes 1.34.0) when deployment files change; locally, run `make manifests`.

The first production deploy was `upayanmazumder/cluster#77`. The frontend and API hostnames are live according to `implementation-roadmap.md` (Stage 1.5). Argo CD now deploys `deploy/argocd` from `main` of this repository (ADR 0012). Every production change is a pull request in this repository. This repository's CI has no cluster credentials.

## 1. Target topology

```mermaid
flowchart TB
  user((Browser)) -->|HTTPS gitorgasm.upayan.dev| vercel[Vercel Hobby<br/>web Next.js]
  vercel -->|same-origin rewrite /api/v1/* → https://api-gitorgasm.upayan.dev/v1/*| cf
  gh[(GitHub<br/>api.github.com)] -->|webhooks POST /webhooks/github| cf[Cloudflare proxy<br/>DNS + Origin CA *.upayan.dev]
  cf -->|:443| traefik[Traefik<br/>kube-system, entrypoint websecure]
  subgraph node["Node vps (k3s, single node)"]
    traefik -->|Ingress api: /v1 and /v2, Ingress webhook: /webhooks/github| svcapi
    subgraph ns["namespace gitorgasm (PSA restricted enforce)"]
      svcapi[Service api :80 → http 8080] --> api
      api[Deployment api<br/>gitorgasm api :8080, metrics :9090<br/>initContainer migrate]
      worker[Deployment worker<br/>gitorgasm worker, metrics + probes :9090<br/>initContainer migrate]
      svcpg[Service postgres :5432 headless] --> pg[StatefulSet postgres<br/>postgres:18.7-alpine]
      api --> svcpg
      worker --> svcpg
      np{{NetworkPolicies<br/>default deny ingress + egress}}
      sec[(Secrets gitorgasm-core, gitorgasm-postgres<br/>ksops / SOPS age, deploy/argocd)]
    end
    pv[(static PV gitorgasm-postgres-vps, Retain<br/>hostPath /srv/data/gitorgasm-postgres)]
    pg --- pv
    prom[Prometheus<br/>annotation scrape :9090] -.-> api
    prom -.-> worker
    promtail[Promtail → Loki] -.-> api
    restic[systemd restic timer<br/>class A pg_dump 30 min, Planned] -.->|exec pg_dump| pg
  end
  api -->|HTTPS 443| gh
  worker -->|HTTPS 443| gh
  restic -->|hourly restic copy| r2[(Cloudflare R2<br/>vps-backups)]
  argocd[Argo CD + Image Updater<br/>repo gitorgasm, main] -->|sync deploy/argocd after merge| ns
  ghcr[(GHCR<br/>ghcr.io/upayanmazumder/gitorgasm/core)] -->|pull| api
  ghcr -->|pull| worker
```

## 2. Workloads

**Verified** in `deploy/kustomize/base/*.yaml` and `overlays/production/*.yaml`. All objects carry the label `app.kubernetes.io/name` (`api`, `worker`, `postgres`) and `app.kubernetes.io/part-of: gitorgasm`.

| Object                                                         | Role                                                                                           | Command                | Ports                       | Probes                                                                                                       |
| -------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- | ---------------------- | --------------------------- | ------------------------------------------------------------------------------------------------------------ |
| Deployment `api`                                               | HTTP API, OAuth, webhooks                                                                      | `/gitorgasm api`       | 8080 `http`, 9090 `metrics` | startup `GET /healthz` (2 s × 30), liveness `GET /healthz` (20 s), readiness `GET /readyz` (5 s, 2 failures) |
| initContainer `migrate` on `api` and `worker`                  | goose + River migrations                                                                       | `/gitorgasm migrate`   | none                        | none                                                                                                         |
| Deployment `worker`                                            | River jobs (sync, webhooks, reconcile)                                                         | `/gitorgasm worker`    | 9090 `metrics`              | startup `GET /readyz :9090` (5 s × 24), liveness `GET /healthz :9090` (20 s), readiness `GET /readyz :9090` (10 s) |
| StatefulSet `postgres`                                         | only stateful store                                                                            | `postgres:18.7-alpine` | 5432                        | startup, readiness and liveness `pg_isready -U gitorgasm -d gitorgasm`                                       |
| Deployment `pgbouncer`                                         | transaction pooling for api runtime connections (ADR 0015)                                     | PgBouncer              | 6432                        | readiness and liveness TCP on 6432                                                                           |
| Service `api`                                                  | ClusterIP                                                                                      | n/a                    | 80 → `http`                 | n/a                                                                                                          |
| Service `postgres`                                             | headless                                                                                       | n/a                    | 5432                        | n/a                                                                                                          |
| Ingress `api` (production overlay)                             | host `api-gitorgasm.upayan.dev`, paths `/v1` and `/v2` (Prefix)                                | n/a                    | 443 → Service `api` `http`  | n/a                                                                                                          |
| Ingress `webhook` (production overlay)                         | same host, path `/webhooks/github` (Exact), Traefik buffers the whole body first (25 MiB cap)  | n/a                    | 443 → Service `api` `http`  | n/a                                                                                                          |
| PersistentVolume `gitorgasm-postgres-vps` (production overlay) | 2Gi, `Retain`, hostPath `/srv/data/gitorgasm-postgres` (type `Directory`), node affinity `vps` | n/a                    | n/a                         | n/a                                                                                                          |

**Verified** (code): one image serves all roles (`core/cmd/gitorgasm/main.go`, `core/Dockerfile`, `ENTRYPOINT ["/gitorgasm"]`). The image is distroless static and runs as UID 65532. The worker refuses to start without the `GITHUB_*` configuration. The API starts without it and returns 503 `github_not_configured` on auth, sync, and webhook routes.

**Verified**: the two Ingresses expose only `/v1`, `/v2`, and `/webhooks/github`. `/healthz`, `/readyz`, and port 9090 are not reachable from the internet. Prometheus scrapes port 9090 directly by pod annotation.

**Verified** (pod hardening): `runAsNonRoot`, fixed UID/GID (65532 for api and worker, 70 for postgres), `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]`, `seccompProfile: RuntimeDefault`, `automountServiceAccountToken: false`, `enableServiceLinks: false` on api and worker. Postgres writes only to its data volume and two `emptyDir` volumes (`/var/run/postgresql`, `/tmp`). The production overlay pins every Deployment and the StatefulSet with `nodeSelector: kubernetes.io/hostname: vps` (`pin-node.yaml`). No pod sets `priorityClassName` (preemption of Postgres breaks the API, `cluster-audit.md` §8).

**Decision** (`base/namespace.yaml`): the namespace enforces Pod Security `restricted`, not only warns. This is stricter than the cluster component `namespace-baseline` (enforce `baseline`, warn `restricted`, `cluster-audit.md` §3). The namespace and the PV carry `argocd.argoproj.io/sync-options: Delete=false,Prune=false`, so a GitOps mistake cannot delete the database.

### NetworkPolicies

**Verified** `deploy/kustomize/base/networkpolicies.yaml`:

| Policy             | Selects         | Allows                                                                                                                                                 |
| ------------------ | --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `default-deny`     | all pods        | nothing (ingress and egress)                                                                                                                           |
| `allow-dns-egress` | all pods        | egress UDP/TCP 53 to pods `k8s-app=kube-dns` in `kube-system`                                                                                          |
| `api-ingress`      | `api`           | ingress TCP 8080 from pods `app.kubernetes.io/name=traefik` in `kube-system`                                                                           |
| `metrics-ingress`  | `api`, `worker` | ingress TCP 9090 from namespace `monitoring`                                                                                                           |
| `core-egress`      | `api`, `worker` | egress TCP 5432 to `postgres`. Egress TCP 443 to `0.0.0.0/0` except `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`, `169.254.0.0/16` |
| `postgres-ingress` | `postgres`      | ingress TCP 5432 from `api`, `worker` (both include their `migrate` initContainer) and `pgbouncer`                                                     |

**Decision**: egress to GitHub uses public IP ranges, not GitHub's published ranges. NetworkPolicy has no FQDN rule, and the GitHub ranges change.

**Assumption**: the k3s Traefik pods carry the label `app.kubernetes.io/name=traefik`. Check with `kubectl -n kube-system get pods --show-labels` before Stage 1.5. If the label differs, the API receives no traffic.

**Assumption**: the restic backup timer runs `pg_dump` through `kubectl exec` inside the postgres pod (`cluster-audit.md` §6, engine `postgres`). Exec does not pass through NetworkPolicy, so no extra rule is needed. Verify during Stage 1.5.

## 3. Resource budget and cluster fit

Source for capacity: `docs/architecture/cluster-audit.md` §2 and §8 (**Verified** on 2026-10-26). Values below are **Verified** in the manifests.

| Workload       | Replicas          | CPU req  | CPU limit | Mem req   | Mem limit | Notes                                                                                                         |
| -------------- | ----------------- | -------- | --------- | --------- | --------- | ------------------------------------------------------------------------------------------------------------- |
| api            | 1                 | 50m      | 500m      | 192Mi     | 384Mi     | `GOMEMLIMIT=64MiB`, `DB_MAX_CONNS=8`, ephemeral storage 100Mi / 1Gi                                           |
| migrate (init) | per pod start     | 20m      | 500m      | 32Mi      | 128Mi     | runs to completion before `api` or `worker` starts; lower than app requests, adds nothing to the pod sum      |
| worker         | 1                 | 50m      | 500m      | 192Mi     | 320Mi     | `GOMEMLIMIT=64MiB`, config default pool 16, `WORKER_CONCURRENCY=4`, ephemeral storage 100Mi / 1Gi             |
| pgbouncer      | 1                 | 10m      | 250m      | 16Mi      | 64Mi      | transaction pooling for the api pool only (ADR 0015), `default_pool_size=20`                                  |
| postgres       | 1                 | 100m     | 1000m     | 256Mi     | 512Mi     | `shared_buffers=64MB`, `max_connections=80`, `work_mem=2MB`, `maintenance_work_mem=32MB`, `updateStrategy: OnDelete` |
| **Total**      |                   | **210m** | 2250m     | **656Mi** | 1280Mi    |                                                                                                               |

Fit (**Verified** inputs, arithmetic here):

- Free requests before Gitorgasm: 1120m CPU, 1508Mi memory.
- After Gitorgasm: 910m CPU and 852Mi memory free (about 89% memory requested).
- During an api rollout, the surge pod adds 192Mi for a short time. The worker does not surge (`Recreate`).
- If all five KEDA scale-to-zero apps wake, free memory requests fall to about 212Mi (**Assumption** from `cluster-audit.md` §2: 128Mi each).

**Decision**: memory is the binding constraint. Do not add replicas, Redis, or NATS. Reclaim memory from other apps first if requests stay above 85% (`cluster-audit.md` §8 Proposal).

Connection budget (repository configuration, not a live deployment check): the API runtime pool has 8 connections and worker has 16. Each process has a separate system pool capped at 2; never duplicate `DB_MAX_CONNS` for the privileged pool.
The worker minimum is `WORKER_CONCURRENCY + max(2, WORKER_CONCURRENCY) + 8`. It covers both ordinary queues, scoring, administration authorization and its lock, and River.
The worker rejects a smaller pool. Sync jobs use their advisory-lock connection for SQL. River shares the worker pool.
Once `API_DATABASE_URL` points at `pgbouncer:6432`, api runtime connections share PgBouncer's 20 server connections however many api pods run.

| Mode                                                 | Calculation                   | Connection ceiling |
| ---------------------------------------------------- | ----------------------------- | ------------------ |
| Steady state, api direct                             | `(8 + 2) + (16 + 2)`          | 28                 |
| api surge pod with migration, api direct             | `2 * (8 + 2) + (16 + 2) + 3`  | 41                 |
| api surge pod with migration, api through PgBouncer  | `20 + 2 * 2 + (16 + 2) + 3`   | 45                 |
| PostgreSQL limit                                     | `max_connections`             | 80                 |

The migration pool has 3 connections. The worst case leaves at least 35 PostgreSQL slots for backups and operators; do not add replicas or increase either pool without revisiting this budget. PostgreSQL enables `log_lock_waits` and a five-minute `idle_in_transaction_session_timeout`, and writes no statement parameter values to its log (`log_parameter_max_length=0` and `log_parameter_max_length_on_error=0`). `core/internal/deploycheck` pins the memory and pool settings to the 512Mi limit.

## 4. Argo CD and change path

The Argo CD Application `gitorgasm` is registered in `upayanmazumder/cluster` (`k8s/argocd/applications/apps/gitorgasm.yaml`). Its source is this repository, `targetRevision: main`, path `deploy/argocd`. Sync is automatic with prune and selfHeal. The hashed ConfigMaps from `configMapGenerator` carry the annotation `argocd.argoproj.io/sync-options: PruneLast=true`, so a replaced ConfigMap is pruned only after the new pods are healthy. `deploy/argocd/kustomization.yaml` uses `../kustomize/overlays/production` and a ksops generator for `secrets.sops.yaml`.

The AppProject `gitorgasm` allows only this repository as a source and only namespace `gitorgasm` as a destination. Cluster-scoped kinds are limited to Namespace and PersistentVolume.

To change production, update the manifests and run `make manifests`. Open a pull request in this repository. `main` is protected and requires the `CI` check. After merge, Argo CD syncs manifest changes (polling, approximately 3 minutes). Image Updater rolls a new `latest` image in approximately 2 minutes. To roll back, revert the commit on `main`. Never apply manifests by hand.

The cluster repository keeps the Application, the AppProject, the ImageUpdater entry, node storage (`/srv/data/gitorgasm-postgres`, owned by UID/GID 70), backup targets, and DNS. Change these by pull request in the cluster repository.

**Decision**: the source of truth for source manifests is `deploy/kustomize` in this repository. CI validates changes under `deploy/` on pull requests.

**Alternative considered**: keep a production copy and the Secrets in the cluster repository (ADR 0010). Rejected. Two copies drift, and each deploy needs a manual step. See ADR 0012.

**Decision**: one image, `ghcr.io/upayanmazumder/gitorgasm/core`, for all roles. `cluster-audit.md` §4 proposed two images (`gitorgasm/api`, `gitorgasm/worker`). The code and `base/kustomization.yaml` (`images: name: gitorgasm-core`) use one image. ADR 0002 records this.

## 5. Environments

| Environment | State                                                                                                                                                        | Where                                                                                                                    |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------ |
| local       | **Verified**: `compose.yaml` (postgres:18-alpine on 127.0.0.1:55432, migrate, api, worker under profile `github`). `make up`, `make up-github`, `make smoke` | developer machine                                                                                                        |
| CI          | **Verified**: `.github/workflows/core.yml` job `test` runs `go test -race` with a `postgres:18` service container                                            | GitHub Actions                                                                                                           |
| production  | **Verified** manifests in `overlays/production`. **Deployed** from `deploy/argocd` on `main` by Argo CD (ADR 0012)                                           | namespace `gitorgasm` on node `vps`, API host `api-gitorgasm.upayan.dev`, frontend origin `https://gitorgasm.upayan.dev` |
| staging     | **Proposal**, not now                                                                                                                                        | namespace `gitorgasm-staging` on the same node                                                                           |

**Verified** (`overlays/production/config.env`): `APP_ORIGIN=https://gitorgasm.upayan.dev` and `GITHUB_OAUTH_CALLBACK_URL=https://gitorgasm.upayan.dev/api/v1/auth/callback`. The callback goes through the Vercel rewrite, so the OAuth cookie stays on the frontend origin.

Staging cost note: a second copy of the budget costs 200m CPU and 512Mi memory requests. That would leave about 484Mi free (before KEDA wake-ups). **Decision**: no staging until memory is reclaimed elsewhere. CI with a real Postgres service and the local Compose stack cover pre-merge testing. A staging environment also needs a second GitHub App registration (separate webhook URL and callback).

## 6. Image pipeline

**Verified** (`.github/workflows/image.yml`, called from `ci.yml` job `image`):

1. Job `image` runs after job `core` passes. It builds `core/Dockerfile` with buildx when core, contracts, or its workflows change. It has `contents: read` only and never pushes.
2. On a push to `main`, job `image-publish` (`.github/workflows/image-publish.yml`, environment `image-publish`, the only job with `packages: write`) logs in to GHCR with `GITHUB_TOKEN` and pushes `ghcr.io/upayanmazumder/gitorgasm/core`. Tags: `sha-<full commit SHA>` and `latest`. `VERSION` build arg = commit SHA (visible in the `app_version` log field). Provenance (`mode=max`) and SBOM are attached.
   The publish job also signs a publication attestation for the pushed digest using GitHub OIDC. Its certificate identifies `image-publish.yml@refs/heads/main`.
3. Argo CD Image Updater tracks the digest of `latest` with write-back method `argocd`. It sets the kustomize image override on the Application and makes no git commit. A push to `main` rolls api and worker in approximately 2 minutes.
4. Sigstore policy-controller verifies the signed publication attestation before core workloads start. The exact signer, repository, ref, and subject digest must match. Unsigned core images are rejected. The webhook covers namespace `gitorgasm` only and fails closed.

Postgres is outside the core-image policy. Its desired image uses the canonical registry name and digest because the admission mutator normalizes all container images. The pinned digest matches the PostgreSQL 18.7 image and prevents repeated Argo CD drift.

The cluster needs pull access to GHCR. If package visibility changes to private, add a SOPS-encrypted image pull secret in `deploy/argocd` and reference it in both Deployments before a rollout; otherwise image pulls fail. Risk R20 in `risk-register.md` tracks availability. Settings that files cannot enforce (environment branch rule, GHCR package access, workflow review, provenance at deploy time) are listed in `image-publish-gate.md`.

## 7. Secrets

**Verified** (`deploy/kustomize/README.md`, `base/api.yaml`, `base/postgres.yaml`): `deploy/argocd/secrets.sops.yaml` holds two Secrets, encrypted with SOPS and age to the two cluster recipients (root `.sops.yaml`). Only the Argo CD repo-server decrypts them.

| Secret               | Keys                                                                                                                                                                          | Used by                                                                                                                                                  |
| -------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `gitorgasm-core`     | owner `DATABASE_URL` for migration; required release additions `API_DATABASE_URL`, `WORKER_DATABASE_URL`, `SYSTEM_DATABASE_URL`; token key/keyring and GitHub App credentials | Each container references only the keys it reads ([table](../../deploy/kustomize/README.md#secrets)); API/worker map their runtime DSN to `DATABASE_URL` |
| `gitorgasm-postgres` | `POSTGRES_PASSWORD`                                                                                                                                                           | postgres                                                                                                                                                 |

Non-secret values are generated from `base/config.env` and merged from `overlays/production/config.env` into the hashed ConfigMap `gitorgasm-core`.

Never put secret values in this repository. Compose uses local development values only.

The new role passwords and encrypted DSNs are an explicit operator release
prerequisite, not a claim of live provisioning. Follow the reviewed
[role/bootstrap procedure](../../deploy/kustomize/README.md#secrets) and commit
only SOPS-encrypted values. Startup rejects owner/bypass/superuser runtime roles;
never work around missing credentials by reusing the migration DSN.
The API/worker source manifests add a UID/GID-65532 private `/tmp` emptyDir
(1 GiB) for mode-0600 coherent scoring input. The worker and API unlink each input
as soon as it is created and pass its open descriptor to the scorer. Root filesystems
remain read-only. These manifest changes require a pull request and were not
applied to a live cluster.

One budget function in `core/internal/scorer/budget.go` sizes the scorer of the
worker and the API. It leaves a tenth of the container limit (at least 12 MiB)
unassigned and gives the Go soft target its `GOMEMLIMIT`. Per scorer slot it
reserves 4 MiB plus nine times the input for the Rust child, one input size for
the file cache, and one input size for the output that Go reads, which is also
the output limit. Go reads the output in fixed 1 MiB chunks and joins them once,
after the child has exited, so a growing output is never copied while the child
runs. Go passes the input cap to Rust.

The 320 MiB worker runs one calculation at a time with `GOMEMLIMIT=64MiB`. It
keeps the default board while it calculates the public board, so its budget holds
one more output: the input and output caps are about 18 MiB. The API runs two
calculations at once from `API_MEMORY_LIMIT_BYTES` (384 MiB by default). Each
slot keeps at least 12 MiB of input.

A `GOMEMLIMIT` that leaves less than the 12 MiB minimum, such as an older setting
that reaches a new image first, does not stop either process: it lowers its own
Go target until the minimum fits and logs one warning with both values. An API
that still has `GOMEMLIMIT=256MiB` lowers it to about 74 MiB this way. Only a
container limit that cannot fit the minimum above a 32 MiB Go target stops the process.

An input or output above its cap is not retried: scoring jobs and public reports
are canceled, and a score query or export gets 422 `period_too_large`.

Measured in a memory cgroup without swap, with the largest allowed input, a Go
process that holds 18 MiB (worker) or 30 MiB (API) of other live memory, and
two queries at once in the API: the worker peaked at 102 MiB (realistic
activity), 167 MiB (one contributor and repository per event, output limit
reached) and 248 MiB (team definitions only) of 320 MiB; the API peaked at
137 MiB, 227 MiB and 316 MiB of 384 MiB. No run reached the limit.

## 8. Migration coordination

**Verified**: the `migrate` role applies goose migrations and then River migrations, and exits (`main.go` `runMigrate`, `internal/db/db.go`). One session advisory lock covers the whole run, so a second pod waits up to 10 minutes for the first (`data-architecture.md` §2). It opens a pool of 3 connections.

**Verified** (`base/api.yaml`, `base/worker.yaml`): `migrate` runs as an initContainer on the `api` and `worker` Deployments. Each app container starts only after migrations succeed. If a migration fails, the new pod stays in `Init:Error`. For `api`, the old ReplicaSet keeps serving because its rollout uses `maxUnavailable: 0`. For `worker`, the old pod has already stopped (`Recreate`), so no worker runs until a release whose migration succeeds (see Worker ordering below). The migration lock makes overlapping pods during a rollout safe.

**Alternative considered**: an Argo CD `PreSync` hook Job. Rejected for now. The hook runs on every sync, also when only the worker changes, and failed hook Jobs need manual cleanup. Revisit if migrations become long-running.

**Worker ordering**: a new worker pod starts only after its own `migrate` initContainer succeeds, so it never runs ahead of the schema it needs. The worker rollout uses `Recreate`, so the new worker pod is created only after the old pod has terminated, and while it waits for the migration lock or stays in `Init:Error` after a failed migration, no worker runs and jobs wait in the queue. Rule for all schema changes: expand → deploy → contract. A migration must stay compatible with the previous binary for one release, because the previous worker and api keep running against the new schema until they are replaced.

## 9. Rollout and rollback

- `api` (**Verified**): `RollingUpdate`, `maxSurge: 1`, `maxUnavailable: 0`, `revisionHistoryLimit: 5`. The startup and readiness probes gate traffic. `terminationGracePeriodSeconds: 40`: a 5 s `preStop` drain, `SHUTDOWN_TIMEOUT` (25 s), a separate 5 s trace flush and 5 s margin.
- `worker` (**Verified**): `Recreate`, so the new pod is created only after the old one has terminated and two workers never run at once. A rolling update with `maxSurge: 0` would not ensure this, because Kubernetes does not count a terminating pod, which can still run jobs for its grace period. `terminationGracePeriodSeconds: 40`, so a rollout pauses jobs for up to that long plus the new pod's start.
- `postgres` (**Verified**): `terminationGracePeriodSeconds: 60` for a clean shutdown.
- Graceful shutdown (**Verified** `main.go` `serve`): on SIGTERM the process stops HTTP servers, then stops River (`client.Stop`) within `SHUTDOWN_TIMEOUT` (`25s` in the ConfigMap). The api then flushes traces in its own 5 s after that deadline. Both grace periods are longer than 25 s.
- Rollback: revert the commit on `main`. For an image, revert the code commit so that CI pushes a new `latest`. Because of expand/contract, the previous binary must work on the new schema. Never roll back with a down migration in production.

## 10. Autoscaling

**Decision**: no HPA and no KEDA for Gitorgasm now. There is one node and 996Mi free memory requests. A second api or worker replica gives no node-failure protection.

**Proposal** (Stage 6): if job backlog grows, scale the worker with a KEDA `postgresql` trigger on `river_job` available count, min 1, max 2, with `ignoreDifferences` on `/spec/replicas` (`cluster-audit.md` §8).
