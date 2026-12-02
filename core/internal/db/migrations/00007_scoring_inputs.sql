-- +goose Up
-- Keep omitted columns compatible with version-6 writers; version 0 is incomplete input.
ALTER TABLE repositories
    ADD CONSTRAINT repositories_installation_github_id_key UNIQUE (installation_id, github_id);

ALTER TABLE staged_contributions
    DROP CONSTRAINT staged_contributions_kind_check,
    ADD CONSTRAINT staged_contributions_kind_check CHECK (kind IN (
        'commit', 'pr_open', 'pr_merge', 'pr_close_no_merge', 'review',
        'review_comment', 'comment', 'issue_open', 'issue_close'
    )),
    ADD COLUMN metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN source_scope TEXT,
    ADD CONSTRAINT staged_contributions_metadata_object CHECK (jsonb_typeof(metadata) = 'object'),
    ADD CONSTRAINT staged_contributions_source_scope_check CHECK (
        source_scope = 'commits' OR source_scope ~ '^(pull|issue|comment|review_comment):[1-9][0-9]*$'
    );

ALTER TABLE contribution_events
    DROP CONSTRAINT contribution_events_kind_check,
    ADD CONSTRAINT contribution_events_kind_check CHECK (kind IN (
        'commit', 'pr_open', 'pr_merge', 'pr_close_no_merge', 'review',
        'review_comment', 'comment', 'issue_open', 'issue_close'
    )),
    ADD COLUMN metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN source_scope TEXT,
    ADD CONSTRAINT contribution_events_metadata_object CHECK (jsonb_typeof(metadata) = 'object'),
    ADD CONSTRAINT contribution_events_source_scope_check CHECK (
        source_scope = 'commits' OR source_scope ~ '^(pull|issue|comment|review_comment):[1-9][0-9]*$'
    );
CREATE INDEX contribution_events_source_scope_idx
    ON contribution_events (installation_id, repository_id, source_scope);

ALTER TABLE scoring_state
    ADD COLUMN input_version SMALLINT NOT NULL DEFAULT 0 CHECK (input_version >= 0),
    ADD COLUMN data_as_of TIMESTAMPTZ;
-- Full coverage and latest scoped activity start equal, then advance independently.
UPDATE scoring_state SET data_as_of = last_ingested_at;

ALTER TABLE contribution_runs
    ADD COLUMN input_version SMALLINT NOT NULL DEFAULT 0 CHECK (input_version >= 0),
    ADD COLUMN full_history BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN source_repository_id BIGINT,
    ADD COLUMN source_scope TEXT CHECK (
        source_scope = 'commits' OR source_scope ~ '^(pull|issue|comment|review_comment):[1-9][0-9]*$'
    ),
    ADD COLUMN dirty_revision BIGINT CHECK (dirty_revision > 0),
    ADD COLUMN source_deleted BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT contribution_runs_source_repository_fkey FOREIGN KEY (installation_id, source_repository_id)
        REFERENCES repositories(installation_id, github_id) ON DELETE CASCADE,
    ADD CONSTRAINT contribution_runs_source_check CHECK (
        (source_scope IS NULL AND source_repository_id IS NULL AND dirty_revision IS NULL AND NOT source_deleted)
        OR (source_scope IS NOT NULL AND source_repository_id IS NOT NULL AND dirty_revision IS NOT NULL)
    );

ALTER TABLE contribution_run_repositories
    DROP CONSTRAINT contribution_run_repositories_phase_check,
    ADD CONSTRAINT contribution_run_repositories_phase_check CHECK (phase IN (
        'commits', 'pulls', 'issues', 'comments', 'review_comments', 'done', 'skipped'
    )),
    -- Text accommodates both commit SHAs and numeric PR/issue IDs; empty means no current item.
    ADD COLUMN item_id TEXT NOT NULL DEFAULT '' CHECK (char_length(item_id) <= 128),
    ADD COLUMN nested_step TEXT NOT NULL DEFAULT '' CHECK (nested_step IN (
        '', 'detail', 'reviews', 'timeline', 'commit_associations'
    )),
    ADD COLUMN nested_url TEXT NOT NULL DEFAULT '' CHECK (char_length(nested_url) <= 2000),
    ADD COLUMN nested_state JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(nested_state) = 'object'),
    ADD COLUMN completed_scopes TEXT[] NOT NULL DEFAULT '{}' CHECK (
        cardinality(completed_scopes) = 0 OR array_to_string(completed_scopes, ',') ~
        '^(commits|(pull|issue|comment|review_comment):[1-9][0-9]*)(,(commits|(pull|issue|comment|review_comment):[1-9][0-9]*))*$'
    ),
    ADD COLUMN completed_kinds TEXT[] NOT NULL DEFAULT '{}' CHECK (completed_kinds <@ ARRAY['comment', 'review_comment']::text[]);

