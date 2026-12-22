package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
)

type projectCollaborationPath struct {
	ID         string `path:"id"`
	BusinessID string `path:"businessId,optional"`
	RoleKey    string `path:"roleKey,optional"`
}

func ProjectCollaborationHandler(svcCtx *svc.ServiceContext, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectCollaborationPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid path")
			return
		}
		l := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx)
		var data any
		var err error
		var body struct {
			Users []string `json:"users"`
		}
		if action == "role" {
			if decodeJSONBody(r, &body) != nil || body.Users == nil {
				writeLifecycleError(r, w, http.StatusBadRequest, "users is required")
				return
			}
		}
		switch action {
		case "list":
			data, err = l.ListProjectCollaboration(path.ID)
		case "candidates":
			data, err = l.ProjectCollaborationCandidates(path.ID, path.BusinessID)
		case "add":
			err = l.AddProjectCollaborationBusiness(path.ID, path.BusinessID)
		case "delete":
			err = l.DeleteProjectCollaborationBusiness(path.ID, path.BusinessID)
		case "role":
			err = l.ChangeProjectCollaborationRole(path.ID, path.BusinessID, path.RoleKey, body.Users, false)
		case "delete-role":
			err = l.ChangeProjectCollaborationRole(path.ID, path.BusinessID, path.RoleKey, nil, true)
		}
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, logic.ErrPermSpaceRead), errors.Is(err, logic.ErrPermProjectMember):
				status = http.StatusForbidden
			case errors.Is(err, repo.ErrCollaborationBusinessNotFound), err.Error() == "project not found":
				status = http.StatusNotFound
			case err.Error() == "database not configured", err.Error() == "resource pool not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
