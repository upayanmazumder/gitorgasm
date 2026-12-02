-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX repositories_full_name_trgm_idx
    ON repositories USING GIN (lower(full_name) gin_trgm_ops)
    WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX repositories_full_name_trgm_idx;
-- Never cascade into another consumer of the shared extension.
DROP EXTENSION IF EXISTS pg_trgm;
