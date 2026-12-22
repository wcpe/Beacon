package handler

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/roster"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

type connBatchQueue struct{ events []model.ConnEvent }

func (q *connBatchQueue) Enqueue(events []model.ConnEvent) bool {
	q.events = append(q.events, events...)
	return true
}

// TestConnBatchEnvelope 新信封按批提示收发差，旧信封不把会话年龄当作时钟偏移。
func TestConnBatchEnvelope(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	now := time.Now().UTC()
	opened := now.Add(-56 * time.Minute)
	connID := store.NewUUIDv7(opened.UnixMilli())
	for _, tc := range []struct {
		name     string
		field    string
		wantWarn bool
	}{
		{"旧信封", "", false},
		{"正常发送", fmt.Sprintf(`"agentTimeMs":%d,`, now.UnixMilli()), false},
		{"发送较早", fmt.Sprintf(`"agentTimeMs":%d,`, now.Add(-6*time.Minute).UnixMilli()), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			queue := &connBatchQueue{}
			h := NewV2ConnectionHandler(service.NewConnIngestService(queue, roster.NewStore(), nil))
			body := fmt.Sprintf(`{%s"events":[{"kind":"open","connId":%q,"playerUuid":"alice"},{"kind":"close","connId":%q,"playerUuid":"alice","closedAt":%q}]}`, tc.field, connID, connID, now.Format(time.RFC3339Nano))
			req := httptest.NewRequest(http.MethodPost, "/beacon/v2/agent/connections/batch", strings.NewReader(body))
			id := agentauth.Identity{NamespaceID: 1, ServerID: "proxy-1", Kind: model.ServerKindProxy}
			w := httptest.NewRecorder()
			h.Batch(w, req.WithContext(agentauth.WithIdentity(req.Context(), id)))
			if w.Code != http.StatusAccepted || len(queue.events) != 2 {
				t.Fatalf("上报失败：%d %s，入队 %d", w.Code, w.Body.String(), len(queue.events))
			}
			closeEvent := queue.events[1]
			if closeEvent.ConnID != connID || closeEvent.OpenedAtMs != opened.UnixMilli() || closeEvent.ClosedAtMs != now.UnixMilli() {
				t.Fatalf("信封不应改变会话时间或分片：%+v", closeEvent)
			}
			if tc.wantWarn {
				if strings.Count(logs.String(), "传输延迟") != 1 || strings.Count(logs.String(), "level=WARN") != 1 {
					t.Fatalf("多条事件应只有一次含传输延迟的提示：%s", &logs)
				}
			} else if logs.Len() != 0 {
				t.Fatalf("不应按会话年龄告警：%s", &logs)
			}
		})
	}
}
