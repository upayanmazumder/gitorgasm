package scorer

import (
	"os"
	"testing"
	"time"
)

const parentOnlyVar = "GITORGASM_SCORER_PARENT_ONLY"

// envScript records whether the parent-only variable reached the child, then answers like the score binary.
func envScript(t *testing.T) (bin, seen string) {
	t.Helper()
	bin = writeScript(t, "#!/bin/sh\ncat >/dev/null\nprintf '%s' \"${"+parentOnlyVar+"-absent}\" > \"$0.seen\"\nprintf '{}'\n")
	return bin, bin + ".seen"
}

func assertChildSaw(t *testing.T, seen, want string) {
	t.Helper()
	got, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("score process saw %q, want %q", got, want)
	}
}

func TestValidateRunsWithoutParentEnvironment(t *testing.T) {
	t.Setenv(parentOnlyVar, "parent-value")
	bin, seen := envScript(t)
	runner := New(bin, 1, time.Second)
	if err := runner.Validate(t.Context(), 10, 1, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	assertChildSaw(t, seen, "absent")
}

func TestCalculateRunsWithoutParentEnvironment(t *testing.T) {
	t.Setenv(parentOnlyVar, "parent-value")
	bin, seen := envScript(t)
	runner := New(bin, 1, time.Second)
	if _, err := runner.Calculate(t.Context(), newTestInput(t, runner)); err != nil {
		t.Fatal(err)
	}
	assertChildSaw(t, seen, "absent")
}
