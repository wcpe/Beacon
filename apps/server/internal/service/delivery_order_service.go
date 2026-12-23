package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
)

// 变更单入参默认值（spec §3.1；与 devmock 创建默认一致）。
const (
	defaultChangeObserveWindowSec       = 120
	defaultChangeActivateTimeoutSec     = 300
	defaultChangeFailureRatePercent     = 20
	defaultChangeUnhealthyRatePercent   = 30
	changeOrderTimeBoundSecMax          = 86400
	changeOrderTargetPageDefault        = 50
	changeOrderListPageDefault          = 20
	changeOrderPageSizeMax              = 500
	changeOrderDiffChunkServers         = 100
	changeOrderDefaultBatchSizesEncoded = "[10,30,60]"
)

// deliverySettings 是交付域对运维设置的窄读依赖（审批职责分离开关，由 SettingsService 实现）。
type deliverySettings interface {
	GetBool(key string) bool
}

// changeObserveProvider 是观察窗实时序列的窄依赖（由 DeliveryOrchestrator 实现，可选注入；
// 未注入即返回空形态——M1 读端点契约不变）。M3 装配后 /observe 由推进器内存缓冲接真。
type changeObserveProvider interface {
	ObserveSeries(orderID uint) *ChangeObserveView
}

// ChangeConfigInput 是配置变更项输入（PATCH configChanges 整组替换；from 锚点由服务端按 ADR-0071 计算，
// 客户端携带的 configFromVersionId 不采信）。
type ChangeConfigInput struct {
	ConfigScopeKind   string
	ConfigScopeID     uint
	ConfigToVersionID uint
}

// ChangeOrderInput 是创建 / 编辑变更单的字段集：指针字段 nil = 未提供（创建取默认、编辑保持不变）。
// SourceServerID 指向空串 = 显式清空模板源。
type ChangeOrderInput struct {
	Title                         *string
	Description                   *string
	SourceServerID                *string
	ScanDir                       *string
	Selector                      *ChangeSelector
	BatchMode                     *string
	BatchSizes                    *[]int
	ActivationMethod              *string
	ObserveWindowSec              *int
	ActivateTimeoutSec            *int
	FailureRateThresholdPercent   *int
	UnhealthyRateThresholdPercent *int
	ConfigChanges                 *[]ChangeConfigInput
}

// DeliveryOrderService 编排变更单 M1 生命周期（FR-162，spec §4.1/§4.3/§4.7）：
// 组单 CRUD、selector 校验、提交 / 撤回 / 审批 / 驳回、targets / observe / events 读端点。
// 差异扫描 / 影响预览 / file-diff 归 DeliveryDiffService（职责分离，防上帝类）。
type DeliveryOrderService struct {
	db        *gorm.DB
	repo      *repository.ChangeOrderRepository
	versions  *repository.ConfigLayerVersionRepository
	auditRepo *repository.AuditLogRepository
	settings  deliverySettings
	health    *healthview.Store
	approval  *ApprovalService
	// observe 观察窗实时序列提供方（M3 装配 DeliveryOrchestrator；未注入则 /observe 返回空形态）。
	observe changeObserveProvider
}

// NewDeliveryOrderService 构造服务。
func NewDeliveryOrderService(db *gorm.DB, repo *repository.ChangeOrderRepository,
	versions *repository.ConfigLayerVersionRepository, auditRepo *repository.AuditLogRepository,
	settings deliverySettings, health *healthview.Store) *DeliveryOrderService {
	return &DeliveryOrderService{db: db, repo: repo, versions: versions, auditRepo: auditRepo,
		settings: settings, health: health}
}

// SetObserveProvider 注入观察窗实时序列提供方（M3 启动时装配推进器；未注入则 /observe 恒空形态）。
func (s *DeliveryOrderService) SetObserveProvider(p changeObserveProvider) { s.observe = p }

// SetApprovalService 注入统一审批服务。
func (s *DeliveryOrderService) SetApprovalService(approval *ApprovalService) { s.approval = approval }

// DeliveryApprovalTicketView 是交付兼容审批入口返回的最小视图。
// HTTP 面直出本结构体（键 operationKey）；MCP 侧经 mcpDeliveryTicketView 投影（既有键 operation，本项只加两键）。
type DeliveryApprovalTicketView struct {
	ApprovalRequestID string `json:"approvalRequestId"`
	Status            string `json:"status"`
	OperationKey      string `json:"operationKey"`
	// OrderID 是票据归属的变更单号（六类交付申请恒有）。
	OrderID uint `json:"orderId"`
	// ImpactSummary 是创建申请时刻的影响摘要：即时读数，不写入冻结 payload、不随后续推进漂移。
	ImpactSummary DeliveryImpactSummaryView `json:"impactSummary"`
}

// DeliveryImpactSummaryView 是交付申请票据的影响摘要（FR-249）。
// 计数为 0 时保留 0 而不省略，便于 AI 稳定解析。
type DeliveryImpactSummaryView struct {
	TargetCount    int `json:"targetCount"`
	BatchCount     int `json:"batchCount"`
	PayloadFiles   int `json:"payloadFiles"`
	PayloadConfigs int `json:"payloadConfigs"`
}

// deliveryImpactSummary 即时统计变更单的目标 / 批次 / 载荷计数，供新创建的交付申请票据返回。
// 只读当前落库行（不解析 selector、不冻结），因此同一张单在不同时刻申请得到的是各自时刻的读数。
func deliveryImpactSummary(repo *repository.ChangeOrderRepository, orderID uint) (DeliveryImpactSummaryView, error) {
	var summary DeliveryImpactSummaryView
	targetCounts, err := repo.CountTargetsByStatus(orderID)
	if err != nil {
		return DeliveryImpactSummaryView{}, err
	}
	for _, count := range targetCounts {
		summary.TargetCount += int(count)
	}
	batches, err := repo.ListBatches(orderID)
	if err != nil {
		return DeliveryImpactSummaryView{}, err
	}
	summary.BatchCount = len(batches)
	items, err := repo.ListItems(orderID)
	if err != nil {
		return DeliveryImpactSummaryView{}, err
	}
	for _, item := range items {
		switch item.Kind {
		case model.ChangeItemKindFileDiff:
			summary.PayloadFiles++
		case model.ChangeItemKindConfigChange:
			summary.PayloadConfigs++
		}
	}
	return summary, nil
}

// changeIllegalState 构造状态机非法迁移错误（409，message 对齐 devmock）。
func changeIllegalState(current, action string) *apperr.Error {
	return apperr.New(http.StatusConflict, "illegal_state", fmt.Sprintf("当前状态 %s 不允许 %s", current, action))
}

// changeInvalidParam 构造带具体原因的入参错误（code 对齐 devmock invalid_param）。
func changeInvalidParam(reason string) *apperr.Error {
	return apperr.New(http.StatusBadRequest, "invalid_param", reason)
}

