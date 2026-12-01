package api

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/parser"
)

func handleDatasets(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	fail := func(status int, code, message string) int {
		result.Data = nil
		result.Error = &APIError{Code: code, Message: message}
		return status
	}
	if deps.Auth == nil {
		return fail(503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
	}
	var token string
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		token = cookie.Value
	}
	session, err := deps.Auth.Current(r.Context(), token)
	if errors.Is(err, auth.ErrSession) {
		return fail(401, "AUTH_REQUIRED", "请先登录")
	}
	if err != nil {
		return fail(503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
	}
	if !session.User.Role.Valid() {
		return fail(403, "PERMISSION_DENIED", "当前角色无权查询数据集")
	}
	collection := r.URL.Path == "/api/v1/datasets"
	upload := collection && r.Method == http.MethodPost
	if !upload && r.Method != http.MethodGet {
		allow := "GET"
		if collection {
			allow = "GET, POST"
		}
		w.Header().Set("Allow", allow)
		return fail(405, "METHOD_NOT_ALLOWED", "请求方法不受支持")
	}
	if upload {
		if session.User.Role != auth.Admin {
			return fail(403, "PERMISSION_DENIED", "仅管理员可补录文件")
		}
		origin := expectedOrigin(r, deps.PublicOrigin)
		if origin == "" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin {
			return fail(403, "ORIGIN_DENIED", "请求来源不受信任")
		}
		if len(r.Header.Values("X-CSRF-Token")) != 1 || !hmac.Equal([]byte(session.CSRFToken), []byte(r.Header.Get("X-CSRF-Token"))) {
			return fail(403, "CSRF_INVALID", "会话验证失败，请刷新后重试")
		}
	}
	if deps.Datasets == nil {
		return fail(503, "DATASETS_UNAVAILABLE", "数据集服务暂不可用")
	}
	status := http.StatusOK
	if upload {
		var input dataset.Input
		var raw []byte
		input, raw, err = readUpload(w, r)
		if err == nil {
			var imported dataset.ImportResult
			imported, err = deps.Datasets.Import(r.Context(), input, raw, session.User.ID, result.RequestID)
			if err == nil {
				result.Data = imported
				if !imported.Reused {
					status = http.StatusCreated
				}
			}
		}
	} else {
		var filter dataset.Filter
		filter, err = datasetFilter(r)
		if err == nil {
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/datasets"), "/")
			switch {
			case collection:
				result.Data, err = deps.Datasets.List(r.Context(), filter)
			case len(parts) == 2 && parts[1] != "":
				result.Data, err = deps.Datasets.Get(r.Context(), parts[1])
			case len(parts) == 3 && parts[2] == "events":
				result.Data, err = deps.Datasets.Events(r.Context(), parts[1], filter)
			case len(parts) == 3 && parts[2] == "lines":
				result.Data, err = deps.Datasets.Lines(r.Context(), parts[1], filter)
			case len(parts) == 4 && parts[2] == "lines":
				var n int64
				n, err = strconv.ParseInt(parts[3], 10, 64)
				if err == nil && n > 0 {
					result.Data, err = deps.Datasets.RawLine(r.Context(), parts[1], n)
				} else {
					err = dataset.ErrFilter
				}
			default:
				err = dataset.ErrNotFound
			}
		}
	}
	if err == nil {
		return status
	}
	var parseError *parser.Error
	var maxError *http.MaxBytesError
	switch {
	case errors.Is(err, dataset.ErrNotFound):
		return fail(404, "NOT_FOUND", err.Error())
	case errors.Is(err, dataset.ErrPermission):
		return fail(403, "PERMISSION_DENIED", err.Error())
	case errors.Is(err, dataset.ErrFilter):
		return fail(422, "INPUT_INVALID", err.Error())
	case errors.Is(err, dataset.ErrIntegrity):
		return fail(409, "RAW_INTEGRITY_FAILED", err.Error())
	case errors.Is(err, dataset.ErrBusy):
		w.Header().Set("Retry-After", "5")
		return fail(429, "IMPORT_BUSY", err.Error())
	case errors.Is(err, analysis.ErrQueueFull):
		w.Header().Set("Retry-After", "5")
		return fail(429, "ANALYSIS_QUEUE_FULL", "分析队列已满，本次补录未发布，请稍后重试")
	case errors.Is(err, analysis.ErrRuleLimit):
		return fail(422, "RULE_LIMIT_EXCEEDED", err.Error()+"，请管理员调整此来源启用的规则后重试")
	case errors.Is(err, analysis.ErrEngineVersion):
		return fail(409, "ENGINE_VERSION_UNAVAILABLE", err.Error())
	case errors.As(err, &maxError):
		return fail(413, "INPUT_LIMIT_EXCEEDED", "文件超过 4 MiB 或请求过大")
	case errors.As(err, &parseError):
		return fail(422, parseError.Code, "文件或解析配置无效："+parseError.Pointer)
	default:
		deps.Logger.Error("数据集操作失败", "request_id", result.RequestID, "error", err)
		return fail(500, "DATASETS_UNAVAILABLE", "数据集请求失败，请稍后重试")
	}
}

// readUpload 按流读取恰好一个 config 和 file，不采用客户端文件名，也不落系统临时目录。
func readUpload(w http.ResponseWriter, r *http.Request) (dataset.Input, []byte, error) {
	var input dataset.Input
	r.Body = http.MaxBytesReader(w, r.Body, dataset.MaxBytes+16*1024)
	reader, err := r.MultipartReader()
	if err != nil {
		return input, nil, dataset.ErrFilter
	}
	seen := map[string]bool{}
	var raw []byte
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return input, nil, uploadError(err)
		}
		name := part.FormName()
		if seen[name] || (name != "config" && name != "file") {
			part.Close()
			return input, nil, dataset.ErrFilter
		}
		seen[name] = true
		limit := int64(dataset.MaxBytes)
		if name == "config" {
			limit = 4096
		}
		body, err := io.ReadAll(io.LimitReader(part, limit+1))
		part.Close()
		if err != nil {
			return input, nil, uploadError(err)
		}
		if int64(len(body)) > limit {
			return input, nil, &http.MaxBytesError{Limit: limit}
		}
		if name == "file" {
			raw = body
		} else {
			decoder := json.NewDecoder(strings.NewReader(string(body)))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
				return input, nil, dataset.ErrFilter
			}
		}
	}
	if !seen["file"] || !seen["config"] {
		return input, nil, dataset.ErrFilter
	}
	return input, raw, nil
}

