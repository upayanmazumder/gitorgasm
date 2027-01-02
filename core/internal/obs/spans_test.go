package obs

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// spanText flattens everything an exporter would send for a span.
func spanText(s tracetest.SpanStub) string {
	var b strings.Builder
	b.WriteString(s.Name + " " + s.Status.Description)
	for _, kv := range s.Attributes {
		b.WriteString(" " + string(kv.Key) + "=" + kv.Value.String())
	}
	for _, e := range s.Events {
		b.WriteString(" " + e.Name)
		for _, kv := range e.Attributes {
			b.WriteString(" " + string(kv.Key) + "=" + kv.Value.String())
		}
	}
	return b.String()
}

func TestExportedSpansKeepOnlyURLOrigins(t *testing.T) {
	mem := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(SanitizeSpans(mem)))
	t.Cleanup(func() { _ = tp.Shutdown(t.Context()) })

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) }))
	defer upstream.Close()
	client := &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport, otelhttp.WithTracerProvider(tp))}

	var gotQuery string
	handler := otelhttp.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, upstream.URL+"/push/secret-path-token?key=secret-client-query", nil)
		if resp, err := client.Do(req); err == nil {
			_ = resp.Body.Close()
		}
		w.WriteHeader(http.StatusNoContent)
	}), "http", otelhttp.WithTracerProvider(tp))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/callback?code=secret-code&state=secret-state", nil))

	if gotQuery != "code=secret-code&state=secret-state" {
		t.Fatalf("handler query = %q, want the callback query unchanged", gotQuery)
	}
	_, span := tp.Tracer("test").Start(t.Context(), "failing")
	span.RecordError(errors.New(`Post "https://push.example.test/send/secret-path-token?x=1": timeout`))
	span.SetStatus(codes.Error, "failed https://push.example.test/send/secret-path-token")
	span.End()

	spans := mem.GetSpans()
	if len(spans) != 3 {
		t.Fatalf("exported %d spans, want 3", len(spans))
	}
	sawOrigin := false
	for _, s := range spans {
		text := spanText(s)
		if strings.Contains(text, "secret") {
			t.Fatalf("span %q exports private request detail: %s", s.Name, text)
		}
		sawOrigin = sawOrigin || strings.Contains(text, upstream.URL)
	}
	if !sawOrigin {
		t.Fatal("client span lost the upstream origin")
	}
}

func TestTracingDoesNotForwardRequestBaggage(t *testing.T) {
	prev, prevTP := otel.GetTextMapPropagator(), otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTextMapPropagator(prev); otel.SetTracerProvider(prevTP) })
	shutdown, err := InitTracing(t.Context(), "test", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = shutdown(t.Context()) })

	var forwarded http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	client := &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}
	var inbound baggage.Baggage
	handler := otelhttp.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inbound = baggage.FromContext(r.Context())
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, upstream.URL, nil)
		if resp, err := client.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}), "http")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("baggage", "member=caller-supplied")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if inbound.Len() != 0 {
		t.Fatalf("request context carries baggage %q", inbound.String())
	}
	if forwarded == nil || forwarded.Get("baggage") != "" {
		t.Fatalf("outgoing headers = %v, want no baggage", forwarded)
	}
	if forwarded.Get("traceparent") == "" {
		t.Fatal("outgoing request lost trace context")
	}
}