// Create 创建 draft 变更单（POST /admin/v2/change-orders）。
// configChanges 与编辑路径同义（整组写入）：创建即可一次成型携带配置变更项，不必「先建 draft 再 PATCH 补」；
// 未提供即纯文件单。校验与 from 锚点计算复用 replaceConfigChanges，任一配置项不合法则整事务回滚（不落空单）。
func (s *DeliveryOrderService) Create(namespaceID uint, input ChangeOrderInput, operator, clientIP string) (*ChangeOrderDetailView, error) {
	if namespaceID == 0 || input.Title == nil || strings.TrimSpace(*input.Title) == "" {
		return nil, changeInvalidParam("namespaceId / title 必填")
	}
	nsCode, err := s.namespaceCode(namespaceID)
	if err != nil {
		return nil, err
	}
	order := newDraftChangeOrder(namespaceID, operator)
	if err := s.applyOrderInput(order, input); err != nil {
		return nil, err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if e := s.repo.WithTx(tx).Create(order); e != nil {
			return e
		}
		if input.ConfigChanges != nil {
			if e := s.replaceConfigChanges(tx, order, *input.ConfigChanges); e != nil {
				return e
			}
		}
		detail := map[string]any{"orderId": order.ID, "title": order.Title}
		if input.ConfigChanges != nil {
			detail["configChanges"] = len(*input.ConfigChanges)
		}
		return s.writeAudit(tx, nsCode, operator, clientIP, model.ActionDeliveryOrderCreate, order.ID, detail)
	})
	if err != nil {
		return nil, err
	}
	return s.detailView(order)
}

// newDraftChangeOrder 构造带默认值的 draft 单（spec §3.1 默认值）。
func newDraftChangeOrder(namespaceID uint, operator string) *model.ChangeOrder {
	return &model.ChangeOrder{
		NamespaceID:                   namespaceID,
		Status:                        model.ChangeOrderStatusDraft,
		Selector:                      encodeSelector(ChangeSelector{}),
		BatchMode:                     model.BatchModePercent,
		BatchSizes:                    changeOrderDefaultBatchSizesEncoded,
		ActivationMethod:              model.ActivationMethodRestart,
		ObserveWindowSec:              defaultChangeObserveWindowSec,
		ActivateTimeoutSec:            defaultChangeActivateTimeoutSec,
		FailureRateThresholdPercent:   defaultChangeFailureRatePercent,
		UnhealthyRateThresholdPercent: defaultChangeUnhealthyRatePercent,
		PayloadState:                  model.PayloadStatePending,
		CreatedBy:                     operator,
	}
}

// List 变更单分页列表（GET /admin/v2/change-orders）。
func (s *DeliveryOrderService) List(q repository.ChangeOrderListQuery) (*ChangeOrderListView, error) {
	q.Page, q.Size = normalizeChangePage(q.Page, q.Size, changeOrderListPageDefault)
	orders, total, err := s.repo.List(q)
	if err != nil {
		return nil, err
	}
	items := make([]ChangeOrderSummaryView, 0, len(orders))
	for i := range orders {
		items = append(items, changeOrderSummaryView(&orders[i]))
	}
	return &ChangeOrderListView{Items: items, Total: total}, nil
}

// Get 变更单详情（GET /admin/v2/change-orders/{id}）。
func (s *DeliveryOrderService) Get(id uint) (*ChangeOrderDetailView, error) {
	order, err := s.requireOrder(id)
	if err != nil {
		return nil, err
	}
	return s.detailView(order)
}

// Update 编辑变更单（PATCH /admin/v2/change-orders/{id}）：draft 直接编辑；
// approved 编辑触发审批自动作废回 draft（spec §4.1，作废动作入审计 detail）。
func (s *DeliveryOrderService) Update(id uint, input ChangeOrderInput, operator, clientIP string) (*ChangeOrderDetailView, error) {
	order, err := s.requireOrder(id)
	if err != nil {
		return nil, err
	}
	if order.Status != model.ChangeOrderStatusDraft && order.Status != model.ChangeOrderStatusApproved {
		return nil, changeIllegalState(order.Status, "编辑")
	}
	revoked := order.Status == model.ChangeOrderStatusApproved
	if err := s.applyOrderInput(order, input); err != nil {
		return nil, err
	}
	nsCode, err := s.namespaceCode(order.NamespaceID)
	if err != nil {
		return nil, err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		return s.persistOrderUpdate(tx, order, input, revoked, nsCode, operator, clientIP)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(order.ID)
}

// persistOrderUpdate 在事务内落编辑：CAS 写回可编辑列（approved 同步作废回 draft）+ 配置项整组替换 + 审计。
func (s *DeliveryOrderService) persistOrderUpdate(tx *gorm.DB, order *model.ChangeOrder,
	input ChangeOrderInput, revoked bool, nsCode, operator, clientIP string) error {
	updates := editableOrderColumns(order)
	if revoked {
		updates["status"] = model.ChangeOrderStatusDraft
		updates["approved_by"] = ""
		updates["approved_at"] = nil
	}
	ok, err := s.repo.WithTx(tx).UpdateStatusCAS(order.ID,
		[]string{model.ChangeOrderStatusDraft, model.ChangeOrderStatusApproved}, updates)
	if err != nil {
		return err
	}
	if !ok {
		return changeIllegalState(order.Status, "编辑")
	}
	if input.ConfigChanges != nil {
		if e := s.replaceConfigChanges(tx, order, *input.ConfigChanges); e != nil {
			return e
		}
	}
	detail := map[string]any{"orderId": order.ID, "revokedApproval": revoked}
	if input.ConfigChanges != nil {
		detail["configChanges"] = len(*input.ConfigChanges)
	}
	return s.writeAudit(tx, nsCode, operator, clientIP, model.ActionDeliveryOrderUpdate, order.ID, detail)
}

// editableOrderColumns 把编辑后实体的可编辑列铺成 CAS 更新映射（status 由调用方按迁移语义覆盖）。
func editableOrderColumns(order *model.ChangeOrder) map[string]any {
	return map[string]any{
		"title":                            order.Title,
		"description":                      order.Description,
		"source_server_id":                 order.SourceServerID,
		"scan_dir":                         order.ScanDir,
		"selector":                         order.Selector,
		"batch_mode":                       order.BatchMode,
		"batch_sizes":                      order.BatchSizes,
		"activation_method":                order.ActivationMethod,
		"observe_window_sec":               order.ObserveWindowSec,
		"activate_timeout_sec":             order.ActivateTimeoutSec,
		"failure_rate_threshold_percent":   order.FailureRateThresholdPercent,
		"unhealthy_rate_threshold_percent": order.UnhealthyRateThresholdPercent,
		"status":                           order.Status,
	}
}

// Delete 物理删除 draft 单（DELETE /admin/v2/change-orders/{id}，spec §4.1：单 + items 级联 + 审计）。
// Delete 删除 draft 单（高风险，spec §4.8.1：权限 + 原因 + 二次确认）：原因入审计，供运维追溯谁为何删单。
// reason 由前端人工删除填写；向导自动丢弃草稿传系统原因。后端不强制非空（自动清理场景允许系统原因）。
func (s *DeliveryOrderService) Delete(uint, string, string, string) error {
	return apperr.ErrForbidden
}

// applyDelete 仅由统一审批适配器在同一事务内调用。
func (s *DeliveryOrderService) applyDelete(id uint, reason, operator, clientIP string) error {
	order, err := s.requireOrder(id)
	if err != nil {
		return err
	}
	if order.Status != model.ChangeOrderStatusDraft {
		return changeIllegalState(order.Status, "删除")
	}
	nsCode, err := s.namespaceCode(order.NamespaceID)
	if err != nil {
		return err
	}
	detail := map[string]any{"orderId": order.ID, "title": order.Title}
	if strings.TrimSpace(reason) != "" {
		detail["reason"] = reason
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		repoTx := s.repo.WithTx(tx)
		if e := repoTx.DeleteItemsByOrder(order.ID); e != nil {
			return e
		}
		if e := repoTx.DeleteOrder(order.ID); e != nil {
			return e
		}
		return s.writeAudit(tx, nsCode, operator, clientIP, model.ActionDeliveryOrderDelete, order.ID, detail)
	})
}

