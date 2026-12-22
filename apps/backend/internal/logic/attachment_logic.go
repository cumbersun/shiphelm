package logic

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

const maxAttachmentPreviewBytes = 2 << 20

var (
	errAttachmentLimitReached       = fmt.Errorf("attachment limit reached (max %d)", maxEntityAttachmentCount)
	ErrAttachmentNotFound           = errors.New("attachment not found")
	ErrAttachmentPreviewUnsupported = errors.New("attachment preview only supports markdown, HTML, CSV and text files")
	ErrAttachmentSourceNotAllowed   = errors.New("attachment source is not managed by configured storage")
	ErrAttachmentStorageUnavailable = errors.New("attachment storage is not configured")
	ErrAttachmentPreviewTooLarge    = errors.New("attachment is too large to preview")
)

type AttachmentContent struct {
	ID         string
	FileName   string
	MimeType   string
	Body       []byte
	Restricted bool
}

// AttachmentLogic 附件业务逻辑
type AttachmentLogic struct {
	ctx         context.Context
	svcCtx      *svc.ServiceContext
	afterCommit func(func(*LifecycleAPILogic))
}

func NewAttachmentLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AttachmentLogic {
	return &AttachmentLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// List 查询附件列表
func (l *AttachmentLogic) List(req *types.AttachmentsQuery) (*types.AttachmentsPageData, error) {
	if req.EntityType == "" {
		return nil, fmt.Errorf("entityType is required")
	}
	if req.EntityId == "" {
		return nil, fmt.Errorf("entityId is required")
	}
	if req.EntityType == "feedback" {
		page, err := ListFeedbackAttachments(l.ctx, l.svcCtx, req.EntityId, "", req.Page, req.PageSize)
		if err != nil {
			return nil, err
		}
		result := &types.AttachmentsPageData{List: []types.AttachmentData{}, Total: int(page.Total)}
		for _, row := range page.List {
			result.List = append(result.List, types.AttachmentData{Id: row.ID, EntityType: "feedback", EntityId: req.EntityId, FileName: row.FileName, CreatedAt: row.CreatedAt.UTC().Format(time.RFC3339)})
		}
		return result, nil
	}

	page := req.Page
	if page <= 0 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	attachments, total, err := l.svcCtx.AttachmentsModel.FindByEntity(
		l.ctx, req.EntityType, req.EntityId, (page-1)*pageSize, pageSize,
	)
	if err != nil {
		return nil, err
	}

	list := make([]types.AttachmentData, len(attachments))
	for i, a := range attachments {
		list[i] = types.AttachmentData{
			Id:         a.Id,
			EntityType: a.EntityType,
			EntityId:   a.EntityId,
			FileUrl:    a.FileUrl,
			FileName:   a.FileName,
			CreatedAt:  a.CreatedAt.UTC().Format(time.RFC3339),
		}
	}

	return &types.AttachmentsPageData{
		List:  list,
		Total: int(total),
	}, nil
}

// Create 创建附件
func (l *AttachmentLogic) Create(req *types.CreateAttachmentReq) (*types.AttachmentData, error) {
	if req.EntityType == "feedback" {
		return nil, ErrFeedbackAttachmentWriteUnavailable
	}
	if req.EntityType == "" {
		return nil, fmt.Errorf("entityType is required")
	}
	if req.EntityId == "" {
		return nil, fmt.Errorf("entityId is required")
	}
	if req.FileUrl == "" {
		return nil, fmt.Errorf("fileUrl is required")
	}

	logx.WithContext(l.ctx).Infof("[attachment] step=validate entityType=%s entityId=%s", req.EntityType, req.EntityId)

	var bug *model.Bugs
	// 校验实体存在性（仅 bug 类型）
	if req.EntityType == "bug" {
		var err error
		bug, err = l.svcCtx.BugsModel.FindOne(l.ctx, req.EntityId)
		if err != nil {
			if err == model.ErrNotFound {
				return nil, fmt.Errorf("entity not found")
			}
			logx.WithContext(l.ctx).Errorf("[attachment] step=findBug err=%v", err)
			return nil, err
		}
		logx.WithContext(l.ctx).Infof("[attachment] step=findBug ok bug_id=%s requirement_id=%v project_id=%v", bug.Id, bug.RequirementId, bug.ProjectId)
	}

	// 校验附件数量上限
	logx.WithContext(l.ctx).Infof("[attachment] step=countStart")
	count, err := l.svcCtx.AttachmentsModel.CountByEntity(l.ctx, req.EntityType, req.EntityId)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[attachment] step=countFail err=%v", err)
		return nil, err
	}
	logx.WithContext(l.ctx).Infof("[attachment] step=countDone count=%d", count)
	if count >= maxEntityAttachmentCount {
		return nil, errAttachmentLimitReached
	}

	now := time.Now()
	attachment := &model.Attachments{
		Id:         uuid.New().String(),
		EntityType: req.EntityType,
		EntityId:   req.EntityId,
		FileUrl:    req.FileUrl,
		FileName:   req.FileName,
		CreatedAt:  now,
	}

	logx.WithContext(l.ctx).Infof("[attachment] step=insertStart attachment_id=%s file_url=%s", attachment.Id, req.FileUrl)
	if _, err := l.svcCtx.AttachmentsModel.Insert(l.ctx, attachment); err != nil {
		logx.WithContext(l.ctx).Errorf("[attachment] step=insertFail err=%v", err)
		return nil, fmt.Errorf("failed to insert attachment: %w", err)
	}
	logx.WithContext(l.ctx).Infof("[attachment] step=insertDone attachment_id=%s", attachment.Id)

	if bug != nil && l.afterCommit != nil {
		l.afterCommit(func(run *LifecycleAPILogic) {
			NewAttachmentLogic(run.ctx, run.svcCtx).importBugAttachmentToNexus(req, attachment, bug)
		})
	} else {
		l.importBugAttachmentToNexus(req, attachment, bug)
	}

	return &types.AttachmentData{
		Id:         attachment.Id,
		EntityType: attachment.EntityType,
		EntityId:   attachment.EntityId,
		FileUrl:    attachment.FileUrl,
		FileName:   attachment.FileName,
		CreatedAt:  attachment.CreatedAt.UTC().Format(time.RFC3339),
	}, nil
}

