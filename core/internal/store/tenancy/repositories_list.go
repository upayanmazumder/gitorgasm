package tenancy

import (
	"context"
	"time"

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