// Submit 提交审批（POST .../submit，spec §4.1 前置：≥1 变更项、selector 解析 ≥1 目标、模板源合格）。
func (s *DeliveryOrderService) Submit(uint, string, string) (*ChangeOrderDetailView, error) {
	return nil, apperr.ErrForbidden
}

// applySubmit 供同包测试与旧导出路径复用：事务外执行 draft → pending_approval 的冻结。
// 生产提审一律走 RequestSubmit / requestSubmitInTx——只有它们保证「冻结 + 建申请」同事务（FR-259）。
func (s *DeliveryOrderService) applySubmit(id uint, operator, clientIP string) (*ChangeOrderDetailView, error) {
	order, err := s.requireOrder(id)
	if err != nil {
		return nil, err
	}
	if order.Status != model.ChangeOrderStatusDraft {
		return nil, changeIllegalState(order.Status, "提交审批")
	}
	if err := s.validateSubmitPreconditions(order); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	return s.transition(order, "提交审批", model.ActionDeliveryOrderSubmit,
		[]string{model.ChangeOrderStatusDraft},
		map[string]any{"status": model.ChangeOrderStatusPendingApproval, "submitted_at": now},
		map[string]any{"orderId": order.ID}, operator, clientIP)
}

// RequestSubmit 冻结草稿并创建唯一的统一审批申请；批准 worker 会直接启动灰度，不存在第二次 approve。
//
// 两步必须同生共死（FR-259）：「冻结单据」与「创建审批申请」在同一事务里完成，
// 第二步失败即整体回滚，单停在可编辑的 draft，运维修正后可直接重试。
// 非事务的两步走会留下「已 pending_approval 但无对应审批申请」的死结——
// 这种单既推不动（没申请的副作用可执行）也退不回（submit / cancel 均 illegal_state），只能人工改库。
func (s *DeliveryOrderService) RequestSubmit(id uint, reason string, principal auth.Principal,
	idempotencyKey, operator, clientIP string) (DeliveryApprovalTicketView, error) {
	if s.approval == nil || strings.TrimSpace(reason) == "" {
		return DeliveryApprovalTicketView{}, apperr.ErrApprovalReasonRequired
	}
	return s.requestSubmitInTx(id, reason, principal, idempotencyKey, operator, clientIP)
}

// requestSubmitInTx 在同一事务里执行「冻结单据 + 创建审批申请」两步，任一步失败即整体回滚。
//
// 审批服务**必须**绑到同一个 tx 上（withTx 同包副本写法，与 executeDeliveryApprovalInTx 一致）：
// ApprovalService.request 自己会开一个事务，若在外层事务里嵌套调用，单连接库（sqlite）会自锁、
// MySQL 也会退化成两个独立事务——「冻结」与「建申请」又变回两步，第二步失败时第一步照旧落库。
func (s *DeliveryOrderService) requestSubmitInTx(id uint, reason string, principal auth.Principal,
	idempotencyKey, operator, clientIP string) (DeliveryApprovalTicketView, error) {
	var ticket DeliveryApprovalTicketView
	var wake bool
	err := s.db.Transaction(func(tx *gorm.DB) error {
		txOrders := s.withTx(tx)
		txOrders.approval.deferredWake = &wake
		// 第一步：draft → pending_approval（含前置校验）；死结自愈见 reconcilePendingApproval。
		if err := txOrders.prepareSubmit(id, operator, clientIP); err != nil {
			return err
		}
		// 第二步：同一事务内创建审批申请；失败即返回错误让事务整体回滚（单随之退回 draft）。
		created, err := txOrders.requestApprovePending(id, reason, principal, idempotencyKey, operator, clientIP)
		if err != nil {
			return err
		}
		ticket = created
		return nil
	})
	if err != nil {
		return DeliveryApprovalTicketView{}, err
	}
	if wake {
		s.approval.wakeWorker()
	}
	return ticket, nil
}

// withTx 返回绑定同一事务的服务副本（含审批服务，防嵌套事务把两步又拆开），不污染外部装配。
func (s *DeliveryOrderService) withTx(tx *gorm.DB) *DeliveryOrderService {
	txOrders := *s
	txOrders.db = tx
	txOrders.repo = s.repo.WithTx(tx)
	if s.approval != nil {
		txApproval := *s.approval
		txApproval.db = tx
		txApproval.repo = s.approval.repo.WithTx(tx)
		txApproval.audit = s.approval.audit.WithTx(tx)
		txOrders.approval = &txApproval
	}
	return &txOrders
}

// prepareSubmit 事务内推进 draft → pending_approval（前置校验 + CAS + 提审计）。
// 语义与旧 applySubmit 完全一致，差别只在于不再在事务外提交——随调用方事务一起回滚或落库。
func (s *DeliveryOrderService) prepareSubmit(id uint, operator, clientIP string) error {
	order, err := s.requireOrder(id)
	if err != nil {
		return err
	}
	// 已在 pending_approval 且无未终结申请 = 「有状态无申请」死结（FR-259 形态二）：
	// 审批票据执行失败后单会停在 pending_approval，而失败的申请已终结、不可撤回，
	// submit / cancel 双双 illegal_state。此处放行重新建申请，让运维能自己走出来。
	if order.Status == model.ChangeOrderStatusPendingApproval {
		return s.reconcilePendingApproval(order)
	}
	if order.Status != model.ChangeOrderStatusDraft {
		return changeIllegalState(order.Status, "提交审批")
	}
	if err := s.validateSubmitPreconditions(order); err != nil {
		return err
	}
	return s.freezePendingApproval(order, operator, clientIP)
}

