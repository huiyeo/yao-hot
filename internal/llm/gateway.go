package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/store"
)

const (
	maxLLMResponseBytes int64 = 2 << 20 // 2 MiB safety cap per ADR-0003
	maxRetries                = 2
	retryBaseDelay            = 50 * time.Millisecond
)

var (
	// ErrBudgetTripped indicates the monthly USD hard limit has been reached (预算熔断).
	ErrBudgetTripped = errors.New("monthly budget circuit breaker tripped")
	// ErrModelNotConfigured indicates the requested model step lacks a base URL or model name.
	ErrModelNotConfigured = errors.New("model step is not configured")
	// ErrInvalidModelOutput indicates the model returned malformed JSON or violated output bounds.
	ErrInvalidModelOutput = errors.New("invalid model output")
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionRequest struct {
	Model               string            `json:"model"`
	Messages            []chatMessage     `json:"messages"`
	Temperature         float64           `json:"temperature"`
	ResponseFormat      map[string]string `json:"response_format,omitempty"`
	MaxTokens           int               `json:"max_tokens,omitempty"`
	MaxCompletionTokens int               `json:"max_completion_tokens,omitempty"`
	Thinking            *chatThinking     `json:"thinking,omitempty"`
	ReasoningEffort     string            `json:"reasoning_effort,omitempty"`
}

// chatThinking 是思考模式开关，关闭时序列化为 {"type":"disabled"}。
type chatThinking struct {
	Type string `json:"type"`
}

const defaultMaxTokens = 8192

// groqMaxCompletionTokens 是 Groq 端点使用的生成上限。Groq 已弃用 max_tokens，且免费档 TPM 只有 8000，
// 输出预算必须显著小于该值。
const groqMaxCompletionTokens = 3000

// isDeepSeekEndpoint 判断 base URL 是否指向 DeepSeek 官方端点，只有它接受 thinking / reasoning_effort。
// endpointHost 提取 base URL 的小写主机名；无法解析时返回空字符串。
func endpointHost(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func isDeepSeekEndpoint(baseURL string) bool {
	host := endpointHost(baseURL)
	return host == "api.deepseek.com" || strings.HasSuffix(host, ".deepseek.com")
}

// isZhipuEndpoint 判断 base URL 是否指向智谱开放平台。智谱对话接口的 response_format 只对 GLM-5.3
// 及以上系列声明支持，GLM-4.7 系列默认开启思考，因此这里需要按端点区别处理。
func isZhipuEndpoint(baseURL string) bool {
	return endpointHost(baseURL) == "open.bigmodel.cn"
}

// isGroqEndpoint 判断 base URL 是否指向 Groq。Groq 已弃用 max_tokens，改用 max_completion_tokens。
func isGroqEndpoint(baseURL string) bool {
	return endpointHost(baseURL) == "api.groq.com"
}

// buildChatRequest 按步骤配置构造请求体。不同供应商对字段的支持不一致：
//   - Groq：用 max_completion_tokens，不发 max_tokens；
//   - 智谱：省略 response_format，按 ThinkingEnabled 决定是否发送 thinking；
//   - DeepSeek：thinking / reasoning_effort 只在 DeepSeek 官方端点发送；
//   - 其它兼容端点保持 response_format 与 max_tokens，不发 thinking。
func buildChatRequest(cfg domain.ModelStepConfig, messages []chatMessage, temperature float64) chatCompletionRequest {
	req := chatCompletionRequest{
		Model:          cfg.Model,
		Messages:       messages,
		Temperature:    temperature,
		ResponseFormat: map[string]string{"type": "json_object"},
		MaxTokens:      defaultMaxTokens,
	}
	switch {
	case isGroqEndpoint(cfg.BaseURL):
		req.MaxTokens = 0
		req.MaxCompletionTokens = groqMaxCompletionTokens
		return req
	case isZhipuEndpoint(cfg.BaseURL):
		req.ResponseFormat = nil
		if !cfg.ThinkingEnabled {
			req.Thinking = &chatThinking{Type: "disabled"}
		}
		return req
	}
	if !isDeepSeekEndpoint(cfg.BaseURL) {
		return req
	}
	if cfg.ThinkingEnabled {
		req.ReasoningEffort = strings.TrimSpace(cfg.ReasoningEffort)
	} else {
		req.Thinking = &chatThinking{Type: "disabled"}
	}
	return req
}

type chatCompletionResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage chatUsage `json:"usage"`
}

// chatUsagePromptTokensDetails 是硅基流动响应中的 prompt_tokens_details 结构，缓存命中数在 cached_tokens。
type chatUsagePromptTokensDetails struct {
	CachedTokens *int64 `json:"cached_tokens"`
}

// chatUsage 兼容 DeepSeek 的 prompt_cache_hit_tokens / prompt_cache_miss_tokens
// 与硅基流动的 prompt_tokens_details.cached_tokens。指针字段用于区分「字段缺失」与「值为 0」。
type chatUsage struct {
	PromptTokens          int64                         `json:"prompt_tokens"`
	CompletionTokens      int64                         `json:"completion_tokens"`
	PromptCacheHitTokens  *int64                        `json:"prompt_cache_hit_tokens"`
	PromptCacheMissTokens *int64                        `json:"prompt_cache_miss_tokens"`
	PromptTokensDetails   *chatUsagePromptTokensDetails `json:"prompt_tokens_details"`
}

// resolveCacheTokenCounts 解析缓存命中与未命中的输入 token 数。返回 ok=false 表示响应缺少缓存字段，
// 调用方按全部未命中计费。命中、未命中字段只给出一个时，用 prompt_tokens 补出另一个。
func resolveCacheTokenCounts(u chatUsage) (hit, miss int64, ok bool) {
	if u.PromptCacheHitTokens != nil || u.PromptCacheMissTokens != nil {
		switch {
		case u.PromptCacheHitTokens != nil && u.PromptCacheMissTokens != nil:
			hit, miss = *u.PromptCacheHitTokens, *u.PromptCacheMissTokens
		case u.PromptCacheHitTokens != nil:
			hit = *u.PromptCacheHitTokens
			miss = u.PromptTokens - hit
		default:
			miss = *u.PromptCacheMissTokens
			hit = u.PromptTokens - miss
		}
		if hit < 0 {
			hit = 0
		}
		if miss < 0 {
			miss = 0
		}
		return hit, miss, true
	}
	if u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens != nil {
		hit = *u.PromptTokensDetails.CachedTokens
		miss = u.PromptTokens - hit
		if hit < 0 {
			hit = 0
		}
		if miss < 0 {
			miss = 0
		}
		return hit, miss, true
	}
	return 0, u.PromptTokens, false
}

// PrescreenDecision represents a single validated 预筛 verdict for one 关注领域.
type PrescreenDecision struct {
	InterestID int64
	Verdict    domain.PrescreenVerdict
	Reason     string
}

// ScoreDecision represents one independent blind-scoring result (0-100).
type ScoreDecision struct {
	Score  int
	Reason string
}

// WriteOutput represents the generated Chinese title, answer-first summary, and selection reason.
type WriteOutput struct {
	ZhTitle         string
	ZhSummary       string
	SelectionReason string
}

// EventGroupDecision represents a validated event grouping or review verdict.
type EventGroupDecision struct {
	Relation      domain.EventRelation
	TargetEventID int64
	EventTitle    string
	EventSummary  string
	Reason        string
}

// EventMemberReviewDecision represents a validated batch membership review result for a 热度驱动 事件.
type EventMemberReviewDecision struct {
	EventTitle         string
	EventSummary       string
	KeepMaterialIDs    []int64
	RemoveMaterialIDs  []int64
	RoundupMaterialIDs []int64
	Reason             string
}

// Gateway encapsulates OpenAI-compatible model invocations, token billing,
// monthly budget circuit-breaker enforcement, and structured JSON validation.
type Gateway struct {
	httpClient *http.Client
	store      *store.Store
	clk        clock.Clock
	budgetMu   sync.Mutex
}

// NewGateway creates a Gateway bound to the shared external HTTP client and Clock seams.
func NewGateway(httpClient *http.Client, st *store.Store, clk clock.Clock) *Gateway {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if clk == nil {
		clk = clock.RealClock{}
	}
	return &Gateway{
		httpClient: httpClient,
		store:      st,
		clk:        clk,
	}
}

// Prescreen evaluates a 资料 against all provided per_item 关注领域 in one model call.
func (g *Gateway) Prescreen(ctx context.Context, mat domain.Material, interests []domain.Interest) ([]PrescreenDecision, error) {
	if len(interests) == 0 {
		return nil, nil
	}

	allowed := make(map[int64]struct{}, len(interests))
	for _, it := range interests {
		allowed[it.ID] = struct{}{}
	}

	msgs := buildPrescreenMessages(mat.Title, mat.Body, interests)
	raw, err := g.invokePaidChat(ctx, domain.ModelStepPrescreen, &mat.ID, nil, 1, 0.0, msgs)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Results []struct {
			InterestID int64  `json:"interest_id"`
			Verdict    string `json:"verdict"`
			Reason     string `json:"reason"`
		} `json:"results"`
	}
	if err := unmarshalModelJSON(raw, &parsed); err != nil {
		return nil, fmt.Errorf("%w: prescreen json: %v", ErrInvalidModelOutput, err)
	}

	byID := make(map[int64]PrescreenDecision, len(interests))
	for _, r := range parsed.Results {
		if _, ok := allowed[r.InterestID]; !ok {
			continue // Ignore injected/unknown interest IDs.
		}
		v := domain.PrescreenVerdict(strings.ToUpper(strings.TrimSpace(r.Verdict)))
		if !v.Valid() {
			v = domain.PrescreenUnknown
		}
		byID[r.InterestID] = PrescreenDecision{
			InterestID: r.InterestID,
			Verdict:    v,
			Reason:     strings.TrimSpace(r.Reason),
		}
	}

	out := make([]PrescreenDecision, 0, len(interests))
	for _, it := range interests {
		if dec, ok := byID[it.ID]; ok {
			out = append(out, dec)
		} else {
			out = append(out, PrescreenDecision{
				InterestID: it.ID,
				Verdict:    domain.PrescreenUnknown,
				Reason:     "预筛未返回明确结论",
			})
		}
	}
	return out, nil
}

