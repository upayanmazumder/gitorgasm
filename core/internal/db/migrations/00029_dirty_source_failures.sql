-- +goose Up
-- Failure state lives on the dirty source, so one failing source cannot hold an installation's queue.
-- Older releases insert and update rows without these columns; every column has a default.
ALTER TABLE public.contribution_dirty_sources
    ADD COLUMN first_requested_at TIMESTAMPTZ DEFAULT now(),
    ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    ADD COLUMN last_attempt_at TIMESTAMPTZ,
    ADD COLUMN last_error_code TEXT CHECK (char_length(last_error_code) BETWEEN 1 AND 64),
    ADD COLUMN retry_at TIMESTAMPTZ CHECK (retry_at IS NULL OR isfinite(retry_at)),
    ADD COLUMN quarantined_at TIMESTAMPTZ;

UPDATE public.contribution_dirty_sources SET first_requested_at = requested_at;

ALTER TABLE public.contribution_dirty_sources ALTER COLUMN first_requested_at SET NOT NULL;

-- +goose Down
ALTER TABLE public.contribution_dirty_sources
    DROP COLUMN quarantined_at,
    DROP COLUMN retry_at,
    DROP COLUMN last_error_code,
    DROP COLUMN last_attempt_at,
    DROP COLUMN attempts,
    DROP COLUMN first_requested_at;
