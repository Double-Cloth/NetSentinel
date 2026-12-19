package repository

import (
	"context"
	"crypto/rand"
	"sync"
	"time"
)

// Changes 合并同一采样周期内的写入。所有会话共用一次采样，只公开随机标识。
type Changes struct {
	mu       sync.Mutex
	revision string
	changed  chan struct{}
}

func NewChanges() *Changes {
	return &Changes{revision: rand.Text(), changed: make(chan struct{})}
}

func (c *Changes) Snapshot() (string, <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.revision, c.changed
}

func (s *Store) WatchChanges(ctx context.Context, changes *Changes) {
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	// Store 固定使用单连接，查询只会在写事务结束后执行。回滚至多触发一次多余复查。
	// total_changes 覆盖本连接，data_version 补充其他连接的提交。
	var previous [2]int64
	for {
		var current [2]int64
		err := s.DB.QueryRowContext(ctx, "SELECT total_changes(), data_version FROM pragma_data_version").Scan(&current[0], &current[1])
		if err != nil || current != previous {
			changes.mu.Lock()
			changes.revision = rand.Text()
			close(changes.changed)
			changes.changed = make(chan struct{})
			changes.mu.Unlock()
			previous = current
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
