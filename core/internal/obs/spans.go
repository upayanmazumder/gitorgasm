package obs

import (
	"context"
	"net/url"
	"regexp"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// urlPattern finds URLs in span text so only their scheme and host are kept.
var urlPattern = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>]+`)

// SanitizeSpans wraps an exporter so exported spans keep URL origins only and no query strings.
func SanitizeSpans(exp sdktrace.SpanExporter) sdktrace.SpanExporter { return sanitizer{exp} }

type sanitizer struct{ sdktrace.SpanExporter }

func (s sanitizer) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	out := make([]sdktrace.ReadOnlySpan, len(spans))
	for i, sp := range spans {
		out[i] = sanitizedSpan{ReadOnlySpan: sp}
	}
	return s.SpanExporter.ExportSpans(ctx, out)
}

type sanitizedSpan struct{ sdktrace.ReadOnlySpan }

func (s sanitizedSpan) Attributes() []attribute.KeyValue {
	return sanitizeAttributes(s.ReadOnlySpan.Attributes())
}

func (s sanitizedSpan) Events() []sdktrace.Event {
	events := s.ReadOnlySpan.Events()
	out := make([]sdktrace.Event, len(events))
	for i, e := range events {
		e.Name = redactURLs(e.Name)
		e.Attributes = sanitizeAttributes(e.Attributes)
		out[i] = e
	}
	return out
}

func (s sanitizedSpan) Status() sdktrace.Status {
	st := s.ReadOnlySpan.Status()
	st.Description = redactURLs(st.Description)
	return st
}

// sanitizeAttributes drops query strings and reduces full URLs and URL-bearing text to origins.
func sanitizeAttributes(attrs []attribute.KeyValue) []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, len(attrs))
	for _, kv := range attrs {
		switch {
		case kv.Key == "url.query":
			continue
		case kv.Value.Type() == attribute.STRING:
			out = append(out, attribute.String(string(kv.Key), redactURLs(kv.Value.AsString())))
		default:
			out = append(out, kv)
		}
	}
	return out
}

func redactURLs(s string) string {
	return urlPattern.ReplaceAllStringFunc(s, func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return "[url]"
		}
		return u.Scheme + "://" + u.Host
	})
}
