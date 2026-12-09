package service

import (
	"strconv"
	"strings"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// ParseServerKey 解析读链路的单条选服字面量（FR-287，见 docs/specs/observability-composite-identity.md）。
//
// 复合形态 `<namespaceId>:<serverId>`：首个冒号前是纯数字即复合——serverId 本身允许含冒号
// （注册侧无字符约束），故按**首个**冒号切分，剩余部分整体作 serverId。
// 已知歧义（规格 §7 明示）：裸 serverId 恰好形如 `<数字>:<任意>` 时会被当作复合解析——
// 现实 serverId 是主机名形态，文档要求避开该形态。
// 非法复合（数字前缀但 server 段为空、namespaceId 为 0 或溢出）按 400 INVALID_PARAM。
func ParseServerKey(literal string) (repository.ServerKey, error) {
	raw := strings.TrimSpace(literal)
	if raw == "" {
		return repository.ServerKey{}, apperr.ErrInvalidParam
	}
	idx := strings.Index(raw, ":")
	if idx < 0 {
		return repository.ServerKey{ServerID: raw}, nil
	}
	prefix := raw[:idx]
	if !isAllDigits(prefix) {
		// 非数字前缀的冒号是 serverId 本身的合法字符，整条按裸语义。
		return repository.ServerKey{ServerID: raw}, nil
	}
	rest := raw[idx+1:]
	if rest == "" {
		return repository.ServerKey{}, apperr.ErrInvalidParam
	}
	ns, err := strconv.ParseUint(prefix, 10, 32)
	if err != nil || ns == 0 {
		return repository.ServerKey{}, apperr.ErrInvalidParam
	}
	return repository.ServerKey{ServerID: rest, NamespaceID: uint(ns), Pinned: true}, nil
}

// ParseServerKeys 批量解析；任一非法整体 400（不部分生效）。
func ParseServerKeys(literals []string) ([]repository.ServerKey, error) {
	keys := make([]repository.ServerKey, 0, len(literals))
	for _, lit := range literals {
		k, err := ParseServerKey(lit)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, nil
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
