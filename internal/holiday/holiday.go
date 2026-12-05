package holiday

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"time"

	"github.com/huiyeo/yao-hot/internal/clock"
)

//go:embed data/*.json
var dataFS embed.FS

type yearFile struct {
	Year     int      `json:"year"`
	Holidays []string `json:"holidays"`
}

var calendar = mustLoad()

func mustLoad() map[int]map[string]bool {
	entries, err := dataFS.ReadDir("data")
	if err != nil {
		panic(fmt.Sprintf("holiday: read embedded data: %v", err))
	}
	cal := make(map[int]map[string]bool, len(entries))
	for _, e := range entries {
		if e.IsDir() || path.Ext(e.Name()) != ".json" {
			continue
		}
		raw, err := dataFS.ReadFile(path.Join("data", e.Name()))
		if err != nil {
			panic(fmt.Sprintf("holiday: read %s: %v", e.Name(), err))
		}
		var f yearFile
		if err := json.Unmarshal(raw, &f); err != nil {
			panic(fmt.Sprintf("holiday: parse %s: %v", e.Name(), err))
		}
		if f.Year == 0 {
			panic(fmt.Sprintf("holiday: %s missing year", e.Name()))
		}
		days := make(map[string]bool, len(f.Holidays))
		for _, d := range f.Holidays {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				panic(fmt.Sprintf("holiday: %s invalid date %q: %v", e.Name(), d, err))
			}
			days[d] = true
		}
		cal[f.Year] = days
	}
	if len(cal) == 0 {
		panic("holiday: no embedded holiday data")
	}
	return cal
}

// Years 返回已内嵌节假日数据的年份，升序。
func Years() []int {
	years := make([]int, 0, len(calendar))
	for y := range calendar {
		years = append(years, y)
	}
	sort.Ints(years)
	return years
}

// CheckYear 在缺少指定年份的法定节假日数据时返回错误，并提示需要补充的文件。
func CheckYear(year int) error {
	if _, ok := calendar[year]; ok {
		return nil
	}
	return fmt.Errorf("缺少 %d 年的中国法定节假日数据（internal/holiday/data/%d.json），请补充后重启", year, year)
}

// IsHoliday 判断 t（换算为北京时间）是否落在中国法定节假日。缺少当年数据时立即终止。
func IsHoliday(t time.Time) bool {
	shanghai := t.In(clock.ShanghaiLocation)
	year := shanghai.Year()
	days, ok := calendar[year]
	if !ok {
		panic(fmt.Sprintf("holiday: 缺少 %d 年的中国法定节假日数据", year))
	}
	return days[shanghai.Format("2006-01-02")]
}
