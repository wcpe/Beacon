package service

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// reverseFetchTaskComment 是受管任务 ingest 落库的版本 / 审计注释（FR-58）。
const reverseFetchTaskComment = "在线实例反向抓取（受管任务）"

// ScanFile 是扫描清单的单个文件元信息（FR-58，无内容）：path + size + UTF-8 文本判定 + 是否超单文件阈值。
type ScanFile struct {
	Path          string `json:"path"`
	Size          int64  `json:"size"`
	IsText        bool   `json:"isText"`
	OverThreshold bool   `json:"overThreshold"`
}

// scanManifest 是落库 manifest TEXT 的结构（FR-58）：清单总览 + 逐文件元信息。
type scanManifest struct {
	TotalFiles int        `json:"totalFiles"`
	TotalBytes int64      `json:"totalBytes"`
	Skipped    int        `json:"skipped"`
	Files      []ScanFile `json:"files"`
}

// ReverseFetchTaskService 编排反向抓取受管任务（FR-58，见 ADR-0037）：建任务 + 单实例互斥、
// scan 回传存清单、submit 编排（校验选定 / 超阈值确认）、ingest 复用 FileService.Import 落库、取消、过期。
// 任务是真源、agent_command 是其执行手段；命令通道（SSE 唤醒 + 落库 + CAS）复用既有原语。
type ReverseFetchTaskService struct {
	db         *gorm.DB
	taskRepo   *repository.ReverseFetchTaskRepository
	cmdRepo    *repository.AgentCommandRepository
	fileSvc    *FileService
	auditRepo  *repository.AuditLogRepository
	settings   *SettingsService // 单文件上限从设置 store 读、热生效（FR-61）
	notifier   CommandNotifier
	reversible FetchReversibleRecorder // 可选，ingest 落库后记 fetch 可逆账目（FR-116，未注入即不可撤回）
	approval   *ApprovalService
	grants     *SensitiveAccessGrantService
}

// FetchReversibleRecorder 是"记一条 fetch 可逆账目"的窄接口（由 ReversibleOperationService 实现，可选注入；
// 未注入即 ingest 不可撤回，FR-116）。fetch 反向快照在落库后才齐全，故 ingest 事务提交后补记（best-effort）。
type FetchReversibleRecorder interface {
	RecordFetch(p RecordFetchParams) error
}

// NewReverseFetchTaskService 构造服务（settings 提供热改的反向抓取单文件上限）。
func NewReverseFetchTaskService(db *gorm.DB, taskRepo *repository.ReverseFetchTaskRepository,
	cmdRepo *repository.AgentCommandRepository, fileSvc *FileService, auditRepo *repository.AuditLogRepository,
	settings *SettingsService) *ReverseFetchTaskService {
	return &ReverseFetchTaskService{db: db, taskRepo: taskRepo, cmdRepo: cmdRepo, fileSvc: fileSvc, auditRepo: auditRepo, settings: settings}
}

// SetNotifier 注入命令待办唤醒器（启动时装配；未注入则建命令后不主动唤醒）。
func (s *ReverseFetchTaskService) SetNotifier(n CommandNotifier) { s.notifier = n }

// SetReversibleRecorder 注入 fetch 可逆账目记账器（启动时装配；未注入则 ingest 不可撤回，FR-116）。
func (s *ReverseFetchTaskService) SetReversibleRecorder(r FetchReversibleRecorder) { s.reversible = r }

// SetApprovalService 注入反向抓取扫描与提交的统一审批入口。
func (s *ReverseFetchTaskService) SetApprovalService(approval *ApprovalService) {
	s.approval = approval
}

// SetSensitiveAccessGrants 注入提交回传正文的一次性访问授权服务。
func (s *ReverseFetchTaskService) SetSensitiveAccessGrants(grants *SensitiveAccessGrantService) {
	s.grants = grants
}

// CreateScanTask 由 admin 触发受管反向抓取：互斥查 → 事务内建任务(scanning) + 下发 scan 命令(pending) + 审计 →
// 提交后唤醒目标 agent SSE。已有非终态任务 → ErrReverseFetchTaskActive(409)。返回任务（含 id）。
func (s *ReverseFetchTaskService) CreateScanTask(_, _, _, _, _, _, _ string) (*model.ReverseFetchTask, error) {
	return nil, apperr.ErrForbidden
}

