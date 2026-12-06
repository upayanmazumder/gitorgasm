package publicreport

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/contributions"
)

// Request limits for one report. The public token allows 5,000 requests an hour shared by every report, so one
// report spends at most about two fifths of that, and a single repository at most a quarter of the report's share.
const (
	reportRequestBudget        = 2000
	repositoryRequestAllowance = 500
	collectConcurrency         = 4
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

func (m *meteredAPI) GetPage(ctx context.Context, path, operation string, dst any) (string, error) {
	if err := m.charge(); err != nil {
		return "", err
	}
	return m.api.GetPage(ctx, path, operation, dst)
}

func (m *meteredAPI) QueryPartial(ctx context.Context, operation, query string, variables map[string]any, data any, ignore func(string, []any) bool) error {
	if err := m.charge(); err != nil {
		return err
	}
	return m.api.QueryPartial(ctx, operation, query, variables, data, ignore)
}