// ScoreBlind executes one independent blind-scoring call for a (资料, 关注领域) pair.
// BlindMaterialInput strictly excludes source name, source tier, thresholds, and URL.
func (g *Gateway) ScoreBlind(ctx context.Context, in BlindMaterialInput, attempt int) (ScoreDecision, error) {
	dec, err := g.scoreBlindOnce(ctx, in, attempt, buildBlindScoreMessages(in))
	if err == nil {
		return dec, nil
	}
	if errors.Is(err, ErrInvalidModelOutput) {
		// 结构修复仍失败后，用更严格的提示词重试一次；仍失败才把错误上抛给处理器标记失败。
		return g.scoreBlindOnce(ctx, in, attempt, buildBlindScoreStrictMessages(in))
	}
	return ScoreDecision{}, err
}

func (g *Gateway) scoreBlindOnce(ctx context.Context, in BlindMaterialInput, attempt int, msgs []chatMessage) (ScoreDecision, error) {
	raw, err := g.invokePaidChat(ctx, domain.ModelStepScore, &in.MaterialID, &in.InterestID, attempt, 0.2, msgs)
	if err != nil {
		return ScoreDecision{}, err
	}
	var parsed struct {
		Score  *int   `json:"score"`
		Reason string `json:"reason"`
	}
	if err := unmarshalModelJSON(raw, &parsed); err != nil {
		return ScoreDecision{}, fmt.Errorf("%w: score json: %v (raw: %s)", ErrInvalidModelOutput, err, rawExcerpt(raw))
	}
	if parsed.Score == nil || *parsed.Score < 0 || *parsed.Score > 100 {
		return ScoreDecision{}, fmt.Errorf("%w: score out of [0,100] (raw: %s)", ErrInvalidModelOutput, rawExcerpt(raw))
	}
	return ScoreDecision{
		Score:  *parsed.Score,
		Reason: strings.TrimSpace(parsed.Reason),
	}, nil
}

