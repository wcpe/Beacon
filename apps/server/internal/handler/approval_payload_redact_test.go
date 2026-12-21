package handler

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// TestRedactApprovalPayload 覆盖集中脱敏管道：机器参数透出、敏感键替换、超长截断、深度截断、非 JSON 兜底。
func TestRedactApprovalPayload(t *testing.T) {
	verbose := strings.Repeat("游", 300)
	payload := `{
		"serverId": "login-01",
		"targetId": 3,
		"targetKind": "lobby_cluster",
		"serverIds": [3, 7],
		"isDefaultEntry": false,
		"content": "这行明文配置不得出网",
		"token": "bk_live_abcdef",
		"secretKey": "topsecret",
		"api_key": "ak_123456",
		"fileContent": "file-body-should-be-redacted",
		"privateKey": "-----BEGIN PRIVATE KEY-----",
		"verbose": "` + verbose + `",
		"nested": {
			"payload": {"orderId": 42, "body": "嵌套正文"},
			"level2": {"level3": {"level4": {"level5": "too-deep"}}}
		}
	}`
	got := redactApprovalPayload(payload)

	// 机器参数原样透出：审批人靠这些字段判断「批的是什么」。
	for key, want := range map[string]any{
		"serverId":       "login-01",
		"targetId":       float64(3),
		"targetKind":     "lobby_cluster",
		"isDefaultEntry": false,
	} {
		if got[key] != want {
			t.Fatalf("机器参数 %q 应原样透出 %v，实际 %v", key, want, got[key])
		}
	}
	if ids, ok := got["serverIds"].([]any); !ok || len(ids) != 2 || ids[0] != float64(3) || ids[1] != float64(7) {
		t.Fatalf("serverIds 应原样透出，实际 %#v", got["serverIds"])
	}

	// 敏感键命中即替换为摘要有标记，且不得残留原文。
	for _, key := range []string{"content", "token", "secretKey", "api_key", "fileContent", "privateKey"} {
		value, ok := got[key].(string)
		if !ok || !strings.HasPrefix(value, "<redacted:") || len(value) != len("<redacted:")+12+1 {
			t.Fatalf("敏感键 %q 应替换为 12 位摘要标记，实际 %#v", key, got[key])
		}
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("脱敏结果应可序列化：%v", err)
	}
	for _, leaked := range []string{"这行明文配置不得出网", "bk_live_abcdef", "topsecret", "ak_123456", "file-body-should-be-redacted", "BEGIN PRIVATE KEY"} {
		if strings.Contains(string(raw), leaked) {
			t.Fatalf("脱敏结果仍含敏感原文 %q：%s", leaked, raw)
		}
	}

	// 摘要标记对同一原文稳定（便于审计核对），对不同原文不同。
	if redactApprovalPayload(payload)["token"] != got["token"] {
		t.Fatalf("同一原文的脱敏摘要应稳定")
	}

	// 超长字符串按字符截断，保留前 120 字符并标注字节数。
	truncated, ok := got["verbose"].(string)
	if !ok || !strings.HasSuffix(truncated, "(共900字节)") || !strings.HasSuffix(strings.TrimSuffix(truncated, "(共900字节)"), "…") {
		t.Fatalf("超长字符串应截断并标注字节数，实际 %q", got["verbose"])
	}

	// 嵌套 payload 键本身不入黑名单，其子键按递归规则处理。
	nested, ok := got["nested"].(map[string]any)
	if !ok {
		t.Fatalf("嵌套对象应保留，实际 %#v", got["nested"])
	}
	inner, ok := nested["payload"].(map[string]any)
	if !ok || inner["orderId"] != float64(42) {
		t.Fatalf("嵌套 payload 的业务参数应透出，实际 %#v", nested["payload"])
	}
	if body, _ := inner["body"].(string); !strings.HasPrefix(body, "<redacted:") {
		t.Fatalf("嵌套 body 应被脱敏，实际 %#v", inner["body"])
	}

	// 深度截断：顶层对象为第 1 层，第 5 层容器超出上限以占位标记截断，不再下钻。
	level2 := nested["level2"].(map[string]any)
	level3 := level2["level3"].(map[string]any)
	if level3["level4"] != redactedDepthMarker {
		t.Fatalf("超深结构应以深度占位标记截断，实际 %#v", level3["level4"])
	}
}

// TestRedactApprovalPayloadBodyCarrierKey 覆盖 `payload` 键的按值形态二分：
// 是对象则递归子键（业务参数要透出），是叶子标量则它本身就是正文，必须脱敏。
func TestRedactApprovalPayloadBodyCarrierKey(t *testing.T) {
	leaf := redactApprovalPayload(`{"payload":"消息正文原文","messageId":"msg-42"}`)
	if body, _ := leaf["payload"].(string); !strings.HasPrefix(body, "<redacted:") {
		t.Fatalf("payload 为叶子标量时应按正文脱敏，实际 %#v", leaf["payload"])
	}
	if leaf["messageId"] != "msg-42" {
		t.Fatalf("同载荷内的机器参数应保留，实际 %#v", leaf["messageId"])
	}

	container := redactApprovalPayload(`{"payload":{"orderId":42,"body":"嵌套正文"}}`)
	inner, ok := container["payload"].(map[string]any)
	if !ok || inner["orderId"] != float64(42) {
		t.Fatalf("payload 为对象时应递归透出业务参数，实际 %#v", container["payload"])
	}
	if nested, _ := inner["body"].(string); !strings.HasPrefix(nested, "<redacted:") {
		t.Fatalf("嵌套 body 应被脱敏，实际 %#v", inner["body"])
	}
}

