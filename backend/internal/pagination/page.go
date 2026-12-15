// Package pagination 统一各业务列表的 JSON 结构和分页边界。
package pagination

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
