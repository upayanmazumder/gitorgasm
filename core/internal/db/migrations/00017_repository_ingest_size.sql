-- +goose Up
ALTER TABLE public.repositories ADD COLUMN github_size BIGINT CHECK (github_size >= 0);

-- River installs its schema separately. A missing River row is recoverable, not a foreign-key violation.
ALTER TABLE public.contribution_run_repositories
    ADD COLUMN river_job_id BIGINT CHECK (river_job_id > 0),
    ADD COLUMN dispatch_coordinator_id BIGINT CHECK (dispatch_coordinator_id > 0),
    ADD COLUMN dispatch_not_before TIMESTAMPTZ,
    ADD COLUMN dispatch_failed_at TIMESTAMPTZ,
    ADD COLUMN collection_started_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE public.contribution_run_repositories
    DROP COLUMN collection_started_at,
    DROP COLUMN dispatch_failed_at,
    DROP COLUMN dispatch_not_before,
    DROP COLUMN dispatch_coordinator_id,
    DROP COLUMN river_job_id;
ALTER TABLE public.repositories DROP COLUMN github_size;