// WriteChinese generates the self-contained Chinese title, answer-first summary, and selection reason.
func (g *Gateway) WriteChinese(ctx context.Context, in BlindMaterialInput) (WriteOutput, error) {
	msgs := buildChineseWriteMessages(in)
	raw, err := g.invokePaidChat(ctx, domain.ModelStepWrite, &in.MaterialID, &in.InterestID, 1, 0.2, msgs)
	if err != nil {
		return WriteOutput{}, err
	}

	var parsed struct {
		ZhTitle         string `json:"zh_title"`
		ZhSummary       string `json:"zh_summary"`
		SelectionReason string `json:"selection_reason"`
	}
	if err := unmarshalModelJSON(raw, &parsed); err != nil {
		return WriteOutput{}, fmt.Errorf("%w: write json: %v (raw: %s)", ErrInvalidModelOutput, err, rawExcerpt(raw))
	}
	out := WriteOutput{
		ZhTitle:         strings.TrimSpace(parsed.ZhTitle),
		ZhSummary:       strings.TrimSpace(parsed.ZhSummary),
		SelectionReason: strings.TrimSpace(parsed.SelectionReason),
	}
	if out.ZhTitle == "" || out.ZhSummary == "" || out.SelectionReason == "" {
		return WriteOutput{}, fmt.Errorf("%w: write output missing required fields", ErrInvalidModelOutput)
	}
	return out, nil
}

