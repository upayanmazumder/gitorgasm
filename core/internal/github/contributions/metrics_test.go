package contributions

import (
	"maps"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Read the exposed counters, summing over all transport status classes.
func commitMetricSnapshot(t *testing.T) map[string]float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	counts := make(map[string]float64)
	for _, family := range families {
		var label string
		switch family.GetName() {
		case "gitorgasm_github_commits_processed_total":
			label = "pass"
		case "gitorgasm_github_commit_detail_cache_total":
			label = "result"
		case "gitorgasm_github_commit_associations_total":
			label = "source"
		case "gitorgasm_github_requests_total":
			label = "operation"
		default:
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, pair := range metric.GetLabel() {
				if pair.GetName() != label {
					continue
				}
				value := pair.GetValue()
				if label == "operation" {
					switch value {
					case "repos/list-commits", "repos/get-commit", "repos/list-pull-requests-associated-with-commit", "graphql/commit-facts":
					default:
						continue
					}
				}
				counts[value] += metric.GetCounter().GetValue()
			}
		}
	}
	return counts
}

func requireCommitMetricDelta(t *testing.T, before, want map[string]float64) map[string]float64 {
	t.Helper()
	after := commitMetricSnapshot(t)
	got := make(map[string]float64)
	for label, value := range after {
		if delta := value - before[label]; delta != 0 {
			got[label] = delta
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("commit counter deltas = %v, want %v", got, want)
	}
	return after
}
