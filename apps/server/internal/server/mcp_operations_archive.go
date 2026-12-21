package server

import (
	"context"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpArchiveListInput struct {
	mcpObservePageInput
	Status  string `json:"status,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Trigger string `json:"trigger,omitempty"`
}

type mcpArchiveJobInput struct {
	mcpObservePageInput
	ID uint `json:"id"`
}

type mcpArchiveCreateInput struct {
	Mode    string   `json:"mode"`
	Domains []string `json:"domains"`
}

type mcpArchiveRetryInput struct {
	ID             uint   `json:"id"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func (r *MCPToolRegistry) mcpArchiveOverview(_ context.Context, _ auth.Principal, _ struct{}) (map[string]any, error) {
	view, err := r.management.Archive.Overview()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"target":  map[string]any{"mode": view.Target.Mode, "reachable": view.Target.Reachable},
		"domains": view.Domains,
	}, nil
}

// 任务错误可能含归档连接或底层语句，工具仅提供任务号和结构化进度供定位。
func mcpArchiveJobView(job service.ArchiveJobView) map[string]any {
	return map[string]any{
		"id": job.ID, "mode": job.Mode, "status": job.Status, "trigger": job.Trigger, "domains": job.Domains,
		"createdAt": job.CreatedAt, "startedAt": job.StartedAt, "finishedAt": job.FinishedAt, "hasError": job.Error != nil,
	}
}

func (r *MCPToolRegistry) mcpArchiveJobs(_ context.Context, _ auth.Principal, in mcpArchiveListInput) (map[string]any, error) {
	if in.Page < 0 || in.PageSize < 0 || (in.Mode != "" && !model.IsValidArchiveMode(in.Mode)) {
		return nil, apperr.ErrInvalidParam
	}
	page, err := r.management.Archive.ListJobs(repository.ArchiveJobFilter{
		Status: in.Status, Mode: in.Mode, Trigger: in.Trigger, Page: normalizedMCPPage(in.Page), PageSize: normalizedMCPPageSize(in.PageSize),
	})
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(page.Items))
	for _, job := range page.Items {
		rows = append(rows, mcpArchiveJobView(job))
	}
	return map[string]any{"items": rows, "total": page.Total}, nil
}

func (r *MCPToolRegistry) mcpArchiveJob(_ context.Context, _ auth.Principal, in mcpArchiveJobInput) (map[string]any, error) {
	if in.ID == 0 || in.Page < 0 || in.PageSize < 0 {
		return nil, apperr.ErrInvalidParam
	}
	job, err := r.management.Archive.GetJob(in.ID)
	if err != nil {
		return nil, err
	}
	view := mcpArchiveJobView(job.ArchiveJobView)
	items := make([]map[string]any, 0)
	for _, item := range mcpObservePage(job.Items, in.Page, in.PageSize) {
		items = append(items, map[string]any{
			"id": item.ID, "domain": item.Domain, "tableName": item.TableName, "rangeTo": item.RangeTo, "phase": item.Phase,
			"rowsExpected": item.RowsExpected, "rowsCopied": item.RowsCopied, "rowsDeleted": item.RowsDeleted,
			"verifyRowsHot": item.VerifyRowsHot, "verifyRowsArchive": item.VerifyRowsArchive, "verifyPassed": item.VerifyPassed,
			"verifySampleSize": item.VerifySampleSize, "hasError": item.Error != nil,
		})
	}
	view["items"], view["total"] = items, len(job.Items)
	return view, nil
}

func (r *MCPToolRegistry) mcpArchiveCreate(_ context.Context, p auth.Principal, in mcpArchiveCreateInput) (map[string]any, error) {
	// 管理端的空列表代表所有域。机器请求不得因漏填或空数组意外扩大到全库。
	if len(in.Domains) == 0 {
		return nil, apperr.ErrArchiveDomainInvalid
	}
	job, err := r.management.Archive.CreateJob(in.Mode, in.Domains, p.AuditRef())
	if err != nil {
		return nil, err
	}
	return mcpArchiveJobView(job.ArchiveJobView), nil
}

func (r *MCPToolRegistry) mcpArchiveCancel(_ context.Context, p auth.Principal, in mcpOperationsIDInput) (map[string]any, error) {
	if in.ID == 0 {
		return nil, apperr.ErrInvalidParam
	}
	job, err := r.management.Archive.CancelJob(in.ID, p.AuditRef())
	if err != nil {
		return nil, err
	}
	return mcpArchiveJobView(job.ArchiveJobView), nil
}

func (r *MCPToolRegistry) mcpArchiveRetry(_ context.Context, p auth.Principal, in mcpArchiveRetryInput) (map[string]any, error) {
	req, err := r.management.Archive.RequestMCPArchiveRetry(r.approvals, in.ID, in.Reason, in.IdempotencyKey, p)
	if err != nil {
		return nil, err
	}
	return mcpApprovalViewLightweight(&req), nil
}
