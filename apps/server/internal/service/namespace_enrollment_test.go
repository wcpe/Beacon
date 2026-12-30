package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

func TestNamespaceEnrollment(t *testing.T) {
	t.Chdir(t.TempDir())
	approval, db, used := newServerLifecycleTestSuite(t)
	service := approval.preparer.(*V2ControlPlaneService)
	actor := auth.MCPPrincipal("enroll", "接入", "automation")
	space := model.Namespace{Code: "new-space", Name: "test"}
	if err := db.Create(&space).Error; err != nil {
		t.Fatal(err)
	}
	request := func(id uint, code, key string, p auth.Principal) (ApprovalTicketView, error) {
		return service.RequestInitialNamespaceToken(id, code, "首次接入独立测试空间", key, p)
	}
	for _, args := range []struct {
		id   uint
		code string
		who  auth.Principal
	}{
		{space.ID, "other", actor}, {space.ID, space.Code, auth.MCPPrincipal("observer", "只读", "observer")},
		{used.NamespaceID, "prod", actor},
	} {
		if _, err := request(args.id, args.code, "bad", args.who); err == nil {
			t.Fatal("无效申请被受理")
		}
	}
	first, err := request(space.ID, space.Code, "initial-1", actor)
	if err != nil {
		t.Fatal(err)
	}
	second, err := request(space.ID, space.Code, "initial-2", actor)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf(".beacon-enrollment/namespace-%d.token", space.ID)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("批准前已有文件")
	}
	run := func(ticket ApprovalTicketView) {
		if _, err := approval.Approve(ticket.ApprovalRequestID, auth.HumanPrincipal("operator"), "local"); err != nil {
			t.Fatal(err)
		}
		if n, err := NewApprovalWorker(approval).RunOnce(); err != nil || n != 1 {
			t.Fatalf("worker %d %v", n, err)
		}
	}
	run(first)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 || len(raw) < 20 {
		t.Fatal("交接文件无效")
	}
	if err := db.First(&space, space.ID).Error; err != nil || space.AccessTokenHash != tokenHash(string(raw)) {
		t.Fatal("文件与登记不匹配")
	}
	var events []model.AuditLog
	if err := db.Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	var records []model.ApprovalRequest
	if err := db.Find(&records).Error; err != nil {
		t.Fatal(err)
	}
	evidence, err := json.Marshal([]any{events, records, first})
	if err != nil || bytes.Contains(evidence, raw) {
		t.Fatal("明文进入审计或申请")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	run(second)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("重复签发")
	}
	if _, err := request(space.ID, space.Code, "new", actor); err == nil {
		t.Fatal("不允许覆盖已签发空间")
	}
}

func TestNamespaceEnrollmentRefusesOverwrite(t *testing.T) {
	t.Chdir(t.TempDir())
	approval, db, _ := newServerLifecycleTestSuite(t)
	service := approval.preparer.(*V2ControlPlaneService)
	space := model.Namespace{Code: "fresh", Name: "test"}
	if err := db.Create(&space).Error; err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(".beacon-enrollment", 0700); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf(".beacon-enrollment/namespace-%d.token", space.ID)
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	ticket, err := service.RequestInitialNamespaceToken(space.ID, space.Code, "保留已有文件", "existing", auth.MCPPrincipal("client", "自动化", "automation"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = approval.Approve(ticket.ApprovalRequestID, auth.HumanPrincipal("operator"), "local"); err != nil {
		t.Fatal(err)
	}
	if _, err = NewApprovalWorker(approval).RunOnce(); err != nil {
		t.Fatal(err)
	}
	if err = db.First(&space, space.ID).Error; err != nil || space.AccessTokenHash != "" {
		t.Fatal("文件冲突未回滚")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "keep" {
		t.Fatal("覆盖已有文件")
	}
}

func TestNamespaceEnrollmentRollbackAndRevalidation(t *testing.T) {
	for _, scenario := range []string{"receipt", "state", "production", "symlink", "server", "identity", "permissions"} {
		t.Run(scenario, func(t *testing.T) {
			t.Chdir(t.TempDir())
			approval, db, _ := newServerLifecycleTestSuite(t)
			svc := approval.preparer.(*V2ControlPlaneService)
			space := model.Namespace{Code: "enroll", Name: "test"}
			if err := db.Create(&space).Error; err != nil {
				t.Fatal(err)
			}
			ticket, err := svc.RequestInitialNamespaceToken(space.ID, space.Code, "验证提交失败回滚", "recheck-"+scenario, auth.MCPPrincipal("client", "自动化", "automation"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = approval.Approve(ticket.ApprovalRequestID, auth.HumanPrincipal("operator"), "local"); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "receipt":
				t.Cleanup(func() {
					if err := db.Exec("DROP TRIGGER IF EXISTS fail_receipt").Error; err != nil {
						t.Fatal(err)
					}
				})
				if err := db.Exec("CREATE TRIGGER fail_receipt BEFORE INSERT ON approval_execution_receipt BEGIN SELECT RAISE(ABORT, 'receipt failed'); END;").Error; err != nil {
					t.Fatal(err)
				}
			case "state":
				if err := db.Model(&space).Update("lifecycle", model.NamespaceLifecycleArchived).Error; err != nil {
					t.Fatal(err)
				}
			case "production":
				old := auth.MCPProductionModeEnabled()
				defer auth.SetMCPProductionMode(old)
				auth.SetMCPProductionMode(true)
			case "server":
				if err := db.Create(&model.Server{NamespaceID: space.ID, ServerID: "sample", Kind: model.ServerKindBackend}).Error; err != nil {
					t.Fatal(err)
				}
			case "identity":
				if err := db.Create(&model.AgentIdentity{NamespaceID: space.ID, IdentityID: "fixture", Kind: model.ServerKindBackend, Status: model.AgentIdentityStatusPending}).Error; err != nil {
					t.Fatal(err)
				}
			case "permissions":
				if err := os.Mkdir(".beacon-enrollment", 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(".beacon-enrollment", 0755); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(t.TempDir(), ".beacon-enrollment"); err != nil {
					t.Skip("no symlink support")
				}
			}
			if _, err = NewApprovalWorker(approval).RunOnce(); err != nil {
				t.Fatal(err)
			}
			if err = db.First(&space, space.ID).Error; err != nil || space.AccessTokenHash != "" {
				t.Fatal("失败后仍有摘要")
			}
			if _, err := os.Stat(fmt.Sprintf(".beacon-enrollment/namespace-%d.token", space.ID)); !os.IsNotExist(err) {
				t.Fatal("残留交接文件")
			}
		})
	}
}

// 回滚应跟随本次创建文件所在的目录，不能清理后来放到同名路径的其他文件。
func TestEnrollmentHandoffRollbackAfterDirectoryMove(t *testing.T) {
	t.Chdir(t.TempDir())
	var handoff enrollmentHandoff
	defer handoff.close()
	if err := handoff.write(7, "temporary"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(".beacon-enrollment", "original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(".beacon-enrollment", 0700); err != nil {
		t.Fatal(err)
	}
	const replacement = ".beacon-enrollment/namespace-7.token"
	if err := os.WriteFile(replacement, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	handoff.rollback()
	if _, err := os.Stat("original/namespace-7.token"); !os.IsNotExist(err) {
		t.Error("回滚未清除本次交接文件")
	}
	if data, err := os.ReadFile(replacement); err != nil || string(data) != "replacement" {
		t.Error("回滚不应删除或改写同名的其他文件")
	}
}
