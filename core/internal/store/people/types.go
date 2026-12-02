// Package people stores the published installation directory and resumable read passes.
package people

import (
	"errors"
	"time"
)

const (
	ResourceTeams            = "teams"
	ResourceMembers          = "members"
	ResourceOwners           = "owners"
	ResourceTeamMembers      = "team_members"
	ResourceTeamMaintainers  = "team_maintainers"
	ResourceTeamRepositories = "team_repositories"
	ResourceInvitations      = "invitations"
	ResourceComplete         = "complete"
)

var (
	ErrIncomplete    = errors.New("people run is incomplete")
	ErrCursorChanged = errors.New("people run cursor changed")
)

type Cursor struct {
	Resource   string `json:"resource"`
	TeamID     int64  `json:"team_id"`
	TeamSlug   string `json:"team_slug"`
	NextURL    string `json:"next_url"`
	PageNumber int    `json:"page_number"`
}

type Run struct {
	ID             int64
	InstallationID int64
	Cursor         Cursor
	StartedAt      time.Time
}

type Installation struct {
	ID          int64
	Login       string
	AccountType string
}

type Team struct {
	ID          int64   `json:"id"`
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Privacy     string  `json:"privacy"`
}

type Member struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Role  string `json:"role"`
}

type Repository struct {
	ID int64 `json:"id"`
}

type Invitation struct {
	ID           int64     `json:"id"`
	InviteeID    *int64    `json:"invitee_id"`
	InviteeLogin *string   `json:"invitee_login"`
	Role         string    `json:"role"`
	InvitedAt    time.Time `json:"invited_at"`
	TeamCount    int       `json:"team_count"`
}

type SyncState struct {
	LastStartedAt   *time.Time `json:"last_started_at"`
	LastSucceededAt *time.Time `json:"last_succeeded_at"`
	LastFinishedAt  *time.Time `json:"last_finished_at"`
	LastErrorCode   *string    `json:"last_error_code"`
}
