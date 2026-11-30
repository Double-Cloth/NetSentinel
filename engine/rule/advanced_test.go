package rule_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/Double-Cloth/NetSentinel/engine/predicate"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

func TestAdvancedStrictCompileAndCanonicalSnapshots(t *testing.T) {
	for _, id := range []string{"R-002", "R-003"} {
		raw, err := os.ReadFile("../testdata/rules/" + id + ".json")
		if err != nil {
			t.Fatal(err)
		}
		compiled, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
		if err != nil {
			t.Fatal(err)
		}
		var typed rule.Spec
		if err := json.Unmarshal(raw, &typed); err != nil {
			t.Fatal(err)
		}
		typedJSON, err := json.Marshal(typed)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rule.Compile(rule.Snapshot{Spec: typedJSON, SemanticsVersion: rule.SemanticsVersion}); err != nil {
			t.Fatal("公开 Spec 序列化应生成合法规则", err)
		}
		var object map[string]any
		if err := json.Unmarshal(compiled.JSON(), &object); err != nil {
			t.Fatal(err)
		}
		reordered, err := json.Marshal(object)
		if err != nil {
			t.Fatal(err)
		}
		published, err := rule.Compile(rule.Snapshot{Spec: reordered, Version: 1, SpecHash: compiled.Config().SpecHash, SemanticsVersion: rule.SemanticsVersion})
		if err != nil || !bytes.Equal(compiled.JSON(), published.JSON()) {
			t.Fatal("规范快照重编译不稳定", err)
		}
		if id == "R-003" {
			for _, key := range []string{"where", "threshold", "distinct_field"} {
				if _, exists := object[key]; exists {
					t.Fatal("sequence 规范 JSON 不得包含根检测字段", key)
				}
			}
		}
	}
	for _, tc := range []struct {
		name, id, code, path string
		change               func(map[string]any)
	}{
		{"去重字段缺失", "R-002", "RULE_FIELD_UNKNOWN", "/distinct_field", func(m map[string]any) { delete(m, "distinct_field") }},
		{"布尔值不能去重", "R-004", "RULE_FIELD_UNKNOWN", "/distinct_field", func(m map[string]any) { m["distinct_field"] = "ssh.invalid_user" }},
		{"跨来源字段", "R-002", "RULE_FIELD_UNKNOWN", "/distinct_field", func(m map[string]any) { m["distinct_field"] = "user.name" }},
		{"count 禁止去重字段", "R-001", "RULE_SCHEMA_INVALID", "/distinct_field", func(m map[string]any) { m["distinct_field"] = "" }},
		{"distinct 禁止空阶段", "R-002", "RULE_SCHEMA_INVALID", "/stages", func(m map[string]any) { m["stages"] = nil }},
		{"sequence 禁止空根 where", "R-003", "RULE_SCHEMA_INVALID", "/where", func(m map[string]any) { m["where"] = nil }},
		{"sequence 禁止零根阈值", "R-003", "RULE_SCHEMA_INVALID", "/threshold", func(m map[string]any) { m["threshold"] = 0 }},
		{"sequence 禁止根去重字段", "R-003", "RULE_SCHEMA_INVALID", "/distinct_field", func(m map[string]any) { m["distinct_field"] = "" }},
		{"阶段不足", "R-003", "RULE_SCHEMA_INVALID", "/stages", func(m map[string]any) { m["stages"] = m["stages"].([]any)[:1] }},
		{"阶段顺序错误", "R-003", "RULE_SCHEMA_INVALID", "/stages", func(m map[string]any) { s := m["stages"].([]any); s[0], s[1] = s[1], s[0] }},
		{"finish 次数错误", "R-003", "RULE_SCHEMA_INVALID", "/stages", func(m map[string]any) { m["stages"].([]any)[1].(map[string]any)["min_count"] = 2 }},
		{"start 超限", "R-003", "RULE_LIMIT_EXCEEDED", "/stages/0/min_count", func(m map[string]any) { m["stages"].([]any)[0].(map[string]any)["min_count"] = 10001 }},
		{"阶段谓词路径", "R-003", "RULE_FIELD_UNKNOWN", "/stages/1/where/field", func(m map[string]any) {
			m["stages"].([]any)[1].(map[string]any)["where"] = map[string]any{"field": "unknown", "op": "eq", "value": "x"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile("../testdata/rules/" + tc.id + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var object map[string]any
			if err := json.Unmarshal(raw, &object); err != nil {
				t.Fatal(err)
			}
			tc.change(object)
			raw, err = json.Marshal(object)
			if err != nil {
				t.Fatal(err)
			}
			_, err = rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
			var validation *predicate.Error
			if !errors.As(err, &validation) || validation.Code != tc.code || validation.Path != tc.path {
				t.Fatalf("期望 %s %s，实际 %v", tc.code, tc.path, err)
			}
		})
	}
}