// RequestCreateScanApproval 冻结扫描目标，批准后才创建受管任务与扫描命令。
func (s *ReverseFetchTaskService) RequestCreateScanApproval(ns, serverID, scope, group, target, reason, idempotencyKey, operator, clientIP string, principal auth.Principal) (ApprovalTicketView, error) {
	if s == nil || s.approval == nil {
		// 装配缺失是服务端问题，不把故障甩给调用方（此前与参数错误混用同一 400）。
		return ApprovalTicketView{}, apperr.ErrInternal
	}
	if ns == "" || serverID == "" || reason == "" || idempotencyKey == "" {
		return ApprovalTicketView{}, apperr.ErrInvalidParam
	}
	req, err := s.approval.Request(authz.Operation{Kind: authz.OperationAgentCommandReverseScan, Resource: "reverse-fetch-task", ResourceID: ns + "/" + serverID, IdempotencyKey: idempotencyKey, Reason: reason}, map[string]any{"namespace": ns, "serverId": serverID, "scope": scope, "group": group, "target": target, "operator": operator, "clientIP": clientIP}, principal, clientIP)
	if err != nil {
		return ApprovalTicketView{}, err
	}
	return ApprovalTicketView{ApprovalRequestID: req.RequestID, Status: req.Status, OperationKey: req.OperationKey}, nil
}

// applyCreateScanTaskInTx 仅由审批适配器在领域事务内创建任务、命令与审计。
func (s *ReverseFetchTaskService) applyCreateScanTaskInTx(tx *gorm.DB, ns, serverID, scope, group, target, operator, clientIP string) (*model.ReverseFetchTask, error) {
	if ns == "" || serverID == "" || operator == "" {
		return nil, apperr.ErrInvalidParam
	}
	// 反向抓取只落 group / server 两层（沿 FR-39）：空目标先挡，完整归一校验在落库时的 normalizeScope。
	if scope != model.ScopeGroup && scope != model.ScopeServer {
		return nil, apperr.ErrInvalidScope
	}
	if group == "" || (scope == model.ScopeServer && target == "") {
		return nil, apperr.ErrInvalidScope
	}

	task := &model.ReverseFetchTask{
		NamespaceCode: ns, ServerID: serverID,
		Scope: scope, GroupCode: group, ScopeTarget: target,
		Status: model.ReverseFetchTaskScanning, Operator: operator,
	}
	scanPayload, _ := json.Marshal(ingestPayload{Mode: model.IngestModeScan, Scope: scope, Group: group, Target: target})
	cmd := &model.AgentCommand{
		NamespaceCode: ns, ServerID: serverID,
		Type: model.CommandTypeIngestPlugins, Payload: string(scanPayload),
		Status: model.CommandStatusPending, Operator: operator,
	}

	active, err := s.taskRepo.WithTx(tx).FindActiveByServer(ns, serverID)
	if err != nil {
		return nil, err
	}
	if active != nil {
		return nil, reverseFetchActiveErr(active)
	}
	if err := s.taskRepo.WithTx(tx).Create(task); err != nil {
		return nil, s.reloadActiveOnConflict(err, ns, serverID)
	}
	if err := s.cmdRepo.WithTx(tx).Create(cmd); err != nil {
		return nil, err
	}
	if err := s.taskRepo.WithTx(tx).SetScanCommandID(task.ID, cmd.ID); err != nil {
		return nil, err
	}
	if err := s.auditRepo.WithTx(tx).Create(&model.AuditLog{
		NamespaceCode: ns,
		Operator:      operator, Action: model.ActionFileReverseFetchScan,
		TargetType: model.TargetTypeReverseFetchTask, TargetRef: fmt.Sprintf("%d", task.ID),
		// 用 json.Marshal 而非 `%q` 拼接：scope/group/target 均为外部可控文本，Go 的 %q 对控制字符
		// 输出 `\x01`，JSON 不允许 `\x` 转义，会静默写出非法 detail（issue #144）。
		Detail: auditJSON(map[string]any{"taskId": task.ID, "commandId": cmd.ID, "scope": scope, "group": group, "target": target}),
		Result: model.ResultOK, ClientIP: clientIP,
	}); err != nil {
		return nil, err
	}
	task.ScanCommandID = cmd.ID
	return task, nil
}

