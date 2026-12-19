package api

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/parser"
)

func handleDatasets(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	collection := r.URL.Path == "/api/v1/datasets"
	upload := collection && r.Method == http.MethodPost
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/datasets"), "/")
	purge := r.URL.Path == "/api/v1/datasets/purge"
	detail := !purge && len(parts) == 2 && parts[1] != ""
	remove := detail && r.Method == http.MethodDelete
	rename := detail && r.Method == http.MethodPatch
	write := rename || upload || remove || (purge && r.Method == http.MethodPost)
	permission := "datasets.read"
	switch {
	case purge:
		permission = "datasets.purge"
	case upload:
		permission = "datasets.import"
	case remove:
		permission = "datasets.delete"
	case rename:
		permission = "datasets.edit"
	}
	session, status := businessSession(r, deps, result, permission, write)
	if status != 0 {
		return status
	}
	var err error
	if !write && r.Method != http.MethodGet {
		allow := "GET"
		if collection || purge {
			allow = "GET, POST"
		} else if detail {
			allow = "GET, PATCH, DELETE"
		}
		return methodNotAllowed(w, result, allow)
	}
	if deps.Datasets == nil {
		return businessError(result, 503, "DATASETS_UNAVAILABLE", "数据集服务暂不可用")
	}
	status = http.StatusOK
	if purge {
		if r.URL.RawQuery != "" {
			err = dataset.ErrFilter
		} else if r.Method == http.MethodGet {
			result.Data, err = deps.Datasets.PreviewPurge(r.Context(), session.User.ID)
		} else {
			var input struct {
				Revision     string `json:"revision"`
				Confirmation string `json:"confirmation"`
			}
			if readJSON(w, r, &input) != nil || len(input.Revision) != 64 || input.Confirmation != "清除全部日志" {
				return businessError(result, 422, "INPUT_INVALID", "请核对清除范围并输入“清除全部日志”")
			}
			var cleared dataset.PurgeResult
			cleared, err = deps.Datasets.Purge(r.Context(), input.Revision, session.User.ID, result.RequestID)
			if err == nil && cleared.CleanupPending {
				deps.Logger.Warn("日志数据已清除，部分原文清理待核验", "request_id", result.RequestID)
			}
			result.Data = cleared
		}
	} else if rename {
		name, version, bad := readDisplayName(w, r)
		if bad != nil {
			err = dataset.ErrFilter
		} else {
			err = deps.Datasets.Rename(r.Context(), parts[1], name, version, session.User.ID, result.RequestID)
			result.Data = map[string]any{"display_name": name, "row_version": version + 1}
		}
	} else if remove {
		if r.URL.RawQuery != "" || r.ContentLength != 0 {
			err = dataset.ErrFilter
		} else {
			err = deps.Datasets.Delete(r.Context(), parts[1], session.User.ID, result.RequestID)
			if err == nil {
				result.Data = map[string]bool{"deleted": true}
			}
		}
	} else if upload && r.URL.RawQuery != "" {
		err = dataset.ErrFilter
	} else if upload {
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

			switch {
			case collection:
				result.Data, err = deps.Datasets.List(r.Context(), filter)
			case detail:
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
		return businessError(result, 404, "NOT_FOUND", err.Error())
	case errors.Is(err, dataset.ErrPermission):
		return businessError(result, 403, "PERMISSION_DENIED", err.Error())
	case errors.Is(err, dataset.ErrFilter):
		return businessError(result, 422, "INPUT_INVALID", err.Error())
	case errors.Is(err, dataset.ErrLabelVersion):
		return businessError(result, 409, "VERSION_CONFLICT", err.Error())
	case errors.Is(err, dataset.ErrDeleted):
		return businessError(result, 409, "DATASET_DELETED", err.Error())
	case errors.Is(err, dataset.ErrPurgeBusy):
		return businessError(result, 409, "PURGE_BUSY", err.Error())
	case errors.Is(err, dataset.ErrPurgeChanged):
		return businessError(result, 409, "PURGE_CHANGED", err.Error())
	case errors.Is(err, dataset.ErrIntegrity):
		return businessError(result, 409, "RAW_INTEGRITY_FAILED", err.Error())
	case errors.Is(err, dataset.ErrBusy):
		w.Header().Set("Retry-After", "5")
		return businessError(result, 429, "IMPORT_BUSY", err.Error())
	case errors.Is(err, analysis.ErrQueueFull):
		w.Header().Set("Retry-After", "5")
		return businessError(result, 429, "ANALYSIS_QUEUE_FULL", "分析队列已满，本次补录未发布，请稍后重试")
	case errors.Is(err, analysis.ErrRuleLimit):
		return businessError(result, 422, "RULE_LIMIT_EXCEEDED", err.Error()+"，请管理员调整此来源启用的规则后重试")
	case errors.Is(err, analysis.ErrEngineVersion):
		return businessError(result, 409, "ENGINE_VERSION_UNAVAILABLE", err.Error())
	case errors.As(err, &maxError):
		return businessError(result, 413, "INPUT_LIMIT_EXCEEDED", "文件超过 4 MiB 或请求过大")
	case errors.As(err, &parseError):
		status := businessError(result, 422, parseError.Code, "文件或解析配置无效："+parseError.Pointer)
		result.Error.Details = []FieldError{{Path: parseError.Pointer, Message: result.Error.Message}}
		return status
	default:
		deps.Logger.Error("数据集操作失败", "request_id", result.RequestID, "error", err)
		return businessError(result, 500, "DATASETS_UNAVAILABLE", "数据集请求失败，请稍后重试")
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
			if decodeObject(body, &input) != nil {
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
	var allowed []string
	switch {
	case r.URL.Path == "/api/v1/datasets":
		allowed = []string{"source", "log_source_id", "q", "status", "origin", "from_us", "to_us"}
	case strings.HasSuffix(r.URL.Path, "/events"):
		allowed = []string{"source", "src_ip", "username", "from_us", "to_us"}
	case strings.HasSuffix(r.URL.Path, "/lines"):
		allowed = []string{"classification"}
	case r.URL.RawQuery != "":
		return dataset.Filter{}, dataset.ErrFilter
	}
	q, err := parseList(r, 50, allowed...)
	if err != nil {
		return dataset.Filter{}, dataset.ErrFilter
	}
	return dataset.Filter{Limit: q.limit, Offset: q.offset, FromUS: q.from, ToUS: q.to, Source: q.Get("source"), LogSourceID: q.Get("log_source_id"), Search: q.Get("q"), Status: q.Get("status"), Origin: q.Get("origin"), IP: q.Get("src_ip"), Username: q.Get("username"), Classification: q.Get("classification")}, nil
}