// TranslateFullText translates a 资料's full text into Simplified Chinese using the configured translate model.
// It goes through invokePaidChat so monthly budget circuit-breaker enforcement and usage logging apply automatically.
func (g *Gateway) TranslateFullText(ctx context.Context, mat domain.Material) (string, string, error) {
	cfg, err := g.store.GetModelConfig(ctx, domain.ModelStepTranslate)
	if err != nil {
		return "", "", err
	}
	msgs := buildTranslateFullTextMessages(mat.Title, mat.Body)
	raw, err := g.invokePaidChat(ctx, domain.ModelStepTranslate, &mat.ID, nil, 1, 0.1, msgs)
	if err != nil {
		return "", "", err
	}
	var parsed struct {
		TranslatedBody string `json:"translated_body"`
	}
	if err := unmarshalModelJSON(raw, &parsed); err != nil {
		return "", "", fmt.Errorf("%w: translate json: %v", ErrInvalidModelOutput, err)
	}
	body := strings.TrimSpace(parsed.TranslatedBody)
	if body == "" {
		return "", "", fmt.Errorf("%w: translate output missing translated_body", ErrInvalidModelOutput)
	}
	return body, cfg.Model, nil
}

type embeddingRequest struct {
	Model string `json:"model"`
	Input string `json:"input"`
}

type embeddingResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

// Embed calls the configured free OpenAI-compatible /embeddings endpoint (default SiliconFlow BAAI/bge-m3).
// Embeddings are free and intentionally bypass the paid monthly budget circuit breaker.
func (g *Gateway) Embed(ctx context.Context, text string) ([]float32, string, error) {
	cfg, err := g.store.GetModelConfig(ctx, domain.ModelStepEmbedding)
	if err != nil {
		return nil, "", err
	}
	if !cfg.Ready() {
		return nil, "", fmt.Errorf("%w: %s", ErrModelNotConfigured, domain.ModelStepEmbedding)
	}

	input := sanitizeUntrustedText(text, 2000)
	if input == "" {
		return nil, "", errors.New("empty embedding input")
	}

	endpoint := buildEmbeddingsEndpoint(cfg.BaseURL)
	var reqBuf bytes.Buffer
	enc := json.NewEncoder(&reqBuf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(embeddingRequest{Model: cfg.Model, Input: input}); err != nil {
		return nil, "", fmt.Errorf("marshal embedding request: %w", err)
	}
	reqBody := bytes.TrimSpace(reqBuf.Bytes())

	raw, err := g.doPostWithRetry(ctx, endpoint, cfg.APIKey, reqBody)
	if err != nil {
		return nil, "", err
	}
	var parsed embeddingResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, "", fmt.Errorf("%w: decode embedding response: %v", ErrInvalidModelOutput, err)
	}
	if len(parsed.Data) == 0 || len(parsed.Data[0].Embedding) == 0 {
		return nil, "", fmt.Errorf("%w: empty embedding vector", ErrInvalidModelOutput)
	}
	return parsed.Data[0].Embedding, cfg.Model, nil
}

// GroupEvent invokes the paid event_group model to classify a 资料 against 14-day candidate 事件.
func (g *Gateway) GroupEvent(ctx context.Context, mat domain.Material, candidates []domain.EventCandidate) (EventGroupDecision, error) {
	msgs := buildEventGroupMessages(mat, candidates)
	raw, err := g.invokePaidChat(ctx, domain.ModelStepEventGroup, &mat.ID, nil, 1, 0.0, msgs)
	if err != nil {
		return EventGroupDecision{}, err
	}
	return parseEventGroupDecision(raw, candidates)
}