// ReceiveScan 接收 agent 回传的扫描清单（mode=scan）：命令须属某 scanning 任务、且该命令归属正是回传的这台 agent
// → 存 manifest + 计数、任务→pending-review、命令→done。scan 永不因任何超限文件失败（无内容、不受上限约束）。
func (s *ReverseFetchTaskService) ReceiveScan(identity agentauth.Identity, commandID uint, files []ScanFile, _ string) error {
	cmd, task, err := s.requireTaskForCommand(commandID, model.IngestModeScan, model.ReverseFetchTaskScanning)
	if err != nil {
		return err
	}
	// 归属校验必须在写 manifest 之前：清单会写进任务真源并决定后续可选集，
	// 不比对归属则任一 agent 都能凭枚举到的 commandId 覆盖别人的扫描结果、劫持后续提交范围。
	// requireTaskForCommand 只校验命令类型 / 状态与任务阶段，不看调用方是谁。
	if !commandBelongsToAgent(cmd, identity) {
		return apperr.ErrCommandNotFound
	}

	// 单文件上限从设置 store 读、热生效（FR-61）：用该上限 + agent 上报 size 重算 overThreshold，
	// 不信 agent 自报的 overThreshold 标记（防 agent 按旧/错阈值标记）。
	maxFileBytes := int64(s.settings.GetInt(SettingReverseFetchMaxFileBytes))
	var totalBytes int64
	overThreshold := 0
	recomputed := make([]ScanFile, 0, len(files))
	for _, f := range files {
		totalBytes += f.Size
		over := f.Size > maxFileBytes
		if over {
			overThreshold++
		}
		f.OverThreshold = over // 以控制面按设置重算的标记覆盖 agent 自报值
		recomputed = append(recomputed, f)
	}
	files = recomputed
	manifest := scanManifest{TotalFiles: len(files), TotalBytes: totalBytes, Skipped: 0, Files: files}
	manifestJSON, merr := json.Marshal(manifest)
	if merr != nil {
		return apperr.ErrInternal
	}

	ok, err := s.taskRepo.SaveManifest(task.ID, string(manifestJSON), len(files), overThreshold, 0)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.ErrReverseFetchTaskState // 被并发迁移，非 scanning
	}
	if _, e := s.cmdRepo.UpdateStatus(cmd.ID, model.CommandStatusFetched, model.CommandStatusDone,
		fmt.Sprintf(`{"taskId":%d,"files":%d}`, task.ID, len(files))); e != nil {
		slog.Warn("扫描命令置 done 失败（清单已落库）", "commandId", cmd.ID, "原因", e)
	}
	slog.Info("反向抓取扫描清单已落库", "taskId", task.ID, "commandId", cmd.ID,
		"files", len(files), "overThreshold", overThreshold)
	return nil
}

// Submit 提交选定集（FR-58）：任务须 pending-review；校验选定（超阈值文件须确认、文件数兜底）→
// 事务内存 selectedPaths + 下发 submit 命令(pending) + 任务→fetching + 审计 → 提交后唤醒。
func (s *ReverseFetchTaskService) Submit(_ uint, _ []string, _ bool, _, _ string) (*model.ReverseFetchTask, error) {
	return nil, apperr.ErrForbidden
}

// RequestSubmitApproval 规范化选定路径并冻结当前 manifest 哈希，批准后才下发提交命令。
func (s *ReverseFetchTaskService) RequestSubmitApproval(taskID uint, selectedPaths []string, confirmOverThreshold bool, reason, idempotencyKey, operator, clientIP string, principal auth.Principal) (ApprovalTicketView, error) {
	if s == nil || s.approval == nil {
		// 装配缺失是服务端问题，不把故障甩给调用方（此前与参数错误混用同一 400）。
		return ApprovalTicketView{}, apperr.ErrInternal
	}
	if taskID == 0 || reason == "" || idempotencyKey == "" || operator == "" {
		return ApprovalTicketView{}, apperr.ErrInvalidParam
	}
	task, err := s.requireTask(taskID)
	if err != nil {
		return ApprovalTicketView{}, err
	}
	if task.Status != model.ReverseFetchTaskPendingReview {
		return ApprovalTicketView{}, apperr.ErrReverseFetchTaskState
	}
	clean, err := normalizeReverseFetchSelection(task.Manifest, selectedPaths, confirmOverThreshold)
	if err != nil {
		return ApprovalTicketView{}, err
	}
	manifestHash := fmt.Sprintf("%x", sha256.Sum256([]byte(task.Manifest)))
	req, err := s.approval.Request(authz.Operation{Kind: authz.OperationAgentCommandReverseSubmit, Resource: "reverse-fetch-task", ResourceID: fmt.Sprint(taskID), IdempotencyKey: idempotencyKey, Reason: reason}, map[string]any{"taskId": taskID, "manifestHash": manifestHash, "selectedPaths": clean, "confirmOverThreshold": confirmOverThreshold, "operator": operator, "clientIP": clientIP}, principal, clientIP)
	if err != nil {
		return ApprovalTicketView{}, err
	}
	return ApprovalTicketView{ApprovalRequestID: req.RequestID, Status: req.Status, OperationKey: req.OperationKey}, nil
}

