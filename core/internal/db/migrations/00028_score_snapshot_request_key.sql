-- +goose NO TRANSACTION
-- +goose Up
-- request_key identifies a custom score query without its as_of anchor, so the last final
-- result of a query stays readable while a sync prepares the next generation. Older releases
-- never write it, so NULL rows keep their previous lifetime. CONCURRENTLY avoids blocking
-- snapshot writes while the index builds.
ALTER TABLE public.score_snapshots ADD COLUMN IF NOT EXISTS request_key TEXT;

CREATE INDEX CONCURRENTLY IF NOT EXISTS score_snapshots_request_key_idx
    ON public.score_snapshots (installation_id, request_key, generation DESC)
    WHERE request_key IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS public.score_snapshots_request_key_idx;
ALTER TABLE public.score_snapshots DROP COLUMN IF EXISTS request_key;
