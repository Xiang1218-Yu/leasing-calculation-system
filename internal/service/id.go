package service

import (
	"fmt"
	"sync/atomic"
	"time"
)

// Clock 提供当前时间，便于测试注入。
type Clock interface {
	Now() time.Time
}

// SystemClock 系统真实时钟。
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

// IDGen 生成带前缀的递增 ID。单调递增，不依赖随机，便于复现与排序。
type IDGen struct {
	counter atomic.Uint64
}

// NewIDGen 创建 ID 生成器。seed 为起始序号，避免与历史数据 ID 冲突。
func NewIDGen(seed uint64) *IDGen {
	g := &IDGen{}
	g.counter.Store(seed)
	return g
}

// Next 生成下一个 ID，如 "R000123"。
func (g *IDGen) Next(prefix string) string {
	n := g.counter.Add(1)
	return formatID(prefix, n)
}

// formatID 将序号格式化为定宽 6 位（不足前补零），超出则自然增长。
func formatID(prefix string, n uint64) string {
	if n < 1_000_000 {
		return fmt.Sprintf("%s%06d", prefix, n)
	}
	return fmt.Sprintf("%s%d", prefix, n)
}
