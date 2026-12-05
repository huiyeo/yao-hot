package domain

// 关注领域标识色取自固定的八色调色板；顺序即调色板顺序，也是新建关注领域取未使用颜色时的优先顺序。
const (
	InterestColorBlue      = "#2563eb"
	InterestColorViolet    = "#7c3aed"
	InterestColorAmber     = "#d97706"
	InterestColorRed       = "#dc2626"
	InterestColorCyan      = "#0891b2"
	InterestColorGreen     = "#059669"
	InterestColorRose      = "#db2777"
	InterestColorIndigo    = "#4f46e5"
	InterestColorPaletteSz = 8
)

// InterestColorPalette 是八色调色板，按顺序排列。
var InterestColorPalette = [InterestColorPaletteSz]string{
	InterestColorBlue,
	InterestColorViolet,
	InterestColorAmber,
	InterestColorRed,
	InterestColorCyan,
	InterestColorGreen,
	InterestColorRose,
	InterestColorIndigo,
}

// DefaultInterestDefaultColors 是四个初始关注领域的标识色。
var DefaultInterestDefaultColors = map[string]string{
	"ai":      InterestColorBlue,
	"finance": InterestColorViolet,
	"world":   InterestColorAmber,
	"china":   InterestColorRed,
}

// ValidInterestColor reports whether color belongs to the fixed palette.
func ValidInterestColor(color string) bool {
	for _, candidate := range InterestColorPalette {
		if candidate == color {
			return true
		}
	}
	return false
}

// FirstUnusedInterestColor 按调色板顺序返回第一个不在 used 中的颜色；
// 八色全部被占用时返回空字符串，由调用方决定如何处理。
func FirstUnusedInterestColor(used map[string]bool) string {
	for _, candidate := range InterestColorPalette {
		if !used[candidate] {
			return candidate
		}
	}
	return ""
}
