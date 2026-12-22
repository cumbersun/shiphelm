package workflowexecution

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/workflowoutput"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Materials reference existing Run outputs or requirement artifacts; bodies are not duplicated here.
type MaterialRef struct {
	OutputRecordID string `json:"outputRecordId"`
	MaterialID     string `json:"materialId"`
	ContentVersion string `json:"contentVersion"`
}
type DocumentMaterial struct {
	ExternalResearch *ResearchMaterial `json:"externalResearch,omitempty"`
	URL              string            `json:"url,omitempty"`
	workflowoutput.MaterialDetails
	EntryIndex          *int             `json:"entryIndex,omitempty"`
	Revision            int              `json:"revision,omitempty"`
	SupersededBy        string           `json:"supersededBy,omitempty"`
	Referenced          bool             `json:"referenced,omitempty"`
	GatewayFile         *GatewayDocument `json:"gatewayFile,omitempty"`
	BrowserFile         *BrowserDocument `json:"browserFile,omitempty"`
	ManualArtifact      *ManualArtifact  `json:"manualArtifact,omitempty"`
	PublishedArtifactID string           `json:"publishedArtifactId,omitempty"`
	ConversationID      string           `json:"conversationId,omitempty"`
	MaterialRef
	SourceType       string            `json:"sourceType"`
	SourceRunID      string            `json:"sourceRunId"`
	OutputID         string            `json:"outputId"`
	Type             string            `json:"type"`
	Title            string            `json:"title"`
	ExcludedFromNext bool              `json:"excludedFromNext,omitempty"`
	Selected         bool              `json:"selected"`
	LocalFileRef     *LocalDocumentRef `json:"localFileRef,omitempty"`
	ArtifactID       string            `json:"artifactId,omitempty"`
	GatewayID        string            `json:"gatewayId,omitempty"`
	WorkspaceRef     string            `json:"workspaceRef,omitempty"`
	FilePath         string            `json:"filePath,omitempty"`
}
type DocumentResult struct {
	Data      json.RawMessage     `json:"data,omitempty"`
	Title     string              `json:"title,omitempty"`
	OutputID  string              `json:"outputId"`
	Type      string              `json:"type"`
	Content   string              `json:"content,omitempty"`
	Materials []DocumentReference `json:"materials"`
}

// File references are relative to the producing Run's already bound workspace.
type LocalDocumentRef struct {
	RelativePath string `json:"relativePath"`
	Evidence     struct {
		Kind string `json:"kind"`
	} `json:"evidence"`
}
type DocumentReference struct {
	URL string `json:"url,omitempty"`
	workflowoutput.MaterialDetails
	Operation              string            `json:"operation,omitempty"`
	MaterialID             string            `json:"materialId,omitempty"`
	ExpectedContentVersion string            `json:"expectedContentVersion,omitempty"`
	Title                  string            `json:"title"`
	LocalFileRef           *LocalDocumentRef `json:"localFileRef"`
}

func validDocumentPath(p string) bool {
	return p != "" && len(p) <= 4096 && p != "." && p != ".." && !path.IsAbs(p) && path.Clean(p) == p && !strings.HasPrefix(p, "../") && !strings.ContainsAny(p, "\\\x00\r\n\t:%?#")
}

func ParseDocumentResult(text, instance, step string, revision int64, declarations []OutputDeclaration) ([]DocumentResult, string) {
	matches := resultFence.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		if strings.Contains(text, "```workflow-result") {
			return nil, "FAILED"
		}
		return nil, "NO_OUTPUT"
	}
	if len(matches) != 1 || strings.Count(text, "```workflow-result") != 1 || len(matches[0][1]) > 256*1024 {
		return nil, "FAILED"
	}
	var envelope struct {
		SchemaVersion int              `json:"schemaVersion"`
		InstanceID    string           `json:"instanceId"`
		StepID        string           `json:"stepId"`
		InputRevision int64            `json:"inputRevision"`
		Outputs       []DocumentResult `json:"outputs"`
	}
	d := json.NewDecoder(bytes.NewBufferString(matches[0][1]))
	d.DisallowUnknownFields()
	if d.Decode(&envelope) != nil || d.Decode(new(any)) != io.EOF || envelope.SchemaVersion != 1 || envelope.InstanceID != instance || envelope.StepID != step || envelope.InputRevision != revision || len(envelope.Outputs) == 0 {
		return nil, "FAILED"
	}
	return validateDocumentResults(envelope.Outputs, declarations)
}

