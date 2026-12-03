package integration_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
)

type scorerCalls struct {
	validations  int
	calculations int
}

// countingScorer wraps the real binary and records which mode each process ran.
func countingScorer(t *testing.T) (*scorer.Runner, func() scorerCalls) {
	t.Helper()
	if os.Getenv("SCORING_BIN") == "" {
		t.Fatal("SCORING_BIN required")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	wrapper := filepath.Join(dir, "score")
	script := `#!/bin/sh
if [ "$1" = "--validate-query" ]; then
	echo validate >> "${0%/*}/calls"
else
	echo calculate >> "${0%/*}/calls"
fi
exec "$SCORING_BIN" "$@"
`
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil { //nolint:gosec // test wrapper script
		t.Fatal(err)
	}
	count := func() scorerCalls {
		data, err := os.ReadFile(log) //nolint:gosec // path built in this test
		if os.IsNotExist(err) {
			return scorerCalls{}
		}
		if err != nil {
			t.Fatal(err)
		}
		return scorerCalls{
			validations:  strings.Count(string(data), "validate\n"),
			calculations: strings.Count(string(data), "calculate\n"),
		}
	}
	return scorer.New(wrapper, 2, 5*time.Second), count
}

func TestSavingUnchangedPresetSkipsValidation(t *testing.T) {
	runner, calls := countingScorer(t)
	h, fixture := newScoreOwnerHarness(t, runner)
	h.seedTenant(1, "acme", 100, 10, "api")
	alice := h.addSession(h.userID(1), "score-owner")
	fixture.set(func(f *adminGitHub) { f.roles["score-owner"] = "admin" })
	save := func(body string) int {
		t.Helper()
		rec := h.do("PUT", "/v1/organizations/acme/scores/presets/mine", alice, []byte(body), map[string]string{"Origin": appOrigin})
		if rec.Code != 200 {
			t.Fatalf("save preset = %d %s", rec.Code, rec.Body)
		}
		return calls().validations
	}
	if n := save(`{"period":{"kind":"custom","start":"2026-01-01T00:00:00Z","end":"2026-01-02T00:00:00Z"},"filter":{"search":"alice"}}`); n != 1 {
		t.Fatalf("first save validated %d times, want 1", n)
	}
	// Same body with another key order and whitespace.
	if n := save(`{ "filter": { "search": "alice" }, "period": { "end": "2026-01-02T00:00:00Z", "start": "2026-01-01T00:00:00Z", "kind": "custom" } }`); n != 1 {
		t.Fatalf("unchanged save validated again: %d runs", n)
	}
	if n := save(`{"filter":{"search":"bob"}}`); n != 2 {
		t.Fatalf("changed save validated %d times in total, want 2", n)
	}
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/mine", alice, []byte(`{"filter":{"preset":"nope"}}`), map[string]string{"Origin": appOrigin}); rec.Code != 400 {
		t.Fatalf("invalid changed body = %d %s", rec.Code, rec.Body)
	}
	for _, rules := range []string{
		`{}`,
		`{"basePoints":[{"type":"commit","points":4}]}`,
		strings.TrimSuffix(presetRules(4), "}") + `,"unknown":true}`,
	} {
		rec := h.do("PUT", "/v1/organizations/acme/scores/presets/invalid-rules", alice, []byte(`{"rules":`+rules+`}`), map[string]string{"Origin": appOrigin})
		if rec.Code != 400 {
			t.Fatalf("invalid/incomplete rules %s = %d %s", rules, rec.Code, rec.Body)
		}
	}
}
