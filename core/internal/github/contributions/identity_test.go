package contributions

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

const issueSeven = `{"id":7007,"number":7,"user":{"id":2,"login":"bob","type":"User"},"created_at":"2026-10-26T10:00:00Z","updated_at":"2026-10-26T20:00:00Z","state":"open"}`

// collectIssueSeven runs CollectSource for issue:7 of repository 99 and returns its events and completed scopes.
func collectIssueSeven(t *testing.T, handler http.HandlerFunc) ([]models.Contribution, []string, error) {
	t.Helper()
	c, _ := contributionClient(t, handler)
	var events []models.Contribution
	var scopes []string
	err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "issue:7", Options{},
		func(p models.ContributionPage) error {
			events = append(events, p.Events...)
			scopes = append(scopes, p.CompletedScopes...)
			return nil
		})
	return events, scopes, err
}

func redirectTo(w http.ResponseWriter, location string) {
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusMovedPermanently)
	_, _ = fmt.Fprint(w, `{"message":"Moved Permanently"}`)
}

// A transferred issue is reported as moved after one read; the destination is never read with this source's identity.
func TestCollectSourceReportsATransferredIssueAsMoved(t *testing.T) {
	for _, tc := range []struct{ name, location string }{
		{"to another number", "/repositories/555/issues/3"},
		{"keeping its number", "/repositories/555/issues/7"},
		{"as an absolute URL", "{origin}/repositories/555/issues/3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads, destination int
			events, _, err := collectIssueSeven(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/repos/org/repo/issues/7":
					reads++
					redirectTo(w, strings.ReplaceAll(tc.location, "{origin}", "http://"+r.Host))
				case strings.HasPrefix(r.URL.Path, "/repositories/555/"):
					destination++
					_, _ = fmt.Fprint(w, issueSeven)
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			moved, ok := errors.AsType[*MovedError](err)
			_, number, _ := strings.Cut(strings.TrimPrefix(tc.location, "{origin}"), "/issues/")
			if !ok || moved.Scope != "issue:7" || moved.RepositoryID != 555 || number != fmt.Sprint(moved.Number) {
				t.Fatalf("CollectSource = %v, want the move to repository 555", err)
			}
			if reads != 1 || destination != 0 || len(events) != 0 {
				t.Fatalf("reads %d, destination reads %d, events %v; want one read and nothing published", reads, destination, events)
			}
		})
	}
}

