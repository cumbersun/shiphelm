package taskprogress

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/gorm"
)

const (
	TriggerWorkItemFieldChanged      = "WORK_ITEM_FIELD_CHANGED"
	TriggerWorkItemCommentChanged    = "WORK_ITEM_COMMENT_CHANGED"
	TriggerRequirementCommentChanged = "REQUIREMENT_COMMENT_CHANGED"
	TriggerRequirementFieldChanged   = "REQUIREMENT_FIELD_CHANGED"
	TriggerAbeeCommentReplied        = "ABEE_COMMENT_REPLIED"
	TriggerDailyScan                 = "DAILY_SCAN"
	TriggerManualReplay              = "MANUAL_REPLAY"
)

var (
	ErrNotConfigured = errors.New("task progress service is not configured")
	ErrNotFound      = errors.New("task progress work item not found")
	ErrConflict      = errors.New("task progress result conflicts with current generation")
	ErrInvalidResult = errors.New("invalid task progress result")
	ErrForbidden     = errors.New("task progress feedback is forbidden")
)

type Comment struct {
	CommentID       string    `json:"commentId" bson:"id"`
	CommentRevision int64     `json:"commentRevision" bson:"comment_revision"`
	SourceType      string    `json:"sourceType" bson:"-"`
	AuthorUserID    string    `json:"authorUserId" bson:"author.id"`
	AuthorName      string    `json:"authorName" bson:"author.name"`
	Content         string    `json:"content" bson:"content.raw"`
	CreatedAt       time.Time `json:"createdAt" bson:"created_at"`
	UpdatedAt       time.Time `json:"updatedAt" bson:"updated_at"`
}

type RequirementContext struct {
	RequirementID     string     `json:"requirementId" gorm:"column:requirement_id"`
	Title             string     `json:"title" gorm:"column:requirement_title"`
	Description       string     `json:"description" gorm:"column:requirement_description"`
	Status            string     `json:"status" gorm:"column:requirement_status"`
	Priority          string     `json:"priority" gorm:"column:requirement_priority"`
	ExpectedReleaseAt *time.Time `json:"expectedReleaseAt,omitempty" gorm:"column:expected_release_at"`
	ProjectID         string     `json:"projectId,omitempty" gorm:"column:project_id"`
	ProjectName       string     `json:"projectName,omitempty" gorm:"column:project_name"`
}

type WorkItemContext struct {
	WorkspaceID         string              `json:"workspaceId" gorm:"column:workspace_id"`
	Timezone            string              `json:"timezone" gorm:"-"`
	WorkItemID          string              `json:"workItemId" gorm:"column:work_item_id"`
	Title               string              `json:"title" gorm:"column:title"`
	Description         string              `json:"description" gorm:"column:description"`
	CreatedAt           time.Time           `json:"createdAt" gorm:"column:created_at"`
	AssigneeUserID      string              `json:"assigneeUserId" gorm:"column:assignee_user_id"`
	Status              string              `json:"status" gorm:"column:status"`
	TaskKind            string              `json:"taskKind,omitempty" gorm:"column:task_kind"`
	Priority            string              `json:"priority" gorm:"column:priority"`
	PlannedStartAt      *time.Time          `json:"plannedStartAt,omitempty" gorm:"column:planned_start_at"`
	PlannedEndAt        *time.Time          `json:"plannedEndAt,omitempty" gorm:"column:planned_end_at"`
	HasFinalArtifact    bool                `json:"hasFinalArtifact" gorm:"column:has_final_artifact"`
	RequirementID       string              `json:"requirementId,omitempty" gorm:"column:requirement_id"`
	RequirementNodeID   string              `json:"requirementNodeId,omitempty" gorm:"column:requirement_node_id"`
	RequirementNodeName string              `json:"requirementNodeName" gorm:"column:requirement_node_name"`
	Requirement         *RequirementContext `json:"requirement,omitempty" gorm:"-"`
	WorkItemComments    []Comment           `json:"workItemComments" gorm:"-"`
	RequirementComments []Comment           `json:"requirementComments" gorm:"-"`
	EvidenceCommentIDs  []string            `json:"evidenceCommentIds" gorm:"-"`
	RequestedUserID     string              `json:"requestedUserId,omitempty" gorm:"-"`
	IsCurrentAssignee   bool                `json:"isCurrentAssignee" gorm:"-"`
	WorkItemUpdatedAt   time.Time           `json:"workItemUpdatedAt" gorm:"column:work_item_updated_at"`
	FetchedAt           time.Time           `json:"fetchedAt" gorm:"-"`
}

