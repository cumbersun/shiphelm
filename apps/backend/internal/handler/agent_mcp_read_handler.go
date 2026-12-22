package handler

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// agentRequirementContextGetter 参数依次是：需求引用、节点引用（可空）、
// 需求级分段、节点级分段。
type agentRequirementContextGetter func(context.Context, string, string, []string, []string) (*types.AgentRequirementContextResponse, error)
type agentRequirementSearcher func(context.Context, *types.AgentRequirementListRequest) (*types.AgentRequirementListResponse, error)
type agentProjectSearcher func(context.Context, *types.AgentProjectListRequest) (*types.AgentProjectListResponse, error)
type agentTemplateLister func(context.Context, *types.AgentTemplateListRequest) (*types.AgentTemplateListResponse, error)
type agentSpaceLister func(context.Context, *types.AgentSpaceListRequest) (*types.AgentSpaceListResponse, error)
type agentBusinessLister func(context.Context, *types.AgentBusinessListRequest) (*types.AgentBusinessListResponse, error)
type agentEntityResolver func(context.Context, *types.AgentEntityResolveRequest) (*types.AgentEntityResolveResponse, error)
type agentUserSearcher func(context.Context, *types.AgentUserSearchRequest) (*types.AgentUserSearchResponse, error)
type agentWorkItemSearcher func(context.Context, *types.AgentWorkItemSearchRequest) (*types.AgentWorkItemSearchResponse, error)
type agentRequirementNodeSearcher func(context.Context, *types.AgentRequirementNodeSearchRequest) (*types.AgentRequirementNodeSearchResponse, error)
type agentAuditLogsSearcher func(context.Context, *types.AgentAuditSearchRequest) (*types.AgentAuditSearchResponse, error)
type agentBugSearcher func(context.Context, *types.AgentBugSearchRequest) (*types.AgentBugSearchResponse, error)
type agentBugRemindCandidateLister func(context.Context, *types.AgentBugRemindCandidateRequest) (*types.AgentBugRemindCandidateResponse, error)
type agentEnumLister func(context.Context, *types.AgentEnumListRequest) (*types.AgentEnumListResponse, error)
type agentArtifactGetter func(context.Context, string, string) (*types.AgentArtifactGetResponse, error)

type agentArtifactPath struct {
	ArtifactID string `path:"artifactId"`
}

func GetAgentArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return getAgentArtifactHandler(svcCtx, func(ctx context.Context, artifactID, contentMode string) (*types.AgentArtifactGetResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).GetArtifact(artifactID, contentMode)
	})
}

func getAgentArtifactHandler(_ *svc.ServiceContext, getter agentArtifactGetter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentArtifactPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ArtifactID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "artifactId is required")
			return
		}
		result, err := getter(
			r.Context(),
			strings.TrimSpace(path.ArtifactID),
			r.URL.Query().Get("content_mode"),
		)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// ListAgentEnumsHandler POST /api/agent/enums:search，泛化自旧版 bug-enums:search（entity_type 参数化）。
func ListAgentEnumsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return listAgentEnumsHandler(func(ctx context.Context, request *types.AgentEnumListRequest) (*types.AgentEnumListResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).ListEnums(request)
	})
}

