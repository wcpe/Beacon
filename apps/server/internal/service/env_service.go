package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// EnvService 编排 env 展示维度（FR-178，见 v2-zone-authority.md §3.4/§4.1）。
// env 是纯展示 / 过滤维度：不参与隔离判定、不参与调度、不进配置作用域链；
// env→namespace 映射为整体替换语义，一个 namespace 至多属于一个 env（冲突 409 指明冲突方）。
type EnvService struct {
	db        *gorm.DB
	repo      *repository.EnvRepository
	nsRepo    *repository.NamespaceRepository
	auditRepo *repository.AuditLogRepository
}

// NewEnvService 构造服务；按映射批量解析命名空间摘要并校验目标。
func NewEnvService(
	db *gorm.DB,
	repo *repository.EnvRepository,
	nsRepo *repository.NamespaceRepository,
	auditRepo *repository.AuditLogRepository,
) *EnvService {
	return &EnvService{db: db, repo: repo, nsRepo: nsRepo, auditRepo: auditRepo}
}

// EnvNamespaceRef 是 env 映射到的单个 namespace 摘要（id + 展示名，名取 namespace.code 与 /namespaces 列表口径一致）。
type EnvNamespaceRef struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	DisplayName string `json:"displayName"`
}

// EnvView 是 env 对外视图（camelCase），含映射的 namespace 摘要。
type EnvView struct {
	ID             uint              `json:"id"`
	Name           string            `json:"name"`
	Code           string            `json:"code"`
	DisplayName    string            `json:"displayName"`
	Description    string            `json:"description"`
	MappingVersion string            `json:"mappingVersion,omitempty"`
	Namespaces     []EnvNamespaceRef `json:"namespaces"`
	NamespaceCount int               `json:"namespaceCount"`
	CreatedAt      time.Time         `json:"createdAt"`
	UpdatedAt      time.Time         `json:"updatedAt"`
}

// EnvListParams 是环境目录的服务端筛选与分页参数。
type EnvListParams struct {
	Keyword  string
	ID       *uint
	Page     int
	PageSize int
}

// EnvListPage 是环境目录分页结果。
type EnvListPage struct {
	Items []EnvView
	Total int64
}

// SetNamespacesParams 描述环境映射整体替换请求。
type SetNamespacesParams struct {
	ID              uint
	NamespaceIDs    []uint
	ExpectedVersion string
	Operator        string
	ClientIP        string
}

// List 返回全部 env 及其映射的 namespace 摘要：一次取 env / 映射 / namespace 三表内存拼装，禁循环内查库（N+1）。
func (s *EnvService) List() ([]EnvView, error) {
	envs, err := s.repo.List()
	if err != nil {
		return nil, err
	}
	mappings, err := s.repo.ListMappings()
	if err != nil {
		return nil, err
	}
	nameByID, displayNameByID, err := s.mappingNames(mappings)
	if err != nil {
		return nil, err
	}
	refsByEnv := groupNamespaceRefs(mappings, nameByID, displayNameByID)
	views := make([]EnvView, 0, len(envs))
	for i := range envs {
		views = append(views, buildEnvView(&envs[i], refsByEnv[envs[i].ID]))
	}
	return views, nil
}

// validateDirectoryQuery 三类目录共用分页边界，拒绝溢出偏移和显式无效标识，不能退回首页或全量。
func validateDirectoryQuery(page, size int, ids ...*uint) error {
	if page < 0 || size < 0 || (page > 1 && page-1 > math.MaxInt/pageSize(size)) {
		return apperr.ErrInvalidParam
	}
	for _, id := range ids {
		if id != nil && *id == 0 {
			return apperr.ErrInvalidParam
		}
	}
	return nil
}