// Delete 删除附件
func (l *AttachmentLogic) Delete(id string) error {
	attachment, err := l.svcCtx.AttachmentsModel.FindOne(l.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return fmt.Errorf("attachment not found")
		}
		return err
	}
	if attachment.EntityType == "feedback" {
		return ErrFeedbackAttachmentWriteUnavailable
	}

	return l.svcCtx.AttachmentsModel.Delete(l.ctx, id)
}

// GetContent returns the text body used by the in-app attachment preview.
// The persisted URL is converted back to a managed object key before storage
// access, so this endpoint cannot be used as a generic URL proxy.
func (l *AttachmentLogic) GetContent(id string) (*AttachmentContent, error) {
	return l.GetContentWithSubmission(id, "")
}

func (l *AttachmentLogic) GetContentWithSubmission(id, submissionID string) (*AttachmentContent, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("id is required")
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.AttachmentsModel == nil {
		return nil, ErrAttachmentStorageUnavailable
	}

	attachment, err := l.svcCtx.AttachmentsModel.FindOne(l.ctx, id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrAttachmentNotFound
		}
		return nil, err
	}
	if attachment.EntityType == "feedback" {
		return GetFeedbackAttachmentContent(l.ctx, l.svcCtx, id, submissionID)
	}
	if attachment.EntityType != "requirement" && attachment.EntityType != "bug" && attachment.EntityType != "project" && attachment.EntityType != "project-document" {
		return nil, ErrAttachmentPreviewUnsupported
	}

	fileName, err := attachmentFileNameFromURL(attachment.FileUrl)
	if err != nil {
		return nil, ErrAttachmentSourceNotAllowed
	}
	var mimeType string
	switch strings.ToLower(path.Ext(fileName)) {
	case ".md", ".markdown":
		mimeType = "text/markdown; charset=utf-8"
	case ".html", ".htm":
		mimeType = "text/html; charset=utf-8"
	case ".txt":
		mimeType = "text/plain; charset=utf-8"
	case ".csv":
		mimeType = "text/csv; charset=utf-8"
	default:
		return nil, ErrAttachmentPreviewUnsupported
	}

	body, err := l.readManagedAttachmentObject(attachment)
	if err != nil {
		return nil, err
	}
	if len(body) > maxAttachmentPreviewBytes {
		return nil, ErrAttachmentPreviewTooLarge
	}
	return &AttachmentContent{
		ID:       attachment.Id,
		FileName: attachmentDisplayFileName(attachment, fileName),
		MimeType: mimeType,
		Body:     body,
	}, nil
}

