package transflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrOperationInProgress = errors.New("translation association operation is in progress")
	ErrOperationSuperseded = errors.New("translation association operation was superseded")
	ErrRelationNotFound    = errors.New("translation association not found")
	ErrSnapshotConflict    = errors.New("translation snapshot has the same version but different content")
)

type Relation struct {
	ID                    string            `gorm:"column:id;type:uuid;primaryKey"`
	RequirementID         string            `gorm:"column:requirement_id;type:uuid;not null;uniqueIndex:uk_requirement_translation_order"`
	TranslationOrderID    string            `gorm:"column:translation_order_id;not null;uniqueIndex:uk_requirement_translation_order"`
	AssociationStatus     AssociationStatus `gorm:"column:association_status;not null"`
	PendingOperation      *string           `gorm:"column:pending_operation"`
	PendingRequestID      *string           `gorm:"column:pending_request_id"`
	PendingStartedAt      *time.Time        `gorm:"column:pending_started_at"`
	TaskTitle             string            `gorm:"column:task_title"`
	TaskTypeCode          string            `gorm:"column:task_type_code"`
	TaskTypeLabel         string            `gorm:"column:task_type_label"`
	StatusCode            string            `gorm:"column:status_code"`
	StatusLabel           string            `gorm:"column:status_label"`
	IsFinal               bool              `gorm:"column:is_final;not null"`
	ExpectedDeadline      *time.Time        `gorm:"column:expected_deadline"`
	CompletedAt           *time.Time        `gorm:"column:completed_at"`
	MCMOwnerUserKey       string            `gorm:"column:mcm_owner_user_key"`
	TranslationCreatorKey string            `gorm:"column:translation_creator_key"`
	DetailURL             string            `gorm:"column:detail_url"`
	TransflowCreatedAt    time.Time         `gorm:"column:transflow_created_at"`
	TransflowUpdatedAt    time.Time         `gorm:"column:transflow_updated_at"`
	LinkedAt              *time.Time        `gorm:"column:linked_at"`
	UnlinkedAt            *time.Time        `gorm:"column:unlinked_at"`
	Extra                 json.RawMessage   `gorm:"column:extra;type:jsonb"`
	CreatedAt             time.Time         `gorm:"column:created_at"`
	UpdatedAt             time.Time         `gorm:"column:updated_at"`
}

func (Relation) TableName() string { return "requirement_translation_orders" }

type Store struct {
	db          *gorm.DB
	allowedHost string
}

func NewStore(db *gorm.DB, allowedHost string) *Store {
	return &Store{db: db, allowedHost: strings.TrimSpace(allowedHost)}
}

func (s *Store) Prewrite(ctx context.Context, requirementID, orderID, operation, requestID string, now time.Time) (*Relation, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("translation store is not configured")
	}
	if operation != OperationLink && operation != OperationUnlink {
		return nil, errors.New("invalid pending operation")
	}
	if strings.TrimSpace(requirementID) == "" || strings.TrimSpace(orderID) == "" || strings.TrimSpace(requestID) == "" {
		return nil, errors.New("requirementId, orderId and requestId are required")
	}
	var result Relation
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		startedAt := now.UTC()
		candidate := Relation{
			ID:                 uuid.NewString(),
			RequirementID:      requirementID,
			TranslationOrderID: orderID,
			AssociationStatus:  AssociationUnknown,
			PendingOperation:   stringPointer(operation),
			PendingRequestID:   stringPointer(requestID),
			PendingStartedAt:   &startedAt,
			Extra:              json.RawMessage(`{}`),
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "requirement_id"}, {Name: "translation_order_id"}},
			DoNothing: true,
		}).Create(&candidate).Error; err != nil {
			return err
		}
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("requirement_id = ? AND translation_order_id = ?", requirementID, orderID).
			First(&result).Error
		if err != nil {
			return err
		} else if result.PendingOperation != nil && *result.PendingOperation != operation {
			return ErrOperationInProgress
		}
		result.PendingOperation = stringPointer(operation)
		result.PendingRequestID = stringPointer(requestID)
		result.PendingStartedAt = &startedAt
		result.UpdatedAt = startedAt
		return tx.Save(&result).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Store) ClearDefinitiveFailure(ctx context.Context, requirementID, orderID, requestID string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row Relation
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("requirement_id = ? AND translation_order_id = ?", requirementID, orderID).
			First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if row.PendingRequestID == nil || *row.PendingRequestID != requestID {
			return nil
		}
		if row.AssociationStatus == AssociationUnknown {
			return tx.Delete(&row).Error
		}
		clearPending(&row)
		return tx.Save(&row).Error
	})
}

