# ADR 0013: Repository-level collection and incremental publication

- Status: Accepted
- Updates: [Daily organization scoring](0004-daily-organization-scoring.md)

## Context

A full organization pass can spend hours on one repository. Other repositories cannot publish activity until it finishes. A count of completed repositories does not show progress inside a repository.

## Decision

Keep PostgreSQL, River, and the existing score engine. Publish each completed repository atomically with its coverage and analytics. Keep the existing collection window and checkpoints when work resumes.

Schedule repository jobs with bounded concurrency. Use the size from the existing GitHub repository list to prioritize smaller repositories. Workers share the rate budget for their installation.

Recalculate provisional scores at fixed intervals. Label each provisional snapshot until the final score replaces it. Use the same collection and scoring rules for provisional and final data. Measure requests per processed commit and cache hits. Reuse immutable commit statistics, but retain pull request association requests because those associations can change.

Show each active repository's phase, collected event count, and last checkpoint. An alert detects attempts that stop advancing. Neither the repository count nor the event count estimates time to completion.

## Alternatives

- Publishing only after a complete organization pass preserves a single publication boundary. It leaves an organization without results while any repository is still collecting.
- Adding workers without a shared rate budget increases contention and can increase upstream throttling.
- Replacing commit association requests with an inferred merge relationship reduces traffic. It can change which events receive credit, so it does not meet the scoring contract.

## Consequences

During collection, different repositories can have different coverage. Provisional scores reflect only published inputs. A checkpoint records collection progress and does not guarantee that the events it counts are published. The final score uses the same inputs as whole-organization publication.
