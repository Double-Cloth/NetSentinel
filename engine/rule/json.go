package rule

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Double-Cloth/NetSentinel/engine/event"
)

const maxSpecBytes = 64 * 1024

// GroupKey 直接编码查询用的分组键，避免为尚未命中或已存在的分组反复分配 []any。
func (c Config) GroupKey(e event.Event) (string, bool, error) {
	var buffer [128]byte
	dst := append(buffer[:0], '[')
	for i, field := range c.GroupBy {
		if i > 0 {
			dst = append(dst, ',')
		}
		if text, ok := e.StringField(field); ok && text != "" {
			if next := appendField(dst, text); next != nil {
				dst = next
			} else {
				raw, err := normalizeJSON(text)
				if err != nil {
					return "", false, err
				}
				dst = append(dst, raw...)
			}
		} else if value, ok := e.Field(field); ok && value != "" {
			dst = appendField(dst, value)
		} else {
			return "", false, nil
		}
	}
	return string(append(dst, ']')), true, nil
}

// CanonicalJSON 按对象键排序编码，保留数组顺序并关闭 HTML 转义。
func CanonicalJSON(value any) ([]byte, error) {
	if fields, ok := value.([]any); ok && fields != nil {
		dst := make([]byte, 1, 64)
		dst[0] = '['
		for i, field := range fields {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendField(dst, field)
			if dst == nil {
				return normalizeJSON(value)
			}
		}
		return append(dst, ']'), nil
	}
	if raw := appendField(nil, value); raw != nil {
		return raw, nil
	}
	return normalizeJSON(value)
}

// 分组与去重的热路径只含事件标量。特殊分隔符沿用旧编码器的转义，保持指纹兼容。
func appendField(dst []byte, value any) []byte {
	switch v := value.(type) {
	case string:
		if !strings.ContainsAny(v, "\u2028\u2029") {
			if quoted, err := jsontext.AppendQuote(dst, v); err == nil {
				return quoted
			}
		}
	case int64:
		return strconv.AppendInt(dst, v, 10)
	case bool:
		return strconv.AppendBool(dst, v)
	}
	return nil
}

func normalizeJSON(value any) ([]byte, error) {
	var raw jsontext.Value
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	// 直接重排对象键，保留整数与浮点数字面量，避免为每条证据解码通用 map。
	// jsontext 按 UTF-16 排序，非基本平面字符可能与历史 UTF-8 顺序不同；
	// 此类输入及旧版可解码的重复键、无效代理项仍走原规范化路径。
	if raw.Format(jsontext.ReorderRawObjects(true), jsontext.EscapeForJS(true)) == nil &&
		bytes.IndexFunc(raw, func(r rune) bool { return r > 0xffff }) < 0 {
		return raw, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var normalized any
	if err := decoder.Decode(&normalized); err != nil {
		return nil, err
	}
	return encodeJSON(normalized)
}

func encodeJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// checkJSON 在解码前拒绝重复键、额外根值与过深输入。
func checkJSON(raw []byte, hasDigest bool) error {
	// 任务快照内一个 HTML 字符最多展开为六字节的 Unicode 转义。
	if len(raw) > maxSpecBytes && (!hasDigest || len(raw) > 6*maxSpecBytes) {
		return fmt.Errorf("规则超过 64 KiB")
	}
	decoder := jsontext.NewDecoder(bytes.NewReader(raw))
	for {
		if _, err := decoder.ReadToken(); err != nil {
			return fmt.Errorf("JSON 语法、编码无效或对象键重复")
		}
		if decoder.StackDepth() > 16 {
			return fmt.Errorf("JSON 嵌套过深")
		}
		if decoder.StackDepth() == 0 {
			break
		}
	}
	if _, err := decoder.ReadToken(); err != io.EOF {
		return fmt.Errorf("JSON 根值后存在额外内容")
	}
	return nil
}