func (s *Store) ConfirmOperation(ctx context.Context, requirementID, orderID, operation, requestID string, now time.Time) (*Relation, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("translation store is not configured")
	}
	var result Relation
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("requirement_id = ? AND translation_order_id = ?", requirementID, orderID).
			First(&result).Error; err != nil {
			return err
		}
		if err := confirmPendingRelationOperation(&result, operation, requestID, now); err != nil {
			return err
		}
		return tx.Save(&result).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func confirmPendingRelationOperation(row *Relation, operation, requestID string, now time.Time) error {
	if row == nil || (operation != OperationLink && operation != OperationUnlink) {
		return errors.New("invalid translation association operation")
	}
	if row.PendingOperation == nil || row.PendingRequestID == nil ||
		*row.PendingOperation != operation || *row.PendingRequestID != requestID {
		return ErrOperationSuperseded
	}
	confirmedAt := now.UTC()
	if operation == OperationLink {
		wasActive := row.AssociationStatus == AssociationActive
		row.AssociationStatus = AssociationActive
		if !wasActive || row.LinkedAt == nil {
			row.LinkedAt = &confirmedAt
		}
		row.UnlinkedAt = nil
	} else {
		wasUnlinked := row.AssociationStatus == AssociationUnlinked
		row.AssociationStatus = AssociationUnlinked
		if !wasUnlinked || row.UnlinkedAt == nil {
			row.UnlinkedAt = &confirmedAt
		}
	}
	row.UpdatedAt = confirmedAt
	clearPending(row)
	return nil
}

func (s *Store) UpdateStatus(ctx context.Context, requirementID, orderID, status, statusLabel string, now time.Time) (*Relation, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("translation store is not configured")
	}
	var result Relation
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("requirement_id = ? AND translation_order_id = ?", requirementID, orderID).
			First(&result).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrRelationNotFound
		}
		if err != nil {
			return err
		}
		if err := applyTranslationStatus(&result, status, statusLabel, now); err != nil {
			return err
		}
		return tx.Save(&result).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func applyTranslationStatus(row *Relation, status, statusLabel string, now time.Time) error {
	status = strings.TrimSpace(status)
	statusLabel = strings.TrimSpace(statusLabel)
	if row == nil || !ValidIdentifier(status, 64) || !ValidIdentifier(statusLabel, 128) {
		return errors.New("translation status and statusLabel are required")
	}
	updatedAt := now.UTC().Truncate(time.Millisecond)
	row.StatusCode = status
	row.StatusLabel = statusLabel
	row.IsFinal = InferFinalStatus(status, statusLabel)
	row.TransflowUpdatedAt = updatedAt
	row.UpdatedAt = updatedAt
	return nil
}

type ApplySource string

const (
	SourceProxy    ApplySource = "PROXY"
	SourceCallback ApplySource = "CALLBACK"
)

type ApplyResult string

const (
	ApplyCreated ApplyResult = "CREATED"
	ApplyUpdated ApplyResult = "UPDATED"
	ApplyEqual   ApplyResult = "EQUAL"
	ApplyIgnored ApplyResult = "IGNORED_OLDER"
)

func (s *Store) ApplyTranslationSnapshot(ctx context.Context, snapshot Snapshot, source ApplySource) (ApplyResult, error) {
	return s.applyTranslationSnapshot(ctx, snapshot, source, false)
}

// ApplyTranslationCallbackSnapshot persists an association callback and keeps
// the requirement's translation switch consistent with the active relation.
func (s *Store) ApplyTranslationCallbackSnapshot(ctx context.Context, snapshot Snapshot) (ApplyResult, error) {
	return s.applyTranslationSnapshot(ctx, snapshot, SourceCallback, true)
}

