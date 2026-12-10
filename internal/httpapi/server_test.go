package httpapi_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/httpapi"
)

func TestNewServerSetsEveryTimeout(t *testing.T) {
	t.Parallel()
	srv := httpapi.NewServer(http.NotFoundHandler(), slog.New(slog.DiscardHandler))

	timeouts := map[string]time.Duration{
		"ReadHeaderTimeout": srv.ReadHeaderTimeout,
		"ReadTimeout":       srv.ReadTimeout,
		"WriteTimeout":      srv.WriteTimeout,
		"IdleTimeout":       srv.IdleTimeout,
	}
	for name, timeout := range timeouts {
		if timeout <= 0 {
			t.Errorf("%s = %v, want a positive timeout", name, timeout)
		}
	}
	if srv.ErrorLog == nil {
		t.Error("ErrorLog is nil, want server errors routed to the logger")
	}
}

// slowHandler signals started when a request arrives and answers only once
// release is closed.
func slowHandler(started chan<- struct{}, release <-chan struct{}) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	})
}

type serveResult struct {
	status int
	err    error
}

// startServing serves handler on a random local port until ctx is done and
// sends one GET request to it, returning the request's and Serve's outcomes.
func startServing(ctx context.Context, t *testing.T, handler http.Handler, drain time.Duration) (
	request <-chan serveResult, served <-chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := httpapi.NewServer(handler, slog.New(slog.DiscardHandler))

	servedc := make(chan error, 1)
	go func() { servedc <- httpapi.Serve(ctx, srv, ln, drain) }()

	requestc := make(chan serveResult, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			requestc <- serveResult{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		_, err = io.ReadAll(resp.Body)
		requestc <- serveResult{status: resp.StatusCode, err: err}
	}()
	return requestc, servedc
}

func TestServeDrainsInFlightRequestsOnShutdown(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	started, release := make(chan struct{}), make(chan struct{})
	request, served := startServing(ctx, t, slowHandler(started, release), 5*time.Second)

	<-started
	cancel()
	select {
	case err := <-served:
		t.Fatalf("Serve returned %v before the in-flight request finished", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)

	if got := <-request; got.err != nil || got.status != http.StatusOK {
		t.Errorf("in-flight request = %d, %v; want 200 and no error", got.status, got.err)
	}
	if err := <-served; err != nil {
		t.Errorf("Serve() = %v, want nil after a clean drain", err)
	}
}

func TestServeGivesUpWhenTheDrainTimesOut(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	request, served := startServing(ctx, t, slowHandler(started, release), 50*time.Millisecond)

	<-started
	cancel()

	if err := <-served; !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Serve() = %v, want context.DeadlineExceeded", err)
	}
	if got := <-request; got.err == nil {
		t.Errorf("request cut by the forced close = %d, want a connection error", got.status)
	}
}

func TestServeReportsAListenerFailure(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	_ = ln.Close()
	srv := httpapi.NewServer(http.NotFoundHandler(), slog.New(slog.DiscardHandler))

	if err := httpapi.Serve(t.Context(), srv, ln, time.Second); err == nil {
		t.Error("Serve() on a closed listener = nil, want an error")
	}
}