func uploadError(err error) error {
	var maxError *http.MaxBytesError
	if errors.As(err, &maxError) {
		return err
	}
	return dataset.ErrFilter
}

func datasetFilter(r *http.Request) (dataset.Filter, error) {
	f := dataset.Filter{Limit: 50}
	allowed := map[string]bool{}
	if r.URL.Path == "/api/v1/datasets" {
		allowed = map[string]bool{"limit": true, "offset": true, "source": true, "log_source_id": true}
	} else if strings.HasSuffix(r.URL.Path, "/events") {
		allowed = map[string]bool{"limit": true, "offset": true, "source": true, "src_ip": true, "username": true, "from_us": true, "to_us": true}
	} else if strings.HasSuffix(r.URL.Path, "/lines") {
		allowed = map[string]bool{"limit": true, "offset": true, "classification": true}
	}
	for key, values := range r.URL.Query() {
		if len(values) != 1 || !allowed[key] {
			return f, dataset.ErrFilter
		}
		value := values[0]
		var err error
		switch key {
		case "limit":
			f.Limit, err = strconv.Atoi(value)
		case "offset":
			f.Offset, err = strconv.Atoi(value)
		case "source":
			f.Source = value
		case "log_source_id":
			f.LogSourceID = value
		case "src_ip":
			f.IP = value
		case "username":
			f.Username = value
		case "classification":
			f.Classification = value
		case "from_us", "to_us":
			var n int64
			n, err = strconv.ParseInt(value, 10, 64)
			if key == "from_us" {
				f.FromUS = &n
			} else {
				f.ToUS = &n
			}
		default:
			return f, dataset.ErrFilter
		}
		if err != nil {
			return f, dataset.ErrFilter
		}
	}
	return f, nil
}
