package workflowexecution

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/workflowoutput"
	"github.com/google/uuid"
	"gorm.io/gorm/clause"
	"net/url"
	"path"
	"strings"
)

// ManualArtifact is resolved by the existing artifact repository, scoped to this task.
type ManualArtifact struct {
	Checksum      string `json:"checksum,omitempty"`
	ID            string `json:"id"`
	RequirementID string `json:"requirementId"`
	Kind          string `json:"kind"`
	Title         string `json:"title"`
	FileName      string `json:"fileName"`
	URL           string `json:"url,omitempty"`
	Version       string `json:"version"`
}

// BrowserDocument contains metadata only. File bytes remain in the user's browser.
type BrowserDocument struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func validateBrowserDocument(f BrowserDocument, typ string) error {
	digest, err := hex.DecodeString(f.SHA256)
	if !validID(f.ID) || f.Size < 0 || f.Size > 100*1024*1024 || f.Name == "" || len(f.Name) > 512 || f.Name == "." || f.Name == ".." || strings.ContainsAny(f.Name, "/\\\x00\r\n") || err != nil || len(digest) != 32 {
		return fail(422, "INVALID_LOCAL_FILE", "本地文件信息无效")
	}
	return validateManualArtifact(ManualArtifact{Kind: "FILE", FileName: f.Name}, typ)
}

type AddDocumentRequest struct {
	Replace *MaterialRef `json:"replace,omitempty"`
	workflowoutput.MaterialDetails
	GatewayFile             *GatewayDocument `json:"gatewayFile,omitempty"`
	LocalFile               *BrowserDocument `json:"localFile,omitempty"`
	ArtifactID              string           `json:"artifactId"`
	OutputID                string           `json:"outputId"`
	ExpectedInputRevision   int64            `json:"expectedInputRevision"`
	ExpectedMaterialVersion int64            `json:"expectedMaterialVersion"`
}

