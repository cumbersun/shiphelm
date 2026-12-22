package handler

import (
	"context"
	"fmt"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/types"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"gorm.io/gorm"
	"net/http"
	"strings"
)

// Accepted user messages are durable, even when the subsequent AI run fails or is cancelled.
func workflowFirstMaterialTurn(db *gorm.DB, conversationID, editingRunID string) (bool, error) {
	if conversationID == "" {
		return true, nil
	}
	query := db.Table("local_conversation_messages").Where("conversation_id=? AND role='user'", conversationID)
	if editingRunID != "" {
		query = query.Where("(created_at,id) < (SELECT created_at,id FROM local_conversation_messages WHERE conversation_id=? AND run_id=? AND role='user' LIMIT 1)", conversationID, editingRunID)
	}
	var count int64
	err := query.Count(&count).Error
	return count == 0, err
}

func (h *ExecutionHandler) appendWorkflowTurnMaterials(r *http.Request, rt *we.Runtime, p lc.PreparedRequestContext, instance, step string, ids []string, conversationID, editingRunID string) (lc.PreparedRequestContext, error) {
	first, err := workflowFirstMaterialTurn(rt.DB, conversationID, editingRunID)
	if err != nil {
		return p, err
	}
	return h.appendSelectedWorkflowMaterials(r, rt, p, instance, step, ids, first)
}

// Inject previous-node outputs on the first accepted message, alongside explicit selections.
// Source permissions are rechecked at send and dispatch.
func (h *ExecutionHandler) appendSelectedWorkflowMaterials(r *http.Request, rt *we.Runtime, p lc.PreparedRequestContext, instance, step string, ids []string, automatic bool) (lc.PreparedRequestContext, error) {
	if !automatic && len(ids) == 0 {
		return p, nil
	}
	var current we.Step
	if err := rt.DB.Where("id=? AND instance_id=?", step, instance).First(&current).Error; err != nil {
		return p, err
	}
	inputMaterials, err := rt.InputMaterials(instance, &current)
	if err != nil {
		return p, err
	}
	selectedIDs := append([]string{}, ids...)
	if automatic {
		for _, ref := range inputMaterials {
			selectedIDs = append(selectedIDs, ref.MaterialID)
		}
	}
	ids = selectedIDs
	if len(ids) == 0 {
		return p, nil
	}
	docs, err := rt.ReviewDocuments(instance, step)
	if err != nil {
		return p, err
	}
	refs := map[string]we.MaterialRef{}
	for _, d := range docs {
		if d.SourceStepID != step {
			refs[d.MaterialID] = d.MaterialRef
		}
	}
	for _, ref := range inputMaterials {
		refs[ref.MaterialID] = ref
	}
	p, err = lc.AppendWorkflowMaterials(r.Context(), p, ids, func(_ context.Context, id string) (lc.Material, error) {
		if ref, ok := refs[id]; ok {
			m, body, e := rt.UpstreamDocument(ref, instance)
			if e == nil {
				e = rt.CheckDocumentGateway(step, m)
			}
			display := workflowMaterialDisplay(m)
			display.ID, display.Source, display.Content = id, "Workflow", body
			return display, e
		}
		if h.materialsLoader == nil {
			return lc.Material{}, lc.ErrMaterialUnavailable
		}
		rows, e := h.materialsLoader(r.WithContext(context.WithValue(r.Context(), workflowFileMaterialsKey{}, true)), rt.ActorID, rt.TaskID, id)
		if e != nil {
			return lc.Material{}, e
		}
		for _, row := range rows {
			if row.ID == id {
				return row, nil
			}
		}
		return lc.Material{}, lc.ErrMaterialUnavailable
	})
	if err != nil {
		return p, &we.Error{Status: 422, Code: "MATERIAL_UNAVAILABLE", Message: "所选资料无法读取，请重新选择可用文件后再发送"}
	}
	protected := []we.MaterialRef{}
	for _, id := range ids {
		if ref, ok := refs[id]; ok {
			protected = append(protected, ref)
		}
	}
	if err := rt.ProtectDocumentReferences(protected); err != nil {
		return p, err
	}
	if len(p.Prompt) > 512*1024 {
		return p, &we.Error{Status: 422, Code: "WORKFLOW_PROMPT_TOO_LARGE", Message: "所选资料过大，请减少资料后重试"}
	}
	return p, nil
}