// applySubmitInTx 仅由审批适配器在领域事务内重验冻结清单后下发提交命令。
func (s *ReverseFetchTaskService) applySubmitInTx(tx *gorm.DB, taskID uint, manifestHash string, selectedPaths []string, confirmOverThreshold bool, operator, clientIP string) (*model.ReverseFetchTask, error) {
	if operator == "" {
		return nil, apperr.ErrInvalidParam
	}
	task, err := s.taskRepo.WithTx(tx).GetByID(taskID)
	if err != nil {
		return nil, err
	}
	if task.Status != model.ReverseFetchTaskPendingReview {
		return nil, apperr.ErrReverseFetchTaskState
	}
	if fmt.Sprintf("%x", sha256.Sum256([]byte(task.Manifest))) != manifestHash {
		return nil, apperr.ErrApprovalTargetChanged
	}
	clean, verr := normalizeReverseFetchSelection(task.Manifest, selectedPaths, confirmOverThreshold)
	if verr != nil {
		return nil, verr
	}

	selectedJSON, _ := json.Marshal(clean)
	submitPayload, _ := json.Marshal(ingestPayload{
		Mode: model.IngestModeSubmit, Scope: task.Scope, Group: task.GroupCode, Target: task.ScopeTarget,
		SelectedPaths: clean,
	})
	cmd := &model.AgentCommand{
		NamespaceCode: task.NamespaceCode, ServerID: task.ServerID,
		Type: model.CommandTypeIngestPlugins, Payload: string(submitPayload),
		Status: model.CommandStatusPending, Operator: operator,
	}
	if err := s.cmdRepo.WithTx(tx).Create(cmd); err != nil {
		return nil, err
	}
	ok, err := s.taskRepo.WithTx(tx).SaveSelected(task.ID, string(selectedJSON), len(clean), cmd.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.ErrReverseFetchTaskState
	}
	if err := s.auditRepo.WithTx(tx).Create(&model.AuditLog{
		NamespaceCode: task.NamespaceCode,
		Operator:      operator, Action: model.ActionFileReverseFetchSubmit,
		TargetType: model.TargetTypeReverseFetchTask, TargetRef: fmt.Sprintf("%d", task.ID),
		Detail: fmt.Sprintf(`{"taskId":%d,"commandId":%d,"selected":%d}`, task.ID, cmd.ID, len(clean)),
		Result: model.ResultOK, ClientIP: clientIP,
	}); err != nil {
		return nil, err
	}
	task.Status = model.ReverseFetchTaskFetching
	task.SelectedCount = len(clean)
	task.SubmitCommandID = cmd.ID
	return task, nil
}

func normalizeReverseFetchSelection(manifest string, selectedPaths []string, confirmOverThreshold bool) ([]string, error) {
	if len(selectedPaths) == 0 {
		return nil, apperr.ErrInvalidParam
	}
	if len(selectedPaths) > MaxImportFiles {
		return nil, apperr.ErrTooManyFiles
	}
	byPath, err := parseManifestByPath(manifest)
	if err != nil {
		return nil, err
	}
	return validateSelected(selectedPaths, byPath, confirmOverThreshold)
}

