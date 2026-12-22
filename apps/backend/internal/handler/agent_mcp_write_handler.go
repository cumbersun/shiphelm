package handler

import (
	"context"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type agentNodeTransitionPath struct {
	RequirementID string `path:"id"`
	NodeSegment   string `path:"nodeId:complete"`
}

type remindAgentBugFunc func(context.Context, string, *types.AgentBugRemindRequest) (*types.AgentActionResponse, error)

// SaveAgentLarkChatHandler POST /api/agent/lark-chats，协作群的建/绑/换绑/解绑。
// 对象在 body 里（不是路径参数），因为一个动作可能针对需求也可能针对项目。
func SaveAgentLarkChatHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentLarkChatSaveRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).SaveLarkChat(&req)
		if err != nil {
			// 写操作走专用出口：它负责把失败也记成一次 action（确认票链路依赖这个），
			// 用读侧的 writeAgentMCPError 会让失败的写动作查不到结果。
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func RemindAgentBugHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return remindAgentBugHandler(svcCtx, func(ctx context.Context, bugID string, req *types.AgentBugRemindRequest) (*types.AgentActionResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).RemindBug(bugID, req)
	})
}

func remindAgentBugHandler(svcCtx *svc.ServiceContext, remind remindAgentBugFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		var req types.AgentBugRemindRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := remind(r.Context(), strings.TrimSpace(path.ID), &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func CreateAgentRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentRequirementCreateRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).CreateRequirement(&req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, result)
	}
}

type assignAgentNodesFunc func(context.Context, string, *types.AgentNodeAssignRequest) (*types.AgentActionResponse, error)

func AssignAgentNodesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return assignAgentNodesHandler(svcCtx, func(ctx context.Context, requirementID string, req *types.AgentNodeAssignRequest) (*types.AgentActionResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).AssignNodes(requirementID, req)
	})
}

func assignAgentNodesHandler(svcCtx *svc.ServiceContext, assign assignAgentNodesFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		var req types.AgentNodeAssignRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := assign(r.Context(), strings.TrimSpace(path.ID), &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

type createAgentWorkItemFunc func(context.Context, *types.AgentWorkItemCreateRequest) (*types.AgentActionResponse, error)

func CreateAgentWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return createAgentWorkItemHandler(svcCtx, func(ctx context.Context, req *types.AgentWorkItemCreateRequest) (*types.AgentActionResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).CreateWorkItem(req)
	})
}

func createAgentWorkItemHandler(svcCtx *svc.ServiceContext, create createAgentWorkItemFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentWorkItemCreateRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := create(r.Context(), &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, result)
	}
}

type updateAgentWorkItemFunc func(context.Context, string, *types.AgentWorkItemUpdateRequest) (*types.AgentActionResponse, error)

func UpdateAgentWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return updateAgentWorkItemHandler(svcCtx, func(ctx context.Context, id string, req *types.AgentWorkItemUpdateRequest) (*types.AgentActionResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).UpdateWorkItem(id, req)
	})
}

func updateAgentWorkItemHandler(svcCtx *svc.ServiceContext, update updateAgentWorkItemFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path workItemPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		var req types.AgentWorkItemUpdateRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := update(r.Context(), strings.TrimSpace(path.ID), &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

type deleteAgentWorkItemFunc func(context.Context, string, *types.AgentWorkItemDeleteRequest) (*types.AgentActionResponse, error)

func DeleteAgentWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return deleteAgentWorkItemHandler(svcCtx, func(ctx context.Context, id string, req *types.AgentWorkItemDeleteRequest) (*types.AgentActionResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).DeleteWorkItem(id, req)
	})
}

func deleteAgentWorkItemHandler(svcCtx *svc.ServiceContext, deleteWorkItem deleteAgentWorkItemFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path workItemPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		var req types.AgentWorkItemDeleteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := deleteWorkItem(r.Context(), strings.TrimSpace(path.ID), &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

type completeAgentNodeFunc func(context.Context, string, string, *types.AgentNodeTransitionRequest) (*types.AgentActionResponse, error)

type agentBugPath struct {
	ID string `path:"id"`
}

type agentGatePath struct {
	RequirementID string `path:"id"`
	NodeSegment   string `path:"nodeId:pass"`
}

func CreateAgentBugHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentBugCreateRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).CreateBug(&req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, result)
	}
}

