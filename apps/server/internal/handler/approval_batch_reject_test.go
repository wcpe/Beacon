package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// batchRejectStub 是批量拒绝的服务替身：failOn 中的 requestID 返回指定错误，其余成功。
type batchRejectStub struct {
	approvalServiceStub
	calls  []string
	failOn map[string]error
	called bool
}

func (s *batchRejectStub) Reject(ref string, _ auth.Principal, _ string, _ string) (model.ApprovalRequest, error) {
	s.called = true
	s.calls = append(s.calls, ref)
	if err, fail := s.failOn[ref]; fail {
		return model.ApprovalRequest{}, err
	}
	return model.ApprovalRequest{ID: 7, RequestID: ref, Status: model.ApprovalStatusRejected}, nil
}

func newBatchRejectRequest(t *testing.T, body string, principal auth.Principal) (*httptest.ResponseRecorder, *http.Request) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/admin/v2/approval-requests/batch-reject", strings.NewReader(body))
	if principal.Kind != "" || principal.ID != "" {
		req = req.WithContext(auth.WithPrincipal(req.Context(), principal))
	}
	return httptest.NewRecorder(), req
}

func doBatchReject(h *ApprovalHandler, resp *httptest.ResponseRecorder, req *http.Request) {
	h.BatchReject(resp, req)
}

// TestApprovalHandlerBatchRejectPartialSuccess 验证逐条继续式执行：
// 单条失败不阻断其余，响应 200 + 逐条 ok/error 结果矩阵，且每条都以批量理由调用服务。
func TestApprovalHandlerBatchRejectPartialSuccess(t *testing.T) {
	stub := &batchRejectStub{failOn: map[string]error{
		"apr_missing": apperr.ErrApprovalNotFound,
		"apr_done":    apperr.ErrIllegalState,
	}}
	h := NewApprovalHandler(stub)
	body := `{"requestIds":["apr_ok1","apr_missing","apr_ok2","apr_done"],"reason":"集中清理过期申请"}`
	resp, req := newBatchRejectRequest(t, body, auth.HumanPrincipal("bob"))
	doBatchReject(h, resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("部分失败不得拖垮整体，应 200，实际 %d body=%s", resp.Code, resp.Body.String())
	}
	var out struct {
		Results []struct {
			RequestID string `json:"requestId"`
			OK        bool   `json:"ok"`
			Error     string `json:"error"`
		} `json:"results"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &out); err != nil {
		t.Fatalf("响应解析失败: %v body=%s", err, resp.Body.String())
	}
	if len(out.Results) != 4 {
		t.Fatalf("应有 4 条结果，实际 %d：%s", len(out.Results), resp.Body.String())
	}
	wantOK := []bool{true, false, true, false}
	for i, result := range out.Results {
		if result.OK != wantOK[i] {
			t.Fatalf("第 %d 条 ok 应为 %v：%+v", i, wantOK[i], result)
		}
		if result.OK && result.Error != "" {
			t.Fatalf("成功行不得带 error：%+v", result)
		}
		if !result.OK && result.Error == "" {
			t.Fatalf("失败行必须带 error 文案：%+v", result)
		}
	}
	if fmt.Sprint(stub.calls) != "[apr_ok1 apr_missing apr_ok2 apr_done]" {
		t.Fatalf("失败不得阻断后续调用，实际调用序列 %v", stub.calls)
	}
}

// TestApprovalHandlerBatchRejectValidation 覆盖请求校验失败矩阵：
// 非法 JSON / 空数组 / 超 50 条 / 缺 reason / 空白 reason 都在进入服务前被拒，服务零调用。
func TestApprovalHandlerBatchRejectValidation(t *testing.T) {
	tooMany := make([]string, 0, approvalBatchRejectMaxIDs+1)
	for i := 0; i <= approvalBatchRejectMaxIDs; i++ {
		tooMany = append(tooMany, fmt.Sprintf("apr_%d", i))
	}
	tooManyJSON, _ := json.Marshal(map[string]any{"requestIds": tooMany, "reason": "清理"})

	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"非法 JSON", `{not json`, http.StatusBadRequest},
		{"空数组", `{"requestIds":[],"reason":"清理"}`, http.StatusBadRequest},
		{"缺 requestIds", `{"reason":"清理"}`, http.StatusBadRequest},
		{"超 50 条", string(tooManyJSON), http.StatusBadRequest},
		{"缺 reason", `{"requestIds":["apr_1"]}`, http.StatusBadRequest},
		{"空白 reason", `{"requestIds":["apr_1"],"reason":"   "}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &batchRejectStub{}
			h := NewApprovalHandler(stub)
			resp, req := newBatchRejectRequest(t, tc.body, auth.HumanPrincipal("bob"))
			doBatchReject(h, resp, req)
			if resp.Code != tc.want {
				t.Fatalf("应 %d，实际 %d body=%s", tc.want, resp.Code, resp.Body.String())
			}
			if stub.called {
				t.Fatalf("校验失败不得调用服务，实际调用 %v", stub.calls)
			}
		})
	}
}

// TestApprovalHandlerBatchRejectPermission 验证权限与单条拒绝一致：
// 未认证 401；缺 approval.decide 能力的人工主体 403；机器主体 403（机器独决违背分权）；均零服务调用。
func TestApprovalHandlerBatchRejectPermission(t *testing.T) {
	body := `{"requestIds":["apr_1"],"reason":"清理"}`
	humanNoDecide := auth.HumanPrincipal("viewer").RemoveCapability(auth.CapabilityApprovalDecide)
	machine := auth.MCPPrincipal("client-1", "自动化", model.MCPClientProfileAutomation)

	for _, tc := range []struct {
		name      string
		principal auth.Principal
		want      int
	}{
		{"未认证", auth.Principal{}, http.StatusUnauthorized},
		{"人工缺能力", humanNoDecide, http.StatusForbidden},
		{"机器主体", machine, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &batchRejectStub{}
			h := NewApprovalHandler(stub)
			resp, req := newBatchRejectRequest(t, body, tc.principal)
			doBatchReject(h, resp, req)
			if resp.Code != tc.want {
				t.Fatalf("应 %d，实际 %d body=%s", tc.want, resp.Code, resp.Body.String())
			}
			if stub.called {
				t.Fatalf("权限拒绝不得调用服务，实际调用 %v", stub.calls)
			}
		})
	}
}

// 编译期保障：替身始终满足处理器依赖的服务接口。
var _ ApprovalService = (*batchRejectStub)(nil)
