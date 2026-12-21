package model

import "time"

// 通知类型（落 VARCHAR + 应用层校验，与 alert_event 风格一致）。
// v1 只覆盖统一审批闭环四类事件：提审 / 决策 / 执行完成 / 过期迁移。
// 与 alert_event 刻意正交：告警事件记系统健康事实（实例异常转移等），
// 本表记「需要操作员知悉的工作流状态变化」，二者不混表（通知中心双 Tab 并存而非合并）。
const (
	// NotificationTypeApprovalRequested 有新审批申请待决策（含风险等级快照，供前端分级显示）
	NotificationTypeApprovalRequested = "approval.requested"
	// NotificationTypeApprovalDecided 审批已被决策（detail 快照含 outcome=approved/rejected/withdrawn）
	NotificationTypeApprovalDecided = "approval.decided"
	// NotificationTypeApprovalFinished 已批准的审批执行完成（detail 快照含 outcome=succeeded/failed 与失败摘要）
	NotificationTypeApprovalFinished = "approval.finished"
	// NotificationTypeApprovalExpired 审批申请因超时无人决策迁移为 expired（清理器迁移路径）
	NotificationTypeApprovalExpired = "approval.expired"
)

// 通知级别（落 VARCHAR + 应用层校验）：与告警事件同口径三档（info/warning/critical），
// 直接复用 AlertLevel* 常量，不另造平行枚举。
// 映射规则（v1）：requested=info、approved=info、rejected/withdrawn/expired=warning、failed=critical。
const (
	NotificationLevelInfo     = AlertLevelInfo
	NotificationLevelWarning  = AlertLevelWarning
	NotificationLevelCritical = AlertLevelCritical
)

// 通知引用对象类型 ref_type（审批类通知恒为 approval-request，ref_id 取审批公开 ID apr_*，供前端深链）。
const NotificationRefTypeApprovalRequest = "approval-request"

// Notification 是操作员站内通知的持久化行（通知中心数据真源）。
// v1 账户模型为单管理员（无用户表），全表即「操作员单收件箱」；
// recipient 字段 nullable 预留（NULL=全员广播），为将来多管理员 / 定向通知留口，v1 不写值。
//
// 设计约束：存结构化快照字段（type + ref_type/ref_id + summary + detail + reason），
// **不存成品文案**——本地化标题由前端按 type + detail 渲染，与全站 i18n 口径一致。
// 全部基础类型，禁 JSON/ENUM 列与方言专有 SQL，经 GORM 抽象（守 DB 可移植，可切 Postgres）：
// detail 落 TEXT（json 文本），自增主键抽象，created_at 由全局 NowFunc 落 UTC。
type Notification struct {
	// 自增主键（GORM 抽象，不绑方言自增）
	ID uint `gorm:"primaryKey;autoIncrement"`
	// 通知类型（approval.requested 等，落 VARCHAR + 应用层校验）；支撑按类型过滤
	Type string `gorm:"column:type;size:48;not null;index:idx_notification_type"`
	// 级别（info/warning/critical，落 VARCHAR + 应用层校验）
	Level string `gorm:"column:level;size:16;not null"`
	// 操作摘要（如审批的 SafeSummary 快照）；人读素材但不直接作展示文案（前端按 type 本地化渲染）
	Summary string `gorm:"column:summary;size:512;not null;default:''"`
	// 关联原因（申请理由 / 拒绝理由 / 失败摘要等，可空）
	Reason string `gorm:"column:reason;size:512;not null;default:''"`
	// 引用对象类型（approval-request 等，可空）
	RefType string `gorm:"column:ref_type;size:48;not null;default:''"`
	// 引用对象公开标识（审批类为 apr_* 公开 ID，供前端深链；可空）
	RefID string `gorm:"column:ref_id;size:128;not null;default:''"`
	// 结构化快照详情（json 文本：outcome / risk / failureSummary 等），前端按 type 取键渲染
	Detail string `gorm:"column:detail;type:text"`
	// 定向收件人（NULL=全员广播；v1 不写值，为将来多管理员预留）
	Recipient *string `gorm:"column:recipient;size:128"`
	// 已读时刻（UTC）；NULL=未读。未读计数与状态过滤走本列索引
	ReadAt *time.Time `gorm:"column:read_at;index:idx_notification_read_at"`
	// 发生时间（UTC）；支撑按时间倒序分页
	CreatedAt time.Time `gorm:"index:idx_notification_created_at"`
}

// TableName 固定表名为 notification。
func (Notification) TableName() string { return "notification" }
