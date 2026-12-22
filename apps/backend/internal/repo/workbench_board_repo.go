package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	platformtypes "gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

var (
	ErrWorkbenchItemNotFound    = errors.New("workbench item not found")
	ErrWorkbenchItemConflict    = errors.New("workbench item was updated")
	ErrWorkbenchMentionNotFound = errors.New("workbench mention not found")
)

// WorkbenchBoardRepository is the state-source adapter for the personal board.
// The board service owns classification and transition rules; this repository
// only reads and writes persisted facts.
type WorkbenchBoardRepository interface {
	Available() bool
	FindBoardItems(ctx context.Context, userID string, completedSince time.Time, filters ...platformtypes.WorkbenchBoardFilter) ([]WorkbenchBoardRow, error)
	FindBoardColumnItems(ctx context.Context, userID string, completedSince time.Time, status string, cursor *WorkbenchBoardCursor, limit int, filters ...platformtypes.WorkbenchBoardFilter) ([]WorkbenchBoardRow, int, error)
	FindBoardRequirementItems(ctx context.Context, userID string, completedSince time.Time, status string, requirementIDs []string, filters ...platformtypes.WorkbenchBoardFilter) ([]WorkbenchBoardRow, error)
	FindTransitionState(ctx context.Context, userID, workItemID string) (WorkbenchTransitionRow, error)
	FindMentions(ctx context.Context, userID string, since time.Time) ([]WorkbenchMentionRow, error)
	MarkMentionRead(ctx context.Context, userID, commentID string, readAt time.Time) error
}

// WorkbenchBoardCursor normally contains the last row's immutable ordering
// tuple. LegacyOffset is accepted for one compatibility page; the service then
// returns a keyset cursor so open tabs upgrade without a forced refresh.
type WorkbenchBoardCursor struct {
	ReferenceDay     time.Time
	ActionRank       int
	UrgencyRank      int
	TaskPriorityRank int
	TargetDate       *time.Time
	CreatedAt        time.Time
	OverdueRank      int
	UnscheduledRank  int
	DistanceDays     int64
	SortDate         *time.Time
	// These aliases remain source-compatible for direct repository callers that
	// predate the v2 workbench cursor. New cursors use only the tuple above + ID.
	RequirementUnlinked bool
	RequirementTitle    string
	RequirementID       string
	SortAt              *time.Time
	ID                  string
	LegacyOffset        *int
}

type workbenchBoardRepository struct {
	db               *gorm.DB
	excludedSpaceIDs []string
}

func NewWorkbenchBoardRepository(db *gorm.DB, excludedSpaceIDs ...string) WorkbenchBoardRepository {
	if db == nil {
		return nil
	}
	normalizedSpaceIDs := make([]string, 0, len(excludedSpaceIDs))
	seenSpaceIDs := make(map[string]struct{}, len(excludedSpaceIDs))
	for _, spaceID := range excludedSpaceIDs {
		spaceID = strings.TrimSpace(spaceID)
		if spaceID == "" {
			continue
		}
		if _, exists := seenSpaceIDs[spaceID]; exists {
			continue
		}
		seenSpaceIDs[spaceID] = struct{}{}
		normalizedSpaceIDs = append(normalizedSpaceIDs, spaceID)
	}
	return &workbenchBoardRepository{db: db, excludedSpaceIDs: normalizedSpaceIDs}
}

func (r *workbenchBoardRepository) Available() bool {
	return r != nil && r.db != nil
}