type RequirementBundle struct {
	Requirement        RequirementContext    `json:"requirement"`
	Comments           []Comment             `json:"comments"`
	CandidateWorkItems []RequirementWorkItem `json:"candidateWorkItems"`
	FetchedAt          time.Time             `json:"fetchedAt"`
}

type RequirementWorkItem struct {
	WorkItemID          string     `json:"workItemId" gorm:"column:work_item_id"`
	Title               string     `json:"title" gorm:"column:title"`
	Description         string     `json:"description" gorm:"column:description"`
	Status              string     `json:"status" gorm:"column:status"`
	Priority            string     `json:"priority" gorm:"column:priority"`
	AssigneeUserID      string     `json:"assigneeUserId" gorm:"column:assignee_user_id"`
	RequirementNodeID   string     `json:"requirementNodeId" gorm:"column:requirement_node_id"`
	RequirementNodeName string     `json:"requirementNodeName" gorm:"column:requirement_node_name"`
	PlannedStartAt      *time.Time `json:"plannedStartAt,omitempty" gorm:"column:planned_start_at"`
	PlannedEndAt        *time.Time `json:"plannedEndAt,omitempty" gorm:"column:planned_end_at"`
}

type DailyRefreshItem struct {
	WorkspaceID    string `json:"workspaceId" gorm:"column:workspace_id"`
	WorkItemID     string `json:"workItemId" gorm:"column:work_item_id"`
	RequirementID  string `json:"requirementId,omitempty" gorm:"column:requirement_id"`
	AssigneeUserID string `json:"assigneeUserId" gorm:"column:assignee_user_id"`
}

type DailyRefreshPage struct {
	Items      []DailyRefreshItem `json:"items"`
	NextCursor string             `json:"nextCursor,omitempty"`
	HasMore    bool               `json:"hasMore"`
	LocalDate  string             `json:"localDate"`
}

type ProgressResult struct {
	RuleID             string            `json:"ruleId"`
	RuleVersion        string            `json:"ruleVersion"`
	ResultType         string            `json:"resultType"`
	Urgency            string            `json:"urgency"`
	NextHandlerUserID  string            `json:"nextHandlerUserId"`
	ActionRequired     bool              `json:"actionRequired"`
	ActionCode         string            `json:"actionCode"`
	ActionText         string            `json:"actionText"`
	ActionArgs         map[string]string `json:"actionArgs,omitempty"`
	ReasonText         string            `json:"reasonText"`
	EvidenceCommentIDs []string          `json:"evidenceCommentIds"`
	SemanticHash       string            `json:"semanticHash"`
}

type AbeeCommentIntent struct {
	ShouldWrite bool   `json:"shouldWrite"`
	Reason      string `json:"reason"`
}

type ResultRequest struct {
	WorkspaceID         string            `json:"workspaceId"`
	WorkItemID          string            `json:"workItemId"`
	RequirementID       string            `json:"requirementId,omitempty"`
	CalculationID       string            `json:"calculationId"`
	EngineGeneration    int64             `json:"engineGeneration"`
	ContextFetchedAt    time.Time         `json:"contextFetchedAt"`
	TriggerType         string            `json:"triggerType"`
	TriggerOperation    string            `json:"triggerOperation,omitempty"`
	TriggerLocalDate    string            `json:"triggerLocalDate,omitempty"`
	Result              ProgressResult    `json:"result"`
	AIIndicators        json.RawMessage   `json:"aiIndicators,omitempty"`
	AIResultID          string            `json:"aiResultId,omitempty"`
	AIJobID             string            `json:"aiJobId,omitempty"`
	AIAttemptID         string            `json:"aiAttemptId,omitempty"`
	AIPluginStatus      string            `json:"aiPluginStatus"`
	ContextCompleteness string            `json:"contextCompleteness"`
	AbeeComment         AbeeCommentIntent `json:"abeeComment"`
	EvaluatedAt         time.Time         `json:"evaluatedAt"`
}

type ResultResponse struct {
	ResultID             string `json:"resultId"`
	EngineGeneration     int64  `json:"engineGeneration"`
	Replayed             bool   `json:"replayed"`
	AbeeProjectionStatus string `json:"abeeProjectionStatus"`
	AbeeCommentID        string `json:"abeeCommentId,omitempty"`
	AbeeLocatable        bool   `json:"abeeLocatable"`
}

type FeedbackRequest struct {
	Value *string `json:"value"`
}

type Service struct {
	db             *gorm.DB
	mongoDB        *mongo.Database
	now            func() time.Time
	triggerEnabled bool
	triggerWorker  *TriggerWorker
	abeeWorker     *AbeeWorker
	afterCommit    func(func())
	inTransaction  bool
	bugAbeeEnabled bool
}

