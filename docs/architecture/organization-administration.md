# Organization administration

Current durable administration architecture. The public contract is
[`contracts/openapi/v1.yaml`](../../contracts/openapi/v1.yaml); the HTTP entry points
are `core/internal/httpapi/administration` and `httpapi/routes.go`.

## Preserve intent, not legacy implementation

The legacy organization tool has three useful workflows: invite multiple people,
add people to an existing team, and change existing members between Member and
Owner. GitHub's REST role `admin` means **organization Owner**, not a limited
application administrator. Owner grants full organization authority.

The old independent utility forms are not the interaction model to copy. Cached
browser permission checks, parallel invitation bursts, raw GitHub error messages,
and overwriting a team maintainer's role are unsafe. Request-bound synchronous
batches also lose their results when the browser disconnects. The old spreadsheet
parser is unnecessary dependency and input-surface weight.

The People workspace extends those workflows with all nine typed administration
actions through one local draft → server plan → prediction review → explicit
confirmation → durable execution receipt flow. People actions share a selected
people list; invitation and team actions use typed resource selection and compact
forms. The organization navigation keeps Scores, People, Repositories, Analytics
and Access available. Current members can be selected from a paginated directory;
public username search and pasted lists support invitation and external-user
selection. Public search can omit managed users, so safe pasted usernames remain
supported, including underscores.

## Existing architecture, no new service

This implements the bulk-operations use case already covered by accepted
[ADR 0005](../adr/0005-river-durable-jobs.md). The existing Go API, PostgreSQL and
River provide transactional enqueue and durable outcomes. There is no additional
broker, service, new ADR or browser-to-GitHub write path. The worker manifest gains
connection capacity through this pull request. No live resource is changed.

Responsibilities remain small and separate:

- `internal/administration`: canonical input and session-bound live authorization.
- `internal/github`: pinned REST API calls and typed minimal upstream models.
- `internal/store/administration`: SQL, idempotency, actor/tenant scoping and safe
  read-only interrupted projections.
- `internal/httpapi/administration`: HTTP validation, safe envelopes and atomic
  receipt/job/audit insertion.
- `internal/jobs/administration`: serial privileged execution and durable outcomes.
- The frontend People feature: bounded imports, typed drafts, plan review and
  confirmation, streamed receipts with polling fallback, recovery and owner audit.
  It never receives GitHub credentials.

Two small durable tables store the operation and ordered targets. Operations
retain the actor, installation/account identity, originating session hash,
canonical fingerprint, idempotency key, timestamps and River job ID. They never
store plaintext tokens. There is no foreign key to `river_job`: application
migrations run before River migrations and completed jobs can be removed.

## Authorization and credential prerequisites

Every organization-scoped resource resolves the caller's current
`user_installations` grant before GitHub configuration, token or upstream checks.
Unknown and inaccessible organizations both return `404 organization_not_found`.

The shared authorizer uses `authn.Manager.Valid` for the exact live session/user;
expiring credentials refresh atomically rather than borrowing another session's
token. The live installation must match the granted stored organization identity
and not be suspended. The user's token checks active `admin` organization
membership; installation tokens never substitute for actor authority.
Mutations, operation receipts and streams require App Members write. Read-only
Owner directories and audit use `CheckOwner`, without unrelated write permission.
Capability reads still report `can_manage=false` and a fixed reason when People
mutations are unavailable.

Deployment prerequisites requiring a human's separate approval are:

1. For mutations, the GitHub App requests Organization Members write and the target
   organization approves that permission update.
2. An organization Owner signs in through the existing `/api/v1/auth/login` flow
   and has a current installation grant and usable user token.
3. The normal token encryption key, session infrastructure, PostgreSQL migrations,
   and River worker are configured through existing deployment mechanisms.

