-- +goose Up
-- Enforce single-use administration plans. Old API pods keep working during the rollout.
-- Take ACCESS EXCLUSIVE before touching any row. It waits for every open transaction on the
-- table to finish, including one that holds a row lock from FOR UPDATE and writes the row later
-- (LockPlanForConfirmation, LockOperationForCancel). A weaker lock lets the deduplication wait on
-- such a row while that transaction waits on this lock. This transaction locks no other table,
-- so nothing that waits here holds a lock it needs. No duplicate lands before the unique index.
LOCK TABLE public.administration_operations IN ACCESS EXCLUSIVE MODE;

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
