package store

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
)

func TestRecordModelUsageCacheTokensAndHitRate(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation)
	ctx := context.Background()
	st, _, sourceID := newExpiryFixture(t, now)
	matID := insertStaleMaterial(t, st, sourceID, "缓存命中测试资料", now)

	record := func(hit, miss int64, cost float64) {
		t.Helper()
		if _, err := st.RecordModelUsage(ctx, domain.ModelUsageLog{
			MaterialID:           &matID,
			Step:                 domain.ModelStepPrescreen,
			Attempt:              1,
			Model:                "m",
			InputTokens:          hit + miss,
			OutputTokens:         100,
			CacheHitInputTokens:  hit,
			CacheMissInputTokens: miss,
			CostCNY:              cost,
		}, now); err != nil {
			t.Fatalf("record usage: %v", err)
		}
	}
	record(800, 200, 0.01)
	record(0, 500, 0.02)

	status, err := st.GetBudgetStatus(ctx, now)
	if err != nil {
		t.Fatalf("get budget status: %v", err)
	}
	var prescreen *domain.StepUsageSummary
	for i := range status.StepBreakdown {
		if status.StepBreakdown[i].Step == domain.ModelStepPrescreen {
			prescreen = &status.StepBreakdown[i]
		}
	}
	if prescreen == nil {
		t.Fatalf("prescreen not in breakdown: %+v", status.StepBreakdown)
	}
	if prescreen.CacheHitInputTokens != 800 || prescreen.CacheMissInputTokens != 700 {
		t.Fatalf("cache tokens = %d/%d, want 800/700", prescreen.CacheHitInputTokens, prescreen.CacheMissInputTokens)
	}
	wantRate := 800.0 / 1500.0 * 100
	if math.Abs(prescreen.CacheHitRate-wantRate) > 1e-9 {
		t.Fatalf("cache hit rate = %.6f, want %.6f", prescreen.CacheHitRate, wantRate)
	}

	logs, err := st.ListUsageLogsForMaterial(ctx, matID)
	if err != nil {
		t.Fatalf("list usage logs: %v", err)
	}
	if len(logs) != 2 || logs[0].CacheHitInputTokens != 800 || logs[0].CacheMissInputTokens != 200 {
		t.Fatalf("usage log cache tokens not persisted: %+v", logs)
	}

	diag, err := st.GetMaterialDiagnostic(ctx, matID)
	if err != nil {
		t.Fatalf("get material diagnostic: %v", err)
	}
	if diag.TotalCacheHitInputTok != 800 || diag.TotalCacheMissInputTok != 700 {
		t.Fatalf("diagnostic cache totals = %d/%d, want 800/700",
			diag.TotalCacheHitInputTok, diag.TotalCacheMissInputTok)
	}
	if math.Abs(diag.CacheHitRate-wantRate) > 1e-9 {
		t.Fatalf("diagnostic cache hit rate = %.6f, want %.6f", diag.CacheHitRate, wantRate)
	}
}