// ListPage 返回按关键字和主键过滤后的环境分页；总数在分页前统计。
func (s *EnvService) ListPage(p EnvListParams) (EnvListPage, error) {
	if err := validateDirectoryQuery(p.Page, p.PageSize, p.ID); err != nil {
		return EnvListPage{}, err
	}
	p.PageSize = pageSize(p.PageSize)
	envs, total, err := s.repo.ListPage(repository.EnvListFilter{
		Keyword: p.Keyword, ID: p.ID, Page: p.Page, PageSize: p.PageSize,
	})
	if err != nil {
		return EnvListPage{}, err
	}
	envIDs := make([]uint, 0, len(envs))
	for i := range envs {
		envIDs = append(envIDs, envs[i].ID)
	}
	mappings, err := s.repo.ListMappingsByEnvIDs(envIDs)
	if err != nil {
		return EnvListPage{}, err
	}
	nameByID, displayNameByID, err := s.mappingNames(mappings)
	if err != nil {
		return EnvListPage{}, err
	}
	refsByEnv := groupNamespaceRefs(mappings, nameByID, displayNameByID)
	views := make([]EnvView, 0, len(envs))
	for i := range envs {
		views = append(views, buildEnvView(&envs[i], refsByEnv[envs[i].ID]))
	}
	return EnvListPage{Items: views, Total: total}, nil
}

type CreateEnvParams struct {
	Name        string
	Code        string
	DisplayName string
	Description string
	Operator    string
	ClientIP    string
}

// Create 新建 env；兼容旧 name 创建，code 为稳定标识，name 列存 displayName。
func (s *EnvService) Create(name, description, operator, clientIP string) (*EnvView, error) {
	return s.CreateWithParams(CreateEnvParams{Name: name, Description: description, Operator: operator, ClientIP: clientIP})
}

func (s *EnvService) CreateWithParams(p CreateEnvParams) (*EnvView, error) {
	code, displayName, err := normalizeStableName(p.Name, p.Code, p.DisplayName)
	if err != nil {
		return nil, err
	}
	env := &model.Env{Code: code, Name: displayName, Description: p.Description}
	detail, _ := json.Marshal(map[string]string{"code": code, "displayName": displayName})
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		exist, err := s.repo.WithTx(tx).FindByCode(code)
		if err != nil {
			return err
		}
		if exist != nil {
			return apperr.ErrEnvConflict
		}
		if err := s.repo.WithTx(tx).Create(env); err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return apperr.ErrEnvConflict
			}
			return err
		}
		return s.writeAudit(tx, model.ActionEnvCreate, env.ID, string(detail), p.Operator, p.ClientIP)
	}); err != nil {
		return nil, err
	}
	slog.Info("新建 env", "id", env.ID, "code", code, "operator", operatorOrSystem(p.Operator))
	view := buildEnvView(env, []EnvNamespaceRef{})
	return &view, nil
}

// Update 改 env 显示名 / 描述（PATCH 语义，name 作为旧 displayName 兼容；code 不可变）。
func (s *EnvService) Update(id uint, name, description *string, operator, clientIP string) (*EnvView, error) {
	if id == 0 {
		return nil, apperr.ErrInvalidParam
	}
	env, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if env == nil {
		return nil, apperr.ErrEnvNotFound
	}
	oldDisplayName := env.Name
	if err := s.applyEnvDisplayNameChange(env, nil, name); err != nil {
		return nil, err
	}
	if description != nil {
		env.Description = *description
	}
	detail, _ := json.Marshal(map[string]string{"code": env.Code, "oldDisplayName": oldDisplayName, "newDisplayName": env.Name, "description": env.Description})
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.repo.WithTx(tx).Save(env); err != nil {
			return err
		}
		return s.writeAudit(tx, model.ActionEnvUpdate, env.ID, string(detail), operator, clientIP)
	}); err != nil {
		return nil, err
	}
	slog.Info("更新 env", "id", env.ID, "code", env.Code, "operator", operatorOrSystem(operator))
	return s.viewOf(env)
}

func (s *EnvService) UpdateWithParams(id uint, code, name, displayName, description *string, operator, clientIP string) (*EnvView, error) {
	if id == 0 {
		return nil, apperr.ErrInvalidParam
	}
	env, err := s.repo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if env == nil {
		return nil, apperr.ErrEnvNotFound
	}
	if code != nil && strings.TrimSpace(*code) != env.Code {
		return nil, apperr.ErrImmutableIdentifier
	}
	oldDisplayName := env.Name
	if err := s.applyEnvDisplayNameChange(env, name, displayName); err != nil {
		return nil, err
	}
	if description != nil {
		env.Description = *description
	}
	detail, _ := json.Marshal(map[string]string{"code": env.Code, "oldDisplayName": oldDisplayName, "newDisplayName": env.Name, "description": env.Description})
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.repo.WithTx(tx).Save(env); err != nil {
			return err
		}
		return s.writeAudit(tx, model.ActionEnvUpdate, env.ID, string(detail), operator, clientIP)
	}); err != nil {
		return nil, err
	}
	slog.Info("更新 env", "id", env.ID, "code", env.Code, "operator", operatorOrSystem(operator))
	return s.viewOf(env)
}

