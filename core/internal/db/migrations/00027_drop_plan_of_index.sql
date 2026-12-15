-- +goose NO TRANSACTION
-- +goose Up
-- The unique index from 00026 serves every plan_of lookup. CONCURRENTLY avoids the ACCESS
-- EXCLUSIVE lock a plain DROP INDEX takes on administration_operations.
DROP INDEX CONCURRENTLY IF EXISTS public.administration_operations_plan_of_idx;

-- +goose Down
CREATE INDEX CONCURRENTLY IF NOT EXISTS administration_operations_plan_of_idx
    ON public.administration_operations (plan_of)
    WHERE plan_of IS NOT NULL;
