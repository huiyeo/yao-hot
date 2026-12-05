package backup

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/store"
)

// MaintenanceService coordinates scheduled and manual lifecycle & disaster-recovery tasks:
// 72h 过期资料 marking, 30-day unselected body cleanup, and daily online R2 backups.
type MaintenanceService struct {
	store    *store.Store
	backuper *R2Backuper
	clk      clock.Clock

	mu sync.Mutex
}

// NewMaintenanceService constructs a MaintenanceService backed by Store and R2Backuper.
func NewMaintenanceService(st *store.Store, backuper *R2Backuper, clk clock.Clock) *MaintenanceService {
	if clk == nil {
		clk = clock.RealClock{}
	}
	return &MaintenanceService{
		store:    st,
		backuper: backuper,
		clk:      clk,
	}
}

// R2Configured reports whether Cloudflare R2 backup credentials are configured.
func (m *MaintenanceService) R2Configured() bool {
	return m != nil && m.backuper != nil && m.backuper.Configured()
}

// R2MissingFields reports which YAO_HOT_R2_* environment variables are still empty.
func (m *MaintenanceService) R2MissingFields() []string {
	if m == nil || m.backuper == nil {
		return []string{"YAO_HOT_R2_ENDPOINT", "YAO_HOT_R2_BUCKET", "YAO_HOT_R2_ACCESS_KEY_ID", "YAO_HOT_R2_SECRET_ACCESS_KEY"}
	}
	return m.backuper.cfg.MissingFields()
}

// R2RetentionDays reports the configured backup retention window; 0 when unavailable.
func (m *MaintenanceService) R2RetentionDays() int {
	if m == nil || m.backuper == nil {
		return 0
	}
	return m.backuper.RetentionDays()
}

// DisabledWarning returns the startup warning text for unconfigured R2 backups, or "" when configured.
func (m *MaintenanceService) DisabledWarning() string {
	if m.R2Configured() {
		return ""
	}
	missing := m.R2MissingFields()
	return fmt.Sprintf("R2 每日备份未启用：缺少 %s；每日 03:00 的备份任务不会执行。请在 /etc/yao-hot/yao-hot.env 补齐后重启服务。",
		strings.Join(missing, "、"))
}

// r2SkipReason returns the persisted reason for a skipped R2 backup run.
func (m *MaintenanceService) r2SkipReason() string {
	return fmt.Sprintf("R2 备份未启用（缺少 %s），本次跳过；请在 /etc/yao-hot/yao-hot.env 补齐后重启服务。",
		strings.Join(m.R2MissingFields(), "、"))
}

// recordSkippedJob persists a 'skipped' run with an explicit reason and no success payload.
func (m *MaintenanceService) recordSkippedJob(ctx context.Context, jobType domain.JobType, mode domain.JobTriggerMode, reason string) (domain.JobRunLog, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.clk.Now()
	run := domain.JobRunLog{
		JobType:     jobType,
		TriggerMode: mode,
		Status:      domain.JobRunStatusSkipped,
		StartedAt:   now,
		FinishedAt:  now,
		Detail:      reason,
	}
	saved, err := m.store.RecordJobRun(ctx, run)
	if err != nil {
		return run, err
	}
	return saved, nil
}

// jobOutcome carries the persisted result of one maintenance job execution.
type jobOutcome struct {
	processedCount    int
	detail            string
	artifactSizeBytes int64
}

func (m *MaintenanceService) runLoggedJob(
	ctx context.Context,
	jobType domain.JobType,
	mode domain.JobTriggerMode,
	fn func(startedAt time.Time) (jobOutcome, error),
) (domain.JobRunLog, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	startedWall := time.Now()
	startedAt := m.clk.Now()
	outcome, err := fn(startedAt)
	finishedAt := m.clk.Now()
	durMS := time.Since(startedWall).Milliseconds()

	run := domain.JobRunLog{
		JobType:           jobType,
		TriggerMode:       mode,
		Status:            domain.JobRunStatusSuccess,
		StartedAt:         startedAt,
		FinishedAt:        finishedAt,
		DurationMS:        durMS,
		ProcessedCount:    outcome.processedCount,
		ArtifactSizeBytes: outcome.artifactSizeBytes,
		Detail:            outcome.detail,
	}
	if err != nil {
		run.Status = domain.JobRunStatusFailed
		run.ProcessedCount = 0
		run.Detail = ""
		run.ErrorSummary = err.Error()
	}
	if saved, recErr := m.store.RecordJobRun(ctx, run); recErr == nil {
		run = saved
	}
	return run, err
}

