package handler

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/middleware/permission"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"golang.org/x/net/html"
	"net/http"
	"strconv"
	"strings"
)

type taskMaterialsLoader func(*http.Request, string, string, string) ([]localconversation.Material, error)

// Scope and permission come from the persisted task, never from a client supplied document body or URL.
func platformTaskMaterials(svcCtx *svc.ServiceContext) taskMaterialsLoader {
	return func(r *http.Request, user, taskID, selectedID string) ([]localconversation.Material, error) {
		if svcCtx.WorkItemsModel == nil {
			return nil, localconversation.ErrMaterialUnavailable
		}
		task, err := svcCtx.WorkItemsModel.FindOne(r.Context(), taskID)
		if err != nil || task.DeletedAt.Valid {
			return nil, localconversation.ErrMaterialUnavailable
		}
		// Execution endpoints and background dispatch do not run the route permission
		// middleware. Rebuild the same role/business scope from the authenticated owner.
		vc := &permission.ValidatorContext{Data: map[string]interface{}{}}
		for _, validator := range []permission.PermissionValidator{permission.NewIdentityValidator(svcCtx), permission.NewRoleValidator(svcCtx), permission.NewBusinessIsolationValidator(svcCtx)} {
			if vc.SkipAllSubsequent || validator.ShouldSkip(r.Context(), r, vc) {
				continue
			}
			passed, err := validator.Validate(r.Context(), r, user, vc)
			if err != nil {
				return nil, err
			}
			if !passed {
				return nil, localconversation.ErrMaterialUnavailable
			}
		}
		permissionContext := context.WithValue(r.Context(), ctxkey.PermissionDataKey, vc.Data)
		service := logic.NewLifecycleAPILogic(permissionContext, svcCtx)
		docs, err := loadRequirementMaterialDocuments(service, task.RequirementId)
		if err != nil {
			return nil, err
		}
		if enabled, _ := r.Context().Value(workflowFileMaterialsKey{}).(bool); enabled {
			return workflowRequirementMaterials(docs, selectedID, func(id string) (string, error) {
				artifact, err := logic.NewAgentMCPLogic(permissionContext, svcCtx).GetArtifact(id, "download")
				if err != nil {
					return "", err
				}
				if artifact.Download == nil {
					return "", localconversation.ErrMaterialUnavailable
				}
				return artifact.Download.URL, nil
			})
		}
		return requirementMaterials(docs, selectedID, func(id string) ([]byte, error) {
			_, body, err := service.GetRequirementArtifactContent(task.RequirementId, id)
			return body, err
		})
	}
}

type requirementMaterialDocumentSource interface {
	GetRequirementDocuments(string) (types.LifecycleRequirementDocuments, error)
	ListRequirementArtifacts(string, types.ListRequirementArtifactsQuery) (*types.RequirementArtifactsListResponse, error)
}

// Node documents and direct requirement uploads have separate lifecycle queries.
// Use both permission-checked sources; neither query downloads attachment bodies.
func loadRequirementMaterialDocuments(source requirementMaterialDocumentSource, requirementID string) (types.LifecycleRequirementDocuments, error) {
	docs, err := source.GetRequirementDocuments(requirementID)
	if err != nil {
		return nil, err
	}
	uploads, err := source.ListRequirementArtifacts(requirementID, types.ListRequirementArtifactsQuery{Scope: "requirement"})
	if err != nil {
		return nil, err
	}
	if uploads != nil && len(uploads.Artifacts) > 0 {
		docs = append(docs, types.LifecycleRequirementDocumentPhase{
			PhaseName: "需求文档",
			Cards:     []types.LifecycleRequirementDocumentCard{{Files: uploads.Artifacts}},
		})
	}
	return docs, nil
}

