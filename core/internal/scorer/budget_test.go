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

func TestAPIPlanKeepsTwoSlotsWithTheMinimumInput(t *testing.T) {
	// The API ran with a Go target of 256 MiB in a 384 MiB container.
	plan, err := APIPlan(384<<20, 256<<20)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Slots != 2 || plan.InputBytes != apiMinInputBytes || plan.GoLimit >= 256<<20 {
		t.Fatalf("plan = %+v, want two slots of 12 MiB with a lower Go target", plan)
	}
	fixed := int64(goHeadroom + plan.Slots*childBaseRSS)
	if used := plan.GoLimit + fixed + int64(plan.Slots)*plan.InputBytes*(childExpansion+fileExpansion); used > 384<<20 {
		t.Fatalf("plan %+v needs %d bytes, more than the container", plan, used)
	}
}
