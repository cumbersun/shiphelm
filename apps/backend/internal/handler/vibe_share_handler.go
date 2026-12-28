package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

type vibeShareTopicPath struct {
	ID string `path:"id"`
}
type vibeShareSubmitRequest struct {
	Version *int64 `json:"version"`
}

func vibeShareError(r *http.Request, w http.ResponseWriter, err error) {
	status := logic.VibeShareHTTPStatus(err)
	if status < 400 {
		status = http.StatusInternalServerError
	}
	messages := map[int]string{401: "authentication is required", 403: "forbidden", 404: "topic not found", 409: "topic was modified; refresh and retry", 400: "invalid topic request", 503: "vibe share service unavailable", 500: "internal server error"}
	message := messages[status]
	if message == "" {
		status = 500
		message = messages[500]
	}
	writeLifecycleError(r, w, status, message)
}

func ListVibeShareTopicsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		resp, err := logic.NewVibeShareLogic(r.Context(), svcCtx).ListTopics(types.VibeShareTopicQuery{SpaceID: strings.TrimSpace(q.Get("spaceId")), Keyword: q.Get("keyword"), FunctionKey: q.Get("functionKey"), ShareCategory: q.Get("shareCategory"), IncludeHidden: q.Get("includeHidden") == "true"})
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, resp)
	}
}
func GetVibeShareStatisticsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		resp, err := logic.NewVibeShareLogic(r.Context(), svcCtx).Statistics(types.VibeShareStatisticsQuery{SpaceID: strings.TrimSpace(q.Get("spaceId")), FunctionKey: q.Get("functionKey")})
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, resp)
	}
}
func ListVibeShareDraftsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		spaceID := strings.TrimSpace(r.URL.Query().Get("spaceId"))
		if spaceID == "" {
			writeLifecycleError(r, w, 400, "spaceId is required")
			return
		}
		resp, err := logic.NewVibeShareLogic(r.Context(), svcCtx).ListDrafts(spaceID)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, resp)
	}
}
func CreateVibeShareTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return vibeShareWriteHandler(svcCtx)
}
func PatchVibeShareTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeShareTopicPath
		if httpx.ParsePath(r, &p) != nil || strings.TrimSpace(p.ID) == "" {
			writeLifecycleError(r, w, 400, "id is required")
			return
		}
		var req types.VibeShareTopicPatchRequest
		if decodeJSONBody(r, &req) != nil {
			writeLifecycleError(r, w, 400, "invalid request body")
			return
		}
		resp, err := logic.NewVibeShareLogic(r.Context(), svcCtx).PatchTopic(p.ID, &req)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
func vibeShareWriteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.VibeShareTopicWriteRequest
		if decodeJSONBody(r, &req) != nil {
			writeLifecycleError(r, w, 400, "invalid request body")
			return
		}
		resp, err := logic.NewVibeShareLogic(r.Context(), svcCtx).SaveTopic("", &req)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 201, resp)
	}
}
func GetVibeShareTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeShareTopicPath
		if httpx.ParsePath(r, &p) != nil || strings.TrimSpace(p.ID) == "" {
			writeLifecycleError(r, w, 400, "id is required")
			return
		}
		resp, err := logic.NewVibeShareLogic(r.Context(), svcCtx).GetTopic(strings.TrimSpace(p.ID))
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, resp)
	}
}
func SubmitVibeShareTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeShareTopicPath
		if httpx.ParsePath(r, &p) != nil || strings.TrimSpace(p.ID) == "" {
			writeLifecycleError(r, w, 400, "id is required")
			return
		}
		var req vibeShareSubmitRequest
		if decodeJSONBody(r, &req) != nil || req.Version == nil || *req.Version < 1 {
			writeLifecycleError(r, w, 400, "version is required")
			return
		}
		resp, err := logic.NewVibeShareLogic(r.Context(), svcCtx).SubmitTopic(strings.TrimSpace(p.ID), *req.Version)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, resp)
	}
}

func ImportVibeShareTopicsFileHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(0); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart request")
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "file is required")
			return
		}
		defer file.Close()

		var payload struct {
			Topics       []types.VibeShareLegacyTopic                `json:"topics"`
			PeriodAssets map[string]types.VibeShareLegacyPeriodAsset `json:"periodAssets"`
		}
		decoder := json.NewDecoder(file)
		if err := decoder.Decode(&payload); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid JSON file")
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid JSON file")
			return
		}

		spaceID := strings.TrimSpace(r.FormValue("spaceId"))
		if spaceID == "" {
			spaceID = "*"
		}
		source := strings.TrimSpace(r.FormValue("source"))
		if source == "" {
			source = "vibecoding-json"
		}
		mode := strings.TrimSpace(r.FormValue("mode"))
		if mode == "" {
			mode = "upsert"
		}
		resp, err := logic.NewVibeShareLogic(r.Context(), svcCtx).ImportTopics(&types.VibeShareImportRequest{
			SpaceID:      spaceID,
			Source:       source,
			Mode:         mode,
			Items:        payload.Topics,
			PeriodAssets: payload.PeriodAssets,
		})
		if err != nil {
			if errors.Is(err, logic.ErrVibeShareForbidden) {
				writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
				return
			}
			var importErr *logic.VibeShareImportError
			if errors.As(err, &importErr) {
				writeLifecycleError(r, w, importErr.Status, importErr.Message)
				return
			}
			writeLifecycleError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListVibeShareSessionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := logic.NewVibeShareLogic(r.Context(), svcCtx).ListSessions(r.URL.Query().Get("spaceId"))
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, out)
	}
}
func GetVibeShareCopywritingHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeShareTopicPath
		if httpx.ParsePath(r, &p) != nil || strings.TrimSpace(p.ID) == "" {
			writeLifecycleError(r, w, 400, "id is required")
			return
		}
		req := types.VibeShareCopywritingRequest{CopyType: r.URL.Query().Get("copyType")}
		out, err := logic.NewVibeShareLogic(r.Context(), svcCtx).GetCopywriting(p.ID, &req)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, out)
	}
}

func PatchVibeShareCopywritingHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeShareTopicPath
		if httpx.ParsePath(r, &p) != nil || strings.TrimSpace(p.ID) == "" {
			writeLifecycleError(r, w, 400, "id is required")
			return
		}
		var req types.VibeShareCopywritingRequest
		if decodeJSONBody(r, &req) != nil {
			writeLifecycleError(r, w, 400, "invalid request body")
			return
		}
		if req.EditedText == nil {
			writeLifecycleError(r, w, 400, "editedText is required")
			return
		}
		out, err := logic.NewVibeShareLogic(r.Context(), svcCtx).GetCopywriting(p.ID, &req)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, out)
	}
}
