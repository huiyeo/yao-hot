package ingest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newRetryCollector(t *testing.T, base time.Duration) *Collector {
	t.Helper()
	return NewCollector(&http.Client{Timeout: 5 * time.Second}, nil, nil, CollectorOptions{
		MaxConcurrency:      2,
		FetchRetryBaseDelay: base,
	})
}

func statusThenOK(t *testing.T, counter *atomic.Int32, failStatus int, retryResponse string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if counter.Add(1) == 1 {
			w.WriteHeader(failStatus)
			return
		}
		if retryResponse != "" {
			w.Header().Set("Retry-After", retryResponse)
		}
		_, _ = w.Write([]byte("ok"))
	}))
}

func TestFetchRetriesTransientStatuses(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			srv := statusThenOK(t, &calls, status, "")
			defer srv.Close()
			c := newRetryCollector(t, time.Millisecond)
			data, _, err := c.fetch(context.Background(), srv.URL, fetchOptions{})
			if err != nil {
				t.Fatalf("expected success after retry, got %v", err)
			}
			if string(data) != "ok" {
				t.Fatalf("data=%q", data)
			}
			if calls.Load() != 2 {
				t.Fatalf("calls=%d want 2", calls.Load())
			}
		})
	}
}

func TestFetch404OnlyRetriesForWebList(t *testing.T) {
	var calls atomic.Int32
	srv := statusThenOK(t, &calls, http.StatusNotFound, "")
	defer srv.Close()
	c := newRetryCollector(t, time.Millisecond)

	if _, _, err := c.fetch(context.Background(), srv.URL, fetchOptions{}); err == nil {
		t.Fatal("plain fetch must not retry 404")
	}
	if calls.Load() != 1 {
		t.Fatalf("plain 404 calls=%d want 1", calls.Load())
	}

	calls.Store(0)
	data, _, err := c.fetch(context.Background(), srv.URL, fetchOptions{RetryNotFound: true})
	if err != nil {
		t.Fatalf("web_list 404 must retry and succeed, got %v", err)
	}
	if string(data) != "ok" || calls.Load() != 2 {
		t.Fatalf("data=%q calls=%d", data, calls.Load())
	}
}

func TestFetchGivesUpAfterMaxAttempts(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := newRetryCollector(t, time.Millisecond)
	_, _, err := c.fetch(context.Background(), srv.URL, fetchOptions{})
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected 503 error, got %v", err)
	}
	if calls.Load() != fetchMaxAttempts {
		t.Fatalf("calls=%d want %d", calls.Load(), fetchMaxAttempts)
	}
}

func TestFetchStopsRetryingWhenContextExpires(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := newRetryCollector(t, 300*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := c.fetch(ctx, srv.URL, fetchOptions{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("retry sleep must observe context, took %s", time.Since(start))
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d want 1", calls.Load())
	}
}

func TestParseRetryAfterAndDelay(t *testing.T) {
	if got := parseRetryAfter("2"); got != 2*time.Second {
		t.Fatalf("parseRetryAfter(2)=%v", got)
	}
	if got := parseRetryAfter(""); got != 0 {
		t.Fatalf("parseRetryAfter(empty)=%v", got)
	}
	if got := parseRetryAfter("abc"); got != 0 {
		t.Fatalf("parseRetryAfter(abc)=%v", got)
	}
	c := newRetryCollector(t, 300*time.Millisecond)
	if got := c.fetchRetryDelay(1, 0); got != 300*time.Millisecond {
		t.Fatalf("attempt1 delay=%v", got)
	}
	if got := c.fetchRetryDelay(2, 0); got != 600*time.Millisecond {
		t.Fatalf("attempt2 delay=%v", got)
	}
	if got := c.fetchRetryDelay(1, 2*time.Second); got != 2*time.Second {
		t.Fatalf("retry-after override=%v", got)
	}
	if got := c.fetchRetryDelay(6, 0); got != maxFetchRetryAfter {
		t.Fatalf("delay cap=%v", got)
	}
}
