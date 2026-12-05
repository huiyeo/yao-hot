package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/testkit"
)

func TestModelThinkingConfigRoundTripAndValidation(t *testing.T) {
	h := testkit.NewHarness(t)
	owner := h.LoginAsOwner()
	base := h.ExternalMock.URL + "/v1"

	// 1. 非法思考强度 -> 400。
	badResp, badBody := h.DoJSON(owner, http.MethodPut, "/admin/api/models/event_group", map[string]any{
		"base_url": base, "model": "mock-eg", "api_key": "sk-eg",
		"peak_output_per_1m": 8, "reasoning_effort": "ultra", "enabled": true,
	})
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid reasoning_effort should 400, got %d: %s", badResp.StatusCode, string(badBody))
	}

	// 2. 合法思考配置保存成功并读回一致。
	okResp, okBody := h.DoJSON(owner, http.MethodPut, "/admin/api/models/event_group", map[string]any{
		"base_url": base, "model": "mock-eg", "api_key": "sk-eg",
		"peak_output_per_1m": 8, "thinking_enabled": true, "reasoning_effort": "max", "enabled": true,
	})
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("valid thinking config should 200, got %d: %s", okResp.StatusCode, string(okBody))
	}

	listResp, listBody := h.DoJSON(owner, http.MethodGet, "/admin/api/models", nil)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list models: %d %s", listResp.StatusCode, string(listBody))
	}
	var cfgs []domain.ModelStepConfigView
	if err := json.Unmarshal(listBody, &cfgs); err != nil {
		t.Fatalf("unmarshal models: %v", err)
	}
	byStep := make(map[domain.ModelStep]domain.ModelStepConfigView, len(cfgs))
	for _, c := range cfgs {
		byStep[c.Step] = c
	}
	eg := byStep[domain.ModelStepEventGroup]
	if !eg.ThinkingEnabled || eg.ReasoningEffort != "max" {
		t.Fatalf("event_group thinking round-trip = %v/%q, want true/max", eg.ThinkingEnabled, eg.ReasoningEffort)
	}
	// 迁移默认：写作步骤开启思考、强度 high。
	write := byStep[domain.ModelStepWrite]
	if !write.ThinkingEnabled || write.ReasoningEffort != "high" {
		t.Fatalf("write default thinking = %v/%q, want true/high", write.ThinkingEnabled, write.ReasoningEffort)
	}
}
