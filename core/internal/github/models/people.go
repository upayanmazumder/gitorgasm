package models

import "time"

// DirectoryTeam contains the mirror fields returned by teams/list.
type DirectoryTeam struct {
	ID          int64   `json:"id"`
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Privacy     string  `json:"privacy"`
}

// DirectoryRepository contains only the stable ID from teams/list-repos-in-org.
type DirectoryRepository struct {
	ID int64 `json:"id"`
}

// OrganizationInvitation is the email-free subset of orgs/list-pending-invitations.
// Its ID identifies the invitation, not the invitee; the response has no invitee ID.
type OrganizationInvitation struct {
	ID        int64     `json:"id"`
	Login     *string   `json:"login"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	TeamCount int       `json:"team_count"`
}
