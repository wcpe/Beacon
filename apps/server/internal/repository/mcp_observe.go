package repository

import (
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// QueryInNamespaces 在降采样前仅取冻结集合内的旧版负载样本，多空间合并为一次查询。
func (r *MetricSampleRepository) QueryInNamespaces(codes []string, serverID string, from, to time.Time) ([]model.MetricSample, error) {
	if len(codes) == 0 {
		return []model.MetricSample{}, nil
	}
	q := r.db.Model(&model.MetricSample{}).Where("namespace IN ? AND sampled_at >= ? AND sampled_at <= ?", codes, from, to)
	if serverID != "" {
		q = q.Where("server_id = ?", serverID)
	}
	var items []model.MetricSample
	if err := q.Order("sampled_at ASC, id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}
