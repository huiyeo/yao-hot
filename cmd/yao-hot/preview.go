package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/ingest"
)

// runPreview 只读抓取单个信源并打印解析结果，不写库，用于线上核实信源地址是否可用。
func runPreview(args []string) error {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	kind := fs.String("kind", string(domain.SourceKindRSS), "信源方式：rss、web_list、json")
	sourceURL := fs.String("url", "", "信源地址")
	selector := fs.String("selector", "", "网页列表的 list_selector")
	contentSelector := fs.String("content-selector", "", "网页列表的 content_selector")
	useJina := fs.Bool("use-jina", false, "网页列表是否用 Jina Reader 抓正文")
	timeout := fs.Duration("timeout", 30*time.Second, "整体超时")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sourceURL == "" {
		return fmt.Errorf("必须提供 --url")
	}
	cfg := domain.SourceConfig{
		ListSelector:    *selector,
		ContentSelector: *contentSelector,
		UseJinaReader:   *useJina,
	}
	materials, err := previewMaterials(context.Background(), *timeout, *kind, *sourceURL, cfg)
	if err != nil {
		return err
	}
	fmt.Printf("抓到 %d 条：\n", len(materials))
	for i, m := range materials {
		fmt.Printf("%d) %s\n   %s\n", i+1, m.Title, m.URL)
		if !m.PublishedAt.IsZero() {
			fmt.Printf("   %s\n", m.PublishedAt.Format(time.RFC3339))
		}
	}
	return nil
}

func previewMaterials(ctx context.Context, timeout time.Duration, kind, sourceURL string, cfg domain.SourceConfig) ([]domain.PreviewMaterial, error) {
	collector := ingest.NewCollector(nil, nil, clock.RealClock{}, ingest.CollectorOptions{
		JinaReaderBaseURL: os.Getenv("YAO_HOT_JINA_BASE_URL"),
		JinaAPIKey:        os.Getenv("YAO_HOT_JINA_API_KEY"),
	})
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return collector.PreviewSource(ctx, domain.SourceKind(strings.TrimSpace(kind)), sourceURL, cfg)
}