func validateDocumentResults(outputs []DocumentResult, declarations []OutputDeclaration) ([]DocumentResult, string) {
	allowed := map[string]OutputDeclaration{}
	for _, o := range declarations {
		allowed[o.ID] = o
	}
	seen := map[string]bool{}
	for _, o := range outputs {
		decl, ok := allowed[o.OutputID]
		if len([]rune(o.Title)) > 256 || !ok || seen[o.OutputID] || (decl.Type != o.Type && !(o.Type == "FILE" && isLegacyFileType(decl.Type))) || (o.Type != "TEXT" && o.Type != "MARKDOWN" && o.Type != "HTML" && o.Type != "FILE" && o.Type != "JSON") {
			return nil, "FAILED"
		}
		if o.Type == "JSON" {
			if o.Content != "" || len(o.Materials) > 0 || !validStructuredData(decl, o.Data) {
				return nil, "FAILED"
			}
			seen[o.OutputID] = true
			continue
		}
		if len(o.Data) > 0 {
			return nil, "FAILED"
		}
		if decl.Delivery == "MATERIALS" || decl.Type == "FILE" || o.Type == "FILE" {
			if o.Content != "" || o.Materials == nil || len(o.Materials) > 64 {
				return nil, "FAILED"
			}
			seenPaths := map[string]bool{}
			for _, m := range o.Materials {
				if (m.Operation != "" && m.Operation != "create" && m.Operation != "update") || (m.Operation == "update" && (m.MaterialID == "" || m.ExpectedContentVersion == "")) || (m.Operation != "update" && (m.MaterialID != "" || m.ExpectedContentVersion != "")) {
					return nil, "FAILED"
				}
				if workflowoutput.ValidateMaterialDetails(m.MaterialDetails) != nil {
					return nil, "FAILED"
				}
				if m.URL != "" {
					if !validMaterialURL(m.URL) || m.LocalFileRef != nil || strings.TrimSpace(m.Title) == "" || len([]rune(m.Title)) > 256 || seenPaths["url:"+m.URL] {
						return nil, "FAILED"
					}
					seenPaths["url:"+m.URL] = true
					continue
				}
				if m.LocalFileRef == nil && m.Operation == "update" && (m.Metadata != nil || m.Display != nil) {
					continue
				}
				if strings.TrimSpace(m.Title) == "" || len([]rune(m.Title)) > 256 || m.LocalFileRef == nil || !validDocumentPath(m.LocalFileRef.RelativePath) || m.LocalFileRef.Evidence.Kind != "reply_link" || seenPaths[m.LocalFileRef.RelativePath] {
					return nil, "FAILED"
				}
				seenPaths[m.LocalFileRef.RelativePath] = true
			}
		} else if len(o.Materials) > 0 || strings.TrimSpace(o.Content) == "" || len(o.Content) > 128*1024 || !utf8.ValidString(o.Content) {
			return nil, "FAILED"
		}

		seen[o.OutputID] = true
	}
	return outputs, "SUCCEEDED"
}