These prerequisites do **not** authorize live App, organization or infrastructure
changes. Missing/expired/definitively rejected refresh credentials return
`401 github_reauthentication_required`; transient refresh failures preserve the
session. See [token lifecycle](authentication-authorization.md#3-token-sealing).
Session, grant, owner or permission loss stops execution before the next write.

## HTTP contract

All routes require a session. Capabilities, directories and audit remain under
`/v1/organizations/{login}/administration`; operations use
`/v2/organizations/{login}/administration/operations`. Old v1 operation routes are
removed, not aliases. Global Origin middleware protects POST. Unknown/duplicate
fields, nulls, trailing JSON and inappropriate combinations are rejected before
domain authorization; errors use the existing safe Error envelope.

| Namespace         | Method and suffix                   | Result                                                                |
| ----------------- | ----------------------------------- | --------------------------------------------------------------------- |
| v1 administration | GET root                            | Canonical organization, stable actor, live mutation capability/reason |
| v1 administration | GET `/users?q=&cursor=`             | Public user identities; incomplete-search flag                        |
| v1 administration | GET `/teams?cursor=`                | Team ID/name/slug only                                                |
| v1 administration | GET `/members?role=&cursor=&limit=` | Mirrored actual roles and directory freshness                         |
| v1 administration | GET `/invitations?cursor=&limit=`   | Mirrored nullable invitee identity, never email                       |
| v1 administration | GET `/audit?action=&cursor=&limit=` | Owner-only tenant/action/time-ID scoped audit history                 |
| v2 operations     | POST root                           | Required `mode=plan` or `execute`; 202 active or 200 terminal replay  |
| v2 operations     | GET root / `/{id}`                  | Ten actor-only summaries / full typed receipt                         |
| v2 operations     | POST `/{id}/execute`                | Confirm a ready plan as a new execution receipt                       |
| v2 operations     | POST `/{id}/cancel`                 | Idempotent durable cancellation; 200 current receipt                  |
| v2 operations     | GET `/{id}/events`                  | Current-receipt SSE snapshots                                         |

Submission accepts at most 16 KiB, one UUID `Idempotency-Key`, and typed targets:
`{kind:"login",login}`, `{kind:"invitation",id}` or `{kind:"team",slug}`.
Logins retain trim/optional-leading-`@` normalization, safe segment validation,
stable case-insensitive deduplication and a 50-unique-user maximum. Generic
resource actions accept one target. Invite/team additions remain Member-only;
organization role changes require explicit `member` or `admin`.

Team creation supplies `targets:[]` and `{name,description?,privacy}`; the parser
creates one durable requested-name reference before fingerprinting, never a
guessed GitHub slug. Updates contain at least one of those fields and preserve
omission versus empty description. Names are trimmed 1–100 characters without
controls, descriptions at most 1024 with newline as the only allowed control,
privacy `closed|secret`, stored payload at most 4 KiB. Parent-team manipulation
is rejected. Results use GitHub-returned stable IDs/slugs.

Operations, targets, job attachment and request audit commit together. Scope is
actor/installation/idempotency key; fingerprints include mode, canonical typed
intent and payload. Identical replay returns the same receipt/job; a changed
intent returns 409. Team validation cannot invalidate an identical historical
replay after the team disappears. No response cache or separate mutation engine
is introduced.

Plans run read-only prechecks, store predictions only, and become `ready` with a
one-hour expiry. Actual targets remain queued, never mislabeled as successful
writes. Confirmation requires the original actor, live owner capability and a
ready/nonexpired plan; it copies immutable intent into an execute receipt bound
to the confirmer's current session. Its fingerprint includes the plan ID.
Matching confirmation replay survives later plan expiry. New confirmation of an
unready/expired plan returns `409 plan_not_ready`/`plan_expired`.

User search accepts 2–64 ASCII letters, digits, underscores, hyphens and spaces,
normalizes case/spaces, and appends a fixed `type:user` restriction. GitHub public
user search receives **no Authorization header**. That unauthenticated search shares
one small GitHub quota across all tenants, so the API caches results for 45 seconds by
(normalized query, page) and charges only cache misses against a per-actor (4 per minute)
and per-installation (6 per minute) allowance. A spent allowance returns `429
search_rate_limited` with `Retry-After`. Limits and cache are in-process per API replica
(`httpapi/administration/search_guard.go`), so N replicas allow N times as much, and the
anonymous quota is still finite: many distinct tenants can still exhaust it together.
Public search and the live team selector fetch one 30-item page, not every page.
Their opaque base64url cursors bind actor, organization, resource and query; search
pages are bounded to 34 (GitHub's 1,000-result window), team pages to 10,000.
They never carry an arbitrary upstream URL. Mirrored member/invitation directories
use stable-ID keysets, default 50/max 100 rows, and bind cursors to actor,
organization, installation, resource and role. Receipt-history cursors carry only
the scoped keyset position; changing a cursor cannot grant another actor's rows.
Directory responses omit private team descriptions/privacy and user emails.
An original actor's operation receipt includes their reviewed payload.

`sync_people` reads every page of organization members/all and members/admin,
teams, team members/all and members/maintainer, team repositories, and pending
invitations using an installation token. Roles derive from stable-ID membership
in the filtered results, not invented fields on a user response. Invitation
responses supply nullable login but no invitee user ID; unresolved identity stays
null. The personal-account path publishes an empty directory without organization
endpoint calls.

Normalized pages and resource/team/next-page progress persist together. Failed or
rate-limited passes preserve both staging and the last complete directory; retry
continues at the failed nested page. Publication replaces all mirrors atomically
under the same scoring-input lock as contribution publication. A canonical digest
includes empty teams, memberships and accessible repository associations. Changes
advance positive scoring generations and enqueue scoring in the publication
transaction without changing contribution coverage; generation zero is not scored.
Repository sync, directory-related webhooks and successful administration writes
enqueue people sync transactionally; mutation responses never invent mirror rows.

Endpoint sources: [organization members/invitations](https://docs.github.com/en/rest/orgs/members),
[teams/repositories](https://docs.github.com/en/rest/teams/teams), and
[team member role filters](https://docs.github.com/en/rest/teams/members#list-team-members).

## Execution and durable failure behavior

The dedicated administration queue has one worker per process, `MaxAttempts: 1`
and a 15-minute execution timeout. A PostgreSQL advisory lock keyed by installation
serializes batches of one installation across replicas; other installations are not
blocked by it. Submission caps outstanding queued/running/planning, non-abandoned operations
at 3 per actor and 5 per installation, enforced in the insert transaction under
per-actor and per-installation advisory transaction locks; excess new submissions return
`429 too_many_operations`, and idempotent replays are exempt. Because each process still
has one administration worker, a running batch delays others by at most one batch's
duration, and the caps bound each tenant's backlog. Writes are serial with at least one
second before each execution target, including the first of a new batch.
After pacing and read-only prechecks, revalidate the exact session, grant,
installation identity/permissions and live Owner immediately before each write.
Claim once and persist a target as running **before** its external call.
Restart/duplicate jobs never replay an uncertain write; plans never enter this boundary.
The worker pool minimum is `WORKER_CONCURRENCY + max(2, WORKER_CONCURRENCY) + 8` connections (16 at default
concurrency 4), including the extra administration worker and lock headroom.

- Invitations resolve a stable user ID and leave active members and existing
  pending invitations unchanged; they do not resend notifications automatically.
- Team assignment leaves existing active/pending membership, including
  maintainers, unchanged. A new membership is Member-only and can invite someone
  who is not yet in the organization.
- Organization role changes require an existing active member. Self-demotion is
  forbidden by stable GitHub user ID, regardless of login casing or rename.
  GitHub's role endpoint can invite a nonmember. A concurrent removal between the
  membership check and the write cannot be excluded atomically. If GitHub returns
  a pending or unexpected state, the item becomes `unknown/membership_changed`.
  Stop the remaining batch; its targets become `not_attempted/membership_changed`
  with copy that says they were not tried. The review warns about this upstream race.
  Rechecked on 2026-12-11 against docs.github.com and the pinned description:
  `orgs/set-membership-for-user` accepts only `role`, with no precondition header
  or members-only option, so no conditional update exists.
- Member removal no-ops on absent membership and forbids stable-ID self-removal.
  Team-member removal affects only the selected membership, including an explicitly
  selected maintainer; it never silently rewrites another role.
- Invitation cancellation establishes the positive ID in this organization's live
  paginated invitations; absent invitations are unchanged and no login is required.
- Team create/update/delete use verified user-token REST methods. Conflicts produce
  fixed failed outcomes; successful responses missing resource identity are unknown,
  never fabricated success or permission to retry.
- A definite target-specific rejection can fail that target and continue.
  Authentication, global permission loss, rate limits and outages stop the
  remaining batch, preserving earlier outcomes.
- A timeout, disconnect or server error after a write may mean GitHub applied it.
  Mark that target `unknown/outcome_unknown`, never automatically retry it, and
  instruct the user to check GitHub before starting another operation.
- Queued work and ready plans cancel immediately. Running work records cancellation
  and stops before its next target; the locked start boundary prevents a late write
  when cancellation wins. In-flight writes retain unknown-outcome safety.
- A killed process leaves a derived interrupted view when its job is missing,
  terminal or abandoned beyond 30 minutes: running targets become unknown and
  queued targets not_attempted; finished outcomes remain. GET never repairs rows.
  A ready plan is terminal for its plan job and is not misclassified as interrupted.

Every first durable terminal target transition records exactly one
`organization.administration_item` audit in that same transaction, including
unknown/not-attempted cancellation and finalization. Separate requested,
planned, confirmed, cancelled and completed audits contain safe kind/status/code
facts, never usernames, payloads or credentials. Audit pagination defaults to 50,
max 100, with exact-action and actor/tenant-bound time/ID cursors. Legacy
null-tenant audit rows are not guessed into an organization.

## Snapshot SSE

Streams immediately send `event: receipt` with bare full v2 receipt JSON, then only
on change; ready/completed/interrupted snapshots are followed by `event: end`.
Reconnect always receives current state regardless of Last-Event-ID. Polling is
one second, heartbeats and exact-session/grant/live-owner rechecks 15 seconds,
transport cap 15 minutes. Closing transport never cancels the operation.
Transactions finish before waiting/writing and no idle pool connection is held.
Per-response write deadlines/Flush traverse middleware without disabling ordinary
server timeouts. Authorization loss after headers closes the stream, not JSON
inside it. Normal receipt polling remains available for buffered/failed proxies.

Messages come from a fixed code dictionary, never GitHub response bodies. Receipt
results distinguish succeeded, invited, unchanged, failed, unknown and
not_attempted; pending invitations are not represented as completed membership.

## Frontend implementation

The workspace uses existing Sunbeam components, typography, tokens, accessible
navigation and TanStack Query; it does not introduce a second design system or a
browser-to-GitHub write path. Operation schemas, requests, history and receipt
recovery use v2 only; capability, directory and audit reads retain v1.

### Typed actions and read-only directory

| Kind                      | Frontend intent                                                  |
| ------------------------- | ---------------------------------------------------------------- |
| `invite`                  | Invite selected logins as Members                                |
| `team_membership`         | Add selected logins to an existing team as Members               |
| `organization_role`       | Change selected existing members to Member or Owner              |
| `member_removal`          | Remove selected organization members                             |
| `team_member_removal`     | Remove selected memberships from an existing team                |
| `invitation_cancellation` | Cancel one invitation by its positive invitation ID              |
| `team_create`             | Create a team from name, optional description and privacy        |
| `team_update`             | Update specified name, description or privacy fields on one team |
| `team_delete`             | Delete one selected team                                         |

Login actions retain paste, CSV and JSON imports, not binary Excel. UTF-8 imports
are bounded to 64 KiB and selection to 50 users. The parser recognizes a
documented login/username/github/github_username column or a single-column CSV
list, handles quoted CSV and a BOM, and reports every invalid nonblank row rather
than silently skipping it. Imports deduplicate visibly with the same username
semantics. Resource actions do not invent usernames or derive a new team's slug
from its name; receipts display upstream-returned resource identity.

The separate owner directory is read-only, cursor-paged and explicitly warns that
the mirror may lag live GitHub state. It displays actual Member/Owner roles with
role filters, stable GitHub IDs, and pending invitations. Nullable identities
remain “Unresolved invitee”; invitation IDs permit cancellation without a login,
and no invitee email is displayed.

Mutation capability does not establish read-only Owner authority when Members
write is missing. The frontend verifies that authority through the existing
owner-gated `GET /v1/organizations/{login}/administration/members?limit=1` before
showing the read-only directory and audit in the blocked-mutation view. A failed
probe offers retry, not an Owner inference from a permission-denial reason.
Nonowners are not offered mutation controls. The backend remains authoritative
for every read, confirmation and write.

### Draft, plan, review and explicit execution

Local review freezes the exact organization, typed targets, team, role and team
payload; editing invalidates that review. Destructive actions and Owner-access
changes require explicit acknowledgment both at local review and server-plan
confirmation. Team additions warn and require acknowledgment when selected people
are not known members. Stable-ID self-role-change and self-removal restrictions
are reflected in selection and validation independently of the server guards.

“Create server plan” submits `mode=plan` with a new idempotency key. Queued or
planning receipts perform read-only prechecks only. A ready plan displays every
target's prediction and its expiry; predictions are not execution outcomes.
Only the user's explicit “Confirm execution” request creates a separate execute
receipt referencing immutable plan intent. Execution rechecks current access and
membership; a reviewed prediction never authorizes a later write. The API's
direct `mode=execute` option is not the frontend workflow.

An expired plan offers “Create a new plan”, which uses a new key and requires
fresh prediction review and explicit confirmation. It never silently confirms,
executes queued plans or replays work on page load, reconnect or expiry.

After an uncertain plan submission or confirmation response, retain the exact
intent and its key for an explicit “Resend the same request”, or check recent
requests to recover the receipt. This retries receipt creation idempotently; it
does not retry an unknown GitHub write. There is no automatic mutation retry.
Unknown execution outcomes instruct the user to check GitHub. “Review again” for
supported people actions selects only `not_attempted` targets into a new local
draft, never unknown or already completed targets.

### Recovery, live receipts and audit

The active receipt ID lives in `?receipt=`. Recent actor-only requests and the
execution receipt's source-plan link recover submitted work after navigation or
a lost response. Opening a URL performs a current-receipt read, not confirmation or
execution. Query keys include organization and receipt identity. URL possession
does not bypass tenant grants or original-actor receipt scoping. A plan can be
confirmed only by its original actor; the new execute receipt binds that actor's
current session, and the worker revalidates that exact originating execution
session before each write.

Active queued/running/planning receipts use same-origin EventSource. Bare receipt
snapshots are schema-validated and checked for the requested ID before updating
the shared query cache. Reconnect recovers the current receipt, not a historical
event replay. Until a valid snapshot arrives, or when streaming is unavailable,
invalid or fails through a proxy, visible-tab receipt polling runs every three
seconds. A healthy snapshot stream suppresses interval polling. Ready/terminal
receipts stop automatic observation; hidden/unfocused tabs close the stream,
hidden tabs do not interval-poll, and unmount closes the stream.

Explicit cancellation remains available for queued/ready plans and remaining
execution work. Closing progress, leaving the page or losing transport never
cancels the operation. Cancellation cannot undo earlier changes or prove that an
in-flight write did not occur. Itemized predictions/outcomes, live status,
semantic labels, visible keyboard focus, 44px targets and keyboard-operable
review use the existing shared primitives.

The Owner-only audit panel is separate from original-actor receipt history. It
loads newest-first tenant audit rows with cursor-based “Show older events” and
explicit refresh. It displays the safe audit facts returned by the server, not
usernames, reviewed payloads, credentials or raw upstream errors.

## Integration acceptance and recorded evidence

Behavioral tests cover all nine kinds, typed/strict requests, original actor,
session/grant/live owner, read-owner versus mutation permissions, confirmation
idempotency/expiry, changed membership, stable-ID self-protection, null-invitee
cancellation, sparse updates/conflicts, cancellation races, unknown no-replay and
exact-once transactional audits. Real responses validate against OpenAPI.
SSE tests exercise real transport, reconnect, revocation, pool availability and
ordinary write-timeout preservation; synthetic time covers heartbeat/lifetime.

Actual migrate/API/worker fixture smoke under the non-owner runtime roles exercised
six new resource paths, zero plan writes, nine confirmed executions, one execution
per repeated confirmation, retained v2 receipts, unknown-write no-replay and one
item audit per terminal outcome. A one-connection API served ordinary requests
beside an idle stream, closed on exact-session revocation, retained queued work
until explicit cancellation and replayed no cancelled write after worker restart.
A separate direct stream observed `queued` → `running` → `completed`, terminal
`end`, and a completed snapshot on reconnect.

Managed-browser proof exercised protected Owner/member sign-in, plan predictions
with zero upstream writes, safe fixture team creation and deletion, destructive
acknowledgments, receipt URL recovery, cursor-paged audit, read-only Owner access
without write permission, and denied-member controls. Polling with EventSource
disabled delivered the completed receipt. The local frontend rewrite did not
deliver an initial native receipt frame within the observation window; fallback
polling remained active. Direct API streaming and frontend fallback are distinct
evidence, not a claim that every deployment streams without buffering.

All upstream mutations targeted the disposable local fixture. A real GitHub
installation was not exercised.

## Official GitHub references

REST API version remains `2022-11-28` as pinned in the existing client.

- [Organization membership, listing and invitations](https://docs.github.com/en/rest/orgs/members)
- [Team membership endpoints](https://docs.github.com/en/rest/teams/members)
- [Team listing](https://docs.github.com/en/rest/teams/teams)
- [User identity lookup](https://docs.github.com/en/rest/users/users)
- [Public user search and authentication requirements](https://docs.github.com/en/rest/search/search#search-users)
- [GitHub App REST permission requirements](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps)
- [Organization roles and Owner authority](https://docs.github.com/en/organizations/managing-peoples-access-to-your-organization-with-roles/roles-in-an-organization)
