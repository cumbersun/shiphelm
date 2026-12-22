package logic

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type ArtifactLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewArtifactLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ArtifactLogic {
	return &ArtifactLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

// ListByWorkItem lists artifacts by work_item_id.
func (l *ArtifactLogic) ListByWorkItem(workItemID, artifactType string) ([]types.ArtifactData, error) {
	if l.svcCtx.TaskArtifactRepo == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	if strings.TrimSpace(workItemID) == "" {
		return nil, fmt.Errorf("workItemId is required")
	}

	records, err := l.svcCtx.TaskArtifactRepo.ListByWorkItem(l.ctx, strings.TrimSpace(workItemID), strings.TrimSpace(artifactType))
	if err != nil {
		return nil, err
	}

	data := make([]types.ArtifactData, 0, len(records))
	for _, r := range records {
		data = append(data, types.ArtifactData{
			ArtifactId:   r.ID,
			TaskId:       r.TaskID,
			FileName:     r.FileName,
			Format:       r.Format,
			MimeType:     r.MimeType,
			Title:        r.Title,
			SizeBytes:    r.SizeBytes,
			CreatedAt:    r.CreatedAt,
			CreatedBy:    r.CreatedBy,
			ArtifactType: r.ArtifactType,
		})
	}
	return data, nil
}

// GetContent retrieves artifact content by artifact_id.
//
// REQ-3732 8.1a：读正文前先判当前用户看不看得到这份产物。
// 在此之前这里一行判定都没有——之所以没出事，只是因为路由权限那层
// 把非系统管理员整个挡在外面（permission_items 里根本没有这条路由）。
// 本期要给 Agent 侧放开这条路由的权限，判定必须先补上，顺序不能反。
func (l *ArtifactLogic) GetContent(artifactID string) (repo.ArtifactRecord, []byte, error) {
	if l.svcCtx.TaskArtifactRepo == nil || l.svcCtx.StorageClient == nil {
		return repo.ArtifactRecord{}, nil, repo.ErrTaskRepositoryNotConfigured
	}
	if strings.TrimSpace(artifactID) == "" {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact_id is required")
	}

	record, err := l.svcCtx.TaskArtifactRepo.Find(l.ctx, strings.TrimSpace(artifactID))
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if err := l.ensureReadable(record); err != nil {
		return repo.ArtifactRecord{}, nil, err
	}

	body, err := l.svcCtx.StorageClient.Get(l.ctx, record.ObjectKey)
	return record, body, err
}

// ensureReadable keeps standalone Mission document checks mandatory; the
// legacy Nacos visibility switch only applies to requirement-owned content.
//
// Mission ownership/dependency failures remain errors. Requirement-parent
// fallback retains its existing compatibility policy.
func (l *ArtifactLogic) ensureReadable(record repo.ArtifactRecord) error {
	if scoped, err := enforceMissionArtifactRead(l.ctx, l.svcCtx, record); scoped || err != nil {
		return err
	}
	if !l.svcCtx.Conf().Artifact.ResolvedEnforceContentVisibility() {
		return nil
	}
	err := ensureArtifactParentReadable(l.ctx, l.svcCtx, NewLifecycleAPILogic(l.ctx, l.svcCtx), record)
	if err == nil {
		return nil
	}
	if IsArtifactVisibilityRejection(err) {
		return err
	}
	logx.WithContext(l.ctx).Errorf("[artifact] visibility check failed, allowing read: artifact_id=%s err=%v", record.ID, err)
	return nil
}
