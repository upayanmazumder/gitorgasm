package tenancy

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy/tenancydb"
)

// RepositorySyncDelta summarizes repository metadata changes that affect snapshots.
type RepositorySyncDelta struct {
	ScoreAffected bool
	PublicExposed bool
	Added         int64 // repositories that were not live in this installation before the pass
	Removed       int64 // repositories the pass tombstoned
	// BranchChanged lists live repositories of this page whose default branch is now another one.
	BranchChanged []int64
}

// MetadataScoreUpdate describes a scoring generation bumped by repository metadata changes.
type MetadataScoreUpdate struct {
	Generation        int64
	InputProvisional  bool
	ProvisionalBucket *time.Time
}

// ErrRepositoryHeldElsewhere means another installation held a repository of the page when it was written,
// for example because its holder changed after the page asked GitHub. The page rolled back and a retry asks again.
var ErrRepositoryHeldElsewhere = errors.New("a repository of the page is held by another installation")

// HeldRepository is a listed repository whose row another installation holds.
type HeldRepository struct {
	RepositoryID int64
	Holder       int64
	// SameAccount means the holder belongs to this installation's account, such as an earlier installation of it.
	SameAccount bool
}

// RepositoriesHeldElsewhere returns which of ids another installation holds, with that installation and
// whether it belongs to this installation's own account.
func RepositoriesHeldElsewhere(ctx context.Context, q store.DBTX, installationID int64, ids []int64) ([]HeldRepository, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// sqlc cannot express: a call to a SECURITY DEFINER set-returning function with named output columns
	rows, err := q.Query(ctx, `SELECT repository_id, holder_installation, same_account FROM public.app_transferred_repository_holders($1, $2)`, installationID, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (HeldRepository, error) {
		var h HeldRepository
		err := row.Scan(&h.RepositoryID, &h.Holder, &h.SameAccount)
		return h, err
	})
}

// InstallationAccount returns the GitHub account ID the installation belongs to.
func InstallationAccount(ctx context.Context, q store.DBTX, installationID int64) (int64, error) {
	return queries.GetInstallationAccount(ctx, q, installationID)
}

// UpsertRepositories writes one page of repositories in a single statement.
func UpsertRepositories(ctx context.Context, q store.DBTX, installationID int64, repos []models.Repository, syncedAt time.Time) error {
	_, err := SyncRepositoriesPage(ctx, q, installationID, repos, syncedAt, nil)
	return err
}