// freezePendingApproval 执行 draft → pending_approval 的 CAS 迁移并落一条提审计（事务内进行，失败随事务回滚）。
func (s *DeliveryOrderService) freezePendingApproval(order *model.ChangeOrder, operator, clientIP string) error {
	nsCode, err := s.namespaceCode(order.NamespaceID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	ok, err := s.repo.UpdateStatusCAS(order.ID, []string{model.ChangeOrderStatusDraft},
		map[string]any{"status": model.ChangeOrderStatusPendingApproval, "submitted_at": now})
	if err != nil {
		return err
	}
	if !ok {
		return changeIllegalState(order.Status, "提交审批")
	}
	order.Status = model.ChangeOrderStatusPendingApproval
	order.SubmittedAt = &now
	return s.writeAudit(s.db, nsCode, operator, clientIP, model.ActionDeliveryOrderSubmit, order.ID,
		map[string]any{"orderId": order.ID})
}

// reconcilePendingApproval 处理已处 pending_approval 单的重提请求：
//   - 仍有未终结申请（pending / executing）→ 拒绝，避免叠出两条并行的同单审批；
//   - 已无未终结申请 → 放行：单状态本来就对，本轮只补建申请。
func (s *DeliveryOrderService) reconcilePendingApproval(order *model.ChangeOrder) error {
	live, err := countLiveDeliveryApprovals(s.db, authz.OperationDeliveryApprove, order.ID)
	if err != nil {
		return err
	}
	if live > 0 {
		return changeIllegalState(order.Status, "提交审批")
	}
	return nil
}

// countLiveDeliveryApprovals 统计某变更单尚未终结的交付审批申请条数。
// 未终结 = pending / executing：这两态还可能产生副作用；终态（succeeded / failed / rejected /
// withdrawn / expired）已不再推进，不构成重提冲突。
func countLiveDeliveryApprovals(db *gorm.DB, operationKey string, orderID uint) (int64, error) {
	var n int64
	err := db.Model(&model.ApprovalRequest{}).
		Where("operation_key = ? AND resource_id = ? AND status IN ?",
			operationKey, strconv.FormatUint(uint64(orderID), 10),
			[]string{model.ApprovalStatusPending, model.ApprovalStatusExecuting}).
		Count(&n).Error
	return n, err
}

// validateSubmitPreconditions 校验提交前置：变更项非空、目标非空、含文件项必有模板源、模板源已确认绑定 + 在线 + backend。
func (s *DeliveryOrderService) validateSubmitPreconditions(order *model.ChangeOrder) error {
	items, err := s.repo.ListItems(order.ID)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return apperr.ErrChangeNoItems
	}
	if order.SourceServerID == "" && hasFileDiffItem(items) {
		return apperr.ErrChangeSourceMissing // 文件差异项必须有模板源（纯配置单才允许无源，spec §4.2.1）
	}
	targets, err := resolveChangeTargets(s.db, order.NamespaceID, decodeSelector(order.Selector), order.SourceServerID)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return apperr.ErrChangeNoTarget
	}
	if order.SourceServerID != "" {
		return s.validateSourceEligible(order.NamespaceID, order.SourceServerID)
	}
	return nil
}

// validateSourceEligible 校验模板源合格性（spec §4.2.1：已确认绑定、在线的 backend 子服）。
// 在线口径与健康域一致：健康视图存在且未失联（lost）。
func (s *DeliveryOrderService) validateSourceEligible(namespaceID uint, serverID string) error {
	srv, err := findServerByRef(s.db, namespaceID, serverID)
	if err != nil {
		return err
	}
	if srv == nil || srv.Kind != model.ServerKindBackend {
		return apperr.ErrChangeSourceInvalid
	}
	var bound int64
	if err := s.db.Model(&model.AgentIdentity{}).
		Where("namespace_id = ? AND server_id = ? AND status = ?", namespaceID, serverID, model.AgentIdentityStatusActive).
		Count(&bound).Error; err != nil {
		return err
	}
	view, ok := s.health.Get(namespaceID, serverID)
	if bound == 0 || !ok || containsReason(view.Reasons, healthview.ReasonLost) {
		return apperr.ErrChangeSourceInvalid
	}
	return nil
}

// Withdraw 拒绝旧公开撤回入口，防止跳过统一审批终态回调。
func (s *DeliveryOrderService) Withdraw(_ uint, _, _ string) (*ChangeOrderDetailView, error) {
	return nil, apperr.ErrForbidden
}

// Approve 拒绝旧公开审批入口，防止绕过统一审批执行器直接产生领域副作用。
func (s *DeliveryOrderService) Approve(_ uint, _, _, _ string) (*ChangeOrderDetailView, error) {
	return nil, apperr.ErrForbidden
}

// RequestApprove 为旧审批入口创建统一审批申请，不产生领域审批副作用。
func (s *DeliveryOrderService) RequestApprove(_ uint, _ string, _ auth.Principal,
	_, _, _ string) (DeliveryApprovalTicketView, error) {
	return DeliveryApprovalTicketView{}, apperr.ErrForbidden
}

func (s *DeliveryOrderService) requestApprovePending(id uint, reason string, principal auth.Principal,
	idempotencyKey, operator, clientIP string) (DeliveryApprovalTicketView, error) {
	if s.approval == nil || strings.TrimSpace(reason) == "" {
		return DeliveryApprovalTicketView{}, apperr.ErrApprovalReasonRequired
	}
	order, err := s.requireOrder(id)
	if err != nil {
		return DeliveryApprovalTicketView{}, err
	}
	if order.Status != model.ChangeOrderStatusPendingApproval {
		return DeliveryApprovalTicketView{}, changeIllegalState(order.Status, "申请审批")
	}
	snapshotHash, err := deliveryOrderSnapshotHash(s.repo, order)
	if err != nil {
		return DeliveryApprovalTicketView{}, err
	}
	// 影响摘要在建申请前取，计数失败即整体失败——避免申请已建而票据缺摘要。
	summary, err := deliveryImpactSummary(s.repo, order.ID)
	if err != nil {
		return DeliveryApprovalTicketView{}, err
	}
	payload := map[string]any{
		"orderId": id, "expectedStatus": order.Status, "snapshotHash": snapshotHash,
		"operator": operator, "clientIP": clientIP,
	}
	created, err := s.approval.requestDeliveryApproval(summary, authz.Operation{
		Kind: authz.OperationDeliveryApprove, Resource: model.TargetTypeChangeOrder,
		NamespaceID: &order.NamespaceID,
		ResourceID:  strconv.FormatUint(uint64(id), 10), IdempotencyKey: idempotencyKey,
		RiskLevel: "high", Reason: reason, EvidenceSnapshot: []authz.ApprovalEvidenceLine{
			{Label: "变更单", Value: strconv.FormatUint(uint64(order.ID), 10)},
			{Label: "当前状态", Value: order.Status},
			{Label: "命名空间", Value: strconv.FormatUint(uint64(order.NamespaceID), 10)},
		},
	}, payload, principal, clientIP)
	if err != nil {
		return DeliveryApprovalTicketView{}, err
	}
	return DeliveryApprovalTicketView{
		ApprovalRequestID: created.RequestID, Status: created.Status, OperationKey: created.OperationKey,
		OrderID: order.ID, ImpactSummary: summary,
	}, nil
}