// RunExpiry executes one 72-hour material expiration pass and persists a job_run_logs entry.
func (m *MaintenanceService) RunExpiry(ctx context.Context, mode domain.JobTriggerMode) (domain.ExpiryRunResult, error) {
	var count int
	run, err := m.runLoggedJob(ctx, domain.JobTypeExpiry, mode, func(startedAt time.Time) (jobOutcome, error) {
		c, err := m.store.MarkExpiredMaterials(ctx, startedAt)
		count = c
		return jobOutcome{processedCount: c, detail: fmt.Sprintf("标记 %d 条超过 72 小时未处理的过期资料", c)}, err
	})
	if err != nil {
		return domain.ExpiryRunResult{Run: run}, err
	}
	return domain.ExpiryRunResult{ExpiredCount: count, Run: run}, nil
}

// RunBodyCleanup executes one 30-day unselected body cleanup pass and persists a job_run_logs entry.
func (m *MaintenanceService) RunBodyCleanup(ctx context.Context, mode domain.JobTriggerMode) (domain.BodyCleanupRunResult, error) {
	var count int
	run, err := m.runLoggedJob(ctx, domain.JobTypeBodyCleanup, mode, func(startedAt time.Time) (jobOutcome, error) {
		c, err := m.store.CleanStaleUnselectedBodies(ctx, startedAt)
		count = c
		return jobOutcome{processedCount: c, detail: fmt.Sprintf("清理 %d 条满 30 天未入选资料的正文并同步移除 FTS5 正文索引", c)}, err
	})
	if err != nil {
		return domain.BodyCleanupRunResult{Run: run}, err
	}
	return domain.BodyCleanupRunResult{CleanedCount: count, Run: run}, nil
}

// RunR2Backup exports a consistent gzipped SQLite snapshot, verifies it, uploads to R2,
// prunes >30d remote snapshots, and persists a job_run_logs entry.
func (m *MaintenanceService) RunR2Backup(ctx context.Context, mode domain.JobTriggerMode) (domain.BackupRunResult, error) {
	if !m.R2Configured() {
		run, err := m.recordSkippedJob(ctx, domain.JobTypeR2Backup, mode, m.r2SkipReason())
		if err != nil {
			return domain.BackupRunResult{Run: run}, err
		}
		return domain.BackupRunResult{Run: run}, ErrR2NotConfigured
	}
	var snapRes SnapshotBackupResult
	run, err := m.runLoggedJob(ctx, domain.JobTypeR2Backup, mode, func(_ time.Time) (jobOutcome, error) {
		res, err := m.backuper.Run(ctx)
		snapRes = res
		detail := fmt.Sprintf("上传 %s（%d 字节，校验通过，清理旧快照 %d 个）", res.ObjectKey, res.SizeBytes, len(res.DeletedKeys))
		return jobOutcome{processedCount: 1, detail: detail, artifactSizeBytes: res.SizeBytes}, err
	})
	return domain.BackupRunResult{
		ObjectKey:   snapRes.ObjectKey,
		SizeBytes:   snapRes.SizeBytes,
		DeletedKeys: snapRes.DeletedKeys,
		Verified:    snapRes.Verified,
		Run:         run,
	}, err
}

// RunDue checks scheduled maintenance windows against clk.Now() (Asia/Shanghai) and runs any due jobs:
// - 72h expiry: at most once per hour
// - 30-day body cleanup: once per Asia/Shanghai day at >= 02:00
// - R2 daily online backup: once per Asia/Shanghai day at >= 03:00 (when R2 is configured)
func (m *MaintenanceService) RunDue(ctx context.Context) {
	now := m.clk.Now()
	nowSH := now.In(clock.ShanghaiLocation)
	today := nowSH.Format("2006-01-02")

	// 1. 72h expiry (hourly cadence)
	lastExpiry, err := m.store.LastScheduledJobRunAt(ctx, domain.JobTypeExpiry)
	if err == nil && (lastExpiry == nil || now.Sub(*lastExpiry) >= time.Hour) {
		_, _ = m.RunExpiry(ctx, domain.JobTriggerScheduled)
	}

	// 2. 30-day body cleanup (daily >= 02:00 Asia/Shanghai)
	if nowSH.Hour() >= 2 {
		ranToday, err := m.store.HasScheduledJobRunOnDate(ctx, domain.JobTypeBodyCleanup, today)
		if err == nil && !ranToday {
			_, _ = m.RunBodyCleanup(ctx, domain.JobTriggerScheduled)
		}
	}

	// 3. Daily R2 online backup (daily >= 03:00 Asia/Shanghai); unconfigured runs are recorded once per day as skipped.
	if nowSH.Hour() >= 3 {
		ranToday, err := m.store.HasScheduledJobRunOnDate(ctx, domain.JobTypeR2Backup, today)
		if err == nil && !ranToday {
			if m.R2Configured() {
				_, _ = m.RunR2Backup(ctx, domain.JobTriggerScheduled)
			} else {
				_, _ = m.recordSkippedJob(ctx, domain.JobTypeR2Backup, domain.JobTriggerScheduled, m.r2SkipReason())
			}
		}
	}
}
