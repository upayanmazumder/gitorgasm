-- +goose NO TRANSACTION
-- +goose Up
-- Workers and the status API look up a tenant's unfinished run; this keeps that lookup off the
-- completed history. The history index stays for listing and retention. CONCURRENTLY avoids
-- blocking run writes; startup rebuilds the index if an interrupted build left it invalid.
CREATE INDEX CONCURRENTLY IF NOT EXISTS contribution_runs_open_idx
    ON public.contribution_runs (installation_id, id)
    WHERE completed_at IS NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS public.contribution_runs_open_idx;
