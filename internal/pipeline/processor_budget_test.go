package pipeline

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/llm"
	"github.com/huiyeo/yao-hot/internal/store"
)

func writeMockChat(t *testing.T, w http.ResponseWriter, content string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	body := map[string]any{
		"choices": []map[string]any{{"message": map[string]any{"content": content}}},
		"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		t.Fatalf("encode chat response: %v", err)
	}
}

// 预算熔断后，标记 FreeModel 的预筛、盲评、写作步骤仍应完成；编排层不能因为熔断直接返回。
func TestProcessPendingRunsFreeStepsWhileBudgetTripped(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, clock.ShanghaiLocation)
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "pipeline.db"), now)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Errorf("unmarshal request: %v", err)
			return
		}
		sys := ""
		if len(req.Messages) > 0 {
			sys = req.Messages[0].Content
		}
		switch {
		case strings.Contains(sys, "预筛评估器"):
			writeMockChat(t, w, `{"results":[{"interest_id":1,"verdict":"PASS","reason":"与关注领域相关"}]}`)
		case strings.Contains(sys, "盲评打分器"):
			writeMockChat(t, w, `{"score":90,"reason":"信息价值高"}`)
		case strings.Contains(sys, "中文编辑"):
			writeMockChat(t, w, `{"zh_title":"新模型发布","zh_summary":"发布摘要","selection_reason":"入选理由"}`)
		default:
			t.Errorf("未知提示词：%s", sys)
		}
	}))
	t.Cleanup(srv.Close)

	interest, err := st.CreateInterest(ctx, domain.Interest{
		Name: "人工智能", Slug: "ai", SelectionMode: domain.SelectionModePerItem,
		SelectionPrompt: "关注人工智能模型发布", ThresholdTier1: 50, ThresholdTier2: 50, ThresholdTier3: 50,
		Enabled: true,
	}, now)
	if err != nil {
		t.Fatalf("create interest: %v", err)
	}
	source, err := st.CreateSource(ctx, domain.Source{
		Name: "示例信源", Kind: domain.SourceKindRSS, URL: "https://example.com/feed",
		Tier: domain.SourceTierOfficial, Enabled: true, InterestIDs: []int64{interest.ID},
	}, now)
	if err != nil {
		t.Fatalf("create source: %v", err)
	}
	if _, inserted, err := st.InsertMaterialIfNew(ctx, domain.Material{
		SourceID: source.ID, Title: "OpenAI 发布新模型", URL: "https://example.com/a",
		Body: "OpenAI 今日发布新一代推理模型。", PublishedAt: now, CollectedAt: now,
	}); err != nil || !inserted {
		t.Fatalf("insert material: inserted=%v err=%v", inserted, err)
	}

	for _, step := range []domain.ModelStep{domain.ModelStepPrescreen, domain.ModelStepScore, domain.ModelStepWrite} {
		if _, err := st.UpsertModelConfig(ctx, domain.ModelStepConfig{
			Step: step, BaseURL: srv.URL + "/v1", Model: "mock", APIKey: "sk-mock",
			Enabled: true, FreeModel: true,
		}, false, now); err != nil {
			t.Fatalf("configure %s: %v", step, err)
		}
	}

	if _, err := st.UpdateMonthlyBudgetLimit(ctx, 0.01, now); err != nil {
		t.Fatalf("set budget limit: %v", err)
	}
	if _, err := st.RecordModelUsage(ctx, domain.ModelUsageLog{Step: domain.ModelStepScore, Model: "seed", CostCNY: 1}, now); err != nil {
		t.Fatalf("seed usage: %v", err)
	}
	status, err := st.GetBudgetStatus(ctx, now)
	if err != nil || !status.Tripped {
		t.Fatalf("precondition: budget should be tripped, status=%+v err=%v", status, err)
	}

	proc := NewProcessor(st, llm.NewGateway(srv.Client(), st, clock.NewFake(now)), clock.NewFake(now))
	summary, err := proc.ProcessPending(ctx)
	if err != nil {
		t.Fatalf("process pending: %v", err)
	}
	if summary.ProcessedMaterials != 1 || summary.Prescreened != 1 || summary.Scored != 1 || summary.Selected != 1 {
		t.Fatalf("免费步骤未被完整执行：%+v", summary)
	}
	if !summary.BudgetTripped {
		t.Fatalf("熔断状态应继续上报：%+v", summary)
	}
	if calls.Load() != 4 {
		t.Fatalf("期望预筛 1 次、盲评 2 次、写作 1 次共 4 次调用，实际 %d", calls.Load())
	}
}