func (s *Store) applyTranslationSnapshot(ctx context.Context, snapshot Snapshot, source ApplySource, enableRequirementTranslation bool) (ApplyResult, error) {
	if s == nil || s.db == nil {
		return "", errors.New("translation store is not configured")
	}
	if err := snapshot.Validate(s.allowedHost); err != nil {
		return "", err
	}
	result := ApplyUpdated
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if enableRequirementTranslation && snapshot.AssociationStatus == AssociationActive {
			if err := tx.Exec(`UPDATE requirements
SET requires_translation = TRUE, updated_at = NOW()
WHERE id = ? AND deleted_at IS NULL AND requires_translation = FALSE`, snapshot.RequirementID).Error; err != nil {
				return err
			}
		}
		candidate := Relation{
			ID:                 uuid.NewString(),
			RequirementID:      snapshot.RequirementID,
			TranslationOrderID: snapshot.OrderID,
			Extra:              json.RawMessage(`{}`),
		}
		applySnapshotToRelation(&candidate, snapshot, source)
		created := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "requirement_id"}, {Name: "translation_order_id"}},
			DoNothing: true,
		}).Create(&candidate)
		if created.Error != nil {
			return created.Error
		}
		if created.RowsAffected == 1 {
			result = ApplyCreated
			return nil
		}

		var row Relation
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("requirement_id = ? AND translation_order_id = ?", snapshot.RequirementID, snapshot.OrderID).
			First(&row).Error
		if err != nil {
			return err
		}
		switch compareSnapshot(row, snapshot, source) {
		case snapshotOlder:
			result = ApplyIgnored
			return nil
		case snapshotConflict:
			return ErrSnapshotConflict
		case snapshotEqual:
			result = ApplyEqual
			if row.PendingOperation != nil && pendingConfirmed(*row.PendingOperation, snapshot.AssociationStatus) {
				clearPending(&row)
				return tx.Save(&row).Error
			}
			return nil
		default:
			applySnapshotToRelation(&row, snapshot, source)
			return tx.Save(&row).Error
		}
	})
	return result, err
}

// ReconcileListItem updates an existing local relation from the requirement
// translation-order list. A nil item means the order is no longer returned for
// that requirement and therefore confirms an unlink. The list contract has no
// source updatedAt, so this path deliberately preserves TransflowUpdatedAt.
func (s *Store) ReconcileListItem(ctx context.Context, requirementID, orderID string, item *ListItem, now time.Time) (*Relation, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("translation store is not configured")
	}
	if !ValidIdentifier(requirementID, 128) || !ValidIdentifier(orderID, 128) {
		return nil, errors.New("requirementId and orderId are required")
	}
	var result Relation
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("requirement_id = ? AND translation_order_id = ?", requirementID, orderID).
			First(&result).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrRelationNotFound
			}
			return err
		}
		if item == nil {
			markTranslationListItemMissing(&result, now)
		} else if err := applyTranslationListItem(&result, *item, now); err != nil {
			return err
		}
		return tx.Save(&result).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func applyTranslationListItem(row *Relation, item ListItem, now time.Time) error {
	mcmOwnerUserKey := userKey(item.MCMOwner)
	creatorUserKey := strings.TrimSpace(item.Creator)
	if row == nil || item.OrderID != row.TranslationOrderID ||
		!ValidIdentifier(item.OrderID, 128) || !ValidIdentifier(item.TaskTitle, 512) ||
		!ValidIdentifier(item.TaskType.Code, 64) || !ValidIdentifier(item.TaskType.Name, 128) ||
		!ValidIdentifier(item.Status.Code, 64) || !ValidIdentifier(item.Status.Name, 128) || item.CreatedAt.IsZero() ||
		(mcmOwnerUserKey != "" && !ValidIdentifier(mcmOwnerUserKey, 128)) ||
		(creatorUserKey != "" && !ValidIdentifier(creatorUserKey, 128)) {
		return errors.New("invalid translation list item")
	}
	updatedAt := now.UTC().Truncate(time.Millisecond)
	if row.AssociationStatus != AssociationActive || row.LinkedAt == nil {
		linkedAt := updatedAt
		row.LinkedAt = &linkedAt
	}
	row.AssociationStatus = AssociationActive
	row.UnlinkedAt = nil
	row.TaskTitle = item.TaskTitle
	row.TaskTypeCode = item.TaskType.Code
	row.TaskTypeLabel = item.TaskType.Name
	row.StatusCode = item.Status.Code
	row.StatusLabel = item.Status.Name
	row.IsFinal = InferFinalStatus(item.Status.Code, item.Status.Name)
	row.ExpectedDeadline = item.ExpectedDeadline
	row.MCMOwnerUserKey = mcmOwnerUserKey
	row.TranslationCreatorKey = creatorUserKey
	row.DetailURL = item.DetailURL
	row.TransflowCreatedAt = item.CreatedAt
	row.UpdatedAt = updatedAt
	if row.PendingOperation != nil && pendingConfirmed(*row.PendingOperation, AssociationActive) {
		clearPending(row)
	}
	return nil
}

