package api

import (
	"net/http"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func handleRegistrationSettings(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	if r.Method != http.MethodGet && r.Method != http.MethodPatch {
		w.Header().Set("Allow", "GET, PATCH")
		return businessError(result, 405, "METHOD_NOT_ALLOWED", "请求方法不受支持")
	}
	session, status := businessSession(r, deps, result, true, r.Method == http.MethodPatch)
	if status != 0 {
		return status
	}
	if r.Method == http.MethodGet {
		settings, err := deps.Auth.GetRegistrationSettings(r.Context(), session.User.ID)
		if err != nil {
			return identityError(w, deps, result, err)
		}
		result.Data = settings
		return http.StatusOK
	}
	var input auth.RegistrationSettingsUpdate
	if err := readJSON(w, r, &input); err != nil {
		return businessError(result, 422, "INPUT_INVALID", "注册审核设置格式无效")
	}
	settings, err := deps.Auth.SetRegistrationSettings(r.Context(), session.User.ID, result.RequestID, input)
	if err != nil {
		return identityError(w, deps, result, err)
	}
	result.Data = settings
	return http.StatusOK
}
