//go:build integration

package server_test

import (
	"bufio"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// sseEvent 是从流上解析出的一条 SSE 事件（event 类型 + data 行原文）。
type sseEvent struct {
	typ  string
	data string
}

// openStream 打开 SSE 推送流并返回事件通道 + 取消函数；读取在后台 goroutine，按帧（空行分隔）切分。
// 注释行（: 开头，保活心跳）被跳过，不投递为事件。
func openStream(t *testing.T, ts *integrationTestServer, query string) (<-chan sseEvent, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	// 推送流订阅要求权威身份（issue #146）：从 query 派生归属并为该实例建立已确认身份。
	target := ts.URL + "/beacon/v1/agent/stream?" + query
	namespace, serverID := agentTargetFromRequest(target, nil)
	headers := bindAgentForTest(t, ts, namespace, serverID)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("打开 SSE 流失败: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("SSE 流应 200，实际 %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("SSE 流 Content-Type 应为 text/event-stream，实际 %q", ct)
	}

	events := make(chan sseEvent, 16)
	go func() {
		defer resp.Body.Close()
		defer close(events)
		scanner := bufio.NewScanner(resp.Body)
		var cur sseEvent
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case line == "":
				// 帧结束：投递已积累的事件（注释行心跳无 event 类型，跳过）。
				if cur.typ != "" {
					select {
					case events <- cur:
					case <-ctx.Done():
						return
					}
				}
				cur = sseEvent{}
			case strings.HasPrefix(line, "event: "):
				cur.typ = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				cur.data = strings.TrimPrefix(line, "data: ")
			}
		}
	}()
	return events, cancel
}

// nextEvent 在期限内取下一条事件；超时则失败。
func nextEvent(t *testing.T, events <-chan sseEvent, timeout time.Duration) sseEvent {
	t.Helper()
	select {
	case e, ok := <-events:
		if !ok {
			t.Fatal("SSE 流已关闭，未取到事件")
		}
		return e
	case <-time.After(timeout):
		t.Fatal("等待 SSE 事件超时")
		return sseEvent{}
	}
}

// waitForType 排掉中间事件直到取到指定类型。对账阶段按 DiffEvents 顺序补发多个 *-changed
// （含空文件/拓扑通道首连的一次补发，与长轮询"首连取一次"一致），测试只关心是否到达某事件、
// 容忍其间其它通道补发；排到目标即返回，使后续"无事件"窗口判定干净。超时失败。
func waitForType(t *testing.T, events <-chan sseEvent, typ string, timeout time.Duration) sseEvent {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatalf("SSE 流已关闭，未等到 %q", typ)
			}
			if e.typ == typ {
				return e
			}
		case <-deadline:
			t.Fatalf("等待 SSE 事件 %q 超时", typ)
			return sseEvent{}
		}
	}
}

// registerAgent 注册一个 agent 实例（SSE 流要求先注册）。
func registerAgent(t *testing.T, baseURL, serverID, group string) {
	t.Helper()
	code, _ := doJSON(t, http.MethodPost, baseURL+"/beacon/v1/agent/register", map[string]any{
		"namespace": "prod", "serverId": serverID, "role": "bukkit",
		"groupHint": group, "address": "10.0.0.1:25565",
	})
	if code != http.StatusOK {
		t.Fatalf("注册 %s 应 200，实际 %d", serverID, code)
	}
}

// TestStreamNotRegistered 未注册即开流 → 404 NOT_REGISTERED（与长轮询一致）。
func TestStreamNotRegistered(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	// 订阅需要权威身份（issue #146）：身份有效但实例未挂载数据面 → 仍按在册判定 404。
	headers := bindAgentForTest(t, ts, "prod", "ghost")
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/beacon/v1/agent/stream?namespace=prod&serverId=ghost", nil)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("未注册开流应 404，实际 %d", resp.StatusCode)
	}
}