// ReceiveSubmitIngest 接收 agent 回传的选定集内容（mode=submit）：命令须属某 fetching 任务 →
// 逐文件查目标是否已有版本（FindByIdentity）：**无冲突**沿原路 ingesting → Import 落库 → done；
// **有冲突**（FR-59）暂存全部回传内容到 submit_content + 记冲突 path 集 → 任务进 conflict-review（不落库）。
func (s *ReverseFetchTaskService) ReceiveSubmitIngest(commandID uint, files []ImportFile, clientIP string) (*ImportResult, error) {
	cmd, task, err := s.requireTaskForCommand(commandID, model.IngestModeSubmit, model.ReverseFetchTaskFetching)
	if err != nil {
		return nil, err
	}
	// 入库前再校验（双保险）：非空、文件数 / 总量上限、排除 .jar（单文件大小 / path 安全交 Import 兜底）。
	if verr := validateIngestFiles(files); verr != nil {
		s.failTask(task, cmd, verr.Error())
		return nil, verr
	}

	// FR-59 冲突检测：逐文件查目标层是否已有版本，有则进冲突审核分路（暂存不落库）。
	conflicts, cerr := s.detectConflicts(task, files)
	if cerr != nil {
		s.failTask(task, cmd, cerr.Error())
		return nil, cerr
	}
	if len(conflicts) > 0 {
		return nil, s.enterConflictReview(task, cmd, files, conflicts)
	}
	// 提交命令无冲突时没有可返回的审核正文；撤销审批期创建的待授权。
	s.revokeSubmitGrant(cmd.ID)

	// 无冲突：沿 FR-58 原路 fetching→ingesting（落库中）。
	if ok, e := s.taskRepo.UpdateStatus(task.ID, model.ReverseFetchTaskFetching, model.ReverseFetchTaskIngesting); e != nil {
		return nil, e
	} else if !ok {
		return nil, apperr.ErrReverseFetchTaskState
	}

	result, ierr := s.fileSvc.applyImport(ImportFilesParams{
		Namespace: task.NamespaceCode, Group: task.GroupCode,
		ScopeLevel: task.Scope, ScopeTarget: task.ScopeTarget,
		Files: files, Operator: cmd.Operator, Comment: reverseFetchTaskComment, ClientIP: clientIP,
	})
	if ierr != nil {
		// ingesting → failed（已离开 fetching，按 ingesting 前态终结）。
		s.failTaskFrom(task, model.ReverseFetchTaskIngesting, cmd, ierr.Error())
		return nil, ierr
	}

	now := time.Now().UTC()
	if ok, e := s.taskRepo.MarkTerminal(task.ID, model.ReverseFetchTaskIngesting, model.ReverseFetchTaskDone,
		fmt.Sprintf(`{"files":%d,"created":%d,"updated":%d}`, len(files), result.Created, result.Updated), false, now); e != nil {
		return nil, e
	} else if !ok {
		return nil, apperr.ErrReverseFetchTaskState
	}
	if _, e := s.cmdRepo.UpdateStatus(cmd.ID, model.CommandStatusFetched, model.CommandStatusDone,
		fmt.Sprintf(`{"taskId":%d,"files":%d}`, task.ID, len(files))); e != nil {
		slog.Warn("提交命令置 done 失败（已落库）", "commandId", cmd.ID, "原因", e)
	}
	if e := s.auditRepo.Create(&model.AuditLog{
		NamespaceCode: task.NamespaceCode,
		Operator:      cmd.Operator, Action: model.ActionFileReverseFetchIngest,
		TargetType: model.TargetTypeReverseFetchTask, TargetRef: fmt.Sprintf("%d", task.ID),
		Detail: fmt.Sprintf(`{"taskId":%d,"files":%d,"created":%d,"updated":%d}`,
			task.ID, len(files), result.Created, result.Updated),
		Result: model.ResultOK, ClientIP: clientIP,
	}); e != nil {
		slog.Warn("反向抓取入库审计写入失败（已落库）", "taskId", task.ID, "原因", e)
	}
	s.recordFetchReversible(task, result, cmd.Operator)
	slog.Info("反向抓取受管任务入库完成", "taskId", task.ID, "commandId", cmd.ID,
		"files", len(files), "created", result.Created, "updated", result.Updated)
	return result, nil
}

// recordFetchReversible 在 ingest 落库成功后补记一条 fetch 可逆账目（FR-116，best-effort）：
// fetch 反向快照（被新建 / 被覆盖项 id + 覆盖前版本）在落库后才齐全，故事务后补记；
// 落库失败仅 WARN 不阻断——账目缺失只致该次不可撤回，不损正向 ingest 结果。空 ingest（0 created/updated）不记账。
func (s *ReverseFetchTaskService) recordFetchReversible(task *model.ReverseFetchTask, result *ImportResult, operator string) {
	if s.reversible == nil || result == nil {
		return
	}
	if err := s.reversible.RecordFetch(RecordFetchParams{
		Namespace: task.NamespaceCode, Scope: task.Scope, ScopeTarget: task.ScopeTarget,
		TaskID: task.ID, CreatedIDs: result.CreatedIDs, UpdatedItems: result.UpdatedItems,
		ForwardRef: fmt.Sprintf("%d", task.ID),
		Summary:    fmt.Sprintf("反向抓取入库 %s @ %s（新建 %d、覆盖 %d）", task.GroupCode, task.Scope, result.Created, result.Updated),
		Operator:   operator,
	}); err != nil {
		slog.Warn("记反向抓取可逆账目失败（已落库，本次将不可撤回）", "taskId", task.ID, "原因", err)
	}
}

// reverseFetchErrorMaxLen 是回传失败原因落库前的截断上限（对齐 last_error 列 VARCHAR(512)，留余量防超列宽）。
const reverseFetchErrorMaxLen = 480

