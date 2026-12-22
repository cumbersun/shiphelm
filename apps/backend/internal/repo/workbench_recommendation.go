package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"gateai_aicp/apps/backend/internal/taskprogress"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"gorm.io/gorm"
)

// Only the public board opts into this path. MCP keeps its existing work-item
// repository and keyset limits. Every projection read uses the bound snapshot.
type BoardRecommendationRepository interface {
	ReadRecommendationSnapshot(context.Context, func(WorkbenchBoardRepository) error) error
	FindBoardRecommendation(context.Context, string, time.Time) (taskprogress.Recommendation, error)
	FindBoardBugProgress(context.Context, []string) (map[string]*taskprogress.BugProgressView, error)
	FindBoardExecutors(context.Context, []string, []string) (map[string][]taskprogress.ExecutorIdentity, error)
}

func (r *workbenchBoardRepository) ReadRecommendationSnapshot(ctx context.Context, read func(WorkbenchBoardRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		bound := *r
		bound.db = tx
		return read(&bound)
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

func (r *workbenchBoardRepository) FindBoardRecommendation(ctx context.Context, userID string, completedSince time.Time) (taskprogress.Recommendation, error) {
	var tasks, bugs []taskprogress.RecommendationCandidate
	err := r.boardItemsQuery(ctx, userID, completedSince).Select(`'task' AS object_type,wi.id::text AS object_id,
		tpc.urgency,COALESCE(NULLIF(wi.extra->'agent_fields'->>'priority',''),NULLIF(r.priority,''),'P3') AS priority,
		wi.planned_end_at AS deadline_at,wi.created_at`).
		Where("tpc.calculation_state='VALID' AND tpc.action_required AND wi.status NOT IN ('completed','skipped')").Scan(&tasks).Error
	if err != nil {
		return taskprogress.Recommendation{}, err
	}
	for i := range tasks {
		tasks[i].DeadlineAt = taskprogress.TaskRecommendationDeadline(tasks[i].DeadlineAt)
	}
	query := r.db.WithContext(ctx).Table("bugs b").Select(`'bug' AS object_type,b.id::text AS object_id,
		b.discovery_phase IN ('prod','canary') AS is_online,c.urgency,c.deadline_at,b.created_at,
		CASE b.severity WHEN 'blocker' THEN 'P0' WHEN 'critical' THEN 'P1' WHEN 'major' THEN 'P2' WHEN 'minor' THEN 'P3' WHEN 'trivial' THEN 'P4' ELSE '' END AS priority`).
		Joins("JOIN bug_progress_current c ON c.bug_id=b.id").
		Where("b.deleted_at IS NULL AND b.status IN ('new','handling','resolved','reopened','suspended') AND c.calculation_state='VALID' AND c.action_required AND c.source_revision=b.progress_revision").
		Where(`EXISTS (SELECT 1 FROM bug_work_items bw JOIN work_items wi ON wi.id=bw.work_item_id
			WHERE bw.bug_id=b.id AND wi.deleted_at IS NULL AND wi.assignee_user_id::text=?)`, userID).
		Where("c.next_handler_user_ids @> to_jsonb(ARRAY[?]::text[])", userID)
	if len(r.excludedSpaceIDs) > 0 {
		query = query.Where("COALESCE("+taskprogress.BugCanonicalSpaceSQL+",'') NOT IN ?", r.excludedSpaceIDs)
	}
	if err := query.Scan(&bugs).Error; err != nil {
		return taskprogress.Recommendation{}, err
	}
	return taskprogress.Recommend(userID, r.excludedSpaceIDs, append(tasks, bugs...)), nil
}

func (r *workbenchBoardRepository) FindBoardBugProgress(ctx context.Context, ids []string) (map[string]*taskprogress.BugProgressView, error) {
	result := map[string]*taskprogress.BugProgressView{}
	if len(ids) == 0 {
		return result, nil
	}
	var rows []struct {
		BugID, Status, ResultID, CalculationState, AbeeProjectionStatus, AbeeCommentID string
		ProgressRevision, SourceRevision                                               int64
		DeletedAt                                                                      *time.Time
		ResultJSON                                                                     []byte `gorm:"column:result_json"`
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT b.id::text AS bug_id,b.status,b.progress_revision,b.deleted_at,
		c.result_id::text,c.source_revision,c.calculation_state,c.result_json,c.abee_projection_status,c.abee_comment_id
		FROM bugs b LEFT JOIN bug_progress_current c ON c.bug_id=b.id WHERE b.id::text IN ?`, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		view := &taskprogress.BugProgressView{ResultID: row.ResultID, AbeeProjectionStatus: row.AbeeProjectionStatus, AbeeCommentID: row.AbeeCommentID, AbeeLocatable: row.AbeeCommentID != ""}
		if len(row.ResultJSON) > 0 {
			if err := json.Unmarshal(row.ResultJSON, &view.Result); err != nil {
				return nil, err
			}
		}
		state := row.CalculationState
		if row.SourceRevision != row.ProgressRevision || row.ResultID == "" {
			state = bugv1.StateUpdating
		}
		if row.Status == "closed" || row.DeletedAt != nil {
			state = bugv1.StateRemoved
		}
		if state != bugv1.StateValid {
			errorCode := view.ErrorCode
			view.Result = bugv1.Result{CalculationState: state, SourceRevision: row.ProgressRevision, NextHandlerUserIDs: []string{}, Urgency: "NONE", ActionCode: "NONE"}
			if state == bugv1.StateDataError {
				view.ErrorCode = errorCode
			}
			if state == bugv1.StateRemoved {
				view.AbeeLocatable = false
			}
		}
		result[row.BugID] = view
	}
	return result, nil
}

func (r *workbenchBoardRepository) FindBoardExecutors(ctx context.Context, taskIDs, bugIDs []string) (map[string][]taskprogress.ExecutorIdentity, error) {
	result := map[string][]taskprogress.ExecutorIdentity{}
	var rows []struct{ ObjectKey, ID, Name, AvatarURL string }
	for _, objectType := range []string{"task", "bug"} {
		ids := taskIDs
		query := r.db.WithContext(ctx).Table("work_items wi").Select(`'task:'||wi.id::text AS object_key,wi.assignee_user_id::text AS id,COALESCE(u.username,'') AS name,COALESCE(u.avatar_url,'') AS avatar_url`)
		if objectType == "bug" {
			ids = bugIDs
			query = query.Select(`'bug:'||bw.bug_id::text AS object_key,wi.assignee_user_id::text AS id,COALESCE(u.username,'') AS name,COALESCE(u.avatar_url,'') AS avatar_url`).Joins("JOIN bug_work_items bw ON bw.work_item_id=wi.id").Where("bw.bug_id::text IN ?", ids)
		} else {
			query = query.Where("wi.id::text IN ?", ids)
		}
		if len(ids) == 0 {
			continue
		}
		rows = nil
		if err := query.Joins("LEFT JOIN users u ON u.id::text=wi.assignee_user_id::text AND u.deleted_at IS NULL").Where("wi.deleted_at IS NULL AND NULLIF(wi.assignee_user_id::text,'') IS NOT NULL").Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.ObjectKey] = append(result[row.ObjectKey], taskprogress.ExecutorIdentity{ID: row.ID, Name: row.Name, AvatarURL: row.AvatarURL})
		}
	}
	return result, nil
}
