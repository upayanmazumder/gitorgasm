package notifications

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	storenotifications "github.com/upayanmazumder/gitorgasm/core/internal/store/notifications"
)

const (
	releasesPerPass = 5
	releaseBodyMax  = 300
	// releasePages bounds how far back one pass reads to reach a release it already announced.
	releasePages = 10
)

// ReleasesWorker turns new GitHub Releases of Repository into release notes.
type ReleasesWorker struct {
	river.WorkerDefaults[queue.PollReleases]
	Delivery
	GitHub     *github.Client
	Token      string // read-only public token; empty skips polling
	Repository string // owner/repo
}

func (w *ReleasesWorker) Work(ctx context.Context, _ *river.Job[queue.PollReleases]) error {
	if w.Token == "" {
		w.Log.InfoContext(ctx, "release polling skipped: GITHUB_PUBLIC_TOKEN is not set")
		return nil
	}
	owner, repo, _ := strings.Cut(w.Repository, "/")
	newestKey, newestAt, err := w.Notifications.NewestReleaseKey(ctx)
	if err != nil {
		return err
	}
	stored := newestKey != ""
	known := map[string]bool{}
	// Read back until a page holds only releases older than the newest stored.
	releases, err := w.GitHub.WithToken(w.Token).Releases(ctx, owner, repo, releasePages, func(page []models.Release) (bool, error) {
		keys := make([]string, 0, len(page))
		for _, r := range page {
			keys = append(keys, releaseKey(r))
		}
		found, err := w.Notifications.KnownAnnouncements(ctx, keys)
		if err != nil {
			return false, err
		}
		for k := range found {
			known[k] = true
		}
		if !stored {
			return false, nil
		}
		return !olderPage(page, newestAt), nil
	})
	if err != nil {
		return err
	}
	fresh := newReleases(releases, known, stored, newestAt)
	jobs := river.ClientFromContext[pgx.Tx](ctx)
	for _, r := range fresh {
		_, created, err := w.Notifications.InsertAnnouncement(ctx, releaseAnnouncement(r), jobs)
		if err != nil {
			return err
		}
		if created {
			w.Log.InfoContext(ctx, "release note queued", "tag", r.TagName)
		}
	}
	return nil
}

func eligibleRelease(r models.Release) bool {
	return !r.Draft && !r.Prerelease && r.PublishedAt != nil && strings.HasPrefix(r.HTMLURL, "https://")
}

func releaseKey(r models.Release) string {
	return storenotifications.Clip("release:"+r.TagName, 100)
}

// olderPage reports whether page has eligible releases and all of them were published before newestAt.
func olderPage(page []models.Release, newestAt time.Time) bool {
	older := false
	for _, r := range page {
		if !eligibleRelease(r) {
			continue
		}
		if !r.PublishedAt.Before(newestAt) {
			return false
		}
		older = true
	}
	return older
}

// newReleases picks the release notes to announce from all, newest first as GitHub lists them. With
// nothing stored it keeps only the newest published release, so a first deployment does not announce
// the project's history. Otherwise every eligible release not yet announced and published at or after
// the newest stored one is pending, wherever it sits in the list: GitHub orders the list by creation,
// so a release published later from an older commit can sit below one already announced. The oldest
// releasesPerPass go out, oldest first by publication time and then from the bottom of the list, so
// equal times cannot drop one; the rest stay pending for the next pass.
func newReleases(all []models.Release, known map[string]bool, stored bool, newestAt time.Time) []models.Release {
	if !stored {
		var newest *models.Release
		for i, r := range all {
			if eligibleRelease(r) && (newest == nil || r.PublishedAt.After(*newest.PublishedAt)) {
				newest = &all[i]
			}
		}
		if newest == nil {
			return nil
		}
		return []models.Release{*newest}
	}
	type candidate struct {
		release  models.Release
		position int
	}
	var pending []candidate
	seen := map[string]bool{}
	for i, r := range all {
		// A release listed twice, as when the list shifts between pages, is pending once.
		if known[releaseKey(r)] || seen[releaseKey(r)] || !eligibleRelease(r) || r.PublishedAt.Before(newestAt) {
			continue
		}
		seen[releaseKey(r)] = true
		pending = append(pending, candidate{r, i})
	}
	slices.SortFunc(pending, func(a, b candidate) int {
		if c := a.release.PublishedAt.Compare(*b.release.PublishedAt); c != 0 {
			return c
		}
		return b.position - a.position
	})
	out := make([]models.Release, 0, min(len(pending), releasesPerPass))
	for _, c := range pending[:min(len(pending), releasesPerPass)] {
		out = append(out, c.release)
	}
	return out
}

var (
	markdownHeading = regexp.MustCompile(`^#{1,6}\s+(.+)$`)
	markdownBullet  = regexp.MustCompile(`^[-*+]\s+`)
	markdownLink    = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
)

// plainNotes flattens CHANGELOG.md release notes ("### Added" then "- " bullets) into one line of
// text a push notification can show: "Added: First entry. Second entry."
func plainNotes(md string) string {
	parts := make([]string, 0, 8)
	for line := range strings.SplitSeq(md, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := markdownHeading.FindStringSubmatch(line); m != nil {
			line = m[1] + ":"
		}
		line = markdownBullet.ReplaceAllString(line, "")
		line = markdownLink.ReplaceAllString(line, "$1")
		line = strings.NewReplacer("**", "", "__", "", "`", "").Replace(line)
		parts = append(parts, line)
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

func releaseAnnouncement(r models.Release) storenotifications.Announcement {
	title := r.TagName
	if r.Name != nil && strings.TrimSpace(*r.Name) != "" {
		title = strings.TrimSpace(*r.Name)
	}
	body := ""
	if r.Body != nil {
		body = plainNotes(*r.Body)
	}
	if body == "" {
		body = "Release " + r.TagName + " is out."
	}
	return storenotifications.Announcement{
		Kind: "release_note", Key: releaseKey(r),
		Title: title, Body: storenotifications.Clip(body, releaseBodyMax), URL: r.HTMLURL,
		PublishedAt: *r.PublishedAt,
	}
}