// TestStreamConnectReconcile 连接即对账：agent 上报空 topologyMd5、服务端已有在线实例 → 立即补发 topology-changed，再发 ready。
func TestStreamConnectReconcile(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	registerAgent(t, ts.URL, "lobby-1", "area1")

	events, cancel := openStream(t, ts, "namespace=prod&serverId=lobby-1")
	defer cancel()

	// 首事件应为 topology-changed（对账补发服务端已有拓扑摘要）。
	first := nextEvent(t, events, 3*time.Second)
	if first.typ != "topology-changed" {
		t.Fatalf("连接即对账应先补发 topology-changed，实际 %q", first.typ)
	}
	if extractMD5(first.data) == "" {
		t.Fatalf("topology-changed 应携带有值的拓扑 md5，实际 %q", first.data)
	}
	// 对账补发完应发 ready。
	waitForType(t, events, "ready", 3*time.Second)
}

// TestStreamLivePushOnTopologyChange 转直播后拓扑变更 → 已对齐的 agent 经 SSE 收到 topology-changed。
func TestStreamLivePushOnTopologyChange(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	registerAgent(t, ts.URL, "lobby-1", "area1")

	// 先取当前拓扑 md5 作为 agent 已对齐的起点。
	probe, probeCancel := openStream(t, ts, "namespace=prod&serverId=lobby-1")
	topoEvent := waitForType(t, probe, "topology-changed", 3*time.Second)
	waitForType(t, probe, "ready", 3*time.Second)
	probeCancel()
	curMD5 := extractMD5(topoEvent.data)
	if curMD5 == "" {
		t.Fatalf("应能从 topology-changed 取到 md5，实际 data=%q", topoEvent.data)
	}

	// 用已对齐 md5 重开流：对账无补发，直接 ready，随后转直播。
	events, cancel := openStream(t, ts, "namespace=prod&serverId=lobby-1&topologyMd5="+curMD5)
	defer cancel()
	waitForType(t, events, "ready", 3*time.Second)

	// 直播阶段新增一台在线实例 → 拓扑摘要变化，应近实时收到 topology-changed。
	registerAgent(t, ts.URL, "lobby-2", "area1")
	live := waitForType(t, events, "topology-changed", 3*time.Second)
	if extractMD5(live.data) == curMD5 {
		t.Fatalf("直播事件应携带变更后的新拓扑 md5，实际仍为旧 md5 %q", curMD5)
	}
}

// TestStreamOnlyAffected 命令待办只推给目标 agent：给 s1 建日志命令不应唤醒 s2 的流。
func TestStreamOnlyAffected(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	registerAgent(t, ts.URL, "s1", "area1")
	registerAgent(t, ts.URL, "s2", "area1")

	// 两条流都先对齐当前拓扑摘要（取拓扑 md5 重开），使后续「无事件」窗口判定干净。
	align := func(serverID string) (<-chan sseEvent, context.CancelFunc) {
		probe, probeCancel := openStream(t, ts, "namespace=prod&serverId="+serverID)
		topo := waitForType(t, probe, "topology-changed", 3*time.Second)
		waitForType(t, probe, "ready", 3*time.Second)
		probeCancel()
		events, cancel := openStream(t, ts, "namespace=prod&serverId="+serverID+"&topologyMd5="+extractMD5(topo.data))
		waitForType(t, events, "ready", 3*time.Second)
		return events, cancel
	}
	s1Events, cancelS1 := align("s1")
	defer cancelS1()
	s2Events, cancelS2 := align("s2")
	defer cancelS2()

	// 给 s1 创建取日志命令（直执）→ s1 应收到 command-pending，s2 不应收到任何事件。
	code, created := doJSON(t, http.MethodPost, ts.URL+"/admin/v1/instances/s1/logs?namespace=prod", map[string]any{"reason": "集成测试命令定向推送"})
	if code != http.StatusAccepted || created["commandId"] == nil {
		t.Fatalf("创建日志命令应 202，实际 %d：%v", code, created)
	}
	waitForType(t, s1Events, "command-pending", 3*time.Second)

	select {
	case e := <-s2Events:
		t.Fatalf("给 s1 的命令不应推给 s2，却收到 %q", e.typ)
	case <-time.After(700 * time.Millisecond):
		// 期望：无事件。
	}
}

// extractMD5 从 data 行 JSON（{"md5":"x"}）粗取 md5 值（测试用，不引 json 解析）。
func extractMD5(data string) string {
	const k = `"md5":"`
	i := strings.Index(data, k)
	if i < 0 {
		return ""
	}
	rest := data[i+len(k):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return ""
	}
	return rest[:j]
}
