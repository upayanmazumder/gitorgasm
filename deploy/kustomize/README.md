# Kubernetes manifests

- `base/`: environment-neutral resources. Namespace `gitorgasm` (Pod Security `restricted` enforced), ConfigMap `gitorgasm-core` (generated from `config.env`), PostgreSQL StatefulSet (`updateStrategy: OnDelete`), `api` Deployment (`RollingUpdate`) and `worker` Deployment (`Recreate`), both with a `migrate` init container, `pgbouncer` Deployment (transaction pooler for the api, ADR 0015), NetworkPolicies (default deny).
- `overlays/production/`: the single-node k3s cluster. It pins pods to node `vps`, binds PostgreSQL to a static Retain PV on `/srv/data/gitorgasm-postgres`, adds the Ingresses for `api-gitorgasm.upayan.dev` (`api` for `/v1` and `/v2`, `webhook` for `/webhooks/github` with Traefik request buffering), and merges the frontend origin from its own `config.env`.

Validate with `make manifests`. It renders `deploy/argocd` with `scripts/ksops-stub.sh` standing in for ksops (Secrets get `placeholder` values, nothing is decrypted), then runs kubeconform and kube-linter (`deploy/kube-linter.yaml`). CI does the same in `.github/workflows/manifests.yml`.

## Configuration

Non-secret settings are in `base/config.env` and `overlays/production/config.env`. The variable names are the names that `core/internal/config/config.go` reads. Kustomize adds a content hash to the ConfigMap name, so a changed value rolls the pods that use it.

The api sets `DB_MAX_CONNS=8` in `base/api.yaml`. The worker uses the config default, which is also the minimum: `WORKER_CONCURRENCY + max(2, WORKER_CONCURRENCY) + 8` (16 at concurrency 4). Never put `DB_MAX_CONNS` in `config.env`; the worker would inherit it and refuse to start. The GitHub queue shares its allocation with repository collection. The repository queue uses at most two slots.

The `migrate` init container of the api and of the worker runs goose, then River's migrations; one advisory lock serializes them. Existing production databases already have goose version 1 (`core/internal/db/migrations/00001_core.sql`); new releases apply `00002_schema_hardening.sql` and `00003_concurrent_indexes.sql` forward, then later versions in order. Never replace or renumber version 1. If a migration fails, the new pods do not start. The old api replica continues serving, but the old worker has already stopped (`Recreate`), so no worker runs and jobs wait until a release whose migration succeeds; do not run a down migration in production.

API and worker retain read-only root filesystems. Their private `/tmp` emptyDir
(1 GiB, writable by UID/GID 65532) holds mode-0600 scoring input only while a
calculation runs; input is removed on success, failure or cancellation. This
releases the coherent database snapshot before subprocess execution without
buffering an unbounded installation in Go memory.

## Secrets

`deploy/argocd/secrets.sops.yaml` holds two Secrets, encrypted with SOPS and age to the two cluster recipients in the root `.sops.yaml`. The ksops generator in `deploy/argocd` adds them. Only the Argo CD repo-server decrypts them. `deploy/argocd/check-encrypted.sh` (run by `make manifests` and CI) fails if a value is not `ENC[...]`.

The following are **required release keys**, not a claim that production has been
provisioned. Add missing values only through a reviewed SOPS-encrypted change:

| Secret               | Required keys                                                                                                                                                                                                                                                        |
| -------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `gitorgasm-core`     | owner `DATABASE_URL`, `API_DATABASE_URL`, `WORKER_DATABASE_URL`, `SYSTEM_DATABASE_URL`, `TOKEN_ENCRYPTION_KEY`, `GITHUB_APP_ID`, `GITHUB_APP_SLUG`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `GITHUB_PRIVATE_KEY`, `GITHUB_WEBHOOK_SECRET`, `GITHUB_PUBLIC_TOKEN` |
| `gitorgasm-postgres` | `POSTGRES_PASSWORD`                                                                                                                                                                                                                                                  |

Each container references only the keys it reads, one `secretKeyRef` per key; none uses `envFrom` on a Secret.
`core/internal/deploycheck` (`container_secrets_test.go`) fails when a manifest and `core/internal/config` disagree.

