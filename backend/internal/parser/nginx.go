package parser

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Double-Cloth/NetSentinel/engine/event"
)

var methodToken = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
var httpVersion = regexp.MustCompile(`^HTTP/[0-9]+\.[0-9]+$`)

func parseNginx(text string, cfg Config) (event.Event, string) {
	var e event.Event
	var stamp, ip, method, target, status, sent string
	layout := time.RFC3339Nano
	if cfg.Format == "nginx_combined" {
		fields, ok := combinedFields(text)
		if !ok {
			return e, "FORMAT_INVALID"
		}
		request := strings.Split(fields[4], " ")
		if len(request) != 3 || !httpVersion.MatchString(request[2]) {
			return e, "REQUEST_INVALID"
		}
		stamp, ip, method, target, status, sent = fields[3], fields[0], request[0], request[1], fields[5], fields[6]
		layout = "02/Jan/2006:15:04:05 -0700"
	} else {
		fields, ok := jsonFields(text)
		if !ok {
			return e, "FORMAT_INVALID"
		}
		for key, output := range map[string]*string{"time_iso8601": &stamp, "remote_addr": &ip, "request_method": &method, "request_uri": &target} {
			if json.Unmarshal(fields[key], output) != nil || string(fields[key]) == "null" {
				return e, "FORMAT_INVALID"
			}
		}
		status, sent = string(fields["status"]), string(fields["body_bytes_sent"])
		for _, output := range []*string{&status, &sent} {
			if strings.HasPrefix(*output, "\"") && json.Unmarshal([]byte(*output), output) != nil {
				return e, "FORMAT_INVALID"
			}
		}
	}
	timestamp, err := time.Parse(layout, stamp)
	if err != nil {
		return e, "TIME_INVALID"
	}
	ip, code := normalizeIP(ip)
	if code != "" {
		return e, code
	}
	if !methodToken.MatchString(method) {
		return e, "REQUEST_INVALID"
	}
	// 保留 URI 的百分号编码，只去掉 query，避免解码改变检测语义。
	uri, err := url.ParseRequestURI(target)
	if err != nil || uri.IsAbs() || !strings.HasPrefix(target, "/") || strings.ContainsAny(target, "#\r\n\t ") {
		return e, "REQUEST_INVALID"
	}
	path, _, _ := strings.Cut(target, "?")
	statusValue, ok := decimal(status)
	if !ok || statusValue < 100 || statusValue > 599 {
		return e, "STATUS_INVALID"
	}
	var bytesSent *int64
	if sent != "-" || cfg.Format == "nginx_json_v1" {
		value, ok := decimal(sent)
		if !ok {
			return e, "BYTES_INVALID"
		}
		bytesSent = &value
	}
	e = event.Event{TimeUS: timestamp.UnixMicro(), Source: "nginx", SourceHost: cfg.SourceHost, Kind: "http.access", SrcIP: ip,
		HTTP: &event.HTTP{Method: method, Path: path, Status: statusValue, BytesSent: bytesSent}}
	return e, ""
}

func decimal(text string) (int64, bool) {
	if text == "" {
		return 0, false
	}
	for _, c := range text {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	value, err := strconv.ParseInt(text, 10, 64)
	return value, err == nil
}

// combinedFields 按默认 Nginx 转义读取字段；不将其误作 Go/JSON 字符串。
func combinedFields(text string) ([]string, bool) {
	var fields []string
	for field := 0; field < 9; field++ {
		if field > 0 {
			if len(text) == 0 || text[0] != ' ' {
				return nil, false
			}
			text = strings.TrimLeft(text, " ")
		}
		if text == "" {
			return nil, false
		}
		close := byte(0)
		if field == 3 {
			if text[0] != '[' {
				return nil, false
			}
			close = ']'
		}
		if field == 4 || field == 7 || field == 8 {
			if text[0] != '"' {
				return nil, false
			}
			close = '"'
		}
		if close != 0 {
			text = text[1:]
		}
		var value strings.Builder
		i := 0
		for i < len(text) {
			c := text[i]
			if (close != 0 && c == close) || (close == 0 && c == ' ') {
				break
			}
			if c == '\\' {
				if i+3 >= len(text) || text[i+1] != 'x' {
					return nil, false
				}
				decoded, err := hex.DecodeString(text[i+2 : i+4])
				if err != nil {
					return nil, false
				}
				value.WriteByte(decoded[0])
				i += 4
			} else {
				if c < 32 || c == '"' {
					return nil, false
				}
				value.WriteByte(c)
				i++
			}
		}
		if close != 0 {
			if i == len(text) {
				return nil, false
			}
			i++
		}
		if !utf8.ValidString(value.String()) {
			return nil, false
		}
		fields = append(fields, value.String())
		text = text[i:]
	}
	return fields, strings.TrimSpace(text) == "" && fields[1] == "-"
}

func jsonFields(text string) (map[string]json.RawMessage, bool) {
	decoder := json.NewDecoder(strings.NewReader(text))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, false
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || fields[key] != nil {
			return nil, false
		}
		switch key {
		case "time_iso8601", "remote_addr", "request_method", "request_uri", "status", "body_bytes_sent":
		default:
			return nil, false
		}
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			return nil, false
		}
		fields[key] = raw
	}
	if _, err := decoder.Token(); err != nil {
		return nil, false
	}
	if len(fields) != 6 {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	return fields, true
}
