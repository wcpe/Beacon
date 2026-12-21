package service

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// ListScopedAgentIdentities 先把环境映射限定到身份查询，再由原查询执行筛选、计数与分页。
func (s *V2ControlPlaneService) ListScopedAgentIdentities(scope ObservationScope, p ListAgentIdentitiesParams) ([]model.AgentIdentity, int64, error) {
	if scope.Empty() {
		return []model.AgentIdentity{}, 0, nil
	}
	if scope.All {
		return s.ListAgentIdentities(p)
	}
	// 只给本次只读查询附加范围，不复制控制面服务中并发更新的信任快照。
	query := s.db.Where("namespace_id IN ?", scope.NamespaceIDs).Session(&gorm.Session{})
	scoped := V2ControlPlaneService{db: query}
	return scoped.ListAgentIdentities(p)
}

// CheckAgentTargetActive 为运行态变更复用权威生命周期检查，未补录拓扑的实例仍可提前下线。
func (s *V2ControlPlaneService) CheckAgentTargetActive(namespaceID uint, serverID string) error {
	return ensureServerActive(s.db, namespaceID, serverID)
}

// AgentEndpointRef 用稳定行号定位监听端点。代理端的原始键含绑定地址，不能作为摘要返回。
type AgentEndpointRef struct {
	ID         uint      `json:"endpointId"`
	Ordinal    int       `json:"ordinal"`
	Active     bool      `json:"active"`
	Overridden bool      `json:"overridden"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}

// AgentEndpointRefs 分页列出身份的监听事实，不读取端点地址。
func (s *V2ControlPlaneService) AgentEndpointRefs(identityRowID uint, page, size int) ([]AgentEndpointRef, int64, error) {
	q := s.db.Model(&model.AgentEndpoint{}).Where("agent_identity_id = ?", identityRowID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]AgentEndpointRef, 0)
	err := q.Select("id, ordinal, active, override_address IS NOT NULL AS overridden, last_seen_at").
		Order("active DESC, ordinal ASC, id ASC").Offset(pageOffset(page, size)).Limit(pageSize(size)).Find(&rows).Error
	return rows, total, err
}

// SetAgentEndpointByID 只为指定身份解析该行原有键，覆盖校验、事务审计及通知全部走原服务。
func (s *V2ControlPlaneService) SetAgentEndpointByID(identity *model.AgentIdentity, endpointID uint, p AgentEndpointOverrideParams) (*AgentEndpointView, error) {
	if identity == nil || endpointID == 0 {
		return nil, apperr.ErrInvalidParam
	}
	if err := ensureIdentityRuntimeBindingOpen(identity); err != nil {
		return nil, err
	}
	var endpoint model.AgentEndpoint
	err := s.db.Select("endpoint_key").Where("agent_identity_id = ? AND id = ?", identity.ID, endpointID).Take(&endpoint).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperr.ErrInstanceNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.SetAgentEndpointOverride(identity.IdentityID, endpoint.EndpointKey, p)
}

// AgentCommandProgress 仅含命令的状态与时刻，不装载参数、结果详情和各类瞬态正文。
type AgentCommandProgress struct {
	ID        uint      `json:"commandId"`
	Type      string    `json:"type"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// CommandProgress 用命名空间、实例与命令主键联合定位，轮询不会消费任何结果。
func (s *AgentCommandService) CommandProgress(namespace, serverID string, commandID uint) (*AgentCommandProgress, error) {
	var progress AgentCommandProgress
	err := s.db.Model(&model.AgentCommand{}).Select("id, type, status, created_at, updated_at").
		Where("id = ? AND namespace = ? AND server_id = ?", commandID, namespace, serverID).Take(&progress).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperr.ErrCommandNotFound
	}
	if err != nil {
		return nil, err
	}
	return &progress, nil
}

// RootBrowseSummary 只保留本页分类计数和分页信息，不包含名称、路径、内容。
type RootBrowseSummary struct {
	Directories int
	Files       int
	Total       int
	HasMore     bool
}

// ConsumeOwnRootBrowse 仅消费当前操作者自行触发的根目录列表，避免误吞管理台文件或其他客户端的一次性结果。
func (s *AgentCommandService) ConsumeOwnRootBrowse(commandID uint, namespace, serverID, operator, clientIP string) (RootBrowseSummary, error) {
	var empty RootBrowseSummary
	var cmd model.AgentCommand
	err := s.db.Select("operator, payload").Where("id = ? AND namespace = ? AND server_id = ? AND type = ?", commandID, namespace, serverID, model.CommandTypeFsBrowse).Take(&cmd).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return empty, apperr.ErrCommandNotFound
	}
	if err != nil {
		return empty, err
	}
	var payload browsePayload
	if cmd.Operator != operator || json.Unmarshal([]byte(cmd.Payload), &payload) != nil || payload.Op != model.BrowseOpList || payload.Path != "" {
		return empty, apperr.ErrCommandNotFound
	}
	// 原读服务在同一事务中核对归属和有效期、一次性清理并审计；拿到结果后仅解码统计字段。
	raw, err := s.ReadBrowseResult(commandID, namespace, serverID, operator, clientIP)
	if err != nil {
		return empty, err
	}
	var listing struct {
		Type    string `json:"type"`
		Entries []struct {
			Dir bool `json:"dir"`
		} `json:"entries"`
		Total   int  `json:"total"`
		HasMore bool `json:"hasMore"`
	}
	if json.Unmarshal([]byte(raw), &listing) != nil || listing.Type != model.BrowseOpList || listing.Entries == nil || listing.Total < len(listing.Entries) {
		return empty, apperr.New(422, "AGENT_BROWSE_INVALID", "目录回执格式异常，无法生成摘要，请重新请求")
	}
	summary := RootBrowseSummary{Total: listing.Total, HasMore: listing.HasMore}
	for _, entry := range listing.Entries {
		if entry.Dir {
			summary.Directories++
		} else {
			summary.Files++
		}
	}
	return summary, nil
}
