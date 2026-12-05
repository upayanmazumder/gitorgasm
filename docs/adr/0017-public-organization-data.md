# ADR 0017: Public organization data

- Status: Accepted
- Date: 2026-12-05
- Updates: [Tenant authorization from user installations](0007-tenant-authz-from-user-installations.md)

## Context

Every `/v1` read required a session and an installation the user belongs to. Visitors could not see any organization data, and there was no way to score an organization that had not installed the app. Most of the data is already public on GitHub.

## Decision

- Anonymous read routes live under `/v1/public/` and carry `security: []`. They cover organization status, overview, scores and repositories. People, access, analytics and contributor profiles stay private.
- For an installed organization, the api reads installed data limited to public repositories. The transaction is read-only and binds `app.public_installation_id` through `store.WithPublic`. Permissive `public_read` RLS policies (migration 00020) let `gitorgasm_api` read non-private repositories, their events, the `public` score snapshot, `scoring_state`, and the installation and account rows of that one installation. Every policy has `WITH CHECK (false)`. Members, teams and the default snapshot stay invisible.
- The scoring worker computes a second snapshot, `query_key = 'public'`, from events of non-private repositories only, with no teams or memberships. It is stored before the default snapshot marks the generation scored.
- The installation is resolved by login through the system pool. The query returns only the installation id and canonical login.
- For organizations without the app, a report is built from public GitHub data. `GITHUB_PUBLIC_TOKEN` is a server-side fine-grained personal access token with read-only access to public repositories. The `public_reports` table stores one row per lowercase login: status, the last successful overview, repository list and score boards. A failed or queued re-run does not erase the last successful data. The `collect_public_report` River job runs on its own single-worker queue and covers up to 20 recently active public repositories over 30 days.
- Report requests share one per-process global request limiter (30 per hour). A ready report younger than 24 hours is returned as is. Without the token, reports are disabled and the API answers 503 `public_reports_disabled`.

## Consequences

- Anyone can learn whether the app is installed on an organization, because installed and non-installed organizations render differently. The owner accepted this disclosure.
- Public stats from reports are partial by design, and the web app says so.
- The limiter is per process, so replicas multiply the allowed rate. The cost is bounded by the single report worker and the 24-hour freshness rule.
- The token needs rotation like other secrets. Its rate limit is shared by all reports.
- The development reset script must know the new table, function and policies.

## Alternatives

- Reuse the installation token for public reads of non-installed organizations: not possible, the app has no installation there.
- Filter private repositories in handlers instead of RLS: rejected. Row-level policies keep the guarantee in the database, as for tenant reads.
- Require sign-in for all pages: rejected. The user wants public data to stay visible.
