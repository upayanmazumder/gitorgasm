-- name: InsertOperation :one
INSERT INTO administration_operations
	(id, installation_id, account_id, actor_user_id, session_hash, idempotency_key,
	 fingerprint, kind, team_slug, role, target_count, mode, plan_of, payload)
SELECT sqlc.arg(id)::text, i.github_id, i.account_id, ui.user_id, sqlc.arg(session_hash)::bytea, sqlc.arg(idempotency_key)::text,
	sqlc.arg(fingerprint)::bytea, sqlc.arg(kind)::text,
	CASE WHEN sqlc.arg(kind)::text IN ('team_membership', 'team_member_removal') THEN sqlc.arg(team_slug)::text ELSE NULL END,
	CASE WHEN sqlc.arg(kind)::text = 'organization_role' THEN sqlc.arg(role)::text ELSE NULL END,
	sqlc.arg(target_count)::int, sqlc.arg(mode)::text, sqlc.narg(plan_of)::text, sqlc.arg(payload)::jsonb
FROM installations i
JOIN session_installations ui ON ui.installation_id = i.github_id AND ui.user_id = sqlc.arg(actor_user_id)::bigint AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')
WHERE i.github_id = sqlc.arg(installation_id)::bigint AND i.account_id = sqlc.arg(account_id)::bigint AND i.deleted_at IS NULL
ON CONFLICT (actor_user_id, installation_id, idempotency_key) DO NOTHING
RETURNING id;

-- name: LockOperationByIdempotencyKey :one
SELECT o.id, o.fingerprint FROM administration_operations o
JOIN installations i ON i.github_id = o.installation_id
	AND i.account_id = o.account_id AND i.deleted_at IS NULL
JOIN session_installations ui ON ui.installation_id = o.installation_id
	AND ui.user_id = o.actor_user_id AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')
WHERE o.actor_user_id = sqlc.arg(actor_user_id)::bigint AND o.installation_id = sqlc.arg(installation_id)::bigint
	AND o.idempotency_key = sqlc.arg(idempotency_key)::text AND o.account_id = sqlc.arg(account_id)::bigint FOR UPDATE OF o;

-- name: InsertTarget :execrows
-- The API inserts targets only into an operation of the bound session's own granted installation.
INSERT INTO administration_targets (operation_id, position, target_kind, target_ref, login)
SELECT o.id, sqlc.arg(position)::int, sqlc.arg(target_kind), sqlc.arg(target_ref), sqlc.narg(login)
FROM administration_operations o
JOIN session_installations ui ON ui.installation_id = o.installation_id AND ui.user_id = o.actor_user_id AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')
WHERE o.id = sqlc.arg(operation_id) AND o.actor_user_id = sqlc.arg(actor_user_id)::bigint;

-- name: HasCapacity :one
SELECT public.app_administration_has_capacity(sqlc.arg(actor_user_id)::bigint, sqlc.arg(installation_id)::bigint, sqlc.arg(self)::text)::boolean AS allowed;

-- name: SetJobID :execrows
UPDATE administration_operations o SET river_job_id = sqlc.arg(job_id)::bigint
WHERE o.id = sqlc.arg(id) AND o.actor_user_id = sqlc.arg(actor_user_id)::bigint AND o.status = 'queued'
	AND (o.river_job_id IS NULL OR o.river_job_id = sqlc.arg(job_id)::bigint)
	AND EXISTS (SELECT FROM session_installations ui
		WHERE ui.installation_id = o.installation_id AND ui.user_id = o.actor_user_id AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex'));

-- name: HasIdempotencyKey :one
SELECT EXISTS (
	SELECT 1 FROM administration_operations o
	JOIN installations i ON i.github_id = o.installation_id
		AND i.account_id = o.account_id AND i.deleted_at IS NULL
	JOIN session_installations ui ON ui.installation_id = o.installation_id
		AND ui.user_id = o.actor_user_id AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')
	WHERE o.actor_user_id = sqlc.arg(actor_user_id)::bigint AND o.installation_id = sqlc.arg(installation_id)::bigint
		AND o.idempotency_key = sqlc.arg(idempotency_key)::text
) AS found;

-- name: ReadRawOperation :many
-- The worker finalizes stopped work after access ended, so this read needs no grant.
SELECT o.id, o.kind, o.status, o.team_slug, o.role,
	o.target_count, o.created_at, o.completed_at, o.mode, o.plan_of,
	o.plan_expires_at, o.cancel_requested_at, o.payload,
	t.target_kind, COALESCE(t.target_ref, lower(t.login))::text AS target_ref, t.login,
	t.status AS target_status, t.code AS target_code,
	t.predicted_status, t.predicted_code, t.result_id, t.result_slug
FROM administration_operations o
JOIN administration_targets t ON t.operation_id = o.id
WHERE o.id = sqlc.arg(id)
	AND o.actor_user_id = sqlc.arg(actor_user_id)::bigint
	AND o.installation_id = sqlc.arg(installation_id)::bigint
ORDER BY t.position;

-- name: ReadSessionOperation :many
-- The API's read of ReadRawOperation, limited to the bound session's own grant.
SELECT o.id, o.kind, o.status, o.team_slug, o.role,
	o.target_count, o.created_at, o.completed_at, o.mode, o.plan_of,
	o.plan_expires_at, o.cancel_requested_at, o.payload,
	t.target_kind, COALESCE(t.target_ref, lower(t.login))::text AS target_ref, t.login,
	t.status AS target_status, t.code AS target_code,
	t.predicted_status, t.predicted_code, t.result_id, t.result_slug
FROM administration_operations o
JOIN administration_targets t ON t.operation_id = o.id
JOIN session_installations ui ON ui.installation_id = o.installation_id AND ui.user_id = o.actor_user_id AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')
WHERE o.id = sqlc.arg(id)
	AND o.actor_user_id = sqlc.arg(actor_user_id)::bigint
	AND o.installation_id = sqlc.arg(installation_id)::bigint
ORDER BY t.position;
