package server

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	applog "github.com/wcpe/Beacon/apps/server/internal/pkg/log"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

func TestMCPDiagnosticsWindowValidationAndAudit(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	srv := f.server(t)
	observer := f.registry.NewMCPServer(auth.MCPPrincipal("reader", "观察者", model.MCPClientProfileObserver))
	for _, tool := range []string{"system.logs.recent", "system.errors.recent", "system.tasks.failures"} {
		if _, err := callMCPTool(t, observer, "beacon."+tool, map[string]any{"reason": "排查"}); err == nil {
			t.Fatalf("观察者不应发现 %s", tool)
		}
		for _, bad := range []int{-1, 10081} {
			observeRejected(t, srv, tool, map[string]any{"reason": "排查", "lookbackMinutes": bad})
		}
		for _, minutes := range []int{60, 0, 1, 10080} {
			args := map[string]any{"reason": "核对窗口"}
			if minutes != 60 {
				args["lookbackMinutes"] = minutes
			}
			before := time.Now().UnixMilli()
			out := observeOK(t, srv, tool, args)
			window, ok := out["window"].(map[string]any)
			if !ok || window["lookbackMinutes"] != float64(minutes) {
				t.Fatalf("%s 窗口缺失或不符：%v", tool, out)
			}
			to, ok := window["toMs"].(float64)
			if !ok || int64(to) < before || int64(to) > time.Now().UnixMilli() {
				t.Fatalf("%s 窗口终点不是本次采样时间：%v", tool, window)
			}
			from, ok := window["fromMs"]
			if !ok || (minutes == 0 && from != nil) || (minutes > 0 && from != to-float64(minutes*60000)) {
				t.Fatalf("%s 窗口起点错误：%v", tool, window)
			}
			var row model.AuditLog
			if err := f.db.Where("action = ?", model.ActionDiagnosticView).Last(&row).Error; err != nil {
				t.Fatal(err)
			}
			var detail map[string]any
			if err := json.Unmarshal([]byte(row.Detail), &detail); err != nil || detail["tool"] != "beacon."+tool || detail["reason"] != args["reason"] || !reflect.DeepEqual(window, detail["window"]) {
				t.Fatalf("%s 查看审计与实际窗口、理由不一致：%s，%v", tool, row.Detail, err)
			}
		}
	}
	if n := f.auditTotal(t, model.ActionDiagnosticView); n != 12 {
		t.Fatalf("只应记录成功的查看：%d", n)
	}
}

func TestMCPDiagnosticsLogFilterBeforeLimit(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	srv := f.server(t)
	oldLogger := slog.Default()
	applog.Setup("INFO")
	t.Cleanup(func() { slog.SetDefault(oldLogger) })
	now := time.Now().UTC()
	keyword := "诊断窗口-" + strconv.FormatInt(now.UnixNano(), 10)
	// 晚到的旧日志和未来时间记录都不能抢占窗口内条目的名额。
	for _, minutes := range []int{-30, -10, -90, 10} {
		record := slog.NewRecord(now.Add(time.Duration(minutes)*time.Minute), slog.LevelWarn, keyword+"/"+strconv.Itoa(minutes), 0)
		if err := slog.Default().Handler().Handle(t.Context(), record); err != nil {
			t.Fatal(err)
		}
	}
	args := map[string]any{"reason": "排查日志", "limit": 1, "keyword": keyword, "level": "WARN"}
	out := observeOK(t, srv, "system.logs.recent", args)
	if items := mcpItems(t, out); out["total"] != float64(2) || len(items) != 1 || items[0]["message"] != keyword+"/-10" {
		t.Fatalf("应先过滤缓冲区并计数，再限条：%v", out)
	}
	args["lookbackMinutes"] = 0
	history := observeOK(t, srv, "system.logs.recent", args)
	if history["total"] != float64(3) {
		t.Fatalf("历史样本应包括旧日志且排除未来记录：%v", history)
	}
	errors := observeOK(t, srv, "system.errors.recent", map[string]any{"reason": "排查错误", "limit": 1})
	if logs := errors["logs"].([]any); len(logs) != 1 || logs[0].(map[string]any)["message"] != keyword+"/-10" {
		t.Fatalf("错误视图应先过滤再限条：%v", errors)
	}
	for _, view := range []map[string]any{out, errors} {
		if view["logSource"] != "process_buffer" || view["logCapacity"] != float64(applog.RecentLogCapacity) {
			t.Fatalf("日志应标明进程内样本来源和容量：%v", view)
		}
	}
}