func validateManualArtifact(a ManualArtifact, typ string) error {
	if typ != "FILE" && typ != "MARKDOWN" && typ != "HTML" && typ != "TEXT" {
		return fail(422, "NOT_DOCUMENT_OUTPUT", "请选择文档产物分类")
	}
	if a.Kind == "LINK" {
		u, err := url.Parse(a.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
			return fail(422, "INVALID_LARK_LINK", "请输入有效的 Lark 或飞书文档 HTTPS 链接")
		}
		host := strings.ToLower(u.Hostname())
		allowed := host == "feishu.cn" || strings.HasSuffix(host, ".feishu.cn") || host == "larksuite.com" || strings.HasSuffix(host, ".larksuite.com")
		p := strings.Split(strings.Trim(u.Path, "/"), "/")
		if !allowed || len(p) < 2 || p[1] == "" || (p[0] != "docx" && p[0] != "docs" && p[0] != "wiki" && p[0] != "sheets" && p[0] != "base" && p[0] != "slides") {
			return fail(422, "INVALID_LARK_LINK", "请输入有效的 Lark 或飞书文档链接")
		}
		return nil
	}
	if a.Kind != "FILE" || a.FileName == "" {
		return fail(422, "INVALID_ARTIFACT", "文档文件无效")
	}
	ext := strings.ToLower(path.Ext(a.FileName))
	if typ == "FILE" || typ == "MARKDOWN" && (ext == ".md" || ext == ".markdown") || typ == "HTML" && (ext == ".html" || ext == ".htm") || typ == "TEXT" && ext == ".txt" {
		return nil
	}
	return fail(422, "DOCUMENT_FORMAT_MISMATCH", "文件格式与产物配置不一致")
}
func (r *Runtime) AddDocument(instance, step string, req AddDocumentRequest) (Values, error) {
	if err := workflowoutput.ValidateMaterialDetails(req.MaterialDetails); err != nil {
		return nil, fail(422, "INVALID_MATERIAL_DETAILS", err.Error())
	}
	i, s, n, err := r.load(instance, step, true)
	if err != nil {
		return nil, err
	}
	if r.CheckWritable != nil {
		if err = r.CheckWritable(); err != nil {
			return nil, err
		}
	}
	if err = writable(i, s, req.ExpectedInputRevision); err != nil {
		return nil, err
	}
	if IsForm(n) || n.Type == "human-check" || s.InputSnapshot.InitializedRevision != s.InputRevision {
		return nil, fail(409, "STEP_NOT_READY", "请先初始化文档节点")
	}
	if req.GatewayFile == nil && req.LocalFile == nil && (!validID(req.ArtifactID) || r.ResolveManualArtifact == nil) {
		return nil, fail(422, "INVALID_ARTIFACT", "无法读取文档")
	}
	typ := ""
	for _, d := range n.Outputs {
		if d.ID == req.OutputID {
			typ = d.Type
		}
	}
	var a ManualArtifact
	if req.GatewayFile != nil {
		if req.LocalFile != nil || req.ArtifactID != "" || req.Replace != nil {
			return nil, fail(422, "INVALID_LOCAL_FILE", "文件来源冲突")
		}
		if err = validateGatewayDocument(*req.GatewayFile, typ); err != nil {
			return nil, err
		}
		var count int64
		if err = r.DB.Table("local_gateway_devices").Where("id=? AND user_id=? AND revoked_at IS NULL", req.GatewayFile.GatewayID, r.ActorID).Count(&count).Error; err != nil {
			return nil, err
		}
		if count != 1 {
			return nil, fail(403, "DOCUMENT_DEVICE_MISMATCH", "请选择当前账号已连接的 Gateway 文件")
		}
		a = ManualArtifact{ID: req.GatewayFile.ID, Kind: "FILE", Title: req.GatewayFile.Name, FileName: req.GatewayFile.Name, Version: req.GatewayFile.SHA256}
	} else if req.LocalFile != nil {
		if req.ArtifactID != "" {
			return nil, fail(422, "INVALID_LOCAL_FILE", "本地关联不能同时上传文件")
		}
		if err = validateBrowserDocument(*req.LocalFile, typ); err != nil {
			return nil, err
		}
		a = ManualArtifact{ID: req.LocalFile.ID, Kind: "FILE", Title: req.LocalFile.Name, FileName: req.LocalFile.Name, Version: req.LocalFile.SHA256}
	} else {
		a, err = r.ResolveManualArtifact(req.ArtifactID)
		if err != nil {
			return nil, err
		}
	}
	if err = validateManualArtifact(a, typ); err != nil {
		return nil, err
	}
	var o Output
	if err = r.DB.Clauses(clause.Locking{Strength: "UPDATE"}).Where("step_id=? AND output_id=? AND input_revision=?", step, req.OutputID, s.InputRevision).First(&o).Error; err != nil {
		return nil, err
	}
	for _, m := range o.Materials {
		if ((m.GatewayFile != nil && m.GatewayFile.ID == a.ID) || (m.ManualArtifact != nil && m.ManualArtifact.ID == a.ID) || (m.BrowserFile != nil && m.BrowserFile.ID == a.ID)) && m.ContentVersion == a.Version {
			return Values{"output": o}, nil
		}
	}
	if req.ExpectedMaterialVersion != o.MaterialVersion {
		return nil, fail(409, "MATERIAL_VERSION_CONFLICT", "产物已变化，请刷新后重试登记")
	}
	m := DocumentMaterial{MaterialDetails: req.MaterialDetails, MaterialRef: MaterialRef{OutputRecordID: o.ID, MaterialID: uuid.NewString(), ContentVersion: a.Version}, SourceType: "REQUIREMENT_ARTIFACT", OutputID: o.OutputID, Type: typ, Title: a.Title, Selected: true, ManualArtifact: &a}
	if req.LocalFile != nil {
		m.SourceType = "BROWSER_FILE"
		m.BrowserFile = req.LocalFile
		m.ManualArtifact = nil
		m.PublishedArtifactID = ""
	}
	if req.GatewayFile != nil {
		m.SourceType = "GATEWAY_FILE"
		m.GatewayFile = req.GatewayFile
		m.ManualArtifact = nil
		m.GatewayID = req.GatewayFile.GatewayID
		m.WorkspaceRef = req.GatewayFile.WorkspaceRef
		m.FilePath = req.GatewayFile.Path
		m.LocalFileRef = &LocalDocumentRef{RelativePath: req.GatewayFile.Name}
	}
	if m.Title == "" {
		m.Title = a.FileName
	}
	if req.Replace != nil {
		if req.LocalFile == nil {
			return nil, fail(422, "INVALID_LOCAL_FILE", "编辑保存需要本地文件信息")
		}
		protected, e := protectedDocuments(r.DB, *s)
		if e != nil {
			return nil, e
		}
		materials, e := replaceManualDocument(o.Materials, *req.Replace, m, protected)
		if e != nil {
			return nil, e
		}
		o.Materials = materials
		o.MaterialVersion++
		if e = r.DB.Save(&o).Error; e != nil {
			return nil, e
		}
		return Values{"output": o}, nil
	}
	retained := o.Materials[:0]
	for _, old := range o.Materials {
		if old.ManualArtifact == nil || old.ManualArtifact.ID != a.ID {
			retained = append(retained, old)
		}
	}
	o.Materials = append(retained, m)
	o.MaterialVersion++
	if err = r.DB.Save(&o).Error; err != nil {
		return nil, err
	}
	if r.StartTask != nil {
		if err = r.StartTask(); err != nil {
			return nil, err
		}
	}
	return Values{"output": o}, nil
}
func (r *Runtime) resolveManualDocument(m DocumentMaterial) (ManualArtifact, error) {
	if m.ManualArtifact == nil || r.ResolveManualArtifact == nil {
		return ManualArtifact{}, fail(422, "INVALID_ARTIFACT", "文档引用无效")
	}
	a, err := r.ResolveManualArtifact(m.ManualArtifact.ID)
	if err != nil {
		return a, err
	}
	if a.Version != m.ContentVersion {
		return a, fail(409, "DOCUMENT_CHANGED", "文档已被更新，请重新添加后确认")
	}
	return a, validateManualArtifact(a, m.Type)
}
func (r *Runtime) manualDocumentContent(m DocumentMaterial) (string, error) {
	a, err := r.resolveManualDocument(m)
	if err != nil {
		return "", err
	}
	if a.Kind == "LINK" {
		return "用户提供的在线文档引用（未读取正文）：" + a.URL, nil
	}
	if r.ReadManualArtifact != nil && (m.Type != "FILE" || strings.HasSuffix(strings.ToLower(a.FileName), ".md") || strings.HasSuffix(strings.ToLower(a.FileName), ".txt")) {
		return r.ReadManualArtifact(a.ID)
	}
	ref, _ := json.Marshal(a)
	return "用户提供的文件引用（未提取正文，不得根据标题猜测内容）：" + string(ref), nil
}