// Documents have already passed requirement access checks. Fetch attachment
// bodies only when selected for preview or sending, never while listing.
func requirementMaterials(docs types.LifecycleRequirementDocuments, selectedID string, fetch func(string) ([]byte, error)) ([]localconversation.Material, error) {
	rows := []localconversation.Material{}
	seen := map[string]bool{}

	for _, phase := range docs {
		for _, card := range phase.Cards {
			for _, file := range card.Files {
				id := file.DocumentID
				if id == "" {
					id = file.ID
				}
				if file.ArtifactID != "" {
					id = "artifact:" + file.ArtifactID
				} else {
					id = "document:" + id
				}
				if seen[id] {
					continue
				}
				seen[id] = true
				source := strings.Trim(strings.Join([]string{phase.PhaseName, card.Title}, " / "), " / ")
				item := localconversation.Material{Kind: strings.ToUpper(file.ArtifactKind), FileName: file.FileName, Format: file.Format, Source: source, ID: id, Name: file.Name, Version: strconv.FormatInt(file.UpdatedAt, 10), Content: file.Body}
				item.SourceURL = file.SourceURL
				if file.ArtifactID != "" {
					item.OriginIDs = append(item.OriginIDs, "artifact:"+file.ArtifactID)
				}
				if file.DocumentID != "" {
					item.OriginIDs = append(item.OriginIDs, "document:"+file.DocumentID)
				}
				if len(item.OriginIDs) == 0 {
					item.OriginIDs = append(item.OriginIDs, id)
				}
				if file.ArtifactID != "" {
					format := strings.ToLower(file.Format)
					if format != "md" && format != "markdown" && format != "txt" && format != "html" {
						item.Unavailable = "暂不支持读取此附件正文，请转换为 Markdown 或 HTML"
					} else if file.SizeBytes > 128*1024 {
						item.Unavailable = "文件超过 128 KiB，请精简后添加"
					} else if selectedID == id {
						body, err := fetch(file.ArtifactID)
						if err != nil {
							return nil, err
						}
						item.Content = string(body)
						if format == "html" {
							item.Content = materialHTMLText(item.Content)
						}
					}
				} else if strings.TrimSpace(item.Content) == "" {
					item.Unavailable = "暂无可读取的正文"
				}
				if len(item.Content) > 128*1024 {
					item.Unavailable = "正文超过 128 KiB，请精简后添加"
				}
				rows = append(rows, item)
			}
		}
	}
	for i := range rows {
		if selectedID == "" {
			rows[i].Content = ""
		}
	}
	return rows, nil
}
func materialHTMLText(raw string) string {
	root, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return ""
	}
	var out strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
			out.WriteByte('\n')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(root)
	return out.String()
}
func (h *ExecutionHandler) Materials(w http.ResponseWriter, r *http.Request) {
	_, user, ok := h.resources(r, w)
	if !ok {
		return
	}
	if h.materialsLoader == nil {
		writeExecutionError(r, w, 503, "unavailable", "任务资料服务不可用")
		return
	}
	id := r.URL.Query().Get("id")
	var rows []localconversation.Material
	var err error
	if step := r.URL.Query().Get("workflow_step_id"); step != "" {
		rows, err = h.workflowMaterials(r, user, param(r, "work_item_id"), step, id)
	} else {
		rows, err = h.materialsLoader(r, user, param(r, "work_item_id"), id)
	}
	if err != nil {
		writeExecutionError(r, w, 403, "materials_unavailable", "任务资料无权访问或已失效")
		return
	}
	if id != "" {
		for _, row := range rows {
			if row.ID == id {
				httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 0, Data: row})
				return
			}
		}
		writeExecutionError(r, w, 404, "not_found", "资料不存在")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 0, Data: map[string]any{"items": rows}})
}
func (h *ExecutionHandler) prepareMaterials(r *http.Request, w http.ResponseWriter, user, conversationID, taskID string, p localconversation.PreparedRequestContext, ids []string) (localconversation.PreparedRequestContext, bool) {
	if len(ids) == 0 {
		return p, true
	}
	if conversationID != "" {
		s, ok := h.service.(executionResourceService)
		if !ok {
			writeExecutionError(r, w, 503, "unavailable", "任务资料服务不可用")
			return p, false
		}
		c, err := s.GetConversation(r.Context(), user, conversationID)
		if err != nil || c.WorkItemID == nil {
			writeExecutionError(r, w, 403, "materials_unavailable", "会话未关联可用任务")
			return p, false
		}
		taskID = *c.WorkItemID
	}
	if taskID == "" || h.materialsLoader == nil {
		writeExecutionError(r, w, 400, "materials_unavailable", "请先关联任务")
		return p, false
	}
	result, err := localconversation.AppendMaterials(r.Context(), p, ids, func(_ context.Context, id string) (localconversation.Material, error) {
		rows, err := h.materialsLoader(r, user, taskID, id)
		if err != nil {
			return localconversation.Material{}, err
		}
		for _, row := range rows {
			if row.ID == id {
				return row, nil
			}
		}
		return localconversation.Material{}, fmt.Errorf("material not in task")
	})
	if err != nil {
		writeExecutionError(r, w, 400, "materials_unavailable", "所选任务资料无权访问、已失效、正文不可用或超出限制（最多 8 份，每份 128 KiB，合计 256 KiB），请重新选择")
		return p, false
	}
	return result, true
}
