package models

import "time"

// REST fields are verified against github/rest-api-description v2.1.0.
type ContributionUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Type  string `json:"type"`
}

// ContributionCommit decodes repos/list-commits and repos/get-commit, without content.
type ContributionCommit struct {
	SHA    string            `json:"sha"`
	Author *ContributionUser `json:"author"`
	Commit struct {
		Committer *struct {
			Date time.Time `json:"date"`
		} `json:"committer"`
	} `json:"commit"`
	Stats *struct {
		Additions *int64 `json:"additions"`
		Deletions *int64 `json:"deletions"`
	} `json:"stats,omitempty"`
}

// ContributionPull decodes pulls/get; list responses do not establish merger identity.
type ContributionPull struct {
	ID        int64             `json:"id"`
	Number    int64             `json:"number"`
	User      *ContributionUser `json:"user"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
	ClosedAt  *time.Time        `json:"closed_at"`
	MergedAt  *time.Time        `json:"merged_at"`
	MergedBy  *ContributionUser `json:"merged_by"`
	State     string            `json:"state"`
	// Base names the repository that a pulls/get answer belongs to, by its stable ID.
	Base *ContributionPullBase `json:"base,omitempty"`
}

// ContributionPullBase keeps only the stable ID of a pull request's base repository.
type ContributionPullBase struct {
	Repo *struct {
		ID int64 `json:"id"`
	} `json:"repo"`
}

// ContributionReview decodes pulls/list-reviews.
type ContributionReview struct {
	ID          int64             `json:"id"`
	User        *ContributionUser `json:"user"`
	SubmittedAt *time.Time        `json:"submitted_at"`
	State       string            `json:"state"`
}

// ContributionIssue decodes issues/get; pull_request is only a typed presence marker.
type ContributionIssue struct {
	ID          int64             `json:"id"`
	Number      int64             `json:"number"`
	User        *ContributionUser `json:"user"`
	PullRequest *struct{}         `json:"pull_request"`
	// RepositoryURL is read to confirm which repository an issues/get answer belongs to.
	RepositoryURL string    `json:"repository_url,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	State         string    `json:"state"`
}

// ContributionIssueEvent decodes issues/list-events-for-timeline, never message text.
type ContributionIssueEvent struct {
	ID        int64             `json:"id"`
	Event     string            `json:"event"`
	Actor     *ContributionUser `json:"actor"`
	CreatedAt time.Time         `json:"created_at"`
	Source    *struct {
		Type  string `json:"type"`
		Issue *struct {
			PullRequest *struct{} `json:"pull_request"`
		} `json:"issue"`
	} `json:"source"`
}

// ContributionComment is common to issues/get-comment and pulls/get-review-comment.
type ContributionComment struct {
	ID        int64             `json:"id"`
	User      *ContributionUser `json:"user"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
	// IssueURL and PullRequestURL name the object the comment belongs to, after a transfer too.
	IssueURL       string `json:"issue_url"`
	PullRequestURL string `json:"pull_request_url"`
}