// ReviewEventGroup invokes the optional paid event_review model to independently verify an event_group proposal.
func (g *Gateway) ReviewEventGroup(ctx context.Context, mat domain.Material, candidates []domain.EventCandidate, proposal EventGroupDecision) (EventGroupDecision, error) {
	msgs := buildEventReviewMessages(mat, candidates, proposal)
	raw, err := g.invokePaidChat(ctx, domain.ModelStepEventReview, &mat.ID, nil, 1, 0.0, msgs)
	if err != nil {
		return EventGroupDecision{}, err
	}
	dec, err := parseEventGroupDecision(raw, candidates)
	if err != nil {
		return EventGroupDecision{}, err
	}
	if dec.EventTitle == "" {
		dec.EventTitle = proposal.EventTitle
	}
	if dec.EventSummary == "" {
		dec.EventSummary = proposal.EventSummary
	}
	return dec, nil
}

// ReviewHeatEventMembers invokes the paid event_group model to verify member cohesion of a
// 热度驱动 candidate 事件 after it reaches the 48-hour independent 信源 threshold, filtering
// out mis-merged unrelated materials and multi-event roundups before qualification & scoring.
func (g *Gateway) ReviewHeatEventMembers(
	ctx context.Context,
	anchorMaterialID, interestID int64,
	eventTitle, eventSummary string,
	members []EventMemberPromptEntry,
) (EventMemberReviewDecision, error) {
	if len(members) == 0 {
		return EventMemberReviewDecision{}, nil
	}
	msgs := buildHeatEventMemberReviewMessages(eventTitle, eventSummary, members)
	var matPtr, intPtr *int64
	if anchorMaterialID > 0 {
		matPtr = &anchorMaterialID
	}
	if interestID > 0 {
		intPtr = &interestID
	}
	raw, err := g.invokePaidChat(ctx, domain.ModelStepEventGroup, matPtr, intPtr, 1, 0.0, msgs)
	if err != nil {
		return EventMemberReviewDecision{}, err
	}
	return parseEventMemberReviewDecision(raw, members)
}

func parseEventMemberReviewDecision(raw string, members []EventMemberPromptEntry) (EventMemberReviewDecision, error) {
	var parsed struct {
		EventTitle         string  `json:"event_title"`
		EventSummary       string  `json:"event_summary"`
		KeepMaterialIDs    []int64 `json:"keep_material_ids"`
		RemoveMaterialIDs  []int64 `json:"remove_material_ids"`
		RoundupMaterialIDs []int64 `json:"roundup_material_ids"`
		Reason             string  `json:"reason"`
	}
	if err := unmarshalModelJSON(raw, &parsed); err != nil {
		return EventMemberReviewDecision{}, fmt.Errorf("%w: member review json: %v", ErrInvalidModelOutput, err)
	}

	allowed := make(map[int64]struct{}, len(members))
	for _, m := range members {
		allowed[m.MaterialID] = struct{}{}
	}

	roundupSet := make(map[int64]struct{})
	removeSet := make(map[int64]struct{})

	for _, id := range parsed.RoundupMaterialIDs {
		if _, ok := allowed[id]; ok {
			roundupSet[id] = struct{}{}
		}
	}
	for _, id := range parsed.RemoveMaterialIDs {
		if _, ok := allowed[id]; ok {
			if _, isRoundup := roundupSet[id]; !isRoundup {
				removeSet[id] = struct{}{}
			}
		}
	}

	// Preserve deterministic member order; any member not explicitly removed or marked roundup stays kept.
	var keep, remove, roundup []int64
	for _, m := range members {
		id := m.MaterialID
		if _, ok := roundupSet[id]; ok {
			roundup = append(roundup, id)
		} else if _, ok := removeSet[id]; ok {
			remove = append(remove, id)
		} else {
			keep = append(keep, id)
		}
	}
	// Never allow an event to become completely empty: retain the first member as anchor if all were removed.
	if len(keep) == 0 && len(members) > 0 {
		anchor := members[0].MaterialID
		keep = []int64{anchor}
		remove = filterOutID(remove, anchor)
		roundup = filterOutID(roundup, anchor)
	}

	return EventMemberReviewDecision{
		EventTitle:         strings.TrimSpace(parsed.EventTitle),
		EventSummary:       strings.TrimSpace(parsed.EventSummary),
		KeepMaterialIDs:    keep,
		RemoveMaterialIDs:  remove,
		RoundupMaterialIDs: roundup,
		Reason:             strings.TrimSpace(parsed.Reason),
	}, nil
}

