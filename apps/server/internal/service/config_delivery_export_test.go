package service

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/config"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

// 配置下发数据导出（FR-285）的测试。
//
// 覆盖 spec §10 的验收点：完整版本链 / sha256 去重 / 审计留痕 / 只读一致性。
// 用内存 sqlite 真库而非 mock：导出的正确性主要在「SQL 取到了哪些行」，
// mock 仓库只能证明代码按我写的假设调用，证明不了假设本身对。

// newExportTestStack 构造导出服务 + 内存 sqlite 真库。
func newExportTestStack(t *testing.T) (*ConfigDeliveryExportService, *gorm.DB) {
	t.Helper()
	db, err := store.Open(config.DatabaseConfig{
		Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared",
		MaxOpenConns: 1, MaxIdleConns: 1, ConnMaxLifetimeSec: 300,
	})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	t.Cleanup(func() { store.Close(db) })
	svc := NewConfigDeliveryExportService(db, repository.NewAuditLogRepository(db), "v0.0.0-test")
	return svc, db
}

// seedConfigChain 造一条「文件 + 多层多版本」的配置链，返回各版本内容。
//
// 结构：一个 config_file + 同一作用域链上三个连续版本（version_no 1/2/3），
// 外加一个不同作用域的版本。head 只有 v3——若导出只取 head，就会丢掉 v1/v2 的内容。
func seedConfigChain(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	file := model.ConfigFile{NamespaceID: 1, Name: "plugins/Foo/config.yml", Format: "yaml", CreatedBy: "ops-a"}
	if err := db.Create(&file).Error; err != nil {
		t.Fatalf("建配置文件失败: %v", err)
	}
	contents := []string{"pool: 1\n", "pool: 2\n", "pool: 3\n", "zone:\n  a: 1\n"}
	scopes := []struct {
		level string
		refID uint
		no    int
		body  string
	}{
		{"namespace", 1, 1, contents[0]},
		{"namespace", 1, 2, contents[1]},
		{"namespace", 1, 3, contents[2]},
		{"zone", 7, 1, contents[3]},
	}
	for _, s := range scopes {
		sum := sha256.Sum256([]byte(s.body))
		version := model.ConfigLayerVersion{
			ConfigFileID: file.ID, ScopeLevel: s.level, ScopeRefID: s.refID, VersionNo: s.no,
			Content: s.body, ContentHash: hex.EncodeToString(sum[:]), Remark: "第" + string(rune('0'+s.no)) + "版",
			CreatedBy: "ops-b",
		}
		if err := db.Create(&version).Error; err != nil {
			t.Fatalf("建层版本失败: %v", err)
		}
	}
	// 撤销版本：链上的事实，但没有内容（不应产生 content 条目）
	if err := db.Create(&model.ConfigLayerVersion{
		ConfigFileID: file.ID, ScopeLevel: "server", ScopeRefID: 9, VersionNo: 1,
		IsRemoval: true, CreatedBy: "ops-c",
	}).Error; err != nil {
		t.Fatalf("建撤销版本失败: %v", err)
	}
	return contents
}

// readBundleTar 解开 tar.gz，返回 路径 → 内容。
func readBundleTar(t *testing.T, raw []byte) map[string][]byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("解 gzip 失败: %v", err)
	}
	defer func() { _ = gz.Close() }()
	out := map[string][]byte{}
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("读 tar 条目失败: %v", err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("读 tar 条目 %s 内容失败: %v", header.Name, err)
		}
		out[header.Name] = data
	}
	return out
}

// decodeNDJSONRows 把某 ndjson 条目解成行列表。
func decodeNDJSONRows(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	var rows []map[string]any
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if line == "" {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("解 ndjson 行失败: %v（行=%s）", err, line)
		}
		rows = append(rows, row)
	}
	return rows
}

