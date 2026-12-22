package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"github.com/google/uuid"
	"path"
	"strings"
)

func acceptanceArtifactObjectKey(base string) string {
	return path.Join(path.Dir(base), uuid.NewString(), path.Base(base))
}

func (s *MissionArtifactService) missionWriteContext(missionID, taskID string, bindCreated bool, artifactIDs ...string) (context.Context, bool, error) {
	if err := s.ensureMissionReadable(missionID); err != nil {
		return s.ctx, false, err
	}
	if s.svcCtx == nil || s.svcCtx.MissionsModel == nil {
		return s.ctx, false, fmt.Errorf("missions model not configured")
	}
	row, err := s.svcCtx.MissionsModel.FindOne(s.ctx, missionID)
	if err != nil {
		return s.ctx, false, err
	}
	if row.TaskType != "acceptance" {
		return s.ctx, false, nil
	}
	capability, err := NewMissionService(s.ctx, s.svcCtx).Acceptance(missionID)
	if err != nil {
		return s.ctx, false, err
	}
	if !capability.CanManageDocuments {
		return s.ctx, false, ErrMissionPermissionDenied
	}
	actor := s.actorUserID()
	artifactID := ""
	if len(artifactIDs) > 0 {
		artifactID = strings.TrimSpace(artifactIDs[0])
	}
	scope := repo.TaskArtifactWriteScope{Authorize: func(ctx context.Context, session sqladapter.ModelSession) error {
		// Same lock order as result/status/assignee mutations. No storage or
		// other network call occurs while these locks are held.
		var mission struct {
			TaskType string `db:"task_type"`
			Status   string `db:"status"`
		}
		if err := session.QueryRowCtx(ctx, &mission, `SELECT task_type,status FROM missions WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, missionID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrMissionPermissionDenied
			}
			return err
		}
		var reviewer string
		if err := session.QueryRowCtx(ctx, &reviewer, `SELECT reviewer_id FROM mission_acceptance_records WHERE mission_id=$1 FOR UPDATE`, missionID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrMissionPermissionDenied
			}
			return err
		}
		if mission.TaskType != "acceptance" || mission.Status == "completed" || mission.Status == "canceled" || actor == "" {
			return ErrMissionPermissionDenied
		}
		if taskID != "" {
			var owner string
			if err := session.QueryRowCtx(ctx, &owner, `SELECT owner_id FROM task_owner_bindings WHERE task_id=$1 AND lower(trim(owner_type))='mission' AND deleted_at IS NULL FOR UPDATE`, taskID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrMissionPermissionDenied
				}
				return err
			}
			if owner != missionID {
				return ErrMissionPermissionDenied
			}
		}
		if artifactID != "" {
			var artifact struct {
				TaskID sql.NullString `db:"task_id"`
			}
			if err := session.QueryRowCtx(ctx, &artifact, `SELECT task_id FROM task_artifacts WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, artifactID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrMissionPermissionDenied
				}
				return err
			}
			if strings.TrimSpace(artifact.TaskID.String) != strings.TrimSpace(taskID) {
				return ErrMissionPermissionDenied
			}
			var owners []struct {
				OwnerType string `db:"owner_type"`
				OwnerID   string `db:"owner_id"`
			}
			if err := session.QueryRowsCtx(ctx, &owners, `SELECT owner_type,owner_id FROM artifacts_owner_bindings WHERE artifact_id=$1 AND deleted_at IS NULL ORDER BY id FOR UPDATE`, artifactID); err != nil {
				return err
			}
			if len(owners) == 0 && taskID == "" {
				return ErrMissionPermissionDenied
			}
			for _, owner := range owners {
				if !strings.EqualFold(strings.TrimSpace(owner.OwnerType), "mission") || owner.OwnerID != missionID {
					return ErrMissionPermissionDenied
				}
			}
		}
		return nil
	}}
	if bindCreated {
		scope.BindCreated = func(ctx context.Context, session sqladapter.ModelSession, id string) error {
			_, err := session.ExecCtx(ctx, `INSERT INTO artifacts_owner_bindings(id,artifact_id,owner_type,owner_id,created_by,updated_by,created_at,updated_at) VALUES ($1,$2,'mission',$3,$4,$4,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, uuid.NewString(), id, missionID, actor)
			return err
		}
	}
	return repo.WithTaskArtifactWriteScope(s.ctx, scope), true, nil
}

func (l *TaskArtifactLogic) artifactRecordMission(record repo.ArtifactRecord) (string, error) {
	var direct string
	if l.svcCtx.ArtifactOwnerBindingModel != nil {
		binding, err := l.svcCtx.ArtifactOwnerBindingModel.FindByArtifactID(l.ctx, record.ID)
		if err != nil && !errors.Is(err, model.ErrArtifactOwnerBindingNotFound) {
			return "", err
		}
		if err == nil && binding != nil && strings.EqualFold(strings.TrimSpace(binding.OwnerType), "mission") {
			if strings.TrimSpace(binding.OwnerID) == "" {
				return "", fmt.Errorf("mission artifact owner missing")
			}
			direct = binding.OwnerID
		}
	}
	taskOwner, err := l.artifactTaskMission(record.TaskID)
	if err != nil {
		return "", err
	}
	if direct != "" && taskOwner != "" && direct != taskOwner {
		return "", ErrMissionPermissionDenied
	}
	if direct != "" {
		return direct, nil
	}
	return taskOwner, nil
}

func (l *TaskArtifactLogic) artifactTaskMission(taskID string) (string, error) {
	if strings.TrimSpace(taskID) == "" || l.svcCtx.TaskOwnerBindingModel == nil {
		return "", nil
	}
	binding, err := l.svcCtx.TaskOwnerBindingModel.FindByTaskID(l.ctx, taskID)
	if errors.Is(err, model.ErrTaskOwnerBindingNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if binding == nil || !strings.EqualFold(strings.TrimSpace(binding.OwnerType), "mission") {
		return "", nil
	}
	if strings.TrimSpace(binding.OwnerID) == "" {
		return "", fmt.Errorf("mission artifact owner missing")
	}
	return binding.OwnerID, nil
}
