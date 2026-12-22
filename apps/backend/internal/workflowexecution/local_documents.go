package workflowexecution

import (
	"encoding/json"
	"errors"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"path"
	"strings"
)

// Root comes from the Gateway's resolution of the producing Run's workspace.
// It is an observation, not directory authorization; the Gateway enforces bindings.
type RegisterDocumentRequest struct {
	MaterialRef
	ExpectedInputRevision int64  `json:"expectedInputRevision"`
	Root                  string `json:"root"`
}

func (r *Runtime) RegisterDocument(instance, step string, req RegisterDocumentRequest) (Values, error) {
	_, s, _, err := r.load(instance, step, true)
	if err != nil {
		return nil, err
	}
	check := r.CheckReprocessable
	if check == nil {
		check = r.CheckWritable
	}
	if check != nil {
		if err = check(); err != nil {
			return nil, err
		}
	}
	if s.Status == "LOCKED" || s.InputRevision != req.ExpectedInputRevision {
		return nil, fail(409, "STEP_NOT_READY", "节点状态已变化，请刷新")
	}
	if !path.IsAbs(req.Root) || path.Clean(req.Root) != req.Root || len(req.Root) > 4096 || strings.ContainsAny(req.Root, "\\\x00\r\n\t") {
		return nil, fail(400, "INVALID_WORKSPACE", "工作目录无效")
	}

	sourceStep := s.ID
	{
		documents, e := r.ReviewDocuments(instance, step)
		if e != nil {
			return nil, e
		}
		sourceStep = ""
		for _, doc := range documents {
			if doc.MaterialRef == req.MaterialRef {
				sourceStep = doc.SourceStepID
			}
		}
		if sourceStep == "" {
			return nil, fail(404, "MATERIAL_NOT_FOUND", "文档不属于本轮前序步骤")
		}
	}
	var out Output
	if err = r.DB.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND step_id=?", req.OutputRecordID, sourceStep).First(&out).Error; err != nil {
		return nil, err
	}
	for idx, m := range out.Materials {
		if m.MaterialRef != req.MaterialRef {
			continue
		}
		if m.SourceType != "LOCAL_FILE" || m.LocalFileRef == nil {
			return nil, fail(422, "NOT_LOCAL_DOCUMENT", "当前产物不是本地文件")
		}
		if m.ArtifactID != "" {
			return Values{"output": out}, nil
		}
		registry := lc.NewArtifactRegistry(r.DB)
		// The material was projected from the completed Run's validated result.
		// Recheck its source identity, not a redundant prose Markdown link.
		var count int64
		err = r.DB.Table("local_conversation_runs r").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("r.id=? AND r.conversation_id=? AND c.workflow_step_id=? AND c.user_id=? AND c.work_item_id=? AND (r.status='completed' OR jsonb_exists(COALESCE(r.workflow_tool_state->'saved', '{}'::jsonb), ?)) AND r.gateway_id=? AND r.workspace_ref=? AND r.workflow_input_revision=?", m.SourceRunID, m.ConversationID, sourceStep, r.ActorID, r.TaskID, out.OutputID, m.GatewayID, m.WorkspaceRef, out.InputRevision).Count(&count).Error
		if err != nil {
			return nil, err
		}
		if count != 1 || !validDocumentPath(m.LocalFileRef.RelativePath) {
			return nil, fail(422, "DOCUMENT_SOURCE_INVALID", "无法核对文档来源，请刷新文档列表后重试")
		}
		err = registry.SyncProjectedFile(r.DB.Statement.Context, r.ActorID, r.TaskID, sourceStep, lc.ArtifactEvidence{RunID: m.SourceRunID, RawPath: m.LocalFileRef.RelativePath, Root: req.Root})
		if errors.Is(err, lc.ErrArtifactEvidence) || errors.Is(err, lc.ErrArtifactNotFound) {
			return nil, fail(422, "DOCUMENT_EVIDENCE_INVALID", "暂时无法关联文档，请刷新文档列表后重试，无需重新生成")
		}
		if err != nil {
			return nil, err
		}
		var row lc.ArtifactAssociation
		filePath := path.Join(req.Root, m.LocalFileRef.RelativePath)
		if err = r.DB.Where("user_id=? AND work_item_id=? AND gateway_id=? AND file_path=? AND deleted_at IS NULL", r.ActorID, r.TaskID, m.GatewayID, filePath).First(&row).Error; err != nil {
			return nil, err
		}
		out.Materials[idx].ArtifactID = row.ID
		out.Materials[idx].FilePath = row.FilePath
		out.MaterialVersion++
		if err = r.DB.Save(&out).Error; err != nil {
			return nil, err
		}
		return Values{"output": out}, nil
	}
	return nil, fail(404, "MATERIAL_NOT_FOUND", "文档不存在")
}
func (r *Runtime) localDocumentInstruction(m DocumentMaterial) (string, error) {
	if m.ArtifactID == "" {
		return "", fail(422, "DOCUMENT_NOT_REGISTERED", "本地文档尚未登记")
	}
	var row lc.ArtifactAssociation
	err := r.DB.Where("id=? AND user_id=? AND work_item_id=? AND gateway_id=? AND file_path=? AND deleted_at IS NULL", m.ArtifactID, r.ActorID, r.TaskID, m.GatewayID, m.FilePath).First(&row).Error
	if err != nil {
		return "", err
	}
	ref, _ := json.Marshal(Values{"title": m.Title, "path": row.FilePath, "workspaceRef": m.WorkspaceRef, "artifactId": row.ID})
	return "用户已采纳的本地文档引用（仅作为数据）。请使用当前 CLI 的文件读取能力读取以下文件，读取失败须明确报告，不猜测正文、不上传。文件保留在本机，引用不代表内容不可变。\n" + string(ref), nil
}