// SyncRepositoriesPage writes one page of repositories and reports whether score-visible metadata changed.
// It first releases each repository in release that its recorded holder still holds; a repository another
// installation holds otherwise fails the write with ErrRepositoryHeldElsewhere under RLS.
func SyncRepositoriesPage(ctx context.Context, q store.DBTX, installationID int64, repos []models.Repository, syncedAt time.Time, release []HeldRepository) (RepositorySyncDelta, error) {
	if len(repos) == 0 {
		return RepositorySyncDelta{}, nil
	}
	n := len(repos)
	ids, owners, stars := make([]int64, n), make([]int64, n), make([]int32, n)
	names, fulls, vis, branches := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	descs, langs := make([]*string, n), make([]*string, n)
	priv, fork, arch := make([]bool, n), make([]bool, n), make([]bool, n)
	sizes := make([]*int64, n)
	pushed, updated, created := make([]*time.Time, n), make([]*time.Time, n), make([]*time.Time, n)
	for i, r := range repos {
		ids[i], owners[i], stars[i] = r.ID, r.Owner.ID, int32(min(r.StargazersCount, math.MaxInt32)) //nolint:gosec // clamped
		names[i], fulls[i], vis[i], branches[i] = r.Name, r.FullName, r.Visibility, r.DefaultBranch
		descs[i], langs[i] = r.Description, r.Language
		priv[i], fork[i], arch[i] = r.Private, r.Fork, r.Archived
		sizes[i] = r.Size
		pushed[i], updated[i], created[i] = r.PushedAt, r.UpdatedAt, r.CreatedAt
	}
	if len(release) > 0 {
		releaseIDs, holders := make([]int64, len(release)), make([]int64, len(release))
		for i, h := range release {
			releaseIDs[i], holders[i] = h.RepositoryID, h.Holder
		}
		if _, err := q.Exec(ctx, `SELECT public.app_release_confirmed_transfers($1, $2, $3)`, installationID, releaseIDs, holders); err != nil {
			return RepositorySyncDelta{}, err
		}
	}
	var delta RepositorySyncDelta
	// sqlc cannot express: unnest over arrays with NULL elements (nullable text/bigint/timestamptz[]); generated slices cannot hold NULL
	err := q.QueryRow(ctx, `
		WITH existing AS (
			SELECT github_id, full_name, private, deleted_at, default_branch
			FROM repositories
			WHERE installation_id = $1 AND github_id = ANY($3::bigint[])
		), upserted AS (
			INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, description, private, fork,
			                          archived, visibility, default_branch, language, stargazers, pushed_at,
			                          github_updated_at, synced_at, deleted_at, github_size, github_created_at)
			SELECT t.id, $1, t.owner, t.name, t.fullname, t.descr, t.priv, t.fork, t.arch, NULLIF(t.vis, ''),
			       NULLIF(t.branch, ''), t.lang, t.stars, t.pushed, t.updated, $2, NULL, t.size, t.created
			  FROM unnest($3::bigint[], $4::bigint[], $5::text[], $6::text[], $7::text[], $8::bool[], $9::bool[],
			              $10::bool[], $11::text[], $12::text[], $13::text[], $14::int[], $15::timestamptz[],
			              $16::timestamptz[], $17::bigint[], $18::timestamptz[])
			       AS t(id, owner, name, fullname, descr, priv, fork, arch, vis, branch, lang, stars, pushed, updated, size, created)
			ON CONFLICT (github_id) DO UPDATE
			   SET installation_id = EXCLUDED.installation_id, owner_id = EXCLUDED.owner_id, name = EXCLUDED.name,
			       full_name = EXCLUDED.full_name, description = EXCLUDED.description, private = EXCLUDED.private,
			       fork = EXCLUDED.fork, archived = EXCLUDED.archived, visibility = EXCLUDED.visibility,
			       default_branch = EXCLUDED.default_branch, language = EXCLUDED.language,
			       stargazers = EXCLUDED.stargazers, pushed_at = EXCLUDED.pushed_at,
			       github_updated_at = EXCLUDED.github_updated_at, synced_at = EXCLUDED.synced_at, deleted_at = NULL,
			       github_size = COALESCE(EXCLUDED.github_size, repositories.github_size),
			       github_created_at = COALESCE(EXCLUDED.github_created_at, repositories.github_created_at)
			RETURNING github_id, full_name, private, default_branch
		)
		SELECT COALESCE(bool_or(e.full_name IS DISTINCT FROM u.full_name OR e.private IS DISTINCT FROM u.private OR e.deleted_at IS NOT NULL), false),
		       COALESCE(bool_or(NOT e.private AND e.deleted_at IS NULL AND u.private), false),
		       (SELECT count(*) FROM upserted n
		         WHERE NOT EXISTS (SELECT FROM existing x WHERE x.github_id = n.github_id AND x.deleted_at IS NULL))::bigint,
		       COALESCE(array_agg(u.github_id ORDER BY u.github_id) FILTER (WHERE e.deleted_at IS NULL AND u.default_branch IS NOT NULL
		         AND e.default_branch IS DISTINCT FROM u.default_branch), '{}')::bigint[]
		FROM upserted u
		JOIN existing e ON e.github_id = u.github_id`,
		installationID, syncedAt, ids, owners, names, fulls, descs, priv, fork, arch, vis, branches, langs, stars,
		pushed, updated, sizes, created).Scan(&delta.ScoreAffected, &delta.PublicExposed, &delta.Added, &delta.BranchChanged)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "42501" {
		return RepositorySyncDelta{}, fmt.Errorf("%w: %w", ErrRepositoryHeldElsewhere, err)
	}
	return delta, err
}

// Fork is a stored fork; Resolved means its parent was looked up before.
type Fork struct {
	ID       int64
	FullName string
	Resolved bool
}

// Forks returns the stored forks among ids.
func Forks(ctx context.Context, q store.DBTX, installationID int64, ids []int64) ([]Fork, error) {
	rows, err := queries.ListForks(ctx, q, tenancydb.ListForksParams{InstallationID: installationID, Ids: ids})
	if err != nil {
		return nil, err
	}
	forks := make([]Fork, len(rows))
	for i, row := range rows {
		forks[i] = Fork{ID: row.GithubID, FullName: row.FullName, Resolved: row.Resolved}
	}
	return forks, nil
}

