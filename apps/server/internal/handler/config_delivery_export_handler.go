package handler

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/render"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// ConfigDeliveryExportHandler 处理配置下发数据导出端点（FR-285，spec §9.1）。
//
// 端点 `POST /admin/v1/export/config-delivery` **独立于业务路由**注册：它在配置下发能力
// 关闭时才是主要用途（把历史搬去 JM），开启时同样可用（提前演练导入）。
// 因此它既不属于 registerV1ConfigDeliveryRoutes 那一组，也不随 FR-284 的开关消失。
type ConfigDeliveryExportHandler struct {
	svc *service.ConfigDeliveryExportService
}

// NewConfigDeliveryExportHandler 构造处理器。
func NewConfigDeliveryExportHandler(svc *service.ConfigDeliveryExportService) *ConfigDeliveryExportHandler {
	return &ConfigDeliveryExportHandler{svc: svc}
}

// exportRequestBody 是导出请求体（spec §9.1）。缺省即四组全导 + bundle 格式。
type exportRequestBody struct {
	// 分组列表：config / file-assets / delivery / override-sets
	Include []string `json:"include"`
	// 格式：bundle（默认）/ ndjson
	Format string `json:"format"`
}

// Export 处理 POST /admin/v1/export/config-delivery：流式下载 tar.gz（或 ndjson.gz）。
//
// 两段式实现（Prepare 再写出）是刻意的：收集阶段的失败还能回一个正常的 JSON 错误体；
// 一旦开始写 tar 字节，状态码与响应头都已发出，错误只能表现为下载流中断——对调用方而言
// 「拿到半截文件」和「导出成功但内容不全」难以区分，是很差的失败模式。
//
// 审计（spec §9.2「导出操作本身入审计」）在**写出前**完成，而不是写完再记：
// 下载可能被客户端中途掐断（连接断了但数据已发出），若只在成功后记，
// 恰恰是「敏感数据已经被带走」的那次没有留痕。故成功路径在拿到快照后立刻记一条，
// 失败路径由 service 在 Prepare 内记 fail 结果。
func (h *ConfigDeliveryExportHandler) Export(w http.ResponseWriter, r *http.Request) {
	var body exportRequestBody
	if err := decodeOptionalBody(r, &body); err != nil {
		render.WriteError(w, r, err)
		return
	}
	req := service.ExportRequest{Include: body.Include, Format: body.Format}
	meta := service.ExportMeta{Operator: auth.Operator(r.Context()), ClientIP: clientIP(r)}
	bundle, err := h.svc.Prepare(r.Context(), req, meta)
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	// 先留痕再写出：见方法注释。审计写不进去即失败关闭——不发出含敏感原文的导出包。
	if err := h.svc.RecordPrepared(meta, req, bundle); err != nil {
		render.WriteError(w, r, apperr.ErrExportAuditUnavailable)
		return
	}

	normalizedFormat := bundle.Manifest.Format
	contentType, ext := configDeliveryExportContentType(normalizedFormat)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename=\"beacon-config-delivery-export-"+
		time.Now().UTC().Format("20060102-150405")+ext+"\"")
	w.WriteHeader(http.StatusOK)
	if err := bundle.WriteTo(w, normalizedFormat); err != nil {
		// 响应头已发出，无法再改状态码，仅记录错误日志（与审计导出同范式）。
		slog.Error("配置下发导出写出失败", "格式", normalizedFormat, "错误", err)
	}
}

// configDeliveryExportContentType 把导出格式映射为 Content-Type 与扩展名。
// 不叫 exportContentType：本包已有一个审计导出用的同名函数，两者扩展名语义不同。
//
// 两种格式的响应体**都是 gzip 字节流**（ndjson 是单文件 gzip、bundle 是 tar.gz），
// 故 Content-Type 一律 application/gzip：若按 x-ndjson 裸文本声明，按媒体类型直接
// 解析的客户端会把 gzip 头当 ndjson 第一行而解析失败。扩展名保留 .ndjson.gz / .tar.gz
// 以下载文件名提示内部结构。
func configDeliveryExportContentType(format string) (contentType, ext string) {
	if format == service.ExportFormatNDJSON {
		return "application/gzip", ".ndjson.gz"
	}
	return "application/gzip", ".tar.gz"
}