// ReceiveError 接收 agent 回传的 scan/submit 执行错误（FR-87）：据命令反查所属任务（scan→scanning / submit→fetching），
// 把任务 CAS 转 failed、写 lastError、命令转 failed、记审计 file.reverse-fetch-error。
// 命令须存在、fetched、mode 为 scan 或 submit，且归属正是回传的这台 agent；
// 任务须处对应非终态（否则 404/409，幂等：重复回传不二次终结）。
func (s *ReverseFetchTaskService) ReceiveError(identity agentauth.Identity, commandID uint, reason, clientIP string) error {
	cmd, err := s.cmdRepo.FindByID(commandID)
	if err != nil {
		return err
	}
	if cmd == nil || cmd.Type != model.CommandTypeIngestPlugins || cmd.Status != model.CommandStatusFetched {
		return apperr.ErrCommandNotFound
	}
	// 归属校验必须在终结任务之前：本条路径会把任务直接打成 failed，
	// 不比对归属则任一 agent 都能凭枚举到的 commandId 终结别人的任务（定向 DoS）并伪造失败成因。
	if !commandBelongsToAgent(cmd, identity) {
		return apperr.ErrCommandNotFound
	}
	var payload ingestPayload
	if json.Unmarshal([]byte(cmd.Payload), &payload) != nil {
		return apperr.ErrCommandNotFound
	}
	// 据命令 mode 定其所属任务的预期非终态：scan→scanning、submit→fetching；其它 mode 不接错误回传。
	expectStatus := ""
	switch payload.Mode {
	case model.IngestModeScan:
		expectStatus = model.ReverseFetchTaskScanning
	case model.IngestModeSubmit:
		expectStatus = model.ReverseFetchTaskFetching
	default:
		return apperr.ErrCommandNotFound
	}
	task, err := s.findTaskByCommand(commandID, payload.Mode)
	if err != nil {
		return err
	}
	if task == nil || task.Status != expectStatus {
		return apperr.ErrReverseFetchTaskState // 任务不存在 / 已被并发终结，幂等拒（不误终结无关任务）
	}

	lastErr := sanitizeReverseFetchError(reason)
	ok, err := s.taskRepo.MarkFailedWithError(task.ID, expectStatus, lastErr, time.Now().UTC())
	if err != nil {
		return err
	}
	if !ok {
		return apperr.ErrReverseFetchTaskState // 被并发迁移
	}
	if _, e := s.cmdRepo.UpdateStatus(cmd.ID, model.CommandStatusFetched, model.CommandStatusFailed,
		// 用 json.Marshal 而非 `%q` 拼接：error 为 agent 回传文本，可能含控制字符，
		// Go 的 %q 会输出 JSON 不允许的 `\x01` 转义（issue #144 同类缺陷）。
		auditJSON(map[string]any{"taskId": task.ID, "error": lastErr})); e != nil {
		slog.Warn("命令置 failed 失败（任务已记错误）", "commandId", cmd.ID, "原因", e)
	}
	if payload.Mode == model.IngestModeSubmit {
		s.revokeSubmitGrant(cmd.ID)
	}
	if e := s.auditRepo.Create(&model.AuditLog{
		NamespaceCode: task.NamespaceCode,
		Operator:      cmd.Operator, Action: model.ActionFileReverseFetchError,
		TargetType: model.TargetTypeReverseFetchTask, TargetRef: fmt.Sprintf("%d", task.ID),
		Detail: auditJSON(map[string]any{"taskId": task.ID, "commandId": cmd.ID, "mode": payload.Mode}),
		Result: model.ResultFail, ClientIP: clientIP,
	}); e != nil {
		slog.Warn("反向抓取错误回传审计写入失败（任务已记错误）", "taskId", task.ID, "原因", e)
	}
	slog.Warn("反向抓取受管任务因 agent 回传错误转失败", "taskId", task.ID, "commandId", cmd.ID,
		"mode", payload.Mode, "lastError", lastErr)
	return nil
}

// sanitizeReverseFetchError 归一回传错误文本：空则给默认文案、超长截断（防超 last_error 列宽）。
func sanitizeReverseFetchError(reason string) string {
	r := strings.TrimSpace(reason)
	if r == "" {
		return "agent 执行失败（未提供原因）"
	}
	if len(r) > reverseFetchErrorMaxLen {
		return r[:reverseFetchErrorMaxLen]
	}
	return r
}

// Cancel 人工取消非终态任务 → cancelled（清空清单瞬态 + 审计）。终态任务 → ErrReverseFetchTaskState。
func (s *ReverseFetchTaskService) Cancel(taskID uint, operator, clientIP string) (*model.ReverseFetchTask, error) {
	if operator == "" {
		return nil, apperr.ErrInvalidParam
	}
	task, err := s.requireTask(taskID)
	if err != nil {
		return nil, err
	}
	if model.IsReverseFetchTaskTerminal(task.Status) {
		return nil, apperr.ErrReverseFetchTaskState
	}
	now := time.Now().UTC()
	// 状态比较、瞬态清理与审计必须整笔提交；审计失败不能释放任务互斥资格。
	err = s.db.Transaction(func(tx *gorm.DB) error {
		ok, e := s.taskRepo.WithTx(tx).MarkTerminal(task.ID, task.Status, model.ReverseFetchTaskCancelled, "已取消", true, now)
		if e != nil {
			return e
		}
		if !ok {
			return apperr.ErrReverseFetchTaskState // 并发已终结
		}
		return s.auditRepo.WithTx(tx).Create(&model.AuditLog{
			NamespaceCode: task.NamespaceCode,
			Operator:      operator, Action: model.ActionFileReverseFetchCancel,
			TargetType: model.TargetTypeReverseFetchTask, TargetRef: fmt.Sprintf("%d", task.ID),
			Detail: auditJSON(map[string]any{"taskId": task.ID, "from": task.Status}),
			Result: model.ResultOK, ClientIP: clientIP,
		})
	})
	if err != nil {
		return nil, err
	}
	slog.Info("反向抓取受管任务已取消", "taskId", task.ID, "from", task.Status, "operator", operator)
	task.Status = model.ReverseFetchTaskCancelled
	return task, nil
}

