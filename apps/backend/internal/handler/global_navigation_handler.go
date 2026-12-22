package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type navigationFavoritePath struct {
	ID string `path:"id"`
}

func GlobalSearchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		targetType := strings.TrimSpace(r.URL.Query().Get("targetType"))
		if query == "" && targetType == "" {
			writeLifecycleSuccess(r, w, http.StatusOK, types.GlobalSearchResponse{List: []types.GlobalSearchResult{}})
			return
		}
		resp, err := logic.NewGlobalNavigationLogic(lifecycleAPIContext(r), svcCtx).SearchWithRequest(types.GlobalSearchRequest{
			Query:          query,
			CurrentSpaceID: strings.TrimSpace(r.URL.Query().Get("currentSpaceId")),
			TargetType:     targetType,
			Filter: types.GlobalSearchFilter{
				Statuses:   splitNavigationCSV(r.URL.Query()["status"]),
				Priorities: splitNavigationCSV(r.URL.Query()["priority"]),
				PersonID:   strings.TrimSpace(r.URL.Query().Get("personId")),
			},
		})
		if err != nil {
			if errors.Is(err, logic.ErrGlobalSearchSpaceRequired) {
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
				return
			}
			if errors.Is(err, logic.ErrGlobalSearchSpaceUnavailable) {
				writeLifecycleCause(r, w, http.StatusForbidden, err)
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func splitNavigationCSV(values []string) []string {
	result := make([]string, 0)
	seen := make(map[string]bool)
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" || seen[strings.ToLower(part)] {
				continue
			}
			seen[strings.ToLower(part)] = true
			result = append(result, part)
		}
	}
	return result
}

func GetNavigationCapabilitiesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewGlobalNavigationLogic(lifecycleAPIContext(r), svcCtx).Capabilities(strings.TrimSpace(r.URL.Query().Get("spaceId")))
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListNavigationFavoritesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewGlobalNavigationLogic(lifecycleAPIContext(r), svcCtx).ListFavorites()
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PutNavigationFavoriteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.PutNavigationFavoriteRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		resp, err := logic.NewGlobalNavigationLogic(lifecycleAPIContext(r), svcCtx).PutFavorite(&req)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteNavigationFavoriteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path navigationFavoritePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if err := logic.NewGlobalNavigationLogic(lifecycleAPIContext(r), svcCtx).DeleteFavorite(path.ID); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"status": "deleted"})
	}
}

func TouchNavigationFavoriteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path navigationFavoritePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if err := logic.NewGlobalNavigationLogic(lifecycleAPIContext(r), svcCtx).TouchFavorite(path.ID); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"status": "touched"})
	}
}
