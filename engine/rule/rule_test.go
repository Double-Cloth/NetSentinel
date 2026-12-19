package rule_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/predicate"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../testdata/rules/R-001.json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestStrictCompile(t *testing.T) {
	raw := string(fixture(t))
	cases := []struct{ name, content, code string }{
		{"重复键", strings.Replace(raw, `"schema_version": 1`, `"schema_version": 1, "schema_version": 1`, 1), "RULE_SCHEMA_INVALID"},
		{"未知字段", strings.Replace(raw, `"threshold": 5`, `"threshold": 5, "extra": true`, 1), "RULE_SCHEMA_INVALID"},
		{"浮点阈值", strings.Replace(raw, `"threshold": 5`, `"threshold": 5.0`, 1), "RULE_SCHEMA_INVALID"},
		{"错误值类型", strings.Replace(raw, `"value": "ssh.auth_failed"`, `"value": 5`, 1), "RULE_VALUE_TYPE"},
		{"未知字段类型", strings.Replace(raw, `"field": "kind"`, `"field": "http.status"`, 1), "RULE_FIELD_UNKNOWN"},
		{"不支持检测器", strings.Replace(raw, `"type": "count"`, `"type": "unknown"`, 1), "RULE_TYPE_UNSUPPORTED"},
		{"重复分组", strings.Replace(raw, `"source_host", "src_ip"`, `"src_ip", "src_ip"`, 1), "RULE_FIELD_UNKNOWN"},
		{"窗口超限", strings.Replace(raw, `"window_seconds": 300`, `"window_seconds": 86401`, 1), "RULE_LIMIT_EXCEEDED"},
		{"额外根值", raw + `{}`, "RULE_SCHEMA_INVALID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := rule.Compile(rule.Snapshot{Spec: []byte(tc.content), SemanticsVersion: rule.SemanticsVersion})
			var validation *predicate.Error
			if !errors.As(err, &validation) || validation.Code != tc.code {
				t.Fatalf("错误不符 %v", err)
			}
		})
	}
}

func TestUnknownNestedFieldPath(t *testing.T) {
	raw := bytes.Replace(fixture(t), []byte(`"field": "kind"`), []byte(`"field": "status"`), 1)
	_, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
	var validation *predicate.Error
	if !errors.As(err, &validation) || validation.Code != "RULE_FIELD_UNKNOWN" || validation.Path != "/where/all/0/field" {
		t.Fatalf("未知字段应报告 /where/all/0/field，实际 %v", err)
	}
}

func TestExactJSONFieldsAndErrorPaths(t *testing.T) {
	raw := string(fixture(t))
	for _, tc := range []struct {
		name, before, after, path string
	}{
		{"重复阈值别名", `"threshold": 5`, `"threshold": 5, "Threshold": 1`, "/Threshold"},
		{"不支持的去重字段", `"threshold": 5`, `"threshold": 5, "DISTINCT_FIELD": "user.name"`, "/DISTINCT_FIELD"},
		{"嵌套条件别名", `"field": "kind"`, `"field": "kind", "FIELD": "user.name"`, "/where/all/0/FIELD"},
		{"嵌套未知字段", `"field": "kind"`, `"field": "kind", "a/~b": 1`, "/where/all/0/a~1~0b"},
		{"嵌套字段类型", `"op": "eq"`, `"op": 42`, "/where/all/0/op"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.Replace(raw, tc.before, tc.after, 1)
			_, err := rule.Compile(rule.Snapshot{Spec: []byte(input), SemanticsVersion: rule.SemanticsVersion})
			var validation *predicate.Error
			if !errors.As(err, &validation) || validation.Code != "RULE_SCHEMA_INVALID" || validation.Path != tc.path {
				t.Fatalf("期望拒绝 %s，实际 %v", tc.path, err)
			}
		})
	}
}

