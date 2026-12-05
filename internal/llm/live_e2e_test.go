//go:build live

package llm

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/store"
)

const liveRetryAttempts = 6

// isTransientLLMError 判断免费供应商的限流与临时故障，只有这些错误值得退避重试。
func isTransientLLMError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "status 429") || strings.Contains(msg, "status 5") ||
		strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded")
}

func liveRetry[T any](t *testing.T, name string, fn func() (T, error)) (T, bool) {
	t.Helper()
	var zero T
	for attempt := 0; attempt < liveRetryAttempts; attempt++ {
		v, err := fn()
		if err == nil {
			return v, true
		}
		if !isTransientLLMError(err) {
			t.Errorf("%s 失败：%v", name, err)
			return zero, false
		}
		delay := time.Duration(10<<attempt) * time.Second
		if delay > time.Minute {
			delay = time.Minute
		}
		t.Logf("%s 第 %d 次遇到限流或临时故障：%v，等待 %s", name, attempt+1, err, delay)
		time.Sleep(delay)
	}
	t.Errorf("%s 重试次数耗尽", name)
	return zero, false
}

// TestLiveFreeModelGateway 用真实免费供应商跑通六个模型步骤与向量。
// 需要 ZHIPU_API_KEY 与 SILICONFLOW_API_KEY；按 docs/agents/dev-env.md 的「真实模型核对」加载。
func TestLiveFreeModelGateway(t *testing.T) {
	zhipu := os.Getenv("ZHIPU_API_KEY")
	silicon := os.Getenv("SILICONFLOW_API_KEY")
	if zhipu == "" || silicon == "" {
		t.Skip("缺少 ZHIPU_API_KEY 或 SILICONFLOW_API_KEY，按 docs/agents/dev-env.md 加载密钥文件")
	}

	chatBase := os.Getenv("CHAT_BASE")
	chatModel := os.Getenv("CHAT_MODEL")
	chatKey := zhipu
	if chatBase == "" {
		chatBase = "https://open.bigmodel.cn/api/paas/v4/"
		chatModel = "glm-4.7-flash"
	} else {
		chatKey = silicon
	}

	now := time.Now()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "live.db"), now)
	if err != nil {
		t.Fatalf("打开临时数据库：%v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	for _, step := range []domain.ModelStep{
		domain.ModelStepPrescreen, domain.ModelStepScore, domain.ModelStepWrite,
		domain.ModelStepEventGroup, domain.ModelStepEventReview, domain.ModelStepTranslate,
	} {
		if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
			Step: step, BaseURL: chatBase, Model: chatModel, APIKey: chatKey,
			Enabled: true, FreeModel: true, ThinkingEnabled: step == domain.ModelStepWrite,
		}, false, now); err != nil {
			t.Fatalf("配置 %s：%v", step, err)
		}
	}
	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
		Step: domain.ModelStepEmbedding, BaseURL: "https://api.siliconflow.cn/v1",
		Model: "BAAI/bge-m3", APIKey: silicon, Enabled: true, FreeModel: true,
	}, false, now); err != nil {
		t.Fatalf("配置向量：%v", err)
	}

	gw := NewGateway(&http.Client{Timeout: 180 * time.Second}, st, clock.RealClock{})
	mat := domain.Material{
		Title: "OpenAI 发布新一代推理模型", SourceName: "示例信源", SourceTier: domain.SourceTierOfficial,
		URL:  "https://example.com/a",
		Body: "OpenAI 今日宣布推出新一代推理模型，在数学推理与代码生成基准上明显提升。该模型已向开发者开放 API，定价保持不变，并支持更长的上下文窗口。",
	}
	interests := []domain.Interest{
		{ID: 1, Name: "人工智能", SelectionPrompt: "关注人工智能模型、技术与产品发布的进展"},
		{ID: 2, Name: "科技产业", SelectionPrompt: "关注科技公司的产品、定价与市场动态"},
	}
	in := BlindMaterialInput{InterestName: "人工智能", Title: mat.Title, Body: mat.Body}

	t.Run("预筛", func(t *testing.T) {
		decs, ok := liveRetry(t, "预筛", func() ([]PrescreenDecision, error) {
			return gw.Prescreen(ctx, mat, interests)
		})
		if !ok {
			return
		}
		if len(decs) != len(interests) {
			t.Errorf("预筛返回 %d 条结论，期望 %d", len(decs), len(interests))
		}
		for _, d := range decs {
			t.Logf("interest=%d verdict=%s reason=%s", d.InterestID, d.Verdict, d.Reason)
		}
	})

	t.Run("盲评打分", func(t *testing.T) {
		score, ok := liveRetry(t, "盲评打分", func() (ScoreDecision, error) {
			return gw.ScoreBlind(ctx, in, 1)
		})
		if !ok {
			return
		}
		if score.Score < 0 || score.Score > 100 || score.Reason == "" {
			t.Errorf("打分结果异常：%+v", score)
		}
		t.Logf("score=%d reason=%s", score.Score, score.Reason)
	})

	t.Run("中文写作", func(t *testing.T) {
		out, ok := liveRetry(t, "中文写作", func() (WriteOutput, error) {
			return gw.WriteChinese(ctx, in)
		})
		if !ok {
			return
		}
		if out.ZhTitle == "" || out.ZhSummary == "" || out.SelectionReason == "" {
			t.Errorf("写作输出缺字段：%+v", out)
		}
		t.Logf("title=%s summary=%s", out.ZhTitle, out.ZhSummary)
	})

	candidates := []domain.EventCandidate{{
		ID: 7, Title: "美联储维持利率不变", Summary: "美联储本次议息会议维持利率区间不变。",
		LastActivityAt: now.Add(-24 * time.Hour),
	}}
	var group EventGroupDecision
	groupOK := t.Run("事件归组", func(t *testing.T) {
		dec, ok := liveRetry(t, "事件归组", func() (EventGroupDecision, error) {
			return gw.GroupEvent(ctx, mat, candidates)
		})
		if !ok {
			return
		}
		group = dec
		t.Logf("relation=%s target=%d title=%s", dec.Relation, dec.TargetEventID, dec.EventTitle)
	})

	t.Run("事件复核", func(t *testing.T) {
		if !groupOK {
			t.Skip("事件归组未通过，跳过复核")
		}
		dec, ok := liveRetry(t, "事件复核", func() (EventGroupDecision, error) {
			return gw.ReviewEventGroup(ctx, mat, candidates, group)
		})
		if !ok {
			return
		}
		t.Logf("relation=%s target=%d title=%s", dec.Relation, dec.TargetEventID, dec.EventTitle)
	})

	t.Run("全文翻译", func(t *testing.T) {
		en := domain.Material{
			Title: "OpenAI unveils new reasoning model",
			Body:  "OpenAI today announced a new reasoning model with clear gains on math and coding benchmarks. The model is available through the API at unchanged pricing.",
		}
		type result struct {
			body  string
			model string
		}
		res, ok := liveRetry(t, "全文翻译", func() (result, error) {
			body, model, err := gw.TranslateFullText(ctx, en)
			return result{body: body, model: model}, err
		})
		if !ok {
			return
		}
		if res.body == "" || res.model != chatModel {
			t.Errorf("翻译结果异常：body=%q model=%q", res.body, res.model)
		}
		t.Logf("model=%s body=%s", res.model, res.body)
	})

	t.Run("向量", func(t *testing.T) {
		type result struct {
			vec   []float32
			model string
		}
		res, ok := liveRetry(t, "向量", func() (result, error) {
			vec, model, err := gw.Embed(ctx, "人工智能模型发布")
			return result{vec: vec, model: model}, err
		})
		if !ok {
			return
		}
		if len(res.vec) != 1024 || res.model != "BAAI/bge-m3" {
			t.Errorf("向量异常：dim=%d model=%s", len(res.vec), res.model)
		}
	})
}

