package log

import (
	"log/slog"
	"testing"
	"time"
)

func TestRecentLogStoreCapturesOnlyWarnAndError(t *testing.T) {
	store := newRecentLogStore(3)
	base := slog.NewTextHandler(&discardWriter{}, &slog.HandlerOptions{Level: slog.LevelDebug})
	logger := slog.New(&captureHandler{next: base, store: store})
	logger.Info("忽略")
	logger.Warn("第一次告警", "token", "token=raw-secret")
	logger.Error("执行失败", "错误", "password=raw-password")
	logger.Warn("第三次告警")
	logger.Warn("第四次告警")

	entries := store.recent(10)
	if len(entries) != 3 || entries[0].Message != "第四次告警" || entries[2].Message != "执行失败" {
		t.Fatalf("环形缓冲应保留最近 3 条并倒序返回：%+v", entries)
	}
	if entries[2].Level != "ERROR" || entries[2].Attrs == "" {
		t.Fatalf("ERROR 级别与属性摘要应保留：%+v", entries[2])
	}
	if containsAny(entries[2].Attrs, "raw-password") || containsAny(entries[1].Attrs, "raw-secret") {
		t.Fatalf("日志摘要应脱敏凭据：%+v", entries)
	}
	if got := store.recent(1); len(got) != 1 || got[0].Message != "第四次告警" {
		t.Fatalf("limit 应只截取最新一条：%+v", got)
	}
}

func TestRecentLogStoreTimestampAndCapacity(t *testing.T) {
	store := newRecentLogStore(2)
	now := time.Now().UTC()
	store.add(RecentEntry{Time: now, Level: "WARN", Message: "a"})
	store.add(RecentEntry{Time: now.Add(time.Second), Level: "ERROR", Message: "b"})
	store.add(RecentEntry{Time: now.Add(2 * time.Second), Level: "WARN", Message: "c"})
	entries := store.recent(5)
	if len(entries) != 2 || entries[0].Message != "c" || entries[1].Message != "b" {
		t.Fatalf("环形容量覆盖异常：%+v", entries)
	}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if needle != "" && len(value) >= len(needle) {
			for i := 0; i+len(needle) <= len(value); i++ {
				if value[i:i+len(needle)] == needle {
					return true
				}
			}
		}
	}
	return false
}
