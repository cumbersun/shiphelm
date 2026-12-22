package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
	"io"
	"net/http"
	"strings"
)

type vibeShareAttachmentPath struct {
	ID string `path:"id"`
}

type vibeShareResolveRequest struct {
	SpaceID string `json:"spaceId"`
	URL     string `json:"url"`
}

func ResolveVibeShareMaterialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req vibeShareResolveRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil || strings.TrimSpace(req.URL) == "" {
			writeLifecycleError(r, w, 400, "invalid request body")
			return
		}
		// Resolution is tied to the caller-authorized space by the logic layer; no remote URL is fetched here.
		var topicID = strings.TrimSpace(r.URL.Query().Get("topicId"))
		if topicID == "" {
			topicID = req.SpaceID
		}
		out, err := logic.NewVibeShareLogic(r.Context(), svcCtx).ResolveMaterial(topicID, req.URL)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, out)
	}
}

func UploadVibeShareAttachmentPreUploadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(50<<20 + 1); err != nil {
			writeLifecycleError(r, w, 400, "invalid multipart form")
			return
		}
		spaceID := strings.TrimSpace(r.FormValue("spaceId"))
		draftKey := strings.TrimSpace(r.FormValue("draftKey"))
		f, h, err := r.FormFile("file")
		if err != nil {
			writeLifecycleError(r, w, 400, "file is required")
			return
		}
		defer f.Close()
		body, err := io.ReadAll(io.LimitReader(f, 50<<20+1))
		if err != nil {
			writeLifecycleError(r, w, 400, "invalid file")
			return
		}
		out, err := logic.NewVibeShareLogic(r.Context(), svcCtx).UploadAttachmentPreUpload(spaceID, draftKey, h.Filename, h.Header.Get("Content-Type"), body)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, out)
	}
}

func UploadVibeShareAttachmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeShareAttachmentPath
		if httpx.ParsePath(r, &p) != nil || strings.TrimSpace(p.ID) == "" {
			writeLifecycleError(r, w, 400, "topic id is required")
			return
		}
		if err := r.ParseMultipartForm(50<<20 + 1); err != nil {
			writeLifecycleError(r, w, 400, "invalid multipart form")
			return
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			writeLifecycleError(r, w, 400, "file is required")
			return
		}
		defer f.Close()
		body, err := io.ReadAll(io.LimitReader(f, 50<<20+1))
		if err != nil {
			writeLifecycleError(r, w, 400, "invalid file")
			return
		}
		id := r.FormValue("attachmentId")
		out, err := logic.NewVibeShareLogic(r.Context(), svcCtx).UploadAttachment(p.ID, id, h.Filename, h.Header.Get("Content-Type"), body)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, out)
	}
}

func DeleteVibeShareAttachmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeShareAttachmentPath
		if httpx.ParsePath(r, &p) != nil {
			writeLifecycleError(r, w, 400, "attachment id is required")
			return
		}
		if draftKey := strings.TrimSpace(r.URL.Query().Get("draftKey")); draftKey != "" {
			spaceID := strings.TrimSpace(r.URL.Query().Get("spaceId"))
			if spaceID == "" {
				writeLifecycleError(r, w, 400, "spaceId is required")
				return
			}
			if err := logic.NewVibeShareLogic(r.Context(), svcCtx).DeleteAttachmentPreUpload(spaceID, draftKey, p.ID); err != nil {
				vibeShareError(r, w, err)
				return
			}
			writeLifecycleSuccess(r, w, 204, nil)
			return
		}
		topicID := r.URL.Query().Get("topicId")
		if err := logic.NewVibeShareLogic(r.Context(), svcCtx).DeleteAttachment(topicID, p.ID); err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 204, nil)
	}
}

func GetVibeShareAttachmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeShareAttachmentPath
		if httpx.ParsePath(r, &p) != nil {
			writeLifecycleError(r, w, 400, "attachment id is required")
			return
		}
		out, err := logic.NewVibeShareLogic(r.Context(), svcCtx).GetAttachment(p.ID)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, out)
	}
}

func DownloadVibeShareAttachmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeShareAttachmentPath
		if httpx.ParsePath(r, &p) != nil {
			writeLifecycleError(r, w, 400, "attachment id is required")
			return
		}
		url, err := logic.NewVibeShareLogic(r.Context(), svcCtx).DownloadAttachment(p.ID)
		if err != nil {
			vibeShareError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, map[string]string{"url": url})
	}
}
