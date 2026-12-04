-- +goose Up
-- GraphQL has its own primary window and cooldowns, so it cannot share installation_request_budgets (REST core).
-- A second table, not a resource column, keeps the previous worker's ON CONFLICT (installation_id) valid during rollout.
CREATE TABLE installation_graphql_budgets (
    installation_id BIGINT PRIMARY KEY REFERENCES installations(github_id) ON DELETE CASCADE,
    generation      BIGINT NOT NULL DEFAULT 0,
    reset_at        TIMESTAMPTZ,
    remaining       BIGINT CHECK (remaining >= 0),
    pending         BIGINT NOT NULL DEFAULT 0 CHECK (pending >= 0),
    retry_until     TIMESTAMPTZ,
    CHECK ((reset_at IS NULL) = (remaining IS NULL)),
    CHECK (reset_at IS NULL OR pending = 0)
);

-- Only the system pool shares installation budgets across workers.
ALTER TABLE installation_graphql_budgets ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE installation_graphql_budgets;
