package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// 冻结载荷脱敏管道的形状约束。
// 深度用于阻止 serverSnapshot 这类完整行快照被全量铺开；字节上限用于阻止正文级大字段挤占读模型。
const (
	// redactMaxDepth 是递归下钻的最大容器层数（顶层对象计为第 1 层）。
	redactMaxDepth = 4
	// redactMaxStringRunes 是字符串值的保留阈值：超过即视为疑似正文。
	redactMaxStringRunes = 200
	// redactKeepStringRunes 是超长字符串保留的前缀长度。
	redactKeepStringRunes = 120
	// redactMaxValueBytes / redactMaxPayloadBytes 分别是单值与整体序列化后的字节上限。
	redactMaxValueBytes   = 2048
	redactMaxPayloadBytes = 2048
	// redactPayloadReserve 为整体裁剪时的预算预留，保证收尾标记本身不把结果顶出上限。
	redactPayloadReserve = 64
)

// 脱敏标记：深度截断 / 单值体积截断 / 整体裁剪。
const (
	redactedDepthMarker  = "<truncated:depth>"
	redactedOversizeMark = "<truncated:oversize>"
	redactedPayloadKey   = "<truncated>"
)

// approvalSensitiveKeyTerms 是冻结载荷的敏感键词表，元素均为归一化形态
// （全小写且去除下划线、连字符等分隔符），因此 `apiKey` / `api_key` / `API-KEY`
// 会命中同一项。依据 spec：敏感配置值、文件明文、消息正文与凭据绝不进读模型。
//
// 刻意不含 `payload`（见 approvalBodyCarrierKeys）：它有时是承载业务参数的对象。
var approvalSensitiveKeyTerms = []string{
	"content",
	"secret",
	"token",
	"password",
	"passwd", // password 的同义拼写，属计划中的“变体”
	"plaintext",
	"body",
	"filecontent",
	"privatekey",
	"apikey",
}

// approvalBodyCarrierKeys 是「容器则递归、叶子则当正文脱敏」的键。
//
// 这类键在部分操作中承载业务参数子对象，因此不能整体拉黑；但在 `message.payload.read`
// 这类操作里它就是正文本身（`{"payload":"消息正文"}`），短正文同样不能出网。
// 判定按值形态二分，才能同时满足两种情况。
var approvalBodyCarrierKeys = []string{"payload"}

