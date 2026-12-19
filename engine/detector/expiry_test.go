package detector

import (
	"os"
	"testing"

	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

func TestPartialExpiryAndStateRelease(t *testing.T) {
	cfg := rule.Config{GroupBy: []string{"source_host"}, Threshold: 5, DistinctField: "user.name", WindowSeconds: 1}
	count := NewCount(cfg)
	distinct := NewDistinct(cfg)
	// 同组首条已在 Push 时过期，其他组恰好落在左边界。
	for _, row := range []struct {
		host string
		time int64
	}{{"a", 0}, {"b", 1}, {"a", 1_000_001}, {"b", 1_000_001}} {
		e := event.Event{ID: "id", SourceHost: row.host, TimeUS: row.time, User: &event.User{Name: "u"}}
		if _, err := count.Push(t.Context(), e, row.host, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := distinct.Push(t.Context(), e, row.host, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		now          int64
		refs, groups int
	}{{1_000_001, 3, 2}, {1_000_002, 2, 2}, {2_000_001, 2, 2}, {2_000_002, 0, 0}} {
		count.Prune(tc.now)
		distinct.Prune(tc.now)
		// 每组一字节键，每条引用两字节 ID，去重值 "u" 的规范编码占三字节。
		if g, refs, size := count.State(); g != tc.groups || refs != tc.refs || size != g+2*refs || len(count.queue) != g {
			t.Fatalf("Count 状态未同步 time=%d groups=%d refs=%d bytes=%d", tc.now, g, refs, size)
		}
		if g, refs, size := distinct.State(); g != tc.groups || refs != tc.refs || size != g*4+5*refs || len(distinct.queue) != g {
			t.Fatalf("Distinct 状态未同步 time=%d groups=%d refs=%d bytes=%d", tc.now, g, refs, size)
		}
	}
}

func TestSequenceConsumptionRemovesExpiry(t *testing.T) {
	raw, err := os.ReadFile("../testdata/rules/R-003.json")
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	s := NewSequence(compiled)
	for i, key := range []string{"a", "b", "c", "b", "b"} {
		e := event.Event{ID: "id", TimeUS: int64(i), Kind: "ssh.auth_failed"}
		if i == 3 {
			e.Kind = "ssh.auth_success"
		}
		if _, err := s.Push(t.Context(), e, key, []any{key}); err != nil {
			t.Fatal(err)
		}
		if len(s.queue) != len(s.groups) {
			t.Fatal("消费后残留过期索引")
		}
	}
	s.Prune(300_000_003)
	if g, refs, size := s.State(); g != 1 || refs != 1 || size != 3 || s.groups["b"] == nil {
		t.Fatal("重建后的同名分组被旧索引删除")
	}
	s.Prune(300_000_005)
	if g, refs, size := s.State(); g != 0 || refs != 0 || size != 0 || len(s.queue) != 0 {
		t.Fatal("Sequence 未完全释放")
	}
}