type WorkbenchBoardRow struct {
	WorkItemNo             *string    `gorm:"column:work_item_no"`
	SpaceID                string     `gorm:"column:space_id"`
	ID                     string     `gorm:"column:id"`
	AssigneeUserIDs        string     `gorm:"column:assignee_user_ids"`
	Title                  string     `gorm:"column:title"`
	WorkItemType           string     `gorm:"column:work_item_type"`
	TaskKind               string     `gorm:"column:task_kind"`
	TaskSubType            string     `gorm:"column:task_sub_type"`
	Status                 string     `gorm:"column:status"`
	AssigneeUserID         *string    `gorm:"column:assignee_user_id"`
	AssigneeName           *string    `gorm:"column:assignee_name"`
	AssigneeAvatarURL      *string    `gorm:"column:assignee_avatar_url"`
	PlannedStartAt         *time.Time `gorm:"column:planned_start_at"`
	PlannedEndAt           *time.Time `gorm:"column:planned_end_at"`
	OverdueHint            bool       `gorm:"column:overdue_hint"`
	CompletedAt            *time.Time `gorm:"column:completed_at"`
	CreatedAt              time.Time  `gorm:"column:created_at"`
	UpdatedAt              time.Time  `gorm:"column:updated_at"`
	RequirementID          *string    `gorm:"column:requirement_id"`
	RequirementTitle       *string    `gorm:"column:requirement_title"`
	RequirementNo          *string    `gorm:"column:requirement_no"`
	RequirementPriority    *string    `gorm:"column:requirement_priority"`
	TaskPriority           string     `gorm:"column:task_priority"`
	RequirementSummary     *string    `gorm:"column:requirement_summary"`
	BugID                  *string    `gorm:"column:bug_id"`
	BugNo                  *string    `gorm:"column:bug_no"`
	BugTitle               *string    `gorm:"column:bug_title"`
	BugStatus              *string    `gorm:"column:bug_status"`
	BugSeverity            *string    `gorm:"column:bug_severity"`
	BugType                *string    `gorm:"column:bug_type"`
	BugClientType          *string    `gorm:"column:bug_client_type"`
	BugDiscoveryMethod     *string    `gorm:"column:bug_discovery_method"`
	BugDiscoveryPhase      *string    `gorm:"column:bug_discovery_phase"`
	BugPrimaryBusinessID   *string    `gorm:"column:bug_primary_business_id"`
	HasMaterials           bool       `gorm:"column:has_materials"`
	SortOverdueRank        int        `gorm:"column:sort_overdue_rank"`
	SortUnscheduledRank    int        `gorm:"column:sort_unscheduled_rank"`
	SortDistanceDays       int64      `gorm:"column:sort_distance_days"`
	SortDate               *time.Time `gorm:"column:sort_date"`
	RequirementCount       int64      `gorm:"column:requirement_count"`
	TotalCount             int64      `gorm:"column:total_count"`
	ProgressResultID       *string    `gorm:"column:progress_result_id"`
	ProgressResultType     *string    `gorm:"column:progress_result_type"`
	ProgressUrgency        *string    `gorm:"column:progress_urgency"`
	ProgressActionRequired bool       `gorm:"column:progress_action_required"`
	ProgressActionCode     *string    `gorm:"column:progress_action_code"`
	ProgressActionText     *string    `gorm:"column:progress_action_text"`
	ProgressReasonText     *string    `gorm:"column:progress_reason_text"`
	ProgressState          *string    `gorm:"column:progress_state"`
	ProgressEvaluatedAt    *time.Time `gorm:"column:progress_evaluated_at"`
	ProgressAbeeStatus     *string    `gorm:"column:progress_abee_status"`
	ProgressAbeeCommentID  *string    `gorm:"column:progress_abee_comment_id"`
	ProgressAbeeLocatable  bool       `gorm:"column:progress_abee_locatable"`
	SortActionRank         int        `gorm:"column:sort_action_rank"`
	SortUrgencyRank        int        `gorm:"column:sort_urgency_rank"`
	SortPriorityRank       int        `gorm:"column:sort_priority_rank"`
	SortTargetDate         *time.Time `gorm:"column:sort_target_date"`
	SortCreatedAt          time.Time  `gorm:"column:sort_created_at"`
}

