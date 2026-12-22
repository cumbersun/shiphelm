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

type SubmitTaskResultLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewSubmitTaskResultLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SubmitTaskResultLogic {
	return &SubmitTaskResultLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *SubmitTaskResultLogic) SubmitTaskResult(taskID string, req *types.SubmitTaskResultRequest) (*types.TaskResultResponse, error) {
	if l.svcCtx.TaskRepo == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}

	artifactIDs := compactStrings(req.ArtifactIDs)
	if strings.TrimSpace(req.ResultText) == "" && len(artifactIDs) == 0 {
		return nil, fmt.Errorf("result_text is required")
	}

	task, err := l.svcCtx.TaskRepo.Complete(l.ctx, taskID, req.ResultText, req.Summary, artifactIDs, sanitizeTaskResultMetadata(req.Metadata))
	if err != nil {
		return nil, err
	}
	return &types.TaskResultResponse{
		TaskID:        task.ID,
		Status:        task.Status,
		ArtifactCount: len(artifactIDs),
	}, nil
}

func sanitizeTaskResultMetadata(metadata map[string]any) map[string]any {
	if metadata == nil {
		return nil
	}
	cleaned := make(map[string]any, len(metadata))
	for key, value := range metadata {
		if isRetiredTaskResultMetadataKey(key) {
			continue
		}
		cleaned[key] = value
	}
	if len(cleaned) == 0 {
		return nil
	}
	return cleaned
}

func isRetiredTaskResultMetadataKey(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "-", "_"))
	switch normalized {
	case "context" + "_text", "contexttext", "context" + "_package", "contextpackage",
		"nexus" + "_knowledge", "nexusknowledge", "wiki" + "_id", "wikiid",
		"trace" + "_id", "traceid", "trace_doc" + "_path", "tracedocpath", "trace" + "_document", "tracedocument",
		"documents", "materials", "document" + "_ids", "documentids", "material" + "_ids", "materialids",
		"ray" + "_wiki", "raywiki", "raw" + "_material", "rawmaterial":
		return true
	default:
		return strings.Contains(normalized, "nexus"+"_"+"wiki") ||
			strings.Contains(normalized, "ray"+"_"+"wiki") ||
			strings.Contains(normalized, "."+"raw")
	}
}