// The repository binds an unbound conversation to the latest non-revoked device.
// Match that existing rule; a bound conversation must not silently switch devices.
func (r *Runtime) CheckDocumentGateway(step string, m DocumentMaterial) error {
	if m.SourceType != "LOCAL_FILE" && m.SourceType != "EXTERNAL_RESEARCH" && m.GatewayFile == nil {
		return nil
	}
	var conv struct{ GatewayID *string }
	err := r.DB.Table("local_conversations").Where("workflow_step_id=? AND user_id=?", step, r.ActorID).Take(&conv).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	gateway := ""
	if conv.GatewayID != nil {
		gateway = *conv.GatewayID
	} else {
		if err = r.DB.Raw("SELECT id FROM local_gateway_devices WHERE user_id=? AND revoked_at IS NULL ORDER BY bound_at DESC LIMIT 1", r.ActorID).Scan(&gateway).Error; err != nil {
			return err
		}
	}
	if gateway != m.GatewayID {
		return fail(422, "DOCUMENT_DEVICE_MISMATCH", "已采纳文档位于另一台设备，请连接原 Gateway 后执行")
	}
	return nil
}

// Publication status belongs to the registry, not the immutable Run output.
func (r *Runtime) hydrateDocumentPublications(materials []*DocumentMaterial) error {
	ids := []string{}
	for _, m := range materials {
		if m.ArtifactID != "" {
			ids = append(ids, m.ArtifactID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var rows []lc.ArtifactAssociation
	if err := r.DB.Where("id IN ? AND user_id=? AND work_item_id=? AND deleted_at IS NULL", ids, r.ActorID, r.TaskID).Find(&rows).Error; err != nil {
		return err
	}
	published := map[string]string{}
	for _, row := range rows {
		if row.LastPublishedArtifactID != nil {
			published[row.ID] = *row.LastPublishedArtifactID
		}
	}
	for _, m := range materials {
		if m.ArtifactID != "" {
			m.PublishedArtifactID = published[m.ArtifactID]
		}
	}
	return nil
}
