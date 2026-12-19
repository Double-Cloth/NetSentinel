package parser_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/parser"
	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

const sshLine = "2026-11-26T10:00:00+08:00 server-node-01 sshd[1]: Failed password for root from 192.0.2.10 port 49101 ssh2"

func config() parser.Config {
	return parser.Config{Format: "ssh_rfc3339", DatasetID: "dataset-test", FileID: "file-test", SourceHost: "server-node-01"}
}

func parse(t *testing.T, text string, cfg parser.Config) parser.Result {
	t.Helper()
	result, err := parser.Parse(context.Background(), strings.NewReader(text), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Lines) != result.Valid+result.Ignored+result.ErrorLines {
		t.Fatal("分类统计不守恒")
	}
	for _, e := range result.Events {
		if err := e.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestEventIdentityAndOrderedTies(t *testing.T) {
	cfg := config()
	cfg.DatasetID, cfg.FileID = "值<&引号\"\u2028", "文\\件"
	cfg.FirstLine = 100001
	late := strings.Replace(sshLine, "10:00:00", "10:00:00.000001", 1)
	input := strings.Repeat(late+"\r\n"+sshLine+"\n", 64) + "\n坏行\n"
	result := parse(t, input, cfg)
	if result.Valid != 128 || result.Ignored != 1 || result.ErrorLines != 1 {
		t.Fatal(result.Valid, result.Ignored, result.ErrorLines)
	}
	for i, e := range result.Events {
		// 仍按最初版本的四元组编码校验事件 ID，包含特殊字符转义和非 1 起始的原始行号。
		wantLine := cfg.FirstLine + int64(2*(i%64)+1-i/64)
		raw, err := json.Marshal([]any{cfg.DatasetID, cfg.FileID, wantLine, result.Lines[wantLine-cfg.FirstLine].RawHash})
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		if e.RawRef.LineNo != wantLine || e.ID != "event-"+hex.EncodeToString(sum[:]) || e.Index != int64(i+1) {
			t.Fatalf("第 %d 项身份或时间顺序变化，原始行号应为 %d", i+1, wantLine)
		}
	}
}

func BenchmarkParse1000(b *testing.B) {
	for _, scenario := range []struct{ name, line string }{
		{"有序", sshLine + "\n" + sshLine + "\n"},
		{"交错", strings.Replace(sshLine, "10:00:00", "10:00:01", 1) + "\n" + sshLine + "\n"},
	} {
		b.Run(scenario.name, func(b *testing.B) {
			cfg := config()
			raw := bytes.Repeat([]byte(scenario.line), 500)
			b.SetBytes(int64(len(raw)))
			for b.Loop() {
				result, err := parser.Parse(b.Context(), bytes.NewReader(raw), cfg)
				if err != nil || result.Valid != 1000 || result.ConsumedBytes != int64(len(raw)) ||
					result.Events[0].TimeUS > result.Events[999].TimeUS || result.Events[999].Index != 1000 {
					b.Fatal(result.Valid, err)
				}
			}
		})
	}
}

type iterator struct {
	events []event.Event
	next   int
}

func (i *iterator) Next(_ context.Context) (event.Event, bool, error) {
	if i.next == len(i.events) {
		return event.Event{}, false, nil
	}
	e := i.events[i.next]
	i.next++
	return e, true, nil
}

type sink struct{ results []finding.Finding }

func (s *sink) Write(_ context.Context, f finding.Finding) error {
	s.results = append(s.results, f)
	return nil
}

func TestFixturesThroughPublishedR001(t *testing.T) {
	raw, err := os.ReadFile("../../../engine/testdata/rules/R-001.json")
	if err != nil {
		t.Fatal(err)
	}
	sandbox, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	published, err := rule.Compile(rule.Snapshot{Spec: raw, Version: 1, SpecHash: sandbox.Config().SpecHash, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	manifestRaw, err := os.ReadFile("../../testdata/logs/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Fixtures []struct {
			File, Format string
			LineCount    int `json:"line_count"`
			Year         int
			Timezone     string
			Expected     int `json:"r001_expected_findings"`
		}
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	hosts := map[string]string{"ssh_r001_hit.log": "server-node-01", "ssh_r001_no_hit.log": "server-node-01", "ssh_mixed_users.log": "server-node-02",
		"ssh_invalid_user.log": "server-node-03", "ssh_dirty.log": "server-node-04", "ssh_rfc3164.log": "server-node-05", "nginx_combined.log": "web-node-01"}
	for _, fixture := range manifest.Fixtures {
		t.Run(fixture.File, func(t *testing.T) {
			input, err := os.ReadFile("../../testdata/logs/" + fixture.File)
			if err != nil {
				t.Fatal(err)
			}
			cfg := config()
			cfg.Format = strings.ReplaceAll(fixture.Format, "-", "_")
			cfg.SourceHost = hosts[fixture.File]
			cfg.Year = fixture.Year
			cfg.Timezone = fixture.Timezone
			result := parse(t, string(input), cfg)
			if len(result.Lines) != fixture.LineCount {
				t.Fatalf("行数: %d", len(result.Lines))
			}
			if fixture.File == "ssh_dirty.log" && (result.Valid != 1 || result.Ignored != 3 || result.ErrorLines != 2) {
				t.Fatalf("脏行分类: %+v", result)
			}
			if fixture.File == "ssh_invalid_user.log" && (result.Valid != 5 || result.Ignored != 1) {
				t.Fatal("Invalid user 被重复计数")
			}
			if fixture.File == "nginx_combined.log" && (result.Valid != 6 || result.ErrorLines != 1 || result.Events[1].HTTP.Path != "/search") {
				t.Fatal("Nginx 路径或错误分类不符")
			}
			for _, line := range result.Lines {
				original := input[line.ByteOffset : line.ByteOffset+line.ByteLength]
				hash := sha256.Sum256(original)
				if line.RawHash != hex.EncodeToString(hash[:]) {
					t.Fatal("证据摘要不符")
				}
			}
			run := func(events []event.Event) []finding.Finding {
				t.Helper()
				output := &sink{}
				_, err := engine.Run(context.Background(), &iterator{events: events}, []rule.CompiledRule{published}, engine.DefaultOptions(), output)
				if err != nil {
					t.Fatal(err)
				}
				return output.results
			}
			findings := run(result.Events)
			if fixture.File == "ssh_r001_no_hit.log" {
				boundary := strings.Replace(string(input), "11:05:00.000001", "11:05:00.000000", 1)
				if len(run(parse(t, boundary, cfg).Events)) != 1 {
					t.Fatal("闭合窗口左边界事件应保留")
				}
			}
			if len(findings) != fixture.Expected {
				t.Fatalf("命中 %d，期望 %d", len(findings), fixture.Expected)
			}
			if !reflect.DeepEqual(findings, run(parse(t, string(input), cfg).Events)) {
				t.Fatal("重放结果不稳定")
			}
			if len(findings) > 0 && (len(findings[0].Evidence) != 5 || findings[0].RuleVersion != 1) {
				t.Fatal("证据或发布规则版本不符")
			}
		})
	}
}

func TestOrderingRawOffsetsAndPartialLine(t *testing.T) {
	cfg := config()
	cfg.FirstLine = 20
	cfg.StartOffset = 500
	later := strings.Replace(sshLine, "10:00:00", "10:00:01", 1)
	input := later + "\r\n\n" + sshLine + "\n" + sshLine + "\n" + sshLine[:30]
	result := parse(t, input, cfg)
	if result.Valid != 3 || result.Ignored != 1 || result.ConsumedBytes != int64(len(input)-30) {
		t.Fatalf("半行或统计: %+v", result)
	}
	if result.Events[0].RawRef.LineNo != 22 || result.Events[1].RawRef.LineNo != 23 || result.Events[2].RawRef.LineNo != 20 {
		t.Fatal("时间和原行序排序错误")
	}
	if result.Lines[0].ByteOffset != 500 || result.Lines[0].ByteLength != int64(len(later)+2) || result.Lines[1].ByteOffset != 500+int64(len(later)+2) {
		t.Fatal("CRLF 字节定位错误")
	}
	if result.Events[0].Index != 1 || result.Events[1].Index != 2 || result.Events[0].ID == result.Events[1].ID {
		t.Fatal("事件身份或序号错误")
	}
	if result.Events[0].TimeUS != time.Date(2026, 11, 26, 2, 0, 0, 0, time.UTC).UnixMicro() {
		t.Fatal("UTC 换算错误")
	}
	if len(parse(t, sshLine, cfg).Lines) != 0 {
		t.Fatal("尾行不应消费")
	}
	cfg.AllowFinalLine = true
	if parse(t, sshLine, cfg).Valid != 1 {
		t.Fatal("完整补录文件应允许无换行尾行")
	}
}

func TestSSHDiagnostics(t *testing.T) {
	for _, test := range []struct{ name, line, code string }{
		{"主机冲突", strings.Replace(sshLine, "server-node-01", "other", 1), "HOST_MISMATCH"},
		{"非法时间", strings.Replace(sshLine, "2026-11-26", "2026-02-30", 1), "TIME_INVALID"},
		{"非法IP", strings.Replace(sshLine, "192.0.2.10", "bad-ip", 1), "IP_INVALID"},
		{"IP区域", strings.Replace(sshLine, "192.0.2.10", "fe80::1%eth0", 1), "IP_INVALID"},
		{"错误认证行", strings.Replace(sshLine, " for root", " root", 1), "AUTH_INVALID"},
		{"非法端口", strings.Replace(sshLine, "49101", "65536", 1), "AUTH_INVALID"},
		{"未知消息", "2026-11-26T10:00:00Z server-node-01 sshd[1]: Session opened", ""},
		{"非法编码", sshLine + string([]byte{255}), "ENCODING_INVALID"},
		{"NUL", sshLine + "\x00", "ENCODING_INVALID"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := parse(t, test.line+"\n", config())
			if len(result.Lines) != 1 || result.Lines[0].Code != test.code || result.Valid != 0 {
				t.Fatalf("诊断错误: %+v", result)
			}
		})
	}
	for _, method := range []string{"password", "publickey", "keyboard-interactive", "keyboard-interactive/pam"} {
		line := strings.Replace(sshLine, "Failed password for root", "Accepted "+method+" for deploy", 1)
		result := parse(t, line+"\n", config())
		if result.Valid != 1 || result.Events[0].Kind != "ssh.auth_success" || result.Events[0].SSH.AuthMethod != method {
			t.Fatal("成功认证识别错误")
		}
	}
	result := parse(t, strings.Replace(sshLine, "192.0.2.10", "::ffff:192.0.2.10", 1)+"\n", config())
	if result.Events[0].SrcIP != "192.0.2.10" {
		t.Fatal("IP 未规范化")
	}
}

func TestConfigAndReadFailures(t *testing.T) {
	for _, test := range []struct {
		pointer string
		change  func(*parser.Config)
	}{
		{"/format", func(c *parser.Config) { c.Format = "unknown" }},
		{"/source_host", func(c *parser.Config) { c.SourceHost = "" }},
		{"/year", func(c *parser.Config) { c.Format = "ssh_rfc3164" }},
		{"/timezone", func(c *parser.Config) { c.Format = "ssh_rfc3164"; c.Year = 2026 }},
		{"/timezone", func(c *parser.Config) { c.Format = "ssh_rfc3164"; c.Year = 2026; c.Timezone = "Local" }},
		{"/timezone", func(c *parser.Config) { c.Format = "ssh_rfc3164"; c.Year = 2026; c.Timezone = "+25:00" }},
		{"/max_bytes", func(c *parser.Config) { c.MaxBytes = -1 }},
		{"/start_offset", func(c *parser.Config) { c.StartOffset = -1 }},
	} {
		t.Run(test.pointer, func(t *testing.T) {
			cfg := config()
			test.change(&cfg)
			_, err := parser.Parse(context.Background(), strings.NewReader(""), cfg)
			var detail *parser.Error
			if !errors.As(err, &detail) || detail.Pointer != test.pointer {
				t.Fatalf("字段错误: %v", err)
			}
		})
	}
	for _, test := range []struct {
		text, code        string
		maxBytes, maxLine int
	}{
		{sshLine + "\n", "INPUT_TOO_LARGE", len(sshLine), 0},
		{sshLine + "\n", "LINE_TOO_LONG", 0, len(sshLine)},
		{strings.Repeat("x", 64*1024+1), "LINE_TOO_LONG", 0, 0},
	} {
		cfg := config()
		cfg.MaxBytes = test.maxBytes
		cfg.MaxLineBytes = test.maxLine
		result, err := parser.Parse(context.Background(), strings.NewReader(test.text), cfg)
		var detail *parser.Error
		if !errors.As(err, &detail) || detail.Code != test.code || !reflect.DeepEqual(result, parser.Result{}) {
			t.Fatalf("超限未整体失败: %v %+v", err, result)
		}
	}
	cfg := config()
	cfg.MaxBytes = len(sshLine) + 1
	cfg.MaxLineBytes = len(sshLine) + 1
	if parse(t, sshLine+"\n", cfg).Valid != 1 {
		t.Fatal("精确预算应通过")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if result, err := parser.Parse(ctx, strings.NewReader(sshLine+"\n"), config()); !errors.Is(err, context.Canceled) || !reflect.DeepEqual(result, parser.Result{}) {
		t.Fatal("取消应整体失败")
	}
	broken := io.MultiReader(strings.NewReader(sshLine+"\n"), failureReader{})
	if result, err := parser.Parse(context.Background(), broken, config()); err == nil || !reflect.DeepEqual(result, parser.Result{}) {
		t.Fatal("IO 错误不能返回部分结果")
	}
}

type failureReader struct{}

func (failureReader) Read([]byte) (int, error) { return 0, errors.New("合成读取失败") }

func TestLineLimitAndTimezoneTransitions(t *testing.T) {
	cfg := config()
	cfg.MaxLines = 1
	result, err := parser.Parse(context.Background(), strings.NewReader("\n\n"), cfg)
	var detail *parser.Error
	if !errors.As(err, &detail) || detail.Code != "LINE_LIMIT_EXCEEDED" || !reflect.DeepEqual(result, parser.Result{}) {
		t.Fatal("行数应有界")
	}
	if parse(t, "\n", cfg).Ignored != 1 {
		t.Fatal("精确行数预算应通过")
	}
	cfg = config()
	cfg.Format = "ssh_rfc3164"
	cfg.Year = 2026
	cfg.Timezone = "America/New_York"
	for _, test := range []struct{ stamp, code string }{{"Mar  8 02:30:00", "TIME_INVALID"}, {"Nov  1 01:30:00", "TIME_AMBIGUOUS"}} {
		line := test.stamp + " server-node-01 sshd[1]: Failed password for root from 192.0.2.10 port 22 ssh2\n"
		result := parse(t, line, cfg)
		if result.ErrorLines != 1 || result.Lines[0].Code != test.code {
			t.Fatalf("DST 诊断不符: %+v", result)
		}
	}
	line := "Nov 26 10:00:00 server-node-01 sshd[1]: Failed password for root from 192.0.2.10 port 22 ssh2\n"
	cfg.Timezone = "Asia/Shanghai"
	if parse(t, line, cfg).Events[0].TimeUS != time.Date(2026, 11, 26, 2, 0, 0, 0, time.UTC).UnixMicro() {
		t.Fatal("IANA 时区换算错误")
	}
	cfg = config()
	cfg.MaxLineBytes = 64 * 1024
	if parse(t, strings.Repeat(" ", 64*1024-1)+"\n", cfg).Ignored != 1 {
		t.Fatal("64 KiB 含分隔符边界应通过")
	}
}

func TestNginxJSONStrictTemplate(t *testing.T) {
	cfg := config()
	cfg.Format = "nginx_json_v1"
	valid := `{"time_iso8601":"2026-11-26T10:00:00.000001+08:00","remote_addr":"2001:0db8::1","request_method":"GET","request_uri":"/a%2Fb?q=1","status":"200","body_bytes_sent":0}`
	result := parse(t, valid+"\n", cfg)
	if result.Valid != 1 || result.Events[0].HTTP.Path != "/a%2Fb" || result.Events[0].SrcIP != "2001:db8::1" || *result.Events[0].HTTP.BytesSent != 0 {
		t.Fatalf("JSON 正常解析失败: %+v", result)
	}
	for _, line := range []string{
		strings.Replace(valid, `"status":"200"`, `"status":"200","status":500`, 1),
		strings.Replace(valid, `"status":"200"`, `"status":"200","st\u0061tus":500`, 1),
		strings.Replace(valid, `"status":"200"`, `"status":2e2`, 1),
		strings.Replace(valid, `"status":"200"`, `"status":null`, 1),
		strings.Replace(valid, `"body_bytes_sent":0`, `"body_bytes_sent":-1`, 1),
		strings.Replace(valid, `"body_bytes_sent":0`, `"body_bytes_sent":"9223372036854775808"`, 1),
		strings.Replace(valid, `"status":"200"`, `"status":600`, 1),
		strings.Replace(valid, `"request_uri":"/a%2Fb?q=1"`, `"request_uri":"http://example.invalid/"`, 1),
		strings.Replace(valid, `"request_uri":"/a%2Fb?q=1"`, `"request_uri":"/bad%zz"`, 1),
		strings.Replace(valid, `"body_bytes_sent":0`, `"body_bytes_sent":0,"extra":1`, 1),
		strings.Replace(valid, `,"body_bytes_sent":0`, "", 1),
		valid + ` {}`,
	} {
		if result := parse(t, line+"\n", cfg); result.ErrorLines != 1 {
			t.Errorf("应拒绝: %s", line)
		}
	}
}

func TestNginxCombinedEscapes(t *testing.T) {
	cfg := config()
	cfg.Format = "nginx_combined"
	line := `192.0.2.1 - - [26/Nov/2026:16:00:00 +0800] "GET /a\x22b?q=1 HTTP/1.1" 200 - "-" "ua\x22\x5c\xE4\xB8\xAD"`
	result := parse(t, line+"\n", cfg)
	if result.Valid != 1 || result.Events[0].HTTP.Path != `/a"b` || result.Events[0].HTTP.BytesSent != nil {
		t.Fatalf("Nginx 转义不符: %+v", result)
	}
	for _, bad := range []string{
		strings.Replace(line, `\x22`, `\"`, 1),
		strings.Replace(line, `\x22`, `\xZZ`, 1),
		strings.Replace(line, `\xE4\xB8\xAD`, `\xFF`, 1),
		line + ` "extra"`,
		strings.Replace(line, `GET /a\x22b?q=1 HTTP/1.1`, `-`, 1),
	} {
		if parse(t, bad+"\n", cfg).ErrorLines != 1 {
			t.Errorf("应拒绝: %s", bad)
		}
	}
}

func FuzzBoundedParser(f *testing.F) {
	f.Add([]byte(sshLine + "\n"))
	f.Add([]byte("\xff\n"))
	f.Add([]byte("\n"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 128*1024 {
			t.Skip()
		}
		for _, format := range []string{"ssh_rfc3339", "ssh_rfc3164", "nginx_combined", "nginx_json_v1"} {
			cfg := config()
			cfg.Format = format
			cfg.Year = 2026
			cfg.Timezone = "UTC"
			result, err := parser.Parse(context.Background(), bytes.NewReader(raw), cfg)
			if err != nil {
				if !reflect.DeepEqual(result, parser.Result{}) {
					t.Fatal("错误返回部分结果")
				}
				continue
			}
			if result.ConsumedBytes > int64(len(raw)) || len(result.Lines) != result.Valid+result.Ignored+result.ErrorLines {
				t.Fatal("消费或统计不守恒")
			}
			for i, e := range result.Events {
				if e.Validate() != nil || e.Index != int64(i+1) {
					t.Fatal("生成非法事件")
				}
			}
		}
	})
}
