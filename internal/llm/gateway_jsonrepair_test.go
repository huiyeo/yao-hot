package llm

import (
	"strings"
	"testing"
)

func TestUnmarshalModelJSONRepairs(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want int
	}{
		{"代码围栏", "```json\n{\"score\": 80, \"reason\": \"ok\"}\n```", 80},
		{"前后夹带解释文字", "好的，结果如下：\n{\"score\": 75, \"reason\": \"ok\"}\n希望有帮助", 75},
		{"尾随逗号（对象）", `{"score": 66, "reason": "ok",}`, 66},
		{"尾随逗号（数组）", `{"score": 66, "reason": "ok", "tags": [1,2,]}`, 66},
		{"线上 ] 结尾错配", `{"score": 88, "reason": "ok"]`, 88},
		{"尾随逗号加错配", `{"score": 55, "reason": "ok",]`, 55},
	}
	for _, c := range cases {
		var parsed struct {
			Score  *int   `json:"score"`
			Reason string `json:"reason"`
		}
		if err := unmarshalModelJSON(c.raw, &parsed); err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}
		if parsed.Score == nil || *parsed.Score != c.want {
			t.Errorf("%s: score=%v want %d", c.name, parsed.Score, c.want)
		}
	}
}

func TestUnmarshalModelJSONUnfixable(t *testing.T) {
	for _, raw := range []string{"", "完全不是 JSON", "<<<>>>", "{\"score\": }"} {
		var dst map[string]any
		if err := unmarshalModelJSON(raw, &dst); err == nil {
			t.Errorf("expected error for unfixable %q", raw)
		}
	}
}

func TestRawExcerpt(t *testing.T) {
	long := strings.Repeat("a", 400)
	got := rawExcerpt(long)
	if len([]rune(got)) > 301 {
		t.Fatalf("excerpt too long: %d", len([]rune(got)))
	}
	if rawExcerpt(" \n ") != "<empty>" {
		t.Fatalf("empty excerpt should be <empty>")
	}
}