func listAgentEnumsHandler(lister agentEnumLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentEnumListRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := lister(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// GetAgentBugBatchHandler GET /api/agent/bugs/batches/:id，按批次号召回整批 Bug（T21 方案 A）：
// 快照（审计里查）+ 当前实时状态合并返回。
func GetAgentBugBatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentBugPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetBugBatch(&types.AgentBugBatchGetRequest{ImportBatchID: strings.TrimSpace(path.ID)})
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// GetAgentRequirementBatchHandler GET /api/agent/requirements/batches/:id，按批次号召回整批需求
// （T28，与 Bug 侧 T21 对称）：快照（审计里查）+ 当前状态合并返回。批次号支持完整 UUID 或 ≥8 位前缀。
func GetAgentRequirementBatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetRequirementBatch(&types.AgentRequirementBatchGetRequest{ImportBatchID: strings.TrimSpace(path.ID)})
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func SearchAgentBugsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentBugSearchRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).SearchBugsWithPeople(&request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// GetAgentBugHandler GET /api/agent/bugs/:id，按稳定 ID 或 BUG-XXXX 编号直读单条 Bug 的完整内容。
// 补的是 codrive.bug.search 只有标题/状态、读不到描述正文这个缺口（对标 Linear get_issue）。
func GetAgentBugHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentBugPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetBugDetail(strings.TrimSpace(path.ID))
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// ListAgentActivityHandler POST /api/agent/activity:list，读动态区。
// 不带 parent_item_id 返回对象时间线（含系统事件贴），带了返回该条目下的回复列表。
func ListAgentActivityHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentActivityListRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).ListActivity(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// GetAgentActivityAttachmentURLHandler GET /api/agent/activity/attachments/:attachmentId/download-url
func GetAgentActivityAttachmentURLHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentActivityAttachmentPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.AttachmentID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "attachmentId is required")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetActivityAttachmentURL(strings.TrimSpace(path.AttachmentID))
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

type agentActivityAttachmentPath struct {
	AttachmentID string `path:"attachmentId"`
}

// ListAgentIterationsHandler POST /api/agent/iterations:search，读迭代清单。
// 需求与 Bug 上都带 iteration_id，没有这个工具时 Agent 只能把它当无意义字符串。
func ListAgentIterationsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentIterationListRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).ListIterations(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// ListAgentRequirementArtifactsHandler POST /api/agent/requirement-artifacts:search，
// 读需求下的产物清单（只给元信息，正文走 artifact.get / context.read）。
func ListAgentRequirementArtifactsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentRequirementArtifactsRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).ListRequirementArtifacts(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// ListAgentLarkDocumentBlocksHandler POST /api/agent/lark-document-blocks:search，
// 分页读取飞书新版文档全部块（Open API docx document list blocks）。
func ListAgentLarkDocumentBlocksHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentLarkDocumentBlocksRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).ListLarkDocumentBlocks(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// ListAgentLarkSpreadsheetSheetsHandler POST /api/agent/lark-spreadsheet-sheets:search，
// 获取飞书电子表格下全部工作表（Open API sheets v3 spreadsheet sheet query）。
func ListAgentLarkSpreadsheetSheetsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentLarkSpreadsheetSheetsRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).ListLarkSpreadsheetSheets(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// ReadAgentLarkSpreadsheetValuesHandler POST /api/agent/lark-spreadsheet-values:search，
// 读取飞书电子表格单个范围（Open API sheets v2 values）。
func ReadAgentLarkSpreadsheetValuesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentLarkSpreadsheetValuesRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).ReadLarkSpreadsheetValues(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// SearchAgentLarkBitableRecordsHandler POST /api/agent/lark-bitable-records:search，
// 查询飞书多维表格记录（Open API bitable v1 records search）。
func SearchAgentLarkBitableRecordsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentLarkBitableRecordsRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).SearchLarkBitableRecords(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// GetAgentLarkWikiNodeHandler POST /api/agent/lark-wiki-nodes:get，
// 获取飞书知识库节点信息（Open API wiki v2 spaces get_node）。
func GetAgentLarkWikiNodeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentLarkWikiNodeRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetLarkWikiNode(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// SearchAgentCommentsHandler POST /api/agent/comments:search，覆盖 bug/requirement/project 三类实体的顶层评论查询。
func SearchAgentCommentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentCommentSearchRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).SearchComments(&request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func ListAgentBugRemindCandidatesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return listAgentBugRemindCandidatesHandler(func(ctx context.Context, request *types.AgentBugRemindCandidateRequest) (*types.AgentBugRemindCandidateResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).ListBugRemindCandidates(request)
	})
}

func listAgentBugRemindCandidatesHandler(lister agentBugRemindCandidateLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentBugRemindCandidateRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := lister(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func GetAgentRequirementContextHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return getAgentRequirementContextHandler(svcCtx, func(ctx context.Context, requirementID, node string, sections, nodeSections []string) (*types.AgentRequirementContextResponse, error) {
		agent := logic.NewAgentMCPLogic(ctx, svcCtx)
		// 不传 node 时走的还是原来那条代码路径，返回体逐字节不变（REQ-3774 G-1）。
		if strings.TrimSpace(node) == "" {
			return agent.GetRequirementContext(requirementID, sections)
		}
		return agent.GetRequirementNodeContext(requirementID, node, sections, nodeSections)
	})
}

func getAgentRequirementContextHandler(_ *svc.ServiceContext, getter agentRequirementContextGetter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		node := strings.TrimSpace(r.URL.Query().Get("node"))
		raw := r.URL.Query().Get("include_sections")
		if !validAgentRequirementContextSections(raw) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "include_sections contains an unsupported section")
			return
		}
		// 节点分段只有配着 node 才有意义；单独点名却不给 node，是明确的入参错误，
		// 不能默默忽略——默默忽略会让调用方以为自己拿到了节点明细。
		sections, nodeSections := splitAgentRequirementContextSectionsByScope(raw)
		if len(nodeSections) > 0 && node == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED",
				"include_sections contains node sections but node is missing")
			return
		}
		result, err := getter(r.Context(), strings.TrimSpace(path.ID), node, sections, nodeSections)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func SearchAgentRequirementsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return searchAgentRequirementsHandler(svcCtx, func(ctx context.Context, request *types.AgentRequirementListRequest) (*types.AgentRequirementListResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).SearchRequirements(request)
	})
}