// TestRedactApprovalPayloadFailsClosed 不可解析或非对象的载荷一律返回空对象。
func TestRedactApprovalPayloadFailsClosed(t *testing.T) {
	for name, in := range map[string]string{
		"空串":      "",
		"非 JSON":  `not-json`,
		"JSON 数组": `[1,2,3]`,
		"JSON 标量": `"just-a-string"`,
		"null":    `null`,
	} {
		got := redactApprovalPayload(in)
		if got == nil || len(got) != 0 {
			t.Fatalf("%s 应返回空对象，实际 %#v", name, got)
		}
	}
}

// TestRedactApprovalPayloadClampsOversizeValue 单值序列化超 2KB 时以占位标记替换，不整包挤出读模型。
func TestRedactApprovalPayloadClampsOversizeValue(t *testing.T) {
	items := make([]any, 0, 200)
	for i := 0; i < 200; i++ {
		items = append(items, "value-identifier")
	}
	bulk, err := json.Marshal(items)
	if err != nil {
		t.Fatalf("构造测试数据失败：%v", err)
	}
	// 用不受字符串长度清洗影响的数组撑体积：每一项都是短字符串。
	payload := `{"targetId":9,"bulk":` + string(bulk) + `}`
	got := redactApprovalPayload(payload)
	if got["bulk"] != redactedOversizeMark {
		t.Fatalf("超过 2KB 的单值应替换为占位标记，实际 %#v", got["bulk"])
	}
	if got["targetId"] != float64(9) {
		t.Fatalf("同载荷内的机器参数应保留，实际 %#v", got["targetId"])
	}
}

// TestRedactApprovalPayloadClampsOversizePayload 整体超 2KB 时优先保住短机器参数，长快照被省略。
func TestRedactApprovalPayloadClampsOversizePayload(t *testing.T) {
	// 大量短键先把整体体积撑过 2KB：每个键名与值都远低于单值阈值，只能靠整体裁剪收敛。
	var builder strings.Builder
	builder.WriteString(`{"targetId":3,"targetKind":"lobby_cluster"`)
	for i := 0; i < 60; i++ {
		builder.WriteString(`, "snapshotField`)
		builder.WriteString(strconv.Itoa(i))
		builder.WriteString(`":"`)
		builder.WriteString(strings.Repeat("x", 60))
		builder.WriteString(`"`)
	}
	builder.WriteString(`}`)

	got := redactApprovalPayload(builder.String())
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("裁剪结果应可序列化：%v", err)
	}
	if len(raw) > redactMaxPayloadBytes {
		t.Fatalf("整体载荷应被裁剪到 %d 字节内，实际 %d 字节", redactMaxPayloadBytes, len(raw))
	}
	// 机器参数是最短的字段，必须优先留在结果里。
	if got["targetId"] != float64(3) || got["targetKind"] != "lobby_cluster" {
		t.Fatalf("整体裁剪不得丢掉机器参数：%#v", got)
	}
	if note, _ := got[redactedPayloadKey].(string); note == "" {
		t.Fatalf("整体裁剪应说明省略了多少字段：%#v", got)
	}
}

// testApprovalEvidence 返回不再被断言的最小证据体，供详情投影测试使用。
func testApprovalEvidence() authz.ApprovalEvidence {
	return authz.ApprovalEvidence{EvidenceStatus: "unavailable", DriftStatus: "none"}
}

// TestToApprovalDetailViewCarriesRedactedFrozenPayload 详情投影输出脱敏载荷对象，列表投影不输出。
func TestToApprovalDetailViewCarriesRedactedFrozenPayload(t *testing.T) {
	req := model.ApprovalRequest{
		ID: 7, RequestID: "apr_frozen", OperationKey: "topology.lobby_member.move",
		OperationKind: "topology.lobby_member.move", ResourceType: "server", ResourceID: "game-1",
		Payload:       `{"serverId":"game-1","targetId":3,"targetKind":"lobby_cluster","content":"不得泄露"}`,
		Status:        model.ApprovalStatusPending,
		RequesterType: auth.PrincipalKindHuman, RequesterID: "alice",
	}
	principal := auth.HumanPrincipal("alice")

	listView := toApprovalView(req, principal)
	if _, exists := listView["frozenPayload"]; exists {
		t.Fatalf("列表投影不得输出 frozenPayload：%+v", listView)
	}

	detailView := toApprovalDetailView(req, principal, testApprovalEvidence())
	frozen, ok := detailView["frozenPayload"].(map[string]any)
	if !ok {
		t.Fatalf("详情应输出 frozenPayload 对象，实际 %#v", detailView["frozenPayload"])
	}
	if frozen["serverId"] != "game-1" || frozen["targetId"] != float64(3) || frozen["targetKind"] != "lobby_cluster" {
		t.Fatalf("目标参数应原样透出：%#v", frozen)
	}
	if content, _ := frozen["content"].(string); !strings.HasPrefix(content, "<redacted:") {
		t.Fatalf("敏感键应被脱敏：%#v", frozen["content"])
	}
	// 以对象而非字符串输出：前端按 map 取值，字符串形态会渲染成一段 JSON 原文。
	if body, err := json.Marshal(detailView); err != nil || strings.Contains(string(body), `"frozenPayload":"`) {
		t.Fatalf("frozenPayload 必须是 JSON 对象而非字符串：%s", body)
	}
}