func (l *AttachmentLogic) readManagedAttachmentObject(attachment *model.Attachments) ([]byte, error) {
	fileURL := attachment.FileUrl
	var objectErr error
	if attachment.EntityType == stakeholderDocumentEntityType {
		// The two backends may share the same public URL template.
		// Prefer the project-document upload backend, with fallback for existing ImageBed records.
		body, err := l.readAttachmentFromObjectStorage(fileURL)
		if err == nil || l.ctx.Err() != nil {
			return body, err
		}
		objectErr = err
	}

	if l.svcCtx.ImageBed != nil {
		template := l.svcCtx.ConfPtr().ImageBedPublicURLTemplate()
		if key, err := storage.ObjectKeyFromPublicURL(fileURL, template); err == nil {
			body, err := l.svcCtx.ImageBed.GetObject(l.ctx, key)
			if err == nil || objectErr == nil || errors.Is(objectErr, ErrAttachmentSourceNotAllowed) {
				return body, err
			}
		}
	}
	if objectErr != nil {
		return nil, objectErr
	}
	return l.readAttachmentFromObjectStorage(fileURL)
}

func (l *AttachmentLogic) readAttachmentFromObjectStorage(fileURL string) ([]byte, error) {
	cfg := l.svcCtx.Conf().ObjectStorage
	template, err := buildObjectStoragePublicURL(cfg, "{key}")
	if err == nil {
		key, matchErr := storage.ObjectKeyFromPublicURL(fileURL, template)
		if matchErr != nil && strings.EqualFold(strings.TrimSpace(cfg.Provider), "cos") {
			// Older uploads could be recorded with an S3-style URL for a COS bucket.
			legacyTemplate, legacyErr := buildProjectMaterialPublicURL(
				firstNonEmpty(cfg.S3BaseUrl, cfg.BaseURL), cfg.Bucket, cfg.Region, "{key}",
			)
			if legacyErr == nil {
				key, matchErr = storage.ObjectKeyFromPublicURL(fileURL, legacyTemplate)
			}
		}
		if matchErr == nil {
			if l.svcCtx.StorageClient == nil {
				return nil, ErrAttachmentStorageUnavailable
			}
			return l.svcCtx.StorageClient.Get(l.ctx, key)
		}
	}
	return nil, ErrAttachmentSourceNotAllowed
}

func attachmentFileNameFromURL(fileURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(fileURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid attachment url")
	}
	fileName, err := url.PathUnescape(path.Base(parsed.Path))
	if err != nil || fileName == "" || fileName == "." || fileName == "/" {
		return "", fmt.Errorf("invalid attachment file name")
	}
	return fileName, nil
}