// Generated outputs remain available across all earlier nodes. Manual files
// stay in the document picker and only enter a request through explicit selection.
func (r *Runtime) upstreamMaterials(instance string, order int) ([]MaterialRef, error) {
	var previous []Step
	if err := r.DB.Where("instance_id=? AND step_order < ?", instance, order).Order("step_order").Find(&previous).Error; err != nil {
		return nil, err
	}
	if len(previous) == 0 {
		return []MaterialRef{}, nil
	}
	ids := make([]string, 0, len(previous))
	for _, step := range previous {
		ids = append(ids, step.ID)
	}
	var outputs []Output
	if err := r.DB.Where("step_id IN ?", ids).Order("created_at,id").Find(&outputs).Error; err != nil {
		return nil, err
	}
	nodes, err := ParseGraph(r.Publication.Graph)
	if err != nil {
		return nil, err
	}
	declarations := map[string][]OutputDeclaration{}
	for _, node := range nodes {
		declarations[node.ID] = node.Outputs
	}
	refs := []MaterialRef{}
	for _, step := range previous {
		for _, out := range outputs {
			if out.StepID != step.ID || out.InputRevision != step.InputRevision {
				continue
			}
			for _, decl := range declarations[step.NodeKey] {
				if decl.ID != out.OutputID {
					continue
				}
				materials := out.Materials
				if decl.Type == "JSON" {
					if out.SourceRunID == nil {
						continue
					}
					materials = structuredMaterials(out, decl.Name, step.InputSnapshot)
				}
				generated := []DocumentMaterial{}
				for _, material := range materials {
					if !material.ManuallyAdded() {
						generated = append(generated, material)
					}
				}
				refs = append(refs, outputMaterialRefs(generated, outputUsage(decl))...)
			}
		}
	}
	return refs, nil
}
func (r *Runtime) initDocuments(i *Instance, s *Step, n Node) (Values, error) {
	refs, err := r.upstreamMaterials(i.ID, s.StepOrder)
	if err != nil {
		return nil, err
	}
	for _, decl := range n.Outputs {
		output := Output{ID: uuid.NewString(), StepID: s.ID, OutputID: decl.ID, InputRevision: s.InputRevision, Materials: []DocumentMaterial{}, MaterialVersion: 1, AISuggestions: map[string]Suggestion{}, SuggestionVersion: 1, BaseValues: Values{}, DraftValues: Values{}, FieldSources: Values{}, DraftVersion: 1}
		if err := r.DB.Create(&output).Error; err != nil {
			return nil, err
		}
	}
	s.InputSnapshot = Snapshot{InitializedRevision: s.InputRevision, UpstreamMaterials: refs}
	s.StateVersion++
	if err := r.DB.Save(s).Error; err != nil {
		return nil, err
	}
	return Values{"stepVersion": s.StateVersion}, nil
}

type SelectDocumentRequest struct {
	ExpectedInputRevision   int64  `json:"expectedInputRevision"`
	ExpectedMaterialVersion int64  `json:"expectedMaterialVersion"`
	OutputRecordID          string `json:"outputRecordId"`
	MaterialID              string `json:"materialId"`
	Selected                bool   `json:"selected"`
}

