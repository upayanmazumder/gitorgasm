-- +goose Up
-- Enforce single-use administration plans. Old API pods keep confirming plans during the rollout.
-- SHARE ROW EXCLUSIVE waits for in-flight inserts and blocks new ones until commit, so no duplicate
-- lands between the deduplication and the unique index. It does not conflict with the ROW SHARE
-- lock that LockPlanForConfirmation holds, and this transaction locks no other table, so a
-- confirmation that waits here never holds a lock this migration needs.
LOCK TABLE public.administration_operations IN SHARE ROW EXCLUSIVE MODE;

-- Keep the earliest confirmation of each plan.
WITH ranked AS (
    SELECT id,
           row_number() OVER (PARTITION BY plan_of ORDER BY created_at ASC, id ASC) AS rn
    FROM public.administration_operations
    WHERE plan_of IS NOT NULL
)
UPDATE public.administration_operations op
SET plan_of = NULL
FROM ranked
WHERE op.id = ranked.id AND ranked.rn > 1;

-- Plain DROP INDEX would need ACCESS EXCLUSIVE here; 00027 drops the old index concurrently.
CREATE UNIQUE INDEX administration_operations_plan_of_uidx
    ON public.administration_operations (plan_of)
    WHERE plan_of IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS public.administration_operations_plan_of_uidx;
