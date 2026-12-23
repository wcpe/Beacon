package server

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
)

// 文件同步中心是保留的核心能力；反向抓取、忽略规则与拓印能力已随配置交付域移除。
var mcpTransferCatalog = []mcpToolSpec{
	{Name: "beacon.transfer.file-sync.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.file-sync.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.file-sync.events", RiskLevel: MCPRiskLow},
	{Name: "beacon.transfer.file-sync.create", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.plan", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.start", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.pause", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.resume", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.transfer.file-sync.terminate", RiskLevel: MCPRiskHigh, AutomationOnly: true},
}

func (r *MCPToolRegistry) registerTransferManagement(srv *mcp.Server, p auth.Principal) {
	if r.reads.scope == nil {
		return
	}
	if r.management.FileSync != nil {
		r.registerTransferSync(srv, p)
	}
}

type mcpTransferTask struct {
	mcpAgentNamespace
	TaskID uint `json:"taskId"`
}

type mcpTransferPage struct {
	Page     int `json:"page,omitempty"`
	PageSize int `json:"pageSize,omitempty"`
}

type mcpTransferDetail struct {
	mcpTransferTask
	mcpTransferPage
}

type mcpTransferList struct {
	mcpAgentNamespace
	mcpTransferPage
	Status string `json:"status,omitempty"`
}

func (r *MCPToolRegistry) transferListNamespace(in mcpAgentNamespace, page mcpTransferPage) (string, error) {
	if err := mcpAgentPageCheck(page.Page, page.PageSize); err != nil {
		return "", err
	}
	_, ns, err := r.agentNamespace(in)
	return ns, err
}
