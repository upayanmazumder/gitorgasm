package publicreport

import (
	"context"
	"errors"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
)

type countingAPI struct{ calls int }

func (c *countingAPI) GetPage(context.Context, string, string, any) (string, error) {
	c.calls++
	return "", nil
}

func (c *countingAPI) GetObject(context.Context, string, string, any) error {
	c.calls++
	return nil
}

func (c *countingAPI) QueryPartial(context.Context, string, string, map[string]any, any, func(string, []any) bool) error {
	c.calls++
	return nil
}

func TestMeteredAPIStopsAtTheRepositoryAllowance(t *testing.T) {
	inner := &countingAPI{}
	report := &requestBudget{limit: 100}
	m := &meteredAPI{api: inner, report: report, allowance: 3}
	for range 3 {
		if _, err := m.GetPage(t.Context(), "/x", "op", nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.QueryPartial(t.Context(), "op", "q", nil, nil, nil); !errors.Is(err, errRequestBudget) {
		t.Fatalf("fourth request err = %v, want the budget error", err)
	}
	if inner.calls != 3 {
		t.Fatalf("calls reaching GitHub = %d, want 3", inner.calls)
	}
	if report.exhausted() {
		t.Fatal("one repository's allowance must not spend the whole report")
	}
}

func TestMeteredAPIStopsWhenTheReportBudgetIsSpent(t *testing.T) {
	report := &requestBudget{limit: 2}
	a := &meteredAPI{api: &countingAPI{}, report: report, allowance: 10}
	b := &meteredAPI{api: &countingAPI{}, report: report, allowance: 10}
	if _, err := a.GetPage(t.Context(), "/x", "op", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.GetPage(t.Context(), "/x", "op", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.GetPage(t.Context(), "/x", "op", nil); !errors.Is(err, errRequestBudget) {
		t.Fatalf("err = %v, want the budget error", err)
	}
	if !report.exhausted() {
		t.Fatal("report budget should be exhausted")
	}
}

type flakyAPI struct{ failures, calls int }

func (f *flakyAPI) GetPage(context.Context, string, string, any) (string, error) {
	f.calls++
	if f.calls <= f.failures {
		return "", &github.APIError{Operation: "op", Status: 502, Kind: github.KindTransient}
	}
	return "next", nil
}

func (f *flakyAPI) GetObject(ctx context.Context, path, operation string, dst any) error {
	_, err := f.GetPage(ctx, path, operation, dst)
	return err
}

func (f *flakyAPI) QueryPartial(context.Context, string, string, map[string]any, any, func(string, []any) bool) error {
	return nil
}

func TestMeteredAPIRetriesTransientFailures(t *testing.T) {
	flaky := &flakyAPI{failures: 2}
	report := &requestBudget{limit: 100}
	m := &meteredAPI{api: flaky, report: report, allowance: 10}
	next, err := m.GetPage(t.Context(), "/x", "op", nil)
	if err != nil || next != "next" {
		t.Fatalf("GetPage = %q, %v; want success after two retries", next, err)
	}
	if report.spent.Load() != 3 {
		t.Fatalf("charged %d requests, want 3", report.spent.Load())
	}
	flaky = &flakyAPI{failures: 10}
	m = &meteredAPI{api: flaky, report: &requestBudget{limit: 100}, allowance: 10}
	if _, err := m.GetPage(t.Context(), "/x", "op", nil); !github.IsKind(err, github.KindTransient) || flaky.calls != 3 {
		t.Fatalf("err = %v after %d calls; want the transient error after 3", err, flaky.calls)
	}
}
