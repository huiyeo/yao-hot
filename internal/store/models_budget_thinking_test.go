package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
)

func TestModelConfigThinkingDefaultsAndRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation)
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "thinking.db"), now)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// 迁移默认：写作步骤开启思考且强度 high，预筛步骤默认关闭。
	write, err := st.GetModelConfig(ctx, domain.ModelStepWrite)
	if err != nil {
		t.Fatalf("get write: %v", err)
	}
	if !write.ThinkingEnabled || write.ReasoningEffort != "high" {
		t.Fatalf("write default thinking = %v/%q, want true/high", write.ThinkingEnabled, write.ReasoningEffort)
	}
	prescreen, err := st.GetModelConfig(ctx, domain.ModelStepPrescreen)
	if err != nil {
		t.Fatalf("get prescreen: %v", err)
	}
	if prescreen.ThinkingEnabled {
		t.Fatalf("prescreen default thinking should be disabled, got %+v", prescreen)
	}

	// 写入并读回思考开关与强度。
	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
		Step: domain.ModelStepEventGroup, Enabled: true,
		BaseURL: "https://x/v1", Model: "m", APIKey: "sk-1",
		PeakPrice:       domain.ModelPriceCNY{OutputPer1M: 8},
		ThinkingEnabled: true,
		ReasoningEffort: "max",
	}, false, now); err != nil {
		t.Fatalf("upsert thinking config: %v", err)
	}
	got, err := st.GetModelConfig(ctx, domain.ModelStepEventGroup)
	if err != nil {
		t.Fatalf("get event_group: %v", err)
	}
	if !got.ThinkingEnabled || got.ReasoningEffort != "max" {
		t.Fatalf("thinking round-trip = %v/%q, want true/max", got.ThinkingEnabled, got.ReasoningEffort)
	}
}
