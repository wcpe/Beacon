package service

import (
	"strings"
	"unicode"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// ManagedAssetPath 限定到 Agent 清单上报范围：插件目录及八个根配置文件，且不得包含路径别名。
func ManagedAssetPath(path string) bool {
	if !validAssetPath(path) || strings.IndexFunc(path, unicode.IsControl) >= 0 || strings.Contains(path, ":") {
		return false
	}
	switch path {
	case "server.properties", "bukkit.yml", "spigot.yml", "paper-global.yml", "paper-world-defaults.yml", "config.yml", "velocity.toml", "waterfall.yml":
		return true
	default:
		return strings.HasPrefix(path, "plugins/") && !strings.HasPrefix(strings.ToLower(path), "plugins/beaconagent/") && !strings.HasPrefix(strings.ToLower(path), "plugins/beaconagentproxy/")
	}
}

// DeliveryFileComparison 只保留清单事实，不读取任一侧文件正文，不承载后台调用参数。
type DeliveryFileComparison struct {
	SourcePresent bool
	TargetPresent bool
	SourceBytes   int64
	TargetBytes   int64
	ChangeType    string
	Binary        bool
	Differs       bool
}

// CompareDeliveryFileMetadata 必须明确指定目标；复用交付原有的固化目标或选择器校验，禁止无目标时擅自补选。
func (s *DeliveryDiffService) CompareDeliveryFileMetadata(namespaceID, orderID, itemID uint, serverID string) (DeliveryFileComparison, error) {
	var result DeliveryFileComparison
	if namespaceID == 0 || orderID == 0 || itemID == 0 || strings.TrimSpace(serverID) == "" {
		return result, apperr.ErrInvalidParam
	}
	order, item, err := s.requireFileDiffItem(orderID, itemID)
	if err != nil {
		return result, err
	}
	if order.NamespaceID != namespaceID || !ManagedAssetPath(*item.Path) {
		return result, apperr.ErrChangeItemNotFound
	}
	facts, err := s.loadFileDiffFacts(order, item, serverID)
	if err != nil {
		return result, err
	}
	result.ChangeType = facts.changeType
	result.SourcePresent = facts.srcAsset != nil
	result.TargetPresent = facts.chosenAsset != nil
	result.Binary = facts.binaryByManifest()
	result.Differs = result.SourcePresent != result.TargetPresent
	if result.SourcePresent {
		result.SourceBytes = facts.srcAsset.Size
	}
	if result.TargetPresent {
		result.TargetBytes = facts.chosenAsset.Size
	}
	if result.SourcePresent && result.TargetPresent {
		result.Differs = facts.srcAsset.SHA256 != facts.chosenAsset.SHA256
	}
	return result, nil
}

// ScopedAssetRef 只让已经登记在所选空间与服务器清单中的精确路径进入读取服务。
// 不接受仅靠大小写折叠或数据库排序规则匹配的别名。
func (s *AssetPreviewService) ScopedAssetRef(namespaceID uint, serverID, path string) (AssetRef, error) {
	var empty AssetRef
	if namespaceID == 0 || serverID == "" || !ManagedAssetPath(path) {
		return empty, apperr.ErrInvalidParam
	}
	srv, _, err := s.resolveServer(serverID, namespaceID)
	if err != nil {
		return empty, err
	}
	if srv.ServerID != serverID || !isServerActive(srv) {
		return empty, apperr.ErrAssetNotFound
	}
	item, err := s.assetRepo.FindByServerPath(srv.ID, path)
	if err != nil {
		return empty, err
	}
	if item == nil || item.NamespaceID != namespaceID || item.Path != path {
		return empty, apperr.ErrAssetNotFound
	}
	return AssetRef{NamespaceID: namespaceID, ServerID: serverID, Path: path}, nil
}

// MCPAssetCommandRef 在旧读取命令定位器上先复核原调用主体、空间和实例，不按命令号授权扩张。
func (s *AssetPreviewService) MCPAssetCommandRef(namespaceID, commandID uint, serverID, operator string) (AssetRef, error) {
	cmd, err := s.cmdRepo.FindByID(commandID)
	if err != nil {
		return AssetRef{}, err
	}
	if cmd == nil || cmd.Operator != operator || cmd.ServerID != serverID {
		return AssetRef{}, apperr.ErrCommandNotFound
	}
	side, err := s.pairReadSideForDirect(commandID)
	if err != nil {
		return AssetRef{}, err
	}
	if side.ref.NamespaceID != namespaceID || side.ref.ServerID != serverID {
		return AssetRef{}, apperr.ErrCommandNotFound
	}
	return s.ScopedAssetRef(namespaceID, serverID, side.ref.Path)
}

// 仅由清单读取和变更项索引投影使用，避免无效摘要字段成为自由文本通道。
func AssetDigest(value string) string {
	if !validSHA256Hex(value) {
		return ""
	}
	return value
}

// 变更单文件条目只暴露受管文件，不把路径供任意文件读取使用。
func ManagedChangeFile(item *ChangeOrderItemView) bool {
	return item.Kind == model.ChangeItemKindFileDiff && item.Path != nil && item.Action != nil && ManagedAssetPath(*item.Path)
}