func NewService(db *gorm.DB, mongoDB *mongo.Database) *Service {
	return &Service{db: db, mongoDB: mongoDB, now: func() time.Time { return time.Now().UTC() }}
}

// WithTransaction reads targets in the business transaction but defers channel
// submission until commit. A rollback discards the callback and emits no event.
func (service *Service) WithTransaction(db *gorm.DB, afterCommit func(func())) *Service {
	if service == nil {
		return nil
	}
	clone := *service
	clone.db = db
	clone.afterCommit = afterCommit
	clone.inTransaction = true
	return &clone
}

func (service *Service) SetWorkers(trigger *TriggerWorker, abee *AbeeWorker) {
	service.triggerWorker, service.abeeWorker = trigger, abee
}

func (service *Service) Available() bool { return service != nil && service.db != nil }

func (service *Service) GetWorkItemContext(ctx context.Context, workItemID, userID string) (*WorkItemContext, error) {
	if !service.Available() {
		return nil, ErrNotConfigured
	}
	var result WorkItemContext
	err := service.db.WithContext(ctx).Raw(`
		SELECT wi.id::text AS work_item_id, COALESCE(p.space_id::text, '') AS workspace_id,
			wi.title, COALESCE(wi.description, '') AS description, wi.created_at,
			COALESCE(wi.assignee_user_id::text, '') AS assignee_user_id, wi.status,
			COALESCE(wi.task_kind, '') AS task_kind,
			COALESCE(NULLIF(wi.extra->'agent_fields'->>'priority', ''), NULLIF(r.priority, ''), 'P3') AS priority,
			wi.planned_start_at, wi.planned_end_at,
			EXISTS (SELECT 1 FROM task_artifacts ta WHERE ta.work_item_id = wi.id::text AND ta.deleted_at IS NULL AND ta.status = 'ACTIVE' AND ta.artifact_type = 'FINAL') AS has_final_artifact,
			COALESCE(wi.requirement_id::text, '') AS requirement_id,
			COALESCE(wi.requirement_node_id::text, '') AS requirement_node_id,
			COALESCE(rn.title, '') AS requirement_node_name,
			wi.updated_at AS work_item_updated_at,
			COALESCE(r.title, '') AS requirement_title, COALESCE(r.description, '') AS requirement_description,
			COALESCE(r.status, '') AS requirement_status, COALESCE(r.priority, '') AS requirement_priority,
			r.expected_release_at, COALESCE(p.id::text, '') AS project_id, COALESCE(p.name, '') AS project_name
		FROM work_items wi
		JOIN requirements r ON r.id::text = wi.requirement_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'
		LEFT JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id AND rn.requirement_id = r.id AND rn.deleted_at IS NULL
		LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
		WHERE wi.id::text = ? AND wi.deleted_at IS NULL
		AND `+taskProgressWorkItemScopeSQL("wi")+` AND NULLIF(wi.requirement_id, '') IS NOT NULL
		LIMIT 1`, strings.TrimSpace(workItemID)).Scan(&result).Error
	if err != nil {
		return nil, err
	}
	if result.WorkItemID == "" {
		return nil, ErrNotFound
	}
	var requirement RequirementContext
	if result.RequirementID != "" {
		err = service.db.WithContext(ctx).Raw(`SELECT r.id::text AS requirement_id, r.title AS requirement_title,
			COALESCE(r.description, '') AS requirement_description, r.status AS requirement_status,
			r.priority AS requirement_priority, r.expected_release_at,
			COALESCE(p.id::text, '') AS project_id, COALESCE(p.name, '') AS project_name
			FROM requirements r LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
			WHERE r.id::text = ? AND r.deleted_at IS NULL`, result.RequirementID).Scan(&requirement).Error
		if err != nil {
			return nil, err
		}
		result.Requirement = &requirement
	}
	result.Timezone = "Asia/Shanghai"
	result.RequestedUserID = strings.TrimSpace(userID)
	result.IsCurrentAssignee = result.AssigneeUserID != "" && result.AssigneeUserID == result.RequestedUserID
	result.FetchedAt = service.now()
	result.WorkItemComments, err = service.listComments(ctx, "task", result.WorkItemID, "WORK_ITEM_COMMENT")
	if err != nil {
		return nil, err
	}
	if result.RequirementID != "" {
		result.RequirementComments, err = service.listComments(ctx, "requirement", result.RequirementID, "REQUIREMENT_COMMENT")
		if err != nil {
			return nil, err
		}
	}
	for _, comments := range [][]Comment{result.WorkItemComments, result.RequirementComments} {
		for _, comment := range comments {
			result.EvidenceCommentIDs = append(result.EvidenceCommentIDs, comment.CommentID)
		}
	}
	return &result, nil
}