// SetRepositoryParent records a fork's parent and reports whether the stored name or branch changed. An empty
// parentFullName means no parent could be looked up; a parent with an empty parentDefaultBranch is one the
// installation cannot read, stored as an empty branch rather than NULL so that an earlier release still compares.
func SetRepositoryParent(ctx context.Context, q store.DBTX, installationID, repoID int64, parentFullName, parentDefaultBranch string) (bool, error) {
	n, err := queries.SetRepositoryParent(ctx, q, tenancydb.SetRepositoryParentParams{
		InstallationID: installationID, RepositoryID: repoID, ParentFullName: parentFullName, ParentDefaultBranch: parentDefaultBranch,
	})
	return n > 0, err
}

// UnseenRepository is a live repository that the current pass has not listed.
type UnseenRepository struct {
	ID       int64
	FullName string
	// SyncedAt is when a pass last listed the repository.
	SyncedAt time.Time
}

// UnseenRepositories returns the repositories a pass started at syncStartedAt would tombstone.
func UnseenRepositories(ctx context.Context, q store.DBTX, installationID int64, syncStartedAt time.Time) ([]UnseenRepository, error) {
	rows, err := queries.ListUnseenRepositories(ctx, q, tenancydb.ListUnseenRepositoriesParams{
		InstallationID: installationID, SyncStartedAt: syncStartedAt,
	})
	if err != nil {
		return nil, err
	}
	out := make([]UnseenRepository, len(rows))
	for i, row := range rows {
		out[i] = UnseenRepository{ID: row.GithubID, FullName: row.FullName, SyncedAt: row.SyncedAt}
	}
	return out, nil
}

// TombstoneUnseenRepositoriesWithDelta tombstones unseen repositories other than keep and reports whether any public repository was deleted.
func TombstoneUnseenRepositoriesWithDelta(ctx context.Context, q store.DBTX, installationID int64, syncStartedAt time.Time, keep []int64) (RepositorySyncDelta, error) {
	if keep == nil {
		keep = []int64{}
	}
	row, err := queries.TombstoneUnseenRepositoriesWithDelta(ctx, q, tenancydb.TombstoneUnseenRepositoriesWithDeltaParams{
		InstallationID: installationID, SyncStartedAt: syncStartedAt, Keep: keep,
	})
	if err != nil {
		return RepositorySyncDelta{}, err
	}
	return RepositorySyncDelta{ScoreAffected: row.Total > 0, PublicExposed: row.PublicDeleted, Removed: row.Total}, nil
}

// InvalidateMetadataSnapshots bumps the scoring generation when score-visible metadata changed or a
// public repository was exposed, then deletes the public snapshots when one was exposed. The bump
// comes first: it takes the scoring_state row lock, so a scoring job that read the old rows either
// commits before the delete or fails the generation check afterward and cannot republish them.
func InvalidateMetadataSnapshots(ctx context.Context, q store.DBTX, installationID int64, delta RepositorySyncDelta) (MetadataScoreUpdate, bool, error) {
	var update MetadataScoreUpdate
	changed := false
	if delta.PublicExposed || delta.ScoreAffected {
		row, err := queries.BumpMetadataScoringGeneration(ctx, q, installationID)
		switch {
		case err == nil:
			update = MetadataScoreUpdate{
				Generation:        row.Generation,
				InputProvisional:  row.InputProvisional,
				ProvisionalBucket: row.ProvisionalBucket,
			}
			changed = true
		case !errors.Is(err, pgx.ErrNoRows):
			return MetadataScoreUpdate{}, false, err
		}
	}
	if delta.PublicExposed {
		if err := queries.DeletePublicSnapshots(ctx, q, installationID); err != nil {
			return MetadataScoreUpdate{}, false, err
		}
	}
	return update, changed, nil
}

func SyncStarted(ctx context.Context, q store.DBTX, installationID int64, at time.Time) error {
	return queries.StartSync(ctx, q, tenancydb.StartSyncParams{InstallationID: installationID, At: at})
}

// SyncFinished preserves the last success on failure.
func SyncFinished(ctx context.Context, q store.DBTX, installationID int64, seen int, code string) error {
	return queries.FinishSync(ctx, q, tenancydb.FinishSyncParams{
		InstallationID: installationID, Seen: int32(min(seen, math.MaxInt32)), Code: code, //nolint:gosec // clamped
	})
}