func (r *workbenchBoardRepository) boardItemsQuery(ctx context.Context, userID string, completedSince time.Time, filters ...platformtypes.WorkbenchBoardFilter) *gorm.DB {
	finalMaterialExists := `EXISTS (
		SELECT 1 FROM task_artifacts ta
		WHERE ta.work_item_id = wi.id::text
		  AND ta.deleted_at IS NULL
		  AND ta.status = 'ACTIVE'
		  AND ta.artifact_type = 'FINAL'
	)`
	query := r.db.WithContext(ctx).
		Table("work_items AS wi").
		Select(`
			wi.id::text AS id,
			wi.title, wi.work_item_no,
			wi.work_item_type,
			COALESCE(wi.task_kind, '') AS task_kind,
			COALESCE(wi.task_sub_type, '') AS task_sub_type,
			CASE
				WHEN wi.work_item_type = 'bug' AND b.status = 'closed' THEN 'completed'
				WHEN wi.status = 'completed' THEN 'completed'
				WHEN ` + finalMaterialExists + ` THEN 'pending_review'
				WHEN wi.status = 'in_progress' THEN 'in_progress'
				ELSE 'pending'
			END AS status,
			wi.assignee_user_id,
			u.username AS assignee_name,
			u.avatar_url AS assignee_avatar_url,
			wi.planned_start_at,
			wi.planned_end_at,
			LOWER(COALESCE(wi.extra ->> 'overdueHint', 'false')) IN ('true', '1') AS overdue_hint,
			CASE
				WHEN wi.work_item_type = 'bug' AND b.status = 'closed' THEN COALESCE(wi.completed_at, b.closed_at)
				ELSE wi.completed_at
			END AS completed_at,
			wi.created_at,
			wi.updated_at,
			COALESCE(r.id::text, br.id::text) AS requirement_id,
			COALESCE(r.title, br.title) AS requirement_title,
			COALESCE(r.requirement_no, br.requirement_no) AS requirement_no,
			COALESCE(r.priority, br.priority) AS requirement_priority,
			COALESCE(NULLIF(wi.extra->'agent_fields'->>'priority', ''), NULLIF(r.priority, ''), NULLIF(br.priority, ''), 'P3') AS task_priority,
			COALESCE(r.summary, br.summary) AS requirement_summary,
			b.id::text AS bug_id,
			b.bug_no AS bug_no,
			b.title AS bug_title,
			b.status AS bug_status,
			b.severity AS bug_severity,
			b.bug_type AS bug_type,
			b.client_type AS bug_client_type,
			b.discovery_method AS bug_discovery_method,
			b.discovery_phase AS bug_discovery_phase,
			b.primary_business_id::text AS bug_primary_business_id,
			` + finalMaterialExists + ` AS has_materials,
			tpc.result_id::text AS progress_result_id, tpc.result_type AS progress_result_type,
			tpc.urgency AS progress_urgency,
			COALESCE(tpc.action_required AND tpc.calculation_state = 'VALID', FALSE) AS progress_action_required,
			tpc.action_code AS progress_action_code, tpc.action_text AS progress_action_text,
			tpc.reason_text AS progress_reason_text, tpc.calculation_state AS progress_state,
			tpc.evaluated_at AS progress_evaluated_at, tpc.abee_projection_status AS progress_abee_status,
			tpc.abee_comment_id AS progress_abee_comment_id, COALESCE(tpc.abee_locatable, FALSE) AS progress_abee_locatable`).
		Joins("LEFT JOIN users u ON u.id::text = wi.assignee_user_id AND u.deleted_at IS NULL").
		Joins("LEFT JOIN requirements r ON wi.work_item_type <> 'bug' AND r.id::text = wi.requirement_id AND r.deleted_at IS NULL").
		Joins("LEFT JOIN bug_work_items bwi ON bwi.work_item_id = wi.id").
		Joins("LEFT JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL").
		Joins("LEFT JOIN requirements br ON br.id = b.requirement_id AND br.deleted_at IS NULL")
	query = query.Joins("LEFT JOIN task_progress_current tpc ON tpc.work_item_id = wi.id AND tpc.next_handler_user_id::text = wi.assignee_user_id")
	if len(r.excludedSpaceIDs) > 0 {
		query = query.
			Joins("LEFT JOIN projects rp ON rp.id = r.project_id AND rp.deleted_at IS NULL").
			Joins("LEFT JOIN projects brp ON brp.id = br.project_id AND brp.deleted_at IS NULL").
			Joins("LEFT JOIN projects bp ON bp.id = b.project_id AND bp.deleted_at IS NULL").
			Where("COALESCE(b.space_id::text, bp.space_id::text, brp.space_id::text, rp.space_id::text, '') NOT IN ?", r.excludedSpaceIDs)
	}
	if len(filters) > 0 {
		filter := filters[0]
		if filter.CurrentStageOnly {
			query = r.currentStageQuery(query, userID, finalMaterialExists)
		}
		day := filter.FilterReferenceDay.Format("2006-01-02")
		switch filter.QuickFilter {
		case platformtypes.WorkbenchQuickFilterUnscheduled:
			query = query.Where("wi.planned_start_at IS NULL AND wi.planned_end_at IS NULL")
		case platformtypes.WorkbenchQuickFilterOverdue:
			query = query.Where("wi.status <> 'completed'").Where("(LOWER(COALESCE(wi.extra ->> 'overdueHint', 'false')) IN ('true', '1') OR (COALESCE(wi.planned_end_at, wi.planned_start_at) AT TIME ZONE 'Asia/Shanghai')::date < ?::date)", day)
		case platformtypes.WorkbenchQuickFilterDueToday:
			query = query.Where("(wi.planned_end_at AT TIME ZONE 'Asia/Shanghai')::date = ?::date", day)
		case platformtypes.WorkbenchQuickFilterStartsToday:
			query = query.Where("(wi.planned_start_at AT TIME ZONE 'Asia/Shanghai')::date = ?::date", day)
		}
	}
	return query.
		Where("wi.deleted_at IS NULL").
		// Defects are read once per Bug entity by FindBoardBugs, separately from
		// task rows, so multiple assignee work items cannot duplicate cards.
		Where("wi.work_item_type <> ?", "bug").
		Where("wi.status <> ?", "skipped").
		Where("wi.assignee_user_id = ?", strings.TrimSpace(userID)).
		// A missing LEFT JOIN row must not turn a deleted requirement's task into an unlinked task.
		Where("NULLIF(BTRIM(wi.requirement_id), '') IS NULL OR r.id IS NOT NULL").
		Where("UPPER(COALESCE(r.status, br.status, '')) <> ?", "TERMINATED").
		Where(`(
			(CASE WHEN wi.work_item_type = 'bug' AND b.status = 'closed' THEN 'completed' ELSE wi.status END) <> 'completed'
			OR COALESCE(wi.completed_at, b.closed_at) >= ?
		)`, completedSince)
}

