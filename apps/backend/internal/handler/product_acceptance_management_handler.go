package handler

import (
	"errors"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
	"strconv"
)

func acceptanceManagementService(s *svc.ServiceContext, w http.ResponseWriter, r *http.Request, requireManager bool) (*logic.MissionService, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Vary", "Cookie, Authorization")
	service := logic.NewMissionService(r.Context(), s)
	if requireManager {
		if err := service.RequireAcceptanceManager(); err != nil {
			writeMissionError(r, w, err)
			return nil, false
		}
	}
	return service, true
}
func GetAcceptanceCapabilitiesHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, _ := acceptanceManagementService(s, w, r, false)
		data, err := service.AcceptanceCapabilities()
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
func ListAcceptanceDiagnosticsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := acceptanceManagementService(s, w, r, true)
		if !ok {
			return
		}
		query := productacceptance.DiagnosticsQuery{RequirementID: r.URL.Query().Get("requirementId"), Cursor: r.URL.Query().Get("cursor")}
		if size := r.URL.Query().Get("pageSize"); size != "" {
			n, err := strconv.Atoi(size)
			if err != nil || n < 1 || n > 100 {
				writeMissionError(r, w, productacceptance.ErrInvalidInput)
				return
			}
			query.PageSize = n
		}
		data, err := service.AcceptanceDiagnostics(query)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
func CreateManualAcceptanceReviewHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := acceptanceManagementService(s, w, r, true)
		if !ok {
			return
		}
		var input types.CreateManualAcceptanceReviewRequest
		if err := decodeJSONBody(r, &input); err != nil {
			writeMissionError(r, w, productacceptance.ErrInvalidInput)
			return
		}
		data, err := service.CreateManualAcceptanceReview(input)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
func OverrideAcceptanceAssigneeHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := acceptanceManagementService(s, w, r, true)
		if !ok {
			return
		}
		var path struct {
			SelectionID string `path:"selectionId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || !isNonNilUUID(path.SelectionID) {
			writeMissionError(r, w, productacceptance.ErrInvalidInput)
			return
		}
		var input types.OverrideAcceptanceAssigneeRequest
		if err := decodeJSONBody(r, &input); err != nil {
			writeMissionError(r, w, productacceptance.ErrInvalidInput)
			return
		}
		data, err := service.OverrideAcceptanceAssignee(path.SelectionID, input)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}

func ListAcceptanceReviewersHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := acceptanceManagementService(s, w, r, true)
		if !ok {
			return
		}
		query := productacceptance.ReviewerSearch{Keyword: r.URL.Query().Get("keyword"), Cursor: r.URL.Query().Get("cursor")}
		if raw := r.URL.Query().Get("pageSize"); raw != "" {
			size, err := strconv.Atoi(raw)
			if err != nil || size < 1 || size > 50 {
				writeMissionError(r, w, productacceptance.ErrInvalidInput)
				return
			}
			query.PageSize = size
		}
		data, err := service.AcceptanceReviewers(query)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}

func ListMissedAcceptanceSchedulesHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := acceptanceManagementService(s, w, r, true)
		if !ok {
			return
		}
		query := productacceptance.MissedSchedulesQuery{Cursor: r.URL.Query().Get("cursor"), State: r.URL.Query().Get("state")}
		if size := r.URL.Query().Get("pageSize"); size != "" {
			n, err := strconv.Atoi(size)
			if err != nil || n < 1 || n > 100 {
				writeMissionError(r, w, productacceptance.ErrInvalidInput)
				return
			}
			query.PageSize = n
		}
		data, err := service.MissedAcceptanceSchedules(query)
		if err != nil {
			if errors.Is(err, productacceptance.ErrScheduleTrackingRetired) {
				writeLifecycleError(r, w, http.StatusGone, "漏跑登记功能已移除，请通过批次状态和运行日志确认执行结果")
				return
			}
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
func ResolveMissedAcceptanceScheduleHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := acceptanceManagementService(s, w, r, true)
		if !ok {
			return
		}
		var path struct {
			ID string `path:"id"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || !isNonNilUUID(path.ID) {
			writeMissionError(r, w, productacceptance.ErrInvalidInput)
			return
		}
		var input types.ResolveMissedAcceptanceScheduleRequest
		if err := decodeJSONBody(r, &input); err != nil {
			writeMissionError(r, w, productacceptance.ErrInvalidInput)
			return
		}
		data, err := service.ResolveMissedAcceptanceSchedule(path.ID, input)
		if err != nil {
			if errors.Is(err, productacceptance.ErrScheduleTrackingRetired) {
				writeLifecycleError(r, w, http.StatusGone, "漏跑登记功能已移除，请通过批次状态和运行日志确认执行结果")
				return
			}
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
