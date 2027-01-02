package administration

const publicScope = `
	JOIN installations i ON i.github_id = o.installation_id
		AND i.account_id = o.account_id AND i.deleted_at IS NULL
	JOIN session_installations ui ON ui.installation_id = o.installation_id
		AND ui.user_id = o.actor_user_id`

// A missing, terminal, or abandoned job can never leave a publicly active receipt.
// This is a SELECT-only projection: a read must not race the worker by mutating progress.
const interruptedView = `
	LEFT JOIN river_job j ON j.id = o.river_job_id
	CROSS JOIN LATERAL (
		SELECT o.status IN ('queued', 'planning', 'running') AND (
			j.id IS NULL OR j.state IN ('cancelled', 'completed', 'discarded') OR
			(j.state = 'running' AND
				COALESCE(j.attempted_at, o.started_at, o.created_at) < now() - interval '30 minutes')
		) AS interrupted
	) stopped
	CROSS JOIN LATERAL (
		SELECT CASE WHEN stopped.interrupted THEN 'interrupted' ELSE o.status END AS status,
			CASE WHEN stopped.interrupted THEN
				COALESCE(j.finalized_at,
					CASE WHEN j.state = 'running' THEN COALESCE(j.attempted_at, o.started_at, o.created_at) + interval '30 minutes' END,
					o.started_at, o.created_at)
			ELSE o.completed_at END AS completed_at
	) receipt`

const summaryColumns = `o.id, o.kind, receipt.status, o.team_slug, o.role,
	o.target_count, o.created_at, receipt.completed_at, o.mode, o.plan_of,
	o.plan_expires_at, o.cancel_requested_at`