| Container                       | Keys of `gitorgasm-core`                                                                                                                                                                                                                                                                                            |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `migrate` (api and worker init) | owner `DATABASE_URL`                                                                                                                                                                                                                                                                                                |
| `api`                           | `API_DATABASE_URL` as `DATABASE_URL`, `SYSTEM_DATABASE_URL`, `TOKEN_ENCRYPTION_KEY`, the six `GITHUB_*` App keys; optional `TOKEN_ENCRYPTION_KEY_VERSION`, `TOKEN_ENCRYPTION_KEY_PREVIOUS`, `VAPID_PUBLIC_KEY`, `ADMIN_GITHUB_IDS`                                                                                  |
| `worker`                        | `WORKER_DATABASE_URL` as `DATABASE_URL`, `SYSTEM_DATABASE_URL`, `TOKEN_ENCRYPTION_KEY`, `GITHUB_APP_ID`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `GITHUB_PRIVATE_KEY`, `GITHUB_PUBLIC_TOKEN`; optional `TOKEN_ENCRYPTION_KEY_VERSION`, `TOKEN_ENCRYPTION_KEY_PREVIOUS`, `VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY` |
| `userlist` (PgBouncer init)     | `API_DATABASE_URL`                                                                                                                                                                                                                                                                                                  |
| `pgbouncer`, `postgres`         | none (`postgres` reads `POSTGRES_PASSWORD` from `gitorgasm-postgres`)                                                                                                                                                                                                                                               |

The api needs `GITHUB_WEBHOOK_SECRET` (webhook signatures), `GITHUB_APP_SLUG` (install link), the VAPID public key (served to browsers) and `ADMIN_GITHUB_IDS`. It learns whether public reports are on from the plain setting `PUBLIC_REPORTS_ENABLED` in the ConfigMap, not from the token. The worker needs the OAuth client to refresh user tokens, the public token to collect public reports, and the VAPID key pair to send Web Push. `GITHUB_OAUTH_CALLBACK_URL` and `VAPID_SUBJECT` are not secret and stay in the shared ConfigMap.
A new Secret key reaches no container until its manifest references it. An optional key may be absent.
A required key that is missing keeps the pod in `CreateContainerConfigError`. The previous api pod keeps serving; the previous worker has already stopped, so no worker runs until the key exists.
Both use `SYSTEM_DATABASE_URL` only through narrow privileged store constructors.
Provision nonowner `gitorgasm_api` / `gitorgasm_worker` NOBYPASSRLS and separate
nonowner `gitorgasm_system` BYPASSRLS with the reviewed bootstrap SQL before
rollout. Supply LOGIN passwords through the bootstrap environment, not literals.
The authorized provisioning connection must support role administration and
transaction-local credential-log suppression. Never grant runtime role
memberships or owner credentials to bypass startup validation.

