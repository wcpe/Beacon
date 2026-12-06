// Package dbtext 提供跨数据库文本大小写折叠能力。
package dbtext

import (
	"database/sql/driver"
	"strings"

	sqlite3 "github.com/glebarez/go-sqlite"
)

// SQLite 内置 LOWER/LIKE 只折叠 ASCII；注册确定性函数，让 sqlite 与 MySQL
// 的 Unicode 大小写语义保持一致。函数对所有新建连接生效，必须随使用方包初始化注册。
func init() {
	sqlite3.MustRegisterDeterministicScalarFunction(
		"beacon_unicode_lower",
		1,
		func(ctx *sqlite3.FunctionContext, args []driver.Value) (driver.Value, error) {
			if len(args) == 0 || args[0] == nil {
				return nil, nil
			}
			value, ok := args[0].(string)
			if !ok {
				return nil, nil
			}
			return strings.ToLower(value), nil
		},
	)
}

// FoldNeedle 用 Go 的 Unicode 简单小写折叠规范化关键字。
func FoldNeedle(value string) string {
	return strings.ToLower(value)
}

// FoldColumnSQL 返回按数据库方言折叠列大小写的 SQL 表达式。
func FoldColumnSQL(dialect, column string) string {
	if dialect == "sqlite" {
		return "beacon_unicode_lower(" + column + ")"
	}
	return "LOWER(" + column + ")"
}
