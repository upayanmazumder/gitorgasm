-- +goose NO TRANSACTION
-- +goose Up
-- The drain claims the oldest eligible source; quarantined rows stay out of the index.
CREATE INDEX CONCURRENTLY IF NOT EXISTS contribution_dirty_sources_claim_idx
    ON public.contribution_dirty_sources (installation_id, requested_at, repository_id, source_scope)
    WHERE quarantined_at IS NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS public.contribution_dirty_sources_claim_idx;