Production provisioning and these encrypted DSNs remain an operator release
prerequisite. No live cluster changes or plaintext production secrets are part of
this implementation. Local-only defaults are in Compose; full setup is in
[local development](../../docs/local-development.md#runtime-database-roles).

## Image

`base/kustomization.yaml` sets the tag `latest`. `.github/workflows/image.yml` only builds. On a push to `main`, the `image-publish` job of `.github/workflows/ci.yml` runs `image-publish.yml` after the core, image and selected scoring jobs pass: it pushes `ghcr.io/upayanmazumder/gitorgasm/core:sha-<full commit SHA>`, signs and attests it, then moves `latest` to that digest only when the commit descends from the revision `latest` has ([image publish gate](../../docs/architecture/image-publish-gate.md)). Argo CD Image Updater tracks the digest of `latest` with write-back method `argocd`. It sets the image override on the Application and makes no git commit. To roll back an image, revert the code commit on `main`. CI then pushes a new `latest`.

Production PostgreSQL stays on major version 18. Dependabot ignores only `library/postgres`
Docker semver-major updates; minor and digest updates remain enabled. A major upgrade needs
an explicit data-migration change, not just an image bump. Keep local Compose volumes on
their initialized major version; the production recovery does not change Compose.

If an incompatible server never opened the retained data directory, recover by restoring
the last compatible image through a reviewed, green PR. Preserve PGDATA, UID/GID, PVC/PV,
and mount paths; never initialize or restore over production to fix image incompatibility.
After Argo CD syncs, verify the StatefulSet template is the compatible image. If OrderedReady
rollback leaves `postgres-0` on the failed image, an authorized operator may delete only
that stuck Pod once; never delete storage. Require PostgreSQL, API, and worker Ready,
unchanged PVC UID/PV binding, and application `401 unauthenticated` from both public
`/v1/me` paths. Then verify a fresh complete class-A snapshot locally and offsite and run
the existing scratch restore drill. See the [StatefulSet rollback guidance](https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/#forced-rollback).

## Changing a Secret value

Containers read their `gitorgasm-core` keys once at start. A merge that only changes `deploy/argocd/secrets.sops.yaml` syncs the Secret but does not restart them, so the new value is not seen. After Argo CD reports the sync, an operator restarts every Deployment whose containers read the changed key (table under [Secrets](#secrets)) and waits for each rollout. For the keys both read (`SYSTEM_DATABASE_URL`, the token keys, `GITHUB_APP_ID`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `GITHUB_PRIVATE_KEY`, `VAPID_PUBLIC_KEY`) and for the owner `DATABASE_URL` of the `migrate` init containers, that is `kubectl -n gitorgasm rollout restart deploy/api deploy/worker`. `GITHUB_APP_SLUG`, `GITHUB_WEBHOOK_SECRET` and `ADMIN_GITHUB_IDS` reach only the api; `WORKER_DATABASE_URL`, `GITHUB_PUBLIC_TOKEN` and `VAPID_PRIVATE_KEY` reach only the worker, which stops before its new pod starts. `API_DATABASE_URL` also reaches PgBouncer; see the rotation steps below. Verify the change took effect, for example that a new public report completes after changing `GITHUB_PUBLIC_TOKEN`. `reports_enabled` in `GET /v1/public/organizations/{login}` follows `PUBLIC_REPORTS_ENABLED`, so set it to `false` when the Secret has no public token.

### Rotating the api database password

PgBouncer's `userlist` init container copies the api credentials from `API_DATABASE_URL` into a memory volume when its pod starts. Neither a Secret sync nor an api restart rewrites that file, and PgBouncer's TCP probes stay green while it holds a retired password. Rotate in one window:

1. Set the new password on `gitorgasm_api` in PostgreSQL and write the same password into `API_DATABASE_URL` with `sops`. Merge and wait for the Argo CD sync.
2. `kubectl -n gitorgasm rollout restart deploy/pgbouncer` and wait for the rollout, so the new pod writes a fresh `userlist.txt`.
3. `kubectl -n gitorgasm rollout restart deploy/api` and wait for the rollout.
4. Accept the rotation only on a fresh authenticated connection as the api role: a new api pod must report Ready on `/readyz` (it pings the database through its own pool), and a public request that reads the database, such as `GET /v1/public/organizations/{login}`, must succeed. PgBouncer's readiness is not proof.
5. Check that the retired password no longer authenticates as `gitorgasm_api`, directly or through PgBouncer.

Between steps 1 and 3, new api connections may fail; existing pooled connections keep working. The worker and system passwords have no PgBouncer copy: change the role password and its DSN, then restart the Deployments that read that key.

## Network

The NetworkPolicies allow only these paths. Every other path is denied.

- DNS to `kube-system/kube-dns` (UDP and TCP 53) from every pod.
- Traefik (`kube-system`, label `app.kubernetes.io/name=traefik`) to `api` on TCP 8080.
- Namespace `monitoring` to `api` and `worker` on TCP 9090.
- `api` and `worker` to `postgres` on TCP 5432, and to public IPv4 addresses on TCP 443 (GitHub).
- `api` to `pgbouncer` on TCP 6432, and `pgbouncer` to `postgres` on TCP 5432.
- Public HTTP ingress exposes `/v1`, `/v2` and exact `/webhooks/github`; probes and metrics remain private.

An OTLP collector inside the cluster is not reachable. Add an egress rule before you set `OTEL_EXPORTER_OTLP_ENDPOINT`.

## PostgreSQL changes and PgBouncer

The StatefulSet uses `updateStrategy: OnDelete`, so a merged change to `postgres.yaml` does not restart the database. In a quiet window an operator runs `kubectl -n gitorgasm delete pod postgres-0` once, then checks the new settings (for example `SHOW max_connections`). Argo CD never deletes or prunes the StatefulSet (`Delete=false,Prune=false`).

PgBouncer reads the api credentials from `API_DATABASE_URL`. The api uses it once that DSN's host is `pgbouncer:6432` (a `sops edit` of `deploy/argocd/secrets.sops.yaml`); until then PgBouncer is idle. The worker always connects to `postgres` directly.

## Deployment

Argo CD Application `gitorgasm` (registered in `upayanmazumder/cluster`) reads `deploy/argocd` from `main` of this repository. Sync is automatic with prune and selfHeal. Generated ConfigMaps carry `PruneLast=true`, so Argo CD deletes a replaced one only after the rest of the sync is healthy; an old pod that restarts during a failed rollout still finds its ConfigMap. The first deploy was `upayanmazumder/cluster#77`. Status and open items are in `docs/architecture/implementation-roadmap.md` (Stage 1.5). The decision is ADR 0012.

To change production:

1. Change the manifests here and run `make manifests`.
2. Open a pull request in this repository. Wait for the `CI` check and review.
3. Merge to `main`. Argo CD syncs manifest changes in approximately 3 minutes. A new image rolls api and worker in approximately 2 minutes.
4. To roll back, revert the commit on `main`.
5. Never apply manifests to the live cluster by hand.

To edit a secret, run `sops deploy/argocd/secrets.sops.yaml`. You need one of the age keys. Commit only the encrypted file.

The first deploy needed these steps. A rebuild of the node needs them again:

1. Create `/srv/data/gitorgasm-postgres` on the node, owned by UID/GID 70.
2. Add the Argo CD Application, the `gitorgasm` AppProject, and the ImageUpdater entry in the cluster repository.
3. Make the GHCR package readable by the cluster. The package is public.
4. Add a restic backup target for a `pg_dump` of the database.
