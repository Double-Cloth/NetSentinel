package detector

import "container/heap"

// 一组只占一个位置。局部 Push 可能已清掉最早的证据，此时 firstUS 是下界，
// 直到触及配额才重新核对队首，避免每条输入都调整堆或反复遍历所有组。
type groupExpiry struct {
	key     string
	firstUS int64
	index   int
}

type expiryQueue []*groupExpiry

func (q expiryQueue) Len() int           { return len(q) }
func (q expiryQueue) Less(i, j int) bool { return q[i].firstUS < q[j].firstUS }
func (q expiryQueue) Swap(i, j int) {
	q[i], q[j] = q[j], q[i]
	q[i].index, q[j].index = i, j
}

func (q *expiryQueue) Push(x any) {
	item := x.(*groupExpiry)
	item.index = len(*q)
	*q = append(*q, item)
}

func (q *expiryQueue) Pop() any {
	last := len(*q) - 1
	item := (*q)[last]
	(*q)[last] = nil
	*q = (*q)[:last]
	return item
}

func (q *expiryQueue) add(item *groupExpiry, key string, timeUS int64) {
	item.key, item.firstUS = key, timeUS
	heap.Push(q, item)
}

func (q *expiryQueue) remove(item *groupExpiry) { heap.Remove(q, item.index) }

func (q *expiryQueue) prune(cutoff int64, expire func(key string) (nextUS int64, active bool)) {
	for len(*q) > 0 && (*q)[0].firstUS < cutoff {
		item := (*q)[0]
		next, active := expire(item.key)
		if !active {
			heap.Pop(q)
			continue
		}
		item.firstUS = next
		heap.Fix(q, 0)
	}
}
