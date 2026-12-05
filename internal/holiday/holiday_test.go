package holiday

import (
	"strings"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
)

func TestIsHoliday(t *testing.T) {
	cases := []struct {
		name string
		day  time.Time
		want bool
	}{
		{"国庆 10-01", time.Date(2026, 10, 1, 10, 0, 0, 0, clock.ShanghaiLocation), true},
		{"春节 02-17", time.Date(2026, 2, 17, 10, 0, 0, 0, clock.ShanghaiLocation), true},
		{"调休后工作日 10-08", time.Date(2026, 10, 8, 10, 0, 0, 0, clock.ShanghaiLocation), false},
		{"普通工作日 12-02", time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation), false},
	}
	for _, c := range cases {
		if got := IsHoliday(c.day); got != c.want {
			t.Errorf("%s: IsHoliday=%v want %v", c.name, got, c.want)
		}
	}
}

func TestCheckYear(t *testing.T) {
	if err := CheckYear(2026); err != nil {
		t.Fatalf("2026 应有数据，实际 err=%v", err)
	}
	err := CheckYear(2099)
	if err == nil || !strings.Contains(err.Error(), "2099") {
		t.Fatalf("缺少年份时错误应提示该年份，实际 err=%v", err)
	}
}
