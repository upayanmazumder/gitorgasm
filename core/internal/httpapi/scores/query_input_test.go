package scores

import (
	"encoding/json"
	"testing"
)

func TestSameQueryRequiresOneCompleteStoredQuery(t *testing.T) {
	const body = `{"filter":{"users":[9007199254740993]}}`
	want := json.RawMessage(body)
	for _, tc := range []struct {
		name, stored string
		same         bool
	}{
		{"whitespace", " \n" + body + "\t ", true},
		{"trailing bracket", body + "]", false},
		{"trailing brace", body + "}", false},
		{"second value", body + " {}", false},
		{"different large user ID", `{"filter":{"users":[9007199254740992]}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameQuery(json.RawMessage(tc.stored), want); got != tc.same {
				t.Errorf("sameQuery(%q, %q) = %v, want %v", tc.stored, want, got, tc.same)
			}
		})
	}
}