// Get 取任务详情（任意状态，供任务台 / 进度轮询）。
func (s *ReverseFetchTaskService) Get(taskID uint) (*model.ReverseFetchTask, error) {
	return s.requireTask(taskID)
}

// ListFailed 按终结时间查询失败任务摘要，返回限条前总数。
func (s *ReverseFetchTaskService) ListFailed(from, to time.Time, limit int) ([]model.ReverseFetchTask, int64, error) {
	return s.taskRepo.ListFailed(from, to, limit)
}

// List 列出任务（ns / serverId / status 过滤，最新在前）。
func (s *ReverseFetchTaskService) List(ns, serverID, status string) ([]model.ReverseFetchTask, error) {
	return s.taskRepo.List(ns, serverID, status)
}

// ExpireStale 把陈旧非终态任务标 expired 并清空清单瞬态（由后台清理器周期触发）。
func (s *ReverseFetchTaskService) ExpireStale(before time.Time) (int64, error) {
	return s.taskRepo.ExpireStale(before, time.Now().UTC())
}

// requireTask 取任务、不存在即 ErrReverseFetchTaskNotFound。
func (s *ReverseFetchTaskService) requireTask(taskID uint) (*model.ReverseFetchTask, error) {
	task, err := s.taskRepo.GetByID(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, apperr.ErrReverseFetchTaskNotFound
	}
	return task, nil
}

// requireTaskForCommand 校验回传命令属某受管任务的指定阶段：命令须存在 + fetched + 指定 mode；
// 其引用任务须存在 + 处指定状态。返回命令与任务。
func (s *ReverseFetchTaskService) requireTaskForCommand(commandID uint, mode, taskStatus string) (*model.AgentCommand, *model.ReverseFetchTask, error) {
	cmd, err := s.cmdRepo.FindByID(commandID)
	if err != nil {
		return nil, nil, err
	}
	if cmd == nil || cmd.Type != model.CommandTypeIngestPlugins {
		return nil, nil, apperr.ErrCommandNotFound
	}
	if cmd.Status != model.CommandStatusFetched {
		return nil, nil, apperr.ErrCommandNotFound // 已完成 / 失败 / 过期 / 未拉取，均不可回传
	}
	var payload ingestPayload
	if json.Unmarshal([]byte(cmd.Payload), &payload) != nil || payload.Mode != mode {
		return nil, nil, apperr.ErrCommandNotFound
	}
	task, err := s.findTaskByCommand(commandID, mode)
	if err != nil {
		return nil, nil, err
	}
	if task == nil || task.Status != taskStatus {
		return nil, nil, apperr.ErrReverseFetchTaskState
	}
	return cmd, task, nil
}

