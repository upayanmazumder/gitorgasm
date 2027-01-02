-- +goose Up
-- When the current run of request failures of a run repository began; NULL while it is not failing.
-- Older releases never write it, and the checkpoint trigger clears it for their cursor writes too.
ALTER TABLE public.contribution_run_repositories
    ADD COLUMN failure_started_at TIMESTAMPTZ;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.stamp_repository_checkpoint() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.phase = 'skipped' THEN
        -- Skipping clears staging in the same transaction; other deletes close or remove the run/repository.
        NEW.events_collected := NULL;
        NEW.checkpoint_at := NULL;
        NEW.failure_started_at := NULL;
    ELSIF (NEW.phase, NEW.next_url, NEW.item_id, NEW.nested_step, NEW.nested_url, NEW.nested_state, NEW.completed_scopes, NEW.completed_kinds)
        IS DISTINCT FROM (OLD.phase, OLD.next_url, OLD.item_id, OLD.nested_step, OLD.nested_url, OLD.nested_state, OLD.completed_scopes, OLD.completed_kinds) THEN
        -- Cursor progress ends a run of failures.
        NEW.events_collected := COALESCE(NEW.events_collected, 0);
        NEW.checkpoint_at := clock_timestamp();
        NEW.failure_started_at := NULL;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.stamp_repository_checkpoint() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.phase = 'skipped' THEN
        -- Skipping clears staging in the same transaction; other deletes close or remove the run/repository.
        NEW.events_collected := NULL;
        NEW.checkpoint_at := NULL;
    ELSIF (NEW.phase, NEW.next_url, NEW.item_id, NEW.nested_step, NEW.nested_url, NEW.nested_state, NEW.completed_scopes, NEW.completed_kinds)
        IS DISTINCT FROM (OLD.phase, OLD.next_url, OLD.item_id, OLD.nested_step, OLD.nested_url, OLD.nested_state, OLD.completed_scopes, OLD.completed_kinds) THEN
        NEW.events_collected := COALESCE(NEW.events_collected, 0);
        NEW.checkpoint_at := clock_timestamp();
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

ALTER TABLE public.contribution_run_repositories DROP COLUMN failure_started_at;
