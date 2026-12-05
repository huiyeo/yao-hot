package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/store"
)

func marshalChatConfig(t *testing.T, cfg domain.ModelStepConfig) string {
	t.Helper()
	raw, err := json.Marshal(buildChatRequest(cfg, []chatMessage{{Role: "user", Content: "hi"}}, 0))
	if err != nil {
		t.Fatalf("marshal chat request: %v", err)
	}
	return string(raw)
}

// 智谱端点省略 response_format 并按思考开关发送 thinking；Groq 端点用 max_completion_tokens；
// 其它 OpenAI 兼容端点保持 response_format 与 max_tokens。
func TestBuildChatRequestFreeProviders(t *testing.T) {
	const zhipu = "https://open.bigmodel.cn/api/paas/v4/"
	const groq = "https://api.groq.com/openai/v1"

	// 智谱关闭思考：省略 response_format，发送 thinking disabled 与 max_tokens。
	zhipuDisabled := marshalChatConfig(t, domain.ModelStepConfig{BaseURL: zhipu, Model: "glm-4.7-flash"})
	if strings.Contains(zhipuDisabled, "response_format") {
		t.Fatalf("智谱请求不应包含 response_format: %s", zhipuDisabled)
	}
	if !strings.Contains(zhipuDisabled, `"thinking":{"type":"disabled"}`) {
		t.Fatalf("智谱关闭思考时缺少 thinking disabled: %s", zhipuDisabled)
	}
	if !strings.Contains(zhipuDisabled, `"max_tokens":8192`) {
		t.Fatalf("智谱请求缺少 max_tokens: %s", zhipuDisabled)
	}

	// 智谱开启思考（中文写作）：不发 thinking、response_format 与 reasoning_effort，保留 max_tokens。
	zhipuEnabled := marshalChatConfig(t, domain.ModelStepConfig{BaseURL: zhipu, Model: "glm-4.7-flash", ThinkingEnabled: true, ReasoningEffort: "max"})
	if strings.Contains(zhipuEnabled, "thinking") || strings.Contains(zhipuEnabled, "response_format") || strings.Contains(zhipuEnabled, "reasoning_effort") {
		t.Fatalf("智谱开启思考时不应发送 thinking、response_format 或 reasoning_effort: %s", zhipuEnabled)
	}
	if !strings.Contains(zhipuEnabled, `"max_tokens":8192`) {
		t.Fatalf("智谱请求缺少 max_tokens: %s", zhipuEnabled)
	}

	// Groq：用 max_completion_tokens=3000，不发 max_tokens，保留 json_object。
	groqJSON := marshalChatConfig(t, domain.ModelStepConfig{BaseURL: groq, Model: "openai/gpt-oss-120b"})
	if strings.Contains(groqJSON, `"max_tokens":`) {
		t.Fatalf("Groq 请求不应包含 max_tokens: %s", groqJSON)
	}
	if !strings.Contains(groqJSON, `"max_completion_tokens":3000`) {
		t.Fatalf("Groq 请求缺少 max_completion_tokens=3000: %s", groqJSON)
	}
	if !strings.Contains(groqJSON, `"response_format":{"type":"json_object"}`) {
		t.Fatalf("Groq 请求缺少 response_format: %s", groqJSON)
	}

	// 其它兼容供应商保持现状：response_format 与 max_tokens，不发 thinking。
	other := marshalChatConfig(t, domain.ModelStepConfig{BaseURL: "https://api.siliconflow.cn/v1", Model: "m"})
	if !strings.Contains(other, `"response_format":{"type":"json_object"}`) || !strings.Contains(other, `"max_tokens":8192`) {
		t.Fatalf("其它供应商请求应保留 response_format 与 max_tokens: %s", other)
	}
	if strings.Contains(other, "thinking") {
		t.Fatalf("其它供应商请求不应包含 thinking: %s", other)
	}
}

