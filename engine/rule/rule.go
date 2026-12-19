// Package rule 提供严格规则解码、版本核验和不可变编译结果。
package rule

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/predicate"
)

const SemanticsVersion = "1.0.0"

type Spec struct {
	SchemaVersion int            `json:"schema_version"`
	RuleID        string         `json:"rule_id"`
	Name          string         `json:"name"`
	Description   string         `json:"description,omitempty"`
	Source        string         `json:"source"`
	Type          string         `json:"type"`
	Severity      string         `json:"severity"`
	GroupBy       []string       `json:"group_by"`
	WindowSeconds int64          `json:"window_seconds"`
	Where         predicate.Node `json:"where,omitzero"`
	Threshold     int            `json:"threshold,omitempty"`
	DistinctField string         `json:"distinct_field,omitempty"`
	Stages        []Stage        `json:"stages,omitempty"`
}

type Stage struct {
	StageID  string         `json:"stage_id"`
	MinCount int            `json:"min_count"`
	Where    predicate.Node `json:"where"`
}

type Snapshot struct {
	Spec             json.RawMessage `json:"spec"`
	Version          int             `json:"version"`
	SpecHash         string          `json:"spec_hash"`
	SemanticsVersion string          `json:"engine_semantics_version"`
}

type Config struct {
	RuleID, Name, Source, Type, Severity string
	GroupBy                              []string
	WindowSeconds                        int64
	Threshold, Version                   int
	SpecHash                             string
	DistinctField                        string
}

type CompiledRule struct {
	config  Config
	matcher predicate.Matcher
	json    []byte
	finish  predicate.Matcher
}

func (c CompiledRule) Config() Config {
	config := c.config
	config.GroupBy = append([]string(nil), config.GroupBy...)
	return config
}

