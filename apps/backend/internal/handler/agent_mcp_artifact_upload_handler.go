package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type agentArtifactUploadWorkItemPath struct {
	WorkItemSegment string `path:"workItemId"`
}

type agentArtifactUploadPath struct {
	// go-zero 把 ":" 之后的整段当参数名，所以 /artifact-uploads/:uploadId:complete
	// 这条路由的参数真名是 "uploadId:complete"，不是 "uploadId"。
	// 与既有的 /nodes/:nodeId:complete（path:"nodeId:complete"）同一形状。
	UploadSegment string `path:"uploadId:complete"`
}

// PrepareAgentArtifactUploadHandler POST /api/agent/work-items/:workItemId/artifact-uploads:prepare
//
// 请求体只有文件元数据。prepare 属于 write scope 但不产生用户可见 Artifact，
// 因此不走确认卡、不写业务动作审计，也就不使用 mcp_context 写封装。
func PrepareAgentArtifactUploadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathValues agentArtifactUploadWorkItemPath
		if err := httpx.ParsePath(r, &pathValues); err != nil || strings.TrimSpace(pathValues.WorkItemSegment) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "work item id is required")
			return
		}
		workItemID := strings.TrimSpace(pathValues.WorkItemSegment)
		var req types.AgentArtifactUploadPrepareRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).PrepareArtifactUpload(workItemID, req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// CompleteAgentArtifactUploadHandler POST /api/agent/artifact-uploads/:uploadId:complete
//
// 路径尾缀 :complete 与 /nodes/:nodeId:complete 同一形状：go-zero 把整段当成参数，
// 由 handler 自己把动作后缀切掉。
func CompleteAgentArtifactUploadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathValues agentArtifactUploadPath
		if err := httpx.ParsePath(r, &pathValues); err != nil ||
			!strings.HasSuffix(strings.TrimSpace(pathValues.UploadSegment), ":complete") {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "upload id is required")
			return
		}
		uploadID := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(pathValues.UploadSegment), ":complete"))
		if uploadID == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "upload id is required")
			return
		}
		var req types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).CompleteArtifactUpload(uploadID, &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, result)
	}
}

type agentArtifactOwnerUploadPath struct {
	OwnerID       string `path:"ownerId"`
	UploadSegment string `path:"uploadId:complete"`
}

func PrepareAgentArtifactTargetUploadHandler(service *svc.ServiceContext, kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var owner struct {
			OwnerID string `path:"ownerId"`
		}
		if err := httpx.ParsePath(r, &owner); err != nil || owner.OwnerID == "" {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		var request types.AgentArtifactUploadPrepareRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), service).PrepareArtifactTargetUpload(types.AgentArtifactTarget{Type: kind, ID: owner.OwnerID}, request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func ReceiveAgentBugAttachmentHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		signature := r.Header.Get(logic.AgentBugAttachmentUploadHeader)
		r.Header.Del(logic.AgentBugAttachmentUploadHeader)
		w.Header().Set("Cache-Control", "no-store")
		var path struct {
			UploadID string `path:"uploadId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil {
			writeAgentMCPError(w, r, logic.ErrAgentArtifactNotFound)
			return
		}
		err := logic.NewAgentMCPLogic(r.Context(), service).ReceiveAgentBugAttachment(
			path.UploadID, signature, r.Header.Get("Content-Type"), r.ContentLength, r.Body,
		)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func CompleteAgentArtifactTargetUploadHandler(service *svc.ServiceContext, kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentArtifactOwnerUploadPath
		if err := httpx.ParsePath(r, &path); err != nil || path.OwnerID == "" {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		upload := strings.TrimSuffix(path.UploadSegment, ":complete")
		if upload == "" {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		var request types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), service).CompleteArtifactUpload(upload, &request, types.AgentArtifactTarget{Type: kind, ID: path.OwnerID})
		if err != nil {
			writeAgentMCPWriteError(w, r, service, request.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, result)
	}
}

type agentArtifactSavePath struct {
	OwnerID    string `path:"ownerId"`
	ArtifactID string `path:"artifactId,optional"`
}

func SaveAgentArtifactHandler(service *svc.ServiceContext, kind, operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p agentArtifactSavePath
		if err := httpx.ParsePath(r, &p); err != nil || p.OwnerID == "" {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		var request types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), service).WriteArtifactSave(types.AgentArtifactTarget{Type: kind, ID: p.OwnerID}, p.ArtifactID, operation, &request)
		if err != nil {
			writeAgentMCPWriteError(w, r, service, request.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

type agentNativeDocumentPath struct {
	OwnerID    string `path:"ownerId"`
	DocumentID string `path:"documentId"`
}

func GetNativeAgentDocumentHandler(service *svc.ServiceContext, kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p agentNativeDocumentPath
		if err := httpx.ParsePath(r, &p); err != nil || p.OwnerID == "" || p.DocumentID == "" {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), service).GetNativeAgentDocument(types.AgentArtifactTarget{Type: kind, ID: p.OwnerID}, p.DocumentID, r.URL.Query().Get("content_mode"))
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
