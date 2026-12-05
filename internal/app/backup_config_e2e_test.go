package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/testkit"
)

// TestLifecycle_R2BackupUnconfiguredSkipsAndDiagnostics verifies that a deployment without
// R2 credentials surfaces the disabled state on the 诊断页 and records explicit skipped runs
// (with reason) instead of silently doing nothing or writing empty success rows.
func TestLifecycle_R2BackupUnconfiguredSkipsAndDiagnostics(t *testing.T) {
	h := testkit.NewHarness(t) // 未提供 R2 配置
	h.Clock.Set(time.Date(2026, 12, 15, 3, 30, 0, 0, clock.ShanghaiLocation))
	owner := h.LoginAsOwner()

	// 诊断页显示「备份未启用」，并列出缺失的配置项。
	diagResp, diagHTML := h.GetHTML(owner, "/admin/diagnostics")
	if diagResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 GET /admin/diagnostics, got %d", diagResp.StatusCode)
	}
	for _, mustContain := range []string{
		"备份未启用",
		"YAO_HOT_R2_ENDPOINT",
		"YAO_HOT_R2_BUCKET",
		"YAO_HOT_R2_ACCESS_KEY_ID",
		"YAO_HOT_R2_SECRET_ACCESS_KEY",
		"每日 03:00 的备份任务不会执行",
	} {
		if !strings.Contains(diagHTML, mustContain) {
			t.Fatalf("expected diagnostics page to contain %q", mustContain)
		}
	}
	if strings.Contains(diagHTML, "R2 每日备份已启用") {
		t.Fatal("did not expect the enabled-state card when R2 credentials are empty")
	}

	// 手动触发备份返回 400，并写入一条带原因的 skipped 记录。
	runResp, runBody := h.DoJSON(owner, http.MethodPost, "/admin/api/jobs/r2-backup/run", nil)
	if runResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when backing up without R2 credentials, got %d: %s", runResp.StatusCode, string(runBody))
	}
	var runPayload struct {
		Error string           `json:"error"`
		Run   domain.JobRunLog `json:"run"`
	}
	if err := json.Unmarshal(runBody, &runPayload); err != nil {
		t.Fatalf("unmarshal manual backup response: %v", err)
	}
	if runPayload.Run.Status != domain.JobRunStatusSkipped {
		t.Fatalf("expected manual backup run status skipped, got %q", runPayload.Run.Status)
	}
	if runPayload.Run.Detail == "" || !strings.Contains(runPayload.Run.Detail, "R2 备份未启用") {
		t.Fatalf("expected skipped run detail to carry the reason, got %q", runPayload.Run.Detail)
	}

	// 运行记录 API 中能看到 skipped 记录，且 r2_configured=false。
	_, runsBody := h.DoJSON(owner, http.MethodGet, "/admin/api/jobs/runs?job_type=r2_backup&limit=20", nil)
	var runsPayload struct {
		R2Configured bool               `json:"r2_configured"`
		Runs         []domain.JobRunLog `json:"runs"`
	}
	if err := json.Unmarshal(runsBody, &runsPayload); err != nil {
		t.Fatalf("unmarshal runs payload: %v", err)
	}
	if runsPayload.R2Configured {
		t.Fatal("expected r2_configured=false")
	}
	foundManualSkip := false
	for _, r := range runsPayload.Runs {
		if r.Status == domain.JobRunStatusSkipped && strings.Contains(r.Detail, "R2 备份未启用") {
			foundManualSkip = true
			break
		}
	}
	if !foundManualSkip {
		t.Fatalf("expected a skipped r2_backup run with reason in /admin/api/jobs/runs, got %+v", runsPayload.Runs)
	}

	// 定时任务在未配置时每天只写一条 scheduled skipped，不会重复堆积。
	schedCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.App.StartScheduler(schedCtx, 25*time.Millisecond)

	countScheduledSkipped := func() int {
		_, body := h.DoJSON(owner, http.MethodGet, "/admin/api/jobs/runs?job_type=r2_backup&limit=50", nil)
		var payload struct {
			Runs []domain.JobRunLog `json:"runs"`
		}
		_ = json.Unmarshal(body, &payload)
		n := 0
		for _, r := range payload.Runs {
			if r.TriggerMode == domain.JobTriggerScheduled && r.Status == domain.JobRunStatusSkipped {
				n++
			}
		}
		return n
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && countScheduledSkipped() < 1 {
		time.Sleep(30 * time.Millisecond)
	}
	// 再给调度器若干次 tick，验证同一天不会重复写入。
	time.Sleep(200 * time.Millisecond)
	cancel()

	if got := countScheduledSkipped(); got != 1 {
		t.Fatalf("expected exactly one scheduled skipped r2_backup run per day, got %d", got)
	}
}