func (c CompiledRule) JSON() []byte                   { return append([]byte(nil), c.json...) }
func (c CompiledRule) Match(e event.Event) bool       { return c.matcher != nil && c.matcher(e) }
func (c CompiledRule) MatchFinish(e event.Event) bool { return c.finish != nil && c.finish(e) }

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func Compile(snapshot Snapshot) (CompiledRule, error) {
	fail := func(code, path, message string) (CompiledRule, error) {
		return CompiledRule{}, &predicate.Error{Code: code, Path: path, Message: message}
	}
	if snapshot.Version < 0 || snapshot.SemanticsVersion != SemanticsVersion {
		return fail("RULE_SCHEMA_INVALID", "/version", "规则版本或引擎语义版本无效")
	}
	if err := checkJSON(snapshot.Spec, snapshot.SpecHash != ""); err != nil {
		return fail("RULE_SCHEMA_INVALID", "", err.Error())
	}
	// 精确匹配每层字段名，避免大小写别名覆盖阈值或绕过检测器专属字段检查。
	var spec Spec
	if err := jsonv2.Unmarshal(snapshot.Spec, &spec, jsonv2.RejectUnknownMembers(true)); err != nil {
		var field *jsonv2.SemanticError
		var path string
		if errors.As(err, &field) {
			path = string(field.JSONPointer)
		}
		return fail("RULE_SCHEMA_INVALID", path, "规则结构或字段类型无效，请检查字段名及大小写")
	}
	if spec.SchemaVersion != 1 || !identifier.MatchString(spec.RuleID) || strings.TrimSpace(spec.Name) == "" || len(spec.Name) > 256 || len(spec.Description) > 8192 {
		return fail("RULE_SCHEMA_INVALID", "", "规则身份、名称或结构版本无效")
	}
	if spec.Source != "ssh" && spec.Source != "nginx" {
		return fail("RULE_SCHEMA_INVALID", "/source", "来源不受支持")
	}
	if spec.Type != "count" && spec.Type != "distinct" && spec.Type != "sequence" {
		return fail("RULE_TYPE_UNSUPPORTED", "/type", "检测器类型不受支持")
	}
	if spec.WindowSeconds < 1 || spec.WindowSeconds > 86400 {
		return fail("RULE_LIMIT_EXCEEDED", "/window_seconds", "窗口超出范围")
	}
	switch spec.Severity {
	case "low", "medium", "high", "critical":
	default:
		return fail("RULE_SCHEMA_INVALID", "/severity", "严重性无效")
	}
	if len(spec.GroupBy) == 0 || len(spec.GroupBy) > 4 {
		return fail("RULE_SCHEMA_INVALID", "/group_by", "需要 1—4 个分组字段")
	}
	seen := map[string]bool{}
	allowedGroups := map[string]bool{"source_host": true, "src_ip": true, "user.name": true, "http.method": true, "http.path": true, "http.status": true}
	for _, field := range spec.GroupBy {
		typ := event.FieldType(spec.Source, field)
		if typ == "" || !allowedGroups[field] || seen[field] {
			return fail("RULE_FIELD_UNKNOWN", "/group_by", "分组字段未知、重复或类型不受支持")
		}
		seen[field] = true
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(snapshot.Spec, &fields); err != nil {
		return fail("RULE_SCHEMA_INVALID", "", "规则根节点无效")
	}
	var matcher, finish predicate.Matcher
	var err error
	if spec.Type == "sequence" {
		for _, forbidden := range []string{"where", "threshold", "distinct_field"} {
			if _, exists := fields[forbidden]; exists {
				return fail("RULE_SCHEMA_INVALID", "/"+forbidden, "sequence 不接受该字段")
			}
		}
		if len(spec.Stages) != 2 || spec.Stages[0].StageID != "start" || spec.Stages[1].StageID != "finish" || spec.Stages[1].MinCount != 1 {
			return fail("RULE_SCHEMA_INVALID", "/stages", "需要 start 和 finish 两个有序阶段，finish 次数固定为 1")
		}
		if spec.Stages[0].MinCount < 1 || spec.Stages[0].MinCount > 10000 {
			return fail("RULE_LIMIT_EXCEEDED", "/stages/0/min_count", "阶段次数超出范围")
		}
		for i := range spec.Stages {
			compiled, compileErr := predicate.Compile(&spec.Stages[i].Where, spec.Source)
			if compileErr != nil {
				if validation, ok := compileErr.(*predicate.Error); ok {
					return CompiledRule{}, &predicate.Error{Code: validation.Code, Path: fmt.Sprintf("/stages/%d", i) + validation.Path, Message: validation.Message}
				}
				return CompiledRule{}, compileErr
			}
			if i == 0 {
				matcher = compiled
			} else {
				finish = compiled
			}
		}
	} else {
		if _, exists := fields["stages"]; exists {
			return fail("RULE_SCHEMA_INVALID", "/stages", "count/distinct 不接受阶段")
		}
		if spec.Threshold < 1 || spec.Threshold > 10000 {
			return fail("RULE_LIMIT_EXCEEDED", "/threshold", "阈值超出范围")
		}
		if spec.Type == "count" {
			if _, exists := fields["distinct_field"]; exists {
				return fail("RULE_SCHEMA_INVALID", "/distinct_field", "count 不接受去重字段")
			}
		} else {
			typ := event.FieldType(spec.Source, spec.DistinctField)
			if typ != "string" && typ != "integer" {
				return fail("RULE_FIELD_UNKNOWN", "/distinct_field", "去重字段需要来源支持的字符串或整数")
			}
		}
		matcher, err = predicate.Compile(&spec.Where, spec.Source)
		if err != nil {
			return CompiledRule{}, err
		}
	}
	canonical, err := CanonicalJSON(spec)
	if err != nil {
		return CompiledRule{}, err
	}
	if len(canonical) > maxSpecBytes {
		return fail("RULE_LIMIT_EXCEEDED", "", "规范化后的规则超过 64 KiB，请缩短说明或拆分条件")
	}
	if len(snapshot.Spec) > maxSpecBytes {
		// 仅允许任务外层 json.Marshal 对规范快照进行的 HTML 转义；仍须核验原摘要。
		nested, err := json.Marshal(json.RawMessage(canonical))
		if err != nil || !bytes.Equal(nested, snapshot.Spec) {
			return fail("RULE_SCHEMA_INVALID", "", "规则超过 64 KiB")
		}
	}
	digest := sha256.Sum256(canonical)
	hash := hex.EncodeToString(digest[:])
	if (snapshot.Version > 0 && snapshot.SpecHash == "") || (snapshot.SpecHash != "" && snapshot.SpecHash != hash) {
		return fail("RULE_HASH_MISMATCH", "/spec_hash", "规则摘要与快照不一致")
	}
	threshold := spec.Threshold
	if spec.Type == "sequence" {
		threshold = spec.Stages[0].MinCount
	}
	return CompiledRule{config: Config{
		RuleID: spec.RuleID, Name: spec.Name, Source: spec.Source, Type: spec.Type,
		Severity: spec.Severity, GroupBy: spec.GroupBy, WindowSeconds: spec.WindowSeconds,
		Threshold: threshold, Version: snapshot.Version, SpecHash: hash, DistinctField: spec.DistinctField,
	}, matcher: matcher, finish: finish, json: canonical}, nil
}
