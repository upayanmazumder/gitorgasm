package execution_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
)

func TestGitHubFailureCode(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"rate limited", &github.APIError{Kind: github.KindRateLimited}, "github_rate_limited"},
		{"transient", fmt.Errorf("fetch commits: %w", &github.APIError{Kind: github.KindTransient}), "github_unavailable"},
		{"unauthorized", &github.APIError{Kind: github.KindUnauthorized}, "github_forbidden"},
		{"forbidden", &github.APIError{Kind: github.KindForbidden}, "github_forbidden"},
		{"not found", &github.APIError{Kind: github.KindNotFound}, "installation_not_found"},
		{"invalid", &github.APIError{Kind: github.KindInvalid}, "github_invalid"},
		{"cancelled", context.Canceled, "interrupted"},
		{"deadline", fmt.Errorf("fetch commits: %w", context.DeadlineExceeded), "interrupted"},
		{"internal", errors.New("private failure details"), "internal_error"},
		{"GitHub error before cancellation", errors.Join(context.Canceled, &github.APIError{Kind: github.KindTransient}), "github_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := execution.GitHubFailureCode(tc.err); got != tc.want {
				t.Errorf("GitHubFailureCode(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}