// RequestDelete 冻结 draft 删除并创建统一审批申请；公开 Delete 永远不可直接删除。
func (s *DeliveryOrderService) RequestDelete(id uint, reason string, principal auth.Principal,
	idempotencyKey, operator, clientIP string) (DeliveryApprovalTicketView, error) {
	if s.approval == nil || strings.TrimSpace(reason) == "" {
		return DeliveryApprovalTicketView{}, apperr.ErrApprovalReasonRequired
	}
	order, err := s.requireOrder(id)
	if err != nil {
		return DeliveryApprovalTicketView{}, err
	}
	if order.Status != model.ChangeOrderStatusDraft {
		return DeliveryApprovalTicketView{}, changeIllegalState(order.Status, "申请删除")
	}
	summary, err := deliveryImpactSummary(s.repo, order.ID)
	if err != nil {
		return DeliveryApprovalTicketView{}, err
	}
	payload := map[string]any{"orderId": order.ID, "expectedStatus": order.Status, "reason": reason, "operator": operator, "clientIP": clientIP}
	created, err := s.approval.requestDeliveryApproval(summary, authz.Operation{Kind: authz.OperationDeliveryDraftDelete,
		NamespaceID: &order.NamespaceID, Resource: model.TargetTypeChangeOrder,
		ResourceID: strconv.FormatUint(uint64(order.ID), 10), IdempotencyKey: idempotencyKey, RiskLevel: "high", Reason: reason,
		EvidenceSnapshot: []authz.ApprovalEvidenceLine{{Label: "变更单", Value: strconv.FormatUint(uint64(order.ID), 10)}, {Label: "当前状态", Value: order.Status}, {Label: "标题", Value: order.Title}}}, payload, principal, clientIP)
	if err != nil {
		return DeliveryApprovalTicketView{}, err
	}
	return DeliveryApprovalTicketView{
		ApprovalRequestID: created.RequestID, Status: created.Status, OperationKey: created.OperationKey,
		OrderID: order.ID, ImpactSummary: summary,
	}, nil
}

// applyApprove 是统一审批适配器使用的领域状态迁移。
func (s *DeliveryOrderService) applyApprove(id uint, reason, operator, clientIP string) (*ChangeOrderDetailView, error) {
	order, err := s.requireOrder(id)
	if err != nil {
		return nil, err
	}
	if order.Status != model.ChangeOrderStatusPendingApproval {
		return nil, changeIllegalState(order.Status, "审批")
	}
	if s.settings.GetBool(SettingDeliveryApproverSeparationEnabled) && operator == order.CreatedBy {
		return nil, apperr.ErrChangeApproverSeparation
	}
	detail := map[string]any{"orderId": order.ID}
	if strings.TrimSpace(reason) != "" {
		detail["reason"] = reason
	}
	now := time.Now().UTC()
	return s.transition(order, "审批", model.ActionDeliveryOrderApprove,
		[]string{model.ChangeOrderStatusPendingApproval},
		map[string]any{"status": model.ChangeOrderStatusApproved, "approved_by": operator, "approved_at": now},
		detail, operator, clientIP)
}

// Reject 拒绝旧公开驳回入口，防止跳过统一审批终态回调。
func (s *DeliveryOrderService) Reject(_ uint, _, _, _ string) (*ChangeOrderDetailView, error) {
	return nil, apperr.ErrForbidden
}

