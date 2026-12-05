package web

import (
	"fmt"
	"net/http"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
)

// backupDiagnosticView summarizes R2 backup configuration and the latest run for the 诊断页.
type backupDiagnosticView struct {
	Configured      bool
	MissingFields   []string
	RetentionDays   int
	LastRun         *domain.JobRunLog
	NextScheduledAt *time.Time
}

// nextR2BackupAt returns the next Asia/Shanghai 03:00 scheduled backup instant.
func nextR2BackupAt(now time.Time) time.Time {
	nowSH := now.In(clock.ShanghaiLocation)
	next := time.Date(nowSH.Year(), nowSH.Month(), nowSH.Day(), 3, 0, 0, 0, clock.ShanghaiLocation)
	if !nowSH.Before(next) {
		next = next.Add(24 * time.Hour)
	}
	return next
}

func (s *Server) handleRunPipelineAPI(w http.ResponseWriter, r *http.Request) {
	if s.pipeline == nil {
		writeJSON(w, http.StatusOK, domain.PipelineRunSummary{})
		return
	}
	startedWall := time.Now()
	startedAt := s.clk.Now()
	summary, err := s.pipeline.ProcessPending(r.Context())
	durMS := time.Since(startedWall).Milliseconds()
	if err != nil {
		_, _ = s.store.RecordJobRun(r.Context(), domain.JobRunLog{
			JobType:      domain.JobTypePipeline,
			TriggerMode:  domain.JobTriggerManual,
			Status:       domain.JobRunStatusFailed,
			StartedAt:    startedAt,
			FinishedAt:   s.clk.Now(),
			DurationMS:   durMS,
			ErrorSummary: err.Error(),
		})
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_, _ = s.store.RecordJobRun(r.Context(), domain.JobRunLog{
		JobType:        domain.JobTypePipeline,
		TriggerMode:    domain.JobTriggerManual,
		Status:         domain.JobRunStatusSuccess,
		StartedAt:      startedAt,
		FinishedAt:     s.clk.Now(),
		DurationMS:     durMS,
		ProcessedCount: summary.ProcessedMaterials,
		Detail:         fmt.Sprintf("处理 %d 条资料，精选 %d 条，事件归组 %d，热度归组 %d", summary.ProcessedMaterials, summary.Selected, summary.GroupedEvents, summary.HeatGrouped),
	})
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleListDiagnosticsAPI(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListMaterialDiagnostics(r.Context(), 100)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleGetDiagnosticAPI(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	item, err := s.store.GetMaterialDiagnostic(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDiagnosticsPage(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListMaterialDiagnostics(r.Context(), 100)
	if err != nil {
		http.Error(w, "load diagnostics failed", http.StatusInternalServerError)
		return
	}
	budget, err := s.store.GetBudgetStatus(r.Context(), s.clk.Now())
	if err != nil {
		http.Error(w, "load budget failed", http.StatusInternalServerError)
		return
	}
	interests, err := s.store.ListInterests(r.Context(), false)
	if err != nil {
		http.Error(w, "load interests failed", http.StatusInternalServerError)
		return
	}
	events, err := s.store.ListEventOptions(r.Context(), 200)
	if err != nil {
		http.Error(w, "load events failed", http.StatusInternalServerError)
		return
	}
	modelCfgs, err := s.store.ListModelConfigs(r.Context())
	if err != nil {
		http.Error(w, "load model configs failed", http.StatusInternalServerError)
		return
	}
	zeroPriceSteps := domain.ZeroPricedPaidStepLabels(modelCfgs)
	incompleteSteps := domain.IncompleteEnabledStepLabels(modelCfgs)
	backupView := backupDiagnosticView{}
	if s.maintenance != nil {
		backupView.Configured = s.maintenance.R2Configured()
		backupView.MissingFields = s.maintenance.R2MissingFields()
		backupView.RetentionDays = s.maintenance.R2RetentionDays()
	}
	if runs, err := s.store.ListJobRuns(r.Context(), domain.JobTypeR2Backup, 1); err == nil && len(runs) > 0 {
		backupView.LastRun = &runs[0]
	}
	if backupView.Configured {
		next := nextR2BackupAt(s.clk.Now())
		backupView.NextScheduledAt = &next
	}
	s.tmpl.render(w, http.StatusOK, "diagnostics.html", map[string]any{
		"PageTitle":              "内容诊断",
		"ActiveNav":              "diagnostics",
		"IsOwner":                true,
		"Budget":                 budget,
		"Diagnostics":            items,
		"Interests":              interests,
		"Events":                 events,
		"ZeroPricePaidSteps":     zeroPriceSteps,
		"IncompleteEnabledSteps": incompleteSteps,
		"Backup":                 backupView,
	})
}
