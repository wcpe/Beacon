package repository

import (
	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// ServerScopeRepository 提供 serverId → namespace 归属的只读查询。
// 与健康事实表的区别：不看运行态、不按生命周期过滤——归档 / 墓碑服务器的
// 保留期历史数据（指标、快照）仍属于其生前所在 namespace 的观测范围。
type ServerScopeRepository struct {
	db *gorm.DB
}

// NewServerScopeRepository 构造仓库。
func NewServerScopeRepository(db *gorm.DB) *ServerScopeRepository {
	return &ServerScopeRepository{db: db}
}

// ServerNamespaces 返回 serverId 在资产表中出现过的全部 namespace（去重）。
// serverId 仅在 namespace 内唯一，跨 namespace 同名服会返回多条。
func (r *ServerScopeRepository) ServerNamespaces(serverID string) ([]uint, error) {
	var out []uint
	err := r.db.Model(&model.Server{}).
		Where("server_id = ?", serverID).
		Distinct().
		Pluck("namespace_id", &out).Error
	return out, err
}
