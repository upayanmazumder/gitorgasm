# AGENTS.md: Gitorgasm

Guide for coding agents and new engineers. Read [CONTRIBUTING.md](CONTRIBUTING.md) first.

## Layout

| Path                            | What it is                                                                                                                                                                                                  |
| ------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `core`                          | Go module. One binary, three roles: `gitorgasm api`, `gitorgasm worker`, `gitorgasm migrate`.                                                                                                               |
| `core/internal/config`          | Environment loading and validation. All variables are documented in `.env.example`.                                                                                                                         |
| `core/internal/db`              | pgx pool, goose migrations (`migrations/`), River migrations.                                                                                                                                               |
| `core/internal/github`          | Narrow GitHub REST client. Every endpoint was checked against the pinned REST description.                                                                                                                  |
| `core/internal/store`           | All SQL (sqlc: edit `queries/*.sql`, run `make generate`).                                                                                                                                                                                                  |
| `core/internal/jobs`            | River jobs: `sync_installation`, `process_webhook`, `reconcile_installations`.                                                                                                                              |
| `core/internal/httpapi`         | HTTP handlers and middleware. The contract is `contracts/openapi/v1.yaml`.                                                                                                                                  |
| `core/internal/testdb`          | Gives each test an isolated, migrated database.                                                                                                                                                             |
| `web`                           | Next.js frontend (Vercel). It has its own `AGENTS.md`.                                                                                                                                                      |
| `DESIGN.md`                     | Global visual identity, voice, typography, motion, and token-migration guide for UI work.                                                                                                                   |
| `scoring`                       | Rust crate and `score` binary: contributor, repository, and team scoring. The worker runs the binary as a local process. `scoring/tests/golden` holds legacy fixtures that no test reads. Do not edit them. |
| `deploy/kustomize`              | Kubernetes base and production overlay.                                                                                                                                                                     |
| `deploy/argocd`                 | Argo CD entry point: production overlay plus SOPS-encrypted Secrets (ksops).                                                                                                                                |
| `docs/architecture`, `docs/adr` | Architecture, audits, decisions.                                                                                                                                                                            |
| `tests/performance/lang-bench`  | Go vs Rust benchmark harness and recorded results.                                                                                                                                                          |

## Commands

```bash
make up        # local stack
make test      # all tests (needs Docker)
make lint      # all linters
make verify    # what CI runs
make manifests # render and validate Kubernetes manifests
```

## Rules

- GitHub behavior must be verified against docs.github.com or the pinned REST description (`github/rest-api-description` v2.1.0). Do not invent endpoints, fields, permissions, or webhook events. If you cannot verify a fact, stop and report it.
- Every org-scoped query must join `session_installations`, the grants of the requesting session. Return 404, not 403, for organizations the caller cannot access. Bind user transactions with a `store.Principal`.
- Jobs that follow a data change use `InsertTx` in the same transaction.
- A sync pass may mark rows deleted only after every page succeeded.
- Never log or commit tokens, cookies, webhook payloads, or data exports.
- Change the contract together with handlers. Tests enforce the contract. `contracts/openapi/v1.yaml` indexes the per-domain files in `paths/` and `components/`. Add an index entry for every new path or component (see CONTRIBUTING.md).
- Do not add a new service, database, or broker without an ADR.
- Production deploys from `main` of this repository through Argo CD. Change `deploy/` only by pull request. Never apply manifests to the live cluster by hand. Put Secrets only as SOPS-encrypted files in `deploy/argocd`.