func (s *EnvService) applyEnvDisplayNameChange(env *model.Env, name, displayName *string) error {
	next, changed, err := normalizeDisplayNamePatch(env.Code, env.Name, name, displayName)
	if err != nil {
		return err
	}
	if changed {
		env.Name = next
	}
	return nil
}
func normalizeStableName(name, code, displayName string) (string, string, error) {
	trimmedName := strings.TrimSpace(name)
	trimmedCode := strings.TrimSpace(code)
	trimmedDisplay := strings.TrimSpace(displayName)
	if trimmedCode == "" && trimmedName == "" {
		return "", "", apperr.ErrInvalidParam
	}
	if trimmedCode != "" && trimmedName != "" && trimmedName != trimmedCode {
		return "", "", apperr.ErrAmbiguousIdentifier
	}
	if trimmedCode == "" {
		trimmedCode = trimmedName
	}
	if trimmedDisplay == "" {
		trimmedDisplay = trimmedCode
	}
	if !isValidStableCode(trimmedCode) || !isValidDisplayName(trimmedDisplay) {
		return "", "", apperr.ErrInvalidParam
	}
	return trimmedCode, trimmedDisplay, nil
}

func normalizeDisplayNamePatch(code, current string, name, displayName *string) (string, bool, error) {
	if name != nil {
		if strings.TrimSpace(*name) != code {
			return "", false, apperr.ErrImmutableIdentifier
		}
	}
	if displayName == nil {
		return current, false, nil
	}
	next := strings.TrimSpace(*displayName)
	if !isValidDisplayName(next) {
		return "", false, apperr.ErrInvalidParam
	}
	if next == current {
		return current, false, nil
	}
	return next, true, nil
}

func isValidStableCode(value string) bool {
	return value != "" && utf8.RuneCountInString(value) <= 64
}

func isValidDisplayName(value string) bool {
	return value != "" && utf8.RuneCountInString(value) <= 128
}

// Delete 删 env（硬删）；env 不存在返回 NOT_FOUND。删 env 不受映射保护——映射行级联删除、
// env 消失只影响前端过滤视图不影响任何权威数据（spec §4.1）。级联删除 + env 删除 + 审计在同一事务内原子完成。
func (s *EnvService) Delete(id uint, operator, clientIP string) error {
	if id == 0 {
		return apperr.ErrInvalidParam
	}
	env, err := s.repo.FindByID(id)
	if err != nil {
		return err
	}
	if env == nil {
		return apperr.ErrEnvNotFound
	}
	detail, _ := json.Marshal(map[string]string{"code": env.Code, "displayName": env.Name})
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		if err := txRepo.DeleteMappingsByEnv(id); err != nil {
			return err
		}
		if err := txRepo.DeleteByID(id); err != nil {
			return err
		}
		return s.writeAudit(tx, model.ActionEnvDelete, id, string(detail), operator, clientIP)
	}); err != nil {
		return err
	}
	slog.Info("删除 env", "id", id, "name", env.Name, "operator", operatorOrSystem(operator))
	return nil
}

// SetNamespaces 保留旧调用方的无版本整体替换语义。
func (s *EnvService) SetNamespaces(id uint, namespaceIDs []uint, operator, clientIP string) (*EnvView, error) {
	return s.SetNamespacesWithParams(SetNamespacesParams{ID: id, NamespaceIDs: namespaceIDs, Operator: operator, ClientIP: clientIP})
}

