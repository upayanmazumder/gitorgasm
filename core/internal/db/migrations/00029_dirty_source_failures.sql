-- +goose Up
-- Failure state lives on the dirty source, so one failing source cannot hold an installation's queue.
-- Older releases insert and update rows without these columns; every column has a default.
-- Waiting for the exclusive lock would queue every later query on the table, so the wait is short and Migrate tries again.
SET LOCAL lock_timeout = '1s';

ALTER TABLE public.contribution_dirty_sources
    ADD COLUMN first_requested_at TIMESTAMPTZ DEFAULT now(),
    ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    ADD COLUMN last_attempt_at TIMESTAMPTZ,
    ADD COLUMN last_error_code TEXT CHECK (char_length(last_error_code) BETWEEN 1 AND 64),
    ADD COLUMN retry_at TIMESTAMPTZ CHECK (retry_at IS NULL OR isfinite(retry_at)),
    ADD COLUMN quarantined_at TIMESTAMPTZ;

UPDATE public.contribution_dirty_sources SET first_requested_at = requested_at;

ALTER TABLE public.contribution_dirty_sources ALTER COLUMN first_requested_at SET NOT NULL;

-- A new revision starts clean, also when an older release re-marks a row without naming these columns.
-- +goose StatementBegin
CREATE FUNCTION public.reset_dirty_source_failure() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.attempts := 0;
    NEW.last_attempt_at := NULL;
    NEW.last_error_code := NULL;
    NEW.retry_at := NULL;
    NEW.quarantined_at := NULL;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER reset_dirty_source_failure
BEFORE UPDATE ON public.contribution_dirty_sources
FOR EACH ROW WHEN (NEW.revision IS DISTINCT FROM OLD.revision)
EXECUTE FUNCTION public.reset_dirty_source_failure();

-- +goose Down
DROP TRIGGER reset_dirty_source_failure ON public.contribution_dirty_sources;
DROP FUNCTION public.reset_dirty_source_failure();
ALTER TABLE public.contribution_dirty_sources
    DROP COLUMN quarantined_at,
    DROP COLUMN retry_at,
    DROP COLUMN last_error_code,
    DROP COLUMN last_attempt_at,
    DROP COLUMN attempts,
    DROP COLUMN first_requested_at;
