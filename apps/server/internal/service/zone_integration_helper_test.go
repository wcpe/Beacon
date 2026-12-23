//go:build integration

package service

import "github.com/wcpe/Beacon/apps/server/internal/model"

// AssignZoneForIntegrationTest 仅供带 integration 标签的黑盒测试构造既有 V1 指派状态。
// 正式管理面必须经审批适配器，不能调用此测试桥。
func AssignZoneForIntegrationTest(s *ZoneService, ns, serverID, group, zone, operator, note, clientIP string) (*model.ZoneAssignment, error) {
	return s.applyAssignForTest(ns, serverID, group, zone, operator, note, clientIP)
}
