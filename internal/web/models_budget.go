package web

import (
	"errors"
	"math"
	"net/http"
	"strings"

	"github.com/huiyeo/yao-hot/internal/domain"
)

type modelConfigPayload struct {
	BaseURL                    string   `json:"base_url"`
	Model                      string   `json:"model"`
	APIKey                     string   `json:"api_key"`
	ClearAPIKey                bool     `json:"clear_api_key"`
	TieredPricing              *bool    `json:"tiered_pricing"`
	PeakCacheHitInputPer1M     *float64 `json:"peak_cache_hit_input_per_1m"`
	PeakCacheMissInputPer1M    *float64 `json:"peak_cache_miss_input_per_1m"`
	PeakOutputPer1M            *float64 `json:"peak_output_per_1m"`
	OffpeakCacheHitInputPer1M  *float64 `json:"offpeak_cache_hit_input_per_1m"`
	OffpeakCacheMissInputPer1M *float64 `json:"offpeak_cache_miss_input_per_1m"`
	OffpeakOutputPer1M         *float64 `json:"offpeak_output_per_1m"`
	FreeModel                  *bool    `json:"free_model"`
	ThinkingEnabled            *bool    `json:"thinking_enabled"`
	ReasoningEffort            *string  `json:"reasoning_effort"`
	Enabled                    *bool    `json:"enabled"`
}

type budgetUpdatePayload struct {
	MonthlyLimitCNY float64 `json:"monthly_limit_cny"`
}

func floatOrZero(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func (s *Server) handleListModelsAPI(w http.ResponseWriter, r *http.Request) {
	cfgs, err := s.store.ListModelConfigs(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	views := make([]domain.ModelStepConfigView, 0, len(cfgs))
	for _, cfg := range cfgs {
		views = append(views, cfg.View())
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleUpdateModelAPI(w http.ResponseWriter, r *http.Request) {
	step := domain.ModelStep(strings.TrimSpace(r.PathValue("step")))
	if !step.Valid() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid model step"})
		return
	}

	var p modelConfigPayload
	if err := decodeJSON(w, r, &p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}

	peak := domain.ModelPriceCNY{
		CacheHitInputPer1M:  floatOrZero(p.PeakCacheHitInputPer1M),
		CacheMissInputPer1M: floatOrZero(p.PeakCacheMissInputPer1M),
		OutputPer1M:         floatOrZero(p.PeakOutputPer1M),
	}
	offpeak := domain.ModelPriceCNY{
		CacheHitInputPer1M:  floatOrZero(p.OffpeakCacheHitInputPer1M),
		CacheMissInputPer1M: floatOrZero(p.OffpeakCacheMissInputPer1M),
		OutputPer1M:         floatOrZero(p.OffpeakOutputPer1M),
	}
	for _, price := range []float64{
		peak.CacheHitInputPer1M, peak.CacheMissInputPer1M, peak.OutputPer1M,
		offpeak.CacheHitInputPer1M, offpeak.CacheMissInputPer1M, offpeak.OutputPer1M,
	} {
		if math.IsNaN(price) || math.IsInf(price, 0) || price < 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "prices must be non-negative numbers"})
			return
		}
	}

	enabled := true
	if p.Enabled != nil {
		enabled = *p.Enabled
	}
	tiered := false
	if p.TieredPricing != nil {
		tiered = *p.TieredPricing
	}
	free := false
	if p.FreeModel != nil {
		free = *p.FreeModel
	}
	thinking := false
	if p.ThinkingEnabled != nil {
		thinking = *p.ThinkingEnabled
	}
	effort := ""
	if p.ReasoningEffort != nil {
		effort = strings.TrimSpace(*p.ReasoningEffort)
	}
	if !domain.ValidReasoningEffort(effort) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "reasoning_effort 必须是 low、high、max 或留空"})
		return
	}

	cfg := domain.ModelStepConfig{
		Step:            step,
		BaseURL:         strings.TrimSpace(p.BaseURL),
		Model:           strings.TrimSpace(p.Model),
		APIKey:          strings.TrimSpace(p.APIKey),
		TieredPricing:   tiered,
		PeakPrice:       peak,
		OffpeakPrice:    offpeak,
		FreeModel:       free,
		ThinkingEnabled: thinking,
		ReasoningEffort: effort,
		Enabled:         enabled,
	}
	if cfg.ZeroPricedPaid() {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "付费步骤「" + step.Label() + "」未标记免费且所有单价为 0，请填写大于 0 的价格或勾选「免费模型」",
		})
		return
	}

	saved, err := s.store.UpsertModelConfig(r.Context(), cfg, !p.ClearAPIKey, s.clk.Now())
	if err != nil {
		if errors.Is(err, domain.ErrModelConfigIncomplete) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if s.pipeline != nil && saved.Ready() {
		s.pipeline.Trigger()
	}
	writeJSON(w, http.StatusOK, saved.View())
}

func (s *Server) handleGetBudgetAPI(w http.ResponseWriter, r *http.Request) {
	status, err := s.store.GetBudgetStatus(r.Context(), s.clk.Now())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleUpdateBudgetAPI(w http.ResponseWriter, r *http.Request) {
	var p budgetUpdatePayload
	if err := decodeJSON(w, r, &p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if math.IsNaN(p.MonthlyLimitCNY) || math.IsInf(p.MonthlyLimitCNY, 0) || p.MonthlyLimitCNY <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "monthly_limit_cny must be positive"})
		return
	}
	status, err := s.store.UpdateMonthlyBudgetLimit(r.Context(), p.MonthlyLimitCNY, s.clk.Now())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if !status.Tripped && s.pipeline != nil {
		s.pipeline.Trigger()
	}
	writeJSON(w, http.StatusOK, status)
}
