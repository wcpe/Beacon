package server

import (
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// deliveryWriteMCPFixture 保留原名以兼容既有 MCP 测试；仅装配控制面核心测试数据（namespace/env/拓扑/审计）。
type deliveryWriteMCPFixture struct {
	db        *gorm.DB
	audits    *repository.AuditLogRepository
	registry  *MCPToolRegistry
	nsID      uint
	devNSID   uint
	envID     uint
	zoneID    uint
	principal auth.Principal
}

func newDeliveryWriteMCPFixture(t *testing.T) *deliveryWriteMCPFixture {
	t.Helper()
	dsn := "file:mcp_core_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("取底层连接池失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Namespace{}, &model.Env{}, &model.EnvNamespace{}, &model.BCCluster{},
		&model.Region{}, &model.Zone{}, &model.Server{}, &model.AgentIdentity{},
		&model.AuditLog{}, &model.ApprovalRequest{}, &model.ApprovalExecutionReceipt{}); err != nil {
		t.Fatalf("迁移核心测试表失败: %v", err)
	}

	prod := &model.Namespace{Code: "prod", Name: "生产", Lifecycle: "active"}
	dev := &model.Namespace{Code: "dev", Name: "开发", Lifecycle: "active"}
	for _, ns := range []*model.Namespace{prod, dev} {
		if err := db.Create(ns).Error; err != nil {
			t.Fatalf("写入 namespace 失败: %v", err)
		}
	}
	env := &model.Env{Code: "prod-env", Name: "生产环境"}
	if err := db.Create(env).Error; err != nil {
		t.Fatalf("写入 env 失败: %v", err)
	}
	if err := db.Create(&model.EnvNamespace{EnvID: env.ID, NamespaceID: prod.ID}).Error; err != nil {
		t.Fatalf("写入 env→namespace 映射失败: %v", err)
	}
	cluster := &model.BCCluster{NamespaceID: prod.ID, Name: "bc-1"}
	if err := db.Create(cluster).Error; err != nil {
		t.Fatalf("写入 BC 集群失败: %v", err)
	}
	region := &model.Region{BCClusterID: cluster.ID, Name: "region-1"}
	if err := db.Create(region).Error; err != nil {
		t.Fatalf("写入大区失败: %v", err)
	}
	zone := &model.Zone{RegionID: region.ID, Name: "zone-1"}
	if err := db.Create(zone).Error; err != nil {
		t.Fatalf("写入小区失败: %v", err)
	}

	return &deliveryWriteMCPFixture{
		db: db, audits: repository.NewAuditLogRepository(db),
		registry: &MCPToolRegistry{reads: MCPReadServices{
			scope: service.NewObservationScopeResolver(repository.NewEnvRepository(db), repository.NewNamespaceRepository(db)),
		}},
		nsID: prod.ID, devNSID: dev.ID, envID: env.ID, zoneID: zone.ID,
		principal: auth.MCPPrincipal("mcp-core", "核心测试", model.MCPClientProfileAutomation),
	}
}

func (f *deliveryWriteMCPFixture) seed(t *testing.T, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func (f *deliveryWriteMCPFixture) server(t *testing.T) *mcp.Server {
	t.Helper()
	return f.registry.NewMCPServer(f.principal)
}

func (f *deliveryWriteMCPFixture) auditClientIPs(t *testing.T, action string) []string {
	t.Helper()
	return auditClientIPsFor(t, f.db, action)
}

func (f *alertMCPFixture) auditClientIPs(t *testing.T, action string) []string {
	t.Helper()
	return auditClientIPsFor(t, f.db, action)
}

func auditClientIPsFor(t *testing.T, db *gorm.DB, action string) []string {
	t.Helper()
	var rows []model.AuditLog
	if err := db.Where("action = ?", action).Find(&rows).Error; err != nil {
		t.Fatalf("读取审计失败: %v", err)
	}
	ips := make([]string, 0, len(rows))
	for _, row := range rows {
		ips = append(ips, row.ClientIP)
	}
	return ips
}