type mongoComment struct {
	ID              string `bson:"id"`
	CommentRevision int64  `bson:"comment_revision"`
	Author          struct {
		ID   string `bson:"id"`
		Name string `bson:"name"`
	} `bson:"author"`
	Content struct {
		Raw string `bson:"raw"`
	} `bson:"content"`
	CreatedAt time.Time `bson:"created_at"`
	UpdatedAt time.Time `bson:"updated_at"`
	Origin    struct {
		Type string `bson:"type"`
	} `bson:"origin"`
}

func (service *Service) listComments(ctx context.Context, objectType, objectID, source string) ([]Comment, error) {
	items := []Comment{}
	if service.mongoDB == nil {
		return items, nil
	}
	cursor, err := service.mongoDB.Collection("activity_comments").Find(ctx, bson.M{
		"object_type": objectType, "object_id": objectID, "item_type": bson.M{"$in": bson.A{"comment", "reply"}},
		"deleted_at": bson.M{"$exists": false}, "origin.type": bson.M{"$nin": bson.A{"task_progress_comment", "task_progress_daily"}},
	}, options.Find().SetSort(bson.D{{Key: "occurred_at", Value: 1}, {Key: "sequence", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	for cursor.Next(ctx) {
		var doc mongoComment
		if err := cursor.Decode(&doc); err != nil {
			return nil, err
		}
		revision := doc.CommentRevision
		if revision < 1 {
			revision = 1
		}
		items = append(items, Comment{CommentID: doc.ID, CommentRevision: revision, SourceType: source, AuthorUserID: doc.Author.ID, AuthorName: doc.Author.Name, Content: doc.Content.Raw, CreatedAt: doc.CreatedAt, UpdatedAt: doc.UpdatedAt})
	}
	return items, cursor.Err()
}

func (service *Service) GetRequirementContext(ctx context.Context, requirementID string) (*RequirementBundle, error) {
	if !service.Available() {
		return nil, ErrNotConfigured
	}
	var requirement RequirementContext
	if err := service.db.WithContext(ctx).Raw(`SELECT r.id::text AS requirement_id, r.title AS requirement_title,
		COALESCE(r.description, '') AS requirement_description, r.status AS requirement_status,
		r.priority AS requirement_priority, r.expected_release_at,
		COALESCE(p.id::text, '') AS project_id, COALESCE(p.name, '') AS project_name
		FROM requirements r LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
		WHERE r.id::text = ? AND r.deleted_at IS NULL AND r.status = 'ACTIVE'`, strings.TrimSpace(requirementID)).Scan(&requirement).Error; err != nil {
		return nil, err
	}
	if requirement.RequirementID == "" {
		return nil, ErrNotFound
	}
	comments, err := service.listComments(ctx, "requirement", requirement.RequirementID, "REQUIREMENT_COMMENT")
	if err != nil {
		return nil, err
	}
	candidates := make([]RequirementWorkItem, 0)
	if err := service.db.WithContext(ctx).Raw(`SELECT wi.id::text AS work_item_id, wi.title,
		COALESCE(wi.description, '') AS description, wi.status,
		COALESCE(NULLIF(wi.extra->'agent_fields'->>'priority', ''), NULLIF(r.priority, ''), 'P3') AS priority,
		COALESCE(wi.assignee_user_id::text, '') AS assignee_user_id,
		COALESCE(wi.requirement_node_id::text, '') AS requirement_node_id,
		COALESCE(rn.title, '') AS requirement_node_name,
		wi.planned_start_at, wi.planned_end_at
		FROM work_items wi
		JOIN requirements r ON r.id::text = wi.requirement_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'
		LEFT JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id AND rn.requirement_id = r.id AND rn.deleted_at IS NULL
		WHERE wi.deleted_at IS NULL AND wi.requirement_id::text = ?
		AND `+taskProgressWorkItemScopeSQL("wi")+`
		AND wi.status NOT IN ('completed', 'skipped')
		ORDER BY wi.created_at, wi.id`, requirement.RequirementID).Scan(&candidates).Error; err != nil {
		return nil, err
	}
	return &RequirementBundle{Requirement: requirement, Comments: comments, CandidateWorkItems: candidates, FetchedAt: service.now()}, nil
}

func (service *Service) DailyRefresh(ctx context.Context, localDate, cursor string, pageSize int) (*DailyRefreshPage, error) {
	if !service.Available() {
		return nil, ErrNotConfigured
	}
	if _, err := time.Parse("2006-01-02", localDate); err != nil {
		return nil, fmt.Errorf("%w: localDate must use YYYY-MM-DD", ErrInvalidResult)
	}
	if pageSize <= 0 {
		pageSize = 100
	}
	if pageSize > 500 {
		pageSize = 500
	}
	items := make([]DailyRefreshItem, 0, pageSize+1)
	// Daily scans exclude review work items; manual replay and context reads retain their broader scope.
	err := service.db.WithContext(ctx).Raw(`SELECT COALESCE(p.space_id::text, '') AS workspace_id, wi.id::text AS work_item_id,
		COALESCE(wi.requirement_id::text, '') AS requirement_id, COALESCE(wi.assignee_user_id::text, '') AS assignee_user_id
		FROM work_items wi
		JOIN requirements r ON r.id::text = wi.requirement_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'
		LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
		WHERE wi.deleted_at IS NULL AND wi.assignee_user_id IS NOT NULL AND wi.status NOT IN ('completed', 'skipped') AND wi.id::text > ?
		AND wi.work_item_type = 'requirement'
		AND p.space_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM task_progress_result_history h WHERE h.work_item_id = wi.id AND h.trigger_type = 'DAILY_SCAN' AND h.trigger_local_date = ?::date)
		ORDER BY wi.id ASC LIMIT ?`, strings.TrimSpace(cursor), localDate, pageSize+1).Scan(&items).Error
	if err != nil {
		return nil, err
	}
	page := &DailyRefreshPage{Items: items, LocalDate: localDate}
	if len(items) > pageSize {
		page.Items = items[:pageSize]
		page.HasMore = true
		page.NextCursor = page.Items[len(page.Items)-1].WorkItemID
	}
	return page, nil
}

func ValidateResultRequest(pathWorkItemID string, request ResultRequest) error {
	if strings.TrimSpace(pathWorkItemID) == "" || request.WorkItemID != strings.TrimSpace(pathWorkItemID) || request.WorkspaceID == "" || request.CalculationID == "" || request.EngineGeneration < 1 || request.ContextFetchedAt.IsZero() || request.EvaluatedAt.IsZero() {
		return fmt.Errorf("%w: missing identity or timing field", ErrInvalidResult)
	}
	if request.Result.RuleID == "" || request.Result.RuleVersion == "" || request.Result.ResultType == "" || request.Result.Urgency == "" || request.Result.NextHandlerUserID == "" || request.Result.ActionCode == "" || request.Result.SemanticHash == "" {
		return fmt.Errorf("%w: incomplete deterministic result", ErrInvalidResult)
	}
	if request.TriggerType == TriggerDailyScan {
		if _, err := time.Parse("2006-01-02", request.TriggerLocalDate); err != nil {
			return fmt.Errorf("%w: daily scan requires local date", ErrInvalidResult)
		}
	}
	if request.AbeeComment.ShouldWrite {
		switch request.TriggerType {
		case TriggerWorkItemCommentChanged, TriggerRequirementCommentChanged, TriggerAbeeCommentReplied, TriggerDailyScan:
		default:
			return fmt.Errorf("%w: trigger cannot create Abee comment", ErrInvalidResult)
		}
		if request.TriggerOperation == "DELETED" || request.TriggerType == TriggerManualReplay {
			return fmt.Errorf("%w: cleanup or replay cannot create Abee comment", ErrInvalidResult)
		}
	}
	return nil
}

type generationDecision int

const (
	generationAdvance generationDecision = iota
	generationReplay
	generationConflict
)

func decideGeneration(current int64, currentCalculationID, currentHash string, incoming int64, incomingCalculationID, incomingHash string) generationDecision {
	if incoming > current {
		return generationAdvance
	}
	if incoming == current && incomingCalculationID == currentCalculationID && incomingHash == currentHash {
		return generationReplay
	}
	return generationConflict
}

type currentResultRow struct {
	ResultID         string `gorm:"column:result_id"`
	CalculationID    string `gorm:"column:calculation_id"`
	RequestHash      string `gorm:"column:request_hash"`
	EngineGeneration int64  `gorm:"column:engine_generation"`
	ProjectionStatus string `gorm:"column:abee_projection_status"`
	AbeeCommentID    string `gorm:"column:abee_comment_id"`
	AbeeLocatable    bool   `gorm:"column:abee_locatable"`
}

func (service *Service) PutResult(ctx context.Context, pathWorkItemID string, request ResultRequest) (*ResultResponse, error) {
	if !service.Available() {
		return nil, ErrNotConfigured
	}
	if err := ValidateResultRequest(pathWorkItemID, request); err != nil {
		return nil, err
	}
	contextValue, err := service.GetWorkItemContext(ctx, request.WorkItemID, request.Result.NextHandlerUserID)
	if err != nil {
		return nil, err
	}
	if err := validateResultTarget(contextValue, request); err != nil {
		return nil, err
	}
	// 幂等键保持原始请求语义，避免评论策略归一化让升级前已接收的请求重试冲突。
	requestHash, err := resultRequestHash(request)
	if err != nil {
		return nil, err
	}
	// 以最新任务类型为准；兼容旧 Data Platform 的 true 意图，保留计算结果但不投递评论。
	if contextValue.TaskKind == "operation" {
		request.AbeeComment = AbeeCommentIntent{ShouldWrite: false, Reason: "OPERATION_TASK_NOT_REQUIRED"}
	}
	if request.AbeeComment.ShouldWrite && service.abeeWorker == nil {
		return nil, ErrNotConfigured
	}
	requestJSON, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	resultID := uuid.NewString()
	response := &ResultResponse{}
	var projection *abeeOutboxRow
	err = service.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current currentResultRow
		queryErr := tx.Raw(`SELECT result_id::text AS result_id, calculation_id, request_hash, engine_generation,
			abee_projection_status, COALESCE(abee_comment_id, '') AS abee_comment_id, abee_locatable
			FROM task_progress_current WHERE work_item_id = ?::uuid FOR UPDATE`, request.WorkItemID).Scan(&current).Error
		if queryErr != nil {
			return queryErr
		}
		if current.ResultID != "" {
			switch decideGeneration(current.EngineGeneration, current.CalculationID, current.RequestHash, request.EngineGeneration, request.CalculationID, requestHash) {
			case generationReplay:
				*response = ResultResponse{ResultID: current.ResultID, EngineGeneration: current.EngineGeneration, Replayed: true, AbeeProjectionStatus: current.ProjectionStatus, AbeeCommentID: current.AbeeCommentID, AbeeLocatable: current.AbeeLocatable}
				if request.AbeeComment.ShouldWrite && current.ProjectionStatus == "PENDING" {
					projection = newAbeeProjection(current.ResultID, request, requestJSON)
				}
				return nil
			case generationConflict:
				return ErrConflict
			}
		}
		resultJSON, _ := json.Marshal(request.Result)
		projectionStatus := "NOT_REQUIRED"
		if request.AbeeComment.ShouldWrite {
			projectionStatus = "PENDING"
		}
		if err := tx.Exec(`INSERT INTO task_progress_result_history
			(id, workspace_id, work_item_id, requirement_id, calculation_id, request_hash, engine_generation,
			 context_fetched_at, trigger_type, trigger_operation, trigger_local_date, rule_version, result_json,
			 ai_indicators_snapshot, ai_result_id, ai_job_id, ai_attempt_id, ai_plugin_status, context_completeness,
			 should_write_abee_comment, abee_comment_reason, semantic_hash, evaluated_at, created_at)
			VALUES (?::uuid, ?::uuid, ?::uuid, NULLIF(?, '')::uuid, ?, ?, ?, ?, ?, ?, NULLIF(?, '')::date, ?, ?::jsonb,
			 NULLIF(?, '')::jsonb, NULLIF(?, '')::uuid, NULLIF(?, '')::uuid, NULLIF(?, '')::uuid, ?, ?, ?, ?, ?, ?, NOW())`,
			resultID, request.WorkspaceID, request.WorkItemID, request.RequirementID, request.CalculationID, requestHash,
			request.EngineGeneration, request.ContextFetchedAt, request.TriggerType, request.TriggerOperation, request.TriggerLocalDate,
			request.Result.RuleVersion, string(resultJSON), string(request.AIIndicators), request.AIResultID, request.AIJobID,
			request.AIAttemptID, request.AIPluginStatus, request.ContextCompleteness, request.AbeeComment.ShouldWrite,
			request.AbeeComment.Reason, request.Result.SemanticHash, request.EvaluatedAt).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO task_progress_current
			(work_item_id, workspace_id, requirement_id, engine_generation, result_id, calculation_id, request_hash,
			 rule_id, result_type, urgency, next_handler_user_id, action_required, action_code, action_text, reason_text,
			 semantic_hash, calculation_state, context_completeness, ai_result_id, ai_job_id, ai_attempt_id, ai_plugin_status,
			 trigger_type, trigger_local_date, evaluated_at, abee_should_write, abee_reason, abee_projection_status, abee_locatable, created_at, updated_at)
			VALUES (?::uuid, ?::uuid, NULLIF(?, '')::uuid, ?, ?::uuid, ?, ?, ?, ?, ?, ?::uuid, ?, ?, ?, ?, ?, 'VALID', ?,
			 NULLIF(?, '')::uuid, NULLIF(?, '')::uuid, NULLIF(?, '')::uuid, ?, ?, NULLIF(?, '')::date, ?, ?, ?, ?, FALSE, NOW(), NOW())
			ON CONFLICT (work_item_id) DO UPDATE SET
			 workspace_id=EXCLUDED.workspace_id, requirement_id=EXCLUDED.requirement_id, engine_generation=EXCLUDED.engine_generation,
			 result_id=EXCLUDED.result_id, calculation_id=EXCLUDED.calculation_id, request_hash=EXCLUDED.request_hash,
			 rule_id=EXCLUDED.rule_id, result_type=EXCLUDED.result_type, urgency=EXCLUDED.urgency,
			 next_handler_user_id=EXCLUDED.next_handler_user_id, action_required=EXCLUDED.action_required,
			 action_code=EXCLUDED.action_code, action_text=EXCLUDED.action_text, reason_text=EXCLUDED.reason_text,
			 semantic_hash=EXCLUDED.semantic_hash, calculation_state=EXCLUDED.calculation_state,
			 context_completeness=EXCLUDED.context_completeness, ai_result_id=EXCLUDED.ai_result_id, ai_job_id=EXCLUDED.ai_job_id,
			 ai_attempt_id=EXCLUDED.ai_attempt_id, ai_plugin_status=EXCLUDED.ai_plugin_status, trigger_type=EXCLUDED.trigger_type,
			 trigger_local_date=EXCLUDED.trigger_local_date, evaluated_at=EXCLUDED.evaluated_at,
			 abee_should_write=EXCLUDED.abee_should_write, abee_reason=EXCLUDED.abee_reason,
			 abee_projection_status=EXCLUDED.abee_projection_status, abee_comment_id=NULL, abee_locatable=FALSE, updated_at=NOW()`,
			request.WorkItemID, request.WorkspaceID, request.RequirementID, request.EngineGeneration, resultID, request.CalculationID,
			requestHash, request.Result.RuleID, request.Result.ResultType, request.Result.Urgency, request.Result.NextHandlerUserID,
			request.Result.ActionRequired, request.Result.ActionCode, request.Result.ActionText, request.Result.ReasonText,
			request.Result.SemanticHash, request.ContextCompleteness, request.AIResultID, request.AIJobID, request.AIAttemptID,
			request.AIPluginStatus, request.TriggerType, request.TriggerLocalDate, request.EvaluatedAt,
			request.AbeeComment.ShouldWrite, request.AbeeComment.Reason, projectionStatus).Error; err != nil {
			return err
		}
		if request.AbeeComment.ShouldWrite {
			projection = newAbeeProjection(resultID, request, requestJSON)
		}
		*response = ResultResponse{ResultID: resultID, EngineGeneration: request.EngineGeneration, AbeeProjectionStatus: projectionStatus}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Computation results and history are business records and remain durable.
	// Abee delivery begins only after that transaction has committed.
	if projection != nil {
		if err := service.abeeWorker.delivery.Dispatch(ctx, *projection); err != nil {
			log.Printf("TaskProgress Abee dispatch result_id=%s: %v", resultID, err)
			return nil, err
		}
	}
	return response, nil
}

func newAbeeProjection(resultID string, request ResultRequest, payload []byte) *abeeOutboxRow {
	originType, originRef := "task_progress_comment", resultID
	if request.TriggerType == TriggerDailyScan {
		originType = "task_progress_daily"
		originRef = request.WorkspaceID + ":" + request.WorkItemID + ":" + request.TriggerLocalDate
	}
	return &abeeOutboxRow{ID: uuid.NewString(), ResultID: resultID, WorkspaceID: request.WorkspaceID,
		WorkItemID: request.WorkItemID, OriginType: originType, OriginRefID: originRef, Payload: append([]byte(nil), payload...)}
}

func validateResultTarget(contextValue *WorkItemContext, request ResultRequest) error {
	if contextValue == nil || contextValue.WorkspaceID != request.WorkspaceID || contextValue.RequirementID != request.RequirementID || !contextValue.IsCurrentAssignee {
		return fmt.Errorf("%w: result target does not match latest work item", ErrInvalidResult)
	}
	if strings.EqualFold(contextValue.Status, "completed") && request.Result.ActionRequired {
		return fmt.Errorf("%w: completed work item cannot require action", ErrInvalidResult)
	}
	// 日扫评论策略依赖最新 taskKind，不能在尚未读取上下文时按紧迫度一刀切校验。
	if request.TriggerType == TriggerDailyScan && contextValue.TaskKind != "operation" {
		shouldWriteDaily := request.Result.ActionRequired && (request.Result.Urgency == "YELLOW" || request.Result.Urgency == "RED")
		if request.AbeeComment.ShouldWrite != shouldWriteDaily {
			return fmt.Errorf("%w: daily Abee intent does not match result urgency", ErrInvalidResult)
		}
	}
	return validateEvidenceIDs(request.Result.EvidenceCommentIDs, contextValue.EvidenceCommentIDs)
}

// resultRequestHash excludes observation timestamps because every durable Job
// retry deliberately fetches the latest context again. The calculation ID and
// all identity, evidence, AI, rule and projection fields remain protected from
// same-generation payload drift.
func resultRequestHash(request ResultRequest) (string, error) {
	request.ContextFetchedAt = time.Time{}
	request.EvaluatedAt = time.Time{}
	data, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	hashBytes := sha256.Sum256(data)
	return hex.EncodeToString(hashBytes[:]), nil
}

func validateEvidenceIDs(evidenceIDs, latestCommentIDs []string) error {
	allowed := make(map[string]struct{}, len(latestCommentIDs))
	for _, id := range latestCommentIDs {
		allowed[id] = struct{}{}
	}
	for _, id := range evidenceIDs {
		if _, exists := allowed[id]; !exists {
			return fmt.Errorf("%w: evidence comment %q is not in latest context", ErrInvalidResult, id)
		}
	}
	return nil
}

// FeedbackByCommentIDs returns only the current viewer's feedback. Keeping the
// viewer-specific value out of Mongo avoids mutating the shared Abee comment
// projection when different assignees view historical comments.
func (service *Service) FeedbackByCommentIDs(ctx context.Context, userID string, commentIDs []string) (map[string]string, error) {
	result := make(map[string]string)
	if !service.Available() || strings.TrimSpace(userID) == "" || len(commentIDs) == 0 {
		return result, nil
	}
	type feedbackRow struct {
		CommentID string `gorm:"column:comment_id"`
		Value     string `gorm:"column:value"`
	}
	rows := make([]feedbackRow, 0, len(commentIDs))
	if err := service.db.WithContext(ctx).Raw(`SELECT comment_id, value FROM task_progress_feedback
		WHERE user_id = ?::uuid AND comment_id IN ?`, strings.TrimSpace(userID), commentIDs).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.CommentID] = row.Value
	}
	return result, nil
}

func (service *Service) PutFeedback(ctx context.Context, commentID, userID string, request FeedbackRequest, bugReadable func(string) error) error {
	if !service.Available() {
		return ErrNotConfigured
	}
	if request.Value != nil && *request.Value != "AGREE" && *request.Value != "DISAGREE" {
		return fmt.Errorf("%w: feedback must be AGREE, DISAGREE or null", ErrInvalidResult)
	}
	if service.mongoDB == nil {
		return ErrNotConfigured
	}
	var locator struct {
		ObjectID   string `bson:"object_id"`
		ObjectType string `bson:"object_type"`
	}
	err := service.mongoDB.Collection("activity_comments").FindOne(ctx, bson.M{"id": strings.TrimSpace(commentID), "deleted_at": nil,
		"$or": bson.A{bson.M{"object_type": "task", "origin.type": bson.M{"$in": bson.A{"task_progress_comment", "task_progress_daily"}}}, bson.M{"object_type": "bug", "origin.type": "bug_progress"}},
	}).Decode(&locator)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return ErrNotFound
		}
		return err
	}
	var count int64
	query := `SELECT COUNT(*) FROM work_items WHERE id::text = ? AND assignee_user_id::text = ? AND deleted_at IS NULL`
	if locator.ObjectType == "bug" {
		if bugReadable == nil {
			return ErrForbidden
		}
		if err := bugReadable(locator.ObjectID); err != nil {
			return err
		}
		query = `SELECT COUNT(*) FROM bug_work_items bw JOIN work_items wi ON wi.id=bw.work_item_id AND wi.deleted_at IS NULL
			JOIN bugs b ON b.id=bw.bug_id AND b.deleted_at IS NULL WHERE bw.bug_id::text=? AND wi.assignee_user_id::text=?`
	}
	if err := service.db.WithContext(ctx).Raw(query, locator.ObjectID, strings.TrimSpace(userID)).Scan(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ErrForbidden
	}
	if request.Value == nil {
		return service.db.WithContext(ctx).Exec(`DELETE FROM task_progress_feedback WHERE comment_id = ? AND user_id = ?::uuid`, commentID, userID).Error
	}
	return service.db.WithContext(ctx).Exec(`INSERT INTO task_progress_feedback (comment_id, user_id, value, created_at, updated_at)
		VALUES (?, ?::uuid, ?, NOW(), NOW()) ON CONFLICT (comment_id, user_id) DO UPDATE SET value=EXCLUDED.value, updated_at=NOW()`, commentID, userID, *request.Value).Error
}
