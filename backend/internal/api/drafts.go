package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/engine/predicate"
)

func handleDrafts(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response, path string) int {
	const validatePath = "rules/validate"
	write := r.Method != http.MethodGet
	session, status := businessSession(r, deps, result, path != validatePath, write)
	if status != 0 {
		return status
	}
	if path == validatePath && session.User.Role == auth.Auditor {
		return businessError(result, 403, "PERMISSION_DENIED", "当前角色只能查看已发布规则")
	}
	if deps.Analysis == nil {
		return businessError(result, 503, "ANALYSIS_UNAVAILABLE", "分析服务暂不可用")
	}
	ctx := r.Context()
	var err error
	switch {
	case path == validatePath && r.Method == http.MethodPost:
		var raw []byte
		raw, err = ruleBody(w, r, 64*1024)
		if err == nil {
			result.Data, err = analysis.ValidateCount(raw)
		}
	case path == "rules/drafts" && r.Method == http.MethodGet:
		var limit, offset int
		limit, offset, err = pageQuery(r)
		if err == nil {
			var items []analysis.DraftSummary
			items, err = deps.Analysis.Drafts(ctx, limit+1, offset)
			result.Data = dataset.Page[analysis.DraftSummary]{Items: items[:min(limit, len(items))], Limit: limit, Offset: offset, HasMore: len(items) > limit}
		}
	case strings.HasSuffix(path, "/draft") && r.Method == http.MethodGet:
		result.Data, err = deps.Analysis.Draft(ctx, strings.Split(path, "/")[1])
	case strings.HasSuffix(path, "/draft") && r.Method == http.MethodPut:
		var raw []byte
		raw, err = ruleBody(w, r, 64*1024+1024)
		if err == nil {
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.DisallowUnknownFields()
			var input struct {
				Revision *int64          `json:"draft_revision"`
				Spec     json.RawMessage `json:"spec"`
			}
			if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Revision == nil {
				err = auth.ErrInput
			} else {
				result.Data, err = deps.Analysis.SaveDraft(ctx, strings.Split(path, "/")[1], *input.Revision, input.Spec, session.User.ID, result.RequestID)
			}
		}
	default:
		allow := "GET, PUT"
		if path == validatePath {
			allow = "POST"
		}
		if path == "rules/drafts" {
			allow = "GET"
		}
		w.Header().Set("Allow", allow)
		return businessError(result, 405, "METHOD_NOT_ALLOWED", "请求方法不受支持")
	}
	var validation *predicate.Error
	switch {
	case err == nil:
		return http.StatusOK
	case errors.As(err, &validation):
		status := businessError(result, 422, validation.Code, validation.Message)
		result.Error.Details = []FieldError{{Path: validation.Path, Message: validation.Message}}
		return status
	case errors.Is(err, auth.ErrInput):
		return businessError(result, 422, "RULE_INPUT_INVALID", "规则请求无效或超过大小上限")
	case errors.Is(err, analysis.ErrPermission):
		return businessError(result, 403, "PERMISSION_DENIED", "仅启用的管理员可保存草稿")
	case errors.Is(err, analysis.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", "规则草稿不存在")
	case errors.Is(err, analysis.ErrDraftVersion):
		return businessError(result, 409, "VERSION_CONFLICT", err.Error())
	default:
		deps.Logger.Error("规则草稿操作失败", "request_id", result.RequestID, "error", err)
		return businessError(result, 500, "ANALYSIS_UNAVAILABLE", "规则请求失败，请稍后重试")
	}
}

func ruleBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		return nil, auth.ErrInput
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil, auth.ErrInput
	}
	return raw, nil
}
