package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrFeedbackTransactionRequired = errors.New("feedback write requires a shared database transaction")
	ErrFeedbackVersionConflict     = errors.New("feedback version conflict")
)

type FeedbackTicketRecord struct {
	TerminatedAt         *time.Time `gorm:"column:terminated_at"`
	TerminatedDurationMS int64      `gorm:"column:terminated_duration_ms"`
	DeletedAt            *time.Time `gorm:"column:deleted_at"`
	DeletedBy            *string    `gorm:"column:deleted_by"`
	FeedbackSource       *string    `gorm:"column:feedback_source"`
	ProcessingGeneration int64      `gorm:"column:processing_generation"`
	ProcessingSubmitted  bool       `gorm:"column:processing_submitted"`
	ID                   string     `gorm:"column:id;primaryKey"`
	FeedbackNo           string     `gorm:"column:feedback_no;default:(-)"`
	SpaceID              string     `gorm:"column:space_id"`
	FeedbackType         string     `gorm:"column:feedback_type"`
	Title                string     `gorm:"column:title"`
	Description          string     `gorm:"column:description"`
	BusinessID           *string    `gorm:"column:business_id"`
	Attributes           JSONBytes  `gorm:"column:attributes"`
	UserInfo             JSONBytes  `gorm:"column:user_info"`
	Stage                string     `gorm:"column:stage"`
	CurrentStep          string     `gorm:"column:current_step"`
	IsSuspended          bool       `gorm:"column:is_suspended"`
	SuspendReason        *string    `gorm:"column:suspend_reason"`
	Resolution           *string    `gorm:"column:resolution"`
	NodeData             JSONBytes  `gorm:"column:node_data"`
	NodeResultValidity   JSONBytes  `gorm:"column:node_result_validity"`
	Version              int64      `gorm:"column:version"`
	CycleNo              int        `gorm:"column:cycle_no"`
	NodeAttempt          int        `gorm:"column:node_attempt"`
	CreatedBy            string     `gorm:"column:created_by"`
	UpdatedBy            string     `gorm:"column:updated_by"`
	CreatedAt            time.Time  `gorm:"column:created_at"`
	UpdatedAt            time.Time  `gorm:"column:updated_at"`
	ClosedAt             *time.Time `gorm:"column:closed_at"`
}

func (FeedbackTicketRecord) TableName() string { return "feedback_tickets" }