func (r *Runtime) SelectDocument(instance, step string, req SelectDocumentRequest) (Values, error) {
	i, s, n, err := r.load(instance, step, true)
	if err != nil {
		return nil, err
	}
	check := r.CheckWritable
	if s.Status == "CONFIRMED" && r.CheckReprocessable != nil {
		check = r.CheckReprocessable
	}
	if check != nil {
		if err := check(); err != nil {
			return nil, err
		}
	}
	if err := selectionWritable(i, s, req.ExpectedInputRevision); err != nil {
		return nil, err
	}
	if IsForm(n) {
		return nil, fail(422, "NOT_DOCUMENT_STEP", "当前步骤不是文档节点")
	}
	var output Output
	if err := r.DB.Where("id=? AND step_id=?", req.OutputRecordID, s.ID).First(&output).Error; err != nil {
		return nil, err
	}
	for _, decl := range n.Outputs {
		if decl.ID == output.OutputID && outputUsage(decl) == "DELIVERABLE" && !req.Selected {
			return nil, fail(422, "DELIVERABLE_REQUIRED", "交付文档始终带入下一节点，不可标记不相关")
		}
	}
	if output.MaterialVersion != req.ExpectedMaterialVersion {
		return nil, fail(409, "MATERIAL_VERSION_CONFLICT", "产物已更新，请刷新后重试")
	}
	if req.MaterialID == output.ID || strings.HasPrefix(req.MaterialID, output.ID+":entry:") {
		for _, decl := range n.Outputs {
			if decl.ID == output.OutputID && decl.Type == "JSON" && output.SourceRunID != nil {
				if req.MaterialID != output.ID {
					found := false
					for _, entry := range structuredMaterials(output, decl.Name, s.InputSnapshot) {
						if entry.MaterialID == req.MaterialID {
							found = true
							break
						}
					}
					if !found {
						return nil, fail(409, "MATERIAL_VERSION_CONFLICT", "产物已更新，请刷新后重试")
					}
					if s.InputSnapshot.ExcludedEntries == nil {
						s.InputSnapshot.ExcludedEntries = map[string]bool{}
					}
					s.InputSnapshot.ExcludedEntries[req.MaterialID] = !req.Selected
				} else {
					if s.InputSnapshot.ExcludedOutputs == nil {
						s.InputSnapshot.ExcludedOutputs = map[string]bool{}
					}
					s.InputSnapshot.ExcludedOutputs[output.OutputID] = !req.Selected
					for key := range s.InputSnapshot.ExcludedEntries {
						if strings.HasPrefix(key, output.ID+":entry:") {
							delete(s.InputSnapshot.ExcludedEntries, key)
						}
					}
				}
				s.StateVersion++
				if err := r.DB.Save(s).Error; err != nil {
					return nil, err
				}
				output.MaterialVersion++
				if err := r.DB.Save(&output).Error; err != nil {
					return nil, err
				}
				if err := r.refreshNextMaterialSelection(i.ID, s); err != nil {
					return nil, err
				}
				return Values{"output": output}, nil
			}
		}
	}
	found := false
	for idx, m := range output.Materials {
		if m.MaterialID == req.MaterialID {
			if req.Selected && m.SourceType == "LOCAL_FILE" && m.ArtifactID == "" {
				return nil, fail(422, "DOCUMENT_NOT_REGISTERED", "请先读取并登记本地文档")
			}
			output.Materials[idx].Selected = req.Selected
			output.Materials[idx].ExcludedFromNext = !req.Selected
			found = true
		}
	}
	if !found {
		return nil, fail(404, "MATERIAL_NOT_FOUND", "文档不存在")
	}

	output.MaterialVersion++
	if err := r.DB.Save(&output).Error; err != nil {
		return nil, err
	}
	if err := r.refreshNextMaterialSelection(i.ID, s); err != nil {
		return nil, err
	}
	return Values{"output": output}, nil
}

type ConfirmDocumentsRequest struct {
	SkipEmptyDocuments      bool             `json:"skipEmptyDocuments,omitempty"`
	IdempotencyKey          string           `json:"idempotencyKey"`
	ExpectedInstanceVersion int64            `json:"expectedInstanceVersion"`
	ExpectedStepVersion     int64            `json:"expectedStepVersion"`
	ExpectedInputRevision   int64            `json:"expectedInputRevision"`
	MaterialVersions        map[string]int64 `json:"materialVersions"`
}