// SetNamespacesWithParams 整体替换环境映射，并在提供版本时执行事务内并发校验。
// 被其他 env 占用的 namespace 报 409 并指明冲突方；不存在的 namespace 报 400。
func (s *EnvService) SetNamespacesWithParams(p SetNamespacesParams) (*EnvView, error) {
	if p.ID == 0 {
		return nil, apperr.ErrInvalidParam
	}
	var expected *uint64
	if p.ExpectedVersion != "" {
		version, err := strconv.ParseUint(p.ExpectedVersion, 10, 64)
		if err != nil || version == 0 || strconv.FormatUint(version, 10) != p.ExpectedVersion {
			return nil, envMappingConflict()
		}
		expected = &version
	}
	for _, id := range p.NamespaceIDs {
		if id == 0 {
			return nil, apperr.ErrInvalidParam
		}
	}
	wanted := dedupeUints(p.NamespaceIDs)
	detail, err := json.Marshal(map[string]any{"namespaceIds": wanted})
	if err != nil {
		return nil, err
	}
	var view EnvView
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := s.repo.WithTx(tx)
		advanced, err := txRepo.AdvanceMappingVersion(p.ID, expected)
		if err != nil {
			return err
		}
		env, err := txRepo.FindByID(p.ID)
		if err != nil {
			return err
		}
		if env == nil {
			return apperr.ErrEnvNotFound
		}
		if !advanced {
			return envMappingConflict()
		}
		txSvc := *s
		txSvc.repo, txSvc.nsRepo = txRepo, s.nsRepo.WithTx(tx)
		rows := buildMappingRows(p.ID, wanted)
		names, displays, err := txSvc.mappingNames(rows)
		if err != nil {
			return err
		}
		if err := ensureNamespaceRefsExist(wanted, names); err != nil {
			return err
		}
		if err := txSvc.ensureNoEnvConflict(p.ID, wanted, names); err != nil {
			return err
		}
		refs := groupNamespaceRefs(rows, names, displays)
		view = buildEnvView(env, refs[p.ID])
		if err := txRepo.DeleteMappingsByEnv(p.ID); err != nil {
			return err
		}
		if err := txRepo.CreateMappings(rows); err != nil {
			// 唯一索引兜底：并发下另一 env 抢先占用某 namespace，插入撞唯一约束也归一为映射冲突。
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return apperr.ErrEnvNamespaceConflict
			}
			return err
		}
		return s.writeAudit(tx, model.ActionEnvSetNamespaces, p.ID, string(detail), p.Operator, p.ClientIP)
	}); err != nil {
		return nil, err
	}
	slog.Info("整体替换 env 映射", "id", p.ID, "namespaceCount", len(wanted), "operator", operatorOrSystem(p.Operator))
	return &view, nil
}

func envMappingConflict() error {
	return apperr.New(http.StatusConflict, "ENV_MAPPING_VERSION_CONFLICT", "环境映射已被其他请求更新，请刷新后重试")
}

// ensureNoEnvConflict 校验待映射 namespace 未被其他 env 占用；命中则构造同码 409 错误并指明冲突方（namespace 名 + 占用 env 名）。
func (s *EnvService) ensureNoEnvConflict(envID uint, namespaceIDs []uint, nameByID map[uint]string) error {
	rows, err := s.repo.FindMappingsByNamespaceIDs(namespaceIDs)
	if err != nil {
		return err
	}
	envNameByID, err := s.envNamesByID()
	if err != nil {
		return err
	}
	conflicts := make([]string, 0)
	for i := range rows {
		if rows[i].EnvID == envID {
			continue
		}
		conflicts = append(conflicts, fmt.Sprintf("%s（env「%s」）", nameByID[rows[i].NamespaceID], envNameByID[rows[i].EnvID]))
	}
	if len(conflicts) == 0 {
		return nil
	}
	sort.Strings(conflicts)
	return apperr.New(http.StatusConflict, apperr.ErrEnvNamespaceConflict.Code,
		"以下 namespace 已归属其他 env，请先从对方移除："+strings.Join(conflicts, "、"))
}

// mappingNames 仅批量读取被引用的空间。失效映射保留原主键以便移除，但不能充当可用身份。
func (s *EnvService) mappingNames(mappings []model.EnvNamespace) (map[uint]string, map[uint]string, error) {
	ids := make([]uint, len(mappings))
	for i := range mappings {
		ids[i] = mappings[i].NamespaceID
	}
	namespaces, err := s.nsRepo.FindByIDs(ids)
	if err != nil {
		return nil, nil, err
	}
	nameByID := make(map[uint]string, len(namespaces))
	displayNameByID := make(map[uint]string, len(namespaces))
	for i := range namespaces {
		if namespaceLifecycleValue(&namespaces[i]) == model.NamespaceLifecycleTombstoned {
			continue
		}
		nameByID[namespaces[i].ID] = namespaces[i].Code
		displayNameByID[namespaces[i].ID] = namespaces[i].Name
	}
	return nameByID, displayNameByID, nil
}