func filterOutID(ids []int64, target int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id != target {
			out = append(out, id)
		}
	}
	return out
}

func parseEventGroupDecision(raw string, candidates []domain.EventCandidate) (EventGroupDecision, error) {
	var parsed struct {
		Relation      string `json:"relation"`
		TargetEventID int64  `json:"target_event_id"`
		EventTitle    string `json:"event_title"`
		EventSummary  string `json:"event_summary"`
		Reason        string `json:"reason"`
	}
	if err := unmarshalModelJSON(raw, &parsed); err != nil {
		return EventGroupDecision{}, fmt.Errorf("%w: event group json: %v", ErrInvalidModelOutput, err)
	}
	rel := domain.EventRelation(strings.ToUpper(strings.TrimSpace(parsed.Relation)))
	if !rel.ValidModelVerdict() {
		return EventGroupDecision{}, fmt.Errorf("%w: invalid event relation %q", ErrInvalidModelOutput, parsed.Relation)
	}

	allowed := make(map[int64]struct{}, len(candidates))
	for _, c := range candidates {
		allowed[c.ID] = struct{}{}
	}

	targetID := parsed.TargetEventID
	switch rel {
	case domain.EventRelationSameOccurrence, domain.EventRelationSameStory:
		if _, ok := allowed[targetID]; !ok {
			// Guard against prompt-injected or hallucinated event IDs outside the recalled 14-day candidate set.
			rel = domain.EventRelationUnrelated
			targetID = 0
		}
	default:
		targetID = 0
	}

	return EventGroupDecision{
		Relation:      rel,
		TargetEventID: targetID,
		EventTitle:    strings.TrimSpace(parsed.EventTitle),
		EventSummary:  strings.TrimSpace(parsed.EventSummary),
		Reason:        strings.TrimSpace(parsed.Reason),
	}, nil
}

func (g *Gateway) invokePaidChat(
	ctx context.Context,
	step domain.ModelStep,
	materialID, interestID *int64,
	attempt int,
	temperature float64,
	messages []chatMessage,
) (string, error) {
	g.budgetMu.Lock()
	defer g.budgetMu.Unlock()

	cfg, err := g.store.GetModelConfig(ctx, step)
	if err != nil {
		return "", err
	}
	if !cfg.Ready() {
		return "", fmt.Errorf("%w: %s", ErrModelNotConfigured, step)
	}

	now := g.clk.Now()
	budget, err := g.store.GetBudgetStatus(ctx, now)
	if err != nil {
		return "", err
	}
	if budget.Tripped && !cfg.FreeModel {
		return "", ErrBudgetTripped
	}

	endpoint := buildCompletionsEndpoint(cfg.BaseURL)
	reqPayload := buildChatRequest(cfg, messages, temperature)
	var reqBuf bytes.Buffer
	enc := json.NewEncoder(&reqBuf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(reqPayload); err != nil {
		return "", fmt.Errorf("marshal chat request: %w", err)
	}
	reqBody := bytes.TrimSpace(reqBuf.Bytes())

	chatResp, err := g.doChatWithRetry(ctx, endpoint, cfg.APIKey, reqBody)
	if err != nil {
		return "", err
	}

	inTok := chatResp.Usage.PromptTokens
	outTok := chatResp.Usage.CompletionTokens
	hitTok, missTok, cacheOK := resolveCacheTokenCounts(chatResp.Usage)
	if !cacheOK {
		log.Printf("llm: %s 响应缺少缓存命中 token 字段，按全部未命中计费 (model=%s)", step, cfg.Model)
	}
	costCNY := cfg.CalculateCostCNY(hitTok, missTok, outTok, g.clk.Now())

	if _, err := g.store.RecordModelUsage(ctx, domain.ModelUsageLog{
		MaterialID:           materialID,
		InterestID:           interestID,
		Step:                 step,
		Attempt:              attempt,
		Model:                cfg.Model,
		InputTokens:          inTok,
		OutputTokens:         outTok,
		CacheHitInputTokens:  hitTok,
		CacheMissInputTokens: missTok,
		CostCNY:              costCNY,
	}, g.clk.Now()); err != nil {
		return "", err
	}

	if len(chatResp.Choices) == 0 {
		return "", fmt.Errorf("%w: empty choices", ErrInvalidModelOutput)
	}
	return chatResp.Choices[0].Message.Content, nil
}

func (g *Gateway) doChatWithRetry(ctx context.Context, endpoint, apiKey string, reqBody []byte) (chatCompletionResponse, error) {
	raw, err := g.doPostWithRetry(ctx, endpoint, apiKey, reqBody)
	if err != nil {
		return chatCompletionResponse{}, err
	}
	var parsed chatCompletionResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return chatCompletionResponse{}, fmt.Errorf("%w: decode openai envelope: %v", ErrInvalidModelOutput, err)
	}
	return parsed, nil
}

