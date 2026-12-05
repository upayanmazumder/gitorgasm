-- +goose Up
-- Forks count only activity unique to the fork: creation date floors PRs/issues/reviews, and the
-- parent enables the compare API for fork-only commits. Empty parent_full_name means no accessible parent.
ALTER TABLE repositories
    ADD COLUMN github_created_at TIMESTAMPTZ,
    ADD COLUMN parent_full_name TEXT,
    ADD COLUMN parent_default_branch TEXT;

-- +goose Down
ALTER TABLE repositories
    DROP COLUMN parent_default_branch,
    DROP COLUMN parent_full_name,
    DROP COLUMN github_created_at;
