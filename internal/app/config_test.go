package app_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/huiyeo/yao-hot/internal/app"
)

// ownerEntryTestPath 是直接调用 app.New 的测试统一使用的合法站主入口地址。
const ownerEntryTestPath = "owner-entry-0123456789abcdef"

func TestNewRejectsPlaceholderSessionSecret(t *testing.T) {
	_, err := app.New(app.Config{
		DBPath:        filepath.Join(t.TempDir(), "placeholder.db"),
		AdminPassword: "owner-password",
		OwnerPath:     ownerEntryTestPath,
		SessionSecret: app.PlaceholderSessionSecret,
	})
	if err == nil {
		t.Fatal("expected app.New to reject the placeholder session secret")
	}
	if !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("expected the error to name the placeholder, got %v", err)
	}
}