// A named target is resolved to its stable ID before it counts as a move.
func TestCollectSourceResolvesANamedRedirectTarget(t *testing.T) {
	_, _, err := collectIssueSeven(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/issues/7":
			redirectTo(w, "/repos/acme/other/issues/3")
		case "/repos/acme/other":
			_, _ = fmt.Fprint(w, `{"id":555}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	if moved, ok := errors.AsType[*MovedError](err); !ok || moved.RepositoryID != 555 || moved.Number != 3 {
		t.Fatalf("CollectSource = %v, want the move to repository 555", err)
	}
}

// A renamed repository redirects to itself; the read follows GitHub's own Location, once proven to name
// the same repository ID and number, and collects the issue as usual.
func TestCollectSourceFollowsARenameOfTheSameRepository(t *testing.T) {
	for _, tc := range []struct{ name, location string }{
		{"by ID", "/repositories/99/issues/7"}, {"by name", "/repos/org/renamed/issues/7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads []string
			events, scopes, err := collectIssueSeven(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/issues/7":
					reads = append(reads, r.URL.Path)
					redirectTo(w, tc.location)
				case "/repos/org/renamed":
					_, _ = fmt.Fprint(w, `{"id":99}`)
				case tc.location:
					reads = append(reads, r.URL.Path)
					_, _ = fmt.Fprint(w, issueSeven)
				case "/repos/org/repo/issues/7/timeline":
					_, _ = fmt.Fprint(w, `[]`)
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			if err != nil || len(events) != 1 || events[0].EventID != "99:issue_open:7007" || !slices.Contains(scopes, "issue:7") {
				t.Fatalf("CollectSource = %v, events %v, scopes %v; want the renamed issue collected", err, events, scopes)
			}
			if !slices.Equal(reads, []string{"/repos/org/repo/issues/7", tc.location}) {
				t.Fatalf("issue reads %v; want the next read at exactly the Location %s", reads, tc.location)
			}
		})
	}
}

// After a rename, a pull request answer is reclassified by the repository ID that the redirect proved.
func TestCollectSourceReclassifiesAPullRequestBehindARename(t *testing.T) {
	_, _, err := collectIssueSeven(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/issues/7":
			redirectTo(w, "/repositories/99/issues/7")
		case "/repositories/99/issues/7":
			_, _ = fmt.Fprint(w, `{"id":7007,"number":7,"repository_url":"https://api.github.com/repos/org/renamed","pull_request":{},"created_at":"2026-10-01T00:00:00Z","updated_at":"2026-10-26T08:00:00Z"}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	if wrongKind, ok := errors.AsType[*WrongKindError](err); !ok || wrongKind.Equivalent != "pull:7" {
		t.Fatalf("CollectSource = %v, want the equivalent pull source", err)
	}
}

// A redirect that does not prove where the issue is keeps the source's facts: nothing is published or moved.
func TestCollectSourceDoesNotTrustAnUnverifiedRedirect(t *testing.T) {
	for _, tc := range []struct{ name, location string }{
		{"unparsable", "/somewhere/else"},
		{"other origin", "https://elsewhere.example/repositories/555/issues/3"},
		{"not an issue", "/repositories/555/pulls/3"},
		{"bad number", "/repositories/555/issues/03"},
		{"same repository, other number", "/repositories/99/issues/8"},
		{"odd name", "/repos/acme/a%20b/issues/3"},
		{"no target", ""},
		{"endless rename", "/repositories/99/issues/7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads := 0
			events, scopes, err := collectIssueSeven(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/issues/7", "/repositories/99/issues/7":
					reads++
					if tc.location == "" {
						w.WriteHeader(http.StatusMovedPermanently)
						return
					}
					redirectTo(w, tc.location)
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			if unverified, ok := errors.AsType[*UnverifiedRedirectError](err); !ok || unverified.Scope != "issue:7" {
				t.Fatalf("CollectSource = %v, want an unverified redirect", err)
			}
			if len(events) != 0 || len(scopes) != 0 || reads > maxIssueRedirects+1 {
				t.Fatalf("events %v, scopes %v after %d reads; want nothing published within the redirect bound", events, scopes, reads)
			}
		})
	}
}

// A named target that repos/get refuses is reported as such: the refusal does not show where the issue is. A
// hidden target stays unknown while this repository's own repos/get is refused too.
func TestCollectSourceReportsARefusedRedirectTarget(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			events, scopes, err := collectIssueSeven(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/issues/7":
					redirectTo(w, "/repos/acme/hidden/issues/3")
				case "/repos/acme/hidden":
					w.WriteHeader(status)
					_, _ = fmt.Fprint(w, `{"message":"refused"}`)
				case "/repos/org/repo":
					w.WriteHeader(http.StatusForbidden)
					_, _ = fmt.Fprint(w, `{"message":"refused"}`)
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			refused, ok := errors.AsType[*RedirectTargetUnavailableError](err)
			if !ok || refused.Scope != "issue:7" || refused.Status != status {
				t.Fatalf("CollectSource = %v, want the refused target", err)
			}
			if _, isAPI := errors.AsType[*github.APIError](err); isAPI || len(events) != 0 || len(scopes) != 0 {
				t.Fatalf("error %v exposes a GitHub status as the source's own, or events %v, scopes %v were published", err, events, scopes)
			}
		})
	}
}

// A rate limit while resolving a named target is the job's to wait out, not a property of the source.
func TestCollectSourceKeepsARateLimitWhileResolvingATarget(t *testing.T) {
	_, _, err := collectIssueSeven(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/issues/7":
			redirectTo(w, "/repos/acme/other/issues/3")
		default:
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	})
	if !github.IsKind(err, github.KindRateLimited) {
		t.Fatalf("CollectSource = %v, want the rate limit", err)
	}
}

