# GitHub integration

Current App authentication, mirroring, scoring and durable administration. Future work is explicitly marked.

Labels: **Verified** (file path, command, or official URL), **Assumption**, **Decision**, **Alternative considered**, **Planned**.

Pinned API description: [`github/rest-api-description` release v2.1.0](https://raw.githubusercontent.com/github/rest-api-description/v2.1.0/descriptions/api.github.com/api.github.com.json), `descriptions/api.github.com/api.github.com.json`. Implemented client comments record operation IDs; additions are verified against this description or primary GitHub documentation.

## 1. Identity model

**Decision**: Gitorgasm is a GitHub App. It uses three credentials.

| Credential                | How it is made                                                                            | Lifetime                                                                     | Used for                                                         | Code                              |
| ------------------------- | ----------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------- | ---------------------------------------------------------------- | --------------------------------- |
| App JWT (RS256)           | signed with `GITHUB_PRIVATE_KEY`, `iss` = App id, `iat` = now − 60 s, `exp` = now + 9 min | 9 minutes                                                                    | `apps/get-installation`, `apps/create-installation-access-token` | `github.Client.appJWT`            |
| Installation access token | `POST /app/installations/{id}/access_tokens`                                              | 1 hour. Cache refreshes 5 min before expiry.                                 | `GET /installation/repositories`                                 | `github.Client.installationToken` |
| User access token         | web application flow with `state` + PKCE S256                                             | 8 hours when expiring tokens are on. Refresh token 6 months. Else no expiry. | `GET /user`, `GET /user/installations`                           | `github.Client.ExchangeCode`      |

- **Verified** (JWT): "set this 60 seconds in the past" and "no more than 10 minutes into the future". <https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-a-json-web-token-jwt-for-a-github-app>
- **Verified** (installation token): "The installation access token will expire after 1 hour." <https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app>
- **Verified** (user token): "By default, the user access token expires after 8 hours." `refresh_token_expires_in` is "always `15897600` (6 months)". Expiring tokens are an optional App feature. <https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-a-user-access-token-for-a-github-app>
- **Verified**: the installation token cache is in process memory (`map[int64]installationToken`, field `tokens` in `github/client.go`, logic in `github/tokens.go`). It is not shared between worker replicas. Each replica mints its own tokens. This is acceptable at one worker replica.
- **Verified**: user tokens authorize login, periodic grant checks and live Owner/People checks. `authn.Manager.Valid` refreshes expiring tokens under an exact-session row lock and atomically stores both rotated credentials and expiries. Non-expiring tokens remain supported. Definitive refresh rejection requires sign-in; transient/configuration failures preserve the session and return retryable errors. See [token refresh and key rotation](authentication-authorization.md#3-token-sealing).

### Installation and grant-refresh browser entry points

Configure the GitHub App **Setup URL** to the frontend `/api/v1/auth/login`, enable **Redirect on update**, and disable **Request user authorization (OAuth) during installation**. The backend `GITHUB_OAUTH_CALLBACK_URL` and GitHub App Callback URL remain the frontend `/api/v1/auth/callback`. Local values are `http://localhost:3000/api/v1/auth/login` and `http://localhost:3000/api/v1/auth/callback`; use HTTPS in production.

The install entry `/api/v1/auth/install` redirects to GitHub. Its return starts a fresh browser-bound OAuth state and PKCE exchange through the Setup URL. The same `/api/v1/auth/login` supports manual grant refresh. The callback ignores any supplied `installation_id`; it replaces grants exclusively from all pages of `GET /user/installations` using the fresh user token and redirects to the fixed `/organizations` UI. Grant changes, session creation, audit, and `InsertTx` sync jobs share one transaction.

**Verified**: GitHub's [Setup URL documentation](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/about-the-setup-url) warns that installation ids in setup returns can be spoofed and requires checking the user's installations instead. Its [user access-token documentation](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-a-user-access-token-for-a-github-app) describes the separate automatic installation authorization flow; Gitorgasm initiates its own flow to supply state and PKCE. Full local settings and browser/error behavior are in [Authentication and authorization](authentication-authorization.md#installation-return-and-local-browser-contract).


## 2. Endpoints in use

**Verified**: all requests send `Accept: application/vnd.github+json`, `X-GitHub-Api-Version: 2022-11-28`, and `User-Agent: gitorgasm` (`github/transport.go` `do`).

| Method and path                                           | operationId                                      | Credential                           | Pagination             | Caller              |
| --------------------------------------------------------- | ------------------------------------------------ | ------------------------------------ | ---------------------- | ------------------- |
| `GET /app/installations/{installation_id}`                | `apps/get-installation`                          | App JWT                              | none                   | `jobs/sync` `Worker.Work` |
| `POST /app/installations/{installation_id}/access_tokens` | `apps/create-installation-access-token`          | App JWT                              | none                   | `installationToken` |
| `GET /installation/repositories`                          | `apps/list-repos-accessible-to-installation`     | installation                         | `Link`, `per_page=100` | `jobs/sync` `Worker.Work` |
| `GET /user`                                               | `users/get-authenticated`                        | user                                 | none                   | login `callback`    |
| `GET /user/installations`                                 | `apps/list-installations-for-authenticated-user` | user                                 | `Link`, `per_page=100` | login `callback`, `auth.reverifyGrants` (candidate list only; includes repository collaborators) |
| `GET /user/memberships/orgs/{org}`                        | `orgs/get-membership-for-authenticated-user`     | user                                 | none                   | login `callback`, `auth.reverifyGrants` (decides the grant; 404 = not affiliated, 403 = blocked or SAML) |
| `POST https://github.com/login/oauth/access_token` | not in REST description (OAuth endpoint) | client id + secret, PKCE verifier for exchange or refresh token + grant type | none | login `callback`, `authn.Manager.Valid` |
| `GET https://github.com/login/oauth/authorize`            | browser redirect                                 | none                                 | none                   | `login`             |

- **Verified**: `per_page` max is 100 (`components.parameters.per-page`: "The number of results per page (max 100)").
- **Verified**: OAuth errors can return HTTP 200 with an `error` field. `bad_refresh_token` is definitive reauthentication; client-configuration errors remain retryable without destroying the session. [Refresh protocol](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/refreshing-user-access-tokens).

## 3. Required App permissions

**Verified** against <https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps>.

| Stage     | Permission                                       | Access | Why                                                                                                                                                                                                                                                    |
| --------- | ------------------------------------------------ | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1 (slice) | Repository "Metadata"                            | read   | Mandatory for every App. Required to subscribe to the `repository` event: "a GitHub App must have at least read-level access for the "Metadata" repository permission" (<https://docs.github.com/en/webhooks/webhook-events-and-payloads#repository>). |
| 1 (grants), 2 | Organization "Members"                       | read   | `GET /user/memberships/orgs/{org}` (`orgs/get-membership-for-authenticated-user`) is listed under "Members" read, token type UAT only. Login and grant re-verification need it for every organization installation, and administration needs it for admin role checks. |
| 3         | Organization "Members"                           | read   | `GET /orgs/{org}/members`, `GET /orgs/{org}/invitations`, `GET /orgs/{org}/teams/{team_slug}/members` (all "Members" read, UAT and IAT). Also required to subscribe to `organization`, `member`, `membership`, `team` events.                          |
| 4         | Organization "Members"                           | write  | `POST /orgs/{org}/invitations`, `PUT /orgs/{org}/memberships/{username}`, `PUT /orgs/{org}/teams/{team_slug}/memberships/{username}` (all "Members" write, UAT and IAT).                                                                               |
| 5         | Repository "Contents", "Issues", "Pull requests" | read   | Current contribution ingest reads commits, pull requests and reviews, and issue events through the REST API. See [ADR 0004](../adr/0004-daily-organization-scoring.md). |

`GET /installation/repositories`, `GET /user`, and `GET /user/installations` do not appear under any permission heading on the permissions page. **Verified** by search of the page. **Assumption**: they need no extra permission beyond the token type.

**Decision**: request the smallest set per stage. Adding a permission makes every org owner approve it again (`installation` event action `new_permissions_accepted`). Plan Stage 4 permission changes ahead.

`permissions.Evaluate` is the shared rank-aware manifest. Granted members can
inspect `GET /v1/organizations/{login}/access`: it verifies the live installation
identity and persists permissions/events/check time. Missing Members write blocks
People, not read scoring. Configurable webhook requirements are shown separately;
automatic installation events are not represented as selectable subscriptions.
Outages return classified errors, never cached success.


## 4. Webhook events

**Verified** against <https://docs.github.com/en/webhooks/webhook-events-and-payloads>.

| Event                                                   | Subscription                                                                                                                                                                     | Handling now (`internal/jobs/webhook`)                                                                                                                    |
| ------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `installation`                                          | "All GitHub Apps receive this event by default. You cannot manually subscribe to this event." Actions: `created`, `deleted`, `new_permissions_accepted`, `suspend`, `unsuspend`. | `deleted`: forget token, mark deleted, revoke grants. Other actions: upsert installation, enqueue sync.                                                      |
| `installation_repositories`                             | Received by default.                                                                                                                                                             | Enqueue sync.                                                                                                                                                |
| `repository`                                            | Subscribe. Needs "Metadata" read.                                                                                                                                                | Enqueue sync.                                                                                                                                                |
| `github_app_authorization`                              | "A GitHub App receives this webhook by default and cannot unsubscribe from this event."                                                                                          | `revoked`: `identity.RevokeGitHubUser` deletes all sessions and installation grants of `sender.id` in one transaction, then audits `session.revoked_by_github`. |
| `ping` and others                                       | n/a                                                                                                                                                                              | Acknowledge, no action.                                                                                                                                      |
| `organization`, `member`, `membership`, `team`, `team_add` | Subscribe; Members read. | Enqueue `sync_people` for an active stored installation. Grants do not depend on these hints. |
| `push`, `pull_request`, `pull_request_review`, `pull_request_review_comment`, `issues`, `issue_comment` | Subscribe; Contents/Issues/Pull requests read as appropriate. | Record an installation/repository-scoped dirty source and enqueue incremental ingestion in one worker transaction. |

## 5. Webhook ingestion

**Verified** (`httpapi/webhook/deliveries.go` `deliver`):

1. Read at most 25 MB (`maxWebhookBytes`). GitHub caps payloads at 25 MB and does not deliver larger ones. **Verified**: "Payloads are capped at 25 MB." (events page).
2. Verify `X-Hub-Signature-256` with HMAC-SHA256 in constant time (`github.VerifySignature`, `hmac.Equal`). **Verified**: the header "always starts with `sha256=`" and docs require a constant-time compare. <https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries>
3. Require `X-GitHub-Delivery` (≤ 100 chars) and `X-GitHub-Event`.
4. In one transaction: insert `webhook_deliveries` (`ON CONFLICT DO NOTHING`) and enqueue `process_webhook`. A duplicate GUID inserts nothing and enqueues nothing.
5. Respond `202` with `{"accepted":true,"duplicate":bool}`. GitHub requires a 2XX within 10 seconds. **Verified**: <https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks>

```mermaid
sequenceDiagram
  autonumber
  participant GH as GitHub
  participant CF as Cloudflare + Traefik
  participant API as core api
  participant PG as PostgreSQL
  participant W as core worker
  GH->>CF: POST /webhooks/github (signed)
  CF->>API: forward
  API->>API: read ≤25 MB, verify HMAC
  alt bad signature
    API-->>GH: 401 invalid_signature
  end
  API->>PG: BEGIN; INSERT webhook_deliveries ON CONFLICT DO NOTHING
  API->>PG: InsertTx process_webhook (if inserted); COMMIT
  API-->>GH: 202 accepted
  W->>PG: fetch process_webhook
  W->>PG: load delivery; skip if processed_at set
  W->>PG: BEGIN; apply event; InsertTx sync_installation; COMMIT
  W->>PG: set processed_at or last_error
```

### Delivery semantics

- **No ordering**. **Decision**: handlers treat events as hints. They enqueue a sync that re-reads GitHub. Out-of-order events converge.
- **Duplicates**: a redelivery keeps the same `X-GitHub-Delivery`. **Verified**: "If you request a redelivery, the `X-GitHub-Delivery` header will be the same as in the original delivery." (best practices page). The primary key dedupes it.
- **No automatic retry**: "GitHub does not automatically redeliver failed deliveries." Manual or API redelivery covers "the past 3 days". **Verified**: <https://docs.github.com/en/webhooks/using-webhooks/handling-failed-webhook-deliveries>, <https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/redelivering-webhooks>
- **Missed events**: `reconcile_installations` every 6 h is the backstop for installations and repositories. **Planned**: a job that lists failed App deliveries and requests redelivery (`/app/hook/deliveries` endpoints, verify operationIds before use).
- **Replay**: GitHub webhooks carry no signed timestamp. **Decision**: replay protection = signature + delivery GUID dedupe. A replay of an old GUID is a no-op. A replay after the row is purged re-runs an idempotent sync only.

## 6. Synchronization

```mermaid
flowchart TD
  T1["login callback"] --> Q
  T2["webhook: installation / installation_repositories / repository"] --> Q
  T3["reconcile_installations (6h, RunOnStart)"] --> Q
  T4["POST /v1/organizations/{login}/sync"] --> Q
  Q[["sync_installation(installation_id)<br/>queue github, joins a job that has not started<br/>64-bit advisory lock per installation"]] --> A["GET /app/installations/{id}"]
  A -- 404 --> D["mark deleted, revoke grants, forget token"]
  A -- "rate limited" --> S["JobSnooze(RetryAfter)"]
  A -- "401/403/4xx" --> C["JobCancel"]
  A -- ok --> U["upsert installation + account"]
  U -- suspended --> E["stop (no token for suspended)"]
  U --> ST["sync_state.last_started_at = start"]
  ST --> P["GET /installation/repositories page (100)"]
  P --> UP["UPSERT page, synced_at = start"]
  UP -- "Link rel=next" --> P
  UP -- "last page" --> TB["tombstone synced_at < start"]
  TB --> F["sync_state success, repositories_seen"]
  P -- error --> FE["sync_state.last_error; no tombstone; worker retry policy"]
```

**Verified**: `internal/jobs/sync`, `internal/jobs/internal/execution`, and `store/tenancy.TombstoneUnseenRepositories`.

`SyncRequested` commits with each matching `InsertTx`; start precedes the initial
GitHub fetch and every attempt records a fixed finish code. `GET .../sync` derives
queued/running from live jobs and projects abandoned attempts as interrupted.
Last success survives failures. Directory timestamps and scoring generations,
coverage and failures remain separate from metadata sync. Completed sync/People
jobs are excluded from minute-level deduplication so later changes enqueue work.


Cost estimate (**Assumption**, from decisions workload numbers): one full sync = `ceil(repos / 100)` + 2 requests. 1,000 repos ≈ 12 requests. 10,000 repos ≈ 102 requests. Legacy dev data (372 repos over 10 orgs) needs about 25 requests per full reconcile.
### Version-2 contribution collection

The nine stored real signals are `commit`, `pr_open`, `pr_merge`,
`pr_close_no_merge`, `review`, `review_comment`, `comment`, `issue_open`, and
`issue_close`. Messages, bodies, diffs and raw upstream responses are not stored.
Metadata contains only normalized bot/self/merged/link/state flags and numeric
addition/deletion facts. Commit statistics are cached separately from mutable PR
associations. One GraphQL query reads the statistics and the first 10 associated PRs
of up to 50 commits ([ADR 0014](../adr/0014-graphql-commit-facts.md)). A commit that
the query cannot answer completely uses REST, where association reads paginate
completely, including merge SHAs. One full branch association refresh follows updated
merged PRs, rather than repeating it for each PR.

Nested detail/review/timeline/commit-association progress, normalized accumulators,
events and successful immutable facts stage atomically after every nested page.
Retries resume the failed page, including empty or filtered pages. Complete-source
markers remove obsolete reopened-PR/dismissed-review signals. Fully paginated
repository comment passes replace the comments they returned. List pages are
numbered, so a deletion between two reads can hide a surviving comment: every
stored comment a complete pass did not return becomes a `comment:<id>` or
`review_comment:<id>` source and is read on its own. A 404 alone does not prove a
deletion, so that source keeps its events and backs off. The comment is retired
with its rollups only when a later complete pass of its kind, whose collection of
the repository began after that 404 and after the source's last request, does not
return it either; that pass deletes the event and the locked dirty row in one
transaction. This is how the comments of a deleted issue stop counting, since
GitHub sends no event for them, and a wrong retirement is undone by the next pass
that lists the comment. Once a week per
repository, a daily pass also lists every issue by creation date; a stored issue
it does not list becomes an `issue:<number>` source (a quarantined one is read
once more). Its events are retired by the publication of that inventory when the
issue's own reads failed at least twice in a row, the last with 404, before the
inventory began and nothing requested it since; a 404 alone or the listing alone
keeps them. The source is also retired when `issues/get` answers 410 (deleted)
after the repository check on two attempts at least one hour apart; the first
keeps the events and retries in an hour with `gone_pending`, and a different
answer in between starts over. One inventory checks
at most 5000 stored issues; a larger repository is checked in turn, week by week.
A comment read on its own must belong to an issue or pull request of this
repository (`issue_url`, `pull_request_url`), since GitHub follows a transferred
issue's old comment address. It is retired only when `repos/get` shows its parent
repository under another ID, or answers 404 for it while this repository answers
under its own ID and another name, and this repository's access check passes; a
parent that cannot be shown keeps the comment's events and backs the source off.
An `issue:<number>` source read through a redirect to another repository
(`repository_url`) is settled the same way, not quarantined. Issue-close attribution uses the actual timeline
actor/event ID. Typed `cross-referenced.source.issue.pull_request` distinguishes
PR links from issue links; untyped `connected` events do not invent link flags.

Old input versions backfill from 2008 regardless of a same-day watermark.
Incompatible unpublished staging is abandoned; published history and last good
snapshots remain. Only completely fetched repositories are replaced. Skipped
repositories preserve their events/watermarks and keep coverage incomplete and
scores stale. A successful whole-installation pass advances `last_ingested_at`
and `data_as_of`; a scoped refresh advances only `data_as_of`. Relative periods
anchor to the latter. Freshness also requires input version 3, recent complete
coverage, no pending dirty/backfill work, and matching scored generation.

Contribution webhooks are hints, not event copies. Active installation/repository
identity is checked before dirtying `commits`, `pull:<number>`, `issue:<number>`,
`comment:<id>`, or `review_comment:<id>`. Only default-branch pushes refresh commits;
force pushes, and a default branch that a repository sync finds changed, replace
complete branch history after successful collection. A source whose hint time is
not before the worker's clock waits for a later window, since the window end is
exclusive. A written hint is capped five minutes past the database clock, and a
stored hint ten minutes or more ahead (written uncapped by an earlier release) is
collected at once and logged once, so a wrong timestamp cannot hold a source back. PR and
issue scopes collect complete history, so delayed delivery does not miss old
activity. A source's events are removed only by an exact signed comment
tombstone, a comment's 404 that a later complete pass confirms, an issue's
repeated 404 that a later complete weekly inventory confirms, an issue's 410 on
two attempts an hour apart while the repository has issues turned on, or a
comment or issue moved to another repository (shown by that repository's ID,
or hidden while this repository answers under its own ID and another name),
each after a
repository-access/identity check. A single 404, a permission loss or any other
uncertain answer keeps the events.
Claimed revision acknowledgement is compare-and-swap, leaving arrivals during
collection pending. Daily and scoped passes share an installation lock. A scoped
drain waits behind an unfinished daily pass. A daily pass that is due or already
open ends every unpublished scoped attempt in the transaction that begins or
resumes it; their dirty revisions stay pending, and a scoped attempt older than
the newest daily run never resumes, so an older scoped cursor cannot publish
after a newer daily pass. Repository reconciliation re-enqueues dirty
work as well as the daily pass.

Publication rebuilds affected repository rollups from final events, advances the
generation, and inserts its score job in one transaction under the scoring-input
lock shared with directory publication. UTC rollups account for both removed and
new dates; they are not reconstructed from score points.

Primary API references: [commit detail](https://docs.github.com/en/rest/commits/commits#get-a-commit),
[pull requests](https://docs.github.com/en/rest/pulls/pulls),
[review comments](https://docs.github.com/en/rest/pulls/comments),
[issue comments](https://docs.github.com/en/rest/issues/comments),
[issue timelines](https://docs.github.com/en/rest/issues/timeline), and
[webhook payloads](https://docs.github.com/en/webhooks/webhook-events-and-payloads).

### Coherent scoring and active presets

Background and custom score calculations read generation, coverage, active rules,
team definitions, memberships and deterministic event order in one read-only
REPEATABLE READ transaction. Each rowset closes before the next opens. Snapshot
publication retains its locked generation compare-and-swap. Obsolete calculations
are discarded and the current generation's job is ensured. Custom requests return
`409 scores_changed` with retry guidance rather than labelling old inputs current.
Default reads retain the last successful snapshot while newer work is pending.
The background member and public boards stream events within one day of either
side of their 30-day period. The Rust engine still selects the scored events;
cross-event facts such as linked issues are already carried on the scored event.
Score queries and exports from the API stream the same padded window around their
resolved period, with the same helper. A period without bounds (all time) stays
unbounded.

Every installation gets an idempotently seeded active `Default` JSON `ScoreQuery`;
existing Default content and an existing active choice are preserved. Active
presets supply rules only, never global periods or filters. Explicit request rules
override active rules. Save, delete and activation require the exact session's
current live organization Owner; unrelated Members write permission is not needed
for score configuration. People writes retain that separate capability gate.
Rules changes atomically advance positive generations, enqueue scoring and audit
the mutation. View-only changes do not rescore, generation zero stays unscored,
and active preset deletion returns `409 preset_active`.


## 7. Rate limits and error classification

Primary limits. **Verified**: <https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api>

| Credential         | REST limit                                                                                                                                                                   |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Installation token | 5,000 req/h minimum. Plus 50 per repo above 20 and 50 per user above 20. Max 12,500 req/h. GitHub Enterprise Cloud org: 15,000 req/h.                                        |
| User access token  | 5,000 req/h, shared with the user's other tokens. 15,000 req/h if the App is owned by a GHEC org.                                                                            |
| GraphQL (Stage 5)  | 5,000 points/h per user. Installations 5,000 to 12,500 points/h. GHEC 10,000. <https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api> |

Secondary limits (**Verified**, same REST page): at most 100 concurrent requests (shared REST and GraphQL). At most 900 points per minute per REST endpoint. In general at most 80 content-generating requests per minute and 500 per hour. Too many requests can lead to "banning of your integration".

Documented retry rule (**Verified**, same page): honor `retry-after`. Else if `x-ratelimit-remaining` is `0`, wait until `x-ratelimit-reset`. Else wait at least one minute. On repeated secondary limits, back off exponentially.

Classification (**Verified**, `github/errors.go`):

| Response                                                                               | Kind                                                                 | Job outcome (worker retry policy)                          | API outcome (`githubError`)               |
| -------------------------------------------------------------------------------------- | -------------------------------------------------------------------- | ------------------------------------------------------ | ----------------------------------------- |
| 429, or 403 with `x-ratelimit-remaining: 0`, `retry-after`, or "rate limit" in message | `KindRateLimited`, `RetryAfter` = `retry-after` → reset + 1 s → 60 s | `JobSnooze(RetryAfter)`                                | 503 `github_rate_limited` + `Retry-After` |
| 401                                                                                    | `KindUnauthorized`                                                   | `JobCancel`                                            | 400 `github_auth_failed`                  |
| other 403                                                                              | `KindForbidden`                                                      | `JobCancel`                                            | 502 `github_unavailable`                  |
| 404                                                                                    | `KindNotFound`                                                       | installation: mark deleted. Else retried with backoff. | 502 `github_unavailable`                  |
| 5xx, network error, read error                                                         | `KindTransient`                                                      | River backoff retry                                    | 502 `github_unavailable`                  |
| other 4xx, decode error, OAuth `error`                                                 | `KindInvalid`                                                        | `JobCancel`                                            | 400 `github_auth_failed`                  |

GraphQL (**Verified**, `github/graphql.go`): GitHub reports an exhausted primary limit as HTTP 200 with `errors` and `x-ratelimit-remaining: 0`. It reports a secondary limit as 200 or 403 ([GraphQL rate limits](https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api#exceeding-the-rate-limit)). The client classifies a 200 body with `errors` as `KindRateLimited` when `x-ratelimit-remaining` is `0`, an error type is `RATE_LIMITED`, or a message contains "rate limit". It uses the same wait rule as above. Any other GraphQL error is `KindInvalid`, and the client never copies the upstream message. The shared installation budget keeps one window for each resource, `core` and `graphql`.

Concurrency (**Verified**, `jobs.NewWorkerClient`): queue `github` has `MaxWorkers = WORKER_CONCURRENCY` (default 4). With one worker replica, at most 4 GitHub-bound jobs run at once. Each sync is sequential. This stays far below 100 concurrent requests.

Gaps (**Planned**):

- Snooze does not apply exponential growth on repeated secondary limits. River's attempt counter does not grow on snooze. Add a per-installation backoff record in Stage 3.
- No proactive throttle on `x-ratelimit-remaining`. Metric `gitorgasm_github_rate_limit_remaining{credential,resource}` exists. Add a pre-check that snoozes when remaining is below a floor.
- A 404 from a page call (not the installation call) retries with backoff. It cannot tombstone. This is safe.

Pagination (`github/pagination.go` `nextLink`) reads the `rel=next` target from every `Link` field, as [RFC 8288 section 3](https://www.rfc-editor.org/rfc/rfc8288.html#section-3) allows: a quoted or bare relation, several relation types in one value, parameters in any order. A malformed field, or two different next targets, fails the page as a transient error, so a list is never taken as complete on a header it could not read. A next link outside the API base URL, a next link back to a page already read, and a JSON `null` list page fail the same way (`github.ErrInvalidLink`, `github.ErrNullPage`). On a full pass each records the code `invalid_pagination` on the organization and retries the repository in the same run with the doubling delay of a status failure; the coordinator keeps dispatching other repositories, and the repository is skipped once the failure has repeated for an hour without cursor progress. The pinned REST description types these list responses as arrays and the `Link` header as a plain string with absolute `api.github.com` URLs, so these cases are outside the documented contract and are handled defensively.

Link handling (**Verified**, `github/transport.go` `newRequest` and `underBase`, `github/client.go` `CheckRedirect`): a request path, a `Link` target and a redirect target must have the scheme and host of `APIBaseURL` and a path of whole segments under its path. With `https://ghe.example/api/v3`, `https://ghe.example/api/v3/user` is followed, and `https://ghe.example/api/v30/user` and `https://ghe.example/login` are refused. A request path or `Link` target with a `.` or `..` segment, plain or percent-encoded, is refused. A redirect `Location` is resolved first, so a plain dot segment counts where it resolves to, and an encoded one is refused. The OAuth token endpoint comes from `GITHUB_WEB_BASE_URL`; a redirect in that exchange keeps the origin rule. Every request is built with `http.NewRequestWithContext`, so job and request cancellation and timeouts reach the GitHub call.

## 8. Durable administration

GitHub offers no transaction across external calls and no universal rollback.
One serial administration job owns an operation; it does not spawn independent
per-target mutation jobs. V2 typed intent, advisory read-only plans, confirmation,
cancellation, actor-scoped receipts and audit are documented in
[organization administration](organization-administration.md).

```mermaid
sequenceDiagram
  actor U as Organization Owner
  participant API as API
  participant PG as PostgreSQL
  participant W as Administration worker
  participant GH as GitHub
  U->>API: POST v2 operations, mode=plan, typed targets, key
  API->>GH: Verify live Owner and installation identity
  API->>PG: Transaction: intent, targets, job, request audit
  W->>GH: Read-only target prechecks
  W->>PG: Predictions, ready, expiry in one hour
  U->>API: POST plan/execute with confirmation key
  API->>PG: Transaction: new execution, job, confirmation audit
  loop Each selected target
    W->>GH: Precheck and fresh exact-session Owner authorization
    W->>PG: Persist running boundary unless cancelled
    W->>GH: User-token mutation once
    W->>PG: Transaction: terminal outcome, item audit, people-sync job
  end
  W->>PG: Complete or safely interrupt receipt
  U->>API: Read current receipt or snapshot SSE
```

Every mutation uses the initiating execution session's user token, never an
installation token. Stable-ID self-demotion/removal guards and active-membership
role preconditions remain. Selected maintainer removals are explicit; additions
never overwrite an existing maintainer. Cancellation stops remaining targets;
uncertain writes become unknown and are not retried. Creation/update results use
GitHub-returned IDs/slugs, not a slug guessed from name. Owner-readable
directories/audit do not require unrelated Members write permission.

## 9. Legacy call disposition

| Legacy workflow | Current implementation |
| --- | --- |
| User resolution and invitations | `users/get-by-username`, `orgs/create-invitation`, stable invitee ID |
| Membership/role changes | `orgs/get-membership-for-user`, guarded `orgs/set-membership-for-user` |
| Team additions/removals and team CRUD | Verified user-token REST methods in `github/administration*.go` |
| Organization list | User installations plus verified organization membership, not `/user/orgs` |
| GraphQL team/repository directories | Completely paginated REST people/repository mirrors |
| GraphQL scoring reads | Version-2 REST contribution collector, normalized metadata and local Rust scorer |
| Viewer/public user search | `GET /user` and bounded unauthenticated `search/users`; no generic GraphQL proxy |

Members, invitations, teams and team-member reads are implemented, not future
ports. Permission/subscription sources and exact operation IDs remain recorded
alongside their narrow client methods.

## 10. GHES and GHEC

- **Verified** (`config.go`): `GITHUB_API_BASE_URL` (default `https://api.github.com`) and `GITHUB_WEB_BASE_URL` (default `https://github.com`) are configurable. The OAuth URLs and install URL derive from the web base URL.
- GHES uses `https://<host>/api/v3` as the REST base. **Assumption**: the pinned description is for github.com. GHES versions lag. Check each endpoint against the `ghes-3.x` description before support.
- GHEC: higher limits (15,000 REST req/h for installations). No code change needed. **Verified** (rate-limit page).
- GHE.com data residency (`*.ghe.com`) uses a different API host. **Assumption**: the base URL settings cover it. Not tested.
- **Decision**: GHES support is not a Stage 1 to 4 goal. The configuration exists so no endpoint is hard-coded.