type FeedbackParticipantRecord struct {
	ID         string     `gorm:"column:id;primaryKey"`
	FeedbackID string     `gorm:"column:feedback_id"`
	RoleCode   string     `gorm:"column:role_code"`
	UserID     string     `gorm:"column:user_id"`
	CreatedBy  string     `gorm:"column:created_by"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	DeletedAt  *time.Time `gorm:"column:deleted_at"`
	DeletedBy  *string    `gorm:"column:deleted_by"`
	Name       *string    `gorm:"->;column:participant_name"`
	AvatarURL  *string    `gorm:"->;column:participant_avatar_url"`
}

func (FeedbackParticipantRecord) TableName() string { return "feedback_participants" }

type FeedbackLinkRecord struct {
	ID            string     `gorm:"column:id;primaryKey"`
	FeedbackID    string     `gorm:"column:feedback_id"`
	RequirementID *string    `gorm:"column:requirement_id"`
	BugID         *string    `gorm:"column:bug_id"`
	Source        string     `gorm:"column:source"`
	CreatedBy     string     `gorm:"column:created_by"`
	CreatedAt     time.Time  `gorm:"column:created_at"`
	DeletedAt     *time.Time `gorm:"column:deleted_at"`
	DeletedBy     *string    `gorm:"column:deleted_by"`
}

func (FeedbackLinkRecord) TableName() string { return "feedback_links" }

type FeedbackSubmissionRecord struct {
	ID               string    `gorm:"column:id;primaryKey"`
	FeedbackID       string    `gorm:"column:feedback_id"`
	ModuleKey        string    `gorm:"column:module_key"`
	Action           string    `gorm:"column:action"`
	SubmittedBy      string    `gorm:"column:submitted_by"`
	SubmittedAt      time.Time `gorm:"column:submitted_at"`
	CycleNo          int       `gorm:"column:cycle_no"`
	NodeAttempt      int       `gorm:"column:node_attempt"`
	SubmittedVersion int64     `gorm:"column:submitted_version"`
	DisplayVersion   int64     `gorm:"column:display_version;->;-:migration"`
	Snapshot         JSONBytes `gorm:"column:snapshot"`
	OperationID      string    `gorm:"column:operation_id"`
}

func (FeedbackSubmissionRecord) TableName() string { return "feedback_node_submissions" }

type FeedbackAttachmentRecord struct {
	ID              string    `gorm:"column:id"`
	StorageObjectID string    `gorm:"column:storage_object_id"`
	ModuleKey       string    `gorm:"column:module_key"`
	FileName        string    `gorm:"column:file_name"`
	SizeBytes       *int64    `gorm:"column:size_bytes"`
	ContentType     *string   `gorm:"column:content_type"`
	CreatedAt       time.Time `gorm:"column:created_at"`
}

type FeedbackAttachmentObjectRecord struct {
	FeedbackAttachmentRecord
	FeedbackID      string     `gorm:"column:feedback_id"`
	DeletedAt       *time.Time `gorm:"column:deleted_at"`
	ObjectKey       string     `gorm:"column:object_key"`
	Provider        string     `gorm:"column:provider"`
	Bucket          string     `gorm:"column:bucket"`
	Region          string     `gorm:"column:region"`
	ObjectStatus    string     `gorm:"column:object_status"`
	ObjectDeletedAt *time.Time `gorm:"column:object_deleted_at"`
}

type FeedbackMutationReceipt struct {
	FeedbackID    string `json:"feedbackId"`
	RequirementID string `json:"requirementId,omitempty"`
	BugID         string `json:"bugId,omitempty"`
	LinkID        string `json:"linkId,omitempty"`
	SubmissionID  string `json:"submissionId,omitempty"`
	AttachmentID  string `json:"attachmentId,omitempty"`
	OperationID   string `json:"operationId"`
	HTTPStatus    int    `json:"httpStatus"`
}

type FeedbackAuditContext struct {
	RecordKind         string                  `json:"recordKind"`
	SchemaVersion      int                     `json:"schemaVersion"`
	SpaceID            string                  `json:"spaceId"`
	OperationID        string                  `json:"operationId"`
	IdempotencyKey     string                  `json:"idempotencyKey"`
	RequestFingerprint string                  `json:"requestFingerprint"`
	VersionBefore      int64                   `json:"versionBefore"`
	VersionAfter       int64                   `json:"versionAfter"`
	Changes            json.RawMessage         `json:"changes"`
	Receipt            FeedbackMutationReceipt `json:"receipt"`
}

type FeedbackReceiptInput struct {
	FeedbackID string
	ActorID    string
	Action     string
	PrevState  JSONBytes
	Context    FeedbackAuditContext
}

type FeedbackRepository interface {
	FindOne(context.Context, string) (*FeedbackTicketRecord, error)
	Lock(context.Context, string) (*FeedbackTicketRecord, error)
	Create(context.Context, *FeedbackTicketRecord) error
	Save(context.Context, *FeedbackTicketRecord, int64) error
	Participants(context.Context, string) ([]FeedbackParticipantRecord, error)
	Links(context.Context, string) ([]FeedbackLinkRecord, error)
	CreateLink(context.Context, *FeedbackLinkRecord) error
	DeleteLink(context.Context, string, string, string) error
	Submissions(context.Context, string, int64, string, int) ([]FeedbackSubmissionRecord, error)
	SubmissionsByIDs(context.Context, string, []string) ([]FeedbackSubmissionRecord, error)
	Attachments(context.Context, string) ([]FeedbackAttachmentRecord, error)
	FindAttachment(context.Context, string) (*FeedbackAttachmentObjectRecord, error)
	ListAttachments(context.Context, string, string, int, int) ([]FeedbackAttachmentRecord, int64, error)
	CreateSubmission(context.Context, *FeedbackSubmissionRecord) error
	FindReceipt(context.Context, string, string) (*FeedbackAuditContext, error)
	AppendReceipt(context.Context, FeedbackReceiptInput) error
}

type sqlFeedbackRepository struct{ db *gorm.DB }

func NewFeedbackRepository(db *gorm.DB) FeedbackRepository {
	if db == nil {
		return nil
	}
	return &sqlFeedbackRepository{db: db}
}

func (r *sqlFeedbackRepository) requireTransaction() error {
	if r == nil || r.db == nil || r.db.Statement == nil {
		return ErrFeedbackTransactionRequired
	}
	if _, ok := r.db.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return ErrFeedbackTransactionRequired
	}
	return nil
}

func (r *sqlFeedbackRepository) FindOne(ctx context.Context, id string) (*FeedbackTicketRecord, error) {
	var row FeedbackTicketRecord
	err := r.db.WithContext(ctx).Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error
	return &row, err
}
func (r *sqlFeedbackRepository) Lock(ctx context.Context, id string) (*FeedbackTicketRecord, error) {
	if err := r.requireTransaction(); err != nil {
		return nil, err
	}
	var row FeedbackTicketRecord
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&row).Error
	return &row, err
}
func (r *sqlFeedbackRepository) Create(ctx context.Context, row *FeedbackTicketRecord) error {
	if err := r.requireTransaction(); err != nil {
		return err
	}
	if row == nil {
		return errors.New("feedback ticket is required")
	}
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	row.Stage = "pending_acceptance"
	row.CurrentStep = "acceptance"
	row.Version = 1
	row.CycleNo = 1
	row.NodeAttempt = 1
	row.IsSuspended = false
	row.SuspendReason = nil
	row.Resolution = nil
	row.ClosedAt = nil
	row.NodeData = JSONBytes("{}")
	row.NodeResultValidity = JSONBytes("{}")
	if len(row.UserInfo) == 0 {
		row.UserInfo = JSONBytes("{}")
	}
	if len(row.Attributes) == 0 {
		row.Attributes = JSONBytes("{}")
	}
	return r.db.WithContext(ctx).Create(row).Error
}
func (r *sqlFeedbackRepository) Save(ctx context.Context, row *FeedbackTicketRecord, expectedVersion int64) error {
	if err := r.requireTransaction(); err != nil {
		return err
	}
	if row == nil || expectedVersion < 1 {
		return ErrFeedbackVersionConflict
	}
	now := time.Now().UTC()
	result := r.db.WithContext(ctx).Model(&FeedbackTicketRecord{}).Where("id = ? AND version = ?", row.ID, expectedVersion).Updates(map[string]any{
		"terminated_at": row.TerminatedAt, "terminated_duration_ms": row.TerminatedDurationMS, "deleted_at": row.DeletedAt, "deleted_by": row.DeletedBy,
		"feedback_source": row.FeedbackSource,
		"title":           row.Title, "description": row.Description, "business_id": row.BusinessID, "user_info": row.UserInfo,
		"attributes": row.Attributes,
		"stage":      row.Stage, "current_step": row.CurrentStep, "is_suspended": row.IsSuspended, "suspend_reason": row.SuspendReason,
		"resolution": row.Resolution, "node_data": row.NodeData, "node_result_validity": row.NodeResultValidity,
		"processing_generation": row.ProcessingGeneration, "processing_submitted": row.ProcessingSubmitted,
		"version": expectedVersion + 1, "cycle_no": row.CycleNo, "node_attempt": row.NodeAttempt, "updated_by": row.UpdatedBy, "updated_at": now, "closed_at": row.ClosedAt,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrFeedbackVersionConflict
	}
	row.Version = expectedVersion + 1
	row.UpdatedAt = now
	return nil
}
func (r *sqlFeedbackRepository) Participants(ctx context.Context, id string) ([]FeedbackParticipantRecord, error) {
	rows := []FeedbackParticipantRecord{}
	err := r.db.WithContext(ctx).Table("feedback_participants AS p").
		Select("p.*, u.username AS participant_name, u.avatar_url AS participant_avatar_url").
		Joins("LEFT JOIN users AS u ON u.id = p.user_id AND u.deleted_at IS NULL").
		Where("p.feedback_id = ? AND p.deleted_at IS NULL", id).Order("p.created_at ASC, p.id ASC").Find(&rows).Error
	return rows, err
}
func (r *sqlFeedbackRepository) Links(ctx context.Context, id string) ([]FeedbackLinkRecord, error) {
	rows := []FeedbackLinkRecord{}
	err := r.db.WithContext(ctx).Where("feedback_id = ? AND deleted_at IS NULL", id).Order("created_at ASC, id ASC").Find(&rows).Error
	return rows, err
}
func (r *sqlFeedbackRepository) CreateLink(ctx context.Context, row *FeedbackLinkRecord) error {
	if err := r.requireTransaction(); err != nil {
		return err
	}
	if row == nil || strings.TrimSpace(row.FeedbackID) == "" || strings.TrimSpace(row.CreatedBy) == "" ||
		(row.RequirementID == nil) == (row.BugID == nil) ||
		(row.RequirementID != nil && strings.TrimSpace(*row.RequirementID) == "") ||
		(row.BugID != nil && strings.TrimSpace(*row.BugID) == "") ||
		(row.Source != "existing" && row.Source != "created") || row.DeletedAt != nil || row.DeletedBy != nil {
		return errors.New("invalid feedback link")
	}
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	return r.db.WithContext(ctx).Create(row).Error
}

func (r *sqlFeedbackRepository) DeleteLink(ctx context.Context, feedbackID, linkID, actor string) error {
	if err := r.requireTransaction(); err != nil {
		return err
	}
	result := r.db.WithContext(ctx).Model(&FeedbackLinkRecord{}).Where("id = ? AND feedback_id = ? AND deleted_at IS NULL", linkID, feedbackID).
		Updates(map[string]any{"deleted_at": time.Now().UTC(), "deleted_by": actor})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
func (r *sqlFeedbackRepository) Submissions(ctx context.Context, id string, beforeVersion int64, beforeID string, limit int) ([]FeedbackSubmissionRecord, error) {
	if limit < 1 || limit > 100 {
		limit = 20
	}
	// Rank the complete immutable submission set before applying the cursor.
	// The ticket version remains the concurrency and pagination key.
	ranked := r.db.WithContext(ctx).Model(&FeedbackSubmissionRecord{}).
		Select("feedback_node_submissions.*, ROW_NUMBER() OVER (ORDER BY submitted_version ASC, id ASC) AS display_version").
		Where("feedback_id = ?", id)
	query := r.db.WithContext(ctx).Table("(?) AS history", ranked)
	if beforeVersion > 0 {
		query = query.Where("submitted_version < ? OR (submitted_version = ? AND id < ?)", beforeVersion, beforeVersion, beforeID)
	}
	rows := []FeedbackSubmissionRecord{}
	err := query.Order("submitted_version DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
func (r *sqlFeedbackRepository) SubmissionsByIDs(ctx context.Context, id string, ids []string) ([]FeedbackSubmissionRecord, error) {
	rows := []FeedbackSubmissionRecord{}
	if len(ids) == 0 {
		return rows, nil
	}
	err := r.db.WithContext(ctx).Where("feedback_id = ? AND id IN ?", id, ids).Find(&rows).Error
	return rows, err
}

func (r *sqlFeedbackRepository) Attachments(ctx context.Context, id string) ([]FeedbackAttachmentRecord, error) {
	rows := []FeedbackAttachmentRecord{}
	err := r.db.WithContext(ctx).Table("attachments AS a").
		Select("a.id, a.storage_object_id, a.module_key, a.file_name, a.created_at, o.size_bytes, o.content_type").
		Joins("JOIN storage_objects AS o ON o.id = a.storage_object_id AND o.status = 'ACTIVE' AND o.deleted_at IS NULL").
		Where("a.entity_type = ? AND a.entity_id = ? AND a.deleted_at IS NULL", "feedback", id).
		Order("a.created_at ASC, a.id ASC").Scan(&rows).Error
	return rows, err
}

func (r *sqlFeedbackRepository) FindAttachment(ctx context.Context, id string) (*FeedbackAttachmentObjectRecord, error) {
	var row FeedbackAttachmentObjectRecord
	err := r.db.WithContext(ctx).Table("attachments AS a").
		Select("a.id, a.entity_id AS feedback_id, a.storage_object_id, a.module_key, a.file_name, a.created_at, a.deleted_at, o.size_bytes, o.content_type, o.object_key, o.provider, o.bucket, COALESCE(o.region, '') AS region, o.status AS object_status, o.deleted_at AS object_deleted_at").
		Joins("JOIN storage_objects AS o ON o.id = a.storage_object_id").
		Where("a.id = ? AND a.entity_type = ?", id, "feedback").Take(&row).Error
	return &row, err
}

func (r *sqlFeedbackRepository) ListAttachments(ctx context.Context, id, module string, offset, limit int) ([]FeedbackAttachmentRecord, int64, error) {
	query := r.db.WithContext(ctx).Table("attachments AS a").
		Joins("JOIN storage_objects AS o ON o.id = a.storage_object_id AND o.status = 'ACTIVE' AND o.deleted_at IS NULL").
		Where("a.entity_type = ? AND a.entity_id = ? AND a.deleted_at IS NULL", "feedback", id)
	if module != "" {
		query = query.Where("a.module_key = ?", module)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []FeedbackAttachmentRecord{}
	err := query.Select("a.id, a.storage_object_id, a.module_key, a.file_name, a.created_at, o.size_bytes, o.content_type").
		Order("a.created_at DESC, a.id DESC").Offset(offset).Limit(limit).Scan(&rows).Error
	return rows, total, err
}

func (r *sqlFeedbackRepository) CreateSubmission(ctx context.Context, row *FeedbackSubmissionRecord) error {
	if err := r.requireTransaction(); err != nil {
		return err
	}
	if row == nil {
		return errors.New("feedback submission is required")
	}
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	row.SubmittedAt = time.Now().UTC()
	return r.db.WithContext(ctx).Create(row).Error
}
func (r *sqlFeedbackRepository) FindReceipt(ctx context.Context, actorID, key string) (*FeedbackAuditContext, error) {
	if strings.TrimSpace(actorID) == "" || strings.TrimSpace(key) == "" {
		return nil, errors.New("feedback receipt actor and key are required")
	}
	var row struct {
		ResourceID string    `gorm:"column:resource_id"`
		Context    JSONBytes `gorm:"column:context"`
	}
	err := r.db.WithContext(ctx).Table("audit_logs").Where("resource_type = ? AND actor_id = ? AND context ->> 'recordKind' = ? AND context ->> 'idempotencyKey' = ?", "FEEDBACK", actorID, "feedback_mutation", key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result FeedbackAuditContext
	if err := json.Unmarshal(row.Context, &result); err != nil {
		return nil, err
	}
	if result.RecordKind != "feedback_mutation" || result.SchemaVersion != 1 || result.Receipt.FeedbackID != row.ResourceID {
		return nil, errors.New("invalid feedback receipt")
	}
	return &result, nil
}
func (r *sqlFeedbackRepository) AppendReceipt(ctx context.Context, input FeedbackReceiptInput) error {
	if err := r.requireTransaction(); err != nil {
		return err
	}
	if input.ActorID == "" || input.FeedbackID == "" || input.Action == "" || strings.TrimSpace(input.Context.IdempotencyKey) == "" || input.Context.RequestFingerprint == "" || input.Context.OperationID == "" || input.Context.Receipt.FeedbackID != input.FeedbackID || input.Context.Receipt.OperationID != input.Context.OperationID {
		return errors.New("invalid feedback audit receipt")
	}
	input.Context.RecordKind = "feedback_mutation"
	input.Context.SchemaVersion = 1
	if len(input.Context.Changes) == 0 {
		input.Context.Changes = json.RawMessage("{}")
	}
	if len(input.PrevState) == 0 {
		input.PrevState = JSONBytes("{}")
	}
	payload, err := json.Marshal(input.Context)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Table("audit_logs").Create(map[string]any{
		"resource_type": "FEEDBACK", "resource_id": input.FeedbackID, "action_type": input.Action, "actor_id": input.ActorID,
		"prev_state": input.PrevState, "context": JSONBytes(payload), "created_at": time.Now().UTC(),
	}).Error
}