// TestExportIncludesFullVersionChain 是 spec §10 验收 1：导出必须包含**完整版本链**，不只 head。
//
// 判别力：把 collectConfigContents 改成只取 head 后，本用例会因 contents 条目变少而变红。
func TestExportIncludesFullVersionChain(t *testing.T) {
	svc, db := newExportTestStack(t)
	contents := seedConfigChain(t, db)

	bundle, err := svc.Prepare(context.Background(),
		ExportRequest{Include: []string{ExportGroupConfig}}, ExportMeta{Operator: "ops"})
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	raw, err := writeBundleForTest(bundle)
	if err != nil {
		t.Fatalf("打包失败: %v", err)
	}
	files := readBundleTar(t, raw)

	// 版本行：四个版本（含撤销版本）+ 一条文件行，全部都在。
	versionRows := decodeNDJSONRows(t, files["config/config_layer_version.ndjson"])
	if len(versionRows) != 5 {
		t.Fatalf("版本链应导出 5 条（4 有内容 + 1 撤销），实际 %d", len(versionRows))
	}
	versionNos := map[string]bool{}
	for _, row := range versionRows {
		versionNos[strings.TrimSpace(toString(row["version_no"]))] = true
	}
	// 同一链上的三版必须都在：这正是「完整版本链而非 head」的判别点
	for _, want := range []string{"1", "2", "3"} {
		if !versionNos[want] {
			t.Errorf("版本链缺少 version_no=%s（只导 head 会丢掉它）", want)
		}
	}
	// 审计引用（created_by）必须保留
	for _, row := range versionRows {
		if toString(row["created_by"]) == "" {
			t.Errorf("版本行缺少 created_by，审计追溯断链：%v", row)
		}
	}

	// 内容条目：三个不同内容的 namespace 版 + zone 版 = 4 个（撤销版本无内容）
	if got := bundle.Manifest.ContentCount; got != len(contents) {
		t.Errorf("内容条目应 %d 个（撤销版本不产生内容），实际 %d", len(contents), got)
	}
	for _, body := range contents {
		sum := sha256.Sum256([]byte(body))
		path := "config/contents/" + hex.EncodeToString(sum[:])
		if _, exists := files[path]; !exists {
			t.Errorf("包内缺少内容条目 %s（内容：%q）", path, body)
		}
	}
}

// TestExportDeduplicatesContentBySHA256 是 spec §10 验收 2：同内容只落一份。
//
// 判别力：去掉 exportContentSet 的存在性判断后，本用例会看到两份内容条目。
func TestExportDeduplicatesContentBySHA256(t *testing.T) {
	svc, db := newExportTestStack(t)
	file := model.ConfigFile{NamespaceID: 1, Name: "dup.yml", Format: "yaml", CreatedBy: "ops"}
	if err := db.Create(&file).Error; err != nil {
		t.Fatalf("建配置文件失败: %v", err)
	}
	const body = "same: 1\n"
	sum := sha256.Sum256([]byte(body))
	// 三条不同作用域链、内容完全相同 —— 内容寻址应把它压成一份
	for i, scope := range []string{"namespace", "zone", "server"} {
		if err := db.Create(&model.ConfigLayerVersion{
			ConfigFileID: file.ID, ScopeLevel: scope, ScopeRefID: uint(i + 1), VersionNo: 1,
			Content: body, ContentHash: hex.EncodeToString(sum[:]), CreatedBy: "ops",
		}).Error; err != nil {
			t.Fatalf("建层版本失败: %v", err)
		}
	}

	bundle, err := svc.Prepare(context.Background(),
		ExportRequest{Include: []string{ExportGroupConfig}}, ExportMeta{Operator: "ops"})
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	if bundle.Manifest.ContentCount != 1 {
		t.Fatalf("三份同内容应去重为 1 个内容条目，实际 %d", bundle.Manifest.ContentCount)
	}
	if got := len(bundle.Contents); got != 1 {
		t.Fatalf("内容切片应只有 1 项，实际 %d", got)
	}
	if want := int64(len(body)); bundle.Manifest.ContentBytes != want {
		t.Errorf("内容总字节应计为 %d（去重后），实际 %d", want, bundle.Manifest.ContentBytes)
	}
	// 内容条目的 sha256 必须等于其内容自身哈希（防止按行上 content_hash 命名造成的错位）
	actual := sha256.Sum256(bundle.Contents[0].Bytes)
	if bundle.Contents[0].SHA256 != hex.EncodeToString(actual[:]) {
		t.Error("内容条目名称必须等于内容自身 sha256")
	}
}

