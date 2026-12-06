// Package dbtext 提供跨数据库文本大小写折叠能力。
package dbtext

import (
	"database/sql/driver"
	"strings"
	"sync"

	sqlite3 "github.com/glebarez/go-sqlite"
)

var registerSQLiteOnce sync.Once

// RegisterSQLite 注册 SQLite 的 Unicode 折叠函数。
// SQLite 内置 LOWER/LIKE 只折叠 ASCII；函数只对所有新建连接生效，调用方必须在
// 打开 sqlite 连接前调用。重复调用由 once 收敛，避免 database/sql 驱动函数重名 panic。
func RegisterSQLite() {
	registerSQLiteOnce.Do(func() {
		sqlite3.MustRegisterDeterministicScalarFunction(
			"beacon_unicode_lower",
			1,
			func(_ *sqlite3.FunctionContext, args []driver.Value) (driver.Value, error) {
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
	})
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
	if dialect == "mysql" {
		// MySQL 的 utf8mb4 排序规则本身做大小写不敏感匹配；额外 LOWER 反而会按
		// 服务端认识的 Unicode 版本改写列值，导致较新字符连原样完全匹配都失真。
		return column
	}
	return "LOWER(" + column + ")"
}
