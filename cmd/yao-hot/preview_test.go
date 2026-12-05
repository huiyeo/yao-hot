package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/domain"
)

func TestPreviewMaterialsParsesRSS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>feed</title><item><title>Hello</title><link>https://example.com/a</link><description>body</description><pubDate>Tue, 02 Dec 2025 10:00:00 GMT</pubDate></item></channel></rss>`))
	}))
	defer srv.Close()

	mats, err := previewMaterials(context.Background(), 5*time.Second, "rss", srv.URL, domain.SourceConfig{})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if len(mats) != 1 {
		t.Fatalf("materials=%d want 1", len(mats))
	}
	if mats[0].Title != "Hello" || mats[0].URL != "https://example.com/a" {
		t.Fatalf("material=%+v", mats[0])
	}
}

func TestPreviewMaterialsRejectsUnsupportedKind(t *testing.T) {
	if _, err := previewMaterials(context.Background(), time.Second, "push", "https://example.com", domain.SourceConfig{}); err == nil {
		t.Fatal("want error for unsupported kind")
	}
}
