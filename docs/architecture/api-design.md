# API design

Contract: `contracts/openapi/v1.yaml` (OpenAPI 3.0.3). Implementation: `core/internal/httpapi`.

Labels: **Verified** (file path or command), **Assumption**, **Decision**, **Alternative considered**, **Planned**.

## 1. Principles

**Decision** (decisions item 6):

1. Public API = REST + JSON over HTTPS. No public GraphQL API.
2. The OpenAPI file is the contract. Code follows the contract. A contract change and a code change ship in the same pull request.
3. Integration tests validate each request before dispatch and each real response against the contract. A negative test names why its request fails: `doInvalid` for a request that the contract rejects, which the harness checks, or `doRefused` for one that only a server rule refuses, such as a repeated query parameter. **Verified**: `core/internal/httpapi/integration/test_helpers_test.go`.
4. Resources are nouns under `/v1`. Organizations are addressed by GitHub login (`/v1/organizations/{login}`). Login match is case-insensitive (`lower(a.login) = lower($2)` in `tenancy.AccessibleInstallation`).
5. Inaccessible and unknown organizations both return 404 `organization_not_found`. This prevents tenant enumeration. **Verified**: `httpapi/internal/access/organization.go` `ResolveOrganization`.
6. Long work is asynchronous. The API enqueues a job and returns `202`. **Verified**: `POST /v1/organizations/{login}/sync`.
7. Field names are `snake_case`. Timestamps are RFC 3339 UTC strings. GitHub ids are `int64` and named `github_id`. Internal ids are not exposed (`SessionUser.UserID` has `json:"-"`).

**Alternative considered**: GraphQL for the frontend. Rejected: extra attack surface (query cost, introspection), and the UI needs a small fixed set of views.

## 2. Endpoints (current)

**Verified**: routes in `httpapi/routes.go` `routes`.

| Method and path                              | Auth              | Success   | Purpose                            |
| -------------------------------------------- | ----------------- | --------- | ---------------------------------- |
| `GET /healthz`                               | none              | 200       | liveness, no dependencies          |
| `GET /readyz`                                | none              | 200 / 503 | ready only when PostgreSQL answers |
| `GET /v1/auth/login`                         | none              | 302       | sign in / refresh grants / GitHub Setup URL |
| `GET /v1/auth/callback`                      | none              | 302       | refresh grants, create session, redirect to `/organizations` |
| `GET /v1/auth/install`                       | none              | 302       | redirect to App install page       |
| `POST /v1/auth/logout`                       | cookie (optional) | 204       | delete session and clear pending OAuth |
| `GET /v1/me`                                 | session           | 200       | current user                       |
| `GET /v1/organizations`                      | session           | 200       | accessible organizations           |
| `GET /v1/organizations/{login}/repositories?q=&sort=&order=&visibility=&kind=&page=&per_page=` | session | 200 | literal substring search, sort and filters, numbered pages with totals |
| `POST /v1/organizations/{login}/sync`        | session           | 202       | queue a repository sync            |
| `GET /v1/organizations/{login}/sync` | session | 200 | metadata and directory status, contribution collection, scoring, and publication progress |
| `GET /v1/organizations/{login}/access` | session | 200 / 502 / 503 | live grants, subscriptions and feature requirements |
| `POST /webhooks/github`                      | HMAC              | 202       | GitHub webhook inbox               |
| `GET /v1/organizations/{login}/scores` | session | 200 / 503 | last successful default boards with freshness |
| `POST /v1/organizations/{login}/scores/query` | session | 200 | coherent period/filter/rules calculation |
| `POST /v1/organizations/{login}/scores/export?view=` | session | 200 | every selected score row as RFC4180 CSV |
| `GET /v1/organizations/{login}/analytics/overview` | session | 200 | real event counts and published directory totals |
| `GET /v1/organizations/{login}/contributors/{userID}` | session | 200 | stable-ID contributor totals and repository pages |
| `GET /v1/organizations/{login}/contributors/{userID}/heatmap` | session | 200 | 365 zero-filled UTC activity dates |

