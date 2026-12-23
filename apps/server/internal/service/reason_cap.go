package service

// 自由文本列的原因串收口漏斗（file_sync 使用）。
//
// 超列宽在 MySQL 严格模式下让整条 UPDATE 报 1406 → CAS 返回 err → 目标原地
// 卡在原状态，下一 tick 用同一个超宽值重试，形成稳定失败循环——比直接报错更难查。
// 各调用点自行截断会让口径分叉（有人按 rune、有人按字节、有人忘了截），故一律走这里。

// capReasonRunes 按 **rune** 截断原因串，超限时显式标注截断（不静默丢信息）。
//
// 必须按 rune 而非字节切：`text[:480]` 遇到中文会把多字节字符切成两半，产出非法 UTF-8
// 落库，后续 JSON 序列化与前端展示都会出错。
//
// 契约：返回值的 rune 数**恒 <= max**。max 小到放不下截断标记时硬截断，不返回超长标记。
func capReasonRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	r := []rune(text)
	if len(r) <= limit {
		return text
	}
	const marker = "…（已截断）"
	keep := limit - len([]rune(marker))
	if keep <= 0 {
		return string(r[:limit])
	}
	return string(r[:keep]) + marker
}
