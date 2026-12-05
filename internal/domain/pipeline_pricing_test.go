package domain

import (
	"math"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
)

func tieredTestConfig() ModelStepConfig {
	return ModelStepConfig{
		Step:          ModelStepScore,
		TieredPricing: true,
		PeakPrice: ModelPriceCNY{
			CacheHitInputPer1M:  0.04,
			CacheMissInputPer1M: 2,
			OutputPer1M:         8,
		},
		OffpeakPrice: ModelPriceCNY{
			CacheHitInputPer1M:  0.02,
			CacheMissInputPer1M: 1,
			OutputPer1M:         4,
		},
		Enabled: true,
	}
}

// 一个输入未命中 token 单价 + 一个输出 token 单价各按百万 tokens 计，成本即高峰 2+8=10、空闲 1+4=5。
func costAt(t *testing.T, cfg ModelStepConfig, at time.Time) float64 {
	t.Helper()
	return cfg.CalculateCostCNY(0, 1_000_000, 1_000_000, at)
}

func mustTime(t *testing.T, y, m, d, hour, min int) time.Time {
	t.Helper()
	return time.Date(y, time.Month(m), d, hour, min, 0, 0, clock.ShanghaiLocation)
}

func TestCalculateCostCNYTieredBoundaries(t *testing.T) {
	cfg := tieredTestConfig()
	const peak, offpeak = 10.0, 5.0
	cases := []struct {
		name string
		at   time.Time
		want float64
	}{
		{"8:59 空闲", mustTime(t, 2026, 12, 2, 8, 59), offpeak},
		{"9:00 高峰", mustTime(t, 2026, 12, 2, 9, 0), peak},
		{"12:00 空闲", mustTime(t, 2026, 12, 2, 12, 0), offpeak},
		{"13:59 空闲", mustTime(t, 2026, 12, 2, 13, 59), offpeak},
		{"14:00 高峰", mustTime(t, 2026, 12, 2, 14, 0), peak},
		{"18:00 空闲", mustTime(t, 2026, 12, 2, 18, 0), offpeak},
		{"周六全天空闲", mustTime(t, 2026, 12, 5, 10, 0), offpeak},
		{"法定节假日全天空闲", mustTime(t, 2026, 10, 1, 10, 0), offpeak},
	}
	for _, c := range cases {
		if got := costAt(t, cfg, c.at); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: cost=%.6f want %.6f", c.name, got, c.want)
		}
	}
}

func TestCalculateCostCNYCacheHitVsMiss(t *testing.T) {
	cfg := tieredTestConfig()
	at := mustTime(t, 2026, 12, 2, 10, 0)
	got := cfg.CalculateCostCNY(1_000_000, 0, 1_000_000, at)
	want := 0.04 + 8 // 高峰命中输入 + 输出
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("cost=%.6f want %.6f", got, want)
	}
}

func TestCalculateCostCNYNonTieredIgnoresTime(t *testing.T) {
	cfg := ModelStepConfig{
		Step: ModelStepScore,
		PeakPrice: ModelPriceCNY{
			CacheHitInputPer1M:  10,
			CacheMissInputPer1M: 20,
			OutputPer1M:         30,
		},
		OffpeakPrice: ModelPriceCNY{}, // 非分时模型不使用空闲价格
		Enabled:      true,
	}
	const want float64 = 20 + 30
	for _, at := range []time.Time{
		mustTime(t, 2026, 12, 2, 10, 0), // 高峰时段
		mustTime(t, 2026, 12, 2, 22, 0), // 空闲时段
		mustTime(t, 2026, 12, 5, 10, 0), // 周末
	} {
		if got := costAt(t, cfg, at); math.Abs(got-want) > 1e-9 {
			t.Errorf("非分时模型在 %s 成本=%.6f want %.6f", at.Format(time.RFC3339), got, want)
		}
	}
}

func TestIsPeakHour(t *testing.T) {
	cases := []struct {
		at   time.Time
		want bool
	}{
		{mustTime(t, 2026, 12, 2, 9, 0), true},
		{mustTime(t, 2026, 12, 2, 11, 59), true},
		{mustTime(t, 2026, 12, 2, 12, 0), false},
		{mustTime(t, 2026, 12, 2, 14, 0), true},
		{mustTime(t, 2026, 12, 2, 17, 59), true},
		{mustTime(t, 2026, 12, 2, 18, 0), false},
		{mustTime(t, 2026, 12, 5, 10, 0), false},
		{mustTime(t, 2026, 10, 1, 10, 0), false},
	}
	for _, c := range cases {
		if got := IsPeakHour(c.at); got != c.want {
			t.Errorf("%s: IsPeakHour=%v want %v", c.at.Format(time.RFC3339), got, c.want)
		}
	}
}