### Analytics, exports and repository browsing

Analytics bounds are half-open UTC. Omitted end uses full-organization
`last_ingested_at`, not wall-clock time or scoped `data_as_of`; overview/profile
default to the preceding 30 days. Counts include bot and zero-point events and
exclude deleted repositories. Directory counts come from published mirrors.
Profile IDs are exact positive GitHub IDs, not login patterns. Repository pages
bind installation, contributor and bounds and have no hidden 1,000-row cap.

Heatmap `end` is an RFC3339 timestamp whose UTC date is included; the default is
the last fully covered date before ingestion's exclusive end. Anchored heatmaps
always contain 365 dates. Before any full coverage, omitted anchors return
`state.pending=true`, null bounds and no invented buckets. State exposes both
coverage timestamps, input version, pending work, generations and freshness.
Malformed/repeated/unknown parameters, invalid IDs and zero/reversed bounds return
`400 invalid_query`.

Score queries publish half-open UTC bounds. An explicit leap-second bound is
shown as the start of the next whole second so the displayed interval matches
the ordinary timestamps included in the score.

CSV uses the same validated calculation, active rules, readiness, timeout and
generation guard as JSON queries. `view` is contributors (default), repositories
or teams. Identity is stable user ID, qualified repository name or team slug;
name is login, qualified repository name or team display name. Category columns
are breakdown points, not event counts; non-team `memberCount` is empty. Output
uses CRLF, attachment `gitorgasm-<view>.csv`, and every selected row. Text beginning
with `=`, `+`, `-`, `@`, tab, CR or LF gains an apostrophe; numeric points and
penalties remain numbers.

Repository `q` is trimmed/lowercased, at most 100 Unicode characters, and rejects
controls or malformed UTF-8. Percent, underscore and backslash are literal LIKE
characters. Qualified names contain repository names, so one full-name trigram
predicate covers both. Search does not introduce fuzzy cutoffs or similarity
ordering. Cursors bind normalized query and installation; mismatches return
`400 invalid_cursor`, while grant loss remains 404.

### Live access and synchronization

Granted members can inspect access; a live installation identity check precedes
persisting permissions, events and `checked_at`. Outages never return cached
values as a live success. Permission ranks are `read < write < admin`.
Metadata read enables metadata sync; contents/pull requests/issues read enable
ingestion; Members read enables team scores; Members write enables People.
Suspension disables capabilities. Subscription requirement rows diagnose
incremental delivery independently of permission-based read capabilities.

Sync states are `never`, `queued`, `running`, `succeeded` and `failed`.
Queued/running require a live matching River job; abandoned attempts become
`failed/interrupted` without repairing data on GET. Requested/start/finish/success
timestamps remain distinct, failed attempts preserve the last success, and
`error` is a fixed code, never upstream text. Metadata success does not claim
completed directory or contribution coverage. A request joins a sync or People
job that has not started yet; a running or completed pass cannot absorb it.



## 3. Error contract

**Verified**: one body shape for every error (`httpapi/response`, schema `Error` in the contract):

```json
{
  "error": {
    "code": "organization_not_found",
    "message": "organization not found",
    "request_id": "…"
  }
}
```

- `code` is stable and machine-readable. Clients branch on `code`, never on `message`.
- `message` is for humans. It never contains upstream GitHub bodies (`githubError` maps upstream failures to fixed messages).
- `request_id` equals the `X-Request-Id` response header. An inbound `X-Request-Id` that matches `^[A-Za-z0-9._-]{8,64}$` is reused. Else `observability.RequestID` generates one.

Codes in use. **Verified** in HTTP handlers and `httpapi/response`:

| Code                     | HTTP                | Where                        |
| ------------------------ | ------------------- | ---------------------------- |
| `internal`               | 500                 | `response.InternalError`, `observability.Recoverer` |
| `github_not_configured`  | 503                 | `requireGitHub`              |
| `origin_rejected`        | 403                 | `security.CheckOrigin`                |
| `unauthenticated`        | 401                 | `authed`                     |
| `oauth_state_missing`    | 400                 | `callback`                   |
| `oauth_state_mismatch`   | 400                 | `callback`                   |
| `oauth_denied`           | 400                 | `callback`                   |
| `github_rate_limited`    | 503 + `Retry-After` | `githubError`                |
| `github_auth_failed`     | 400                 | `githubError`                |
| `github_unavailable`     | 502                 | `githubError`                |
| `organization_not_found` | 404                 | `resolveOrg`                 |
| `invalid_page`           | 400                 | `paging.WriteError`          |
| `invalid_cursor`         | 400                 | administration directories   |
| `payload_too_large`      | 413                 | `webhook`                    |
| `invalid_signature`      | 401                 | `webhook`                    |
| `invalid_delivery`       | 400                 | `webhook`                    |
| `invalid_payload`        | 400                 | `webhook`                    |

**Decision** (rules for new codes): `snake_case`, noun first where possible, one code per distinct client action. Add the code to this table in the same pull request.

Known contract gaps (**Verified** by comparing the contract with code):

- The shared `default` describes the generic error shape. The integration harness requires an explicit response for each status it sees and checks that a 304 has no body and includes its required headers (`ETag`, `Cache-Control`, and `Vary`).
- `GET /v1/auth/callback` returns JSON errors to the browser. **Planned** (Stage 2): redirect to a frontend error page with the `code` as a query parameter.

## 4. Pagination

ADR 0016 replaced the keyset cursor on stored lists. **Verified** (`contracts/openapi/components/common.yaml`, `core/internal/httpapi/internal/paging`):

- Stored lists take a one-based `page` (at most 1,000,000) and `per_page` of 10, 25, 50 or 100. Other values return 400 `invalid_page`.
- The response is `{"data": [...], "page": {"page", "per_page", "total_items", "total_pages"}}`. A page past the end returns empty `data` with the true totals.
- Order is stable inside one snapshot: each sort ends with the row's ID as a tie-break. Two separate page requests can still see a list that changed between them.
- `GET /v1/organizations` returns the whole list in `data`, ordered by login, without a `page` object.
- Live GitHub directories under administration (`users`, `teams`) keep an opaque `cursor`; `next_cursor` is null on the last supported page, and a cursor from another request returns 400 `invalid_cursor`.

## 5. Filtering and sorting

**Verified** (`contracts/openapi/paths/organizations.yaml`, `core/internal/httpapi/internal/query`):

- Filters are query parameters named after the field, for example `?visibility=private&kind=source`.
- Text search `?q=` is a literal, case-insensitive substring match; `%`, `_` and the escape character match themselves.
- Sorting uses `sort` and `order` (`asc`, `desc`). Each sort ends with the row's ID, so equal keys keep a stable order.
- Unknown filter or sort values return 400 `invalid_filter` / `invalid_sort`. The server never ignores an unknown value silently.

## 6. Versioning

- **Verified**: path version `/v1`.
- **Decision**: additive changes (new fields, new endpoints, new optional parameters, new error codes) stay in `v1`. Clients must ignore unknown fields.
- A breaking change (remove or rename a field, change a type, change meaning) needs `/v2` for the affected resources. Run `v1` and `v2` in parallel until the frontend migrates.
- The frontend is the only client now. **Decision**: deprecation window = one frontend release after `v2` ships.

## 7. Validation

**Verified** now:

- Path and query parameters are parsed and range-checked in handlers (`page`, `per_page`, `sort`, filters, directory `cursor`).
- Webhook body: size cap, signature, required headers, JSON parse.
- Response shapes are validated against the contract in tests (`additionalProperties: false` on response schemas).

**Decision** for request bodies (Stage 4): decode with `json.Decoder.DisallowUnknownFields`, cap body size per route, validate GitHub logins with GitHub's login rules before any GitHub call, and return 400 `invalid_request` with a `details` array of `{field, problem}`. **Planned**: add `details` as an optional property of `Error` in `v1` (additive).

