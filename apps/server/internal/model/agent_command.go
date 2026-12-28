package model

import "time"

// AgentCommand 是控制面下发给指定在线 agent 的共享命令（FR-39，见 ADR-0027）。
// 各业务域（日志 / 文件浏览 / 文件同步 / 拓扑目录重同步）复用同一命令队列与生命周期
// （pending→fetched→done/failed/expired）；真源落库，可跨 SSE 断连重拉、可审计。
type AgentCommand struct {
	ClaimedIdentityID string `gorm:"column:claimed_identity_id;size:64" json:"-"`
	// 自增主键，兼作命令 id（agent 回传时带回引用）
	ID uint `gorm:"primaryKey;autoIncrement"`
	// 目标实例所属环境
	NamespaceCode string `gorm:"column:namespace;size:64;not null;index:idx_agent_command_lookup,priority:1"`
	// 目标实例 serverId
	ServerID string `gorm:"column:server_id;size:128;not null;index:idx_agent_command_lookup,priority:2"`
	// 命令类型（落 VARCHAR + 应用层校验，不绑方言）
	Type string `gorm:"column:type;size:32;not null"`
	// 命令载荷（JSON 文本）；落 TEXT 不用 JSON 列（DB 可移植）
	Payload string `gorm:"column:payload;type:text"`
	// 状态：pending / fetched / done / failed / expired（落 VARCHAR + 应用层校验）
	Status string `gorm:"column:status;size:16;not null;index:idx_agent_command_lookup,priority:3"`
	// 结果摘要（失败原因 / 入库文件数等）；**绝不含敏感文件内容**
	ResultDetail string `gorm:"column:result_detail;type:text"`
	// 取日志回传内容（FR-88，瞬态，见 ADR-0040）：type=tail-logs 回传的 agent 自身日志行集（JSON 文本，已脱敏）。
	// 受控瞬态：done 后供 admin 取一次、独立过期时间到达即清空；不入审计 detail、不落持久真源。
	LogContent string `gorm:"column:log_content;type:text"`
	// 日志正文的独立过期时间（与 BrowseResultExpiresAt 同口径的 5 分钟）。
	// 为什么需要独立列：done 是终态，ExpireStale 只收敛 pending/fetched，靠它无法回收成功回传的正文，
	// 没有本列则 log_content 会永久滞留（issue #145）。读路径也用它兜底，不依赖清扫器是否跑过。
	LogContentExpiresAt *time.Time `gorm:"column:log_content_expires_at;index"`
	// 文件浏览回传结果（FR-110，瞬态，见 ADR-0049）：type=fs-browse 回传的目录清单 / 子树 / 文件内容（JSON 文本）。
	// 与 LogContent 平行——受控瞬态：等待中的 admin 取一次即用、独立过期时间到达即清空；
	// **绝不入审计 detail**（文件内容敏感）、不导出 git、不落持久真源。
	BrowseResult string `gorm:"column:browse_result;type:text"`
	// 浏览正文的独立过期时间，不依赖是否存在敏感访问授权。
	BrowseResultExpiresAt *time.Time `gorm:"column:browse_result_expires_at;index"`
	// 触发操作者（admin 认证身份，非手填）
	Operator string `gorm:"column:operator;size:128;not null"`
	// 创建时间（UTC）
	CreatedAt time.Time
	// 更新时间（UTC）；每次状态迁移刷新
	UpdatedAt time.Time
}

// TableName 固定表名为 agent_command。
func (AgentCommand) TableName() string { return "agent_command" }

// IsValidCommandType 校验命令类型取值。
func IsValidCommandType(t string) bool {
	switch t {
	case CommandTypeTailLogs, CommandTypeBCDirectoryResync, CommandTypeFsBrowse,
		CommandTypeFileSyncSource, CommandTypeFileSyncApply, CommandTypeFileSyncRollback:
		return true
	default:
		return false
	}
}