// CreateAgentBugBatchHandler POST /api/agent/bugs:batch，T17 批量创建：一次调用带 N 条，
// 一张确认卡对应一次落库（数组入参，不是循环调用单条 codrive.bug.create）。
func CreateAgentBugBatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentBugBatchCreateRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).BatchCreateBugs(&req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, result)
	}
}

// CreateAgentRequirementBatchHandler POST /api/agent/requirements:batch，T22 批量创建：一次调用带
// N 条，一张确认卡对应一次落库（数组入参，不是循环调用单条 codrive.requirement.save）。
func CreateAgentRequirementBatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentRequirementBatchCreateRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).BatchCreateRequirements(&req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, result)
	}
}

// SaveAgentActivityHandler POST /api/agent/activity/items，建/改动态区条目。
// 传 arguments.id 即更新——建改合一，语义对齐 Linear save_comment。
func SaveAgentActivityHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentActivitySaveRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).SaveActivity(&req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, result)
	}
}

// UploadAgentImageHandler POST /api/agent/images:upload，把内联 base64 图片落到图床，
// 返回可直接写进富文本 <img src> 的公网地址（REQ-5209 / 2.5）。
//
// 返回 200 而不是 201：本操作不创建任何用户可见对象，只是把字节换成一个地址；
// 真正的创建发生在随后的 bug.save / requirement.save。
func UploadAgentImageHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentImageUploadRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).UploadImage(&req)
		if err != nil {
			// 与 artifact-uploads:prepare 一致：本端点没有 mcp_context，用通用错误映射。
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// SaveAgentCommentHandler POST /api/agent/comments，覆盖 bug/requirement/project 三类实体的顶层评论创建。
func SaveAgentCommentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentCommentSaveRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).SaveComment(&req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, result)
	}
}

func UpdateAgentBugHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentBugPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		var req types.AgentBugUpdateRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).UpdateBug(path.ID, &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func AdvanceAgentStageHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		var req types.AgentStageAdvanceRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).AdvanceStage(path.ID, &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func PassAgentGateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentGatePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.RequirementID) == "" || !strings.HasSuffix(strings.TrimSpace(path.NodeSegment), ":pass") {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "requirement id and node id are required")
			return
		}
		nodeID := strings.TrimSpace(strings.TrimSuffix(path.NodeSegment, ":pass"))
		var req types.AgentGatePassRequest
		if nodeID == "" || decodeAgentMCPJSON(r, &req) != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "invalid gate pass request")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).PassGate(path.RequirementID, nodeID, &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func CompleteAgentNodeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return completeAgentNodeHandler(svcCtx, func(ctx context.Context, requirementID, nodeID string, req *types.AgentNodeTransitionRequest) (*types.AgentActionResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).CompleteNode(requirementID, nodeID, req)
	})
}

func completeAgentNodeHandler(svcCtx *svc.ServiceContext, complete completeAgentNodeFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentNodeTransitionPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.RequirementID) == "" || !strings.HasSuffix(strings.TrimSpace(path.NodeSegment), ":complete") {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "requirement id and node id are required")
			return
		}
		nodeID := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(path.NodeSegment), ":complete"))
		if nodeID == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "requirement id and node id are required")
			return
		}
		var req types.AgentNodeTransitionRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := complete(r.Context(), strings.TrimSpace(path.RequirementID), nodeID, &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

type agentReviewActPath struct {
	WorkItemSegment string `path:"workItemId:act"`
}

// ActOnAgentReviewHandler POST /api/agent/reviews/:workItemId:act，处理审查问题项。
//
// 人工接口要求请求体里带 cycleId / roundId / expectedArtifactId / expectedChecksum
// 四个乐观锁字段，缺一即 400。这条路由**刻意不接受它们**：那四个值每轮都在变、
// 模型猜不出，让它抄只会抄旧的。服务端从同一次读里现算（REQ-3774 E）。
//
// 路径末段是 "<workItemId>:act"——与 nodes/:nodeId:complete 同族的既有形状，
// go-zero 的路径参数真名就是带后缀的那一整段，取值后要自己剥掉后缀。
func ActOnAgentReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentReviewActPath
		if err := httpx.ParsePath(r, &path); err != nil || !strings.HasSuffix(strings.TrimSpace(path.WorkItemSegment), ":act") {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "work item id is required")
			return
		}
		workItemID := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(path.WorkItemSegment), ":act"))
		if workItemID == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "work item id is required")
			return
		}
		var req types.AgentReviewActWriteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).ActOnReviewWrite(workItemID, &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