// Publication only links an already uploaded, task-scoped artifact; it never reads file bytes.
type PublishBrowserDocumentRequest struct {
	SHA256 string `json:"sha256,omitempty"`
	MaterialRef
	ArtifactID string `json:"artifactId"`
}

func (r *Runtime) PublishBrowserDocument(instance, step string, req PublishBrowserDocumentRequest) (Values, error) {
	if !validID(req.ArtifactID) || r.ResolveManualArtifact == nil {
		return nil, fail(422, "INVALID_ARTIFACT", "文档引用无效")
	}
	if r.CheckReprocessable != nil {
		if err := r.CheckReprocessable(); err != nil {
			return nil, err
		}
	}
	docs, err := r.ReviewDocuments(instance, step)
	if err != nil {
		return nil, err
	}
	sourceStep := ""
	for _, d := range docs {
		if d.MaterialRef == req.MaterialRef && (d.GatewayFile != nil || d.BrowserFile != nil || d.SourceType == "RUN_INLINE" || d.ManualArtifact != nil) {
			sourceStep = d.SourceStepID
		}
	}
	if sourceStep == "" {
		return nil, fail(404, "MATERIAL_NOT_FOUND", "文档不属于当前节点")
	}
	var out Output
	if err = r.DB.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND step_id=?", req.OutputRecordID, sourceStep).First(&out).Error; err != nil {
		return nil, err
	}
	if structuredReferenceRun(out, req.MaterialRef) != "" {
		found := false
		for _, material := range out.Materials {
			if material.MaterialRef == req.MaterialRef {
				found = true
			}
		}
		if !found {
			for _, doc := range docs {
				if doc.MaterialRef == req.MaterialRef && doc.Usage == "DELIVERABLE" {
					out.Materials = append(out.Materials, doc.DocumentMaterial)
					break
				}
			}
		}
	}
	a, err := r.ResolveManualArtifact(req.ArtifactID)
	if err != nil {
		return nil, err
	}
	for index, m := range out.Materials {
		if m.MaterialRef != req.MaterialRef || (m.GatewayFile == nil && m.BrowserFile == nil && m.SourceType != "RUN_INLINE" && m.ManualArtifact == nil) {
			continue
		}
		if m.GatewayFile != nil {
			if a.Kind != "FILE" || a.FileName != m.GatewayFile.Name || !browserChecksumMatches(a.Checksum, req.SHA256) {
				return nil, fail(422, "DOCUMENT_CONTENT_MISMATCH", "上传文件与关联文档不一致")
			}
		} else if m.ManualArtifact != nil {
			source := m.ManualArtifact
			if a.ID == source.ID || a.Kind != source.Kind || (a.Kind == "LINK" && a.URL != source.URL) || (a.Kind == "FILE" && (a.Checksum == "" || a.Checksum != source.Checksum)) {
				return nil, fail(422, "DOCUMENT_CONTENT_MISMATCH", "终稿副本与来源资料不一致")
			}
		} else if m.SourceType == "RUN_INLINE" {
			content, err := r.DocumentContent(instance, step, m.MaterialRef)
			if err != nil {
				return nil, err
			}
			if err := validateInlinePublication(a, content); err != nil {
				return nil, err
			}
		} else if a.Kind != "FILE" || a.FileName != m.BrowserFile.Name || !browserChecksumMatches(a.Checksum, m.BrowserFile.SHA256) {
			return nil, fail(422, "DOCUMENT_CONTENT_MISMATCH", "上传文件与节点关联文件不一致")
		}
		out.Materials[index].PublishedArtifactID = a.ID
		if err = r.DB.Save(&out).Error; err != nil {
			return nil, err
		}
		return Values{"output": out}, nil
	}
	return nil, fail(404, "MATERIAL_NOT_FOUND", "文档不存在")
}