func markTranslationListItemMissing(row *Relation, now time.Time) {
	if row == nil {
		return
	}
	updatedAt := now.UTC().Truncate(time.Millisecond)
	if row.AssociationStatus != AssociationUnlinked || row.UnlinkedAt == nil {
		unlinkedAt := updatedAt
		row.UnlinkedAt = &unlinkedAt
	}
	row.AssociationStatus = AssociationUnlinked
	row.UpdatedAt = updatedAt
	if row.PendingOperation != nil && pendingConfirmed(*row.PendingOperation, AssociationUnlinked) {
		clearPending(row)
	}
}

func (s *Store) Find(ctx context.Context, requirementID, orderID string) (*Relation, error) {
	var row Relation
	err := s.db.WithContext(ctx).Where("requirement_id = ? AND translation_order_id = ?", requirementID, orderID).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Store) WithAdvisoryLock(ctx context.Context, lockID int64, run func() error) error {
	if s == nil || s.db == nil {
		return errors.New("translation store is not configured")
	}
	return s.db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
		var acquired bool
		if err := conn.Raw("SELECT pg_try_advisory_lock(?)", lockID).Scan(&acquired).Error; err != nil {
			return err
		}
		if !acquired {
			return nil
		}
		defer func() {
			_ = conn.Exec("SELECT pg_advisory_unlock(?)", lockID).Error
		}()
		return run()
	})
}

// SyncCandidateRequirementIDs scans only requirements with local relations
// that still need reconciliation. The Transflow list API accepts one
// requirementId per request, so the worker paginates by requirement id.
func (s *Store) SyncCandidateRequirementIDs(ctx context.Context, pendingCutoff time.Time, after string, limit int) ([]string, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	var rows []struct {
		RequirementID string `gorm:"column:requirement_id"`
	}
	query := s.db.WithContext(ctx).Table("requirement_translation_orders").
		Distinct("requirement_id").
		Where("(association_status = 'ACTIVE' AND pending_operation IS NULL AND is_final = false) OR (pending_operation IS NOT NULL AND pending_started_at >= ?)", pendingCutoff)
	if after = strings.TrimSpace(after); after != "" {
		query = query.Where("requirement_id > ?", after)
	}
	err := query.Order("requirement_id ASC").Limit(limit).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(rows))
	for _, row := range rows {
		if value := strings.TrimSpace(row.RequirementID); value != "" {
			result = append(result, value)
		}
	}
	return result, nil
}

func (s *Store) RelationsByRequirementID(ctx context.Context, requirementID string) ([]Relation, error) {
	if !ValidIdentifier(requirementID, 128) {
		return nil, errors.New("requirementId is required")
	}
	var rows []Relation
	err := s.db.WithContext(ctx).Where("requirement_id = ?", requirementID).Find(&rows).Error
	return rows, err
}

type snapshotComparison int

const (
	snapshotOlder snapshotComparison = iota
	snapshotNewer
	snapshotEqual
	snapshotConflict
)