-- Every upsert increments revision; acknowledge only the revision actually collected.
CREATE TABLE contribution_dirty_sources (
    installation_id BIGINT NOT NULL REFERENCES installations(github_id) ON DELETE CASCADE,
    repository_id BIGINT NOT NULL,
    source_scope TEXT NOT NULL CHECK (
        source_scope = 'commits' OR source_scope ~ '^(pull|issue|comment|review_comment):[1-9][0-9]*$'
    ),
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    requested_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    event_time TIMESTAMPTZ NOT NULL,
    -- Preserve signed deletion/forced-push intent while repeated deliveries coalesce.
    is_deleted BOOLEAN NOT NULL DEFAULT false,
    full_history BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (installation_id, repository_id, source_scope),
    FOREIGN KEY (installation_id, repository_id)
        REFERENCES repositories(installation_id, github_id) ON DELETE CASCADE,
    CHECK (NOT is_deleted OR source_scope ~ '^(comment|review_comment):[1-9][0-9]*$'),
    CHECK (NOT full_history OR source_scope = 'commits')
);

-- Only successful immutable commit statistics belong here, never mutable PR associations.
CREATE TABLE contribution_commit_details (
    installation_id BIGINT NOT NULL REFERENCES installations(github_id) ON DELETE CASCADE,
    repository_id BIGINT NOT NULL,
    sha TEXT NOT NULL CHECK (char_length(sha) BETWEEN 1 AND 128),
    additions BIGINT NOT NULL CHECK (additions >= 0),
    deletions BIGINT NOT NULL CHECK (deletions >= 0),
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (installation_id, repository_id, sha),
    FOREIGN KEY (installation_id, repository_id)
        REFERENCES repositories(installation_id, github_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE contribution_commit_details;
DROP TABLE contribution_dirty_sources;

-- Downgrade refuses incompatible new phases/kinds instead of deleting published history.
ALTER TABLE contribution_run_repositories
    DROP CONSTRAINT contribution_run_repositories_phase_check,
    ADD CONSTRAINT contribution_run_repositories_phase_check CHECK (phase IN (
        'commits', 'pulls', 'issues', 'done', 'skipped'
    )),
    DROP COLUMN completed_kinds,
    DROP COLUMN completed_scopes,
    DROP COLUMN nested_state,
    DROP COLUMN nested_url,
    DROP COLUMN nested_step,
    DROP COLUMN item_id;

ALTER TABLE contribution_runs
    DROP CONSTRAINT contribution_runs_source_check,
    DROP CONSTRAINT contribution_runs_source_repository_fkey,
    DROP COLUMN source_deleted,
    DROP COLUMN dirty_revision,
    DROP COLUMN source_scope,
    DROP COLUMN source_repository_id,
    DROP COLUMN full_history,
    DROP COLUMN input_version;
ALTER TABLE scoring_state DROP COLUMN data_as_of, DROP COLUMN input_version;

DROP INDEX contribution_events_source_scope_idx;
ALTER TABLE contribution_events
    DROP CONSTRAINT contribution_events_kind_check,
    ADD CONSTRAINT contribution_events_kind_check CHECK (kind IN (
        'commit', 'pr_open', 'pr_merge', 'review', 'issue_open', 'issue_close'
    )),
    DROP COLUMN source_scope,
    DROP COLUMN metadata;
ALTER TABLE staged_contributions
    DROP CONSTRAINT staged_contributions_kind_check,
    ADD CONSTRAINT staged_contributions_kind_check CHECK (kind IN (
        'commit', 'pr_open', 'pr_merge', 'review', 'issue_open', 'issue_close'
    )),
    DROP COLUMN source_scope,
    DROP COLUMN metadata;

ALTER TABLE repositories DROP CONSTRAINT repositories_installation_github_id_key;
