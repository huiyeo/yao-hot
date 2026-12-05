package llm

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
)

func decodeUsage(t *testing.T, raw string) chatUsage {
	t.Helper()
	var resp chatCompletionResponse
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	return resp.Usage
}

func TestResolveCacheTokenCounts(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantHit  int64
		wantMiss int64
		wantOK   bool
	}{
		{
			name:     "DeepSeek 命中与未命中字段齐全",
			raw:      `{"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":200,"prompt_cache_hit_tokens":800,"prompt_cache_miss_tokens":200}}`,
			wantHit:  800,
			wantMiss: 200,
			wantOK:   true,
		},
		{
			name:     "硅基流动 prompt_tokens_details.cached_tokens",
			raw:      `{"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":200,"prompt_tokens_details":{"cached_tokens":600}}}`,
			wantHit:  600,
			wantMiss: 400,
			wantOK:   true,
		},
		{
			name:     "缺失缓存字段按全部未命中",
			raw:      `{"choices":[],"usage":{"prompt_tokens":500,"completion_tokens":100}}`,
			wantHit:  0,
			wantMiss: 500,
			wantOK:   false,
		},
		{
			name:     "仅给命中数时用 prompt_tokens 补未命中",
			raw:      `{"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":200,"prompt_cache_hit_tokens":300}}`,
			wantHit:  300,
			wantMiss: 700,
			wantOK:   true,
		},
		{
			name:     "仅给未命中数时用 prompt_tokens 补命中",
			raw:      `{"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":200,"prompt_cache_miss_tokens":250}}`,
			wantHit:  750,
			wantMiss: 250,
			wantOK:   true,
		},
	}
	for _, c := range cases {
		hit, miss, ok := resolveCacheTokenCounts(decodeUsage(t, c.raw))
		if hit != c.wantHit || miss != c.wantMiss || ok != c.wantOK {
			t.Errorf("%s: got hit=%d miss=%d ok=%v, want hit=%d miss=%d ok=%v",
				c.name, hit, miss, ok, c.wantHit, c.wantMiss, c.wantOK)
		}
	}
}

// 带缓存字段的响应：成本按命中、未命中分别计价。
func TestCacheTokenCostByHitAndMiss(t *testing.T) {
	cfg := domain.ModelStepConfig{
		Step: domain.ModelStepScore,
		PeakPrice: domain.ModelPriceCNY{
			CacheHitInputPer1M:  0.04,
			CacheMissInputPer1M: 2,
			OutputPer1M:         8,
		},
		Enabled: true,
	}
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation)

	for _, c := range []struct {
		name     string
		raw      string
		wantCost float64
	}{
		{
			name:     "DeepSeek 800 命中 200 未命中",
			raw:      `{"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":200,"prompt_cache_hit_tokens":800,"prompt_cache_miss_tokens":200}}`,
			wantCost: (800*0.04 + 200*2 + 200*8) / 1_000_000.0,
		},
		{
			name:     "硅基流动 600 命中 400 未命中",
			raw:      `{"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":200,"prompt_tokens_details":{"cached_tokens":600}}}`,
			wantCost: (600*0.04 + 400*2 + 200*8) / 1_000_000.0,
		},
		{
			name:     "缺失字段全部按未命中",
			raw:      `{"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":200}}`,
			wantCost: (1000*2 + 200*8) / 1_000_000.0,
		},
	} {
		u := decodeUsage(t, c.raw)
		hit, miss, _ := resolveCacheTokenCounts(u)
		got := cfg.CalculateCostCNY(hit, miss, u.CompletionTokens, at)
		if math.Abs(got-c.wantCost) > 1e-12 {
			t.Errorf("%s: cost=%.12f want %.12f", c.name, got, c.wantCost)
		}
	}
}
