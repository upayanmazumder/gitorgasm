// Package permissions defines the GitHub App access required by each feature.
package permissions

// Requirement compares one required permission or webhook subscription with its grant.
type Requirement struct {
	Key       string `json:"key"`
	Required  string `json:"required"`
	Granted   string `json:"granted"`
	Satisfied bool   `json:"satisfied"`
	Feature   string `json:"feature"`
}

type Capabilities struct {
	Sync       bool `json:"sync"`
	Ingest     bool `json:"ingest"`
	TeamScores bool `json:"team_scores"`
	People     bool `json:"people"`
}

type Report struct {
	Requirements []Requirement `json:"requirements"`
	Capabilities Capabilities  `json:"capabilities"`
}

// Satisfies accepts higher GitHub permission ranks, but never unknown values.
func Satisfies(granted, required string) bool {
	rank := func(value string) int {
		switch value {
		case "read":
			return 1
		case "write":
			return 2
		case "admin":
			return 3
		default:
			return 0
		}
	}
	return rank(required) > 0 && rank(granted) >= rank(required)
}

// Evaluate keeps read capabilities independent of People write access and webhook delivery.
// Sources: https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps
// and https://docs.github.com/en/webhooks/webhook-events-and-payloads.
func Evaluate(granted map[string]string, events []string, suspended bool) Report {
	out := Report{Requirements: make([]Requirement, 0, 18)}
	for _, required := range []struct{ key, level, feature string }{
		{"metadata", "read", "sync"},
		{"contents", "read", "ingest"},
		{"pull_requests", "read", "ingest"},
		{"issues", "read", "ingest"},
		{"members", "read", "team_scores"},
		{"members", "write", "people"},
	} {
		out.Requirements = append(out.Requirements, Requirement{
			Key: required.key, Required: required.level, Granted: granted[required.key],
			Satisfied: Satisfies(granted[required.key], required.level), Feature: required.feature,
		})
	}
	// Installation and installation_repositories are delivered automatically, not subscriptions.
	for _, required := range []struct{ event, feature string }{
		{"repository", "sync"},
		{"organization", "directory_sync"}, {"membership", "directory_sync"},
		{"member", "directory_sync"}, {"team", "directory_sync"}, {"team_add", "directory_sync"},
		{"push", "incremental_ingest"}, {"pull_request", "incremental_ingest"},
		{"pull_request_review", "incremental_ingest"}, {"pull_request_review_comment", "incremental_ingest"},
		{"issues", "incremental_ingest"}, {"issue_comment", "incremental_ingest"},
	} {
		subscribed := false
		for _, event := range events {
			if event == required.event {
				subscribed = true
				break
			}
		}
		value := ""
		if subscribed {
			value = "subscribed"
		}
		out.Requirements = append(out.Requirements, Requirement{Key: "event:" + required.event,
			Required: "subscribed", Granted: value, Satisfied: subscribed, Feature: required.feature})
	}
	out.Capabilities.Sync = !suspended && Satisfies(granted["metadata"], "read")
	out.Capabilities.Ingest = out.Capabilities.Sync && Satisfies(granted["contents"], "read") &&
		Satisfies(granted["pull_requests"], "read") && Satisfies(granted["issues"], "read")
	out.Capabilities.TeamScores = out.Capabilities.Ingest && Satisfies(granted["members"], "read")
	out.Capabilities.People = !suspended && Satisfies(granted["members"], "write")
	return out
}
