package service

import (
	"errors"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// ResolveConfigNamespace 配置管理只允许明确、在环境映射内且仍在使用的单个空间。
// 同时返回主键和历史编码，保证新旧配置接口指向同一空间。
func (r *ObservationScopeResolver) ResolveConfigNamespace(envID, namespaceID string) (ObservationScope, error) {
	id, present, err := observationScopeID(namespaceID)
	if err != nil || !present || id == 0 {
		return ObservationScope{}, apperr.ErrObservationScopeStale
	}
	scope, err := r.Resolve(envID, namespaceID)
	if err != nil || !scope.Contains(id) || len(scope.NamespaceCodes) != 1 {
		return ObservationScope{}, apperr.ErrObservationScopeStale
	}
	ns, err := r.namespaces.FindByID(id)
	if err != nil {
		return ObservationScope{}, err
	}
	if ns == nil || ns.Lifecycle != model.NamespaceLifecycleActive || ns.Code == "" || ns.Code != scope.NamespaceCodes[0] {
		return ObservationScope{}, apperr.ErrObservationScopeStale
	}
	return scope, nil
}

// CheckConfigFileScope 在读取正文、计算差异或按文件主键写入之前校验不可变归属。
func (s *ConfigCenterService) CheckConfigFileScope(namespaceID, fileID uint) error {
	if namespaceID == 0 || fileID == 0 {
		return apperr.ErrConfigFileNotFound
	}
	file, err := s.findActiveFile(fileID)
	if err != nil {
		return err
	}
	if file.NamespaceID != namespaceID {
		return apperr.ErrConfigFileNotFound
	}
	return nil
}

// CheckConfigScope 对只读链查询同样检查作用域实体归属，避免把其他空间的引用解释成空链。
func (s *ConfigCenterService) CheckConfigScope(namespaceID uint, level string, refID uint) error {
	if err := validateScopeBelongs(s.db, &model.ConfigFile{NamespaceID: namespaceID}, level, refID); err != nil {
		return apperr.ErrConfigScopeMismatch
	}
	if level == model.ConfigScopeServer {
		return s.checkConfigServer(namespaceID, refID, "")
	}
	return nil
}

// CheckConfigServerRef 文件列表与预览兼容数字主键和业务编号，不能在数字重名时默选第一项。
func (s *ConfigCenterService) CheckConfigServerRef(namespaceID uint, ref string) error {
	if strings.TrimSpace(ref) == "" {
		return apperr.ErrConfigScopeMismatch
	}
	id, _ := strconv.ParseUint(ref, 10, 64)
	return s.checkConfigServer(namespaceID, uint(id), ref)
}

func (s *ConfigCenterService) checkConfigServer(namespaceID, id uint, ref string) error {
	query := s.db.Select("id", "lifecycle").Where("namespace_id = ?", namespaceID)
	switch {
	case ref == "":
		query = query.Where("id = ?", id)
	case id == 0:
		query = query.Where("server_id = ?", ref)
	default:
		query = query.Where("id = ? OR server_id = ?", id, ref)
	}
	var rows []model.Server
	if err := query.Limit(2).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].Lifecycle != model.ServerLifecycleActive {
		return apperr.ErrConfigScopeMismatch
	}
	return nil
}

// ScopedVersionMetadata 只读版本标识与链元数据，查询本身就不加载配置正文、备注或操作者。
func (s *ConfigCenterService) ScopedVersionMetadata(namespaceID, versionID uint) (*ConfigVersionDetailView, error) {
	if namespaceID == 0 || versionID == 0 {
		return nil, apperr.ErrConfigVersionNotFound
	}
	var version model.ConfigLayerVersion
	files := s.db.Model(&model.ConfigFile{}).Select("id").Where("namespace_id = ? AND deleted_at IS NULL", namespaceID)
	err := s.db.Select("id", "config_file_id", "scope_level", "scope_ref_id", "version_no", "is_removal", "based_on_version_id", "created_at").Where("config_file_id IN (?)", files).First(&version, versionID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperr.ErrConfigVersionNotFound
	}
	if err != nil {
		return nil, err
	}
	return &ConfigVersionDetailView{ID: version.ID, ConfigFileID: version.ConfigFileID, ScopeLevel: version.ScopeLevel, ScopeRefID: version.ScopeRefID, VersionNo: version.VersionNo, IsRemoval: version.IsRemoval, BasedOnVersionID: version.BasedOnVersionID, CreatedAt: version.CreatedAt}, nil
}
