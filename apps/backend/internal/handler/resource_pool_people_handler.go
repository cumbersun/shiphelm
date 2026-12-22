package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/rolecatalog"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
)

func resourcePoolAuthorized(r *http.Request, svcCtx *svc.ServiceContext) bool {
	if svcCtx == nil || svcCtx.UsersModel == nil {
		return false
	}
	userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false
	}
	user, err := svcCtx.UsersModel.FindOne(r.Context(), userID)
	if err != nil {
		return false
	}
	allowedUserIDs := svcCtx.Config.ResourcePoolSync.HRPMOUserIDs
	if model.HasResourcePoolAccess(user.Id, false, allowedUserIDs) {
		return true
	}
	if svcCtx.RoleAssignmentsModel != nil {
		isSystemAdmin, err := svcCtx.RoleAssignmentsModel.IsSystemAdmin(r.Context(), user.Id)
		if err == nil && isSystemAdmin {
			return true
		}
	}
	profileUserID, err := uuid.Parse(user.Id)
	if err != nil || svcCtx.ResourcePoolProfilesRepo == nil {
		return false
	}
	roleAllowed, err := svcCtx.ResourcePoolProfilesRepo.IsHrOrPmo(r.Context(), profileUserID)
	return err == nil && model.HasResourcePoolAccess(user.Id, roleAllowed, allowedUserIDs)
}

func ResourcePoolPeopleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !resourcePoolAuthorized(r, svcCtx) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "RESOURCE_POOL_FORBIDDEN", "resource pool permission required")
			return
		}
		if svcCtx == nil || svcCtx.ResourcePoolPeopleRepo == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "RESOURCE_POOL_UNAVAILABLE", "resource pool is unavailable")
			return
		}
		q := repo.ResourcePoolPeopleQuery{Name: strings.TrimSpace(r.URL.Query().Get("name")), Role: strings.TrimSpace(r.URL.Query().Get("role")), Group: r.URL.Query().Get("group") == "true"}
		q.NoBusiness = r.URL.Query().Get("noBusiness") == "true" || r.URL.Query().Get("no_business") == "true"
		q.NoRole = r.URL.Query().Get("noRole") == "true" || r.URL.Query().Get("no_role") == "true"
		if raw := r.URL.Query().Get("businessIds"); raw != "" {
			q.BusinessIDs = strings.Split(raw, ",")
		}
		for _, raw := range strings.Split(r.URL.Query().Get("groupBy"), ",") {
			dimension := repo.ResourcePoolGroupDimension(strings.ToLower(strings.TrimSpace(raw)))
			switch dimension {
			case repo.ResourcePoolGroupDimensionBusiness, repo.ResourcePoolGroupDimensionRole:
				q.GroupBy = append(q.GroupBy, dimension)
			}
		}
		result, err := svcCtx.ResourcePoolPeopleRepo.ListPeople(r.Context(), q)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "RESOURCE_POOL_PEOPLE_FAILED", err.Error())
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func ResourcePoolOptionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !resourcePoolAuthorized(r, svcCtx) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "RESOURCE_POOL_FORBIDDEN", "resource pool permission required")
			return
		}
		if svcCtx == nil || svcCtx.ResourcePoolPeopleRepo == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "RESOURCE_POOL_UNAVAILABLE", "resource pool is unavailable")
			return
		}
		excludeTestSpace := false
		if cfg := svcCtx.Conf(); cfg != nil {
			excludeTestSpace = cfg.ResourcePoolExcludeTestSpace()
		}
		result, err := svcCtx.ResourcePoolPeopleRepo.Options(r.Context(), excludeTestSpace)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "RESOURCE_POOL_OPTIONS_FAILED", err.Error())
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

type resourcePoolPersonPatchRequest struct {
	BusinessIDs      *[]string       `json:"businessIds"`
	ModuleIDs        *[]string       `json:"moduleIds"`
	ModuleID         json.RawMessage `json:"moduleId"`
	RoleOverride     json.RawMessage `json:"roleOverride"`
	IsOwner          *bool           `json:"isOwner"`
	OwnerBusinessIDs *[]string       `json:"ownerBusinessIds"` // selected first- and second-level business line IDs
	Version          *int64          `json:"version"`
}

func ResourcePoolPersonPatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !resourcePoolAuthorized(r, svcCtx) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "RESOURCE_POOL_FORBIDDEN", "resource pool permission required")
			return
		}
		if svcCtx == nil || svcCtx.ResourcePoolPeopleEditorRepo == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "RESOURCE_POOL_UNAVAILABLE", "resource pool is unavailable")
			return
		}
		id, err := uuid.Parse(strings.TrimSpace(pathvar.Vars(r)["userId"]))
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_USER_ID", "userId is invalid")
			return
		}
		var req resourcePoolPersonPatchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
			return
		}
		if req.Version == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VERSION_REQUIRED", "version is required")
			return
		}
		if req.IsOwner != nil && req.OwnerBusinessIDs != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "AMBIGUOUS_OWNER_SELECTION", "provide ownerBusinessIds or isOwner, not both")
			return
		}
		patch := repo.ResourcePoolPeopleEditorPatch{IsOwner: req.IsOwner, UpdatedBy: uuidPtrFromContext(r)}
		if req.OwnerBusinessIDs != nil {
			patch.OwnerBusinessIDsSet = true
			for _, raw := range *req.OwnerBusinessIDs {
				businessID, parseErr := uuid.Parse(strings.TrimSpace(raw))
				if parseErr != nil {
					lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_BUSINESS_ID", "owner business id is invalid")
					return
				}
				patch.OwnerBusinessIDs = append(patch.OwnerBusinessIDs, businessID)
			}
		}
		if req.BusinessIDs != nil {
			patch.BusinessIDsSet = true
			for _, raw := range *req.BusinessIDs {
				bid, e := uuid.Parse(strings.TrimSpace(raw))
				if e != nil {
					lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_BUSINESS_ID", "business id is invalid")
					return
				}
				patch.BusinessIDs = append(patch.BusinessIDs, bid)
			}
		}
		hasLegacyModuleID := len(req.ModuleID) > 0
		if req.ModuleIDs != nil && hasLegacyModuleID {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "AMBIGUOUS_MODULE_SELECTION", "provide moduleIds or moduleId, not both")
			return
		}
		if req.ModuleIDs != nil {
			patch.ModulesSet = true
			for _, raw := range *req.ModuleIDs {
				moduleID, parseErr := uuid.Parse(strings.TrimSpace(raw))
				if parseErr != nil {
					lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_MODULE_ID", "module id is invalid")
					return
				}
				patch.ModuleIDs = append(patch.ModuleIDs, moduleID)
			}
		} else if hasLegacyModuleID {
			patch.ModulesSet = true
			legacyModuleID := strings.TrimSpace(string(req.ModuleID))
			if legacyModuleID != "null" {
				var rawModuleID string
				if json.Unmarshal(req.ModuleID, &rawModuleID) != nil {
					lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_MODULE_ID", "module id is invalid")
					return
				}
				if rawModuleID = strings.TrimSpace(rawModuleID); rawModuleID != "" {
					moduleID, parseErr := uuid.Parse(rawModuleID)
					if parseErr != nil {
						lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_MODULE_ID", "module id is invalid")
						return
					}
					patch.ModuleIDs = append(patch.ModuleIDs, moduleID)
				}
			}
		}
		if len(req.RoleOverride) > 0 {
			patch.RoleSet = true
			if strings.TrimSpace(string(req.RoleOverride)) != "null" {
				var role string
				if json.Unmarshal(req.RoleOverride, &role) != nil || strings.TrimSpace(role) == "" {
					lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_ROLE", "roleOverride is invalid")
					return
				}
				canonicalRoleKey, ok := rolecatalog.CanonicalKey(role)
				if !ok {
					lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_ROLE", "roleOverride is invalid")
					return
				}
				patch.RoleKey = &canonicalRoleKey
			}
		}
		profile, err := svcCtx.ResourcePoolPeopleEditorRepo.UpdatePerson(r.Context(), id, *req.Version, patch)
		if err != nil {
			if errors.Is(err, repo.ErrResourcePoolPeopleConflict) || errors.Is(err, repo.ErrResourcePoolProfileConflict) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusConflict, "RESOURCE_POOL_VERSION_CONFLICT", "resource pool person was modified")
				return
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "PERSON_NOT_FOUND", "person not found")
				return
			}
			if errors.Is(err, repo.ErrResourcePoolModuleNotFound) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_MODULE_ID", "module id is invalid or inactive")
				return
			}
			if errors.Is(err, repo.ErrResourcePoolModuleBusinessMismatch) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "MODULE_BUSINESS_MISMATCH", "modules must belong to the selected business lines")
				return
			}
			if errors.Is(err, repo.ErrResourcePoolOwnerBusinessMismatch) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "OWNER_BUSINESS_MISMATCH", "owners must belong to the selected business lines")
				return
			}
			if errors.Is(err, repo.ErrResourcePoolRoleNotFound) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_ROLE", "role is invalid or inactive")
				return
			}
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "RESOURCE_POOL_UPDATE_FAILED", err.Error())
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, profile)
	}
}

func uuidPtrFromContext(r *http.Request) *uuid.UUID {
	raw, _ := r.Context().Value(ctxkey.UserIDKey).(string)
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil
	}
	return &id
}
