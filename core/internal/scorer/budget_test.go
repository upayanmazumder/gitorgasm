package scorer

import (
	"fmt"
	"strings"
	"testing"
)

func TestWorkerPlanLowersATargetThatLeavesTooLittleInput(t *testing.T) {
	// The previous worker setting of 224 MiB left too little input in a 320 MiB container.
	plan, err := WorkerPlan(320<<20, 224<<20)
	if err != nil {
		t.Fatal(err)
	}
	if plan.GoLimit >= 224<<20 || plan.InputBytes != minInputBytes || plan.Slots != 1 {
		t.Fatalf("plan = %+v, want the Go target lowered for the minimum input", plan)
	}
	plan, err = WorkerPlan(320<<20, 48<<20)
	if err != nil {
		t.Fatal(err)
	}
	if plan.GoLimit != 48<<20 || plan.InputBytes <= minInputBytes {
		t.Fatalf("plan = %+v, want a lower target kept and more input", plan)
	}
}

func TestPlansKeepALowGoTargetInALargeContainer(t *testing.T) {
	for name, plan := range map[string]func(int64, int64) (MemoryPlan, error){"worker": WorkerPlan, "api": APIPlan} {
		p, err := plan(1<<30, 16<<20)
		if err != nil || p.GoLimit != 16<<20 || p.InputBytes <= minInputBytes {
			t.Errorf("%s plan for a 1 GiB container and a 16 MiB Go target = %+v, %v", name, p, err)
		}
	}
}

func TestTooSmallContainerNamesAFittingLimit(t *testing.T) {
	for name, plan := range map[string]func(int64, int64) (MemoryPlan, error){"worker": WorkerPlan, "api": APIPlan} {
		_, err := plan(64<<20, 32<<20)
		var need int64
		if err == nil {
			t.Fatalf("%s plan accepted a 64 MiB container", name)
		}
		if _, scanErr := fmt.Sscanf(err.Error()[strings.Index(err.Error(), "need at least"):], "need at least %d bytes", &need); scanErr != nil {
			t.Fatal(scanErr)
		}
		if _, err := plan(need, 32<<20); err != nil {
			t.Errorf("%s plan refused the limit that its error named: %v", name, err)
		}
		if _, err := plan(need-1, 32<<20); err == nil {
			t.Errorf("%s plan accepted one byte less than the limit that its error named", name)
		}
	}
}

func TestWorkerPlanRefusesOnlyATooSmallContainer(t *testing.T) {
	if _, err := WorkerPlan(192<<20, 160<<20); err == nil || !strings.Contains(err.Error(), "too small") {
		t.Fatalf("err = %v, want a container that is too small", err)
	}
}

func TestAPIPlanKeepsTwoSlotsWithTheMinimumInput(t *testing.T) {
	// The API ran with a Go target of 256 MiB in a 384 MiB container.
	plan, err := APIPlan(384<<20, 256<<20)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Slots != 2 || plan.InputBytes != minInputBytes || plan.GoLimit >= 256<<20 {
		t.Fatalf("plan = %+v, want two slots of 12 MiB with a lower Go target", plan)
	}
	perSlot := childBaseRSS + plan.InputBytes*(childExpansion+fileExpansion) + plan.OutputBytes
	if used := plan.GoLimit + int64(plan.Slots)*perSlot; used > 384<<20-384<<20/10 {
		t.Fatalf("plan %+v needs %d bytes, more than 90 percent of the container", plan, used)
	}
}

func TestPlansBudgetTheOutputAndTheKeptBoard(t *testing.T) {
	worker, err := WorkerPlan(320<<20, 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	// One child, its input file, the output it returns and the board kept from the first calculation.
	used := worker.GoLimit + childBaseRSS + worker.InputBytes*(childExpansion+fileExpansion) + 2*worker.OutputBytes
	if worker.OutputBytes <= 0 || worker.OutputBytes >= maxOutputBytes || used > 320<<20-320<<20/10 {
		t.Fatalf("worker plan %+v uses %d bytes, want an output limit below %d within 90 percent", worker, used, maxOutputBytes)
	}
	api, err := APIPlan(384<<20, 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	if api.InputBytes < minInputBytes || api.OutputBytes <= 0 || api.OutputBytes >= maxOutputBytes {
		t.Fatalf("api plan %+v, want at least the minimum input and an output limit below %d", api, maxOutputBytes)
	}
}