// transition 在事务内执行一次 CAS 状态迁移 + 专项审计，成功后返回最新详情。
// CAS 未命中说明状态已被并发迁移，按非法迁移 409 返回（不静默覆盖）。
func (s *DeliveryOrderService) transition(order *model.ChangeOrder, action, auditAction string,
	from []string, updates, detail map[string]any, operator, clientIP string) (*ChangeOrderDetailView, error) {
	nsCode, err := s.namespaceCode(order.NamespaceID)
	if err != nil {
		return nil, err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		ok, e := s.repo.WithTx(tx).UpdateStatusCAS(order.ID, from, updates)
		if e != nil {
			return e
		}
		if !ok {
			return changeIllegalState(order.Status, action)
		}
		return s.writeAudit(tx, nsCode, operator, clientIP, auditAction, order.ID, detail)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(order.ID)
}

// Targets 目标分页（GET .../targets）：未启动的单恒为空页（M1 形态，spec §5.1）。
func (s *DeliveryOrderService) Targets(id uint, q repository.ChangeTargetQuery) (*ChangeTargetPageView, error) {
	order, err := s.requireOrder(id)
	if err != nil {
		return nil, err
	}
	q.Page, q.Size = normalizeChangePage(q.Page, q.Size, changeOrderTargetPageDefault)
	targets, total, err := s.repo.ListTargets(order.ID, q)
	if err != nil {
		return nil, err
	}
	batchNoByID, err := s.batchNoIndex(order.ID)
	if err != nil {
		return nil, err
	}
	// 每行补该服「当前交付版本」（FR-271）：批量一次取齐，不逐行查库。
	serverIDs := make([]string, 0, len(targets))
	for i := range targets {
		serverIDs = append(serverIDs, targets[i].ServerID)
	}
	versions, err := s.repo.FindCurrentDeliveredVersions(serverIDs, order.NamespaceID)
	if err != nil {
		return nil, err
	}
	// 可回滚目标总数（曾推送）：前端「全选等价整单回滚」的判定基数，与服务端 eligible 口径同源。
	eligibleCount, err := s.repo.CountTargetsToRollback(order.ID)
	if err != nil {
		return nil, err
	}
	return &ChangeTargetPageView{
		Items: changeTargetViews(targets, batchNoByID, deliveredVersionIndex(versions)), Total: total,
		RollbackEligibleCount: eligibleCount,
	}, nil
}

// DeliveredVersions 批量查各服当前交付版本（GET .../delivered-versions，FR-271）：
// 服务器详情与目标列表同源取值。serverIds 去重后上限 100，避免一次查询无界放大。
// namespaceID 非 0 时按变更单归属 namespace 过滤：serverId 仅 namespace 内唯一，
// 跨 namespace 同名服必须靠复合标识区分，否则详情会混入另一 namespace 同名服的版本。
func (s *DeliveryOrderService) DeliveredVersions(serverIDs []string, namespaceID uint) (*DeliveredVersionListResponse, error) {
	unique, err := normalizeServerIDs(serverIDs, deliveredVersionQueryLimit, deliveredVersionScope)
	if err != nil {
		return nil, err
	}
	versions, err := s.repo.FindCurrentDeliveredVersions(unique, namespaceID)
	if err != nil {
		return nil, err
	}
	// 无交付记录的服不回行（由调用方按「无交付记录」展示），避免把「查不到」伪装成一条空版本。
	items := make([]DeliveredVersionView, 0, len(versions))
	for _, version := range versions {
		items = append(items, DeliveredVersionView{
			ServerID: version.ServerID, OrderID: version.OrderID,
			OrderTitle: version.OrderTitle, ActivatedAt: version.ActivatedAt,
		})
	}
	return &DeliveredVersionListResponse{Items: items}, nil
}

// RollbackRecords 取某单全部回滚动作记录与逐台结果（GET .../rollback-records，FR-271）。
func (s *DeliveryOrderService) RollbackRecords(id uint) (*ChangeRollbackRecordListResponse, error) {
	order, err := s.requireOrder(id)
	if err != nil {
		return nil, err
	}
	records, err := s.repo.ListRollbackRecords(order.ID)
	if err != nil {
		return nil, err
	}
	recordIDs := make([]uint, 0, len(records))
	for i := range records {
		recordIDs = append(recordIDs, records[i].ID)
	}
	rows, err := s.repo.ListRollbackRecordTargets(recordIDs)
	if err != nil {
		return nil, err
	}
	views := changeRollbackRecordViews(records, rows)
	if views == nil {
		views = []ChangeRollbackRecordView{}
	}
	return &ChangeRollbackRecordListResponse{Items: views}, nil
}

// Observe 当前批观察窗数据（GET .../observe）：装配推进器后由其内存缓冲接真（当前批逐目标健康 / TPS / 告警序列，
// spec §4.6.3）；未装配（M1 读端点契约）或无活动批返回空形态（数组非 null）。
func (s *DeliveryOrderService) Observe(id uint) (*ChangeObserveView, error) {
	if _, err := s.requireOrder(id); err != nil {
		return nil, err
	}
	if s.observe != nil {
		return s.observe.ObserveSeries(id), nil
	}
	return &ChangeObserveView{BatchNo: nil, ObserveStartedAt: nil, Targets: []ChangeObserveTargetSeries{}}, nil
}

// Events 进度事件（GET .../events，轮询形态）：由单生命周期 + 批次时间戳确定性派生（只反映真实时间戳，不造假数据）；
// 逐目标实时事件走 SSE 流（/events 的 text/event-stream 协商，见 handler），此处不含（1000+ 目标会撑爆时间线）。
func (s *DeliveryOrderService) Events(id uint) (*ChangeEventsView, error) {
	order, err := s.requireOrder(id)
	if err != nil {
		return nil, err
	}
	batches, err := s.repo.ListBatches(id)
	if err != nil {
		return nil, err
	}
	return &ChangeEventsView{Events: deriveChangeEventsFull(order, batches)}, nil
}

// deriveChangeOrderEvents 按生命周期字段派生事件序列（seq 从 1 递增；参考 devmock seedEvents 派生法）。
// 驳回 / 撤回 / 改单等「回退迁移」无独立时间戳字段：末事件状态与当前状态不符时按 updated_at 补一条对齐。
func deriveChangeOrderEvents(order *model.ChangeOrder) []ChangeOrderEventView {
	events := make([]ChangeOrderEventView, 0, 6)
	add := func(status string, at time.Time) {
		events = append(events, ChangeOrderEventView{
			Seq: len(events) + 1, At: at, Type: "order_status", OrderID: order.ID, Status: status,
		})
	}
	add(model.ChangeOrderStatusDraft, order.CreatedAt)
	if order.SubmittedAt != nil {
		add(model.ChangeOrderStatusPendingApproval, *order.SubmittedAt)
	}
	if order.ApprovedAt != nil {
		add(model.ChangeOrderStatusApproved, *order.ApprovedAt)
	}
	if order.StartedAt != nil {
		add(model.ChangeOrderStatusRolling, *order.StartedAt)
	}
	if order.RollbackAt != nil {
		add(model.ChangeOrderStatusRollingBack, *order.RollbackAt)
	}
	if (order.Status == model.ChangeOrderStatusCompleted || order.Status == model.ChangeOrderStatusRolledBack) &&
		order.FinishedAt != nil {
		add(order.Status, *order.FinishedAt)
	}
	if events[len(events)-1].Status != order.Status {
		add(order.Status, order.UpdatedAt)
	}
	return events
}

// —— 输入应用与校验 ——

// applyOrderInput 把提供的字段应用到实体并校验（创建与编辑共用；nil 字段跳过）。
func (s *DeliveryOrderService) applyOrderInput(order *model.ChangeOrder, input ChangeOrderInput) error {
	if err := applyOrderTextFields(order, input); err != nil {
		return err
	}
	if err := applyOrderStrategyFields(order, input); err != nil {
		return err
	}
	if input.Selector != nil {
		if err := s.validateSelectorNamespace(order.NamespaceID, *input.Selector); err != nil {
			return err
		}
		order.Selector = encodeSelector(*input.Selector)
	}
	if input.SourceServerID != nil && *input.SourceServerID != "" {
		if err := s.validateSourceStructural(order.NamespaceID, *input.SourceServerID); err != nil {
			return err
		}
	}
	// 组合防呆只对「本次动到相关字段」的请求生效（FR-265 / P1）：
	// 存量单可能带着历史上合法的短观察窗（如 restart + 30s），无条件校验会让这些单
	// 连改个标题都被 400 拒死——而错误文案只谈观察窗，运维走不出来，等于把活单变成死单。
	return validateObserveWindowCombination(order, observeWindowCombinationTouched(input))
}

// applyOrderTextFields 应用标题 / 说明 / 模板源 / 扫描目录并做字段级校验。
func applyOrderTextFields(order *model.ChangeOrder, input ChangeOrderInput) error {
	if input.Title != nil {
		title := strings.TrimSpace(*input.Title)
		if title == "" || len([]rune(title)) > 128 {
			return changeInvalidParam("标题必填且不超过 128 字")
		}
		order.Title = title
	}
	if input.Description != nil {
		order.Description = *input.Description
	}
	if input.SourceServerID != nil {
		order.SourceServerID = strings.TrimSpace(*input.SourceServerID)
	}
	if input.ScanDir != nil {
		dir := strings.TrimSpace(*input.ScanDir)
		if dir != "" {
			normalized, err := NormalizeFileSyncDirectory(dir)
			if err != nil {
				return changeInvalidParam("扫描目录不合法：须为服务器根内相对目录")
			}
			dir = normalized
		}
		order.ScanDir = dir
	}
	return nil
}

// applyOrderStrategyFields 应用批次 / 生效 / 观察窗 / 熔断阈值策略字段并校验取值范围。
func applyOrderStrategyFields(order *model.ChangeOrder, input ChangeOrderInput) error {
	if input.BatchMode != nil {
		if *input.BatchMode != model.BatchModePercent && *input.BatchMode != model.BatchModeCount {
			return changeInvalidParam("batchMode 仅支持 percent / count")
		}
		order.BatchMode = *input.BatchMode
	}
	if input.ActivationMethod != nil {
		if !isValidActivationMethod(*input.ActivationMethod) {
			return changeInvalidParam("activationMethod 仅支持 restart / hot_reload / push_only")
		}
		order.ActivationMethod = *input.ActivationMethod
	}
	if input.BatchSizes != nil {
		if err := validateBatchSizes(order.BatchMode, *input.BatchSizes); err != nil {
			return err
		}
		order.BatchSizes = encodeBatchSizes(*input.BatchSizes)
	}
	return applyOrderNumericFields(order, input)
}

// applyOrderNumericFields 应用观察窗 / 生效超时 / 两条熔断阈值并校验范围（0 = 关闭对应熔断）。
func applyOrderNumericFields(order *model.ChangeOrder, input ChangeOrderInput) error {
	if input.ObserveWindowSec != nil {
		if *input.ObserveWindowSec < 1 || *input.ObserveWindowSec > changeOrderTimeBoundSecMax {
			return changeInvalidParam("observeWindowSec 须在 1~86400 之间")
		}
		order.ObserveWindowSec = *input.ObserveWindowSec
	}
	if input.ActivateTimeoutSec != nil {
		if *input.ActivateTimeoutSec < 1 || *input.ActivateTimeoutSec > changeOrderTimeBoundSecMax {
			return changeInvalidParam("activateTimeoutSec 须在 1~86400 之间")
		}
		order.ActivateTimeoutSec = *input.ActivateTimeoutSec
	}
	if input.FailureRateThresholdPercent != nil {
		if *input.FailureRateThresholdPercent < 0 || *input.FailureRateThresholdPercent > 100 {
			return changeInvalidParam("failureRateThresholdPercent 须在 0~100 之间（0=关闭）")
		}
		order.FailureRateThresholdPercent = *input.FailureRateThresholdPercent
	}
	if input.UnhealthyRateThresholdPercent != nil {
		if *input.UnhealthyRateThresholdPercent < 0 || *input.UnhealthyRateThresholdPercent > 100 {
			return changeInvalidParam("unhealthyRateThresholdPercent 须在 0~100 之间（0=关闭）")
		}
		order.UnhealthyRateThresholdPercent = *input.UnhealthyRateThresholdPercent
	}
	return nil
}

// isValidActivationMethod 校验生效方式取值。
func isValidActivationMethod(method string) bool {
	switch method {
	case model.ActivationMethodRestart, model.ActivationMethodHotReload, model.ActivationMethodPushOnly:
		return true
	default:
		return false
	}
}

// validateBatchSizes 校验批次规划：非空、逐批 ≥1，percent 模式逐批 ≤100（spec §4.4.1）。
func validateBatchSizes(mode string, sizes []int) error {
	if len(sizes) == 0 {
		return changeInvalidParam("batchSizes 不能为空")
	}
	for _, size := range sizes {
		if size < 1 || (mode == model.BatchModePercent && size > 100) {
			return changeInvalidParam("batchSizes 逐批须 ≥1（percent 模式且 ≤100）")
		}
	}
	return nil
}

// validateSelectorNamespace 编辑期即校验 selector 引用实体归属（引用异 namespace 实体直接失败，FR-162）。
func (s *DeliveryOrderService) validateSelectorNamespace(namespaceID uint, selector ChangeSelector) error {
	topo, err := loadDeliveryTopology(s.db, namespaceID)
	if err != nil {
		return err
	}
	_, err = validateSelectorRefs(topo, selector)
	return err
}

// observeWindowCombinationTouched 判本次入参是否触及观察窗组合的三个相关字段之一。
// 只有触及才校验——见 validateObserveWindowCombination 对存量单的说明。
func observeWindowCombinationTouched(input ChangeOrderInput) bool {
	return input.ActivationMethod != nil || input.UnhealthyRateThresholdPercent != nil || input.ObserveWindowSec != nil
}

// validateObserveWindowCombination 观察窗与 restart 预热宽限的组合防呆（FR-265）。
//
// 观察窗 < restartHealthWarmup（90s）时，restart 生效方式的目标在整段观察窗里都处于「重启预热期」，
// 被 evalHealthDegradation 整体排除出健康恶化评估——健康恶化熔断在这一组合下恒不触发（分母恒为 0）。
// 运维若同时开了 unhealthyRateThresholdPercent，就会得到一个「配了但永不生效」的熔断，
// 且界面上完全看不出为什么没熔断。此处显式拒绝这种组合，把坑摆在组单那一刻。
//
// touched=false（本次未动相关字段）时跳过：存量单可能带着历史上合法的短观察窗，
// 无条件校验会让它们连改标题都被 400 拒死，等于把活单变成死单（评审 P1）。
func validateObserveWindowCombination(order *model.ChangeOrder, touched bool) error {
	if !touched {
		return nil
	}
	if order.ActivationMethod != model.ActivationMethodRestart || order.UnhealthyRateThresholdPercent <= 0 {
		return nil
	}
	if time.Duration(order.ObserveWindowSec)*time.Second < restartHealthWarmup {
		return changeInvalidParam(fmt.Sprintf(
			"restart 生效方式下观察窗须 ≥ %d 秒（当前 %d 秒）：短于重启预热宽限期的目标会被排除出健康恶化评估，健康恶化熔断永不触发",
			int(restartHealthWarmup/time.Second), order.ObserveWindowSec))
	}
	return nil
}

// validateSourceStructural 组单期模板源结构校验：存在于本 namespace 且为 backend（在线与绑定在提交时校验）。
func (s *DeliveryOrderService) validateSourceStructural(namespaceID uint, serverID string) error {
	srv, err := findServerByRef(s.db, namespaceID, serverID)
	if err != nil {
		return err
	}
	if srv == nil || srv.Kind != model.ServerKindBackend {
		return apperr.ErrChangeSourceInvalid
	}
	return nil
}

// —— 配置变更项（整组替换 + from 锚点，ADR-0071）——

// replaceConfigChanges 在事务内整组替换 config_change 项：逐项校验 to_version 与作用域归属，
// from 锚点按 ADR-0071 三分支计算；file_diff 项不受影响。审计由调用方统一落（detail 含 configChanges 数）。
func (s *DeliveryOrderService) replaceConfigChanges(tx *gorm.DB, order *model.ChangeOrder,
	changes []ChangeConfigInput) error {
	seen := map[string]struct{}{}
	rows := make([]model.ChangeOrderItem, 0, len(changes))
	for _, change := range changes {
		key := change.ConfigScopeKind + "/" + fmt.Sprint(change.ConfigScopeID)
		if _, dup := seen[key]; dup {
			return changeInvalidParam("同一作用域在一单内只能出现一次：" + key)
		}
		seen[key] = struct{}{}
		item, err := s.buildConfigChangeItem(tx, order, change)
		if err != nil {
			return err
		}
		rows = append(rows, *item)
	}
	repoTx := s.repo.WithTx(tx)
	if err := repoTx.DeleteItemsByKind(order.ID, model.ChangeItemKindConfigChange); err != nil {
		return err
	}
	return repoTx.CreateItems(rows)
}

// buildConfigChangeItem 校验单个配置变更输入并构造变更项（含 from 锚点计算）。
func (s *DeliveryOrderService) buildConfigChangeItem(tx *gorm.DB, order *model.ChangeOrder,
	change ChangeConfigInput) (*model.ChangeOrderItem, error) {
	toVersion, err := s.validateConfigChangeTarget(tx, order, change)
	if err != nil {
		return nil, err
	}
	fromID, err := s.resolveConfigFromAnchor(tx, toVersion, change)
	if err != nil {
		return nil, err
	}
	kind := change.ConfigScopeKind
	scopeID := change.ConfigScopeID
	toID := change.ConfigToVersionID
	return &model.ChangeOrderItem{
		OrderID: order.ID, Kind: model.ChangeItemKindConfigChange,
		ConfigScopeKind: &kind, ConfigScopeID: &scopeID,
		ConfigFromVersionID: fromID, ConfigToVersionID: &toID,
	}, nil
}

// validateConfigChangeTarget 校验目标版本存在、scope 匹配、文件未删且与作用域同属本单 namespace。
func (s *DeliveryOrderService) validateConfigChangeTarget(tx *gorm.DB, order *model.ChangeOrder,
	change ChangeConfigInput) (*model.ConfigLayerVersion, error) {
	if !model.IsValidConfigScopeLevel(change.ConfigScopeKind) || change.ConfigScopeID == 0 || change.ConfigToVersionID == 0 {
		return nil, apperr.ErrChangeConfigVersionInvalid
	}
	toVersion, err := s.versions.WithTx(tx).FindByID(change.ConfigToVersionID)
	if err != nil {
		return nil, err
	}
	if toVersion == nil || toVersion.ScopeLevel != change.ConfigScopeKind || toVersion.ScopeRefID != change.ConfigScopeID {
		return nil, apperr.ErrChangeConfigVersionInvalid
	}
	var file model.ConfigFile
	if e := tx.First(&file, toVersion.ConfigFileID).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, apperr.ErrChangeConfigVersionInvalid
		}
		return nil, e
	}
	if file.DeletedAt != nil || file.NamespaceID != order.NamespaceID {
		return nil, apperr.ErrChangeConfigVersionInvalid
	}
	ownerNS, err := scopeNamespaceID(tx, change.ConfigScopeKind, change.ConfigScopeID)
	if err != nil {
		return nil, err
	}
	if ownerNS != order.NamespaceID {
		return nil, apperr.ErrChangeConfigVersionInvalid
	}
	return toVersion, nil
}