func TestMCPDiagnosticsErrorsWindowAndResults(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	var invocations []model.MCPInvocation
	for _, minutes := range []int{-48 * 60, -120, -30, -20, 10} {
		at := now.Add(time.Duration(minutes) * time.Minute)
		if err := f.db.Create(&model.AuditLog{Result: model.ResultFail, CreatedAt: at, Detail: observeSecret}).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Create(&model.Notification{Level: model.NotificationLevelCritical, CreatedAt: at}).Error; err != nil {
			t.Fatal(err)
		}
		invocations = append(invocations, model.MCPInvocation{
			InvocationID: store.NewUUIDv7(at.UnixMilli()), CreatedAt: at, Result: model.MCPInvocationResultFail,
			ErrorSummary: "出错 token=" + observeSecret,
		})
	}
	rejectedAt := now.Add(-5 * time.Minute)
	invocations = append(invocations, model.MCPInvocation{
		InvocationID: store.NewUUIDv7(rejectedAt.UnixMilli()), CreatedAt: rejectedAt, Result: model.MCPInvocationResultRejected,
	})
	if _, err := repository.NewMCPInvocationRepository(f.db).FlushDaily(invocations); err != nil {
		t.Fatal(err)
	}
	srv := f.server(t)
	for _, tc := range []struct{ minutes, limit, total, failures, rejected int }{
		{60, 1, 2, 1, 1}, {1, 2, 0, 0, 0}, {72 * 60, 10, 4, 4, 1}, {0, 10, 4, 4, 1},
	} {
		args := map[string]any{"reason": "核对失败调用", "limit": tc.limit}
		if tc.minutes != 60 {
			args["lookbackMinutes"] = tc.minutes
		}
		out := observeOK(t, srv, "system.errors.recent", args)
		for _, key := range []string{"failedAudits", "criticalNotifications"} {
			group := out[key].(map[string]any)
			if items := mcpItems(t, group); group["total"] != float64(tc.total) || len(items) != min(tc.total, tc.limit) || (len(items) != 0 && items[0]["id"] != float64(4)) {
				t.Fatalf("%s 时间过滤或计数错误，窗口 %d 分钟：%v", key, tc.minutes, group)
			}
		}
		byResult := out["mcpInvocations"].(map[string]any)
		for result, want := range map[string]int{"fail": tc.failures, "rejected": tc.rejected} {
			items := byResult[result].([]any)
			if len(items) != want || (want != 0 && items[0].(map[string]any)["result"] != result) {
				t.Fatalf("拒绝与执行失败应独立限条，窗口 %d 分钟：%v", tc.minutes, byResult)
			}
		}
		legacy := out["failedMCPInvocations"].([]any)
		if len(legacy) != min(tc.failures+tc.rejected, tc.limit) || (len(legacy) != 0 && legacy[0].(map[string]any)["result"] != "rejected") {
			t.Fatalf("旧字段仍应合并两类结果再限条：%v", legacy)
		}
	}
}

