package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/tog/leasing-calculation-system/internal/domain"
	"github.com/tog/leasing-calculation-system/internal/service"
)

// timeTicker 返回每 interval 秒触发一次的 channel，便于测试替换。
func timeTicker(intervalSec int) <-chan time.Time {
	return time.Tick(time.Duration(intervalSec) * time.Second)
}

func getenv(key string) string { return os.Getenv(key) }

func httpLog(format string, args ...any) {
	log.Printf(format, args...)
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// runOverdueScanner 后台周期扫描所有 active 租赁单，自动生成逾期罚金单。
// 使用真实时钟；间隔可由 OVERDUE_SCAN_INTERVAL_SECS 调节（默认 3600s=1h）。
func runOverdueScanner(c *service.Container) {
	interval := 3600
	if v := getenv("OVERDUE_SCAN_INTERVAL_SECS"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			interval = n
		}
	}
	ticker := timeTicker(interval)
	for range ticker {
		asOf := domain.FormatDate(c.Clock.Now())
		_, _ = c.ScanOverdue(asOf)
	}
}