func (r *Runtime) ConfirmDocuments(instance, step string, req ConfirmDocumentsRequest) (Values, error) {
	if !validID(req.IdempotencyKey) {
		return nil, fail(400, "INVALID_REQUEST", "idempotencyKey 必须是 UUID")
	}
	i, s, n, err := r.load(instance, step, true)
	if err != nil {
		return nil, err
	}
	hash := Hash(Values{"stepId": step, "actorId": r.ActorID, "request": req})
	var old Confirmation
	err = r.DB.Where("instance_id=? AND idempotency_key=?", instance, req.IdempotencyKey).First(&old).Error
	if err == nil {
		if old.RequestHash != hash {
			return nil, fail(409, "IDEMPOTENCY_CONFLICT", "确认内容与原请求不一致")
		}
		return old.ResponseSnapshot, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if r.CheckWritable != nil {
		if err := r.CheckWritable(); err != nil {
			return nil, err
		}
	}
	if err := writable(i, s, req.ExpectedInputRevision); err != nil {
		return nil, err
	}
	if IsForm(n) {
		return nil, fail(422, "NOT_DOCUMENT_STEP", "当前步骤不是文档节点")
	}
	if s.InputSnapshot.InitializedRevision != s.InputRevision || i.StateVersion != req.ExpectedInstanceVersion || s.StateVersion != req.ExpectedStepVersion {
		return nil, fail(409, "STATE_VERSION_CONFLICT", "步骤已变化，请刷新")
	}

	if n.Type == "human-check" {
		if req.SkipEmptyDocuments {
			return nil, fail(422, "EMPTY_DOCUMENT_SKIP_NOT_ALLOWED", "当前节点不支持跳过文档")
		}
		documents, e := r.ReviewDocuments(instance, step)
		if e != nil {
			return nil, e
		}
		materials := make([]DocumentMaterial, 0, len(documents))
		for _, document := range documents {
			materials = append(materials, document.DocumentMaterial)
		}
		return r.advance(i, s, n, req.IdempotencyKey, hash, Values{}, materials)
	}
	var outputs []Output
	if err := r.DB.Where("step_id=?", s.ID).Find(&outputs).Error; err != nil {
		return nil, err
	}
	if len(outputs) != len(n.Outputs) || len(req.MaterialVersions) != len(outputs) {
		return nil, fail(409, "MATERIAL_VERSION_CONFLICT", "产物已变化，请刷新")
	}
	materials := []DocumentMaterial{}
	for _, o := range outputs {
		if req.MaterialVersions[o.ID] != o.MaterialVersion {
			return nil, fail(409, "MATERIAL_VERSION_CONFLICT", "产物已变化，请刷新")
		}
		for _, m := range o.Materials {
			if m.SourceType == "REQUIREMENT_ARTIFACT" {
				if _, e := r.resolveManualDocument(m); e != nil {
					return nil, e
				}
			}
		}
		for _, m := range o.Materials {
			if m.SupersededBy == "" {
				materials = append(materials, m)
			}
		}
	}
	if n.Type == "competitive-research" {
		for _, decl := range n.Outputs {
			if !decl.Required {
				continue
			}
			found := false
			for _, m := range materials {
				if m.OutputID == decl.ID && (m.SourceType != "LOCAL_FILE" || m.ArtifactID != "") {
					found = true
					break
				}
			}
			if !found {
				return nil, fail(422, "REQUIRED_DOCUMENT_MISSING", "请补齐必交报告和证据图片")
			}
		}
	}
	if req.SkipEmptyDocuments {
		if !n.StepGate.AllowEmptyDocuments || len(n.Outputs) == 0 || len(materials) != 0 {
			return nil, fail(422, "EMPTY_DOCUMENT_SKIP_NOT_ALLOWED", "仅开启允许跳过且没有文档的节点可以跳过")
		}
		n.StepGate.Action = "SKIP_EMPTY_DOCUMENTS"
		return r.advance(i, s, n, req.IdempotencyKey, hash, Values{}, materials)
	}
	if n.StepGate.AllowEmptyDocuments && len(n.Outputs) > 0 && len(materials) == 0 {
		return nil, fail(422, "EMPTY_DOCUMENT_CONFIRM_REQUIRED", "当前节点没有文档，请明确确认是否跳过")
	}
	available := false
	for _, m := range materials {
		if m.SourceType != "LOCAL_FILE" || m.ArtifactID != "" {
			available = true
			break
		}
	}
	if !available {
		return nil, fail(422, "REQUIRED_DOCUMENT_MISSING", "请添加至少一份可读取的文档")
	}
	return r.advance(i, s, n, req.IdempotencyKey, hash, Values{}, materials)
}

// Scope follows the current task's instance, never a caller supplied arbitrary Run.
func (r *Runtime) DocumentContent(instance, step string, ref MaterialRef) (string, error) {
	_, s, n, err := r.load(instance, step, false)
	if err != nil {
		return "", err
	}

	// Preview only this node or a prior node in this same task instance.
	var source Output
	if err = r.DB.Where("id=?", ref.OutputRecordID).First(&source).Error; err != nil {
		return "", err
	}
	if source.StepID != s.ID {
		var prior Step
		if err = r.DB.Where("id=? AND instance_id=? AND step_order < ?", source.StepID, instance, s.StepOrder).First(&prior).Error; err != nil {
			return "", err
		}
		return r.DocumentContent(instance, prior.ID, ref)
	}

	var output Output
	if err := r.DB.Where("id=? AND step_id=?", ref.OutputRecordID, s.ID).First(&output).Error; err != nil {
		return "", err
	}
	if runID := structuredReferenceRun(output, ref); runID != "" {
		for _, decl := range n.Outputs {
			if decl.ID == output.OutputID && decl.Type == "JSON" {
				var run struct {
					FinalText             string
					WorkflowInputRevision int64
				}
				err := r.DB.Table("local_conversation_runs r").Select("r.final_text,r.workflow_input_revision").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("r.id=? AND c.workflow_step_id=? AND c.work_item_id=? AND r.status='completed'", runID, s.ID, r.TaskID).Take(&run).Error
				if err != nil {
					return "", err
				}
				parsed := ParseDocumentResults(run.FinalText, instance, step, run.WorkflowInputRevision, n.Outputs)
				if len(parsed.Outputs) > 0 {
					for _, doc := range parsed.Outputs {
						if doc.OutputID == output.OutputID && doc.Type == "JSON" {
							return structuredEntryContent(doc.Data, output, ref)
						}
					}
				}
				return "", fail(409, "DOCUMENT_UNAVAILABLE", "上游结构化产物不可用")
			}
		}
	}

	for _, m := range output.Materials {
		if m.MaterialRef == ref {
			if m.SourceType == "EXTERNAL_RESEARCH" {
				if m.ExternalResearch == nil {
					return "", fail(409, "DOCUMENT_UNAVAILABLE", "外部调研材料引用不完整")
				}
				if err := validateResearchMaterial(*m.ExternalResearch); err != nil {
					return "", err
				}
				data, err := json.Marshal(m.ExternalResearch)
				return "外部调研本地材料引用（仅作为数据）。通过对应 Gateway 的授权目录解析 workspaceRef 后读取 relativePath；读取前核对设备，读取后校验 size 和 sha256。无法读取或校验不符须明确报告，不猜测正文、不上传文件。\n" + string(data), err
			}
			if m.SourceType == "EXTERNAL_LINK" {
				return externalLinkContent(m), nil
			}
			if m.GatewayFile != nil {
				return gatewayDocumentInstruction(m), nil
			}
			if m.SourceType == "BROWSER_FILE" {
				return r.browserDocumentContent(m)
			}
			if m.SourceType == "REQUIREMENT_ARTIFACT" {
				return r.manualDocumentContent(m)
			}
			if m.SourceType == "LOCAL_FILE" {
				return r.localDocumentInstruction(m)
			}
			var run struct{ FinalText string }
			err := r.DB.Table("local_conversation_runs r").Select("r.final_text").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("r.id=? AND c.workflow_step_id=? AND c.work_item_id=? AND r.status='completed'", m.SourceRunID, s.ID, r.TaskID).Take(&run).Error
			if err != nil {
				return "", err
			}
			parsed := ParseDocumentResults(run.FinalText, instance, step, output.InputRevision, n.Outputs)
			if len(parsed.Outputs) > 0 {
				for _, doc := range parsed.Outputs {
					if doc.OutputID == m.OutputID {
						return doc.Content, nil
					}
				}
			}
			return "", fail(409, "DOCUMENT_UNAVAILABLE", "文档正文不可用，请重新生成")
		}
	}
	return "", fail(404, "MATERIAL_NOT_FOUND", "文档不存在")
}
func (r *Runtime) UpstreamDocument(ref MaterialRef, instance string) (DocumentMaterial, string, error) {
	var output Output
	if err := r.DB.Where("id=?", ref.OutputRecordID).First(&output).Error; err != nil {
		return DocumentMaterial{}, "", err
	}
	body, err := r.DocumentContent(instance, output.StepID, ref)
	if err != nil {
		return DocumentMaterial{}, "", err
	}
	if runID := structuredReferenceRun(output, ref); runID != "" {
		m := structuredMaterial(output, output.OutputID, false)
		m.MaterialRef = ref
		m.SourceRunID = runID
		var data Values
		if json.Unmarshal([]byte(body), &data) == nil {
			copy := output
			copy.DraftValues, copy.SourceRunID = data, &runID
			if entries := structuredMaterials(copy, output.OutputID, Snapshot{}); len(entries) == 1 {
				m.Title = entries[0].Title
			}
		}
		return m, body, nil
	}
	for _, m := range output.Materials {
		if m.MaterialRef == ref {
			return m, body, nil
		}
	}
	return DocumentMaterial{}, "", fmt.Errorf("material not found")
}

// DocumentResultFailureReason explains a rejected response without relaxing validation.
func DocumentResultFailureReason(text string, declarations []OutputDeclaration) string {
	fallback := "AI 返回的产物不符合当前步骤协议；请继续对话后重试"
	matches := resultFence.FindAllStringSubmatch(text, -1)
	if len(matches) != 1 || len(matches[0][1]) > 256*1024 {
		return fallback
	}
	var envelope struct {
		Outputs []struct {
			Data      json.RawMessage `json:"data"`
			Content   string          `json:"content"`
			OutputID  string          `json:"outputId"`
			Delivery  string          `json:"delivery"`
			Materials []struct {
				LocalFileRef json.RawMessage `json:"localFileRef"`
			} `json:"materials"`
		} `json:"outputs"`
	}
	if json.Unmarshal([]byte(matches[0][1]), &envelope) != nil {
		return fallback
	}
	for _, output := range envelope.Outputs {
		for _, declaration := range declarations {
			if declaration.ID != output.OutputID {
				continue
			}
			if declaration.Type == "JSON" {
				if !validStructuredData(declaration, output.Data) || output.Content != "" || len(output.Materials) > 0 {
					return "AI 返回的 JSON 产物不符合当前配置：请在 data 中返回符合 JSON Schema 的对象，不要返回 content 正文或 materials 文件引用。"
				}
				continue
			}
			delivery := declaration.Delivery
			if delivery == "" {
				delivery = "INLINE"
			}
			if delivery == "INLINE" && (len(output.Materials) > 0 || output.Delivery == "MATERIALS") {
				return "任务绑定的发布版本要求 INLINE 正文，但 AI 返回了 MATERIALS 文件引用。请继续对话，要求按当前步骤协议在 content 中返回正文；如需文件产物，请配置 MATERIALS 并发布后用于新任务。"
			}
			for _, material := range output.Materials {
				var ref LocalDocumentRef
				if json.Unmarshal(material.LocalFileRef, &ref) != nil || ref.RelativePath == "" || ref.Evidence.Kind != "reply_link" {
					return "AI 返回的 localFileRef 格式不正确：必须是包含 relativePath 和 evidence.kind=reply_link 的对象，不能是文件名字符串。请继续对话，按步骤给定格式重新登记。"
				}
			}
		}
	}
	return fallback
}

// Structured outputs stay separate from file materials and downstream references.
func validStructuredData(decl OutputDeclaration, raw json.RawMessage) bool {
	schema, err := workflowoutput.ParseSchema(decl.JSONSchema)
	if err != nil || decl.Delivery == "MATERIALS" || len(raw) > 128*1024 {
		return false
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	return workflowoutput.ValidateValue(schema, value, "data") == nil
}
