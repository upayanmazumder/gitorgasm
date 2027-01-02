package contributions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// A source run cannot tell an empty branch from a refusal, so its commit list answers stay errors and published commits stay.
func TestScopedCommitSourceReturnsListRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		fork   bool
	}{{"list 409", http.StatusConflict, false}, {"compare 404", http.StatusNotFound, true}, {"compare 422", http.StatusUnprocessableEntity, true}} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/repos/org/repo" {
					_, _ = fmt.Fprint(w, `{"id":99}`)
					return
				}
				if r.URL.Path == "/repos/org/repo/commits" || strings.Contains(r.URL.Path, "/compare/") {
					w.WriteHeader(tc.status)
					_, _ = fmt.Fprint(w, `{"message":"refused"}`)
					return
				}
				_, _ = fmt.Fprint(w, `[]`)
			})
			window := testWindow(t)
			if tc.fork {
				window.ForkCompare = &models.ForkCompare{Base: "up:main", Head: "org:dev"}
			}
			finished := false
			err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", window, models.ContributionCursor{}, "commits", Options{},
				func(page models.ContributionPage) error {
					finished = finished || page.Next.Phase == models.PhaseDone
					return nil
				})
			if apiErr, ok := errors.AsType[*github.APIError](err); !ok || apiErr.Status != tc.status || finished {
				t.Fatalf("source run err=%v finished=%v, want the %d returned", err, finished, tc.status)
			}
		})
	}
}

// failingObserve admits every request and cannot record the answer marked with 4242 remaining requests.
type failingObserve struct{}

func (failingObserve) Reserve(context.Context, int64, github.RateResource) (int64, time.Duration, error) {
	return 1, 0, nil
}

func (failingObserve) Observe(_ context.Context, _ int64, _ github.RateResource, _ int64, obs github.BudgetObservation) error {
	if obs.Remaining == 4242 {
		return context.DeadlineExceeded
	}
	return nil
}

// An empty-repository answer whose budget could not be recorded is a budget failure, not an empty branch.
func TestEmptyListWithBudgetFailureIsNotCompletion(t *testing.T) {
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo/commits" {
			w.Header().Set("X-RateLimit-Remaining", "4242")
			w.WriteHeader(http.StatusConflict)
			_, _ = fmt.Fprint(w, `{"message":"Git Repository is empty."}`)
			return
		}
		_, _ = fmt.Fprint(w, `[]`)
	})
	c.SetInstallationRequestBudget(failingObserve{})
	_, cursors, err := collect(t, c, models.ContributionCursor{})
	if _, ok := errors.AsType[*github.BudgetError](err); !ok {
		t.Fatalf("err=%v cursors=%v, want the budget failure", err, cursors)
	}
}