func searchAgentRequirementsHandler(_ *svc.ServiceContext, searcher agentRequirementSearcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentRequirementListRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := searcher(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func SearchAgentProjectsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return searchAgentProjectsHandler(svcCtx, func(ctx context.Context, request *types.AgentProjectListRequest) (*types.AgentProjectListResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).SearchProjects(request)
	})
}

func searchAgentProjectsHandler(_ *svc.ServiceContext, searcher agentProjectSearcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentProjectListRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := searcher(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func ListAgentTemplatesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return listAgentTemplatesHandler(func(ctx context.Context, request *types.AgentTemplateListRequest) (*types.AgentTemplateListResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).ListTemplates(request)
	})
}

func listAgentTemplatesHandler(lister agentTemplateLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentTemplateListRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := lister(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func ListAgentSpacesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return listAgentSpacesHandler(func(ctx context.Context, request *types.AgentSpaceListRequest) (*types.AgentSpaceListResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).ListSpaces(request)
	})
}

func listAgentSpacesHandler(lister agentSpaceLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentSpaceListRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := lister(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func ListAgentBusinessesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return listAgentBusinessesHandler(func(ctx context.Context, request *types.AgentBusinessListRequest) (*types.AgentBusinessListResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).ListBusinesses(request)
	})
}

func listAgentBusinessesHandler(lister agentBusinessLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentBusinessListRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := lister(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func ResolveAgentEntitiesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return resolveAgentEntitiesHandler(svcCtx, func(ctx context.Context, request *types.AgentEntityResolveRequest) (*types.AgentEntityResolveResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).ResolveEntities(request)
	})
}

func resolveAgentEntitiesHandler(_ *svc.ServiceContext, resolver agentEntityResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentEntityResolveRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := resolver(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func SearchAgentUsersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return searchAgentUsersHandler(svcCtx, func(ctx context.Context, request *types.AgentUserSearchRequest) (*types.AgentUserSearchResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).SearchUsers(request)
	})
}

func searchAgentUsersHandler(_ *svc.ServiceContext, searcher agentUserSearcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentUserSearchRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := searcher(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func SearchAgentWorkItemsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return searchAgentWorkItemsHandler(svcCtx, func(ctx context.Context, request *types.AgentWorkItemSearchRequest) (*types.AgentWorkItemSearchResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).SearchWorkItems(request)
	})
}

func SearchAgentRequirementNodesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return searchAgentRequirementNodesHandler(func(ctx context.Context, request *types.AgentRequirementNodeSearchRequest) (*types.AgentRequirementNodeSearchResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).SearchRequirementNodes(request)
	})
}

