package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
)

func TestUpsertModelConfigRequiresFieldsWhenEnabled(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation)
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "required.db"), now)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	price := domain.ModelPriceCNY{OutputPer1M: 8}
	incomplete := []struct {
		name string
		cfg  domain.ModelStepConfig
	}{
		{"缺 base_url", domain.ModelStepConfig{Step: domain.ModelStepEventGroup, Enabled: true, Model: "m", APIKey: "k", PeakPrice: price}},
		{"缺 model", domain.ModelStepConfig{Step: domain.ModelStepEventGroup, Enabled: true, BaseURL: "b", APIKey: "k", PeakPrice: price}},
		{"缺 api_key", domain.ModelStepConfig{Step: domain.ModelStepEventGroup, Enabled: true, BaseURL: "b", Model: "m", PeakPrice: price}},
	}
	for _, c := range incomplete {
		if _, err := st.UpsertModelConfig(ctx, c.cfg, false, now); !errors.Is(err, domain.ErrModelConfigIncomplete) {
			t.Fatalf("%s: expected ErrModelConfigIncomplete, got %v", c.name, err)
		}
	}

	// 缺项保存失败时数据库不写入：默认配置的 UpdatedAt 仍为零值。
	notWritten, err := st.GetModelConfig(ctx, domain.ModelStepEventGroup)
	if err != nil {
		t.Fatalf("get event_group after failed saves: %v", err)
	}
	if !notWritten.UpdatedAt.IsZero() {
		t.Fatalf("failed save must not write DB, got %+v", notWritten)
	}

	// 三项齐全可保存。
	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
		Step: domain.ModelStepEventGroup, Enabled: true,
		BaseURL: "https://x/v1", Model: "m", APIKey: "sk-1", PeakPrice: price,
	}, false, now); err != nil {
		t.Fatalf("expected complete config to save, got %v", err)
	}

	// 已存密钥、表单提交空 API Key 时仍判定为完整并保留旧密钥。
	saved, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
		Step: domain.ModelStepEventGroup, Enabled: true,
		BaseURL: "https://x/v2", Model: "m2", PeakPrice: price,
	}, true, now)
	if err != nil {
		t.Fatalf("expected empty api_key to preserve stored key, got %v", err)
	}
	if saved.APIKey != "sk-1" || saved.BaseURL != "https://x/v2" {
		t.Fatalf("preserved config wrong: %+v", saved)
	}
}
