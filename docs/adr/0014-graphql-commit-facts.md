# ADR 0014: GraphQL batches for commit statistics and associations

- Status: Accepted
- Updates: [Repository-level collection and incremental publication](0013-repository-ingestion-publication.md)

## Context

The installation REST budget limits collection speed. Two REST operations use almost all of it. The numbers come from production Prometheus on 2026-12-04.

- In the last 24 hours, `repos/get-commit` sent 76,649 requests. `repos/list-pull-requests-associated-with-commit` sent 80,103. The total was about 159,300 requests, so these two operations used 98 %.
- In the last hour, they sent 3,502 and 4,881 of about 8,700 requests. The installation `gitorgasm_github_rate_limit_remaining` value was 9.
- Every other collection operation used less than 2 % of the requests. These are pulls, reviews, issues, timelines, comments, and commit lists.

GraphQL has a separate primary limit of 5,000 to 12,500 points each hour for each installation ([Rate limits and query limits for the GraphQL API](https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api)). Its responses carry `x-ratelimit-resource: graphql`. A query for 100 commits costs 1 point.

- An exhausted primary limit returns HTTP 200 with `errors` and `x-ratelimit-remaining: 0`.
- A secondary limit returns HTTP 200 or 403.
- The public schema ([schema.docs.graphql](https://docs.github.com/public/fpt/schema.docs.graphql)) has `Commit.additions`, `Commit.deletions`, and `Commit.associatedPullRequests`. The last field has the same description as the REST operation. It lists the merged pull request that introduced the commit, and open pull requests when the commit is not on the default branch.
- `PullRequest.number`, `PullRequest.mergedAt`, `Repository.object(oid)`, and `PageInfo.hasNextPage` also exist.

A read-only probe used the operator's `gh` token on 500 commits from five DevLabs repositories. The repositories were seaweedfs (pages 1 and 120), vcap-frontend-v1, vcap-backend-v1, and gravitas-landing-25.

- It found 0 differences in additions, deletions, associated pull request identifiers and numbers, and merged flags.
- REST needed 1,000 requests. GraphQL cost 5 points.
- A 100-commit query took 1.8 to 6.6 seconds. GitHub ends a GraphQL request after 10 seconds.

## Decision

Keep REST for commit lists, pull requests, reviews, issues, timelines, and comments. Read commit statistics and pull request associations with GraphQL.

- Send one query for up to 50 commits of a commit list page. Read the first 10 associated pull requests of each commit. Pass the SHAs as variables.
- Use the GraphQL answer for a commit only when it is complete. GraphQL must return the statistics. It must also return the association list and either end it or list a pull request that merged before the window end.
- A stored commit detail still has priority over the GraphQL statistics. Commit statistics never change.
- Use REST for statistics and associations of one commit when GraphQL returns a null object, a different object, missing or negative statistics, or no association connection.
- Use REST for the associations only when the statistics are valid but the list is not complete. This applies to more than 10 associated pull requests with none merged. It also applies to a list with null `nodes`, which the schema allows. A null list was never read, so it cannot show that no pull request merged.
- Resume an association list that a checkpoint already holds with its REST page.
- Keep the GraphQL budget apart from the REST budget. The table `installation_graphql_budgets` holds one row for each installation. The budget interface takes the rate-limit resource.
- GitHub can report a rate limit in an HTTP 200 body. The client classifies that body. The shared budget records the resulting pause.
- Do not use REST when a whole GraphQL query fails. The repository defers, and the alert for stalled ingestion reports it.

## Alternatives

- Keep REST only. The installation budget stays exhausted, and collection waits for each hourly reset.
- Query 100 commits at once. The latency reached 6.6 seconds against a limit of 10 seconds. A batch of 50 keeps a margin.
- Convert every collection operation to GraphQL. These operations use less than 2 % of the requests. The change is large and the gain is small.
- Use REST when a whole GraphQL query fails. This hides an outage, for example a missing permission for the installation token. It also spends the REST budget again.
- Add a resource column to `installation_request_budgets`. This changes the primary key. The previous worker uses `ON CONFLICT (installation_id)` and fails during the rollout.
- Adapt the batch size. A fixed size is simpler. Lower it in a later change if queries time out.

## Consequences

- The cursor and the nested state do not change. A collection that is running resumes on the new worker.
- GraphQL requests do not use the REST allowance, so the allowance stays available for the other operations.
- The probe used a user token. An installation token can receive `FORBIDDEN` or `INSUFFICIENT_SCOPES` errors for these fields. Then every repository defers. Revert the release in that case.
- If 50-commit queries time out again and again, lower the batch to 25.
- `gitorgasm_github_commit_associations_total{source}` counts resolved associations from GraphQL and REST. `gitorgasm_github_rate_limit_remaining` has a `resource` label.
- After the rollout, `repos/get-commit` and `repos/list-pull-requests-associated-with-commit` must fall below 5 % of their previous hourly rate of 8,383 requests. The `graphql` source must exceed the `rest` source by at least 20 times.
