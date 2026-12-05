package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/testkit"
)

func TestModelConfigRequiredFieldsAndIncompleteWarning(t *testing.T) {
	h := testkit.NewHarness(t)
	owner := h.LoginAsOwner()
	base := h.ExternalMock.URL + "/v1"

	// 1. 启用但缺 API 密钥 -> 400。
	resp, body := h.DoJSON(owner, http.MethodPut, "/admin/api/models/event_group", map[string]any{
		"base_url": base, "model": "mock-eg", "peak_output_per_1m": 8, "enabled": true,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing api_key should 400, got %d: %s", resp.StatusCode, string(body))
	}

	// 2. 启用但缺 model -> 400。
	resp2, body2 := h.DoJSON(owner, http.MethodPut, "/admin/api/models/event_group", map[string]any{
		"base_url": base, "api_key": "sk-eg", "peak_output_per_1m": 8, "enabled": true,
	})
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing model should 400, got %d: %s", resp2.StatusCode, string(body2))
	}

	// 3. 启用且三项齐全 -> 200。
	okResp, okBody := h.DoJSON(owner, http.MethodPut, "/admin/api/models/event_group", map[string]any{
		"base_url": base, "model": "mock-eg", "api_key": "sk-eg", "peak_output_per_1m": 8, "enabled": true,
	})
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("complete config should 200, got %d: %s", okResp.StatusCode, string(okBody))
	}

	// 4. 已存密钥、表单提交空 API Key 时仍完整（保留旧密钥）。
	keepResp, keepBody := h.DoJSON(owner, http.MethodPut, "/admin/api/models/event_group", map[string]any{
		"base_url": base, "model": "mock-eg-v2", "peak_output_per_1m": 8, "enabled": true,
	})
	if keepResp.StatusCode != http.StatusOK {
		t.Fatalf("empty api_key should preserve stored key, got %d: %s", keepResp.StatusCode, string(keepBody))
	}
	var saved domain.ModelStepConfigView
	if err := json.Unmarshal(keepBody, &saved); err != nil {
		t.Fatalf("unmarshal saved: %v", err)
	}
	if !saved.APIKeySet || saved.Model != "mock-eg-v2" {
		t.Fatalf("stored api_key should be preserved, got %+v", saved)
	}

	// 5. 诊断页列出已启用但不完整的步骤（默认启用但全空的 embedding/translate 等）。
	diagResp, diagHTML := h.GetHTML(owner, "/admin/diagnostics")
	if diagResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 diagnostics, got %d", diagResp.StatusCode)
	}
	for _, want := range []string{"已启用但不完整的模型步骤", "预筛"} {
		if !strings.Contains(diagHTML, want) {
			t.Fatalf("diagnostics missing incomplete warning fragment %q", want)
		}
	}
}