func (l *AttachmentLogic) importBugAttachmentToNexus(req *types.CreateAttachmentReq, attachment *model.Attachments, bug *model.Bugs) {
	if l == nil || l.svcCtx == nil || req == nil || attachment == nil || bug == nil {
		return
	}
	if strings.TrimSpace(req.EntityType) != "bug" {
		return
	}
	if !l.svcCtx.ConfPtr().NexusMaterialUploadEnabled() {
		logx.WithContext(l.ctx).Infof("[attachment/nexus] skip bug attachment import: material upload disabled attachment_id=%s bug_id=%s", attachment.Id, bug.Id)
		return
	}
	if l.svcCtx.NexusClient == nil {
		logx.WithContext(l.ctx).Infof("[attachment/nexus] skip bug attachment import: nexus client missing attachment_id=%s bug_id=%s", attachment.Id, bug.Id)
		return
	}
	fileURL := strings.TrimSpace(req.FileUrl)
	if fileURL == "" {
		return
	}
	links := l.bugAttachmentNexusLinks(bug)
	if len(links) == 0 {
		links = append(links, requirementNexusTicketLink(strings.TrimSpace(bug.Id)))
	}
	spaceID := l.bugAttachmentSpaceID(bug)
	attachmentID := strings.TrimSpace(attachment.Id)
	idempotencyKey := bugAttachmentImportKey(attachmentID, strings.TrimSpace(bug.Id), fileURL)
	jobReq := nexus.CreateMaterialImportJobRequest{
		SpaceID:        spaceID,
		Title:          bugAttachmentTitle(fileURL),
		SourceType:     "url",
		SourceURL:      fileURL,
		Tags:           []string{"aicp", "bug-attachment"},
		Links:          links,
		Context:        nexus.MaterialImportContext{Intent: "attach", Role: "attachment", SlotKey: "bug", Reason: "AICP bug attachment upload"},
		IdempotencyKey: idempotencyKey,
		Provenance: map[string]any{
			"source":       "aicp",
			"entityType":   "bug",
			"attachmentId": attachmentID,
			"bugId":        strings.TrimSpace(bug.Id),
			"bugNo":        strings.TrimSpace(bug.BugNo),
			"fileUrl":      fileURL,
		},
		Confirmation:  map[string]any{"confirmed": true, "source": "aicp"},
		ScanStatus:    "clean",
		CorrelationID: idempotencyKey,
	}
	if bug.RequirementId.Valid && strings.TrimSpace(bug.RequirementId.String) != "" {
		jobReq.Provenance["requirementId"] = strings.TrimSpace(bug.RequirementId.String)
	}
	if bug.ProjectId.Valid && strings.TrimSpace(bug.ProjectId.String) != "" {
		jobReq.Provenance["projectId"] = strings.TrimSpace(bug.ProjectId.String)
	}

	logx.WithContext(l.ctx).Infof("[attachment/nexus] sending import request space_id=%q bug_id=%s bug_no=%s requirement_id=%v project_id=%v links=%+v provenance=%+v",
		spaceID,
		strings.TrimSpace(bug.Id),
		strings.TrimSpace(bug.BugNo),
		bug.RequirementId,
		bug.ProjectId,
		links,
		jobReq.Provenance,
	)

	resp, err := l.svcCtx.NexusClient.ImportMaterial(l.ctx, jobReq)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[attachment/nexus] import bug attachment failed attachment_id=%s bug_id=%s err=%v", attachmentID, bug.Id, err)
		return
	}
	jobID, materialID, status := nexusImportResultSummary(resp)
	logx.WithContext(l.ctx).Infof("[attachment/nexus] import bug attachment accepted attachment_id=%s bug_id=%s bug_no=%s space_id=%s link_external_id=%s job_id=%s material_id=%s status=%s",
		attachmentID,
		strings.TrimSpace(bug.Id),
		strings.TrimSpace(bug.BugNo),
		spaceID,
		bugAttachmentLinkExternalID(links),
		jobID,
		materialID,
		status,
	)
}

func nexusImportResultSummary(resp *nexus.UploadMaterialsResponse) (jobID, materialID, status string) {
	if resp == nil || len(resp.Items) == 0 {
		return "", "", ""
	}
	item := resp.Items[0]
	status = strings.TrimSpace(item.Status)
	if item.Result != nil {
		jobID = strings.TrimSpace(fmt.Sprint(item.Result["jobId"]))
		materialID = strings.TrimSpace(fmt.Sprint(item.Result["materialId"]))
	}
	return jobID, materialID, status
}

func bugAttachmentLinkExternalID(links []nexus.MaterialImportLink) string {
	if len(links) == 0 {
		return ""
	}
	return strings.TrimSpace(links[0].ExternalID)
}

