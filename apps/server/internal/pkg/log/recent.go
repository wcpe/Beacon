package log

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/redact"
)

// RecentEntry 是控制面最近的告警/错误日志摘要（仅保留级别、时间、消息与属性文本，不保存原始堆栈）。
type RecentEntry struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
	Attrs   string    `json:"attrs,omitempty"`
}

const (
	// RecentLogCapacity 是当前进程内保留的告警与错误日志摘要总条数上限。
	RecentLogCapacity = 200
	recentMessageMax  = 512
	recentAttrsMax    = 1024
)

// recentLogStore 是进程内有界的 WARN/ERROR 日志环形缓冲；供 MCP 诊断工具做受控日志摘要。
type recentLogStore struct {
	mu       sync.Mutex
	entries  []RecentEntry
	capacity int
}

func newRecentLogStore(capacity int) *recentLogStore {
	if capacity <= 0 {
		capacity = RecentLogCapacity
	}
	return &recentLogStore{entries: make([]RecentEntry, 0, capacity), capacity: capacity}
}

func (s *recentLogStore) add(entry RecentEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) >= s.capacity {
		copy(s.entries, s.entries[1:])
		s.entries[len(s.entries)-1] = entry
		return
	}
	s.entries = append(s.entries, entry)
}

// recent 返回最近日志（最新在前），limit<=0 时按 50 条返回，最多返回全部容量上限。
func (s *recentLogStore) recent(limit int) []RecentEntry {
	if limit <= 0 {
		limit = 50
	}
	if limit > s.capacity {
		limit = s.capacity
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	total := len(s.entries)
	if limit > total {
		limit = total
	}
	out := make([]RecentEntry, 0, limit)
	for i := total - 1; i >= total-limit; i-- {
		out = append(out, s.entries[i])
	}
	return out
}

var recentLogs = newRecentLogStore(RecentLogCapacity)

// Recent 返回最近的控制面 WARN/ERROR 日志摘要（最新在前，已脱敏并截断）。
func Recent(limit int) []RecentEntry {
	return recentLogs.recent(limit)
}

// captureHandler 在不改变原有 slog 输出的前提下，把 WARN/ERROR 记录写入内存摘要缓冲。
type captureHandler struct {
	next  slog.Handler
	store *recentLogStore
}

func (h *captureHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *captureHandler) Handle(ctx context.Context, record slog.Record) error {
	if h.store != nil && record.Level >= slog.LevelWarn {
		level := "WARN"
		if record.Level >= slog.LevelError {
			level = "ERROR"
		}
		parts := make([]string, 0, 4)
		record.Attrs(func(a slog.Attr) bool {
			if a.Key == "" {
				return true
			}
			parts = append(parts, a.Key+"="+a.Value.String())
			return true
		})
		message := clampRunes(redact.Desensitize(record.Message), recentMessageMax)
		attrs := clampRunes(redact.Desensitize(strings.Join(parts, "; ")), recentAttrsMax)
		h.store.add(RecentEntry{Time: record.Time, Level: level, Message: message, Attrs: attrs})
	}
	return h.next.Handle(ctx, record)
}

func (h *captureHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &captureHandler{next: h.next.WithAttrs(attrs), store: h.store}
}

func (h *captureHandler) WithGroup(name string) slog.Handler {
	return &captureHandler{next: h.next.WithGroup(name), store: h.store}
}

func clampRunes(value string, maxRunes int) string {
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes]) + "…"
}
