package contributions

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Requests per processed commit, using the same workers on both sides:
//
//	sum(rate(gitorgasm_github_requests_total{operation=~"graphql/commit-facts|repos/get-commit|repos/list-pull-requests-associated-with-commit"}[10m]))
//	  / sum(rate(gitorgasm_github_commits_processed_total[10m]))
//
// This counts all HTTP outcomes and every association page. Add repos/list-commits
// to the numerator to include parent pages. Token requests are not attributed to commits.
// The transport counter has no pass label, so sum the denominator over all passes.
//
// These counters reset at worker restart. Use rate or increase before summing.
// A commit counts after its final checkpoint succeeds, not when a job starts or
// publishes. A resume counts on completion without recounting completed items.
// Refresh passes and replays count again if they complete. The counters do not
// measure unique commits or preserve work that Prometheus missed between scrapes.
var (
	commitsProcessed = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gitorgasm_github_commits_processed_total",
		Help: "Commit observations with a successful final contribution checkpoint, by collection pass.",
	}, []string{"pass"})
	commitWindowProcessed  = commitsProcessed.WithLabelValues("window")
	commitRefreshProcessed = commitsProcessed.WithLabelValues("refresh")
	commitSourceProcessed  = commitsProcessed.WithLabelValues("source")

	// Resuming at associations bypasses the detail cache. A durable lookup error is not a miss.
	commitDetailCache = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gitorgasm_github_commit_detail_cache_total",
		Help: "Commit detail cache lookups by result: memory hit, durable hit, or miss to fetch from GitHub.",
	}, []string{"result"})
	commitDetailMemoryHit  = commitDetailCache.WithLabelValues("memory_hit")
	commitDetailDurableHit = commitDetailCache.WithLabelValues("durable_hit")
	commitDetailCacheMiss  = commitDetailCache.WithLabelValues("miss")

	// Each commit counts once, after its event checkpoint, under the path that resolved its associations.
	commitAssociations = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gitorgasm_github_commit_associations_total",
		Help: "Commit pull request associations resolved, by source: GraphQL batch or REST fallback.",
	}, []string{"source"})
	commitAssociationGraphQL = commitAssociations.WithLabelValues("graphql")
	commitAssociationREST    = commitAssociations.WithLabelValues("rest")
)

func (p *contributionPass) recordCommitProcessed() {
	switch {
	case p.scope == "commits":
		commitSourceProcessed.Inc()
	case p.state.CommitRefresh:
		commitRefreshProcessed.Inc()
	default:
		commitWindowProcessed.Inc()
	}
}
