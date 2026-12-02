package people

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// Publish replaces the entire directory only after the final durable cursor is complete.
// A nonzero result must be enqueued for scoring by InsertTx before this transaction commits.
func Publish(ctx context.Context, tx pgx.Tx, installationID, runID int64, at time.Time) (int64, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:scoring_input:' || $1::bigint::text, 0))`, installationID); err != nil {
		return 0, fmt.Errorf("lock people scoring input: %w", err)
	}
	var resource string
	err := tx.QueryRow(ctx, `SELECT r.cursor->>'resource' FROM people_sync_runs r
		JOIN installations i ON i.github_id = r.installation_id AND i.deleted_at IS NULL AND i.suspended_at IS NULL
		WHERE r.id = $1 AND r.installation_id = $2 FOR UPDATE OF r`, runID, installationID).Scan(&resource)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, store.ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("read completed people run: %w", err)
	}
	if resource != ResourceComplete {
		return 0, ErrIncomplete
	}
	for _, statement := range []string{
		`DELETE FROM teams WHERE installation_id = $1`,
		`DELETE FROM organization_members WHERE installation_id = $1`,
		`DELETE FROM organization_invitations WHERE installation_id = $1`,
	} {
		if _, err := tx.Exec(ctx, statement, installationID); err != nil {
			return 0, fmt.Errorf("replace published people directory: %w", err)
		}
	}
	for _, statement := range []string{
		`INSERT INTO teams (installation_id, github_id, slug, name, description, privacy)
		 SELECT DISTINCT ON (t.id) $2, t.id, t.slug, t.name, t.description, t.privacy
		 FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows)
		 AS t(id bigint, slug text, name text, description text, privacy text)
		 WHERE p.run_id = $1 AND p.resource = 'teams' ORDER BY t.id, p.page_number DESC`,
		`INSERT INTO organization_members (installation_id, github_user_id, login, role)
		 SELECT DISTINCT ON (m.id) $2, m.id, m.login,
		 CASE WHEN EXISTS (SELECT 1 FROM people_sync_pages owners CROSS JOIN LATERAL jsonb_to_recordset(owners.rows)
		 AS owner(id bigint) WHERE owners.run_id = $1 AND owners.resource = 'owners' AND owner.id = m.id)
		 THEN 'admin' ELSE 'member' END
		 FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows) AS m(id bigint, login text)
		 WHERE p.run_id = $1 AND p.resource IN ('members', 'owners')
		 ORDER BY m.id, p.page_number DESC, p.resource`,
		`INSERT INTO team_memberships (installation_id, team_id, github_user_id, login, role)
		 SELECT DISTINCT ON (p.parent_id, m.id) $2, p.parent_id, m.id, m.login,
		 CASE WHEN EXISTS (SELECT 1 FROM people_sync_pages maintainers CROSS JOIN LATERAL jsonb_to_recordset(maintainers.rows)
		 AS maintainer(id bigint) WHERE maintainers.run_id = $1 AND maintainers.resource = 'team_maintainers'
		 AND maintainers.parent_id = p.parent_id AND maintainer.id = m.id)
		 THEN 'maintainer' ELSE 'member' END
		 FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows) AS m(id bigint, login text)
		 JOIN teams t ON t.installation_id = $2 AND t.github_id = p.parent_id
		 JOIN organization_members om ON om.installation_id = $2 AND om.github_user_id = m.id
		 WHERE p.run_id = $1 AND p.resource IN ('team_members', 'team_maintainers')
		 ORDER BY p.parent_id, m.id, p.page_number DESC, p.resource`,
		`INSERT INTO team_repositories (installation_id, team_id, repository_id)
		 SELECT DISTINCT $2, p.parent_id, r.github_id
		 FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows) AS candidate(id bigint)
		 JOIN teams t ON t.installation_id = $2 AND t.github_id = p.parent_id
		 JOIN repositories r ON r.installation_id = $2 AND r.github_id = candidate.id AND r.deleted_at IS NULL
		 WHERE p.run_id = $1 AND p.resource = 'team_repositories'`,
		`INSERT INTO organization_invitations (installation_id, github_id, invitee_id, invitee_login, role, invited_at, team_count)
		 SELECT DISTINCT ON (invitation.id) $2, invitation.id, invitation.invitee_id, invitation.invitee_login,
		 invitation.role, invitation.invited_at, invitation.team_count
		 FROM people_sync_pages p CROSS JOIN LATERAL jsonb_to_recordset(p.rows)
		 AS invitation(id bigint, invitee_id bigint, invitee_login text, role text, invited_at timestamptz, team_count integer)
		 WHERE p.run_id = $1 AND p.resource = 'invitations' ORDER BY invitation.id, p.page_number DESC`,
	} {
		if _, err := tx.Exec(ctx, statement, runID, installationID); err != nil {
			return 0, fmt.Errorf("publish staged people rows: %w", err)
		}
	}
	digest, err := membershipDigest(ctx, tx, installationID)
	if err != nil {
		return 0, err
	}
	var changed bool
	err = tx.QueryRow(ctx, `SELECT membership_digest IS DISTINCT FROM $2 FROM people_sync_state
		WHERE installation_id = $1 FOR UPDATE`, installationID, digest).Scan(&changed)
	if err != nil {
		return 0, fmt.Errorf("read people membership digest: %w", err)
	}
	var generation int64
	if changed {
		err := tx.QueryRow(ctx, `UPDATE scoring_state SET generation = generation + 1
			WHERE installation_id = $1 AND generation > 0 RETURNING generation`, installationID).Scan(&generation)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("advance directory scoring generation: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE people_sync_state SET last_succeeded_at = $2,
		last_finished_at = $2, last_error_code = NULL, membership_digest = $3 WHERE installation_id = $1`,
		installationID, at, digest); err != nil {
		return 0, fmt.Errorf("record people publication: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM people_sync_runs WHERE id = $1 AND installation_id = $2`, runID, installationID); err != nil {
		return 0, fmt.Errorf("clear successful people staging: %w", err)
	}
	return generation, nil
}

