-- name: LoadExecutionBinding :one
SELECT o.installation_id, o.account_id, o.actor_user_id, o.session_hash, a.login
FROM administration_operations o
JOIN installations i ON i.github_id = o.installation_id
JOIN accounts a ON a.github_id = i.account_id
WHERE o.id = sqlc.arg(id);

-- name: ClaimOperation :execrows
UPDATE administration_operations
SET status = CASE WHEN mode = 'plan' THEN 'planning' ELSE 'running' END, started_at = now()
WHERE id = sqlc.arg(id) AND status = 'queued' AND cancel_requested_at IS NULL;

-- name: StartTarget :execrows
WITH operation AS (
	SELECT id FROM administration_operations
	WHERE id = sqlc.arg(id) AND status = 'running' AND mode = 'execute'
		AND cancel_requested_at IS NULL FOR UPDATE
)
UPDATE administration_targets t SET status = 'running'
FROM operation o WHERE t.operation_id = o.id AND t.position = sqlc.arg(position)::int AND t.status = 'queued';

-- name: FinishTarget :execrows
WITH operation AS (
	SELECT ao.id, ao.actor_user_id, ao.installation_id, ao.kind FROM administration_operations ao
	WHERE ao.id = sqlc.arg(id) AND ao.status = 'running' AND ao.mode = 'execute' FOR UPDATE
), changed AS (
	UPDATE administration_targets t SET status = sqlc.arg(status)::text, code = sqlc.arg(code)::text,
		result_id = sqlc.narg(result_id)::bigint, result_slug = sqlc.narg(result_slug)::text
	FROM operation o WHERE t.operation_id = o.id AND t.position = sqlc.arg(position)::int AND t.status IN ('queued', 'running')
		AND (sqlc.arg(status)::text <> 'unknown' OR t.status = 'running')
	RETURNING t.position, t.status, t.code
)
INSERT INTO audit_events (actor_user_id, installation_id, action, target, metadata)
SELECT o.actor_user_id, o.installation_id, 'organization.administration_item',
	'administration_operation:' || o.id,
	jsonb_build_object('position', t.position, 'kind', o.kind, 'status', t.status, 'code', t.code)
FROM operation o CROSS JOIN changed t;

-- name: FinalizeOperation :execrows
WITH locked AS (
	SELECT ao.id, ao.status, ao.kind, ao.actor_user_id, ao.installation_id FROM administration_operations ao WHERE ao.id = sqlc.arg(id) FOR UPDATE
), eligible AS (
	SELECT * FROM locked WHERE status IN ('queued', 'planning', 'running', 'ready')
	AND (sqlc.arg(status)::text = 'interrupted' OR (status = 'running' AND NOT EXISTS (
		SELECT 1 FROM administration_targets WHERE operation_id = sqlc.arg(id) AND status IN ('queued', 'running')
	)))
), remaining AS (
	UPDATE administration_targets t SET
		status = CASE WHEN t.status = 'running' THEN 'unknown' ELSE 'not_attempted' END,
		code = CASE WHEN t.status = 'running' THEN 'outcome_unknown' ELSE sqlc.arg(remaining_code)::text END
	FROM eligible e WHERE t.operation_id = e.id AND sqlc.arg(status)::text = 'interrupted' AND t.status IN ('queued', 'running')
	RETURNING t.position, t.status, t.code
), item_audits AS (
	INSERT INTO audit_events (actor_user_id, installation_id, action, target, metadata)
	SELECT e.actor_user_id, e.installation_id, 'organization.administration_item',
		'administration_operation:' || e.id,
		jsonb_build_object('position', t.position, 'kind', e.kind, 'status', t.status, 'code', t.code)
	FROM eligible e CROSS JOIN remaining t
), finished AS (
	UPDATE administration_operations o SET status = sqlc.arg(status)::text, completed_at = now()
	FROM eligible e WHERE o.id = e.id
	RETURNING o.id, o.kind, o.actor_user_id, o.installation_id
)
INSERT INTO audit_events (actor_user_id, installation_id, action, target, metadata)
SELECT f.actor_user_id, f.installation_id, 'organization.administration_completed',
	'administration_operation:' || f.id, jsonb_build_object('kind', f.kind, 'status', sqlc.arg(status)::text)
FROM finished f;

-- name: GetOperationStatus :one
SELECT status FROM administration_operations WHERE id = sqlc.arg(id);

-- name: IsCancellationRequested :one
SELECT (cancel_requested_at IS NOT NULL)::boolean AS requested FROM administration_operations WHERE id = sqlc.arg(id);

-- name: SetPrediction :execrows
WITH operation AS (
	SELECT id FROM administration_operations WHERE id = sqlc.arg(id) AND status = 'planning'
		AND mode = 'plan' AND cancel_requested_at IS NULL FOR UPDATE
)
UPDATE administration_targets t SET predicted_status = sqlc.arg(status)::text, predicted_code = sqlc.arg(code)::text
FROM operation o WHERE t.operation_id = o.id AND t.position = sqlc.arg(position)::int
	AND t.status = 'queued' AND t.predicted_status IS NULL;

-- name: MarkPlanReady :execrows
WITH locked AS (
	SELECT ao.id FROM administration_operations ao WHERE ao.id = sqlc.arg(id) FOR UPDATE
), prepared AS (
	UPDATE administration_operations o SET status = 'ready', completed_at = now(),
		plan_expires_at = now() + interval '1 hour'
	FROM locked l WHERE o.id = l.id AND o.mode = 'plan' AND o.status = 'planning'
		AND o.cancel_requested_at IS NULL AND NOT EXISTS (
			SELECT 1 FROM administration_targets t WHERE t.operation_id = o.id
				AND (t.predicted_status IS NULL OR t.predicted_code IS NULL)
		)
	RETURNING o.id, o.actor_user_id, o.installation_id, o.kind
)
INSERT INTO audit_events (actor_user_id, installation_id, action, target, metadata)
SELECT p.actor_user_id, p.installation_id, 'organization.administration_planned',
	'administration_operation:' || p.id, jsonb_build_object('kind', p.kind, 'status', 'ready')
FROM prepared p;
