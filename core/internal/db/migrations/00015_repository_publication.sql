-- +goose Up
ALTER TABLE public.contribution_run_repositories
    ADD COLUMN published_at TIMESTAMPTZ CHECK (published_at IS NULL OR phase = 'done');
CREATE INDEX contribution_run_repositories_ready_idx
    ON public.contribution_run_repositories (run_id, repository_id)
    WHERE phase = 'done' AND published_at IS NULL;

ALTER TABLE public.contribution_runs
    ADD COLUMN repository_publication_finalized BOOLEAN NOT NULL DEFAULT false,
    ADD CHECK (NOT repository_publication_finalized OR completed_at IS NOT NULL);

ALTER TABLE public.scoring_state
    ADD COLUMN input_provisional BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN provisional_bucket TIMESTAMPTZ,
    ADD COLUMN provisional_claimed_until TIMESTAMPTZ,
    ADD CHECK (NOT input_provisional OR (generation > 0 AND data_as_of IS NOT NULL));

ALTER TABLE public.score_snapshots
    ADD COLUMN provisional BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN data_as_of TIMESTAMPTZ,
    ADD CHECK (NOT provisional OR (query_key = 'default' AND data_as_of IS NOT NULL));

-- A pre-publication worker would replace marked repositories again using cleared staging.
-- +goose StatementBegin
CREATE FUNCTION public.require_repository_publication_finalization() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM public.contribution_run_repositories
               WHERE run_id = NEW.id AND published_at IS NOT NULL) THEN
        RAISE EXCEPTION 'run with published repositories requires publication-aware finalization' USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER require_repository_publication_finalization
BEFORE UPDATE OF completed_at ON public.contribution_runs
FOR EACH ROW WHEN (OLD.completed_at IS NULL AND NEW.completed_at IS NOT NULL
                   AND NEW.source_scope IS NULL AND NOT NEW.repository_publication_finalized)
EXECUTE FUNCTION public.require_repository_publication_finalization();

-- Older workers and API servers must not store unlabelled results for provisional inputs.
-- +goose StatementBegin
CREATE FUNCTION public.require_provisional_snapshot() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM public.scoring_state WHERE installation_id = NEW.installation_id
               AND generation = NEW.generation AND input_provisional) THEN
        RAISE EXCEPTION 'provisional scoring input requires a labelled default snapshot' USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER require_provisional_snapshot
BEFORE INSERT OR UPDATE ON public.score_snapshots
FOR EACH ROW WHEN (NOT NEW.provisional)
EXECUTE FUNCTION public.require_provisional_snapshot();

-- +goose Down
DROP TRIGGER require_provisional_snapshot ON public.score_snapshots;
DROP FUNCTION public.require_provisional_snapshot();
DROP TRIGGER require_repository_publication_finalization ON public.contribution_runs;
DROP FUNCTION public.require_repository_publication_finalization();
ALTER TABLE public.score_snapshots DROP COLUMN data_as_of, DROP COLUMN provisional;
ALTER TABLE public.scoring_state DROP COLUMN provisional_claimed_until, DROP COLUMN provisional_bucket, DROP COLUMN input_provisional;
ALTER TABLE public.contribution_runs DROP COLUMN repository_publication_finalized;
DROP INDEX public.contribution_run_repositories_ready_idx;
ALTER TABLE public.contribution_run_repositories DROP COLUMN published_at;