// resolveConfigFromAnchor 计算 from 锚点（ADR-0071 三分支）：
// ① 该 (config_file, scope) 最近一次已 completed 单交付的 to 版本；② 无则取 to 版本的 based_on；③ 链首版为 nil。
func (s *DeliveryOrderService) resolveConfigFromAnchor(tx *gorm.DB, toVersion *model.ConfigLayerVersion,
	change ChangeConfigInput) (*uint, error) {
	delivered, err := s.repo.WithTx(tx).FindLatestDeliveredToVersionID(
		toVersion.ConfigFileID, change.ConfigScopeKind, change.ConfigScopeID)
	if err != nil {
		return nil, err
	}
	if delivered != nil {
		return delivered, nil
	}
	return toVersion.BasedOnVersionID, nil
}

// —— 共享 helper（本域两个 service 共用的包级函数）——

// requireChangeOrder 取变更单，不存在返回 change_order_not_found。
func requireChangeOrder(repo *repository.ChangeOrderRepository, id uint) (*model.ChangeOrder, error) {
	order, err := repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if order == nil {
		return nil, apperr.ErrChangeOrderNotFound
	}
	return order, nil
}

// requireOrder 取变更单（服务内薄封装）。
func (s *DeliveryOrderService) requireOrder(id uint) (*model.ChangeOrder, error) {
	return requireChangeOrder(s.repo, id)
}