func TestNormalizedSpecSize(t *testing.T) {
	// 规范编码需要转义行分隔符；任务快照外层编码还会转义 HTML 字符。
	for _, tc := range []struct {
		name, text string
		tooLarge   bool
	}{
		{"规范化后超限", strings.Repeat("\u2028", 2000), true},
		{"仅任务外层转义超限", strings.Repeat("<>&", 1000), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			leaves := make([]string, 6)
			for i := range leaves {
				leaves[i] = `{"field":"user.name","op":"eq","value":"` + tc.text + `"}`
			}
			input := strings.Replace(string(fixture(t)), `{"field": "kind", "op": "eq", "value": "ssh.auth_failed"}`, strings.Join(leaves, ","), 1)
			if len(input) > 64*1024 {
				t.Fatal("夹具原文需在限额内")
			}
			c, err := rule.Compile(rule.Snapshot{Spec: []byte(input), SemanticsVersion: rule.SemanticsVersion})
			if tc.tooLarge {
				var validation *predicate.Error
				if !errors.As(err, &validation) || validation.Code != "RULE_LIMIT_EXCEEDED" {
					t.Fatalf("不应保存无法重编译的规则 %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(rule.Snapshot{Spec: c.JSON(), Version: 1, SpecHash: c.Config().SpecHash, SemanticsVersion: rule.SemanticsVersion})
			var task rule.Snapshot
			if err != nil || json.Unmarshal(raw, &task) != nil || len(task.Spec) <= 64*1024 {
				t.Fatal("夹具应在写入任务后超出原始长度限制", err)
			}
			replay, err := rule.Compile(task)
			if err != nil || !bytes.Equal(replay.JSON(), c.JSON()) {
				t.Fatal("任务嵌套转义不应破坏已有规则快照", err)
			}
			tampered := task
			tampered.SpecHash = "wrong"
			if _, err := rule.Compile(tampered); err == nil {
				t.Fatal("超长的任务转义不能绕过摘要检查")
			}
			padded := task
			padded.Spec = append([]byte(" "), task.Spec...)
			if _, err := rule.Compile(padded); err == nil {
				t.Fatal("非任务编码的原文仍须限制长度")
			}
			task.SpecHash = ""
			task.Version = 0
			if _, err := rule.Compile(task); err == nil {
				t.Fatal("无摘要的新配置仍须限制原始长度")
			}
		})
	}
}

func TestCanonicalAndHash(t *testing.T) {
	raw := fixture(t)
	compiled, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	reordered, _ := json.Marshal(object)
	other, err := rule.Compile(rule.Snapshot{Spec: reordered, Version: 1, SpecHash: compiled.Config().SpecHash, SemanticsVersion: rule.SemanticsVersion})
	if err != nil || !bytes.Equal(compiled.JSON(), other.JSON()) {
		t.Fatalf("规范化不一致 %v", err)
	}
	if _, err := rule.Compile(rule.Snapshot{Spec: raw, Version: 1, SpecHash: "changed", SemanticsVersion: rule.SemanticsVersion}); err == nil {
		t.Fatal("摘要变化未拒绝")
	}
	canonical, err := rule.CanonicalJSON(map[string]any{"b": "<>&", "a": int64(9007199254740993)})
	if err != nil || string(canonical) != `{"a":9007199254740993,"b":"<>&"}` {
		t.Fatalf("编码不符 %s %v", canonical, err)
	}
}

func TestCanonicalFieldValues(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  string
	}{
		{[]any{"a\u2028b\u2029", int64(-9223372036854775808)}, `["a\u2028b\u2029",-9223372036854775808]`},
		{[]any{"中文\n\t\x00\"\\", true}, `["中文\n\t\u0000\"\\",true]`},
		{string([]byte{0xff}), `"�"`},
		{[]any{"<>&", int64(9223372036854775807), false}, `["<>&",9223372036854775807,false]`},
		{[]any{string([]byte{0xff})}, `["�"]`},
		{[]any(nil), "null"},
		{[]any{}, "[]"},
		{[]any{json.RawMessage(`{"z":0,"a":"\u003c"}`)}, `[{"a":"<","z":0}]`},
		{json.RawMessage(`{"\ud83d\ude00":1,"\ue000":2}`), "{\"\ue000\":2,\"😀\":1}"},
		{json.RawMessage(`{"x":"\ud800"}`), `{"x":"�"}`},
		{json.RawMessage(`{"x":10,"x":20}`), `{"x":20}`},
		{json.RawMessage(`{"b":1.2300,"a":[-0,9007199254740993,1e+8,"\u2028\u2029"]}`), `{"a":[-0,9007199254740993,1e+8,"\u2028\u2029"],"b":1.2300}`},
	} {
		raw, err := rule.CanonicalJSON(tc.value)
		if err != nil || string(raw) != tc.want {
			t.Fatalf("规范编码 %s，期望 %s，错误 %v", raw, tc.want, err)
		}
	}
}

func TestPredicateMissingAndSets(t *testing.T) {
	for _, op := range []string{"neq", "not_in"} {
		value := `"password"`
		if op == "not_in" {
			value = `["password"]`
		}
		node := predicate.Node{Field: "ssh.auth_method", Op: op, Value: json.RawMessage(value)}
		match, err := predicate.Compile(&node, "ssh")
		if err != nil || match(event.Event{}) {
			t.Fatalf("缺失值语义错误 %v", err)
		}
	}
	node := predicate.Node{Field: "kind", Op: "in", Value: json.RawMessage(`["z","a","a"]`)}
	match, err := predicate.Compile(&node, "ssh")
	if err != nil || string(node.Value) != `["a","z"]` || !match(event.Event{Kind: "a"}) {
		t.Fatalf("集合规范化错误 %s %v", node.Value, err)
	}
}

func TestGroupKeyMatchesCanonicalFields(t *testing.T) {
	cfg := rule.Config{GroupBy: []string{"http.path", "source_host", "http.status", "src_ip"}}
	for _, path := range []string{"/x\"y", "/<>&\u2028😀", "/\xff", strings.Repeat("界", 200)} {
		e := event.Event{HTTP: &event.HTTP{Path: path, Status: 404}, SourceHost: "host", SrcIP: "2001:db8::1"}
		key, ok, err := cfg.GroupKey(e)
		want, encodeErr := rule.CanonicalJSON([]any{path, e.SourceHost, e.HTTP.Status, e.SrcIP})
		if err != nil || !ok || encodeErr != nil || key != string(want) {
			t.Fatalf("分组键与规范编码不一致 %q %q %v %v", key, want, err, encodeErr)
		}
	}
	if _, ok, err := cfg.GroupKey(event.Event{}); err != nil || ok {
		t.Fatalf("缺失字段不能分组 %v", err)
	}
}
