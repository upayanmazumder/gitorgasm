package publicreport

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/contributions"
)

// Request limits for one report. The public token allows 5,000 requests an hour shared by every report, so one
// report spends at most about two fifths of that, and a single repository at most a quarter of the report's share.
const (
	reportRequestBudget        = 2000
	repositoryRequestAllowance = 500
	collectConcurrency         = 4
	collectionDeadline         = 10 * time.Minute
	transientRetries           = 2
	transientPause             = 2 * time.Second
)

// errRequestBudget ends one repository's collection early; the events it already read are kept.
var errRequestBudget = errors.New("public report: request budget spent")

// requestBudget counts the GitHub requests of a whole report.
type requestBudget struct {
	limit int64
	spent atomic.Int64
}

func (b *requestBudget) exhausted() bool { return b.spent.Load() >= b.limit }

// meteredAPI charges every request to the report and to its repository's allowance.
type meteredAPI struct {
	api       contributions.API
	report    *requestBudget
	allowance int64
	spent     atomic.Int64
}

func (m *meteredAPI) charge() error {
	if m.spent.Add(1) > m.allowance || m.report.spent.Add(1) > m.report.limit {
		return errRequestBudget
	}
	return nil
}

func (m *meteredAPI) GetPage(ctx context.Context, path, operation string, dst any) (next string, err error) {
	err = m.attempt(ctx, func() error {
		var callErr error
		next, callErr = m.api.GetPage(ctx, path, operation, dst)
		return callErr
	})
	return next, err
}

func (m *meteredAPI) GetObject(ctx context.Context, path, operation string, dst any) error {
	return m.attempt(ctx, func() error { return m.api.GetObject(ctx, path, operation, dst) })
}

func (m *meteredAPI) QueryPartial(ctx context.Context, operation, query string, variables map[string]any, data any, ignore func(string, []any) bool) error {
	return m.attempt(ctx, func() error {
		return m.api.QueryPartial(ctx, operation, query, variables, data, ignore)
	})
}

// attempt charges and runs one request, repeating it after a short pause when GitHub answers with a transient
// failure, so one 502 does not throw away a repository's progress. Every try is charged.
func (m *meteredAPI) attempt(ctx context.Context, call func() error) error {
	for try := 0; ; try++ {
		if err := m.charge(); err != nil {
			return err
		}
		err := call()
		if err == nil || !github.IsKind(err, github.KindTransient) || try == transientRetries {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(try+1) * transientPause):
		}
	}
}