// findTaskByCommand 据命令 id + 阶段反查所属任务（scan 命令在 scan_command_id、submit 命令在 submit_command_id）。
func (s *ReverseFetchTaskService) findTaskByCommand(commandID uint, mode string) (*model.ReverseFetchTask, error) {
	var t model.ReverseFetchTask
	col := "scan_command_id"
	if mode == model.IngestModeSubmit {
		col = "submit_command_id"
	}
	err := s.db.Where(col+" = ?", commandID).First(&t).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

// failTask 把任务从其当前态、命令从 fetched 一并终结为 failed（best-effort，记因摘要）。
func (s *ReverseFetchTaskService) failTask(task *model.ReverseFetchTask, cmd *model.AgentCommand, reason string) {
	s.failTaskFrom(task, task.Status, cmd, reason)
}

// failTaskFrom 把任务从指定前态终结为 failed、命令置 failed（best-effort）。
func (s *ReverseFetchTaskService) failTaskFrom(task *model.ReverseFetchTask, expect string, cmd *model.AgentCommand, reason string) {
	if _, e := s.taskRepo.MarkTerminal(task.ID, expect, model.ReverseFetchTaskFailed, reason, true, time.Now().UTC()); e != nil {
		slog.Warn("标记反向抓取任务失败态出错", "taskId", task.ID, "原因", e)
	}
	if _, e := s.cmdRepo.UpdateStatus(cmd.ID, model.CommandStatusFetched, model.CommandStatusFailed,
		auditJSON(map[string]any{"error": reason})); e != nil {
		slog.Warn("标记命令失败态出错", "commandId", cmd.ID, "原因", e)
	}
	s.revokeSubmitGrant(cmd.ID)
}

// revokeSubmitGrant 撤销尚未形成可消费正文的提交授权；无授权的测试编排不受影响。
func (s *ReverseFetchTaskService) revokeSubmitGrant(commandID uint) {
	if s.grants == nil {
		return
	}
	if err := s.grants.RevokePendingCommand(commandID); err != nil {
		slog.Warn("撤销反向抓取提交正文授权失败", "commandId", commandID, "原因", err)
	}
}

// reloadActiveOnConflict 在建任务事务命中 active 哨兵唯一键冲突时，重查活跃任务返回活跃冲突错误（并发兜底）。
// 非唯一键冲突则原样让调用方返回原错误（返回 nil）。
func (s *ReverseFetchTaskService) reloadActiveOnConflict(err error, ns, serverID string) error {
	if !errors.Is(err, gorm.ErrDuplicatedKey) {
		return nil
	}
	active, e := s.taskRepo.FindActiveByServer(ns, serverID)
	if e != nil {
		return e
	}
	if active != nil {
		return reverseFetchActiveErr(active)
	}
	return apperr.ErrReverseFetchTaskActive
}

// reverseFetchActiveErr 构造带活跃任务 id / 状态提示的活跃冲突错误（引导先完成或取消）。
func reverseFetchActiveErr(active *model.ReverseFetchTask) error {
	return &apperr.Error{
		Code:    apperr.ErrReverseFetchTaskActive.Code,
		Status:  apperr.ErrReverseFetchTaskActive.Status,
		Message: fmt.Sprintf("该实例已有活跃反向抓取任务（id=%d, status=%s），请先完成或取消", active.ID, active.Status),
	}
}

// parseManifestByPath 解析任务 manifest TEXT 为 path→ScanFile 映射（供 submit 校验选定 path）。
func parseManifestByPath(manifest string) (map[string]ScanFile, error) {
	if strings.TrimSpace(manifest) == "" {
		return nil, apperr.ErrReverseFetchTaskState // 清单已清空（过期）/ 未到，不能提交
	}
	var m scanManifest
	if json.Unmarshal([]byte(manifest), &m) != nil {
		return nil, apperr.ErrInternal
	}
	byPath := make(map[string]ScanFile, len(m.Files))
	for _, f := range m.Files {
		byPath[f.Path] = f
	}
	return byPath, nil
}

// validateSelected 校验选定 path 子集：须在清单内、非 jar；超阈值文件须 confirm 才纳入（否则收集后整体拒、列出）。
// 返回去重后的选定集；任一不合法即整次拒（不下发命令）。
func validateSelected(selected []string, byPath map[string]ScanFile, confirm bool) ([]string, error) {
	seen := make(map[string]struct{}, len(selected))
	clean := make([]string, 0, len(selected))
	var notInManifest, unconfirmedOver []string
	for _, p := range selected {
		cleanPath, err := normalizePath(p)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[cleanPath]; dup {
			continue
		}
		seen[cleanPath] = struct{}{}
		f, ok := byPath[cleanPath]
		if !ok {
			notInManifest = append(notInManifest, cleanPath)
			continue
		}
		if strings.HasSuffix(strings.ToLower(cleanPath), ".jar") {
			return nil, apperr.ErrInvalidPath // 清单本不含 jar；防御性兜底
		}
		if f.OverThreshold && !confirm {
			unconfirmedOver = append(unconfirmedOver, cleanPath)
			continue
		}
		clean = append(clean, cleanPath)
	}
	if len(notInManifest) > 0 {
		return nil, apperr.ErrInvalidParam // 选定 path 不在扫描清单内
	}
	if len(unconfirmedOver) > 0 {
		return nil, overThresholdNotConfirmedErr(unconfirmedOver)
	}
	if len(clean) == 0 {
		return nil, apperr.ErrInvalidParam
	}
	return clean, nil
}

// overThresholdNotConfirmedErr 构造列出未确认超阈值文件的 400 错误（只拒该文件、提示需确认）。
func overThresholdNotConfirmedErr(paths []string) error {
	return &apperr.Error{
		Code:    apperr.ErrOverThresholdNotConfirmed.Code,
		Status:  apperr.ErrOverThresholdNotConfirmed.Status,
		Message: fmt.Sprintf("选定集含超单文件阈值的文件，须显式确认才能纳入：%s", strings.Join(paths, ", ")),
	}
}
