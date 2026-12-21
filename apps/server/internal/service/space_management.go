package service

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// RequestServerDirectoryResyncInNamespace 用显式复合目标读取同一份服务器记录，再复用原命令与审计流程。
func (s *V2ControlPlaneService) RequestServerDirectoryResyncInNamespace(namespaceID, rowID uint, operator, clientIP string) (DirectoryResyncResult, error) {
	if namespaceID == 0 || rowID == 0 || strings.TrimSpace(operator) == "" || s.directoryResyncRepo == nil {
		return DirectoryResyncResult{}, apperr.ErrInvalidParam
	}
	var server model.Server
	if err := s.db.Where("namespace_id = ? AND id = ?", namespaceID, rowID).First(&server).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return DirectoryResyncResult{}, errServerNotFound
		}
		return DirectoryResyncResult{}, err
	}
	ns, err := findNamespaceByID(s.db, namespaceID)
	if err != nil {
		return DirectoryResyncResult{}, err
	}
	return s.requestDirectoryResync(ns, &server, operator, clientIP, "server")
}

// ValidateManagementServer 旧版排空接收编码；先确认服务器与空间复合身份及生命周期，禁止裸键回退。
func (s *V2ControlPlaneService) ValidateManagementServer(namespaceID uint, serverID string) error {
	if namespaceID == 0 {
		return apperr.ErrInvalidParam
	}
	_, err := findManagementServer(s.db, namespaceID, serverID)
	return err
}

// ListDrainsPage 在旧版调度标记表按冻结的命名空间编码集合先筛选再分页，不读取原因正文。
func (s *SchedulingService) ListDrainsPage(scope ObservationScope, page, size int) ([]model.ServerDrain, int64, error) {
	if err := validateDirectoryQuery(page, size); err != nil {
		return nil, 0, err
	}
	query := s.db.Model(&model.ServerDrain{}).Where("deleted_at = ?", model.SoftDeleteSentinel)
	if !scope.All {
		if len(scope.NamespaceCodes) == 0 {
			return []model.ServerDrain{}, 0, nil
		}
		query = query.Where("namespace_code IN ?", scope.NamespaceCodes)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []model.ServerDrain
	if err := query.Select("namespace_code", "server_id", "updated_at").Order("namespace_code ASC, server_id ASC, id ASC").
		Limit(pageSize(size)).Offset(pageOffset(page, size)).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}
