package backup_test

import (
	"strings"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/backup"
	"github.com/huiyeo/yao-hot/internal/clock"
)

func newMaintenance(cfg backup.R2Config) *backup.MaintenanceService {
	clk := clock.NewFake(time.Date(2026, 12, 15, 3, 30, 0, 0, clock.ShanghaiLocation))
	backuper := backup.NewR2Backuper(nil, cfg, nil, clk)
	return backup.NewMaintenanceService(nil, backuper, clk)
}

func TestMaintenanceServiceDisabledWarningListsMissingFields(t *testing.T) {
	svc := newMaintenance(backup.R2Config{})
	if svc.R2Configured() {
		t.Fatal("expected empty R2 config to be reported as not configured")
	}
	warning := svc.DisabledWarning()
	if warning == "" {
		t.Fatal("expected a non-empty startup warning for unconfigured R2 backups")
	}
	for _, field := range []string{
		"YAO_HOT_R2_ENDPOINT",
		"YAO_HOT_R2_BUCKET",
		"YAO_HOT_R2_ACCESS_KEY_ID",
		"YAO_HOT_R2_SECRET_ACCESS_KEY",
	} {
		if !strings.Contains(warning, field) {
			t.Fatalf("expected warning to name missing field %s, got %q", field, warning)
		}
	}
	if got := svc.R2RetentionDays(); got != 30 {
		t.Fatalf("expected default retention days 30, got %d", got)
	}
}

func TestMaintenanceServiceConfiguredHasNoWarningAndReportsRetention(t *testing.T) {
	svc := newMaintenance(backup.R2Config{
		Endpoint:        "https://account.r2.cloudflarestorage.com",
		Bucket:          "yao-hot-backups",
		AccessKeyID:     "key",
		SecretAccessKey: "secret",
		RetentionDays:   14,
	})
	if !svc.R2Configured() {
		t.Fatal("expected full credentials to be reported as configured")
	}
	if warning := svc.DisabledWarning(); warning != "" {
		t.Fatalf("expected no warning when configured, got %q", warning)
	}
	if fields := svc.R2MissingFields(); len(fields) != 0 {
		t.Fatalf("expected no missing fields when configured, got %v", fields)
	}
	if got := svc.R2RetentionDays(); got != 14 {
		t.Fatalf("expected configured retention days 14, got %d", got)
	}
}
