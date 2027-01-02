package scorer

import "fmt"

// Measured per calculation: the Rust child needs up to 4 MiB plus nine times its input, and the
// open input can be fully resident in the page cache.
const (
	goHeadroom     = 12 << 20
	childBaseRSS   = 4 << 20
	childExpansion = 9 // Covers the measured RSS of dense scorer inputs, including team definitions.
	fileExpansion  = 1
	// minGoLimit is the lowest Go soft memory target a plan sets; a container that cannot fit its
	// minimum input above it is too small.
	minGoLimit = 32 << 20
	// workerMinInputBytes is the smallest input the worker's one scorer slot accepts.
	workerMinInputBytes = 24 << 20
	// apiSlots scorer processes run at once in the API, each with at least apiMinInputBytes of input.
	apiSlots         = 2
	apiMinInputBytes = 12 << 20
)

// MemoryPlan splits one container's memory between Go's soft target and its scorer slots.
type MemoryPlan struct {
	// GoLimit is the Go soft memory target to run with. It is lower than the requested target
	// when that target leaves less than the minimum input.
	GoLimit    int64
	Slots      int
	InputBytes int64
}

// WorkerPlan sizes the worker's one scorer slot for a container of podLimit bytes. goLimit is the
// Go runtime's current soft target.
func WorkerPlan(podLimit, goLimit int64) (MemoryPlan, error) {
	return planMemory(podLimit, goLimit, 1, workerMinInputBytes)
}

// APIPlan sizes the API's two scorer slots for a container of podLimit bytes, so that one large
// query cannot take the memory that the other slot and the API itself need.
func APIPlan(podLimit, goLimit int64) (MemoryPlan, error) {
	return planMemory(podLimit, goLimit, apiSlots, apiMinInputBytes)
}

func planMemory(podLimit, goLimit int64, slots int, minInput int64) (MemoryPlan, error) {
	perInput := int64(slots) * (childExpansion + fileExpansion)
	fixed := goHeadroom + int64(slots)*childBaseRSS
	plan := MemoryPlan{GoLimit: goLimit, Slots: slots}
	if goLimit > podLimit-fixed-minInput*perInput {
		plan.GoLimit = podLimit - fixed - minInput*perInput
	}
	if plan.GoLimit < minGoLimit {
		return MemoryPlan{}, fmt.Errorf("a memory limit of %d bytes is too small for %d scorer slots of at least %d input bytes each (need at least %d bytes)",
			podLimit, slots, minInput, minGoLimit+fixed+minInput*perInput)
	}
	plan.InputBytes = (podLimit - plan.GoLimit - fixed) / perInput
	return plan, nil
}
