// Package api 提供统一响应、身份入口和基础健康检查。
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/agent"
	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/collection"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/notify"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

type Dependencies struct {
	Changes        *repository.Changes
	DatabaseReady  func(context.Context) error
	DirectoryReady func() error
	Logger         *slog.Logger
	Auth           *auth.Service
	PublicOrigin   string
	Datasets       *dataset.Service
	Analysis       *analysis.Service
	Agent          *agent.Service
	Collection     *collection.Service
	Notifications  *notify.Service
}

type Health struct {
	Status           string            `json:"status"`
	Checks           map[string]string `json:"checks,omitempty"`
	SemanticsVersion string            `json:"engine_semantics_version,omitempty"`
}

type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

type APIError struct {
	Details []FieldError `json:"details,omitempty"`
	Code    string       `json:"code"`
	Message string       `json:"message"`
}

type response struct {
	Data      any       `json:"data,omitempty"`
	Error     *APIError `json:"error,omitempty"`
	RequestID string    `json:"request_id"`
}

func New(deps Dependencies) http.Handler {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := make([]byte, 16)
		if _, err := rand.Read(id); err != nil {
			http.Error(w, "请求标识生成失败", http.StatusInternalServerError)
			return
		}
		requestID := hex.EncodeToString(id)
		w.Header().Set("X-Request-ID", requestID)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		status := http.StatusOK
		result := response{RequestID: requestID}
		var payload any = &result
		switch r.URL.Path {
		case "/api/v1/agent", "/api/v1/agent/chat":
			status = handleAgent(w, r, deps, &result)
		case "/api/v1/agent/mcp":
			status, payload = handleMCP(w, r, deps, &result)
		case "/api/v1/auth/login", "/api/v1/auth/me", "/api/v1/auth/logout", "/api/v1/auth/accounts":
			status = handleAuth(w, r, deps, &result)
		case "/api/v1/auth/registration-token", "/api/v1/auth/register":
			status = handleRegistration(w, r, deps, &result)
		case "/api/v1/registration-settings":
			status = handleRegistrationSettings(w, r, deps, &result)
		case "/api/v1/changes":
			status = handleChanges(w, r, deps, &result)
		case "/api/v1/audit-logs":
			status = handleAudit(w, r, deps, &result)
		case "/api/v1/metrics/summary":
			status = handleAnalysis(w, r, deps, &result)
		case "/api/v1/health/live", "/api/v1/health/ready":
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				status = methodNotAllowed(w, &result, "GET, HEAD")
				break
			}
			health := Health{Status: "ok"}
			if r.URL.Path == "/api/v1/health/ready" {
				ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
				defer cancel()
				health.Checks = map[string]string{"api": "ready", "database": "ready", "directory": "ready"}
				health.SemanticsVersion = rule.SemanticsVersion
				if deps.DatabaseReady == nil || deps.DatabaseReady(ctx) != nil {
					health.Checks["database"] = "unavailable"
					status = http.StatusServiceUnavailable
				}
				if deps.DirectoryReady == nil || deps.DirectoryReady() != nil {
					health.Checks["directory"] = "unavailable"
					status = http.StatusServiceUnavailable
				}
				if status != http.StatusOK {
					health.Status = "unavailable"
				}
			}
			result.Data = health
		default:
			switch {
			case resourcePath(r.URL.Path, conversationsPath):
				status = handleConversations(w, r, deps, &result)
			case resourcePath(r.URL.Path, "/api/v1/tasks"), resourcePath(r.URL.Path, "/api/v1/alerts"), resourcePath(r.URL.Path, "/api/v1/rules"):
				status = handleAnalysis(w, r, deps, &result)
			case resourcePath(r.URL.Path, "/api/v1/investigations"):
				status = handleInvestigations(w, r, deps, &result, strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/"))
			case resourcePath(r.URL.Path, sourcesPath):
				status = handleCollection(w, r, deps, &result)
			case strings.HasPrefix(r.URL.Path, notificationsPath+"/"):
				status = handleNotifications(w, r, deps, &result)
			case resourcePath(r.URL.Path, "/api/v1/users"):
				status = handleUsers(w, r, deps, &result)
			case resourcePath(r.URL.Path, "/api/v1/datasets"):
				status = handleDatasets(w, r, deps, &result)
			default:
				status = http.StatusNotFound
				result.Error = &APIError{Code: "NOT_FOUND", Message: "请求的接口不存在"}
			}
		}
		w.WriteHeader(status)
		if payload != nil && r.Method != http.MethodHead && status != http.StatusNoContent {
			if err := json.NewEncoder(w).Encode(payload); err != nil {
				deps.Logger.Error("响应写入失败", "request_id", requestID)
			}
		}
		deps.Logger.Info("HTTP 请求完成", "request_id", requestID, "method", r.Method, "status", status, "duration_ms", time.Since(start).Milliseconds())
	})
}

// 每个前台工作台只保持一个等待请求，等待期间不占用 SQLite 连接。
func handleChanges(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	if _, status := businessSession(r, deps, result, "metrics.read", false); status != 0 {
		return status
	}
	if r.Method != http.MethodGet {
		return methodNotAllowed(w, result, "GET")
	}
	q, err := uniqueQuery(r.URL.RawQuery)
	if err != nil || len(q) > 0 && (len(q) != 1 || q.Get("since") == "" || len(q.Get("since")) > 64) {
		return businessError(result, 422, "INPUT_INVALID", "变更标识无效")
	}
	if deps.Changes == nil {
		return businessError(result, 503, "CHANGES_UNAVAILABLE", "暂时无法同步变更")
	}
	revision, changed := deps.Changes.Snapshot()
	if q.Get("since") == revision {
		select {
		case <-r.Context().Done():
			return http.StatusNoContent
		case <-changed:
			revision, _ = deps.Changes.Snapshot()
		case <-time.After(8 * time.Second):
		}
		if _, status := businessSession(r, deps, result, "metrics.read", false); status != 0 {
			return status
		}
	}
	result.Data = map[string]string{"revision": revision}
	return http.StatusOK
}

func resourcePath(path, root string) bool {
	return path == root || strings.HasPrefix(path, root+"/")
}