func (r *workbenchBoardRepository) FindBoardItems(ctx context.Context, userID string, completedSince time.Time, filters ...platformtypes.WorkbenchBoardFilter) ([]WorkbenchBoardRow, error) {
	if !r.Available() || strings.TrimSpace(userID) == "" {
		return []WorkbenchBoardRow{}, nil
	}
	rows := make([]WorkbenchBoardRow, 0)
	err := r.boardItemsQuery(ctx, userID, completedSince, filters...).
		Order("COALESCE(r.title, br.title, '') ASC, wi.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *workbenchBoardRepository) FindBoardColumnItems(ctx context.Context, userID string, completedSince time.Time, status string, cursor *WorkbenchBoardCursor, limit int, filters ...platformtypes.WorkbenchBoardFilter) ([]WorkbenchBoardRow, int, error) {
	if !r.Available() || strings.TrimSpace(userID) == "" || limit <= 0 {
		return []WorkbenchBoardRow{}, 0, nil
	}
	rows := make([]WorkbenchBoardRow, 0, limit)
	referenceDay := completedSince.Add(7 * 24 * time.Hour).UTC().Truncate(24 * time.Hour)
	if len(filters) > 0 && !filters[0].SortReferenceDay.IsZero() {
		referenceDay = filters[0].SortReferenceDay.UTC().Truncate(24 * time.Hour)
	}
	if cursor != nil && !cursor.ReferenceDay.IsZero() {
		referenceDay = cursor.ReferenceDay.UTC().Truncate(24 * time.Hour)
	}
	referenceDayValue := referenceDay.Format("2006-01-02")
	sortTimestampExpression := "CASE WHEN raw_items.work_item_type = 'bug' THEN NULL ELSE COALESCE(raw_items.planned_end_at, raw_items.planned_start_at) END"
	sortDateExpression := "(" + sortTimestampExpression + " AT TIME ZONE 'UTC')::date"
	overdueExpression := "(raw_items.overdue_hint OR (raw_items.work_item_type <> 'bug' AND " + sortTimestampExpression + " IS NOT NULL AND " + sortDateExpression + " < ?::date))"
	actionRankExpression := "CASE WHEN raw_items.progress_action_required THEN 0 ELSE 1 END"
	urgencyRankExpression := "CASE WHEN NOT raw_items.progress_action_required THEN 9 WHEN raw_items.progress_urgency='RED' THEN 0 WHEN raw_items.progress_urgency='YELLOW' THEN 1 WHEN raw_items.progress_urgency='GREEN' THEN 2 ELSE 3 END"
	priorityRankExpression := "CASE WHEN NOT raw_items.progress_action_required THEN 9 WHEN raw_items.task_priority='P0' THEN 0 WHEN raw_items.task_priority='P1' THEN 1 WHEN raw_items.task_priority='P2' THEN 2 ELSE 3 END"
	sortableItems := r.db.WithContext(ctx).
		Table("(?) AS raw_items", r.boardItemsQuery(ctx, userID, completedSince, filters...)).
		Select(`raw_items.*,
			`+actionRankExpression+` AS sort_action_rank,
			`+urgencyRankExpression+` AS sort_urgency_rank,
			`+priorityRankExpression+` AS sort_priority_rank,
			CASE WHEN raw_items.progress_action_required THEN `+sortDateExpression+` ELSE NULL END AS sort_target_date,
			CASE WHEN raw_items.progress_action_required THEN raw_items.created_at ELSE TIMESTAMPTZ '1970-01-01 00:00:00+00' END AS sort_created_at,
			CASE WHEN `+overdueExpression+` THEN 0 ELSE 1 END AS sort_overdue_rank,
			CASE WHEN `+sortTimestampExpression+` IS NULL THEN 1 ELSE 0 END AS sort_unscheduled_rank,
			CASE WHEN `+sortTimestampExpression+` IS NULL THEN 0 ELSE ABS((`+sortDateExpression+` - ?::date)) END AS sort_distance_days,
			`+sortDateExpression+` AS sort_date`, referenceDayValue, referenceDayValue)
	countedItems := r.db.WithContext(ctx).
		Table("(?) AS board_items", sortableItems).
		Select("board_items.*, COUNT(*) OVER(PARTITION BY board_items.requirement_id) AS requirement_count, COUNT(*) OVER() AS total_count").
		Where("board_items.status = ?", strings.TrimSpace(status))
	query := r.db.WithContext(ctx).
		Table("(?) AS board_items", countedItems).
		Select("board_items.*")
	if cursor != nil && cursor.LegacyOffset != nil {
		query = query.Offset(max(*cursor.LegacyOffset, 0))
	} else if cursor != nil {
		targetDate := cursor.TargetDate
		if targetDate == nil {
			infinite, _ := time.Parse("2006-01-02", "9999-12-31")
			targetDate = &infinite
		}
		createdAt := cursor.CreatedAt
		if createdAt.IsZero() {
			createdAt = time.Unix(0, 0).UTC()
		}
		sortDate := cursor.SortDate
		if sortDate == nil {
			sortDate = cursor.SortAt
		}
		if sortDate == nil {
			infinite, _ := time.Parse("2006-01-02", "9999-12-31")
			sortDate = &infinite
		}
		query = query.Where(`ROW(board_items.sort_action_rank, board_items.sort_urgency_rank, board_items.sort_priority_rank,
			COALESCE(board_items.sort_target_date, DATE '9999-12-31'), board_items.sort_created_at,
			board_items.sort_overdue_rank, board_items.sort_unscheduled_rank, board_items.sort_distance_days,
			COALESCE(board_items.sort_date, DATE '9999-12-31'), board_items.id)
			> ROW(?, ?, ?, ?::date, ?, ?, ?, ?, ?::date, ?)`,
			cursor.ActionRank, cursor.UrgencyRank, cursor.TaskPriorityRank, targetDate.Format("2006-01-02"), createdAt,
			cursor.OverdueRank, cursor.UnscheduledRank, cursor.DistanceDays, sortDate.Format("2006-01-02"), cursor.ID)
	}
	query = query.
		Order("board_items.sort_action_rank ASC").
		Order("board_items.sort_urgency_rank ASC").
		Order("board_items.sort_priority_rank ASC").
		Order("board_items.sort_target_date ASC NULLS LAST").
		Order("board_items.sort_created_at ASC").
		Order("board_items.sort_overdue_rank ASC").
		Order("board_items.sort_unscheduled_rank ASC").
		Order("board_items.sort_distance_days ASC").
		Order("board_items.sort_date ASC NULLS LAST").
		Order("board_items.id ASC")
	if err := query.Limit(limit).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	if len(rows) > 0 {
		return rows, int(rows[0].TotalCount), nil
	}
	if cursor == nil {
		return rows, 0, nil
	}
	// A stale or manually supplied cursor can point past the final row. Keep the
	// column count accurate without adding a second query to normal pagination.
	var totalCount int64
	if err := r.db.WithContext(ctx).
		Table("(?) AS board_items", r.boardItemsQuery(ctx, userID, completedSince, filters...)).
		Where("board_items.status = ?", strings.TrimSpace(status)).
		Count(&totalCount).Error; err != nil {
		return nil, 0, err
	}
	return rows, int(totalCount), nil
}

func (r *workbenchBoardRepository) FindBoardRequirementItems(ctx context.Context, userID string, completedSince time.Time, status string, requirementIDs []string, filters ...platformtypes.WorkbenchBoardFilter) ([]WorkbenchBoardRow, error) {
	if !r.Available() || strings.TrimSpace(userID) == "" || len(requirementIDs) == 0 {
		return []WorkbenchBoardRow{}, nil
	}
	uniqueRequirementIDs := make([]string, 0, len(requirementIDs))
	seenRequirementIDs := make(map[string]struct{}, len(requirementIDs))
	for _, requirementID := range requirementIDs {
		requirementID = strings.TrimSpace(requirementID)
		if requirementID == "" {
			continue
		}
		if _, exists := seenRequirementIDs[requirementID]; exists {
			continue
		}
		seenRequirementIDs[requirementID] = struct{}{}
		uniqueRequirementIDs = append(uniqueRequirementIDs, requirementID)
	}
	if len(uniqueRequirementIDs) == 0 {
		return []WorkbenchBoardRow{}, nil
	}
	rows := make([]WorkbenchBoardRow, 0)
	err := r.db.WithContext(ctx).
		Table("(?) AS board_items", r.boardItemsQuery(ctx, userID, completedSince, filters...)).
		Where("board_items.status = ?", strings.TrimSpace(status)).
		Where("board_items.requirement_id IN ?", uniqueRequirementIDs).
		Order("board_items.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

type WorkbenchTransitionRow struct {
	ID           string     `gorm:"column:id"`
	Status       string     `gorm:"column:status"`
	WorkItemType string     `gorm:"column:work_item_type"`
	TaskKind     string     `gorm:"column:task_kind"`
	BugStatus    *string    `gorm:"column:bug_status"`
	UpdatedAt    time.Time  `gorm:"column:updated_at"`
	CompletedAt  *time.Time `gorm:"column:completed_at"`
	HasMaterials bool       `gorm:"column:has_materials"`
}

func (r *workbenchBoardRepository) FindTransitionState(ctx context.Context, userID, workItemID string) (WorkbenchTransitionRow, error) {
	var row WorkbenchTransitionRow
	err := r.db.WithContext(ctx).
		Table("work_items AS wi").
		Select(`wi.id::text AS id, wi.status, wi.work_item_type, COALESCE(wi.task_kind, '') AS task_kind, b.status AS bug_status,
			wi.updated_at, wi.completed_at,
			EXISTS (
				SELECT 1 FROM task_artifacts ta
				WHERE ta.work_item_id = wi.id::text
				  AND ta.deleted_at IS NULL AND ta.status = 'ACTIVE' AND ta.artifact_type = 'FINAL'
			) AS has_materials`).
		Joins("LEFT JOIN bug_work_items bwi ON bwi.work_item_id = wi.id").
		Joins("LEFT JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL").
		Where("wi.id::text = ? AND wi.assignee_user_id = ? AND wi.deleted_at IS NULL", strings.TrimSpace(workItemID), strings.TrimSpace(userID)).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return WorkbenchTransitionRow{}, ErrWorkbenchItemNotFound
	}
	return row, err
}

type WorkbenchMentionRow struct {
	ID               string    `gorm:"column:id"`
	RequirementID    string    `gorm:"column:requirement_id"`
	RequirementTitle string    `gorm:"column:requirement_title"`
	RequirementNo    string    `gorm:"column:requirement_no"`
	Content          string    `gorm:"column:content"`
	CreatedAt        time.Time `gorm:"column:created_at"`
	AuthorID         string    `gorm:"column:author_id"`
	AuthorName       string    `gorm:"column:author_name"`
	AuthorAvatarURL  *string   `gorm:"column:author_avatar_url"`
	ContextLabel     *string   `gorm:"column:context_label"`
	Read             bool      `gorm:"column:read"`
}

func (r *workbenchBoardRepository) FindMentions(ctx context.Context, userID string, since time.Time) ([]WorkbenchMentionRow, error) {
	rows := make([]WorkbenchMentionRow, 0)
	query := r.db.WithContext(ctx).
		Table("requirement_comments AS c").
		Select(`c.id::text AS id, c.entity_id::text AS requirement_id,
			r.title AS requirement_title, r.requirement_no,
			c.content, c.created_at, c.created_by::text AS author_id,
			u.username AS author_name, u.avatar_url AS author_avatar_url,
			COALESCE(p.name, s.name) AS context_label,
			(wmr.comment_id IS NOT NULL) AS read`).
		Joins("JOIN requirements r ON r.id = c.entity_id AND r.deleted_at IS NULL").
		Joins("LEFT JOIN users u ON u.id = c.created_by AND u.deleted_at IS NULL").
		Joins("LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL").
		Joins("LEFT JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL").
		Joins("LEFT JOIN workbench_message_reads wmr ON wmr.comment_id = c.id AND wmr.user_id::text = ?", strings.TrimSpace(userID)).
		Where("c.deleted_at IS NULL AND c.entity_type = 'requirement'").
		Where("c.created_at >= ?", since).
		Where("c.mentioned_user_ids @> ARRAY[?::uuid]", strings.TrimSpace(userID))
	if len(r.excludedSpaceIDs) > 0 {
		query = query.Where("COALESCE(p.space_id::text, '') NOT IN ?", r.excludedSpaceIDs)
	}
	err := query.
		Order("c.created_at DESC, c.id DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *workbenchBoardRepository) MarkMentionRead(ctx context.Context, userID, commentID string, readAt time.Time) error {
	result := r.db.WithContext(ctx).Exec(`
		INSERT INTO workbench_message_reads (user_id, comment_id, read_at)
		SELECT ?::uuid, c.id, ?
		FROM requirement_comments c
		WHERE c.id::text = ?
		  AND c.deleted_at IS NULL
		  AND c.created_at >= ?
		  AND c.mentioned_user_ids @> ARRAY[?::uuid]
		ON CONFLICT (user_id, comment_id) DO UPDATE SET read_at = EXCLUDED.read_at`,
		strings.TrimSpace(userID), readAt, strings.TrimSpace(commentID), readAt.Add(-7*24*time.Hour), strings.TrimSpace(userID))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrWorkbenchMentionNotFound
	}
	return nil
}
