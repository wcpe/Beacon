package service

import (
	"errors"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
)

// TestParseServerKey 复合/裸字面量解析矩阵（FR-287 契约 §3）。
func TestParseServerKey(t *testing.T) {
	cases := []struct {
		literal string
		pinned  bool
		ns      uint
		sid     string
		wantErr bool
	}{
		{"lobby-1", false, 0, "lobby-1", false},          // 裸语义
		{"1:lobby-1", true, 1, "lobby-1", false},         // 标准复合
		{"42:game-x", true, 42, "game-x", false},         // 多位 namespaceId
		{"3:weird:colon", true, 3, "weird:colon", false}, // serverId 含冒号：按首个冒号切分
		{"weird:colon", false, 0, "weird:colon", false},  // 非数字前缀的冒号属 serverId 合法字符
		{"1:", false, 0, "", true},                       // 空 server 段
		{"0:lobby-1", false, 0, "", true},                // namespaceId 0 非法
		{"", false, 0, "", true},                         // 空串
		{"  2:lobby-1  ", true, 2, "lobby-1", false},     // 空白裁剪
	}
	for _, tc := range cases {
		key, err := ParseServerKey(tc.literal)
		if tc.wantErr {
			if !errors.Is(err, apperr.ErrInvalidParam) {
				t.Errorf("%q 应 400，实际 %v", tc.literal, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q 不应报错: %v", tc.literal, err)
			continue
		}
		if key.Pinned != tc.pinned || key.ServerID != tc.sid || (tc.pinned && key.NamespaceID != tc.ns) {
			t.Errorf("%q 解析不符: %+v", tc.literal, key)
		}
	}
}

// TestParseServerKeysAllOrNothing 批量解析任一非法整体 400（不部分生效）。
func TestParseServerKeysAllOrNothing(t *testing.T) {
	if _, err := ParseServerKeys([]string{"lobby-1", "1:x", "0:bad"}); !errors.Is(err, apperr.ErrInvalidParam) {
		t.Fatal("含非法元素应整体 400")
	}
	keys, err := ParseServerKeys([]string{"lobby-1", "1:game-2"})
	if err != nil || len(keys) != 2 || !keys[1].Pinned {
		t.Fatalf("合法批量解析失败: %v %+v", err, keys)
	}
}