func (h *ExecutionHandler) workflowMaterials(r *http.Request, user, task, step, selected string) ([]lc.Material, error) {
	instance, _, err := h.workflowNode(r, step)
	if err != nil {
		return nil, err
	}
	rows := []lc.Material{}
	_, err = logic.NewLifecycleAPILogic(r.Context(), h.workflowSC).WorkflowExecution(task, instance, false, func(rt *we.Runtime) (we.Values, error) {
		if rt.TaskID != task {
			return nil, lc.ErrMaterialUnavailable
		}
		docs, e := rt.ReviewDocuments(instance, step)
		if e != nil {
			return nil, e
		}
		for _, d := range docs {
			if d.SourceStepID == step || (selected == "" && d.SupersededBy != "") {
				continue
			}
			m := workflowMaterialDisplay(d.DocumentMaterial)
			m.Source = d.SourceStepName
			if selected == d.MaterialID {
				m.Content, e = rt.DocumentContent(instance, step, d.MaterialRef)
				if e != nil {
					return nil, e
				}
			}
			rows = append(rows, m)
		}
		return nil, nil
	})
	if err != nil {
		return nil, err
	}
	platform, err := h.materialsLoader(r.WithContext(context.WithValue(r.Context(), workflowFileMaterialsKey{}, true)), user, task, selected)
	if err != nil {
		return nil, err
	}
	return mergeWorkflowMaterials(rows, platform, selected), nil
}

// Workflow passes file locations to the selected CLI; it does not impose the
// direct-chat text-preview format or body-size limits on attachments.
type workflowFileMaterialsKey struct{}

func workflowRequirementMaterials(docs types.LifecycleRequirementDocuments, selectedID string, download func(string) (string, error)) ([]lc.Material, error) {
	rows, err := requirementMaterials(docs, "", nil)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		row := &rows[i]
		if strings.HasPrefix(row.ID, "artifact:") {
			row.Unavailable = ""
			if row.ID == selectedID {
				url, e := download(strings.TrimPrefix(row.ID, "artifact:"))
				if e != nil {
					return nil, e
				}
				if strings.TrimSpace(url) == "" {
					return nil, lc.ErrMaterialUnavailable
				}
				row.Content = fmt.Sprintf("文件：%s\n文件下载地址：%s\n请按需读取文件内容。", row.Name, url)
			}
		}
	}
	// Inline platform documents remain plain text; no attachment fetch is needed.
	if strings.HasPrefix(selectedID, "document:") {
		inline, e := requirementMaterials(docs, selectedID, nil)
		if e != nil {
			return nil, e
		}
		for i := range rows {
			if rows[i].ID == selectedID {
				rows[i] = inline[i]
			}
		}
	}
	return rows, nil
}

// Keep persisted source metadata separate from the configured output format.
func workflowMaterialDisplay(d we.DocumentMaterial) lc.Material {
	m := lc.Material{ID: d.MaterialID, Name: d.Title, Version: d.ContentVersion, Format: d.Type}
	if d.URL != "" {
		m.Kind, m.SourceURL, m.LinkLabel = "LINK", d.URL, "链接"
	} else if d.ManualArtifact != nil {
		m.Kind = d.ManualArtifact.Kind
		m.SourceURL = d.ManualArtifact.URL
		if d.ManualArtifact.ID != "" {
			m.OriginIDs = append(m.OriginIDs, "artifact:"+d.ManualArtifact.ID)
		}
		m.FileName = d.ManualArtifact.FileName
	} else if d.BrowserFile != nil {
		m.FileName = d.BrowserFile.Name
	} else if d.LocalFileRef != nil {
		m.FileName = d.LocalFileRef.RelativePath
	} else {
		m.FileName = d.FilePath
	}
	if d.PublishedArtifactID != "" {
		m.OriginIDs = append(m.OriginIDs, "artifact:"+d.PublishedArtifactID)
	}
	return m
}