func (l *AttachmentLogic) bugAttachmentNexusLinks(bug *model.Bugs) []nexus.MaterialImportLink {
	if bug == nil {
		return nil
	}
	if id := strings.TrimSpace(bug.Id); id != "" {
		return []nexus.MaterialImportLink{requirementNexusTicketLink(id)}
	}
	return nil
}

func (l *AttachmentLogic) bugAttachmentSpaceID(bug *model.Bugs) string {
	if l == nil || l.svcCtx == nil || bug == nil {
		return ""
	}
	// F8：Bug 自己就带空间归属，最权威，先看它。本函数写在 bugs.space_id 之前，
	// 只会从项目/业务线/需求三处推断；业务线可留空之后三处可能同时为空，
	// 附件的空间归属就会解析成空串（软失败，不报错但归属丢失）。
	if bug.SpaceId.Valid && strings.TrimSpace(bug.SpaceId.String) != "" {
		return strings.TrimSpace(bug.SpaceId.String)
	}
	if bug.ProjectId.Valid && strings.TrimSpace(bug.ProjectId.String) != "" && l.svcCtx.ProjectsModel != nil {
		spaceID, err := l.svcCtx.ProjectsModel.GetSpaceIDByProjectID(l.ctx, strings.TrimSpace(bug.ProjectId.String))
		if err == nil && strings.TrimSpace(spaceID) != "" {
			return strings.TrimSpace(spaceID)
		}
		if err != nil {
			logx.WithContext(l.ctx).Errorf("[attachment/nexus] resolve project space failed project_id=%s err=%v", bug.ProjectId.String, err)
		}
	}
	if primaryBusinessID := strings.TrimSpace(bug.PrimaryBusinessId); primaryBusinessID != "" && l.svcCtx.SpaceIDQueryRepo != nil {
		spaceID, err := l.svcCtx.SpaceIDQueryRepo.GetSpaceIDByBusinessID(l.ctx, primaryBusinessID)
		if err == nil && strings.TrimSpace(spaceID) != "" {
			return strings.TrimSpace(spaceID)
		}
		if err != nil {
			logx.WithContext(l.ctx).Errorf("[attachment/nexus] resolve business space failed business_id=%s err=%v", primaryBusinessID, err)
		}
	}
	if bug.RequirementId.Valid && strings.TrimSpace(bug.RequirementId.String) != "" && l.svcCtx.RequirementsModel != nil {
		spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, strings.TrimSpace(bug.RequirementId.String))
		if err == nil {
			return strings.TrimSpace(spaceID)
		}
		logx.WithContext(l.ctx).Errorf("[attachment/nexus] resolve requirement space failed requirement_id=%s err=%v", bug.RequirementId.String, err)
	}
	return ""
}

func bugAttachmentTitle(fileURL string) string {
	fileURL = strings.TrimSpace(fileURL)
	if fileURL == "" {
		return "bug-attachment"
	}
	if parsed, err := url.Parse(fileURL); err == nil {
		if name := path.Base(strings.TrimSpace(parsed.Path)); name != "" && name != "." && name != "/" {
			return name
		}
	}
	if name := path.Base(fileURL); name != "" && name != "." && name != "/" {
		return name
	}
	return "bug-attachment"
}

func bugAttachmentImportKey(attachmentID, bugID, fileURL string) string {
	if bugID = strings.TrimSpace(bugID); bugID != "" {
		return "aicp-bug-attachment-" + bugID + "-" + strings.TrimSpace(fileURL)
	}
	if attachmentID = strings.TrimSpace(attachmentID); attachmentID != "" {
		return "aicp-bug-attachment-" + attachmentID
	}
	return "aicp-bug-attachment-" + strings.TrimSpace(fileURL)
}

// Keep the stored URL as the source for content access and MIME checks.
func attachmentDisplayFileName(attachment *model.Attachments, fallback string) string {
	if strings.TrimSpace(attachment.FileName) != "" {
		return attachment.FileName
	}
	return fallback
}