// detailView 组装详情视图（单 + items + 批次 + 目标计数）。
func (s *DeliveryOrderService) detailView(order *model.ChangeOrder) (*ChangeOrderDetailView, error) {
	items, err := s.repo.ListItems(order.ID)
	if err != nil {
		return nil, err
	}
	batches, err := s.repo.ListBatches(order.ID)
	if err != nil {
		return nil, err
	}
	targetCounts, err := s.repo.CountTargetsByStatus(order.ID)
	if err != nil {
		return nil, err
	}
	rollbackCounts, err := s.repo.CountTargetsByRollbackStatus(order.ID)
	if err != nil {
		return nil, err
	}
	return &ChangeOrderDetailView{
		ChangeOrderSummaryView: changeOrderSummaryView(order),
		Selector:               decodeSelector(order.Selector),
		Items:                  changeOrderItemViews(items),
		Batches:                changeBatchViews(batches),
		TargetCounts:           targetCounts,
		RollbackCounts:         rollbackCounts,
	}, nil
}

// batchNoIndex 建 batch_id → batch_no 映射（目标视图换算用）。
func (s *DeliveryOrderService) batchNoIndex(orderID uint) (map[uint]int, error) {
	batches, err := s.repo.ListBatches(orderID)
	if err != nil {
		return nil, err
	}
	index := make(map[uint]int, len(batches))
	for _, batch := range batches {
		index[batch.ID] = batch.BatchNo
	}
	return index, nil
}

// changeNamespaceCode 解析 namespace code（审计 NamespaceCode 用）；不存在按参数错误返回。
func changeNamespaceCode(db *gorm.DB, namespaceID uint) (string, error) {
	var ns model.Namespace
	err := db.First(&ns, namespaceID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", changeInvalidParam("namespace 不存在")
	}
	if err != nil {
		return "", err
	}
	if err := ensureNamespaceRuntimeActive(&ns); err != nil {
		return "", err
	}
	return ns.Code, nil
}

// changeNamespaceCodeForAudit 解析 namespace code 仅供历史审计留痕：
// 不要求环境处于启用状态——归档甚至墓碑（永久删除）环境的记录仍在，
// 而终态善后（审批驳回/撤回/过期把变更单退回草稿）只是给既定事实补审计，
// 若因环境生命周期卡住，审批与变更单会双双僵死在待审批，且永久删除不回收它们。
// 正常交付操作的环境启用校验不受影响（仍走 changeNamespaceCode）。
func changeNamespaceCodeForAudit(db *gorm.DB, namespaceID uint) (string, error) {
	var ns model.Namespace
	err := db.First(&ns, namespaceID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", changeInvalidParam("namespace 不存在")
	}
	if err != nil {
		return "", err
	}
	return ns.Code, nil
}

// namespaceCode 解析 namespace code（服务内薄封装）。
func (s *DeliveryOrderService) namespaceCode(namespaceID uint) (string, error) {
	return changeNamespaceCode(s.db, namespaceID)
}

// writeChangeOrderAudit 在事务内写一条变更单专项审计（detail 必含 orderId；
// 绝不落文件内容 / 配置明文 / blob 数据，spec §4.8.2）。
func writeChangeOrderAudit(tx *gorm.DB, auditRepo *repository.AuditLogRepository,
	nsCode, operator, clientIP, action string, orderID uint, detail map[string]any) error {
	raw, _ := json.Marshal(detail)
	return auditRepo.WithTx(tx).Create(&model.AuditLog{
		NamespaceCode: nsCode, Operator: operator, Action: action,
		TargetType: model.TargetTypeChangeOrder, TargetRef: fmt.Sprintf("%d", orderID),
		Detail: string(raw), Result: model.ResultOK, ClientIP: clientIP,
	})
}

// writeAudit 在事务内写审计（服务内薄封装）。
func (s *DeliveryOrderService) writeAudit(tx *gorm.DB, nsCode, operator, clientIP, action string,
	orderID uint, detail map[string]any) error {
	return writeChangeOrderAudit(tx, s.auditRepo, nsCode, operator, clientIP, action, orderID, detail)
}

// normalizeChangePage 归一分页参数：页码 ≥1、页大小取默认并封顶（防异常大页拖垮查询）。
func normalizeChangePage(page, size, defaultSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = defaultSize
	}
	if size > changeOrderPageSizeMax {
		size = changeOrderPageSizeMax
	}
	return page, size
}