// TestLiveGroqShortInput 只在设置 GROQ_API_KEY 时验证 Groq 的短输入降级路径。
func TestLiveGroqShortInput(t *testing.T) {
	key := os.Getenv("GROQ_API_KEY")
	if key == "" {
		t.Skip("缺少 GROQ_API_KEY")
	}
	now := time.Now()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "groq.db"), now)
	if err != nil {
		t.Fatalf("打开临时数据库：%v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
		Step: domain.ModelStepEventGroup, BaseURL: "https://api.groq.com/openai/v1",
		Model: "openai/gpt-oss-120b", APIKey: key, Enabled: true, FreeModel: true,
	}, false, now); err != nil {
		t.Fatalf("配置 Groq：%v", err)
	}
	gw := NewGateway(&http.Client{Timeout: 180 * time.Second}, st, clock.RealClock{})
	mat := domain.Material{Title: "芯片厂商发布新架构", Body: "某芯片厂商今日发布新一代架构，面向数据中心推理。"}
	dec, ok := liveRetry(t, "Groq 短输入", func() (EventGroupDecision, error) {
		return gw.GroupEvent(ctx, mat, nil)
	})
	if !ok {
		return
	}
	t.Logf("relation=%s title=%s", dec.Relation, dec.EventTitle)
}
