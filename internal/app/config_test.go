package app_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/huiyeo/yao-hot/internal/app"
)

func TestNewRejectsPlaceholderSessionSecret(t *testing.T) {
	_, err := app.New(app.Config{
		DBPath:        filepath.Join(t.TempDir(), "placeholder.db"),
		AdminPassword: "owner-password",
		SessionSecret: app.PlaceholderSessionSecret,
	})
	if err == nil {
		t.Fatal("expected app.New to reject the placeholder session secret")
	}
	if !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("expected the error to name the placeholder, got %v", err)
	}
}