func (r *Runtime) browserDocumentContent(m DocumentMaterial) (string, error) {
	if m.PublishedArtifactID == "" {
		return "用户关联的本地文件：" + m.Title + "。文件仅保存在用户浏览器，未上传，当前无法读取正文；不要猜测内容。", nil
	}
	if r.ResolveManualArtifact == nil || m.BrowserFile == nil {
		return "", fail(422, "INVALID_ARTIFACT", "文档引用无效")
	}
	a, err := r.ResolveManualArtifact(m.PublishedArtifactID)
	if err != nil {
		return "", err
	}
	if !browserChecksumMatches(a.Checksum, m.BrowserFile.SHA256) {
		return "", fail(409, "DOCUMENT_CHANGED", "已上传文档内容已变化，请重新确认")
	}
	m.ManualArtifact = &a
	m.ContentVersion = a.Version
	return r.manualDocumentContent(m)
}

// Storage uses an algorithm-prefixed checksum; browser metadata uses bare SHA-256.
func browserChecksumMatches(stored, browser string) bool {
	stored = strings.TrimPrefix(stored, "sha256:")
	raw, err := hex.DecodeString(stored)
	return err == nil && len(raw) == 32 && stored == browser
}

func validateInlinePublication(artifact ManualArtifact, content string) error {
	sum := sha256.Sum256([]byte(content))
	if artifact.Kind != "FILE" || !browserChecksumMatches(artifact.Checksum, hex.EncodeToString(sum[:])) {
		return fail(422, "DOCUMENT_CONTENT_MISMATCH", "上传文件与节点文档内容不一致")
	}
	return nil
}

// Browser bytes are immutable by ID: replacing metadata never overwrites a
// snapshot already referenced by another step or confirmation.
func replaceManualDocument(materials []DocumentMaterial, ref MaterialRef, next DocumentMaterial, protected map[string]bool) ([]DocumentMaterial, error) {
	rows := append([]DocumentMaterial(nil), materials...)
	for idx, old := range rows {
		if old.MaterialID != ref.MaterialID {
			continue
		}
		if old.OutputRecordID != ref.OutputRecordID || old.ContentVersion != ref.ContentVersion || old.SupersededBy != "" {
			return nil, fail(409, "MATERIAL_VERSION_CONFLICT", "文档已变化，请重新打开后编辑")
		}
		if old.BrowserFile == nil && (old.ManualArtifact == nil || old.ManualArtifact.Kind != "FILE") {
			return nil, fail(422, "INVALID_ARTIFACT", "仅支持编辑手动添加的文件")
		}
		next.Title, next.MaterialDetails = old.Title, old.MaterialDetails
		next.Selected, next.ExcludedFromNext = old.Selected, old.ExcludedFromNext
		next.Revision = old.Revision
		if protected[old.MaterialID] || old.Referenced {
			if len(rows) >= 64 {
				return nil, fail(422, "TOO_MANY_DOCUMENTS", "文档版本过多")
			}
			next.Revision++
			if next.Revision < 2 {
				next.Revision = 2
			}
			rows[idx].SupersededBy = next.MaterialID
			return append(rows, next), nil
		}
		next.MaterialID, next.PublishedArtifactID = old.MaterialID, old.PublishedArtifactID
		rows[idx] = next
		return rows, nil
	}
	return nil, fail(409, "MATERIAL_VERSION_CONFLICT", "文档已变化，请重新打开后编辑")
}
