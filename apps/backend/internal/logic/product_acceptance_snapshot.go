package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/gorm"
	"strings"
)

type AcceptanceSnapshotAttachmentView struct {
	ID          string `json:"id"`
	FileName    string `json:"fileName"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
	ContentURL  string `json:"contentUrl"`
}
type AcceptanceSnapshotView struct {
	productacceptance.SnapshotMetadata
	Content     json.RawMessage                    `json:"content"`
	BugIDs      []string                           `json:"bugIds"`
	Attachments []AcceptanceSnapshotAttachmentView `json:"attachments"`
	ReadOnly    bool                               `json:"readOnly"`
}

func (s *MissionService) snapshotViewer(requirementIDs ...string) (productacceptance.SnapshotViewer, error) {
	user, err := GetUserIDFromCtx(s.ctx)
	if err != nil || user == "" {
		return productacceptance.SnapshotViewer{}, productacceptance.ErrForbidden
	}
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return productacceptance.SnapshotViewer{}, fmt.Errorf("snapshot database not configured")
	}
	return productacceptance.SnapshotViewer{UserID: user, CanManage: s.canManageAcceptance(requirementIDs...)}, nil
}
func (s *MissionService) AcceptanceReviewContext(req string) (*productacceptance.ReviewContext, error) {
	viewer, err := s.snapshotViewer(req)
	if err != nil {
		return nil, err
	}
	return productacceptance.NewStore(s.svcCtx.DefaultDB).ReviewContext(s.ctx, req, viewer)
}
func (s *MissionService) AcceptanceSnapshots(req string) ([]productacceptance.SnapshotMetadata, error) {
	viewer, err := s.snapshotViewer(req)
	if err != nil {
		return nil, err
	}
	return productacceptance.NewStore(s.svcCtx.DefaultDB).ListSnapshots(s.ctx, req, viewer)
}
func (s *MissionService) authorizedSnapshot(req, id string) (*productacceptance.Snapshot, error) {
	viewer, err := s.snapshotViewer(req)
	if err != nil {
		return nil, err
	}
	return productacceptance.NewStore(s.svcCtx.DefaultDB).ReadSnapshot(s.ctx, req, id, viewer)
}
func (s *MissionService) AcceptanceSnapshot(req, id string) (*AcceptanceSnapshotView, error) {
	row, err := s.authorizedSnapshot(req, id)
	if err != nil {
		return nil, err
	}
	var assets []productacceptance.SnapshotAttachment
	if err := json.Unmarshal(row.Attachments, &assets); err != nil {
		return nil, err
	}
	link := func(attachment string) string {
		return fmt.Sprintf("/api/requirements/%s/acceptance-snapshots/%s/attachments/%s/content", row.RequirementID, row.ID, attachment)
	}
	rewritten, err := productacceptance.RewriteSnapshotContent(row.Content, assets, link)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Report json.RawMessage `json:"report"`
		BugIDs []string        `json:"bugIds"`
	}
	if err := json.Unmarshal(rewritten, &payload); err != nil {
		return nil, err
	}
	if len(payload.Report) == 0 {
		return nil, productacceptance.ErrSnapshotEvidenceUnavailable
	}
	if payload.BugIDs == nil {
		payload.BugIDs = []string{}
	}
	out := &AcceptanceSnapshotView{SnapshotMetadata: row.SnapshotMetadata, Content: payload.Report, BugIDs: payload.BugIDs, Attachments: []AcceptanceSnapshotAttachmentView{}, ReadOnly: true}
	for _, asset := range assets {
		out.Attachments = append(out.Attachments, AcceptanceSnapshotAttachmentView{ID: asset.ID, FileName: asset.FileName, ContentType: asset.ContentType, SizeBytes: asset.SizeBytes, ContentURL: link(asset.ID)})
	}
	return out, nil
}
func (s *MissionService) AcceptanceSnapshotAttachment(req, id, attachment string) (*AttachmentContent, error) {
	row, err := s.authorizedSnapshot(req, id)
	if err != nil {
		return nil, err
	}
	var assets []productacceptance.SnapshotAttachment
	if err := json.Unmarshal(row.Attachments, &assets); err != nil {
		return nil, err
	}
	for _, asset := range assets {
		if asset.ID == attachment {
			return readAcceptanceSnapshotAttachment(s.ctx, s.svcCtx, asset)
		}
	}
	return nil, gorm.ErrRecordNotFound
}
func readAcceptanceSnapshotAttachment(ctx context.Context, s *svc.ServiceContext, asset productacceptance.SnapshotAttachment) (*AttachmentContent, error) {
	if s == nil {
		return nil, ErrAttachmentStorageUnavailable
	}
	cfg := s.ConfPtr()
	var body []byte
	var err error
	switch asset.Kind {
	case "storage":
		if asset.Bucket != cfg.ObjectStorage.Bucket || s.StorageClient == nil {
			return nil, ErrAttachmentStorageUnavailable
		}
		body, err = s.StorageClient.Get(ctx, asset.ObjectKey)
	case "image_bed":
		if asset.Bucket != cfg.ImageBedBucket() || s.ImageBed == nil {
			return nil, ErrAttachmentStorageUnavailable
		}
		body, err = s.ImageBed.GetObject(ctx, asset.ObjectKey)
	default:
		return nil, ErrAttachmentSourceNotAllowed
	}
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(body)
	if int64(len(body)) != asset.SizeBytes || !strings.EqualFold(hex.EncodeToString(digest[:]), strings.TrimPrefix(asset.Checksum, "sha256:")) {
		return nil, productacceptance.ErrSnapshotEvidenceUnavailable
	}
	return &AttachmentContent{ID: asset.ID, FileName: asset.FileName, MimeType: asset.ContentType, Body: body, Restricted: true}, nil
}
