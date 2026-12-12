package handler

import (
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// findTimelineEvent 在时间线里按 type 找事件，找不到返回 nil。
func findTimelineEvent(timeline []map[string]any, eventType string) map[string]any {
	for _, item := range timeline {
		if item["type"] == eventType {
			return item
		}
	}
	return nil
}

// TestApprovalTimelineDecisionType 覆盖 withdrawn / rejected / approved 三分支的决策事件 type 与 actor。
func TestApprovalTimelineDecisionType(t *testing.T) {
	created := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)

	t.Run("撤回：决策事件为 withdrawn 且 actor 取申请人", func(t *testing.T) {
		finished := created.Add(time.Minute)
		// 撤回路径在服务层不写 decider_type/decider_id，只写 finished_at。
		req := model.ApprovalRequest{
			CreatedAt: created, FinishedAt: &finished, Status: model.ApprovalStatusWithdrawn,
			RequesterType: auth.PrincipalKindHuman, RequesterID: "alice", RequestReason: "改主意了",
		}
		timeline := approvalTimeline(req)
		event := findTimelineEvent(timeline, model.ApprovalStatusWithdrawn)
		if event == nil {
			t.Fatalf("撤回应产出 withdrawn 事件，实际 %+v", timeline)
		}
		if event["actorType"] != auth.PrincipalKindHuman || event["actorId"] != "alice" {
			t.Fatalf("撤回事件的 actor 应为申请人本人，实际 %+v", event)
		}
		if findTimelineEvent(timeline, "approved") != nil {
			t.Fatalf("撤回不得被标成 approved，实际 %+v", timeline)
		}
	})

	t.Run("驳回：决策事件为 rejected 且 actor 取决策者", func(t *testing.T) {
		decided := created.Add(time.Minute)
		req := model.ApprovalRequest{
			CreatedAt: created, DecidedAt: &decided, FinishedAt: &decided, Status: model.ApprovalStatusRejected,
			RequesterType: auth.PrincipalKindHuman, RequesterID: "alice",
			DeciderType: auth.PrincipalKindHuman, DeciderID: "bob", DecisionReason: "风险过高",
		}
		timeline := approvalTimeline(req)
		event := findTimelineEvent(timeline, model.ApprovalStatusRejected)
		if event == nil {
			t.Fatalf("驳回应产出 rejected 事件，实际 %+v", timeline)
		}
		if event["actorType"] != auth.PrincipalKindHuman || event["actorId"] != "bob" || event["note"] != "风险过高" {
			t.Fatalf("驳回事件的 actor 应为决策者，实际 %+v", event)
		}
		if findTimelineEvent(timeline, "approved") != nil {
			t.Fatalf("驳回不得被标成 approved，实际 %+v", timeline)
		}
	})

	t.Run("批准：决策事件为 approved 且 actor 取决策者", func(t *testing.T) {
		decided := created.Add(time.Minute)
		req := model.ApprovalRequest{
			CreatedAt: created, DecidedAt: &decided, Status: model.ApprovalStatusExecuting,
			RequesterType: auth.PrincipalKindHuman, RequesterID: "alice",
			DeciderType: auth.PrincipalKindHuman, DeciderID: "bob",
		}
		timeline := approvalTimeline(req)
		event := findTimelineEvent(timeline, "approved")
		if event == nil {
			t.Fatalf("批准应产出 approved 事件，实际 %+v", timeline)
		}
		if event["actorType"] != auth.PrincipalKindHuman || event["actorId"] != "bob" {
			t.Fatalf("批准事件的 actor 应为决策者，实际 %+v", event)
		}
	})

	t.Run("未决策：只有 requested 事件", func(t *testing.T) {
		req := model.ApprovalRequest{
			CreatedAt: created, Status: model.ApprovalStatusPending,
			RequesterType: auth.PrincipalKindHuman, RequesterID: "alice", RequestReason: "申请归档",
		}
		timeline := approvalTimeline(req)
		if len(timeline) != 1 || timeline[0]["type"] != "requested" || timeline[0]["actorId"] != "alice" {
			t.Fatalf("待处理只应有 requested 事件，实际 %+v", timeline)
		}
	})
}