// newBudgetTestGateway 建一个可触发熔断的评分网关，并把预算上限压到 0.01 元后再记一笔 1 元花费。
func newBudgetTestGateway(t *testing.T, freeModel bool, handler http.HandlerFunc) (*Gateway, *store.Store, *atomic.Int32) {
	t.Helper()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation)
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "gw.db"), now)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)

	cfg := domain.ModelStepConfig{
		Step:      domain.ModelStepScore,
		BaseURL:   srv.URL + "/v1",
		Model:     "mock-score",
		APIKey:    "sk-test",
		Enabled:   true,
		FreeModel: freeModel,
	}
	if !freeModel {
		cfg.PeakPrice = domain.ModelPriceCNY{CacheMissInputPer1M: 2, OutputPer1M: 8}
	}
	if _, err := st.UpsertModelConfig(ctx, cfg, false, now); err != nil {
		t.Fatalf("configure score model: %v", err)
	}

	if _, err := st.UpdateMonthlyBudgetLimit(ctx, 0.01, now); err != nil {
		t.Fatalf("set budget limit: %v", err)
	}
	if _, err := st.RecordModelUsage(ctx, domain.ModelUsageLog{Step: domain.ModelStepScore, Model: "seed", CostCNY: 1}, now); err != nil {
		t.Fatalf("seed usage: %v", err)
	}
	status, err := st.GetBudgetStatus(ctx, now)
	if err != nil {
		t.Fatalf("get budget status: %v", err)
	}
	if !status.Tripped {
		t.Fatalf("precondition failed: budget should be tripped")
	}

	return NewGateway(srv.Client(), st, clock.RealClock{}), st, &calls
}

func TestFreeModelSkipsBudgetBreaker(t *testing.T) {
	gw, _, calls := newBudgetTestGateway(t, true, func(w http.ResponseWriter, r *http.Request) {
		writeChatContent(t, w, `{"score": 88, "reason": "质量高"}`)
	})

	dec, err := gw.ScoreBlind(context.Background(), BlindMaterialInput{
		MaterialID: 0, InterestID: 0, InterestName: "AI", Title: "t", Body: "b",
	}, 1)
	if err != nil {
		t.Fatalf("免费模型应跳过熔断，实际返回错误: %v", err)
	}
	if dec.Score != 88 {
		t.Fatalf("score=%d want 88", dec.Score)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 upstream call, got %d", calls.Load())
	}
}

func TestPaidModelStillBlockedWhenBudgetTripped(t *testing.T) {
	gw, _, calls := newBudgetTestGateway(t, false, func(w http.ResponseWriter, r *http.Request) {
		writeChatContent(t, w, `{"score": 88, "reason": "质量高"}`)
	})

	_, err := gw.ScoreBlind(context.Background(), BlindMaterialInput{
		MaterialID: 0, InterestID: 0, InterestName: "AI", Title: "t", Body: "b",
	}, 1)
	if !errors.Is(err, ErrBudgetTripped) {
		t.Fatalf("付费模型在熔断时应返回 ErrBudgetTripped，实际 %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("付费模型熔断时不应调用上游，实际调用 %d 次", calls.Load())
	}
}
func TestEndpointDetection(t *testing.T) {
	cases := []struct {
		name    string
		baseURL string
		zhipu   bool
		groq    bool
	}{
		{"智谱带路径", "https://open.bigmodel.cn/api/paas/v4/", true, false},
		{"智谱无路径", "https://open.bigmodel.cn", true, false},
		{"Groq", "https://api.groq.com/openai/v1", false, true},
		{"硅基流动", "https://api.siliconflow.cn/v1", false, false},
		{"空字符串", "", false, false},
	}
	for _, c := range cases {
		if got := isZhipuEndpoint(c.baseURL); got != c.zhipu {
			t.Errorf("isZhipuEndpoint(%q)=%v want %v", c.baseURL, got, c.zhipu)
		}
		if got := isGroqEndpoint(c.baseURL); got != c.groq {
			t.Errorf("isGroqEndpoint(%q)=%v want %v", c.baseURL, got, c.groq)
		}
	}
}
