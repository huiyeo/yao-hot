package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/testkit"
)

func TestModelZeroPricePaidValidationAndDiagnosticsWarning(t *testing.T) {
	h := testkit.NewHarness(t)
	owner := h.LoginAsOwner()

	// 1. 未标记免费且所有单价为 0 的启用付费步骤保存失败（400），并提示可勾选免费。
	resp, body := h.DoJSON(owner, http.MethodPut, "/admin/api/models/score", map[string]any{
		"base_url":                     h.ExternalMock.URL + "/v1",
		"model":                        "mock-score",
		"peak_cache_hit_input_per_1m":  0,
		"peak_cache_miss_input_per_1m": 0,
		"peak_output_per_1m":           0,
		"enabled":                      true,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for zero-priced paid step, got %d: %s", resp.StatusCode, string(body))
	}
	if !strings.Contains(string(body), "免费") {
		t.Fatalf("error message should mention 免费, got: %s", string(body))
	}

	// 2. 勾选免费模型后允许零价并持久化。
	okResp, okBody := h.DoJSON(owner, http.MethodPut, "/admin/api/models/score", map[string]any{
		"base_url":   h.ExternalMock.URL + "/v1",
		"model":      "mock-score",
		"api_key":    "sk-score",
		"free_model": true,
		"enabled":    true,
	})
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 marking score free, got %d: %s", okResp.StatusCode, string(okBody))
	}
	var saved domain.ModelStepConfigView
	if err := json.Unmarshal(okBody, &saved); err != nil {
		t.Fatalf("unmarshal saved config: %v", err)
	}
	if !saved.FreeModel {
		t.Fatalf("expected saved free_model=true, got %+v", saved)
	}

	// 3. 诊断页对剩余零价付费步骤（预筛、写作等种子默认全零价）给出醒目告警与步骤名。
	diagResp, diagHTML := h.GetHTML(owner, "/admin/diagnostics")
	if diagResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 diagnostics, got %d", diagResp.StatusCode)
	}
	for _, want := range []string{"零价付费步骤", "预筛"} {
		if !strings.Contains(diagHTML, want) {
			t.Fatalf("diagnostics page missing zero-price warning fragment %q", want)
		}
	}
}