func searchAgentRequirementNodesHandler(searcher agentRequirementNodeSearcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentRequirementNodeSearchRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := searcher(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func searchAgentWorkItemsHandler(_ *svc.ServiceContext, searcher agentWorkItemSearcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentWorkItemSearchRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := searcher(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func SearchAgentAuditLogsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return searchAgentAuditLogsHandler(svcCtx, func(ctx context.Context, request *types.AgentAuditSearchRequest) (*types.AgentAuditSearchResponse, error) {
		return logic.NewAgentMCPLogic(ctx, svcCtx).SearchAuditLogs(request)
	})
}

func searchAgentAuditLogsHandler(_ *svc.ServiceContext, searcher agentAuditLogsSearcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentAuditSearchRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := searcher(r.Context(), &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func splitAgentRequirementContextSections(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	sections := make([]string, 0, len(parts))
	for _, part := range parts {
		sections = append(sections, strings.TrimSpace(part))
	}
	return sections
}

func validAgentRequirementContextSections(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return true
	}
	allowed := map[string]struct{}{
		"members": {}, "nodes": {}, "work_items": {}, "blockers": {}, "recent_changes": {},
		// REQ-3774 G-2：需求"档案面"，要显式点名才给，不进默认段。
		"extended": {},
	}
	// REQ-3774 G-1：节点分段（node_input / node_documents / node_tasks / node_progress）
	// 同样合法，但只有配着 node 参数才有意义，由调用处另行校验。
	for _, section := range strings.Split(raw, ",") {
		if logic.IsAgentRequirementNodeSection(section) {
			allowed[strings.TrimSpace(section)] = struct{}{}
		}
	}
	for _, section := range strings.Split(raw, ",") {
		if _, ok := allowed[strings.TrimSpace(section)]; !ok {
			return false
		}
	}
	return true
}

type agentWorkItemPath struct {
	ID string `path:"id"`
}

// GetAgentWorkItemHandler GET /api/agent/work-items/:id，直读单条工作项的完整内容。
// 补的是 codrive.work_item.search 只有标题与状态类字段、读不到描述正文 / 就绪状态 /
// 被谁挡住 / 终稿产物 / 审查信息这个缺口（REQ-3774 G-1）。
// GetAgentLarkChatHandler GET /api/agent/lark-chats，读「这个需求/项目绑了哪个协作群」。
// 没绑不是错误，返回 bound=false——404 会让调用方分不清"没绑"和"没权限/不存在"。
func GetAgentLarkChatHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		objectType := strings.TrimSpace(r.URL.Query().Get("object_type"))
		objectID := strings.TrimSpace(r.URL.Query().Get("object_id"))
		if objectID == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "object_id is required")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetLarkChatBinding(objectType, objectID)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// GetAgentProjectHandler GET /api/agent/projects/:id，读单个项目的完整内容。
// include_sections 与 requirement.context 同一口径：逗号分隔、不认识的一律拒绝。
func GetAgentProjectHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentProjectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		raw := r.URL.Query().Get("include_sections")
		if !logic.ValidAgentProjectDetailSections(raw) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "include_sections contains an unsupported section")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetProjectDetail(
			strings.TrimSpace(path.ID), logic.SplitAgentProjectDetailSections(raw), logic.AgentProjectSectionOptions{Limit: agentProjectSectionLimit(r), ScheduleCursor: r.URL.Query().Get("schedule_cursor"), MaterialsCursor: r.URL.Query().Get("materials_cursor")})
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

type agentProjectPath struct {
	ID string `path:"id"`
}

func GetAgentWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentWorkItemPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetWorkItemDetail(strings.TrimSpace(path.ID))
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// QueryAgentWorkbenchBoardHandler POST /api/agent/workbench/board:query，读「我的工作」看板。
// 「我的」由服务端取登录用户定，入参里没有 user_id（REQ-3774 G-1）。
func QueryAgentWorkbenchBoardHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentWorkbenchBoardRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).QueryWorkbenchBoard(&request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// ListAgentWorkbenchMentionsHandler GET /api/agent/workbench/mentions，读 @我的评论。
func ListAgentWorkbenchMentionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).ListWorkbenchMentions()
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// splitAgentRequirementContextSectionsByScope 把 include_sections 拆成需求级与节点级两拨，
// 各自交给自己的加载路径；两边的合法值互不重叠，拆分不会有歧义。
func splitAgentRequirementContextSectionsByScope(raw string) (requirementSections, nodeSections []string) {
	for _, section := range splitAgentRequirementContextSections(raw) {
		if logic.IsAgentRequirementNodeSection(section) {
			nodeSections = append(nodeSections, section)
			continue
		}
		requirementSections = append(requirementSections, section)
	}
	return requirementSections, nodeSections
}

type agentReviewPath struct {
	WorkItemID string `path:"workItemId"`
}

// GetAgentReviewHandler GET /api/agent/reviews/:workItemId，读需求审查结果。
// 服务端按工作项类型分流到信息审查或质量审查——模型只认 work_item，
// 不必先分辨自己面对的是哪个模块（REQ-3774 E）。
func GetAgentReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentReviewPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.WorkItemID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "work item id is required")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetReview(strings.TrimSpace(path.WorkItemID))
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

type agentViewRunPath struct {
	ViewSegment string `path:"id:run"`
}

// SearchAgentViewsHandler POST /api/agent/query-views:search，列出当前用户可见的保存视图。
func SearchAgentViewsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentViewSearchRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).SearchAgentViews(&request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// RunAgentViewHandler POST /api/agent/query-views/:id:run，跑一个保存视图。
//
// 筛选、排序、可见列全部来自视图定义，**本路由不接受追加过滤条件**：
// 那样得到的就不是"这个视图"了，而模型与人对账的前提正是两边看的是同一份东西。
func RunAgentViewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentViewRunPath
		if err := httpx.ParsePath(r, &path); err != nil || !strings.HasSuffix(strings.TrimSpace(path.ViewSegment), ":run") {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "view id is required")
			return
		}
		viewID := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(path.ViewSegment), ":run"))
		if viewID == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "view id is required")
			return
		}
		var request types.AgentViewRunRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).RunAgentView(viewID, &request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// SearchAgentTasksHandler POST /api/agent/tasks:search，查任务执行记录（REQ-3774 G-2）。
func SearchAgentTasksHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentTaskSearchRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).SearchAgentTasks(&request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

// QueryAgentSchedulesHandler POST /api/agent/schedules:query，统一三段排期查询（REQ-3774 G-2）。
func QueryAgentSchedulesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request types.AgentScheduleQueryRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).QueryAgentSchedules(&request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func agentProjectSectionLimit(r *http.Request) int {
	raw := r.URL.Query().Get("section_limit")
	if raw == "" {
		return 0
	}
	n, e := strconv.Atoi(raw)
	if e != nil {
		return -1
	}
	return n
}
