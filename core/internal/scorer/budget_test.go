package scorer

import (
	"strings"
	"testing"
)

func TestWorkerPlanLowersATargetThatLeavesTooLittleInput(t *testing.T) {
	// The previous worker setting of 224 MiB left 8 MiB of input in a 320 MiB container.
	plan, err := WorkerPlan(320<<20, 224<<20)
	if err != nil {
		t.Fatal(err)
	}
	if plan.GoLimit != 64<<20 || plan.InputBytes != workerMinInputBytes || plan.Slots != 1 {
		t.Fatalf("plan = %+v, want the Go target lowered to 64 MiB for 24 MiB of input", plan)
	}
	plan, err = WorkerPlan(320<<20, 48<<20)
	if err != nil {
		t.Fatal(err)
	}
	if plan.GoLimit != 48<<20 || plan.InputBytes <= workerMinInputBytes {
		t.Fatalf("plan = %+v, want a lower target kept and more input", plan)
	}
}

func TestWorkerPlanRefusesOnlyATooSmallContainer(t *testing.T) {
	if _, err := WorkerPlan(256<<20, 224<<20); err == nil || !strings.Contains(err.Error(), "too small") {
		t.Fatalf("err = %v, want a container that is too small", err)
	}
}
