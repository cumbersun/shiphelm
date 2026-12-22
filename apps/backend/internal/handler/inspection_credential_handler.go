package handler

import (
	"errors"
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func ListInspectionCredentialsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		// Credential values are never returned by list APIs.
		if s != nil && s.Conf().Inner.Verbose {
			writeLifecycleError(r, w, 503, "disable Inner verbose response logging before listing credentials")
			return
		}
		var enabled *bool
		if values, ok := r.URL.Query()["enabled"]; ok {
			if len(values) != 1 || (values[0] != "true" && values[0] != "false") {
				writeLifecycleError(r, w, 400, "enabled must be true or false")
				return
			}
			value := values[0] == "true"
			enabled = &value
		}
		if s == nil || s.InspectionCredentials == nil {
			writeLifecycleError(r, w, 503, "inspection credential storage unavailable")
			return
		}
		rows, err := s.InspectionCredentials.List(r.Context(), enabled)
		if err != nil {
			writeLifecycleError(r, w, 503, "inspection credential storage unavailable")
			return
		}
		userIDs := make([]string, 0, len(rows))
		for _, row := range rows {
			userIDs = append(userIDs, row.UserID)
		}
		roles, err := logic.LoadInspectionRoles(r.Context(), s.DefaultDB, userIDs)
		if err != nil {
			writeLifecycleError(r, w, 503, "inspection user roles unavailable")
			return
		}
		items := make([]types.InspectionCredentialListItem, 0, len(rows))
		for _, row := range rows {
			items = append(items, types.InspectionCredentialListItem{InspectionCredentialData: inspectionCredentialData(row), Roles: roles[row.UserID]})
		}
		writeLifecycleSuccess(r, w, 200, types.InspectionCredentialList{Items: items, Total: len(items)})
	}
}

func UpdateInspectionCredentialHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var req types.UpdateInspectionCredentialRequest
		id := pathvar.Vars(r)["id"]
		if uuid.Validate(id) != nil || decodeInspectionRequest(w, r, &req) != nil || req.Enabled == nil {
			writeLifecycleError(r, w, 400, "valid credential id and enabled are required")
			return
		}
		if s == nil || s.InspectionCredentials == nil {
			writeLifecycleError(r, w, 503, "inspection credential storage unavailable")
			return
		}
		row, err := s.InspectionCredentials.SetEnabled(r.Context(), id, *req.Enabled)
		if errors.Is(err, inspectionauth.ErrNotFound) {
			writeLifecycleError(r, w, 404, "inspection credential not found")
			return
		}
		if err != nil {
			writeLifecycleError(r, w, 503, "credential update could not be synchronized; query the credential before retrying")
			return
		}
		writeLifecycleSuccess(r, w, 200, inspectionCredentialData(row))
	}
}

func inspectionCredentialData(row inspectionauth.Credential) types.InspectionCredentialData {
	return types.InspectionCredentialData{ID: row.ID, Key: row.Key, UserID: row.UserID, DisplayName: row.DisplayName, Enabled: row.Enabled, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}