// redactApprovalPayload 把冻结载荷脱敏为可安全投影到详情读模型的 JSON 对象。
//
// 处理规则（集中式，不依赖各领域适配器自觉）：
//   - 命中敏感键词表的键，其值替换为 `<redacted:sha256前12位>`（对原值取摘要有助于审计核对，
//     原文不落盘也不出网）；
//   - 字符串超过 200 字符视为疑似正文，截断为「前 120 字符…(共 N 字节)」；
//   - 容器递归深度上限 4 层，超出以占位标记截断；
//   - 单值序列化超过 2KB 以占位标记替换，整体序列化超过 2KB 按键裁剪。
//
// 不可解析为 JSON 对象时返回空对象（fail-closed：宁可让审批人看不到载荷，也不透原文）。
func redactApprovalPayload(payloadJSON string) map[string]any {
	trimmed := strings.TrimSpace(payloadJSON)
	if trimmed == "" {
		return map[string]any{}
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil || decoded == nil {
		return map[string]any{}
	}
	redacted, ok := redactApprovalValue(decoded, 0).(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return clampRedactedPayload(redacted)
}

// redactApprovalValue 按类型递归脱敏；depth 为当前容器的嵌套层数，顶层对象为 0。
func redactApprovalValue(value any, depth int) any {
	switch typed := value.(type) {
	case map[string]any:
		if depth >= redactMaxDepth {
			return redactedDepthMarker
		}
		out := make(map[string]any, len(typed))
		for key, nested := range typed {
			if isSensitiveApprovalKey(key) {
				// 敏感键整体替换：不再下钻其子结构，避免子键名泄露内容形态。
				out[key] = redactedDigest(nested)
				continue
			}
			if isBodyCarrierApprovalKey(key) && isLeafRedactedValue(nested) {
				// 正文载体键拿到叶子值：此时它就是正文本身，按敏感键同等处理。
				out[key] = redactedDigest(nested)
				continue
			}
			out[key] = clampRedactedValue(redactApprovalValue(nested, depth+1))
		}
		return out
	case []any:
		if depth >= redactMaxDepth {
			return redactedDepthMarker
		}
		out := make([]any, 0, len(typed))
		for _, nested := range typed {
			out = append(out, clampRedactedValue(redactApprovalValue(nested, depth+1)))
		}
		return out
	case string:
		return clampRedactedString(typed)
	default:
		// 数字、布尔、null 属短机器值，原样透出。
		return typed
	}
}

// isSensitiveApprovalKey 判断键名是否命中敏感词表。
// 采用「归一化后包含」而非精确相等：`accessToken` / `clientSecret` / `contentSha256`
// 这类复合命名同样要脱敏，宁可多脱也不能漏脱。
func isSensitiveApprovalKey(key string) bool {
	normalized := normalizeApprovalKey(key)
	if normalized == "" {
		return false
	}
	for _, term := range approvalSensitiveKeyTerms {
		if strings.Contains(normalized, term) {
			return true
		}
	}
	return false
}

// normalizeApprovalKey 把键名归一化为全小写、仅保留字母与数字，抹平大小写与蛇形/烤肉串差异。
func normalizeApprovalKey(key string) string {
	var builder strings.Builder
	builder.Grow(len(key))
	for _, r := range key {
		switch {
		case r >= 'A' && r <= 'Z':
			builder.WriteRune(r - 'A' + 'a')
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			builder.WriteRune(r)
		default:
			// 下划线、连字符、点号等分隔符一律丢弃。
		}
	}
	return builder.String()
}

// isBodyCarrierApprovalKey 判断键名是否为正文载体键（精确匹配，不做包含比较，
// 否则 `payloadSha256` 这类纯摘要字段会被误脱）。
func isBodyCarrierApprovalKey(key string) bool {
	normalized := normalizeApprovalKey(key)
	for _, term := range approvalBodyCarrierKeys {
		if normalized == term {
			return true
		}
	}
	return false
}

// isLeafRedactedValue 判断值是否为「不可再下钻的标量」——只有标量才可能整段就是正文。
func isLeafRedactedValue(value any) bool {
	switch value.(type) {
	case map[string]any, []any:
		return false
	default:
		return true
	}
}

// redactedDigest 生成敏感值的审计摘要标记，形如 `<redacted:1a2b3c4d5e6f>`。
func redactedDigest(value any) string {
	raw := flattenRedactedValue(value)
	sum := sha256.Sum256(raw)
	return "<redacted:" + hex.EncodeToString(sum[:])[:12] + ">"
}

// flattenRedactedValue 把任意值压成用于取摘要的字节串；字符串直接取原文，其余走 JSON 序列化。
func flattenRedactedValue(value any) []byte {
	if text, ok := value.(string); ok {
		return []byte(text)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return []byte(fmt.Sprintf("%v", value))
	}
	return raw
}

// clampRedactedString 把超长字符串按字符（而非字节）截断，避免切坏多字节字符。
func clampRedactedString(value string) string {
	if utf8.RuneCountInString(value) <= redactMaxStringRunes {
		return value
	}
	runes := []rune(value)
	return fmt.Sprintf("%s…(共%d字节)", string(runes[:redactKeepStringRunes]), len(value))
}

// clampRedactedValue 在单值序列化后超过 2KB 时以占位标记替换。
func clampRedactedValue(value any) any {
	switch value.(type) {
	case map[string]any, []any:
		raw, err := json.Marshal(value)
		if err != nil {
			return redactedOversizeMark
		}
		if len(raw) > redactMaxValueBytes {
			return redactedOversizeMark
		}
	}
	return value
}

// clampRedactedPayload 保证整体序列化不超过 2KB。
//
// 裁剪策略：按「单字段序列化体积升序、同体积按键名升序」贪心装入，放不下的键跳过而非中断。
// 这是刻意选择——机器参数（id / 枚举 / 布尔）都是极短的标量，而 `serverSnapshot` 这类
// 完整行快照体积最大；若按字典序装入并 break，排在快照之后的 targetId / targetKind 会
// 连坐丢失，正好丢掉审批人最需要的那几个字段。稳定排序保证同一载荷每次输出一致。
func clampRedactedPayload(payload map[string]any) map[string]any {
	raw, err := json.Marshal(payload)
	if err != nil {
		return map[string]any{}
	}
	if len(raw) <= redactMaxPayloadBytes {
		return payload
	}
	type redactedChunk struct {
		key  string
		body []byte
	}
	chunks := make([]redactedChunk, 0, len(payload))
	for key, value := range payload {
		body, err := json.Marshal(map[string]any{key: value})
		if err != nil {
			continue
		}
		chunks = append(chunks, redactedChunk{key: key, body: body})
	}
	sort.Slice(chunks, func(i, j int) bool {
		if len(chunks[i].body) != len(chunks[j].body) {
			return len(chunks[i].body) < len(chunks[j].body)
		}
		return chunks[i].key < chunks[j].key
	})

	out := make(map[string]any, len(chunks))
	budget := redactMaxPayloadBytes - redactPayloadReserve
	for _, chunk := range chunks {
		if len(chunk.body) > budget {
			continue
		}
		budget -= len(chunk.body)
		out[chunk.key] = payload[chunk.key]
	}
	out[redactedPayloadKey] = fmt.Sprintf("其余 %d 个字段因脱敏后体积超过 %d 字节已省略", len(chunks)-len(out), redactMaxPayloadBytes)
	return out
}
