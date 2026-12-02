-- +goose Up
ALTER TABLE installations
    ADD COLUMN events JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(events) = 'array'),
    ADD COLUMN permissions_checked_at TIMESTAMPTZ;
ALTER TABLE sessions
    ADD COLUMN github_refresh_expires_at TIMESTAMPTZ,
    ADD COLUMN token_refreshed_at TIMESTAMPTZ;
ALTER TABLE sync_state
    ADD COLUMN requested_at TIMESTAMPTZ,
    ADD COLUMN last_finished_at TIMESTAMPTZ,
    ADD COLUMN last_error_code TEXT CHECK (last_error_code IN (
        'github_rate_limited', 'github_unavailable', 'github_forbidden',
        'installation_not_found', 'installation_suspended', 'github_invalid', 'interrupted', 'internal_error'
    ));
UPDATE sync_state SET last_finished_at = last_succeeded_at WHERE last_succeeded_at IS NOT NULL AND last_error IS NULL;

-- +goose Down
ALTER TABLE sync_state DROP COLUMN last_error_code, DROP COLUMN last_finished_at, DROP COLUMN requested_at;
ALTER TABLE sessions DROP COLUMN token_refreshed_at, DROP COLUMN github_refresh_expires_at;
ALTER TABLE installations DROP COLUMN permissions_checked_at, DROP COLUMN events;
