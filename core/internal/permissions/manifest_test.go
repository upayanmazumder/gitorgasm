package permissions_test

import (
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/permissions"
)

func TestPermissionRanksAndFeatureIndependence(t *testing.T) {
	for _, tc := range []struct {
		name, members string
		teams, people bool
	}{
		{"missing", "", false, false},
		{"read", "read", true, false},
		{"write", "write", true, true},
		{"admin", "admin", true, true},
		{"unknown", "owner", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			granted := map[string]string{"metadata": "read", "contents": "write", "pull_requests": "admin", "issues": "read", "members": tc.members}
			report := permissions.Evaluate(granted, nil, false)
			if !report.Capabilities.Sync || !report.Capabilities.Ingest || report.Capabilities.TeamScores != tc.teams || report.Capabilities.People != tc.people {
				t.Fatalf("capabilities = %+v", report.Capabilities)
			}
			for _, requirement := range report.Requirements {
				if requirement.Key == "event:push" && requirement.Satisfied {
					t.Fatal("missing webhook was reported subscribed")
				}
			}
			suspended := permissions.Evaluate(granted, []string{"push"}, true)
			if suspended.Capabilities != (permissions.Capabilities{}) {
				t.Fatalf("suspended capabilities = %+v", suspended.Capabilities)
			}
		})
	}
	if permissions.Satisfies("admin", "unknown") || permissions.Satisfies("unknown", "read") {
		t.Fatal("unknown ranks were accepted")
	}
}
