-- name: ReserveCoreBudget :one
		INSERT INTO installation_request_budgets AS b (installation_id, pending) VALUES (sqlc.arg(installation_id), 1)
		ON CONFLICT (installation_id) DO UPDATE
		SET (generation, reset_at, remaining, pending) = (
			SELECT CASE WHEN expired THEN b.generation + 1 ELSE b.generation END,
			       CASE WHEN expired THEN NULL ELSE b.reset_at END,
			       CASE WHEN expired THEN NULL WHEN blocked THEN b.remaining ELSE b.remaining - 1 END,
			       CASE WHEN expired AND blocked THEN 0 WHEN expired THEN 1
			            WHEN blocked OR b.reset_at IS NOT NULL THEN b.pending ELSE b.pending + 1 END
			FROM (SELECT b.reset_at <= statement_timestamp() AS expired,
			             greatest(b.retry_until, CASE WHEN b.remaining = 0 THEN b.reset_at END)
			                 > statement_timestamp() AS blocked) AS state
		)
		RETURNING b.generation,
		          greatest(old.retry_until, CASE WHEN old.remaining = 0 THEN old.reset_at END) AS blocked_until,
		          statement_timestamp()::timestamptz AS db_now;

-- name: ObserveCoreBudget :execrows
		WITH p AS (
			SELECT sqlc.arg(installation_id)::bigint AS installation_id, sqlc.arg(generation)::bigint AS generation,
			       sqlc.narg(reset_at)::timestamptz AS reset_at, sqlc.arg(remaining)::bigint AS remaining,
			       sqlc.narg(retry_until)::timestamptz AS retry_until
		)
		UPDATE installation_request_budgets AS b
		SET (reset_at, remaining, pending, retry_until) = (
			SELECT CASE WHEN seed THEN p.reset_at ELSE b.reset_at END,
			       CASE WHEN seed THEN greatest(0, p.remaining - (b.pending - 1))
			            WHEN same_window THEN least(b.remaining, p.remaining) ELSE b.remaining END,
			       CASE WHEN seed THEN 0 WHEN current_generation AND b.reset_at IS NULL THEN greatest(0, b.pending - 1)
			            ELSE b.pending END,
			       greatest(b.retry_until, CASE WHEN p.retry_until > statement_timestamp() THEN p.retry_until END,
			                CASE WHEN current_generation AND b.reset_at > statement_timestamp()
			                          AND b.reset_at <> p.reset_at AND p.remaining = 0 AND p.reset_at > statement_timestamp() THEN p.reset_at END)
			FROM (SELECT b.generation = p.generation AS current_generation,
			             b.generation = p.generation AND b.reset_at IS NULL AND p.reset_at > statement_timestamp() AS seed,
			             b.generation = p.generation AND b.reset_at = p.reset_at AND p.reset_at > statement_timestamp() AS same_window) AS state
		)
		FROM p
		WHERE b.installation_id = p.installation_id
		  AND ((b.generation = p.generation AND (b.reset_at IS NULL OR
		          (b.reset_at > statement_timestamp() AND p.reset_at > statement_timestamp() AND (
		           (b.reset_at = p.reset_at AND p.remaining < b.remaining) OR
		           (b.reset_at <> p.reset_at AND p.remaining = 0 AND (b.retry_until IS NULL OR p.reset_at > b.retry_until))))))
		       OR (p.retry_until > statement_timestamp() AND (b.retry_until IS NULL OR p.retry_until > b.retry_until)));

-- name: ReserveGraphQLBudget :one
		INSERT INTO installation_graphql_budgets AS b (installation_id, pending) VALUES (sqlc.arg(installation_id), 1)
		ON CONFLICT (installation_id) DO UPDATE
		SET (generation, reset_at, remaining, pending) = (
			SELECT CASE WHEN expired THEN b.generation + 1 ELSE b.generation END,
			       CASE WHEN expired THEN NULL ELSE b.reset_at END,
			       CASE WHEN expired THEN NULL WHEN blocked THEN b.remaining ELSE b.remaining - 1 END,
			       CASE WHEN expired AND blocked THEN 0 WHEN expired THEN 1
			            WHEN blocked OR b.reset_at IS NOT NULL THEN b.pending ELSE b.pending + 1 END
			FROM (SELECT b.reset_at <= statement_timestamp() AS expired,
			             greatest(b.retry_until, CASE WHEN b.remaining = 0 THEN b.reset_at END)
			                 > statement_timestamp() AS blocked) AS state
		)
		RETURNING b.generation,
		          greatest(old.retry_until, CASE WHEN old.remaining = 0 THEN old.reset_at END) AS blocked_until,
		          statement_timestamp()::timestamptz AS db_now;

-- name: ObserveGraphQLBudget :execrows
		WITH p AS (
			SELECT sqlc.arg(installation_id)::bigint AS installation_id, sqlc.arg(generation)::bigint AS generation,
			       sqlc.narg(reset_at)::timestamptz AS reset_at, sqlc.arg(remaining)::bigint AS remaining,
			       sqlc.narg(retry_until)::timestamptz AS retry_until
		)
		UPDATE installation_graphql_budgets AS b
		SET (reset_at, remaining, pending, retry_until) = (
			SELECT CASE WHEN seed THEN p.reset_at ELSE b.reset_at END,
			       CASE WHEN seed THEN greatest(0, p.remaining - (b.pending - 1))
			            WHEN same_window THEN least(b.remaining, p.remaining) ELSE b.remaining END,
			       CASE WHEN seed THEN 0 WHEN current_generation AND b.reset_at IS NULL THEN greatest(0, b.pending - 1)
			            ELSE b.pending END,
			       greatest(b.retry_until, CASE WHEN p.retry_until > statement_timestamp() THEN p.retry_until END,
			                CASE WHEN current_generation AND b.reset_at > statement_timestamp()
			                          AND b.reset_at <> p.reset_at AND p.remaining = 0 AND p.reset_at > statement_timestamp() THEN p.reset_at END)
			FROM (SELECT b.generation = p.generation AS current_generation,
			             b.generation = p.generation AND b.reset_at IS NULL AND p.reset_at > statement_timestamp() AS seed,
			             b.generation = p.generation AND b.reset_at = p.reset_at AND p.reset_at > statement_timestamp() AS same_window) AS state
		)
		FROM p
		WHERE b.installation_id = p.installation_id
		  AND ((b.generation = p.generation AND (b.reset_at IS NULL OR
		          (b.reset_at > statement_timestamp() AND p.reset_at > statement_timestamp() AND (
		           (b.reset_at = p.reset_at AND p.remaining < b.remaining) OR
		           (b.reset_at <> p.reset_at AND p.remaining = 0 AND (b.retry_until IS NULL OR p.reset_at > b.retry_until))))))
		       OR (p.retry_until > statement_timestamp() AND (b.retry_until IS NULL OR p.retry_until > b.retry_until)));
