package contributions

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// Options supplies successful immutable commit facts from durable storage and collection mode flags.
type Options struct {
	// CommitDetails returns the stored statistics of the given SHAs in one read; a SHA without a record is absent.
	CommitDetails    func(context.Context, []string) (map[string]models.ContributionCommitDetail, error)
	WindowedComments bool
	// StoredIssues, when set, lists the stored issue numbers for a complete issue inventory after the issue phase.
	StoredIssues func(context.Context) ([]int64, error)
	// VerifyRepository makes each call read repos/get by the stored name before it emits anything, and stop with a
	// RepositoryReassignedError unless GitHub answers repoID: a repository that took a renamed repository's old name
	// is answered by that name without a redirect.
	VerifyRepository bool
}

// Collect emits facts and resumable progress after every parent or nested page.
func Collect(ctx context.Context, api API, repoID int64, owner, repo string, w models.ContributionWindow, from models.ContributionCursor, options Options, emit func(models.ContributionPage) error) error {
	p, err := newPass(api, repoID, owner, repo, w, from, options, emit)
	if err != nil {
		return err
	}
	if options.VerifyRepository && p.cursor.Phase != models.PhaseDone {
		if err := p.ownName(ctx, "repository"); err != nil {
			return err
		}
	}
	for {
		switch p.cursor.Phase {
		case models.PhaseCommits:
			err = p.listCommits(ctx)
		case models.PhasePulls:
			err = p.listPulls(ctx)
		case models.PhaseIssues:
			err = p.listIssues(ctx)
		case models.PhaseComments:
			err = p.listComments(ctx, false)
		case models.PhaseReviewComments:
			err = p.listComments(ctx, true)
		case models.PhaseDone:
			return nil
		default:
			return checkpointf("github contributions: invalid phase")
		}
		if err != nil {
			return err
		}
	}
}

// CollectSource refreshes a complete source; classified missing-object errors are
// returned unchanged so the worker can verify repository access before deletion.
func CollectSource(ctx context.Context, api API, repoID int64, owner, repo string, w models.ContributionWindow, from models.ContributionCursor, sourceScope string, options Options, emit func(models.ContributionPage) error) error {
	if sourceScope != "commits" {
		w.ActivitySince, w.CommitsSince = historyFloor(w), historyFloor(w)
	}
	p, err := newPass(api, repoID, owner, repo, w, from, options, emit)
	if err != nil {
		return err
	}
	p.scope = sourceScope
	if from.Phase == models.PhaseDone {
		return nil
	}
	if sourceScope == "commits" {
		// Commits are listed by the stored name, which another repository can own after a rename.
		if err := p.ownName(ctx, sourceScope); err != nil {
			return err
		}
		p.cursor.Phase = models.PhaseCommits
		if err := p.listCommits(ctx); err != nil {
			return err
		}
		return p.advance(models.PhaseDone)
	}
	kind, ref, ok := strings.Cut(sourceScope, ":")
	id, parseErr := strconv.ParseInt(ref, 10, 64)
	if !ok || parseErr != nil || id <= 0 || number(id) != ref {
		return invalidf("github contributions: invalid source scope")
	}
	switch kind {
	case "pull":
		p.cursor.Phase = models.PhasePulls
		if p.state.CommitRefresh {
			if err := p.listCommits(ctx); err != nil {
				return err
			}
		} else {
			if p.cursor.ItemID == "" {
				p.cursor.ItemID = ref
			}
			if p.cursor.NestedStep != "" || p.state.Pull != nil || from.ItemID == "" {
				if err := p.collectPull(ctx, id); err != nil {
					return err
				}
			}
			if p.state.RefreshCommits {
				if err := p.startCommitRefresh(ctx); err != nil {
					return err
				}
			}
		}
	case "issue":
		p.cursor.Phase = models.PhaseIssues
		if p.cursor.ItemID == "" {
			p.cursor.ItemID = ref
		}
		if p.cursor.NestedStep != "" || from.ItemID == "" {
			if err := p.collectIssue(ctx, id); err != nil {
				return err
			}
		}
	case "comment", "review_comment":
		if err := p.getComment(ctx, id, kind == "review_comment"); err != nil {
			return err
		}
	default:
		return invalidf("github contributions: invalid source scope")
	}
	return p.advance(models.PhaseDone)
}

func newPass(api API, repoID int64, owner, repo string, w models.ContributionWindow, from models.ContributionCursor, options Options, emit func(models.ContributionPage) error) (*contributionPass, error) {
	if api == nil || repoID <= 0 || owner == "" || repo == "" || emit == nil || w.CommitsSince.IsZero() || w.ActivitySince.IsZero() || !w.CommitsSince.Before(w.Until) || !w.ActivitySince.Before(w.Until) {
		return nil, fmt.Errorf("github contributions: invalid repository, window, or emitter")
	}
	p := &contributionPass{api: api, repoID: repoID, owner: owner, repo: repo,
		base: "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo), window: w,
		from: from, cursor: from, options: options, emit: emit, cache: make(map[string]models.ContributionCommitDetail)}
	if p.cursor.Phase == "" {
		p.cursor.Phase = models.PhaseCommits
	}
	if len(from.NestedState) != 0 {
		if string(from.NestedState) == "null" || json.Unmarshal(from.NestedState, &p.state) != nil {
			return nil, checkpointf("github contributions: invalid nested state")
		}
	}
	p.floor = historyFloor(w)
	return p, nil
}

// historyFloor is the earliest instant a pass keeps: HistoryStart, or later for a fork's creation.
func historyFloor(w models.ContributionWindow) time.Time {
	f := models.HistoryStart
	if w.HistoryFloor.After(f) {
		f = w.HistoryFloor
	}
	if !f.Before(w.Until) {
		f = w.Until.Add(-time.Second)
	}
	return f
}
