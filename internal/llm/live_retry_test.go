package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func isRetryableLLMError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "status 429") || strings.Contains(msg, "status 5") ||
		strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded")
}

func retryLiveCall[T any](ctx context.Context, attempts int, baseDelay, maxDelay time.Duration, onRetry func(attempt int, err error, delay time.Duration), fn func(context.Context) (T, error)) (T, error) {
	var zero T
	if attempts <= 0 {
		attempts = 1
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	delay := baseDelay
	for attempt := 0; attempt < attempts; attempt++ {
		v, err := fn(ctx)
		if err == nil {
			return v, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return zero, ctxErr
		}
		if !isRetryableLLMError(err) {
			return zero, err
		}
		if attempt == attempts-1 {
			return zero, fmt.Errorf("重试 %d 次后仍失败：%w", attempts, err)
		}
		wait := delay
		if maxDelay > 0 && wait > maxDelay {
			wait = maxDelay
		}
		if onRetry != nil {
			onRetry(attempt+1, err, wait)
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return zero, ctx.Err()
		case <-timer.C:
		}
		if maxDelay > 0 && delay < maxDelay {
			delay = min(delay*2, maxDelay)
		} else if maxDelay <= 0 {
			delay *= 2
		}
	}
	return zero, errors.New("重试次数耗尽")
}

func TestRetryLiveCallRetriesTransientErrorUntilSuccess(t *testing.T) {
	type ctxKey struct{}
	callerCtx := context.WithValue(t.Context(), ctxKey{}, "live-test")

	attempts := 0
	got, err := retryLiveCall(callerCtx, 3, time.Millisecond, 5*time.Millisecond, nil, func(ctx context.Context) (string, error) {
		if ctx == nil || ctx.Value(ctxKey{}) != "live-test" {
			t.Fatalf("expected caller context to be passed through, got %v", ctx)
		}
		attempts++
		if attempts == 1 {
			return "", errors.New("status 429 rate limited")
		}
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if got != "ok" {
		t.Fatalf("got %q, want %q", got, "ok")
	}
	if attempts != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts)
	}
}

func TestRetryLiveCallCancelsDuringBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	calls := 0
	start := time.Now()
	_, err := retryLiveCall(ctx, 3, 5*time.Second, 5*time.Second, func(int, error, time.Duration) {
		cancel()
	}, func(context.Context) (string, error) {
		calls++
		return "", errors.New("status 429 rate limited")
	})
	elapsed := time.Since(start)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("expected immediate cancellation, took %s", elapsed)
	}
	if calls != 1 {
		t.Fatalf("expected 1 call before cancellation, got %d", calls)
	}
}

func TestRetryLiveCallStopsOnNonRetryableError(t *testing.T) {
	calls := 0
	start := time.Now()
	_, err := retryLiveCall(t.Context(), 3, 5*time.Second, 5*time.Second, nil, func(context.Context) (string, error) {
		calls++
		return "", errors.New("status 400 invalid request")
	})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "status 400") {
		t.Fatalf("expected status 400 error, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 call, got %d", calls)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("expected immediate failure without backoff, took %s", elapsed)
	}
}

func TestRetryLiveCallDoesNotSleepAfterFinalAttempt(t *testing.T) {
	calls := 0
	retryNotified := false
	start := time.Now()
	_, err := retryLiveCall(t.Context(), 1, 5*time.Second, 5*time.Second, func(int, error, time.Duration) {
		retryNotified = true
	}, func(context.Context) (string, error) {
		calls++
		return "", errors.New("status 503 unavailable")
	})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "status 503") {
		t.Fatalf("expected wrapped status 503 error, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 call, got %d", calls)
	}
	if retryNotified {
		t.Fatal("did not expect onRetry after final failed attempt")
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("expected no sleep after final attempt, took %s", elapsed)
	}
}

func TestRetryLiveCallStopsWhenContextDoneInCall(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	calls := 0
	start := time.Now()
	_, err := retryLiveCall(ctx, 3, 5*time.Second, 5*time.Second, nil, func(context.Context) (string, error) {
		calls++
		cancel()
		return "", context.DeadlineExceeded
	})
	elapsed := time.Since(start)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 call when context is canceled, got %d", calls)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("expected immediate stop without backoff, took %s", elapsed)
	}
}
