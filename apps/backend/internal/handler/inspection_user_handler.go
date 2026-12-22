package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

// PutInspectionUserHandler is an Inner-only endpoint. Its successful response
// contains a secret and must never be attached to response-body event capture.
func PutInspectionUserHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		// go-zero Verbose mode captures successful response bodies outside this handler.
		if s != nil && s.Conf().Inner.Verbose {
			writeLifecycleError(r, w, http.StatusServiceUnavailable, "disable Inner verbose response logging before issuing credentials")
			return
		}
		var req types.PutInspectionUserRequest
		if err := decodeInspectionRequest(w, r, &req); err != nil {
			writeLifecycleError(r, w, 400, "invalid request body")
			return
		}
		if err := logic.ValidateInspectionUserRequest(pathvar.Vars(r)["key"], req); err != nil {
			writeLifecycleCause(r, w, 400, err)
			return
		}

		if s == nil || s.InspectionCredentials == nil {
			writeLifecycleError(r, w, http.StatusServiceUnavailable, "inspection user or credential storage unavailable")
			return
		}
		rotate := req.UpdateToken == nil || *req.UpdateToken
		if !rotate {
			rows, err := s.InspectionCredentials.List(r.Context(), nil)
			if err != nil {
				writeLifecycleError(r, w, 503, "inspection credential storage unavailable")
				return
			}
			found := false
			for _, row := range rows {
				if row.Key == pathvar.Vars(r)["key"] {
					found = true
					break
				}
			}
			if !found {
				writeLifecycleError(r, w, 404, "inspection credential not found")
				return
			}
		}
		result, err := logic.PutInspectionUser(r.Context(), s.DefaultDB, pathvar.Vars(r)["key"], req)
		switch {
		case errors.Is(err, logic.ErrInspectionUserNotFound):
			writeLifecycleCause(r, w, 404, err)
		case errors.Is(err, logic.ErrInspectionUserInvalid):
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
		case errors.Is(err, logic.ErrInspectionUserConflict):
			writeLifecycleError(r, w, http.StatusConflict, logic.ErrInspectionUserConflict.Error())
		case errors.Is(err, logic.ErrInspectionStoreUnavailable):
			writeLifecycleError(r, w, http.StatusServiceUnavailable, "inspection user or credential storage unavailable")
		case err != nil:
			writeLifecycleInternalError(r, w, err)
		default:
			now := time.Now().UTC()
			result.CredentialID = uuid.NewString()
			result.Enabled = true
			credential := inspectionauth.Credential{ID: result.CredentialID, Key: result.Key, UserID: result.UserID, DisplayName: result.DisplayName, Token: result.Token, TokenHash: result.TokenHash, Enabled: true, CreatedAt: now, UpdatedAt: now}
			stored, err := s.InspectionCredentials.Put(r.Context(), credential, rotate)
			if errors.Is(err, inspectionauth.ErrNotFound) {
				writeLifecycleError(r, w, 404, "inspection credential not found")
				return
			}
			if errors.Is(err, inspectionauth.ErrConflict) {
				writeLifecycleError(r, w, 409, inspectionauth.ErrConflict.Error())
				return
			}
			if err != nil {
				writeLifecycleError(r, w, 503, "credential creation could not be synchronized; user may already exist; retry with the same key")
				return
			}
			result.CredentialID, result.Enabled = stored.ID, stored.Enabled
			result.Token, result.TokenHash = stored.Token, stored.TokenHash
			status := http.StatusOK
			if result.Created {
				status = http.StatusCreated
			}
			writeLifecycleSuccess(r, w, status, result)
		}
	}
}

func decodeInspectionRequest(w http.ResponseWriter, r *http.Request, value any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("invalid request body")
	}
	return nil
}
