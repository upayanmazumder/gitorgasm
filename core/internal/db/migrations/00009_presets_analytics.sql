-- +goose Up
ALTER TABLE scoring_presets ADD COLUMN is_active BOOLEAN NOT NULL DEFAULT false;
INSERT INTO scoring_presets (installation_id, name, query)
    SELECT github_id, 'Default', '{}'::jsonb FROM installations
    ON CONFLICT (installation_id, name) DO NOTHING;
UPDATE scoring_presets SET is_active = true WHERE name = 'Default';
CREATE UNIQUE INDEX scoring_presets_active_idx ON scoring_presets (installation_id) WHERE is_active;

CREATE INDEX contribution_events_time_idx ON contribution_events (installation_id, occurred_at);
CREATE INDEX contribution_events_user_time_idx ON contribution_events (installation_id, user_id, occurred_at);
CREATE TABLE contribution_daily_rollups (
    installation_id BIGINT NOT NULL REFERENCES installations(github_id) ON DELETE CASCADE,
    repository_id BIGINT NOT NULL,
    user_id BIGINT NOT NULL CHECK (user_id > 0),
    day DATE NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('commit', 'pr_open', 'pr_merge', 'pr_close_no_merge', 'review', 'review_comment', 'comment', 'issue_open', 'issue_close')),
    is_bot BOOLEAN NOT NULL,
    event_count BIGINT NOT NULL CHECK (event_count >= 0),
    additions BIGINT NOT NULL CHECK (additions >= 0),
    deletions BIGINT NOT NULL CHECK (deletions >= 0),
    PRIMARY KEY (installation_id, repository_id, user_id, day, kind, is_bot),
    FOREIGN KEY (installation_id, repository_id) REFERENCES repositories(installation_id, github_id) ON DELETE CASCADE
);
CREATE INDEX contribution_daily_rollups_time_idx ON contribution_daily_rollups (installation_id, day);
CREATE INDEX contribution_daily_rollups_user_time_idx ON contribution_daily_rollups (installation_id, user_id, day);

-- +goose Down
DROP TABLE contribution_daily_rollups;
DROP INDEX contribution_events_user_time_idx;
DROP INDEX contribution_events_time_idx;
DROP INDEX scoring_presets_active_idx;
ALTER TABLE scoring_presets DROP COLUMN is_active;
