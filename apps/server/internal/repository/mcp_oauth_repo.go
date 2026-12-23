package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// escapeLikeHash 用 '#' 转义 LIKE 元字符（# % _），配合 `ESCAPE '#'` 使子串条件按字面匹配。
// 刻意不用反斜杠做转义符：MySQL 字符串字面量本身消费反斜杠，`ESCAPE '\'` 会成为语法错误。
func escapeLikeHash(s string) string {
	s = strings.ReplaceAll(s, "#", "##")
	s = strings.ReplaceAll(s, "%", "#%")
	s = strings.ReplaceAll(s, "_", "#_")
	return s
}

// MCPOAuthRepository 管理 MCP OAuth 客户端、待应用变更与短期 token 的持久化。
type MCPOAuthRepository struct{ db *gorm.DB }

// NewMCPOAuthRepository 构造 MCP OAuth 仓库。
func NewMCPOAuthRepository(db *gorm.DB) *MCPOAuthRepository { return &MCPOAuthRepository{db: db} }

// WithTx 返回绑定事务的仓库副本。
func (r *MCPOAuthRepository) WithTx(tx *gorm.DB) *MCPOAuthRepository {
	return &MCPOAuthRepository{db: tx}
}

// CreateClient 新建已激活客户端，只能由已批准的领域适配器调用。
func (r *MCPOAuthRepository) CreateClient(client *model.MCPOAuthClient) error {
	return r.db.Create(client).Error
}

// FindClient 按公开 clientId 查找客户端。
func (r *MCPOAuthRepository) FindClient(clientID string) (*model.MCPOAuthClient, error) {
	var client model.MCPOAuthClient
	err := r.db.Where("client_id = ?", clientID).First(&client).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &client, nil
}

// FindClientsBySecretPrefix 按展示前缀取候选客户端。
// 前缀只有 12 个字符、不足以定唯一，故返回候选集，由调用方再比对完整 secret 哈希。
// 客户端表规模很小（每个外部集成为一行），故等值查询不额外加索引。
func (r *MCPOAuthRepository) FindClientsBySecretPrefix(prefix string) ([]model.MCPOAuthClient, error) {
	var clients []model.MCPOAuthClient
	if err := r.db.Where("secret_prefix = ?", prefix).Find(&clients).Error; err != nil {
		return nil, err
	}
	return clients, nil
}

// MCPOAuthClientListFilter 描述管理面客户端列表的安全筛选与分页参数。
type MCPOAuthClientListFilter struct {
	Keyword  string
	Profile  string
	Status   string
	Page     int
	PageSize int
}

// ListClients 按创建倒序读取全部客户端元数据，保留旧调用方的无分页语义。
func (r *MCPOAuthRepository) ListClients() ([]model.MCPOAuthClient, error) {
	var clients []model.MCPOAuthClient
	if err := r.db.Omit("secret_hash").Order("created_at DESC, id DESC").Find(&clients).Error; err != nil {
		return nil, err
	}
	return clients, nil
}

// ListClientsPage 按客户端标识、展示名或 secret 前缀搜索，并返回稳定排序的分页结果与总数。
func (r *MCPOAuthRepository) ListClientsPage(filter MCPOAuthClientListFilter) ([]model.MCPOAuthClient, int64, error) {
	query := r.db.Model(&model.MCPOAuthClient{})
	if filter.Keyword != "" {
		pattern := "%" + escapeLikeHash(filter.Keyword) + "%"
		query = query.Where("(client_id LIKE ? ESCAPE '#' OR display_name LIKE ? ESCAPE '#' OR secret_prefix LIKE ? ESCAPE '#')", pattern, pattern, pattern)
	}
	if filter.Profile != "" {
		query = query.Where("profile = ?", filter.Profile)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	const defaultSize, maxSize = 20, 100
	filter.Page = max(1, filter.Page)
	if filter.PageSize <= 0 {
		filter.PageSize = defaultSize
	}
	filter.PageSize = min(maxSize, filter.PageSize)
	// 先与总数比较再乘页大小，防止超大页码溢出回到第一页。
	if total == 0 || int64(filter.Page-1) > (total-1)/int64(filter.PageSize) {
		return []model.MCPOAuthClient{}, total, nil
	}
	var clients []model.MCPOAuthClient
	if err := query.Omit("secret_hash").Order("created_at DESC, id DESC").Limit(filter.PageSize).Offset((filter.Page - 1) * filter.PageSize).Find(&clients).Error; err != nil {
		return nil, 0, err
	}
	return clients, total, nil
}

// CreateChange 落库待审批凭据变更。
func (r *MCPOAuthRepository) CreateChange(change *model.MCPOAuthClientChange) error {
	return r.db.Create(change).Error
}

// FindChangeByApprovalRequest 查询某审批请求冻结的唯一客户端变更。
func (r *MCPOAuthRepository) FindChangeByApprovalRequest(requestID string) (*model.MCPOAuthClientChange, error) {
	var change model.MCPOAuthClientChange
	err := r.db.Where("approval_request_id = ?", requestID).First(&change).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &change, nil
}

// ApplyChangeCAS 将 pending 变更一次性置为 applied。
func (r *MCPOAuthRepository) ApplyChangeCAS(changeID string) (bool, error) {
	result := r.db.Model(&model.MCPOAuthClientChange{}).
		Where("change_id = ? AND status = ?", changeID, model.MCPClientChangePending).
		Update("status", model.MCPClientChangeApplied)
	return result.RowsAffected == 1, result.Error
}

// InvalidateChangeCAS 使未应用变更永久失效。
func (r *MCPOAuthRepository) InvalidateChangeCAS(requestID string) (bool, error) {
	result := r.db.Model(&model.MCPOAuthClientChange{}).
		Where("approval_request_id = ? AND status = ?", requestID, model.MCPClientChangePending).
		Update("status", model.MCPClientChangeInvalidated)
	return result.RowsAffected == 1, result.Error
}

// SaveClient 保存客户端已批准的生命周期变化。
func (r *MCPOAuthRepository) SaveClient(client *model.MCPOAuthClient) error {
	return r.db.Save(client).Error
}

// CreateAccessToken 只写入 access token 摘要。
func (r *MCPOAuthRepository) CreateAccessToken(token *model.MCPAccessToken) error {
	return r.db.Create(token).Error
}

// FindAccessToken 按 token 摘要查找记录。
func (r *MCPOAuthRepository) FindAccessToken(hash string) (*model.MCPAccessToken, error) {
	var token model.MCPAccessToken
	err := r.db.Where("token_hash = ?", hash).First(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &token, nil
}

// RevokeClientCAS 直接吊销 active 客户端；调用者同时必须写强审计。
func (r *MCPOAuthRepository) RevokeClientCAS(clientID string, now time.Time) (bool, error) {
	result := r.db.Model(&model.MCPOAuthClient{}).
		Where("client_id = ? AND status = ?", clientID, model.MCPClientStatusActive).
		Updates(map[string]any{"status": model.MCPClientStatusRevoked, "revoked_at": now})
	return result.RowsAffected == 1, result.Error
}

// DeleteExpiredTokens 分批清除已经失效且非当前认证路径所需的短期 token。
func (r *MCPOAuthRepository) DeleteExpiredTokens(now time.Time, limit int) (int64, error) {
	if limit < 1 {
		limit = 100
	}
	var ids []uint
	if err := r.db.Model(&model.MCPAccessToken{}).Where("expires_at < ?", now).Order("id asc").Limit(limit).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	result := r.db.Where("id IN ?", ids).Delete(&model.MCPAccessToken{})
	return result.RowsAffected, result.Error
}
