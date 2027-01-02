package models

import (
	"encoding/json"
	"time"
)

// ContributionMetadata contains only normalized scoring facts, never GitHub content.
type ContributionMetadata struct {
	IsBot          bool   `json:"isBot"`
	IsSelfReview   bool   `json:"isSelfReview"`
	IsSelfMerge    bool   `json:"isSelfMerge"`
	IsInMergedPR   bool   `json:"isInMergedPR"`
	HasLinkedIssue bool   `json:"hasLinkedIssue"`
	HasLinkedPR    bool   `json:"hasLinkedPR"`
	State          string `json:"state,omitempty"`
	Additions      *int64 `json:"additions,omitempty"`
	Deletions      *int64 `json:"deletions,omitempty"`
}

// Contribution records an attributed event without storing GitHub content.
type Contribution struct {
	EventID      string               `json:"event_id"`
	RepositoryID int64                `json:"repository_id"`
	UserID       int64                `json:"user_id"`
	Login        string               `json:"login"`
	Kind         string               `json:"kind"`
	OccurredAt   time.Time            `json:"occurred_at"`
	IsBot        bool                 `json:"is_bot"`
	Metadata     ContributionMetadata `json:"metadata"`
	SourceScope  string               `json:"source_scope"`
}

// ContributionCommitDetail is immutable once GitHub has returned both statistics.
type ContributionCommitDetail struct {
	SHA       string `json:"sha"`
	Additions int64  `json:"additions"`
	Deletions int64  `json:"deletions"`
}

// HistoryStart predates GitHub; no activity is collected before it.
var HistoryStart = time.Date(2008, time.January, 1, 0, 0, 0, 0, time.UTC)

// ContributionWindow uses an exclusive end and preserves the commit lookback.
type ContributionWindow struct {
	CommitsSince  time.Time
	ActivitySince time.Time
	Until         time.Time
	// HistoryFloor drops activity before it; forks use their creation date.
	HistoryFloor time.Time
	// ForkCompare lists only commits ahead of the parent; nil for non-forks.
	ForkCompare *ForkCompare
	// ForkOwnCommits lists a fork's own branch when its parent cannot be read; nil otherwise.
	ForkOwnCommits *ForkOwnCommits
}

// ForkOwnCommits counts only commits of the fork's merged pull requests: a commit counts when one of
// its pull requests merged into Branch of this repository from this repository or from an owner other
// than ParentOwner. Direct pushes and commits pulled from the parent do not count.
type ForkOwnCommits struct {
	ParentOwner string
	Branch      string
}

// ForkCompare is a cross-network compare basehead: Base "parentOwner:parentBranch", Head "forkOwner:forkBranch".
type ForkCompare struct {
	Base string
	Head string
}

const (
	PhaseCommits        = "commits"
	PhasePulls          = "pulls"
	PhaseIssues         = "issues"
	PhaseComments       = "comments"
	PhaseReviewComments = "review_comments"
	PhaseDone           = "done"
)

// ContributionCursor checkpoints a parent item and its normalized nested accumulator.
type ContributionCursor struct {
	Phase       string
	Next        string
	ItemID      string
	NestedStep  string
	NestedURL   string
	NestedState json.RawMessage
}

// ContributionPage must be staged atomically with its facts and progress.
type ContributionPage struct {
	Events          []Contribution
	Next            ContributionCursor
	CommitDetails   []ContributionCommitDetail
	CompletedScopes []string
	CompletedKinds  []string
	// ResetCommits drops the commits staged so far, before this page's facts are staged.
	ResetCommits bool
	// KeptScopes are sources this pass could not read; their published facts stay and their own source retries them.
	KeptScopes []string
	// RevalidateScopes are stored sources the pass could not find; each is confirmed by its own read.
	RevalidateScopes []string
	// UnlistedIssues are the stored issues a complete issue inventory did not list; with an earlier 404 of their own
	// read, publication retires them.
	UnlistedIssues []string
}