## 8. Idempotency

**Verified** now:

- `POST …/sync`: a repeated request while a sync is queued or running returns the same `job_id` with `duplicate: true`.
- `POST /webhooks/github`: primary key on `X-GitHub-Delivery`.
- `POST /v1/auth/logout`: deleting a missing session is a no-op.

Administration submission and plan confirmation require one UUID
`Idempotency-Key`, scoped to actor/installation/key. Canonical fingerprints bind
mode, ordered typed targets, team/role and payload; confirmation also binds the
immutable plan ID. Identical replay returns the same durable receipt/job,
including an existing execution after its plan expires. Changed intent returns
`409 idempotency_conflict`. Operation, targets, job attachment and request/confirm
audit commit together. There is no separate response-cache/idempotency table.
An uncertain external write is never automatically replayed.

## 9. Operations, status and cancellation

The complete contract is in [organization administration](organization-administration.md#http-contract).
Operation routes use `/v2/organizations/{login}/administration/operations`;
capabilities, owner-readable directories and audit remain v1. Old v1 operation
routes are removed without aliases. Submit supports required `mode=plan|execute`;
confirming a ready one-hour plan creates a new execution bound to the current
original actor's session and repeats every precheck.

States are `queued`, `running`, `planning`, `ready`, `completed`, `interrupted`.
Ready is terminal for a plan job, not permission to write. Generic targets retain
kind/ref, nullable login, predictions and returned resource identity. Cancellation
stops queued/remaining work but never claims an in-flight call did not happen.
First durable terminal target transitions and audits commit atomically.
Receipts are actor/tenant scoped; Owner audit reads may include other actors in
the same tenant. No generic job endpoint is exposed; metadata sync retains its
existing `job_id` response.

## 10. Server-Sent Events

`GET /v2/.../operations/{id}/events` sends `event: receipt` with bare full receipt
JSON immediately, then only on change; ready/terminal snapshots end with
`event: end`. Reconnect sends current state, ignoring Last-Event-ID. The handler
polls once per second, emits 15-second heartbeats, rechecks exact session/grant/
live Owner every 15 seconds and caps transport at 15 minutes. Idle waits hold no
pool connection. Per-frame deadlines preserve ordinary server timeouts. A closed
stream does not cancel work. Keep normal receipt polling as fallback for proxy
buffering, failed streaming or unsupported transports.

## 11. TypeScript client

The frontend reuses `web/src/api/request.ts` with feature-local Zod schemas and
TanStack query hooks. Operation requests/readers use the v2 wire model and query
namespace; capabilities/directories remain v1. Runtime validation rejects
malformed responses rather than silently inventing missing fields. Both versions
use the same-origin Next proxy. Backend integration responses validate against
`contracts/openapi/v1.yaml`; frontend schemas and consumer behavior are tested.

## 12. Internal API policy

**Decision** (decisions items 3, 6):

- One service now. No internal network API exists.
- The Go worker runs the Rust scoring binary as a local process. River and PostgreSQL coordinate ingestion and stored scores.
- If a synchronous internal call becomes necessary, use ConnectRPC with protobuf, defined under `contracts/`. Not now.
- Metrics (`:9090/metrics`) and probes are not public API. The ingress does not route port 9090.

The worker subscribes before River starts and exports
`gitorgasm_jobs_total{kind,queue,outcome}`, run and queue-wait histograms, and
15-second queue and metadata samples. Labels never contain tenant or user IDs.
`gitorgasm_job_oldest_due_age_seconds{queue}` measures how long the oldest due job has waited.
It includes overdue scheduled jobs and retries. It excludes future retries and jobs already running.
Outcomes distinguish completed, retryable, discarded, snoozed, interrupted, and cancelled attempts. Cancelling a non-running
job emits no River event, so this counter measures observed worked attempts.
Oldest sync age includes never-synced active installations from their creation;
deleted/suspended installations are excluded. These metrics do not imply
completed ingestion. Shutdown drains events and stops sampling after River stops.
