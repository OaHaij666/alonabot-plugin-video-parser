// Package diagnostic 记录单个视频任务的阶段结果，不保存请求或错误原文。
package diagnostic

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync/atomic"
	"time"
)

type taskKey struct{}
type strategyKey struct{}
type observerKey struct{}

// WithObserver 将脱敏后的阶段事件同步交给回归报告。回调可能并发执行，不应阻塞下载。
func WithObserver(ctx context.Context, observe func(strategy, stage, reason string)) context.Context {
	return context.WithValue(ctx, observerKey{}, observe)
}

type trace struct {
	logger   *slog.Logger
	sequence atomic.Uint64
}

var nextTask atomic.Uint64

// Start 为一次任务分配进程内编号。platform 必须来自解析器注册表，不能使用分享文本。
func Start(ctx context.Context, platform string) context.Context {
	t := &trace{logger: slog.Default().With("platform", platform, "task", nextTask.Add(1))}
	return context.WithValue(ctx, taskKey{}, t)
}

// Strategy 只在派生上下文内标记当前策略，避免回退时误用前一次的名称。
func Strategy(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, strategyKey{}, name)
}

// Reason 仅依据错误类型识别通用失败，不将底层错误格式化到日志中。
func Reason(err error) string {
	var dns *net.DNSError
	var ne net.Error
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.As(err, &dns):
		return "dns_failed"
	default:
		return "unknown"
	}
}

// Record 按完成顺序记录阶段。stage 和 reason 只允许内部代码或数字状态码，禁止传入用户数据。
func Record(ctx context.Context, stage string, start time.Time, reason string) {
	t, _ := ctx.Value(taskKey{}).(*trace)
	if t == nil {
		return
	}
	strategy, _ := ctx.Value(strategyKey{}).(string)
	if strategy == "" {
		strategy = "task"
	}
	if observe, _ := ctx.Value(observerKey{}).(func(string, string, string)); observe != nil {
		observe(strategy, stage, reason)
	}
	level := slog.LevelDebug
	if reason != "ok" || stage == "parse" || stage == "delivery" {
		level = slog.LevelInfo
	}
	t.logger.Log(ctx, level, "视频任务阶段", "seq", t.sequence.Add(1), "strategy", strategy, "stage", stage, "elapsed_ms", time.Since(start).Milliseconds(), "reason", reason)
}
