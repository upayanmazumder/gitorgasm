# ADR 0016: In-place `/v1` pagination and score board pages

- Status: Accepted
- Date: 2026-12-05
- Updates: [REST and OpenAPI public API with a same-origin Vercel proxy](0008-rest-openapi-same-origin-proxy.md)

## Context

Several `/v1` responses grew without bound. `GET /scores` returned every contributor, repository and team of a snapshot (2.8 MB in production, 9,421 contributor rows), and the browser rendered all of them. Stored lists (repositories, members, invitations, audit, operations, contributor repositories) used opaque keyset cursors, which cannot show page numbers, totals or a page-size choice.

`CONTRIBUTING.md` says breaking changes need a new version path.

## Decision

- Stored lists take `page` (1 to 1,000,000, default 1) and `per_page` (10, 25, 50 or 100, default 25). They return `page: {page, per_page, total_items, total_pages}` instead of `next_cursor`. A page past the end returns 200 with empty `data` and the true totals. Any other value returns 400 `invalid_page`.
- Score boards are paged by the server. `GET /scores` and `POST /scores/query` take `view` (contributors, repositories or teams), `page`, `per_page` and `q`. `data` is one page of the selected board; `totals` counts all three boards and `period` gives the resolved bounds. `q` filters snapshot rows; `filter.search` still filters signals before scoring. Exports keep the full snapshot.
- Live GitHub directories (administration users and teams) keep the opaque `cursor`, because GitHub gives no totals.
- `GET /scores`, the analytics overview, contributor and heatmap responses carry weak ETags and `Cache-Control: private, no-cache`. `If-None-Match` returns 304.
- The change is made in place under `/v1`. This is a one-time exception to the versioning rule in `CONTRIBUTING.md`.

## Consequences

- The only first-party client is the web app. Deploy the API first and the web app within minutes. In between, the old web build gets responses it cannot parse and shows its normal read-error state.
- Third-party clients of the affected endpoints break. None are known.
- Offset paging over `count(*) OVER ()` costs a scan of the tenant's rows per request. Pages are at most 100 rows, and tenants are bounded by the existing per-installation indexes.
- Later breaking changes return to new version paths.

## Alternatives

- `/v2` paths for the affected endpoints: rejected. It doubles the contract and handlers for a single known client.
- Keep cursors and add totals: rejected. Cursors cannot jump to a page number.
- Client-side virtualisation of the full board: rejected. The 2.8 MB payload and 38 s render remain.
