package service

import (
	"slices"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/alert"
)

// MCPObserveAlertReader 与管理台的站内信通道共用同一来源。
type MCPObserveAlertReader interface {
	List() []alert.Alert
}

// MCPObserveInbox 只提供站内信元数据查询，不暴露原始通知和节点地址。
type MCPObserveInbox struct {
	reader MCPObserveAlertReader
}

// NewMCPObserveInbox 装配已有站内信来源。
func NewMCPObserveInbox(reader MCPObserveAlertReader) *MCPObserveInbox {
	if reader == nil {
		return nil
	}
	return &MCPObserveInbox{reader: reader}
}

// MCPInboxItem 表示站内信中一次服务器状态迁移。
type MCPInboxItem struct {
	Namespace  string    `json:"namespace"`
	ServerID   string    `json:"serverId"`
	PrevStatus string    `json:"prevStatus"`
	Status     string    `json:"status"`
	At         time.Time `json:"at"`
}

// List 在分页前应用冻结范围；空映射不回退到全部。
func (s *MCPObserveInbox) List(scope ObservationScope) []MCPInboxItem {
	items := make([]MCPInboxItem, 0)
	for _, item := range s.reader.List() {
		if scope.All || slices.Contains(scope.NamespaceCodes, item.Namespace) {
			items = append(items, MCPInboxItem{item.Namespace, item.ServerID, item.PrevStatus, item.Status, item.At})
		}
	}
	return items
}

// NarrowToCode 在已解析的观测范围内定位唯一空间，避免同名服务器的健康视图串到其他空间。
func (r *ObservationScopeResolver) NarrowToCode(scope ObservationScope, code string) (ObservationScope, error) {
	if code == "" {
		return scope, nil
	}
	ns, err := r.namespaces.FindByCode(code)
	if err != nil {
		return ObservationScope{}, err
	}
	if ns == nil || ns.Code != code || !scope.Contains(ns.ID) {
		return ObservationScope{}, apperr.ErrInvalidObservationScope
	}
	one := observationScope(false, []uint{ns.ID})
	one.NamespaceCodes = []string{code}
	return one, nil
}

// SummaryInScope 复用旧版实时负载算法，先收窄在线实例，再汇总各项均值。
func (s *MetricService) SummaryInScope(scope ObservationScope) Summary {
	if scope.All {
		return s.Summary("")
	}
	if scope.Empty() {
		return Summarize(nil)
	}
	if len(scope.NamespaceCodes) == 1 {
		return s.Summary(scope.NamespaceCodes[0])
	}
	allowed := make(map[string]bool, len(scope.NamespaceCodes))
	for _, code := range scope.NamespaceCodes {
		allowed[code] = true
	}
	instances := s.registry.List(runtime.Filter{Status: runtime.StatusOnline})
	return Summarize(slices.DeleteFunc(instances, func(item *runtime.Instance) bool { return !allowed[item.Namespace] }))
}

// TrendInScope 先查冻结范围内的原始样本，不能对各空间的平均值求二次平均。
func (s *MetricService) TrendInScope(scope ObservationScope, q TrendQuery) ([]TrendPoint, error) {
	if scope.All {
		return s.Trend(q)
	}
	if q.Namespace != "" {
		if !slices.Contains(scope.NamespaceCodes, q.Namespace) {
			return nil, apperr.ErrInvalidObservationScope
		}
		return s.Trend(q)
	}
	from, to, err := s.resolveWindow(q)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.QueryInNamespaces(scope.NamespaceCodes, q.ServerID, from, to)
	if err != nil {
		return nil, err
	}
	if q.Bucket <= 0 {
		q.Bucket = autoBucket(to.Sub(from))
	}
	return Downsample(rows, q.Bucket), nil
}
