package repo

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
)

func resolveTaskCompletionArtifactIDs(ctx context.Context, artifactsModel model.TaskArtifactsModel, taskID string, artifactIDs []string) ([]string, error) {
	ids := compactStrings(artifactIDs)
	if len(ids) > 0 {
		return ids, nil
	}
	if artifactsModel == nil || strings.TrimSpace(taskID) == "" {
		return []string{}, nil
	}
	rows, err := artifactsModel.FindActiveByTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		id := strings.TrimSpace(row.Id)
		if id == "" {
			continue
		}
		out = append(out, id)
	}
	return compactStrings(out), nil
}
