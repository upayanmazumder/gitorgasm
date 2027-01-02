package scores

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The parked failure codes are spelled in three SQL places; they must stay one list.
func TestParkedCodesAreTheSameInEveryQuery(t *testing.T) {
	want := []string{"'github_not_found'", "'comment_parent_unverified'", "'issue_repository_unverified'",
		"'issues_disabled'", "'gone_unconfirmed'", "'gone_pending'",
		"'unverified_redirect'", "'redirect_target_unavailable'", "'moved_outside_installation'"}
	in := regexp.MustCompile(`last_error_code IN \(([^)]*)\)`)
	var lists [][]string
	for _, path := range []string{"queries/scores.sql", "processing.go"} {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range in.FindAllStringSubmatch(string(body), -1) {
			lists = append(lists, regexp.MustCompile(`\s*,\s*`).Split(m[1], -1))
		}
	}
	if len(lists) != 3 {
		t.Fatalf("found %d parked code lists, want 3", len(lists))
	}
	for _, got := range lists {
		if !slices.Equal(got, want) {
			t.Fatalf("parked codes = %v, want %v", got, want)
		}
	}
	// A parked code also backs off weekly after 14 failures, except a deletion that waits for its confirmation.
	body, err := os.ReadFile("../contributions/queries/dirty.sql")
	if err != nil {
		t.Fatal(err)
	}
	weekly := regexp.MustCompile(`attempts \+ 1 > 14 AND sqlc\.arg\(code\)::text IN \(([^)]*)\)`).FindStringSubmatch(string(body))
	if weekly == nil {
		t.Fatal("found no weekly backoff list")
	}
	got := regexp.MustCompile(`\s*,\s*`).Split(strings.TrimSpace(weekly[1]), -1)
	if wantWeekly := slices.DeleteFunc(slices.Clone(want), func(code string) bool { return strings.HasPrefix(code, "'gone_") }); !slices.Equal(got, wantWeekly) {
		t.Fatalf("weekly backoff codes = %v, want %v", got, wantWeekly)
	}
}
