package handler

import (
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
	"strings"
)

type modulePath struct {
	BusinessID string `path:"businessId"`
	ModuleID   string `path:"moduleId"`
}

func ListBusinessModulesHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p modulePath
		if httpx.ParsePath(r, &p) != nil || p.BusinessID == "" {
			writeLifecycleError(r, w, 400, "businessId is required")
			return
		}
		v, e := logic.NewBusinessModuleLogic(lifecycleAPIContext(r), s).List(p.BusinessID)
		if e != nil {
			writeLifecycleError(r, w, 400, e.Error())
			return
		}
		writeLifecycleSuccess(r, w, 200, v)
	}
}
func CreateBusinessModuleHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p modulePath
		_ = httpx.ParsePath(r, &p)
		var in types.BusinessModuleCreateRequest
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			writeLifecycleError(r, w, 400, "invalid json body")
			return
		}
		v, e := logic.NewBusinessModuleLogic(lifecycleAPIContext(r), s).Create(p.BusinessID, &in)
		if e != nil {
			writeLifecycleError(r, w, moduleWriteStatus(e), e.Error())
			return
		}
		writeLifecycleSuccess(r, w, 201, v)
	}
}
func PatchBusinessModuleHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p modulePath
		_ = httpx.ParsePath(r, &p)
		var in types.BusinessModulePatchRequest
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			writeLifecycleError(r, w, 400, "invalid json body")
			return
		}
		v, e := logic.NewBusinessModuleLogic(lifecycleAPIContext(r), s).Patch(p.ModuleID, &in)
		if e != nil {
			status := moduleWriteStatus(e)
			if errors.Is(e, repo.ErrBusinessModuleParentHasChildren) || errors.Is(e, repo.ErrBusinessModuleBusinessSpaceMismatch) {
				status = http.StatusConflict
			}
			if errors.Is(e, repo.ErrBusinessModuleBusinessNotFound) {
				status = http.StatusNotFound
			}
			writeLifecycleError(r, w, status, e.Error())
			return
		}
		writeLifecycleSuccess(r, w, 200, v)
	}
}
func StatusBusinessModuleHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p modulePath
		_ = httpx.ParsePath(r, &p)
		var in types.BusinessModuleStatusRequest
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			writeLifecycleError(r, w, 400, "invalid json body")
			return
		}
		v, e := logic.NewBusinessModuleLogic(lifecycleAPIContext(r), s).Status(p.ModuleID, in.Status)
		if e != nil {
			writeLifecycleError(r, w, moduleWriteStatus(e), e.Error())
			return
		}
		writeLifecycleSuccess(r, w, 200, v)
	}
}
func DeleteBusinessModuleHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p modulePath
		_ = httpx.ParsePath(r, &p)
		c, e := logic.NewBusinessModuleLogic(lifecycleAPIContext(r), s).Delete(p.ModuleID)
		if errors.Is(e, repo.ErrBusinessModuleDeleteConflict) {
			writeLifecycleErrorWithData(r, w, http.StatusConflict, e.Error(), c)
			return
		}
		if e != nil {
			writeLifecycleError(r, w, moduleWriteStatus(e), e.Error())
			return
		}
		writeLifecycleSuccess(r, w, 200, map[string]any{"deleted": true})
	}
}

func CheckDeleteBusinessModuleHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p modulePath
		if httpx.ParsePath(r, &p) != nil || strings.TrimSpace(p.BusinessID) == "" || strings.TrimSpace(p.ModuleID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "businessId and moduleId are required")
			return
		}
		counts, err := logic.NewBusinessModuleLogic(lifecycleAPIContext(r), s).CheckDelete(p.BusinessID, p.ModuleID)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, repo.ErrBusinessModuleNotFound) || errors.Is(err, repo.ErrBusinessNotFound) {
				status = http.StatusNotFound
			} else if errors.Is(err, logic.ErrPermBusinessConfigList) || errors.Is(err, logic.ErrPermBusinessMaintain) || errors.Is(err, logic.ErrPermOwnerBusinessConfig) {
				status = http.StatusForbidden
			}
			writeLifecycleError(r, w, status, err.Error())
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, counts)
	}
}

func moduleWriteStatus(err error) int {
	if errors.Is(err, logic.ErrPermBusinessMaintain) || errors.Is(err, logic.ErrPermOwnerBusinessConfig) || errors.Is(err, logic.ErrPermBusinessConfigList) {
		return http.StatusForbidden
	}
	return http.StatusBadRequest
}

var _ = strings.TrimSpace
