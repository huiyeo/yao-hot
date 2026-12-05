package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/store"
)

func newScoreGateway(t *testing.T, handler http.HandlerFunc) (*Gateway, *httptest.Server, *atomic.Int32) {
	t.Helper()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation)
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "gw.db"), now)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)

	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
		Step:    domain.ModelStepScore,
		BaseURL: srv.URL + "/v1",
		Model:   "mock-score",
		APIKey:  "sk-test",
		Enabled: true,
		PeakPrice: domain.ModelPriceCNY{
			CacheMissInputPer1M: 2,
			OutputPer1M:         8,
		},
	}, false, now); err != nil {
		t.Fatalf("configure score model: %v", err)
	}
	gw := NewGateway(srv.Client(), st, clock.RealClock{})
	return gw, srv, &calls
}

func writeChatContent(t *testing.T, w http.ResponseWriter, content string) {
	t.Helper()
	body := map[string]any{
		"choices": []map[string]any{{"message": map[string]any{"content": content}}},
		"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(body); err != nil {
		t.Fatalf("encode chat response: %v", err)
	}
}

func TestScoreBlindRetriesOnceWithStrictPrompt(t *testing.T) {
	var bodies []string
	gw, _, calls := newScoreGateway(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		if len(bodies) == 1 {
			writeChatContent(t, w, "完全不是 JSON")
			return
		}
		writeChatContent(t, w, `{"score": 88, "reason": "质量高"}`)
	})

	dec, err := gw.ScoreBlind(context.Background(), BlindMaterialInput{
		MaterialID: 0, InterestID: 0, InterestName: "AI", Title: "t", Body: "b",
	}, 1)
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if dec.Score != 88 {
		t.Fatalf("score=%d want 88", dec.Score)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected exactly 2 calls (initial + one retry), got %d", calls.Load())
	}
	if len(bodies) == 2 && !strings.Contains(bodies[1], "严格模式") {
		t.Fatalf("retry request should carry strict prompt, got: %s", bodies[1])
	}
}

func TestScoreBlindFailsAfterRetryWithRawExcerpt(t *testing.T) {
	gw, _, calls := newScoreGateway(t, func(w http.ResponseWriter, r *http.Request) {
		writeChatContent(t, w, "<<<完全无法解析的输出>>>")
	})

	_, err := gw.ScoreBlind(context.Background(), BlindMaterialInput{
		MaterialID: 0, InterestID: 0, InterestName: "AI", Title: "t", Body: "b",
	}, 1)
	if !errors.Is(err, ErrInvalidModelOutput) {
		t.Fatalf("expected ErrInvalidModelOutput, got %v", err)
	}
	if !strings.Contains(err.Error(), "raw:") {
		t.Fatalf("error should include raw excerpt, got %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 calls before giving up, got %d", calls.Load())
	}
}