// Include team definitions independently, so empty and removed teams change the digest.
func membershipDigest(ctx context.Context, q store.DBTX, installationID int64) (string, error) {
	rows, err := q.Query(ctx, `SELECT canonical FROM (
		SELECT 1 AS section, t.github_id AS team_id, 0::bigint AS resource_id,
		jsonb_build_array('team', t.github_id, t.slug, t.name)::text AS canonical
		FROM teams t WHERE t.installation_id = $1
		UNION ALL
		SELECT 2, m.team_id, m.github_user_id,
		jsonb_build_array('member', m.team_id, m.github_user_id, m.login, m.role)::text
		FROM team_memberships m WHERE m.installation_id = $1
		UNION ALL
		SELECT 3, tr.team_id, tr.repository_id,
		jsonb_build_array('repository', tr.team_id, tr.repository_id, r.full_name)::text
		FROM team_repositories tr JOIN repositories r
		ON r.installation_id = tr.installation_id AND r.github_id = tr.repository_id
		WHERE tr.installation_id = $1 AND r.deleted_at IS NULL
	) inputs ORDER BY section, team_id, resource_id`, installationID)
	if err != nil {
		return "", fmt.Errorf("read canonical people membership: %w", err)
	}
	defer rows.Close()
	digest := sha256.New()
	for rows.Next() {
		var canonical []byte
		if err := rows.Scan(&canonical); err != nil {
			return "", fmt.Errorf("scan canonical people membership: %w", err)
		}
		if _, err := digest.Write(canonical); err != nil {
			return "", fmt.Errorf("hash people membership: %w", err)
		}
		if _, err := digest.Write([]byte{'\n'}); err != nil {
			return "", fmt.Errorf("hash people membership separator: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("iterate canonical people membership: %w", err)
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}
