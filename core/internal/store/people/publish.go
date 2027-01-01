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
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people/peopledb"
)

// Publish replaces the entire directory only after the final durable cursor is complete.
// A nonzero result must be enqueued for scoring by InsertTx before this transaction commits.
func Publish(ctx context.Context, tx pgx.Tx, installationID, runID int64, at time.Time) (int64, error) {
	if err := store.LockScoringInput(ctx, tx, installationID); err != nil {
		return 0, fmt.Errorf("lock people scoring input: %w", err)
	}
	resource, err := queries.GetCompletedRunResource(ctx, tx, peopledb.GetCompletedRunResourceParams{RunID: runID, InstallationID: installationID})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, store.ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("read completed people run: %w", err)
	}
	if resource != ResourceComplete {
		return 0, ErrIncomplete
	}
	if err := replaceDirectory(ctx, tx, installationID, runID); err != nil {
		return 0, err
	}
	digest, err := membershipDigest(ctx, tx, installationID)
	if err != nil {
		return 0, err
	}
	changed, err := queries.LockMembershipDigestChanged(ctx, tx, peopledb.LockMembershipDigestChangedParams{
		InstallationID: installationID, Digest: digest,
	})
	if err != nil {
		return 0, fmt.Errorf("read people membership digest: %w", err)
	}
	var generation int64
	if changed {
		generation, err = queries.AdvanceScoringGeneration(ctx, tx, installationID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("advance directory scoring generation: %w", err)
		}
	}
	if err := queries.RecordPublication(ctx, tx, peopledb.RecordPublicationParams{
		InstallationID: installationID, At: at, Digest: digest,
	}); err != nil {
		return 0, fmt.Errorf("record people publication: %w", err)
	}
	if err := queries.DeleteRun(ctx, tx, peopledb.DeleteRunParams{RunID: runID, InstallationID: installationID}); err != nil {
		return 0, fmt.Errorf("clear successful people staging: %w", err)
	}
	return generation, nil
}

// replaceDirectory clears the published mirror and republishes it from the staged pages.
func replaceDirectory(ctx context.Context, tx pgx.Tx, installationID, runID int64) error {
	for _, statement := range []func(context.Context, peopledb.DBTX, int64) error{
		queries.DeleteTeams,
		queries.DeleteOrganizationMembers,
		queries.DeleteOrganizationInvitations,
	} {
		if err := statement(ctx, tx, installationID); err != nil {
			return fmt.Errorf("replace published people directory: %w", err)
		}
	}
	staged := peopledb.PublishTeamsParams{InstallationID: installationID, RunID: runID}
	for _, statement := range []func() error{
		func() error { return queries.PublishTeams(ctx, tx, staged) },
		func() error {
			return queries.PublishOrganizationMembers(ctx, tx, peopledb.PublishOrganizationMembersParams(staged))
		},
		func() error {
			return queries.PublishTeamMemberships(ctx, tx, peopledb.PublishTeamMembershipsParams(staged))
		},
		func() error {
			return queries.PublishTeamRepositories(ctx, tx, peopledb.PublishTeamRepositoriesParams(staged))
		},
		func() error {
			return queries.PublishOrganizationInvitations(ctx, tx, peopledb.PublishOrganizationInvitationsParams(staged))
		},
	} {
		if err := statement(); err != nil {
			return fmt.Errorf("publish staged people rows: %w", err)
		}
	}
	return nil
}

// scoringInputVersion changes the digest when team scoring input changes shape, so the next publication rescores.
const scoringInputVersion = "team-id-v1"

// Include team definitions independently, so empty and removed teams change the digest.
func membershipDigest(ctx context.Context, q store.DBTX, installationID int64) (string, error) {
	rows, err := queries.ListMembershipCanonical(ctx, q, installationID)
	if err != nil {
		return "", fmt.Errorf("read canonical people membership: %w", err)
	}
	digest := sha256.New()
	if _, err := digest.Write([]byte(scoringInputVersion + "\n")); err != nil {
		return "", fmt.Errorf("hash people membership version: %w", err)
	}
	for _, canonical := range rows {
		if _, err := digest.Write([]byte(canonical)); err != nil {
			return "", fmt.Errorf("hash people membership: %w", err)
		}
		if _, err := digest.Write([]byte{'\n'}); err != nil {
			return "", fmt.Errorf("hash people membership separator: %w", err)
		}
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}
