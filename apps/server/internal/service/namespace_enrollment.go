package service

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

type enrollmentContextKey struct{}

// 打开后持有目录句柄，直到数据库执行结果确定。路径由服务端决定，不接收外部文件名。
type enrollmentHandoff struct {
	root *os.Root
	path string
	file os.FileInfo
}

func (handoff *enrollmentHandoff) close() {
	if handoff.root != nil {
		if err := handoff.root.Close(); err != nil {
			slog.Warn("首签交接目录关闭失败，请核对本机文件状态")
		}
	}
}

func (handoff *enrollmentHandoff) rollback() {
	if handoff.file == nil {
		return
	}
	current, err := handoff.root.Lstat(handoff.path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || !os.SameFile(handoff.file, current) {
		slog.Warn("首签交接文件身份已变化，保留现场待核对")
		return
	}
	if err := handoff.root.Remove(handoff.path); err != nil {
		slog.Error("首签失败后清理交接文件失败，请立即核对本机目录")
	}
}

func (handoff *enrollmentHandoff) write(id uint, token string) error {
	const dir = ".beacon-enrollment"
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return apperr.ErrInternal
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return apperr.ErrForbidden
	}
	handoff.root, err = os.OpenRoot(dir)
	if err != nil {
		return apperr.ErrInternal
	}
	pinned, err := handoff.root.Stat(".")
	if err != nil || !os.SameFile(info, pinned) || pinned.Mode().Perm() != 0700 {
		return apperr.ErrForbidden
	}
	handoff.path = fmt.Sprintf("namespace-%d.token", id)
	file, err := handoff.root.OpenFile(handoff.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return apperr.ErrApprovalTargetChanged
	}
	handoff.file, err = file.Stat()
	if err == nil && handoff.file.Mode().Perm() != 0600 {
		err = apperr.ErrForbidden
	}
	if err == nil {
		_, err = file.WriteString(token)
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err != nil || closeErr != nil {
		return apperr.ErrInternal
	}
	return nil
}

func enrollmentTarget(db *gorm.DB, id uint, code string) (model.Namespace, error) {
	var space model.Namespace
	if id == 0 || strings.TrimSpace(code) == "" || auth.MCPProductionModeEnabled() {
		return space, apperr.ErrForbidden
	}
	if err := db.First(&space, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return space, apperr.ErrNamespaceNotFound
		}
		return space, err
	}
	if space.Code != code || space.AccessTokenHash != "" || space.Lifecycle != model.NamespaceLifecycleActive {
		return space, apperr.ErrApprovalTargetChanged
	}
	if err := ensureNamespaceRuntimeActive(&space); err != nil {
		return space, err
	}
	for _, entity := range []any{&model.AgentIdentity{}, &model.Server{}} {
		var count int64
		if err := db.Model(entity).Where("namespace_id = ?", id).Count(&count).Error; err != nil {
			return space, err
		}
		if count != 0 {
			return space, apperr.ErrApprovalTargetChanged
		}
	}
	return space, nil
}

// RequestInitialNamespaceToken 为无凭据且尚未接入过实例的活动空间提交一次首签审批。
func (s *V2ControlPlaneService) RequestInitialNamespaceToken(id uint, code, reason, key string, actor auth.Principal) (ApprovalTicketView, error) {
	if actor.Kind != auth.PrincipalKindMCP || actor.Role != model.MCPClientProfileAutomation || !actor.HasCapability(auth.CapabilityApprovalRequest) || strings.TrimSpace(key) == "" {
		return ApprovalTicketView{}, apperr.ErrForbidden
	}
	if _, err := enrollmentTarget(s.db, id, code); err != nil {
		return ApprovalTicketView{}, err
	}
	payload := baseApprovalPayload(authz.OperationNamespaceEnroll, actor.AuditRef(), "mcp")
	payload["namespaceId"] = id
	payload["confirmationCode"] = code
	return s.requestApproval(authz.OperationNamespaceEnroll, model.TargetTypeNamespace, strconv.FormatUint(uint64(id), 10), key, reason, "mcp", payload, actor)
}

func (s *V2ControlPlaneService) issueInitialNamespaceToken(req authz.ApprovalRequest, permit authz.Permit) error {
	if err := ensurePermit(permit, authz.OperationNamespaceEnroll); err != nil {
		return err
	}
	handoff, ok := s.db.Statement.Context.Value(enrollmentContextKey{}).(*enrollmentHandoff)
	if !ok || handoff == nil {
		return apperr.ErrForbidden
	}
	var payload struct {
		NamespaceID      uint   `json:"namespaceId"`
		ConfirmationCode string `json:"confirmationCode"`
		Operator         string `json:"operator"`
	}
	if err := decodeApprovalPayload(req.Payload, &payload); err != nil {
		return err
	}
	if req.Operation.Resource != model.TargetTypeNamespace || req.Operation.ResourceID != strconv.FormatUint(uint64(payload.NamespaceID), 10) {
		return apperr.ErrForbidden
	}
	space, err := enrollmentTarget(s.db, payload.NamespaceID, payload.ConfirmationCode)
	if err != nil {
		return err
	}
	token, err := newAccessToken()
	if err != nil {
		return apperr.ErrInternal
	}
	// 条件更新与资格检查使用同一个事务，最后再核对是否已经出现身份或实例。
	changed := s.db.Model(&model.Namespace{}).
		Where("id = ? AND code = ? AND lifecycle = ? AND COALESCE(access_token_hash,'') = ''", space.ID, space.Code, model.NamespaceLifecycleActive).
		Where("NOT EXISTS (?)", s.db.Model(&model.AgentIdentity{}).Select("1").Where("namespace_id = ?", space.ID)).
		Where("NOT EXISTS (?)", s.db.Model(&model.Server{}).Select("1").Where("namespace_id = ?", space.ID)).
		Update("access_token_hash", tokenHash(token))
	if changed.Error != nil {
		return changed.Error
	}
	if changed.RowsAffected != 1 {
		return apperr.ErrApprovalTargetChanged
	}
	if err = handoff.write(space.ID, token); err != nil {
		return err
	}
	return createAudit(s.db, model.AuditLog{NamespaceCode: space.Code, Operator: payload.Operator, Action: authz.OperationNamespaceEnroll, TargetType: model.TargetTypeNamespace, TargetRef: space.Code, Detail: auditJSON(map[string]string{"requestId": req.RequestID}), Result: model.ResultOK, ClientIP: "mcp"})
}
