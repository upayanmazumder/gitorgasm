package tenancy

import (
	"context"
	"math"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy/tenancydb"
)

// Repository is one entry of the repository list.
type Repository struct {
	GitHubID      int64      `json:"github_id"`
	Name          string     `json:"name"`
	FullName      string     `json:"full_name"`
	Description   *string    `json:"description"`
	Private       bool       `json:"private"`
	Fork          bool       `json:"fork"`
	Archived      bool       `json:"archived"`
	Visibility    *string    `json:"visibility"`
	DefaultBranch *string    `json:"default_branch"`
	Language      *string    `json:"language"`
	Stargazers    int        `json:"stargazers"`
	PushedAt      *time.Time `json:"pushed_at"`
	SyncedAt      time.Time  `json:"synced_at"`
}

// UserListRepositories lists one page of accessible repositories matching a literal
// case-insensitive substring, with the total matching count. sort is name, pushed or stars;
// visibility is all, public or private; kind is all, source, fork or archived.
// GitHub full_name is owner/name, so this also covers name substrings without an unindexed OR.
func UserListRepositories(ctx context.Context, q store.DBTX, userID, installationID int64, search, sort string, descending bool,
	visibility, kind string, offset, limit int,
) ([]Repository, int64, error) {
	pattern := store.LikePattern(search)
	return store.FetchPage(offset, limit, func(pageOffset, pageLimit int64) ([]Repository, int64, error) {
		rows, err := queries.ListUserRepositories(ctx, q, tenancydb.ListUserRepositoriesParams{
			UserID: userID, InstallationID: installationID, SearchPattern: pattern,
			Sort: sort, Descending: descending, Visibility: visibility, Kind: kind,
			PageOffset: pageOffset, PageLimit: pageLimit,
		})
		if err != nil {
			return nil, 0, err
		}
		page := make([]Repository, len(rows))
		var total int64
		for i, row := range rows {
			page[i] = Repository{
				GitHubID: row.GithubID, Name: row.Name, FullName: row.FullName, Description: row.Description,
				Private: row.Private, Fork: row.Fork, Archived: row.Archived, Visibility: row.Visibility,
				DefaultBranch: row.DefaultBranch, Language: row.Language, Stargazers: int(row.Stargazers),
				PushedAt: row.PushedAt, SyncedAt: row.SyncedAt,
			}
			total = row.Total
		}
		return page, total, nil
	})
}

// UpsertRepositories writes one page of repositories in a single statement.
func UpsertRepositories(ctx context.Context, q store.DBTX, installationID int64, repos []models.Repository, syncedAt time.Time) error {
	if len(repos) == 0 {
		return nil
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
	// sqlc cannot express: unnest over arrays with NULL elements (nullable text/bigint/timestamptz[]); generated slices cannot hold NULL
	_, err := q.Exec(ctx, `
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
		       github_created_at = COALESCE(EXCLUDED.github_created_at, repositories.github_created_at)`,
		installationID, syncedAt, ids, owners, names, fulls, descs, priv, fork, arch, vis, branches, langs, stars,
		pushed, updated, sizes, created)
	return err
}

// ForkWithoutParent is a fork whose parent repository has not been looked up yet.
type ForkWithoutParent struct {
	ID       int64
	FullName string
}

// ForksWithoutParent returns the forks among ids whose parent was never resolved.
func ForksWithoutParent(ctx context.Context, q store.DBTX, installationID int64, ids []int64) ([]ForkWithoutParent, error) {
	rows, err := queries.ListForksWithoutParent(ctx, q, tenancydb.ListForksWithoutParentParams{InstallationID: installationID, Ids: ids})
	if err != nil {
		return nil, err
	}
	forks := make([]ForkWithoutParent, len(rows))
	for i, row := range rows {
		forks[i] = ForkWithoutParent{ID: row.GithubID, FullName: row.FullName}
	}
	return forks, nil
}

// SetRepositoryParent records a fork's parent; an empty parentFullName means no accessible parent.
func SetRepositoryParent(ctx context.Context, q store.DBTX, installationID, repoID int64, parentFullName, parentDefaultBranch string) error {
	return queries.SetRepositoryParent(ctx, q, tenancydb.SetRepositoryParentParams{
		InstallationID: installationID, RepositoryID: repoID, ParentFullName: parentFullName, ParentDefaultBranch: parentDefaultBranch,
	})
}

// TombstoneUnseenRepositories must run only after every page succeeds to avoid deleting live repositories.
func TombstoneUnseenRepositories(ctx context.Context, q store.DBTX, installationID int64, syncStartedAt time.Time) (int64, error) {
	return queries.TombstoneUnseenRepositories(ctx, q, tenancydb.TombstoneUnseenRepositoriesParams{
		InstallationID: installationID, SyncStartedAt: syncStartedAt,
	})
}

// SyncStarted records the start of a sync attempt.
func SyncStarted(ctx context.Context, q store.DBTX, installationID int64, at time.Time) error {
	return queries.StartSync(ctx, q, tenancydb.StartSyncParams{InstallationID: installationID, At: at})
}

// SyncFinished records a fixed safe outcome code, preserving the last success on failure.
func SyncFinished(ctx context.Context, q store.DBTX, installationID int64, seen int, code string) error {
	return queries.FinishSync(ctx, q, tenancydb.FinishSyncParams{
		InstallationID: installationID, Seen: int32(min(seen, math.MaxInt32)), Code: code, //nolint:gosec // clamped
	})
}

// PublicRepository is one entry of the public repository list.
type PublicRepository struct {
	GitHubID    int64      `json:"github_id"`
	Name        string     `json:"name"`
	FullName    string     `json:"full_name"`
	Description *string    `json:"description"`
	Fork        bool       `json:"fork"`
	Archived    bool       `json:"archived"`
	Language    *string    `json:"language"`
	Stargazers  int        `json:"stargazers"`
	PushedAt    *time.Time `json:"pushed_at"`
}

// ListPublicRepositories lists one page of an installation's public repositories, with the
// ordering and filters of UserListRepositories except visibility, without any user grant.
func ListPublicRepositories(ctx context.Context, q store.DBTX, installationID int64, search, sort string, descending bool,
	kind string, offset, limit int,
) ([]PublicRepository, int64, error) {
	pattern := store.LikePattern(search)
	return store.FetchPage(offset, limit, func(pageOffset, pageLimit int64) ([]PublicRepository, int64, error) {
		rows, err := queries.ListPublicRepositories(ctx, q, tenancydb.ListPublicRepositoriesParams{
			InstallationID: installationID, SearchPattern: pattern, Sort: sort, Descending: descending, Kind: kind,
			PageOffset: pageOffset, PageLimit: pageLimit,
		})
		if err != nil {
			return nil, 0, err
		}
		page := make([]PublicRepository, len(rows))
		var total int64
		for i, row := range rows {
			page[i] = PublicRepository{
				GitHubID: row.GithubID, Name: row.Name, FullName: row.FullName, Description: row.Description,
				Fork: row.Fork, Archived: row.Archived, Language: row.Language, Stargazers: int(row.Stargazers),
				PushedAt: row.PushedAt,
			}
			total = row.Total
		}
		return page, total, nil
	})
}
