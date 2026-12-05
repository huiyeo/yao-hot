package ingest

import (
	"os"
	"testing"
	"time"
)

func TestParseFeedRSS1RDF(t *testing.T) {
	data, err := os.ReadFile("testdata/dw-chi-sample.xml")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	fallback := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	items, err := parseFeed(data, fallback)
	if err != nil {
		t.Fatalf("parse RSS 1.0 RDF: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].Title == "" || items[0].URL == "" {
		t.Fatalf("first item incomplete: %+v", items[0])
	}
	if items[0].URL != "https://www.dw.com/zh/以色列指伊朗研发化学武器-伊朗称其为新战争找借口/a-80143694?maca=chi-rss-chi-all-1127-rdf" {
		t.Fatalf("first item URL=%q", items[0].URL)
	}
	if got := items[0].PublishedAt; got.Year() != 2026 || got.Month() != time.December || got.Day() != 5 {
		t.Fatalf("first item date=%v, want 2026-12-05", got)
	}
	if items[0].Body == "" {
		t.Fatalf("first item body should come from description")
	}
}

func TestParseFeedRSS2AndAtomStillWork(t *testing.T) {
	rss2 := []byte(`<?xml version="1.0"?><rss version="2.0"><channel>
  <item><title>RSS2 标题</title><link>https://example.com/a</link><description>描述</description><pubDate>Fri, 05 Dec 2026 08:00:00 +0000</pubDate></item>
</channel></rss>`)
	items, err := parseFeed(rss2, time.Now())
	if err != nil {
		t.Fatalf("parse rss2: %v", err)
	}
	if len(items) != 1 || items[0].Title != "RSS2 标题" {
		t.Fatalf("rss2 items=%+v", items)
	}

	atom := []byte(`<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom">
  <entry><title>Atom 标题</title><link rel="alternate" href="https://example.com/b"/><id>urn:b</id><summary>摘要</summary><updated>2026-12-05T08:00:00Z</updated></entry>
</feed>`)
	items, err = parseFeed(atom, time.Now())
	if err != nil {
		t.Fatalf("parse atom: %v", err)
	}
	if len(items) != 1 || items[0].Title != "Atom 标题" {
		t.Fatalf("atom items=%+v", items)
	}
}

func TestDetectRootElementAndUnknownRoot(t *testing.T) {
	if name, err := detectRootElement([]byte(`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"></rdf:RDF>`)); err != nil || name != "RDF" {
		t.Fatalf("detectRootElement=%q err=%v", name, err)
	}
	_, err := parseFeed([]byte(`<html><body>x</body></html>`), time.Now())
	if err == nil {
		t.Fatalf("unknown root should error")
	}
	want := `unsupported xml root element "html"`
	if err.Error() != want {
		t.Fatalf("error=%q want %q", err.Error(), want)
	}
}
