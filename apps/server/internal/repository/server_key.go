package repository

import (
	"strings"

	"gorm.io/gorm"
)

// ServerKey 是读链路的选服键（FR-287，见 docs/specs/observability-composite-identity.md）：
// serverId 只在 namespace 内唯一，跨 namespace 同名服并存时裸 serverId 会混读。
// Pinned=true 时按 (namespace_id, server_id) 复合精确匹配；false（裸语义）匹配
// 观测范围内所有 namespace 的同名服——向后兼容既有调用方。
type ServerKey struct {
	ServerID    string
	NamespaceID uint // 仅 Pinned 时有效
	Pinned      bool
}

// serverKeyCond 把一组选服键编译为 OR 条件：裸键归并为 server_id IN (?)，
// pinned 键各占一个 (namespace_id = ? AND server_id = ?) 分支。
// 调用方负责叠加上层观测范围过滤（AND 语义）。键列表为空时恒假（不返回任何行）。
func serverKeyCond(db *gorm.DB, keys []ServerKey) *gorm.DB {
	bare := make([]string, 0, len(keys))
	var pinned []ServerKey
	for _, k := range keys {
		if k.Pinned {
			pinned = append(pinned, k)
		} else {
			bare = append(bare, k.ServerID)
		}
	}
	var parts []string
	var args []any
	if len(bare) > 0 {
		parts = append(parts, "server_id IN ("+strings.TrimSuffix(strings.Repeat("?,", len(bare)), ",")+")")
		for _, id := range bare {
			args = append(args, id)
		}
	}
	for _, k := range pinned {
		parts = append(parts, "(namespace_id = ? AND server_id = ?)")
		args = append(args, k.NamespaceID, k.ServerID)
	}
	if len(parts) == 0 {
		return db.Where("1 = 0")
	}
	return db.Where("("+strings.Join(parts, " OR ")+")", args...)
}