// TestExportRecordsAudit 是 spec §10 验收 4：导出操作本身入审计。
func TestExportRecordsAudit(t *testing.T) {
	svc, db := newExportTestStack(t)
	seedConfigChain(t, db)

	meta := ExportMeta{Operator: "ops-alice", ClientIP: "10.1.2.3"}
	req := ExportRequest{Include: []string{ExportGroupConfig}}
	bundle, err := svc.Prepare(context.Background(), req, meta)
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	if err := svc.RecordPrepared(meta, req, bundle); err != nil {
		t.Fatalf("审计可写时 RecordPrepared 不应失败: %v", err)
	}

	var logs []model.AuditLog
	if err := db.Where("action = ?", "export.config-delivery").Find(&logs).Error; err != nil {
		t.Fatalf("查审计失败: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("应落 1 条导出审计，实际 %d", len(logs))
	}
	entry := logs[0]
	if entry.Operator != "ops-alice" || entry.ClientIP != "10.1.2.3" {
		t.Errorf("审计须记录操作者与来源 IP，实际 operator=%q ip=%q", entry.Operator, entry.ClientIP)
	}
	if entry.Result != model.ResultOK {
		t.Errorf("成功导出应记 ok，实际 %q", entry.Result)
	}
	// detail 必须能回答「带走了哪些数据」，但**不得包含配置正文**（那是再存一份敏感内容）
	if !strings.Contains(entry.Detail, "rowCount") || !strings.Contains(entry.Detail, "config_layer_version") {
		t.Errorf("审计 detail 应含行数与表名统计，实际 %q", entry.Detail)
	}
	if strings.Contains(entry.Detail, "pool: 1") {
		t.Error("审计 detail 绝不能包含配置正文")
	}
}

// TestExportRecordsFailureAudit 验证失败路径同样留痕：导出失败本身是值得审计的事实
// （例如有人反复尝试把数据导走，但都因体量或存储问题失败）。
//
// 分两段断言，区分两类失败：
//   - 请求校验失败（400）：**不记审计**，与其它端点的口径一致（400 是调用方错误，记审计只会造噪声）；
//   - 收集阶段失败：记 fail 审计，因为此时服务端已经真的开始读全量数据了。
func TestExportRecordsFailureAudit(t *testing.T) {
	svc, db := newExportTestStack(t)

	// 第一段：参数错误不产生审计噪声
	if _, err := svc.Prepare(context.Background(),
		ExportRequest{Include: []string{"not-a-group"}}, ExportMeta{Operator: "ops"}); err == nil {
		t.Fatal("未知分组应报参数错误")
	}
	var count int64
	if err := db.Model(&model.AuditLog{}).Where("action = ?", "export.config-delivery").Count(&count).Error; err != nil {
		t.Fatalf("查审计失败: %v", err)
	}
	if count != 0 {
		t.Errorf("参数错误不应产生审计条目（避免噪声），实际 %d 条", count)
	}

	// 第二段：收集阶段失败必须留痕（直接调 recordAudit 的 fail 分支——
	// 真实收集失败只可能来自 DB 故障或撞上限，二者都不易在单测里稳定复现）
	if err := svc.recordAudit(ExportMeta{Operator: "ops-bob", ClientIP: "10.9.9.9"},
		ExportRequest{Include: []string{ExportGroupConfig}}, nil, model.ResultFail, "读取 config_file 失败: boom"); err != nil {
		t.Fatalf("失败路径审计落库不应失败: %v", err)
	}
	var logs []model.AuditLog
	if err := db.Where("action = ? AND result = ?", "export.config-delivery", model.ResultFail).Find(&logs).Error; err != nil {
		t.Fatalf("查失败审计失败: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("收集失败应落 1 条 fail 审计，实际 %d", len(logs))
	}
	if !strings.Contains(logs[0].Detail, "error") {
		t.Errorf("失败审计应带失败原因，实际 %q", logs[0].Detail)
	}
}

// TestExportWriteBundleLayout 守护包内目录结构与 spec §9.1 一致。
//
// 结构本身是**对外契约**（JM 侧导入器按路径找文件），改路径等同于改协议，
// 因此用测试把路径钉住，而不是靠注释。
func TestExportWriteBundleLayout(t *testing.T) {
	svc, db := newExportTestStack(t)
	seedConfigChain(t, db)
	if err := db.Create(&model.FileAsset{
		NamespaceID: 1, ServerID: 1, Path: "plugins/Foo/config.yml",
		Ext: ".yml", SHA256: strings.Repeat("a", 64), Size: 9, IsText: true,
		ScannedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatalf("建文件资产失败: %v", err)
	}

	bundle, err := svc.Prepare(context.Background(), ExportRequest{}, ExportMeta{Operator: "ops"})
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	raw, err := writeBundleForTest(bundle)
	if err != nil {
		t.Fatalf("打包失败: %v", err)
	}
	files := readBundleTar(t, raw)

	mustExist := []string{
		"manifest.json",
		"config/config_file.ndjson",
		"config/config_layer_version.ndjson",
		"file-assets/file_asset.ndjson",
		"delivery/change_order.ndjson",
		"delivery/change_order_item.ndjson",
		"delivery/delivery_config_artifact.ndjson",
		"override-sets/file_override_set.ndjson",
		"override-sets/file_override_set_revision.ndjson",
	}
	for _, path := range mustExist {
		if _, exists := files[path]; !exists {
			t.Errorf("包内缺少 %s", path)
		}
	}
	// manifest 必须可解析且带版本与条数统计
	var manifest ExportManifest
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil {
		t.Fatalf("解 manifest 失败: %v", err)
	}
	if manifest.FormatVersion != exportFormatVersion {
		t.Errorf("manifest.formatVersion 应为 %q，实际 %q", exportFormatVersion, manifest.FormatVersion)
	}
	if manifest.RowCount == 0 || manifest.ContentCount == 0 {
		t.Errorf("manifest 条数统计不应为 0：rows=%d contents=%d", manifest.RowCount, manifest.ContentCount)
	}
	if manifest.BeaconVersion != "v0.0.0-test" {
		t.Errorf("manifest.beaconVersion 应记录控制面版本，实际 %q", manifest.BeaconVersion)
	}
	// manifest 里的内容路径必须与包内实际路径一致（否则导入器按 manifest 找文件会全部落空）
	for _, content := range manifest.Contents {
		if _, exists := files[content.File]; !exists {
			t.Errorf("manifest 声明的路径 %s 在包内不存在", content.File)
		}
	}
}

// TestExportNDJSONFormat 验证 ndjson 格式可用且内容条目同样按 sha256 去重。
func TestExportNDJSONFormat(t *testing.T) {
	svc, db := newExportTestStack(t)
	seedConfigChain(t, db)
	bundle, err := svc.Prepare(context.Background(),
		ExportRequest{Include: []string{ExportGroupConfig}, Format: ExportFormatNDJSON}, ExportMeta{Operator: "ops"})
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	var buf bytes.Buffer
	if err := bundle.WriteTo(&buf, ExportFormatNDJSON); err != nil {
		t.Fatalf("写 ndjson 失败: %v", err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("解 gzip 失败: %v", err)
	}
	defer func() { _ = gz.Close() }()
	body, err := io.ReadAll(gz)
	if err != nil {
		t.Fatalf("读 ndjson 失败: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(body), "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("ndjson 应至少含 manifest + 若干行，实际 %d 行", len(lines))
	}
	var first map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatalf("解首行失败: %v", err)
	}
	if first["kind"] != "manifest" {
		t.Errorf("首行应为 manifest，实际 %v", first["kind"])
	}
}

// TestExportRejectsUnknownGroupAndFormat 验证请求校验（防止拼错分组时静默导出空包）。
func TestExportRejectsUnknownGroupAndFormat(t *testing.T) {
	svc, _ := newExportTestStack(t)
	for _, req := range []ExportRequest{
		{Include: []string{"configs"}},               // 拼错
		{Include: []string{"config"}, Format: "zip"}, // 不支持的格式
	} {
		if _, err := svc.Prepare(context.Background(), req, ExportMeta{Operator: "ops"}); err == nil {
			t.Errorf("非法请求应报错：%+v", req)
		}
	}
}

// TestExportIncludeDefaultsToAllGroups 验证空 include 等价于四组全导（spec §9.1 的常见调用形态）。
func TestExportIncludeDefaultsToAllGroups(t *testing.T) {
	svc, _ := newExportTestStack(t)
	bundle, err := svc.Prepare(context.Background(), ExportRequest{}, ExportMeta{Operator: "ops"})
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	if len(bundle.Manifest.Include) != len(exportGroupOrder) {
		t.Fatalf("默认应导四组，实际 %v", bundle.Manifest.Include)
	}
	// 顺序必须稳定（同内容两次导出应可逐字节比对）
	for i, want := range exportGroupOrder {
		if bundle.Manifest.Include[i] != want {
			t.Errorf("分组顺序应按 exportGroupOrder，实际 %v", bundle.Manifest.Include)
			break
		}
	}
}

// writeBundleForTest 把 bundle 打成 tar.gz 字节（供解包断言）。
func writeBundleForTest(bundle *ExportBundle) ([]byte, error) {
	var buf bytes.Buffer
	if err := bundle.WriteTo(&buf, ExportFormatBundle); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// toString 把导出的列值转成字符串（sqlite 驱动对整数列可能给出 int64 / 字符串）。
func toString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case int:
		return strconv.Itoa(t)
	default:
		raw, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

// TestExportAuditFailureClosesExport 是 CWE-778 复审回归钉：
// 审计落库失败（例如严格模式 MySQL 拒写）时 RecordPrepared 必须返回错误——
// handler 据此失败关闭、不发出含敏感原文的导出包；否则最需要留痕的那次下载反而无痕。
func TestExportAuditFailureClosesExport(t *testing.T) {
	svc, db := newExportTestStack(t)
	seedConfigChain(t, db)

	meta := ExportMeta{Operator: "ops-alice", ClientIP: "10.1.2.3"}
	req := ExportRequest{Include: []string{ExportGroupConfig}}
	bundle, err := svc.Prepare(context.Background(), req, meta)
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	// 拆掉审计表模拟落库失败（严格模式拒写 / 库不可用同构）。
	if err := db.Migrator().DropTable(&model.AuditLog{}); err != nil {
		t.Fatalf("拆审计表失败: %v", err)
	}
	if err := svc.RecordPrepared(meta, req, bundle); err == nil {
		t.Fatal("审计不可写时 RecordPrepared 必须返回错误（handler 失败关闭），实际为 nil")
	}
}
