package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
)

func openSeededStore(t *testing.T) *Store {
	t.Helper()
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, clock.ShanghaiLocation)
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "seed.db"), now)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.EnsureDefaultSeed(context.Background(), now); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return st
}

func TestDefaultSeedUsesVerifiedSourceURLs(t *testing.T) {
	st := openSeededStore(t)
	sources, err := st.ListSources(context.Background())
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}
	if len(sources) != 36 {
		t.Fatalf("seed sources=%d want 36", len(sources))
	}
	byName := make(map[string]string, len(sources))
	for _, s := range sources {
		byName[s.Name] = s.URL
	}
	cases := map[string]string{
		"Mistral AI":   "https://mistral.ai/news/rss",
		"端传媒公开内容":      "https://theinitium.com/rss/",
		"美联储新闻发布":      "https://www.federalreserve.gov/feeds/press_all.xml",
		"纽约时报中文网":      "https://cn.nytimes.com/rss/",
		"华尔街见闻要闻":      "https://wallstreetcn.com/news/global",
		"中国政府网政策发布与要闻": "https://www.gov.cn/yaowen/liebiao/index.htm",
		"新华社要闻":        "https://www.news.cn/politics/",
	}
	for name, want := range cases {
		if got := byName[name]; got != want {
			t.Fatalf("%s url=%q want %q", name, got, want)
		}
	}
}

func TestSeedSourceURLMigrationIsIdempotentAndScoped(t *testing.T) {
	st := openSeededStore(t)
	ctx := context.Background()

	var migration migration
	for _, m := range migrations {
		if m.version == 17 {
			migration = m
		}
	}
	if migration.version != 17 {
		t.Fatal("migration 17 not found")
	}

	// 模拟升级前残留的旧默认地址；另一条不相关种子不应被迁移触碰。
	stmts := []string{
		`UPDATE sources SET url = 'https://mistral.ai/news/rss.xml' WHERE name = 'Mistral AI'`,
		`UPDATE sources SET url = 'https://theinitium.com/newsfeed/' WHERE name = '端传媒公开内容'`,
	}
	for _, q := range stmts {
		if _, err := st.db.ExecContext(ctx, q); err != nil {
			t.Fatalf("revert seed url: %v", err)
		}
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE sources SET url = 'https://example.com/keep' WHERE name = 'OpenAI News'`); err != nil {
		t.Fatalf("edit unrelated source: %v", err)
	}

	for i := 0; i < 2; i++ {
		if _, err := st.db.ExecContext(ctx, migration.sql); err != nil {
			t.Fatalf("apply migration 17 run %d: %v", i, err)
		}
		sources, err := st.ListSources(ctx)
		if err != nil {
			t.Fatalf("list sources: %v", err)
		}
		byName := make(map[string]string, len(sources))
		for _, s := range sources {
			byName[s.Name] = s.URL
		}
		if byName["Mistral AI"] != "https://mistral.ai/news/rss" {
			t.Fatalf("run %d: Mistral url=%q", i, byName["Mistral AI"])
		}
		if byName["端传媒公开内容"] != "https://theinitium.com/rss/" {
			t.Fatalf("run %d: initium url=%q", i, byName["端传媒公开内容"])
		}
		if byName["OpenAI News"] != "https://example.com/keep" {
			t.Fatalf("run %d: unrelated source was modified: %q", i, byName["OpenAI News"])
		}
	}
}