// A listed issue that moved away or cannot be located during a full pass is kept for its own source, which alone
// verifies a move and retires the old facts; the pass continues.
func TestCollectIssuePhaseKeepsAnIssueItCannotLocate(t *testing.T) {
	for _, tc := range []struct{ name, location string }{
		{"unverified target", "/somewhere/else"}, {"refused target", "/repos/acme/hidden/issues/3"}, {"moved", "/repositories/555/issues/3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			visits := map[string]int{}
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				visits[r.URL.Path]++
				body := "[]"
				switch r.URL.Path {
				case "/repos/org/repo/issues":
					body = `[{"id":7007,"number":7,"updated_at":"2026-10-26T08:00:00Z"},` + issueSix + `]`
				case "/repos/org/repo/issues/7":
					redirectTo(w, tc.location)
					return
				case "/repos/acme/hidden", "/repos/org/repo":
					w.WriteHeader(http.StatusNotFound)
					return
				case "/repos/org/repo/issues/6":
					body = issueSix
				case "/repos/org/repo/issues/6/timeline", "/repos/org/repo/issues/comments", "/repos/org/repo/pulls/comments":
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = fmt.Fprint(w, body)
			})
			var completed, kept []string
			err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{Phase: models.PhaseIssues}, Options{},
				func(p models.ContributionPage) error {
					completed = append(completed, p.CompletedScopes...)
					kept = append(kept, p.KeptScopes...)
					return nil
				})
			if err != nil || !slices.Equal(kept, []string{"issue:7"}) || slices.Contains(completed, "issue:7") || !slices.Contains(completed, "issue:6") {
				t.Fatalf("Collect = %v, kept %v, completed %v; want issue:7 kept and issue:6 collected", err, kept, completed)
			}
			if visits["/repos/org/repo/pulls/comments"] != 1 {
				t.Fatal("the pass stopped before its comment phases")
			}
		})
	}
}

// A pull request whose base repository is this one retires the issue scope of its number. Another base is
// another repository's pull request, read by a name that repository took, and an answer without a base shows no
// repository at all, so in both nothing is completed.
func TestCollectSourcePullRetiresTheIssueAliasOfTheSameRepository(t *testing.T) {
	for _, tc := range []struct {
		name, base string
		retired    bool
	}{{"same repository", `,"base":{"repo":{"id":99}}`, true}, {"other repository", `,"base":{"repo":{"id":555}}`, false}, {"no base", ``, false}} {
		t.Run(tc.name, func(t *testing.T) {
			pull := strings.TrimSuffix(closedPull, "}") + tc.base + "}"
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/org/repo/pulls/4":
					_, _ = fmt.Fprint(w, pull)
				case "/repos/org/repo/pulls/4/reviews", "/repos/org/repo/issues/4/timeline":
					_, _ = fmt.Fprint(w, `[]`)
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			var scopes []string
			err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "pull:4", Options{},
				func(p models.ContributionPage) error { scopes = append(scopes, p.CompletedScopes...); return nil })
			if tc.name != "same repository" {
				want := map[string]int64{"other repository": 555, "no base": 0}[tc.name]
				reassigned, ok := errors.AsType[*RepositoryReassignedError](err)
				if !ok || reassigned.Scope != "pull:4" || reassigned.RepositoryID != want || len(scopes) != 0 {
					t.Fatalf("CollectSource = %v, completed %v; want the reassigned name refused", err, scopes)
				}
				return
			}
			if err != nil || !slices.Contains(scopes, "pull:4") || slices.Contains(scopes, "issue:4") != tc.retired {
				t.Fatalf("CollectSource = %v, completed %v; issue:4 retired should be %v", err, scopes, tc.retired)
			}
		})
	}
}

// A direct answer by the stored name counts only while that name still resolves to this repository ID: after a
// rename whose old name another repository took, GitHub answers that repository's issue without a redirect.
func TestCollectSourceRefusesAnIssueReadByANameThatNowBelongsToAnotherRepository(t *testing.T) {
	var timeline int
	events, scopes, err := collectIssueSeven(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/issues/7":
			_, _ = fmt.Fprint(w, `{"id":8007,"number":7,"user":{"id":3,"login":"carol","type":"User"},"repository_url":"https://api.github.com/repos/org/repo",`+
				`"created_at":"2026-10-26T10:00:00Z","updated_at":"2026-10-26T20:00:00Z","state":"open"}`)
		case "/repos/org/repo":
			_, _ = fmt.Fprint(w, `{"id":555}`)
		case "/repos/org/repo/issues/7/timeline":
			timeline++
			_, _ = fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	reassigned, ok := errors.AsType[*RepositoryReassignedError](err)
	if !ok || reassigned.Scope != "issue:7" || reassigned.RepositoryID != 555 {
		t.Fatalf("CollectSource = %v, want the name reported as another repository's", err)
	}
	if len(events) != 0 || len(scopes) != 0 || timeline != 0 {
		t.Fatalf("events %v, scopes %v, timeline reads %d; want nothing read or published", events, scopes, timeline)
	}
}

// A move out of reach is confirmed only by a 200 at GitHub's Location with the same number in another repository.
func TestConfirmMoveNeedsTheIssueAtItsLocation(t *testing.T) {
	for _, tc := range []struct {
		name            string
		status          int
		number, repoID  int64
		redirect, moved bool
	}{
		{name: "readable", status: http.StatusOK, number: 3, repoID: 555, moved: true},
		{name: "not found", status: http.StatusNotFound, number: 3, repoID: 555},
		{name: "forbidden", status: http.StatusForbidden, number: 3, repoID: 555},
		{name: "other number", status: http.StatusOK, number: 4, repoID: 555},
		{name: "this repository", status: http.StatusOK, number: 3, repoID: 99},
		{name: "another ID than the Location", status: http.StatusOK, number: 3, repoID: 556},
		{name: "redirected again", redirect: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repositories/555/issues/3":
					if tc.redirect {
						http.Redirect(w, r, "/repositories/556/issues/3", http.StatusMovedPermanently)
						return
					}
					w.WriteHeader(tc.status)
					_, _ = fmt.Fprintf(w, `{"id":33,"number":%d,"repository_url":"https://api.github.com/repos/globex/site"}`, tc.number)
				case "/repos/globex/site":
					_, _ = fmt.Fprintf(w, `{"id":%d}`, tc.repoID)
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			err := ConfirmMove(t.Context(), c.Installation(42), 99, &MovedError{Scope: "issue:5", RepositoryID: 555, Number: 3, Location: "/repositories/555/issues/3"})
			if _, unconfirmed := errors.AsType[*MoveUnconfirmedError](err); (err == nil) != tc.moved || (!tc.moved && !unconfirmed) {
				t.Fatalf("ConfirmMove = %v; moved should be %v", err, tc.moved)
			}
		})
	}
}

