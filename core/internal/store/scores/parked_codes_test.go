package scores

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The parked failure codes are spelled in three SQL places; they must stay one list.
func TestParkedCodesAreTheSameInEveryQuery(t *testing.T) {
	want := []string{"'github_not_found'", "'comment_parent_unverified'", "'issue_repository_unverified'",
		"'issues_disabled'", "'gone_unconfirmed'", "'gone_pending'"}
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
}
