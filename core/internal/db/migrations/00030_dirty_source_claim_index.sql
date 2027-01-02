-- +goose NO TRANSACTION
-- +goose Up
-- The drain claims the eligible source with the oldest first request; quarantined rows stay out of the index.
-- An index of this name is from an interrupted earlier attempt and may be invalid, so it is built again.
DROP INDEX CONCURRENTLY IF EXISTS public.contribution_dirty_sources_claim_idx;

CREATE INDEX CONCURRENTLY contribution_dirty_sources_claim_idx
    ON public.contribution_dirty_sources (installation_id, first_requested_at, repository_id, source_scope)
    WHERE quarantined_at IS NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS public.contribution_dirty_sources_claim_idx;