func TestMCPDiagnosticsTasksUseTerminalTime(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	if err := f.db.AutoMigrate(&model.ReverseFetchTask{}); err != nil {
		t.Fatal(err)
	}
	f.registry.management.ReverseFetch = service.NewReverseFetchTaskService(f.db, repository.NewReverseFetchTaskRepository(f.db), nil, nil, f.audits, f.registry.settings)
	now := time.Now().UTC()
	old := now.Add(-24 * time.Hour)
	for i, minutes := range []int{-5, -20, -120, 10, -35} {
		at := now.Add(time.Duration(minutes) * time.Minute)
		job := model.ArchiveJob{Status: model.ArchiveJobFailed, CreatedAt: old, FinishedAt: &at, Error: "出错 token=" + observeSecret}
		task := model.ReverseFetchTask{ServerID: strconv.Itoa(i), Status: model.ReverseFetchTaskFailed, CreatedAt: old, ActiveAt: at, UpdatedAt: now, LastError: job.Error}
		if i == 1 {
			// 旧数据没有收尾时间时使用可核实的回退字段，不能把它包装成精确失败时间。
			job.CreatedAt, job.FinishedAt, task.ActiveAt, task.UpdatedAt = at, nil, model.SoftDeleteSentinel, at
		}
		if err := f.db.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		// 跳过新建钩子的哨兵归一化，模拟历史记录中的零时间。
		if minutes == -35 {
			if err := f.db.Model(&task).UpdateColumns(map[string]any{"active_at": time.Time{}, "updated_at": at}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	srv := f.server(t)
	out := observeOK(t, srv, "system.tasks.failures", map[string]any{"reason": "检查近期失败", "limit": 1})
	history := observeOK(t, srv, "system.tasks.failures", map[string]any{"reason": "回查历史", "lookbackMinutes": 0})
	for key, fields := range map[string][2]string{"archiveJobs": {"finishedAt", "createdAt"}, "reverseFetchTasks": {"activeAt", "updatedAt"}} {
		group := out[key].(map[string]any)
		if items := mcpItems(t, group); group["total"] != float64(3) || len(items) != 1 || group["timeField"] != fields[0] || items[0]["timeSource"] != fields[0] || items[0]["failureTime"] != now.Add(-5*time.Minute).Format(time.RFC3339) {
			t.Fatalf("%s 应按终态时间而非创建时间、主键或更新顺序过滤和排序：%v", key, group)
		}
		all := history[key].(map[string]any)
		items := mcpItems(t, all)
		if all["total"] != float64(4) || len(items) != 4 || items[1]["timeSource"] != fields[1] || items[2]["failureTime"] != now.Add(-35*time.Minute).Format(time.RFC3339) {
			t.Fatalf("%s 历史任务应标注回退时间且排除未来记录：%v", key, all)
		}
		if key == "reverseFetchTasks" && items[2]["timeSource"] != "updatedAt" {
			t.Fatalf("零时间应与哨兵一样回退到更新时刻：%v", items[2])
		}
	}
}

func TestMCPDiagnosticsClosedWindowBeforePaging(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	if err := f.db.AutoMigrate(&model.ReverseFetchTask{}); err != nil {
		t.Fatal(err)
	}
	reverse := repository.NewReverseFetchTaskRepository(f.db)
	to := time.Date(2026, 6, 2, 0, 30, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	for i, at := range []time.Time{from.Add(-time.Millisecond), from, to, to.Add(time.Millisecond)} {
		if err := f.db.Create(&model.Notification{CreatedAt: at}).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Create(&model.ArchiveJob{Status: model.ArchiveJobFailed, FinishedAt: &at}).Error; err != nil {
			t.Fatal(err)
		}
		if err := reverse.Create(&model.ReverseFetchTask{ServerID: strconv.Itoa(i), Status: model.ReverseFetchTaskFailed, ActiveAt: at, SelectedPaths: observeSecret}); err != nil {
			t.Fatal(err)
		}
	}
	notices, count, err := f.registry.notifications.List(repository.NotificationListFilter{From: from, To: to, Page: 2, Size: 1})
	if err != nil || count != 2 || len(notices) != 1 || !notices[0].CreatedAt.Equal(from) {
		t.Fatalf("通知应先按闭区间筛选，再取第二页：%v，%d，%v", notices, count, err)
	}
	jobs, err := f.registry.management.Archive.ListJobs(repository.ArchiveJobFilter{Status: model.ArchiveJobFailed, FinishedFrom: from, FinishedTo: to, Page: 2, PageSize: 1})
	if err != nil || jobs.Total != 2 || len(jobs.Items) != 1 || *jobs.Items[0].FinishedAt != from.Format(time.RFC3339) {
		t.Fatalf("归档任务应先按闭区间筛选，再取第二页：%v，%v", jobs, err)
	}
	tasks, count, err := reverse.ListFailed(from, to, 1)
	if err != nil || count != 2 || len(tasks) != 1 || !tasks[0].ActiveAt.Equal(to) || tasks[0].SelectedPaths != "" {
		t.Fatalf("反向抓取应只查闭区间内的有界摘要：%v，%d，%v", tasks, count, err)
	}
}

type diagnosticPoolStats struct{ sql.DBStats }

func (s diagnosticPoolStats) Stats() sql.DBStats { return s.DBStats }

func TestMCPDiagnosticsRuntimeCounters(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	for _, waits := range []int64{0, 2} {
		stats := diagnosticPoolStats{sql.DBStats{WaitCount: waits, WaitDuration: time.Duration(waits) * 1500 * time.Microsecond}}
		w := operationsWaiters{}
		f.registry.management.Observability = service.NewObservabilityService(stats, runtime.NewRegistry(), w, w, w, w, repository.NewAgentCommandRepository(f.db))
		srv := f.server(t)
		before := time.Now()
		diag := observeOK(t, srv, "system.runtime.diagnostic", map[string]any{"reason": "确认累计等待"})
		obs := observeOK(t, srv, "system.observability.get", map[string]any{})
		logs := diag["logSummary"].(map[string]any)
		if logs["source"] != "process_buffer" || logs["capacity"] != float64(applog.RecentLogCapacity) || logs["sampledAt"] == nil {
			t.Fatalf("运行时日志应标明有界样本与采样时间：%v", logs)
		}
		for _, data := range []map[string]any{diag["observability"].(map[string]any), obs} {
			pool := data["dbPool"].(map[string]any)
			avg := float64(0)
			if waits != 0 {
				avg = 1.5
			}
			if pool["waitScope"] != "process_lifetime" || pool["waitCount"] != float64(waits) || pool["waitDurationMs"] != float64(stats.WaitDuration.Milliseconds()) || pool["avgWaitMs"] != avg {
				t.Fatalf("等待应为累计值并正确处理均值及零分母：%v", pool)
			}
			sampled, err := time.Parse(time.RFC3339Nano, pool["sampledAt"].(string))
			if err != nil || sampled.Before(before) || sampled.After(time.Now()) || strings.Contains(pool["sampledAt"].(string), "+") {
				t.Fatalf("缺少本次采样时间：%v，%v", pool, err)
			}
		}
	}
}
