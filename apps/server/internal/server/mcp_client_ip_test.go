package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestTrustedMCPClientIP 守护审计落库的入口归一化：该返回值会直接写入
// model.MCPInvocation.ClientIP（varchar(45)），超长会使 MySQL strict 模式报 1406，
// 而该错误对 async_daily_writer 是确定性失败——重试耗尽后整批审计流水被丢弃。
// 故此处必须保证：合法 IP 取规范形式，非 IP 脏值被净化并截断到列宽，绝不超长透传。
func TestTrustedMCPClientIP(t *testing.T) {
	longIPv6 := strings.Repeat("a", 300)
	cases := []struct {
		name   string
		header string
		want   string
	}{
		{"空头返回空串", "", ""},
		{"合法 IPv4 原样", "203.0.113.7", "203.0.113.7"},
		{"IPv4 带端口去端口", "203.0.113.7:5678", "203.0.113.7"},
		{"IPv6 带方括号与端口", "[2001:db8::1]:443", "2001:db8::1"},
		{"IPv6 裸地址规范化", "2001:0db8:0000:0000:0000:0000:0000:0001", "2001:db8::1"},
		{"多级代理取首段", "198.51.100.9, 10.0.0.1, 10.0.0.2", "198.51.100.9"},
		{"首段前后空白被去掉", "  192.0.2.44  , 10.0.0.1", "192.0.2.44"},
		{"非 IP 脏值原样保留但不超限", "not-an-ip", "not-an-ip"},
		{"超长非 IP 值被截断到列宽", longIPv6, longIPv6[:clientIPMaxLen]},
		{"控制字符被剔除", "1.2.3.4\x00\x01evil", "1.2.3.4evil"},
		// 回归：按字节截断会切断多字节字符，产出非法 UTF-8，MySQL strict 模式以 1366 拒绝，
		// 与 1406 同样会拖垮整批审计写入。故非 IP 脏值只保留可打印 ASCII。
		{
			"含中文的脏头不产生非法 UTF-8",
			strings.Repeat("a", 44) + "中文攻击",
			strings.Repeat("a", 44),
		},
		{"非 ASCII 字符被剔除", "1.2.3.4-中文", "1.2.3.4-"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/oauth/token", nil)
			if tc.header != "" {
				r.Header.Set("X-Forwarded-For", tc.header)
			}
			got := trustedMCPClientIP(r)
			if got != tc.want {
				t.Fatalf("trustedMCPClientIP(%q) = %q, want %q", tc.header, got, tc.want)
			}
			// 兜底断言：无论输入如何，结果都不得超过列宽。
			if len(got) > clientIPMaxLen {
				t.Fatalf("结果长度 %d 超过列宽 %d：%q", len(got), clientIPMaxLen, got)
			}
			// 兜底断言：结果必须是合法 UTF-8。按字节截断多字节字符会产出非法编码，
			// MySQL strict 模式以 1366 拒绝，导致整批审计写入被丢弃。
			if !utf8.ValidString(got) {
				t.Fatalf("结果不是合法 UTF-8（会触发 MySQL 1366）：%q 字节=% x", got, []byte(got))
			}
		})
	}
}
