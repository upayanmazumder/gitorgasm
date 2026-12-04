-- +goose Up
-- NULL count means the repository has only been claimed, not checkpointed.
ALTER TABLE public.contribution_run_repositories
    ADD COLUMN events_collected BIGINT CHECK (events_collected >= 0),
    ADD COLUMN checkpoint_at TIMESTAMPTZ;

-- Keep v13 writers correct too. The INSERT transition table excludes upsert updates.
-- +goose StatementBegin
CREATE FUNCTION public.count_staged_checkpoint_events() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE public.contribution_run_repositories rr
    SET events_collected = COALESCE(rr.events_collected, 0) + added.events
    FROM (SELECT run_id, repository_id, count(*) AS events FROM inserted GROUP BY run_id, repository_id) added
    WHERE rr.run_id = added.run_id AND rr.repository_id = added.repository_id;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER count_staged_checkpoint_events
AFTER INSERT ON public.staged_contributions
REFERENCING NEW TABLE AS inserted
FOR EACH STATEMENT EXECUTE FUNCTION public.count_staged_checkpoint_events();

-- The DDL locks hold both tables through the backfill, so a page is either seeded or counted by the trigger.
WITH legacy AS MATERIALIZED (
    SELECT rr.run_id, rr.repository_id,
           (SELECT count(*) FROM public.staged_contributions s
            WHERE s.run_id = rr.run_id AND s.repository_id = rr.repository_id) AS events,
           (rr.phase, rr.next_url, rr.item_id, rr.nested_step, rr.nested_url, rr.nested_state, rr.completed_scopes, rr.completed_kinds)
               IS DISTINCT FROM ('commits'::text, ''::text, ''::text, ''::text, ''::text, '{}'::jsonb, '{}'::text[], '{}'::text[])
               AS cursor_advanced
    FROM public.contribution_run_repositories rr
    JOIN public.contribution_runs cr ON cr.id = rr.run_id
    WHERE cr.completed_at IS NULL AND rr.phase NOT IN ('done', 'skipped')
)
UPDATE public.contribution_run_repositories rr
SET events_collected = legacy.events
FROM legacy
WHERE rr.run_id = legacy.run_id AND rr.repository_id = legacy.repository_id
    AND (legacy.events > 0 OR legacy.cursor_advanced);

-- +goose StatementBegin
CREATE FUNCTION public.stamp_repository_checkpoint() RETURNS trigger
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

CREATE TRIGGER stamp_repository_checkpoint
BEFORE UPDATE OF phase, next_url, item_id, nested_step, nested_url, nested_state, completed_scopes, completed_kinds
ON public.contribution_run_repositories
FOR EACH ROW EXECUTE FUNCTION public.stamp_repository_checkpoint();

-- +goose Down
DROP TRIGGER stamp_repository_checkpoint ON public.contribution_run_repositories;
DROP FUNCTION public.stamp_repository_checkpoint();
DROP TRIGGER count_staged_checkpoint_events ON public.staged_contributions;
DROP FUNCTION public.count_staged_checkpoint_events();
ALTER TABLE public.contribution_run_repositories DROP COLUMN checkpoint_at, DROP COLUMN events_collected;
