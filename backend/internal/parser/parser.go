// Package parser 将有界原始日志转换为有序事件和可追溯诊断，不执行采集或发布。
package parser

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // 容器和 Windows 均使用随 Go 固定的 IANA 数据回退。
	"unicode/utf8"

	"github.com/Double-Cloth/NetSentinel/engine/event"
)

const Version = "1.0.0"

const MaxLineBytes = 64 * 1024

type Config struct {
	Format, DatasetID, FileID, SourceHost string
	Year                                  int
	Timezone                              string
	StartOffset, FirstLine                int64
	MaxBytes, MaxLineBytes                int
	// AllowFinalLine 仅用于完整补录文件；采集默认保留无 LF 的尾行。
	AllowFinalLine bool
	MaxLines       int
}

type Error struct {
	Code, Pointer string
}

func (e *Error) Error() string { return e.Code + ": " + e.Pointer }

type Line struct {
	LineNo, ByteOffset, ByteLength int64
	RawHash, Classification, Code  string
}

type Result struct {
	Events                     []event.Event
	Lines                      []Line
	ConsumedBytes              int64
	Valid, Ignored, ErrorLines int
}

// 延续 [dataset_id,file_id,line_no,raw_hash] 的 JSON 摘要。前两项只转义一次，
// 后两项为十进制行号和本地生成的十六进制摘要，可复用当前解析调用的缓冲区。
func eventID(prefix []byte, line Line) string {
	raw := strconv.AppendInt(prefix, line.LineNo, 10)
	raw = append(raw, ',', '"')
	raw = append(raw, line.RawHash...)
	raw = append(raw, '"', ']')
	digest := sha256.Sum256(raw)
	return string(hex.AppendEncode([]byte("event-"), digest[:]))
}