func compareSnapshot(row Relation, snapshot Snapshot, source ApplySource) snapshotComparison {
	if row.TransflowUpdatedAt.IsZero() || snapshot.UpdatedAt.After(row.TransflowUpdatedAt) {
		return snapshotNewer
	}
	if snapshot.UpdatedAt.Before(row.TransflowUpdatedAt) {
		return snapshotOlder
	}
	current := snapshotFromRelation(row)
	current.UpdatedAt = snapshot.UpdatedAt
	comparable := snapshot
	if source != SourceCallback {
		current.TaskTypeLabel = ""
		current.StatusLabel = ""
		comparable.TaskTypeLabel = ""
		comparable.StatusLabel = ""
	} else {
		// createdAt is optional in CallbackData. The callback adapter uses
		// updatedAt only for the first insert, so retries compare no createdAt.
		current.Order.CreatedAt = comparable.Order.CreatedAt
	}
	if reflect.DeepEqual(current, comparable) {
		return snapshotEqual
	}
	return snapshotConflict
}

func snapshotFromRelation(row Relation) Snapshot {
	var mcmOwner *OrderUser
	if row.MCMOwnerUserKey != "" {
		mcmOwner = &OrderUser{UserKey: row.MCMOwnerUserKey}
	}
	var creator *OrderUser
	if row.TranslationCreatorKey != "" {
		creator = &OrderUser{UserKey: row.TranslationCreatorKey}
	}
	return Snapshot{
		RequirementID:     row.RequirementID,
		OrderID:           row.TranslationOrderID,
		AssociationStatus: row.AssociationStatus,
		UpdatedAt:         row.TransflowUpdatedAt,
		Order: OrderSnapshot{
			TaskTitle:        row.TaskTitle,
			TaskTypeCode:     row.TaskTypeCode,
			StatusCode:       row.StatusCode,
			ExpectedDeadline: row.ExpectedDeadline,
			CompletedAt:      row.CompletedAt,
			MCMOwner:         mcmOwner,
			Creator:          creator,
			DetailURL:        row.DetailURL,
			CreatedAt:        row.TransflowCreatedAt,
		},
		LinkedAt:      row.LinkedAt,
		UnlinkedAt:    row.UnlinkedAt,
		TaskTypeLabel: row.TaskTypeLabel,
		StatusLabel:   row.StatusLabel,
	}
}

func applySnapshotToRelation(row *Relation, snapshot Snapshot, source ApplySource) {
	row.AssociationStatus = snapshot.AssociationStatus
	row.TaskTitle = snapshot.Order.TaskTitle
	row.TaskTypeCode = snapshot.Order.TaskTypeCode
	row.StatusCode = snapshot.Order.StatusCode
	if source == SourceCallback {
		row.TaskTypeLabel = snapshot.TaskTypeLabel
		row.StatusLabel = snapshot.StatusLabel
	}
	row.IsFinal = InferFinalStatus(snapshot.Order.StatusCode, row.StatusLabel)
	row.ExpectedDeadline = snapshot.Order.ExpectedDeadline
	row.CompletedAt = snapshot.Order.CompletedAt
	row.MCMOwnerUserKey = userKey(snapshot.Order.MCMOwner)
	row.TranslationCreatorKey = userKey(snapshot.Order.Creator)
	row.DetailURL = snapshot.Order.DetailURL
	if source != SourceCallback || row.TransflowCreatedAt.IsZero() {
		row.TransflowCreatedAt = snapshot.Order.CreatedAt
	}
	row.TransflowUpdatedAt = snapshot.UpdatedAt
	row.LinkedAt = snapshot.LinkedAt
	row.UnlinkedAt = snapshot.UnlinkedAt
	if row.PendingOperation != nil && pendingConfirmed(*row.PendingOperation, snapshot.AssociationStatus) {
		clearPending(row)
	}
}

func pendingConfirmed(operation string, status AssociationStatus) bool {
	return (operation == OperationLink && status == AssociationActive) ||
		(operation == OperationUnlink && status == AssociationUnlinked)
}

func clearPending(row *Relation) {
	row.PendingOperation = nil
	row.PendingRequestID = nil
	row.PendingStartedAt = nil
}

func userKey(user *OrderUser) string {
	if user == nil {
		return ""
	}
	return strings.TrimSpace(user.UserKey)
}

func stringPointer(value string) *string { return &value }

func (r Relation) String() string {
	return fmt.Sprintf("%s/%s:%s", r.RequirementID, r.TranslationOrderID, r.AssociationStatus)
}