func (g *Gateway) doPostWithRetry(ctx context.Context, endpoint, apiKey string, reqBody []byte) ([]byte, error) {
	var lastErr error
	for try := 0; try <= maxRetries; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(retryBaseDelay * time.Duration(1<<(try-1))):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
		if err != nil {
			return nil, fmt.Errorf("build llm request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}

		resp, err := g.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("call llm endpoint: %w", err)
			continue
		}

		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxLLMResponseBytes+1))
		resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("read llm response: %w", readErr)
			continue
		}
		if int64(len(raw)) > maxLLMResponseBytes {
			return nil, errors.New("llm response exceeds max size limit")
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("llm upstream status %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("llm status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		return raw, nil
	}
	return nil, lastErr
}

func buildCompletionsEndpoint(baseURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(trimmed, "/chat/completions") {
		return trimmed
	}
	return trimmed + "/chat/completions"
}

func buildEmbeddingsEndpoint(baseURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(trimmed, "/embeddings") {
		return trimmed
	}
	return trimmed + "/embeddings"
}

var trailingCommaRe = regexp.MustCompile(`,(\s*[}\]])`)

// stripJSONFences 去掉 Markdown 代码围栏并裁剪首尾空白。
func stripJSONFences(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	return s
}

// removeTrailingCommas 去掉对象/数组闭合前的尾随逗号，例如 {"a":1,} 与 [1,2,]。
func removeTrailingCommas(s string) string {
	return trailingCommaRe.ReplaceAllString(s, "$1")
}

// fixMismatchedClosing 处理以 ] 结尾却以 { 开头的对象（线上 ']' 形态），把末尾的 ] 换成 }。
func fixMismatchedClosing(s string) string {
	trimmed := strings.TrimRight(s, " \t\r\n")
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "]") {
		return trimmed[:len(trimmed)-1] + "}"
	}
	return s
}

// decodeFirstJSON 用 json.Decoder 解析首个合法 JSON 值，忽略其后的多余文本，
// 并在首次失败后尝试去掉尾随逗号、修正错配的结尾括号。
func decodeFirstJSON(s string, dst any) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("empty input")
	}
	if err := json.NewDecoder(strings.NewReader(s)).Decode(dst); err == nil {
		return nil
	}
	fixed := removeTrailingCommas(s)
	fixed = fixMismatchedClosing(fixed)
	return json.NewDecoder(strings.NewReader(fixed)).Decode(dst)
}

// unmarshalModelJSON 先剥代码围栏，再解析首个完整 JSON 对象；对尾随逗号与常见多余字符做结构化修复。
func unmarshalModelJSON(raw string, dst any) error {
	base := stripJSONFences(raw)
	if err := decodeFirstJSON(base, dst); err == nil {
		return nil
	}
	// 允许 JSON 对象前后夹带解释性文字：从第一个 { 开始再试一次。
	if start := strings.IndexByte(base, '{'); start > 0 {
		if err := decodeFirstJSON(base[start:], dst); err == nil {
			return nil
		}
	}
	return errors.New("no valid JSON object found")
}

// rawExcerpt 返回原始模型输出的单行摘要，供失败记录与诊断展示。
func rawExcerpt(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\n", " "))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	if s == "" {
		s = "<empty>"
	}
	return s
}