// envNamesByID 一次取全部 env 建 id→name 映射（冲突提示解析占用 env 名）。
func (s *EnvService) envNamesByID() (map[uint]string, error) {
	envs, err := s.repo.List()
	if err != nil {
		return nil, err
	}
	nameByID := make(map[uint]string, len(envs))
	for i := range envs {
		nameByID[envs[i].ID] = envs[i].Code
	}
	return nameByID, nil
}

// viewOf 补齐单个 env 的映射摘要视图。
func (s *EnvService) viewOf(env *model.Env) (*EnvView, error) {
	mappings, err := s.repo.ListMappingsByEnv(env.ID)
	if err != nil {
		return nil, err
	}
	nameByID, displayNameByID, err := s.mappingNames(mappings)
	if err != nil {
		return nil, err
	}
	refs := make([]EnvNamespaceRef, 0, len(mappings))
	for i := range mappings {
		id := mappings[i].NamespaceID
		refs = append(refs, EnvNamespaceRef{ID: id, Name: nameByID[id], Code: nameByID[id], DisplayName: displayNameByID[id]})
	}
	view := buildEnvView(env, refs)
	return &view, nil
}

// writeAudit 在事务内落一条 env 域专项审计（对象类型固定 env，targetRef 取 env 行数字 id）。
func (s *EnvService) writeAudit(tx *gorm.DB, action string, envID uint, detail, operator, clientIP string) error {
	return s.auditRepo.WithTx(tx).Create(&model.AuditLog{
		Operator:   operatorOrSystem(operator),
		Action:     action,
		TargetType: model.TargetTypeEnv,
		TargetRef:  fmt.Sprintf("%d", envID),
		Detail:     detail,
		Result:     model.ResultOK,
		ClientIP:   clientIP,
	})
}

// buildEnvView 组装单个 env 视图（refs 已按 namespace 排好，nil 归一为空数组）。
func buildEnvView(env *model.Env, refs []EnvNamespaceRef) EnvView {
	if refs == nil {
		refs = []EnvNamespaceRef{}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].ID < refs[j].ID })
	return EnvView{
		ID: env.ID, Name: env.Code, Code: env.Code, DisplayName: env.Name, Description: env.Description,
		MappingVersion: strconv.FormatUint(env.MappingVersion, 10), Namespaces: refs, NamespaceCount: len(refs),
		CreatedAt: env.CreatedAt, UpdatedAt: env.UpdatedAt,
	}
}

// groupNamespaceRefs 把映射行按 env 分组为 namespace 摘要（名取自 id→name 映射，未知名回退空串）。
func groupNamespaceRefs(mappings []model.EnvNamespace, nameByID, displayNameByID map[uint]string) map[uint][]EnvNamespaceRef {
	byEnv := make(map[uint][]EnvNamespaceRef)
	for i := range mappings {
		envID := mappings[i].EnvID
		id := mappings[i].NamespaceID
		byEnv[envID] = append(byEnv[envID], EnvNamespaceRef{ID: id, Name: nameByID[id], Code: nameByID[id], DisplayName: displayNameByID[id]})
	}
	return byEnv
}

// ensureNamespaceRefsExist 校验待映射 namespace 全部存在（不存在返回 400）。
func ensureNamespaceRefsExist(namespaceIDs []uint, nameByID map[uint]string) error {
	for _, id := range namespaceIDs {
		if _, ok := nameByID[id]; !ok {
			return apperr.ErrEnvNamespaceNotFound
		}
	}
	return nil
}

// buildMappingRows 把 namespace id 列表构造为某 env 的映射行。
func buildMappingRows(envID uint, namespaceIDs []uint) []model.EnvNamespace {
	rows := make([]model.EnvNamespace, 0, len(namespaceIDs))
	for _, nsID := range namespaceIDs {
		rows = append(rows, model.EnvNamespace{EnvID: envID, NamespaceID: nsID})
	}
	return rows
}

// dedupeUints 去重并保序（整体替换映射前归一 namespace id 列表，容忍前端重复传入）。
func dedupeUints(ids []uint) []uint {
	seen := make(map[uint]struct{}, len(ids))
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
