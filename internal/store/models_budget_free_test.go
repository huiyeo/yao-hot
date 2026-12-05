package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
)

func TestUpsertModelConfigRejectsZeroPricePaid(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation)
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "free.db"), now)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// 迁移种子里的付费步骤是全零价且未标记免费，正是需要诊断页提示补录的历史配置。
	seeded, err := st.GetModelConfig(ctx, domain.ModelStepScore)
	if err != nil {
		t.Fatalf("get seeded score config: %v", err)
	}
	if !seeded.ZeroPricedPaid() {
		t.Fatalf("seeded score config should be zero-priced paid, got %+v", seeded)
	}

	// 未标记免费且零价的启用付费步骤保存失败。
	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{Step: domain.ModelStepScore, Enabled: true}, false, now); err == nil {
		t.Fatal("expected error saving zero-priced paid step without free flag")
	}

	// 勾选免费后允许零价。
	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
		Step: domain.ModelStepScore, Enabled: true, FreeModel: true,
		BaseURL: "https://x/v1", Model: "m", APIKey: "sk-1",
	}, false, now); err != nil {
		t.Fatalf("expected free zero-priced step to save, got %v", err)
	}

	// 付费步骤填正价可保存。
	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
		Step: domain.ModelStepPrescreen, Enabled: true,
		BaseURL: "https://x/v1", Model: "m", APIKey: "sk-1",
		PeakPrice: domain.ModelPriceCNY{OutputPer1M: 8},
	}, false, now); err != nil {
		t.Fatalf("expected priced paid step to save, got %v", err)
	}

	// 未启用的付费步骤允许零价。
	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{Step: domain.ModelStepWrite, Enabled: false}, false, now); err != nil {
		t.Fatalf("expected disabled step to save, got %v", err)
	}

	// 非付费步骤（embedding）允许零价。
	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
		Step: domain.ModelStepEmbedding, Enabled: true,
		BaseURL: "https://x/v1", Model: "m", APIKey: "sk-1",
	}, false, now); err != nil {
		t.Fatalf("expected non-paid embedding step to save, got %v", err)
	}
}
