// Package pagination 统一各业务列表的 JSON 结构和分页边界。
package pagination

import "database/sql"

type Page[T any] struct {
	Items   []T  `json:"items"`
	Limit   int  `json:"limit"`
	Offset  int  `json:"offset"`
	HasMore bool `json:"has_more"`
}

func Valid(limit, offset int) bool {
	return limit >= 1 && limit <= 100 && offset >= 0 && offset <= 1_000_000
}

// New 保证空页也序列化为数组。
func New[T any](limit, offset int) Page[T] {
	return Page[T]{Items: []T{}, Limit: limit, Offset: offset}
}

// Next 用于查询 limit+1 行的列表。额外一行仅用于判断是否有下一页，
// 不扫描或反序列化其内容。调用方负责关闭 rows 并检查 rows.Err()。
func (p *Page[T]) Next(rows *sql.Rows) bool {
	if p.HasMore || !rows.Next() {
		return false
	}
	p.HasMore = len(p.Items) >= p.Limit
	return !p.HasMore
}
