// Package dbtext 提供跨数据库文本大小写折叠能力。
package dbtext

import (
	"database/sql/driver"
	"strings"
	"sync"
	"unicode"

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
		// 不能依赖列自身排序规则：utf8mb4_bin 等二进制排序规则会把大小写差异当不同值。
		// 显式转 utf8mb4 后套用 unicode_520 大小写不敏感排序规则；CONVERT 同时避免列继承
		// utf8mb3/utf8 时直接 COLLATE utf8mb4_* 的字符集不匹配。不能用旧的 unicode_ci：
		// 它不覆盖 U+00DF/U+1E9E 等较新 Unicode 大小写对；0900_ai_ci 又不兼容 MySQL 5.7。
		return "CONVERT(" + column + " USING utf8mb4) COLLATE utf8mb4_unicode_520_ci"
	}
	return "LOWER(" + column + ")"
}

// MySQLFoldPattern 把 Go Unicode 简单大小写折叠编译成 MySQL REGEXP 分支序列。
// MySQL 排序规则受版本与 UCA 版本限制，无法完整表达 Go 的 Unicode case fold；
// 这里逐个 rune 展开 SimpleFold 等价集合，避免关键字与列值依赖服务器排序规则。
// 不能用字符类装多字节字符：MySQL 5.7 的 Spencer REGEXP 按字节解释字符类；
// 分支中的完整 UTF-8 字面量在 5.7 与 8.x ICU 下都按字节序列精确匹配。
func MySQLFoldPattern(value string) string {
	var out strings.Builder
	for _, r := range value {
		variants := []rune{r}
		for folded := unicode.SimpleFold(r); folded != r; folded = unicode.SimpleFold(folded) {
			variants = append(variants, folded)
		}
		if len(variants) == 1 {
			writeMySQLRegexLiteralRune(&out, variants[0])
			continue
		}
		out.WriteByte('(')
		for index, variant := range variants {
			if index != 0 {
				out.WriteByte('|')
			}
			writeMySQLRegexLiteralRune(&out, variant)
		}
		out.WriteByte(')')
	}
	return out.String()
}

func writeMySQLRegexLiteralRune(out *strings.Builder, r rune) {
	if strings.ContainsRune(`.^$*+?()[]{}|\`, r) {
		out.WriteByte('\\')
	}
	out.WriteRune(r)
}
