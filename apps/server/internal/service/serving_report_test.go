package service

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

func confirmedServingTest(t *testing.T) *servingTest {
	t.Helper()
	f := newServingTest(t)
	f.send()
	f.change(false, true)
	f.target.OperationID = servingOperation
	f.target.AdmissionsClosed = true
	f.send()
	f.players(0)
	f.want(servingDrained)
	return f
}

// 业务报告已表明有新的写入。即使本轮游标因数据库故障没有更新，也不能沿用旧的零水位。
func TestServingReportWriteFailureRevokesStopEvidence(t *testing.T) {
	f := confirmedServingTest(t)
	if err := f.db.Exec("CREATE TRIGGER deny_cursor BEFORE UPDATE ON serving_fence BEGIN SELECT RAISE(ABORT, 'cursor unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	f.target.Sequence++
	late := f.target
	f.target.Sequence++
	f.target.PendingWrites = 1
	if _, err := f.control.Report(t.Context(), f.id, f.boot, f.target); err == nil {
		t.Fatal("本次游标更新应失败")
	}
	if err := f.db.Exec("DROP TRIGGER deny_cursor").Error; err != nil {
		t.Fatal(err)
	}
	if v := f.want(servingUnknown); !v.Draining || v.OperationID != servingOperation {
		t.Fatal("撤销报告不能改变管理侧排空意图")
	}
	if _, err := f.control.Report(t.Context(), f.id, f.boot, late); !errors.Is(err, errServingConflict) {
		t.Fatalf("写入失败后，迟到的中间零帧不能恢复停服许可，实际 %v", err)
	}
	f.want(servingUnknown)
	f.send()
	f.want(servingDraining)
	f.target.PendingWrites = 0
	f.send()
	f.want(servingDrained)
}

// 在第一份报告取得游标更新权后插入第二个请求，模拟旧报告在新异常之后才完成。
func TestServingConcurrentInvalidationWins(t *testing.T) {
	for _, malformed := range []bool{false, true} {
		name := "新报告被并发拒绝"
		if malformed {
			name = "新报告缺少必要字段"
		}
		t.Run(name, func(t *testing.T) {
			f := confirmedServingTest(t)
			repo := repository.NewServingRepository(f.db)
			target, err := repo.Target(f.id.Namespace, f.id.ServerID, false)
			if err != nil {
				t.Fatal(err)
			}
			op, err := repo.Operation(servingOperation)
			if err != nil {
				t.Fatal(err)
			}
			active := true
			if err = f.db.Callback().Update().Before("gorm:update").Register("test:hold_cursor", func(_ *gorm.DB) {
				if !active {
					return
				}
				active = false
				if f.control.snapshot(target, op).SafeToStop {
					t.Error("游标写入未决时不能确认旧的安全停服结论")
				}
				if malformed {
					f.control.Invalidate(f.id, f.boot)
					return
				}
				later := f.target
				later.PendingWrites = 1
				later.Sequence++
				if _, overlap := f.control.Report(t.Context(), f.id, f.boot, later); !errors.Is(overlap, errServingConflict) {
					t.Errorf("并发请求必须重新上报，实际 %v", overlap)
				}
			}); err != nil {
				t.Fatal(err)
			}
			f.target.Sequence++
			if _, err = f.control.Report(t.Context(), f.id, f.boot, f.target); !errors.Is(err, errServingConflict) {
				t.Errorf("已撤销的报告不能回送成功，实际 %v", err)
			}
			if active {
				t.Fatal("未进入游标更新窗口")
			}
			f.want(servingUnknown)
			f.target.Sequence++
			f.send()
			f.want(servingDrained)
		})
	}
}

// 进程号不变、插件启动标识发生变化时不能继承旧安全证据，也不能把插件重载视为 JVM 换代。
func TestServingSameProcessNewBootStaysClosed(t *testing.T) {
	f := confirmedServingTest(t)
	f.boot = "boot-reloaded"
	if err := f.db.Model(&model.AgentIdentity{}).Where("identity_id=?", f.id.IdentityID).Update("boot_id", f.boot).Error; err != nil {
		t.Fatal(err)
	}
	f.attach()
	f.target.Sequence = 1
	if _, err := f.control.Report(t.Context(), f.id, f.boot, f.target); !errors.Is(err, errServingConflict) {
		t.Fatalf("同一业务进程的不同启动标识不得复用旧序号，实际 %v", err)
	}
	if v := f.want(servingUnknown); !v.Draining || v.OperationID != servingOperation {
		t.Fatal("身份变化不能解除受管排空")
	}
	f.change(true, false)
}
