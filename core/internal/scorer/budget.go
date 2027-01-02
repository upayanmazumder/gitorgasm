package scorer

import "fmt"

// Measured per calculation: the Rust child needs up to 4 MiB plus nine times its input, and the
// open input can be fully resident in the page cache. Go holds the output it reads, up to the
// output limit, and a worker also keeps its first board while it calculates the second.
const (
	// minHeadroom is the least memory a plan leaves unassigned; a plan leaves a tenth of the
	// container when that is more, so a calculation at its limits peaks below 90 percent.
	minHeadroom    = 12 << 20
	childBaseRSS   = 4 << 20
	childExpansion = 9 // Covers the measured RSS of dense scorer inputs, including team definitions.
	fileExpansion  = 1
	// outputPerInput sets the output limit to the input limit. An output larger than its input
	// only comes from one contributor or repository per event.
	outputPerInput = 1
	// minGoLimit is the lowest Go soft memory target a plan sets; a container that cannot fit its
	// minimum input above it is too small.
	minGoLimit = 32 << 20
	// minInputBytes is the smallest input a scorer slot accepts.
	minInputBytes = 12 << 20
	// apiSlots scorer processes run at once in the API.
	apiSlots = 2
)

// MemoryPlan splits one container's memory between Go's soft target and its scorer slots.
type MemoryPlan struct {
	// GoLimit is the Go soft memory target to run with. It is lower than the requested target
	// when that target leaves less than the minimum input.
	GoLimit     int64
	Slots       int
	InputBytes  int64
	OutputBytes int64
}

// WorkerPlan sizes the worker's one scorer slot for a container of podLimit bytes. goLimit is the
// Go runtime's current soft target. The worker keeps its default board while it calculates the
// public board, so the plan holds one more output.
func WorkerPlan(podLimit, goLimit int64) (MemoryPlan, error) {
	return planMemory(podLimit, goLimit, 1, 1)
}

// APIPlan sizes the API's two scorer slots for a container of podLimit bytes, so that one large
// query cannot take the memory that the other slot and the API itself need.
func APIPlan(podLimit, goLimit int64) (MemoryPlan, error) {
	return planMemory(podLimit, goLimit, apiSlots, 0)
}

func planMemory(podLimit, goLimit int64, slots int, keptOutputs int64) (MemoryPlan, error) {
	perInput := int64(slots)*(childExpansion+fileExpansion+outputPerInput) + keptOutputs*outputPerInput
	fixed := max(minHeadroom, podLimit/10) + int64(slots)*childBaseRSS
	// A lower requested target is kept; only the container itself can be too small.
	maxGoLimit := podLimit - fixed - minInputBytes*perInput
	if maxGoLimit < minGoLimit {
		return MemoryPlan{}, fmt.Errorf("a memory limit of %d bytes is too small for %d scorer slots of at least %d input bytes each (need at least %d bytes)",
			podLimit, slots, minInputBytes, minPodLimit(int64(slots), perInput))
	}
	plan := MemoryPlan{GoLimit: min(goLimit, maxGoLimit), Slots: slots}
	plan.InputBytes = (podLimit - plan.GoLimit - fixed) / perInput
	plan.OutputBytes = plan.InputBytes * outputPerInput
	return plan, nil
}

// minPodLimit is the smallest container limit whose plan fits the minimum input above minGoLimit.
func minPodLimit(slots, perInput int64) int64 {
	assigned := minGoLimit + slots*childBaseRSS + minInputBytes*perInput
	pod := max(assigned+minHeadroom, assigned*10/9-1)
	for pod-max(minHeadroom, pod/10) < assigned {
		pod++
	}
	return pod
}
