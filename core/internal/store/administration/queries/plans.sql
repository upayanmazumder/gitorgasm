-- name: LockPlanForConfirmation :one
SELECT o.mode, o.status,
	COALESCE(o.plan_expires_at <= clock_timestamp(), false)::boolean AS expired
FROM administration_operations o
JOIN installations i ON i.github_id = o.installation_id
	AND i.account_id = o.account_id AND i.deleted_at IS NULL
JOIN session_installations ui ON ui.installation_id = o.installation_id
	AND ui.user_id = o.actor_user_id AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')
WHERE o.id = sqlc.arg(id) AND o.actor_user_id = sqlc.arg(actor_user_id)::bigint
	AND o.installation_id = sqlc.arg(installation_id)::bigint AND o.account_id = sqlc.arg(account_id)::bigint
FOR UPDATE OF o;

-- name: LockConfirmationByIdempotencyKey :one
SELECT o.id, o.fingerprint FROM administration_operations o
JOIN installations i ON i.github_id = o.installation_id
	AND i.account_id = o.account_id AND i.deleted_at IS NULL
JOIN session_installations ui ON ui.installation_id = o.installation_id
	AND ui.user_id = o.actor_user_id AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')
WHERE o.actor_user_id = sqlc.arg(actor_user_id)::bigint AND o.installation_id = sqlc.arg(installation_id)::bigint
	AND o.account_id = sqlc.arg(account_id)::bigint
	AND o.idempotency_key = sqlc.arg(idempotency_key)::text FOR UPDATE OF o;

-- name: LockOperationForCancel :one
SELECT o.status FROM administration_operations o
JOIN installations i ON i.github_id = o.installation_id
	AND i.account_id = o.account_id AND i.deleted_at IS NULL
JOIN session_installations ui ON ui.installation_id = o.installation_id
	AND ui.user_id = o.actor_user_id AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex')
WHERE o.id = sqlc.arg(id) AND o.actor_user_id = sqlc.arg(actor_user_id)::bigint
	AND o.installation_id = sqlc.arg(installation_id)::bigint FOR UPDATE OF o;

-- name: RequestCancellation :exec
WITH cancelled AS (
	UPDATE administration_operations ao SET cancel_requested_at = now()
	WHERE ao.id = sqlc.arg(id) AND ao.actor_user_id = sqlc.arg(actor_user_id)::bigint AND ao.cancel_requested_at IS NULL
		AND EXISTS (SELECT FROM session_installations ui
			WHERE ui.installation_id = ao.installation_id AND ui.user_id = ao.actor_user_id AND ui.session_id_hash = decode(NULLIF(current_setting('app.session_id_hash', true), ''), 'hex'))
	RETURNING ao.id, ao.actor_user_id, ao.installation_id, ao.kind, ao.status
)
INSERT INTO audit_events (actor_user_id, installation_id, action, target, request_id, metadata)
SELECT c.actor_user_id, c.installation_id, 'organization.administration_cancelled',
	'administration_operation:' || c.id, NULLIF(sqlc.arg(request_id)::text, ''), jsonb_build_object('kind', c.kind, 'status', c.status)
FROM cancelled c;
