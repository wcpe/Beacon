//go:build integration

package service

import (
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/testsupport"
)

// TestListServersKeywordCaseInsensitiveUnderBinaryCollationMySQL 用真 MySQL 验证：
// 即使业务库把文本列落成 utf8mb4_bin，服务器搜索仍必须保持 MySQL 既有的大小写/重音不敏感语义。
func TestListServersKeywordCaseInsensitiveUnderBinaryCollationMySQL(t *testing.T) {
	db := testsupport.OpenTestDB(t, "v2cp_collation")

	if err := db.Exec(`
		ALTER TABLE ` + "`server`" + `
		  MODIFY ` + "`server_id`" + ` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
		  MODIFY ` + "`display_name`" + ` varchar(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NULL
	`).Error; err != nil {
		t.Fatalf("把 server 文本列改为 utf8mb4_bin 失败: %v", err)
	}

	ns := &model.Namespace{Code: "prod", Name: "prod"}
	if err := db.Create(ns).Error; err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	server := &model.Server{
		NamespaceID: ns.ID,
		ServerID:    "Game-01",
		DisplayName: "STRAẞE Café Ꭰ",
		Kind:        model.ServerKindBackend,
	}
	if err := db.Create(server).Error; err != nil {
		t.Fatalf("创建 server 失败: %v", err)
	}

	svc := NewV2ControlPlaneService(db)
	for _, keyword := range []string{"game", "CAFÉ", "cafe", "straße", "ꭰ"} {
		views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, Keyword: keyword, PageSize: 20})
		if err != nil || total != 1 || len(views) != 1 || views[0].ServerID != "Game-01" {
			t.Fatalf("utf8mb4_bin 下 keyword %q 仍应大小写不敏感命中，total=%d views=%+v err=%v", keyword, total, views, err)
		}
	}

	views, total, err := svc.ListServers(ListServersParams{NamespaceID: ns.ID, Keyword: "game.01", PageSize: 20})
	if err != nil || total != 0 || len(views) != 0 {
		t.Fatalf("REGEXP 元字符必须按字面量匹配，total=%d views=%+v err=%v", total, views, err)
	}
}
