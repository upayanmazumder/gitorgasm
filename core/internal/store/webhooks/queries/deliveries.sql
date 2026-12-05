-- name: InsertWebhookDelivery :execrows
INSERT INTO webhook_deliveries (delivery_id, event, action, installation_id, payload)
VALUES (sqlc.arg(delivery_id), sqlc.arg(event), sqlc.narg(action), sqlc.narg(installation_id), sqlc.arg(payload))
ON CONFLICT (delivery_id) DO NOTHING;

-- name: GetWebhookDelivery :one
SELECT delivery_id, event, action, installation_id, payload, processed_at, received_at
  FROM webhook_deliveries WHERE delivery_id = sqlc.arg(delivery_id);

-- name: FinishWebhookDelivery :exec
UPDATE webhook_deliveries
   SET processed_at = CASE WHEN sqlc.arg(err_text)::text = '' THEN now() ELSE processed_at END,
       last_error = left(NULLIF(sqlc.arg(err_text)::text, ''), sqlc.arg(max_len)::int)
 WHERE delivery_id = sqlc.arg(delivery_id);