// A redirect or refusal whose budget could not be recorded is the job's budget failure, never a move or an unavailable target.
func TestIssueRedirectWithBudgetFailureIsTheJobsFailure(t *testing.T) {
	marked := func(w http.ResponseWriter) { w.Header().Set("X-RateLimit-Remaining", "4242") }
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"redirect to another repository", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/org/repo/issues/7" {
				marked(w)
				redirectTo(w, "/repositories/555/issues/3")
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}},
		{"named target refused", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/repos/org/repo/issues/7":
				redirectTo(w, "/repos/acme/other/issues/3")
			case "/repos/acme/other":
				marked(w)
				w.WriteHeader(http.StatusNotFound)
				_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
			default:
				_, _ = fmt.Fprint(w, `{"id":99,"full_name":"org/repo"}`)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := contributionClient(t, tc.handler)
			c.SetInstallationRequestBudget(failingObserve{})
			err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "issue:7", Options{},
				func(models.ContributionPage) error { return nil })
			_, moved := errors.AsType[*MovedError](err)
			_, unavailable := errors.AsType[*RedirectTargetUnavailableError](err)
			if _, ok := errors.AsType[*github.BudgetError](err); !ok || moved || unavailable {
				t.Fatalf("CollectSource = %v, want only the budget failure", err)
			}
		})
	}
}

// A redirect at the moved issue's Location whose budget could not be recorded is the job's failure, not an unconfirmed move.
func TestConfirmMoveRedirectWithBudgetFailureIsTheJobsFailure(t *testing.T) {
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "4242")
		redirectTo(w, "/repositories/556/issues/3")
	})
	c.SetInstallationRequestBudget(failingObserve{})
	err := ConfirmMove(t.Context(), c.Installation(42), 99, &MovedError{Scope: "issue:5", RepositoryID: 555, Number: 3, Location: "/repositories/555/issues/3"})
	if _, ok := errors.AsType[*github.BudgetError](err); !ok {
		t.Fatalf("ConfirmMove = %v, want the budget failure", err)
	}
}

// The commits source lists commits by the stored name, so it first proves that the name still answers this
// repository: after a rename, another repository can own the old name.
func TestCollectSourceCommitsRequiresTheRepositoryToOwnItsName(t *testing.T) {
	var commitReads int
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo":
			_, _ = fmt.Fprint(w, `{"id":555,"full_name":"org/repo"}`)
		default:
			commitReads++
			_, _ = fmt.Fprint(w, `[]`)
		}
	})
	var pages int
	err := CollectSource(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), models.ContributionCursor{}, "commits", Options{},
		func(models.ContributionPage) error {
			pages++
			return nil
		})
	reassigned, ok := errors.AsType[*RepositoryReassignedError](err)
	if !ok || reassigned.Scope != "commits" || reassigned.RepositoryID != 555 || commitReads != 0 || pages != 0 {
		t.Fatalf("CollectSource = %v, commit reads %d, pages %d; want the name reported as another repository's before any read", err, commitReads, pages)
	}
}