// Parse 只返回完整成功读取的结果。系统错误返回空结果，调用方不得发布部分数据。
// Reader 必须由调用方提供读取期限；context 无法中断不支持取消的阻塞 Read。
func Parse(ctx context.Context, input io.Reader, cfg Config) (Result, error) {
	if cfg.MaxBytes == 0 {
		cfg.MaxBytes = 4 * 1024 * 1024
	}
	if cfg.MaxLineBytes == 0 {
		cfg.MaxLineBytes = MaxLineBytes
	}
	if cfg.FirstLine == 0 {
		cfg.FirstLine = 1
	}
	if cfg.MaxLines == 0 {
		cfg.MaxLines = 100000
	}
	location, err := validate(cfg)
	if err != nil {
		return Result{}, err
	}
	if input == nil {
		return Result{}, &Error{Code: "INPUT_INVALID", Pointer: "/input"}
	}
	reader := bufio.NewReaderSize(io.LimitReader(input, int64(cfg.MaxBytes)+1), cfg.MaxLineBytes+1)
	prefix, err := json.Marshal([2]string{cfg.DatasetID, cfg.FileID})
	if err != nil {
		return Result{}, err
	}
	prefix[len(prefix)-1] = ','
	prefix = slices.Grow(prefix, 19+4+sha256.Size*2)
	var result Result
	for {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		raw, readErr := reader.ReadSlice('\n')
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if result.ConsumedBytes+int64(len(raw)) > int64(cfg.MaxBytes) {
			return Result{}, &Error{Code: "INPUT_TOO_LARGE", Pointer: "/input"}
		}
		if len(raw) > cfg.MaxLineBytes || errors.Is(readErr, bufio.ErrBufferFull) {
			return Result{}, &Error{Code: "LINE_TOO_LONG", Pointer: "/input"}
		}
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return Result{}, fmt.Errorf("读取日志失败: %w", readErr)
		}
		if len(raw) == 0 {
			break
		}
		if errors.Is(readErr, io.EOF) && !cfg.AllowFinalLine {
			break
		}
		if len(result.Lines) >= cfg.MaxLines {
			return Result{}, &Error{Code: "LINE_LIMIT_EXCEEDED", Pointer: "/input"}
		}
		hash := sha256.Sum256(raw)
		line := Line{LineNo: cfg.FirstLine + int64(len(result.Lines)), ByteOffset: cfg.StartOffset + result.ConsumedBytes,
			ByteLength: int64(len(raw)), RawHash: hex.EncodeToString(hash[:])}
		text := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		var e event.Event
		code := ""
		switch {
		case !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0:
			code = "ENCODING_INVALID"
		case strings.TrimSpace(text) == "":
			code = "IGNORED"
		case strings.HasPrefix(cfg.Format, "ssh_"):
			e, code = parseSSH(text, cfg, location)
		default:
			e, code = parseNginx(text, cfg)
		}
		if code == "" {
			e.SchemaVersion, e.DatasetID, e.Index = 1, cfg.DatasetID, 1
			e.RawRef = event.RawRef{FileID: cfg.FileID, LineNo: line.LineNo, RawHash: line.RawHash}
			e.ID = eventID(prefix, line)
			if e.Validate() != nil {
				code = "EVENT_INVALID"
			}
		}
		switch code {
		case "":
			line.Classification = "event"
			result.Events = append(result.Events, e)
			result.Valid++
		case "IGNORED":
			line.Classification = "ignored"
			result.Ignored++
		default:
			line.Classification, line.Code = "error", code
			result.ErrorLines++
		}
		result.Lines = append(result.Lines, line)
		result.ConsumedBytes += int64(len(raw))
		if errors.Is(readErr, io.EOF) {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	// 原始行号唯一，时间相同也能确定全序。
	sort.Slice(result.Events, func(i, j int) bool {
		if result.Events[i].TimeUS == result.Events[j].TimeUS {
			return result.Events[i].RawRef.LineNo < result.Events[j].RawRef.LineNo
		}
		return result.Events[i].TimeUS < result.Events[j].TimeUS
	})
	for i := range result.Events {
		result.Events[i].Index = int64(i + 1)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return result, nil
}

// ValidateSource 校验 Web 和采集共同使用的格式、身份与时间参数。
func ValidateSource(format, host string, year int, timezone string) error {
	if format != "ssh_rfc3164" && (year != 0 || timezone != "") {
		return &Error{Code: "CONFIG_INVALID", Pointer: "/config"}
	}
	_, err := validate(Config{
		Format: format, SourceHost: host, Year: year, Timezone: timezone,
		DatasetID: "validation", FileID: "validation", FirstLine: 1, MaxBytes: 1, MaxLineBytes: 1, MaxLines: 1,
	})
	return err
}

func validate(cfg Config) (*time.Location, error) {
	fail := func(pointer string) (*time.Location, error) {
		return nil, &Error{Code: "CONFIG_INVALID", Pointer: pointer}
	}
	switch cfg.Format {
	case "ssh_rfc3339", "ssh_rfc3164", "nginx_combined", "nginx_json_v1":
	default:
		return fail("/format")
	}
	for _, field := range []struct{ pointer, value string }{{"/dataset_id", cfg.DatasetID}, {"/file_id", cfg.FileID}, {"/source_host", cfg.SourceHost}} {
		if strings.TrimSpace(field.value) == "" || len(field.value) > 8192 || !utf8.ValidString(field.value) || strings.ContainsAny(field.value, "\x00\r\n") {
			return fail(field.pointer)
		}
	}
	if cfg.MaxBytes < 1 || cfg.MaxBytes > 100*1024*1024 {
		return fail("/max_bytes")
	}
	if cfg.MaxLineBytes < 1 || cfg.MaxLineBytes > MaxLineBytes {
		return fail("/max_line_bytes")
	}
	if cfg.MaxLines < 1 || cfg.MaxLines > 1000000 {
		return fail("/max_lines")
	}
	if cfg.StartOffset < 0 || cfg.StartOffset > math.MaxInt64-int64(cfg.MaxBytes) {
		return fail("/start_offset")
	}
	if cfg.FirstLine < 1 || cfg.FirstLine > math.MaxInt64-int64(cfg.MaxBytes) {
		return fail("/first_line")
	}
	if cfg.Format != "ssh_rfc3164" {
		return time.UTC, nil
	}
	if cfg.Year < 1 || cfg.Year > 9999 {
		return fail("/year")
	}
	if cfg.Timezone == "" || cfg.Timezone == "Local" {
		return fail("/timezone")
	}
	// 兼容既有合成夹具的固定偏移；生产配置也可使用显式 IANA 时区。
	if len(cfg.Timezone) == 6 && (cfg.Timezone[0] == '+' || cfg.Timezone[0] == '-') {
		t, err := time.Parse("-07:00", cfg.Timezone)
		if err != nil || t.Format("-07:00") != cfg.Timezone || cfg.Timezone[1:3] >= "24" {
			return fail("/timezone")
		}
		_, offset := t.Zone()
		return time.FixedZone(cfg.Timezone, offset), nil
	}
	location, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return fail("/timezone")
	}
	return location, nil
}
