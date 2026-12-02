package observability_test

import (
	"bufio"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/middleware/observability"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/middleware/security"
)

func TestAccessLogResponseControllerPreservesOrdinaryTimeout(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	release := make(chan struct{})
	streamErrors := make(chan error, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
		controller := http.NewResponseController(w)
		if err := controller.SetWriteDeadline(time.Time{}); err != nil {
			streamErrors <- err
			return
		}
		if _, err := io.WriteString(w, "initial\n"); err != nil {
			streamErrors <- err
			return
		}
		if err := controller.Flush(); err != nil {
			streamErrors <- err
			return
		}
		select {
		case <-release:
		case <-r.Context().Done():
			streamErrors <- r.Context().Err()
			return
		}
		if err := controller.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
			streamErrors <- err
			return
		}
		if _, err := io.WriteString(w, "after-timeout\n"); err != nil {
			streamErrors <- err
			return
		}
		streamErrors <- controller.Flush()
	})
	mux.HandleFunc("GET /ordinary", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(150 * time.Millisecond)
		_, _ = io.WriteString(w, "must-not-arrive")
		_ = http.NewResponseController(w).Flush()
	})
	var handler http.Handler = mux
	handler = security.CheckOrigin("https://app.example.test", handler)
	handler = observability.AccessLog(log, handler)
	handler = security.SecurityHeaders(handler)
	handler = observability.Recoverer(log, handler)
	handler = observability.RequestID(handler)
	handler = otelhttp.NewHandler(handler, "transport-test")
	server := httptest.NewUnstartedServer(handler)
	server.Config.WriteTimeout = 50 * time.Millisecond
	server.Start()
	defer server.Close()
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Get(server.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Errorf("close stream response: %v", err)
		}
	}()
	reader := bufio.NewReader(res.Body)
	if line, err := reader.ReadString('\n'); err != nil || line != "initial\n" {
		t.Fatalf("initial flush = %q, %v", line, err)
	}
	time.Sleep(150 * time.Millisecond)
	close(release)
	if line, err := reader.ReadString('\n'); err != nil || line != "after-timeout\n" {
		t.Fatalf("stream failed beyond ordinary WriteTimeout: %q, %v", line, err)
	}
	if err := <-streamErrors; err != nil {
		t.Fatalf("stream controller: %v", err)
	}
	ordinary, err := client.Get(server.URL + "/ordinary")
	if err == nil {
		body, readErr := io.ReadAll(ordinary.Body)
		_ = ordinary.Body.Close()
		if readErr == nil && len(body) != 0 {
			t.Fatalf("ordinary handler escaped its WriteTimeout: %q", body)
		}
	}
}
