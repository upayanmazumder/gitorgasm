-- name: GetCompletedRunResource :one
SELECT coalesce(r.cursor->>'resource', '')::text AS resource FROM people_sync_runs r
JOIN installations i ON i.github_id = r.installation_id AND i.deleted_at IS NULL AND i.suspended_at IS NULL
WHERE r.id = sqlc.arg(run_id)::bigint AND r.installation_id = sqlc.arg(installation_id)::bigint FOR UPDATE OF r;

-- name: DeleteTeams :exec
DELETE FROM teams WHERE installation_id = sqlc.arg(installation_id)::bigint;

-- name: DeleteOrganizationMembers :exec
DELETE FROM organization_members WHERE installation_id = sqlc.arg(installation_id)::bigint;

-- name: DeleteOrganizationInvitations :exec
DELETE FROM organization_invitations WHERE installation_id = sqlc.arg(installation_id)::bigint;

-- name: PublishTeams :exec
INSERT INTO teams (installation_id, github_id, slug, name, description, privacy)
SELECT DISTINCT ON (t.id) sqlc.arg(installation_id)::bigint, t.id, t.slug, t.name, t.description, t.privacy
FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows)
AS t(id bigint, slug text, name text, description text, privacy text)
WHERE p.run_id = sqlc.arg(run_id)::bigint AND p.resource = 'teams' ORDER BY t.id, p.page_number DESC;

-- name: PublishOrganizationMembers :exec
INSERT INTO organization_members (installation_id, github_user_id, login, role)
SELECT DISTINCT ON (m.id) sqlc.arg(installation_id)::bigint, m.id, m.login,
CASE WHEN EXISTS (SELECT 1 FROM people_sync_pages owners CROSS JOIN LATERAL jsonb_to_recordset(owners.rows)
AS owner(id bigint) WHERE owners.run_id = sqlc.arg(run_id)::bigint AND owners.resource = 'owners' AND owner.id = m.id)
THEN 'admin' ELSE 'member' END
FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows) AS m(id bigint, login text)
WHERE p.run_id = sqlc.arg(run_id)::bigint AND p.resource IN ('members', 'owners')
ORDER BY m.id, p.page_number DESC, p.resource;

-- name: PublishTeamMemberships :exec
INSERT INTO team_memberships (installation_id, team_id, github_user_id, login, role)
SELECT DISTINCT ON (p.parent_id, m.id) sqlc.arg(installation_id)::bigint, p.parent_id, m.id, m.login,
CASE WHEN EXISTS (SELECT 1 FROM people_sync_pages maintainers CROSS JOIN LATERAL jsonb_to_recordset(maintainers.rows)
AS maintainer(id bigint) WHERE maintainers.run_id = sqlc.arg(run_id)::bigint AND maintainers.resource = 'team_maintainers'
AND maintainers.parent_id = p.parent_id AND maintainer.id = m.id)
THEN 'maintainer' ELSE 'member' END
FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows) AS m(id bigint, login text)
JOIN teams t ON t.installation_id = sqlc.arg(installation_id)::bigint AND t.github_id = p.parent_id
JOIN organization_members om ON om.installation_id = sqlc.arg(installation_id)::bigint AND om.github_user_id = m.id
WHERE p.run_id = sqlc.arg(run_id)::bigint AND p.resource IN ('team_members', 'team_maintainers')
ORDER BY p.parent_id, m.id, p.page_number DESC, p.resource;

-- name: PublishTeamRepositories :exec
INSERT INTO team_repositories (installation_id, team_id, repository_id)
SELECT DISTINCT sqlc.arg(installation_id)::bigint, p.parent_id, r.github_id
FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows) AS candidate(id bigint)
JOIN teams t ON t.installation_id = sqlc.arg(installation_id)::bigint AND t.github_id = p.parent_id
JOIN repositories r ON r.installation_id = sqlc.arg(installation_id)::bigint AND r.github_id = candidate.id AND r.deleted_at IS NULL
WHERE p.run_id = sqlc.arg(run_id)::bigint AND p.resource = 'team_repositories';

-- name: PublishOrganizationInvitations :exec
INSERT INTO organization_invitations (installation_id, github_id, invitee_id, invitee_login, role, invited_at, team_count)
SELECT DISTINCT ON (invitation.id) sqlc.arg(installation_id)::bigint, invitation.id, invitation.invitee_id, invitation.invitee_login,
invitation.role, invitation.invited_at, invitation.team_count
FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows)
AS invitation(id bigint, invitee_id bigint, invitee_login text, role text, invited_at timestamptz, team_count integer)
WHERE p.run_id = sqlc.arg(run_id)::bigint AND p.resource = 'invitations' ORDER BY invitation.id, p.page_number DESC;

-- Include team definitions independently, so empty and removed teams change the digest.
-- name: ListMembershipCanonical :many
SELECT canonical::text AS canonical FROM (
	SELECT 1 AS section, t.github_id AS team_id, 0::bigint AS resource_id,
	jsonb_build_array('team', t.github_id, t.slug, t.name)::text AS canonical
	FROM teams t WHERE t.installation_id = sqlc.arg(installation_id)::bigint
	UNION ALL
	SELECT 2, m.team_id, m.github_user_id,
	jsonb_build_array('member', m.team_id, m.github_user_id, m.login, m.role)::text
	FROM team_memberships m WHERE m.installation_id = sqlc.arg(installation_id)::bigint
	UNION ALL
	SELECT 3, tr.team_id, tr.repository_id,
	jsonb_build_array('repository', tr.team_id, tr.repository_id, r.full_name)::text
	FROM team_repositories tr JOIN repositories r
	ON r.installation_id = tr.installation_id AND r.github_id = tr.repository_id
	WHERE tr.installation_id = sqlc.arg(installation_id)::bigint AND r.deleted_at IS NULL
) inputs ORDER BY section, team_id, resource_id;

-- name: LockMembershipDigestChanged :one
SELECT membership_digest IS DISTINCT FROM sqlc.arg(digest)::text AS changed FROM people_sync_state
WHERE installation_id = sqlc.arg(installation_id)::bigint FOR UPDATE;

-- name: AdvanceScoringGeneration :one
UPDATE scoring_state SET generation = generation + 1
WHERE installation_id = sqlc.arg(installation_id)::bigint AND generation > 0 RETURNING generation;

-- name: RecordPublication :exec
UPDATE people_sync_state SET last_succeeded_at = sqlc.arg(at)::timestamptz,
last_finished_at = sqlc.arg(at)::timestamptz, last_error_code = NULL, membership_digest = sqlc.arg(digest)::text
WHERE installation_id = sqlc.arg(installation_id)::bigint;

-- name: DeleteRun :exec
DELETE FROM people_sync_runs WHERE id = sqlc.arg(run_id)::bigint AND installation_id = sqlc.arg(installation_id)::bigint;
