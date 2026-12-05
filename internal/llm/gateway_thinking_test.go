package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huiyeo/yao-hot/internal/domain"
)

func marshalReq(t *testing.T, cfg domain.ModelStepConfig) string {
	t.Helper()
	raw, err := json.Marshal(buildChatRequest(cfg, []chatMessage{{Role: "user", Content: "hi"}}, 0))
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	return string(raw)
}

func TestBuildChatRequestThinking(t *testing.T) {
	const deepseek = "https://api.deepseek.com"

	// 1. DeepSeek + 开启思考 + 强度：省略 thinking，发送 reasoning_effort。
	enabledReq := buildChatRequest(domain.ModelStepConfig{
		BaseURL: deepseek, Model: "deepseek-flash", ThinkingEnabled: true, ReasoningEffort: "low",
	}, nil, 0)
	if enabledReq.Thinking != nil {
		t.Fatalf("thinking enabled should not send disabled, got %+v", enabledReq.Thinking)
	}
	if enabledReq.ReasoningEffort != "low" {
		t.Fatalf("reasoning_effort=%q want low", enabledReq.ReasoningEffort)
	}
	if enabledReq.MaxTokens != defaultMaxTokens {
		t.Fatalf("max_tokens=%d want %d", enabledReq.MaxTokens, defaultMaxTokens)
	}

	// 2. DeepSeek + 关闭思考：显式发送 {"thinking":{"type":"disabled"}}，不带 reasoning_effort。
	disabledJSON := marshalReq(t, domain.ModelStepConfig{BaseURL: deepseek, Model: "deepseek-flash"})
	if !strings.Contains(disabledJSON, `"thinking":{"type":"disabled"}`) {
		t.Fatalf("disabled request missing thinking disabled: %s", disabledJSON)
	}
	if strings.Contains(disabledJSON, "reasoning_effort") {
		t.Fatalf("disabled request must not include reasoning_effort: %s", disabledJSON)
	}
	if !strings.Contains(disabledJSON, `"max_tokens":8192`) {
		t.Fatalf("request missing max_tokens: %s", disabledJSON)
	}

	// 3. 非 DeepSeek 端点：不发 thinking 与 reasoning_effort，仅 max_tokens。
	nonDeepseek := marshalReq(t, domain.ModelStepConfig{
		BaseURL: "https://api.siliconflow.cn/v1", Model: "m", ThinkingEnabled: true, ReasoningEffort: "max",
	})
	if strings.Contains(nonDeepseek, "thinking") || strings.Contains(nonDeepseek, "reasoning_effort") {
		t.Fatalf("non-deepseek request must omit thinking params: %s", nonDeepseek)
	}
	if !strings.Contains(nonDeepseek, `"max_tokens":8192`) {
		t.Fatalf("non-deepseek request missing max_tokens: %s", nonDeepseek)
	}
}

func TestIsDeepSeekEndpoint(t *testing.T) {
	cases := []struct {
		baseURL string
		want    bool
	}{
		{"https://api.deepseek.com", true},
		{"https://api.deepseek.com/v1", true},
		{"http://api.deepseek.com:443/v1", true},
		{"https://api.siliconflow.cn/v1", false},
		{"http://127.0.0.1:8080/v1", false},
		{"", false},
	}
	for _, c := range cases {
		if got := isDeepSeekEndpoint(c.baseURL); got != c.want {
			t.Errorf("isDeepSeekEndpoint(%q)=%v want %v", c.baseURL, got, c.want)
		}
	}
}
