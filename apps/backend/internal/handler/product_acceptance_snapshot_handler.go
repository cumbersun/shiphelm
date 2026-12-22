package handler

import (
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/tool"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
	"strings"
)

type acceptanceSnapshotPath struct {
	RequirementID string `path:"id"`
	SnapshotID    string `path:"snapshotId,optional"`
	AttachmentID  string `path:"attachmentId,optional"`
}

func parseAcceptanceSnapshotPath(r *http.Request, w http.ResponseWriter, level int) (acceptanceSnapshotPath, bool) {
	var p acceptanceSnapshotPath
	if err := httpx.ParsePath(r, &p); err != nil || !isNonNilUUID(p.RequirementID) || (level > 0 && !isNonNilUUID(p.SnapshotID)) || (level > 1 && !isNonNilUUID(p.AttachmentID)) {
		writeLifecycleError(r, w, http.StatusBadRequest, "invalid acceptance snapshot identity")
		return p, false
	}
	p.RequirementID = uuid.MustParse(strings.TrimSpace(p.RequirementID)).String()
	if level > 0 {
		p.SnapshotID = uuid.MustParse(strings.TrimSpace(p.SnapshotID)).String()
	}
	if level > 1 {
		p.AttachmentID = uuid.MustParse(strings.TrimSpace(p.AttachmentID)).String()
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Vary", "Cookie, Authorization")
	return p, true
}
func GetAcceptanceReviewContextHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := parseAcceptanceSnapshotPath(r, w, 0)
		if !ok {
			return
		}
		data, err := logic.NewMissionService(r.Context(), s).AcceptanceReviewContext(p.RequirementID)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
func ListAcceptanceSnapshotsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := parseAcceptanceSnapshotPath(r, w, 0)
		if !ok {
			return
		}
		data, err := logic.NewMissionService(r.Context(), s).AcceptanceSnapshots(p.RequirementID)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"snapshots": data})
	}
}
func GetAcceptanceSnapshotHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := parseAcceptanceSnapshotPath(r, w, 1)
		if !ok {
			return
		}
		data, err := logic.NewMissionService(r.Context(), s).AcceptanceSnapshot(p.RequirementID, p.SnapshotID)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
func GetAcceptanceSnapshotAttachmentHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := parseAcceptanceSnapshotPath(r, w, 2)
		if !ok {
			return
		}
		data, err := logic.NewMissionService(r.Context(), s).AcceptanceSnapshotAttachment(p.RequirementID, p.SnapshotID, p.AttachmentID)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		mimeType := strings.ToLower(strings.TrimSpace(strings.Split(data.MimeType, ";")[0]))
		disposition := "attachment"
		switch mimeType {
		case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "video/mp4", "video/webm", "audio/mpeg", "audio/ogg":
			disposition = "inline"
		default:
			mimeType = "application/octet-stream"
		}
		w.Header().Set("Content-Type", mimeType)
		w.Header().Set("Content-Disposition", tool.BuildAttachmentContentDisposition(data.FileName, disposition))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data.Body)
	}
}
