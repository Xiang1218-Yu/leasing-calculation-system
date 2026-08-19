package domain

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// ParseDate 解析 YYYY-MM-DD。返回零值时间与 err 表示非法。
func ParseDate(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("empty date")
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date %q: %w", s, err)
	}
	return t, nil
}

// FormatDate 格式化为 YYYY-MM-DD。
func FormatDate(t time.Time) string { return t.Format("2006-01-02") }

// DaysInclusive 计算起止日之间的天数（含两端）。start>end 时返回 0。
// 例如 2024-01-01..2024-01-03 => 3 天。
func DaysInclusive(start, end string) (int, error) {
	ts, err := ParseDate(start)
	if err != nil {
		return 0, err
	}
	te, err := ParseDate(end)
	if err != nil {
		return 0, err
	}
	if te.Before(ts) {
		return 0, nil
	}
	return int(te.Sub(ts).Hours()/24) + 1, nil
}

// OverdueDays 计算超期天数：从 dueDate 次日到 asOf 日（含）。
// 若 asOf <= dueDate 返回 0。
func OverdueDays(dueDate, asOf string) (int, error) {
	td, err := ParseDate(dueDate)
	if err != nil {
		return 0, err
	}
	ta, err := ParseDate(asOf)
	if err != nil {
		return 0, err
	}
	from := td.AddDate(0, 0, 1)
	if ta.Before(from) {
		return 0, nil
	}
	return int(ta.Sub(from).Hours()/24) + 1, nil
}

// MustDec 把 decimal 字符串解析为 decimal.Decimal，错误时返回零值与 err。
func MustDec(s string) (decimal.Decimal, error) {
	return decimal.NewFromString(s)
}

// DecOrZero 解析失败返回零值（用于读取旧数据兜底）。
func DecOrZero(s string) decimal.Decimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	return d
}
