package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const activityCommentMigrationBatchSize = 500

var supportedActivityCommentMigrationObjectTypes = map[string]struct{}{
	string(types.ActivityObjectTypeRequirement): {},
	string(types.ActivityObjectTypeBug):         {},
}

type activityCommentMigrationRow struct {
	ID               string         `gorm:"column:id"`
	EntityType       string         `gorm:"column:entity_type"`
	EntityID         string         `gorm:"column:entity_id"`
	ParentID         sql.NullString `gorm:"column:parent_id"`
	Content          string         `gorm:"column:content"`
	MentionedUserIDs pq.StringArray `gorm:"column:mentioned_user_ids;type:uuid[]"`
	CreatedBy        string         `gorm:"column:created_by"`
	UpdatedBy        sql.NullString `gorm:"column:updated_by"`
	CreatedAt        time.Time      `gorm:"column:created_at"`
	UpdatedAt        time.Time      `gorm:"column:updated_at"`
	DeletedAt        sql.NullTime   `gorm:"column:deleted_at"`
}

type activityCommentMigrationParentRow struct {
	ID         string `gorm:"column:id"`
	EntityType string `gorm:"column:entity_type"`
	EntityID   string `gorm:"column:entity_id"`
}

type activityCommentMigration struct {
	ctx        context.Context
	svcCtx     *svc.ServiceContext
	collection *mongo.Collection
	warned     map[string]struct{}
}

func newActivityCommentMigration(ctx context.Context, svcCtx *svc.ServiceContext) *activityCommentMigration {
	if ctx == nil {
		ctx = context.Background()
	}
	var collection *mongo.Collection
	if svcCtx != nil && svcCtx.MongoDB != nil {
		collection = svcCtx.MongoDB.Collection(activityCommentsCollection)
	}
	return &activityCommentMigration{
		ctx:        ctx,
		svcCtx:     svcCtx,
		collection: collection,
		warned:     make(map[string]struct{}),
	}
}

// MigrateActivityComments copies legacy PostgreSQL requirement/bug comments to
// MongoDB activity_comments. It intentionally bypasses normal comment services,
// so historical imports do not emit notifications, outbox rows, or audit logs.
func MigrateActivityComments(ctx context.Context, svcCtx *svc.ServiceContext, req *types.ActivityCommentMigrationRequest) (*types.ActivityCommentMigrationResponse, error) {
	return newActivityCommentMigration(ctx, svcCtx).Run(req)
}

func (m *activityCommentMigration) Run(req *types.ActivityCommentMigrationRequest) (*types.ActivityCommentMigrationResponse, error) {
	if err := validateActivityCommentMigrationRequest(req); err != nil {
		return nil, err
	}
	if m == nil || m.svcCtx == nil || m.svcCtx.DefaultDB == nil || m.collection == nil {
		return nil, ErrActivityStoreNotConfigured
	}

	startedAt := time.Now()
	resp := &types.ActivityCommentMigrationResponse{
		DryRun:     req.DryRun,
		MigrateAll: req.MigrateAll,
		ObjectType: strings.TrimSpace(req.ObjectType),
		ObjectID:   strings.TrimSpace(req.ObjectID),
		Overwrite:  req.Overwrite,
	}

	lastID := ""
	for {
		rows, err := m.fetchBatch(req, lastID)
		if err != nil {
			return nil, fmt.Errorf("fetch legacy comments: %w", err)
		}
		if len(rows) == 0 {
			break
		}

		resp.Total += int64(len(rows))
		users, err := m.loadUsers(rows)
		if err != nil {
			return nil, fmt.Errorf("load legacy comment users: %w", err)
		}
		if err := m.appendDataWarnings(rows, users, resp); err != nil {
			return nil, fmt.Errorf("inspect legacy comments: %w", err)
		}

		docs := make([]activityCommentDocument, 0, len(rows))
		for _, row := range rows {
			docs = append(docs, buildActivityCommentMigrationDocument(row, users))
		}
		if err := m.migrateBatch(rows, docs, req, resp); err != nil {
			return nil, fmt.Errorf("migrate legacy comments: %w", err)
		}

		lastID = rows[len(rows)-1].ID
		if len(rows) < activityCommentMigrationBatchSize {
			break
		}
	}

	resp.Duration = time.Since(startedAt).String()
	return resp, nil
}

func validateActivityCommentMigrationRequest(req *types.ActivityCommentMigrationRequest) error {
	if req == nil {
		return fmt.Errorf("%w: request body is required", ErrActivityInvalidRequest)
	}
	objectType := strings.TrimSpace(req.ObjectType)
	objectID := strings.TrimSpace(req.ObjectID)
	if req.MigrateAll {
		if objectType != "" || objectID != "" {
			return fmt.Errorf("%w: migrateAll cannot be combined with objectType or objectId", ErrActivityInvalidRequest)
		}
		return nil
	}
	if objectType == "" || objectID == "" {
		return fmt.Errorf("%w: objectType and objectId are required when migrateAll is false", ErrActivityInvalidRequest)
	}
	if _, ok := supportedActivityCommentMigrationObjectTypes[objectType]; !ok {
		return fmt.Errorf("%w: objectType must be requirement or bug", ErrActivityInvalidRequest)
	}
	if _, err := uuid.Parse(objectID); err != nil {
		return fmt.Errorf("%w: objectId must be a UUID", ErrActivityInvalidRequest)
	}
	return nil
}

func (m *activityCommentMigration) fetchBatch(req *types.ActivityCommentMigrationRequest, lastID string) ([]activityCommentMigrationRow, error) {
	query := m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("requirement_comments").
		Where("entity_type IN ?", []string{string(types.ActivityObjectTypeRequirement), string(types.ActivityObjectTypeBug)})
	if !req.MigrateAll {
		query = query.Where("entity_type = ? AND entity_id = ?", strings.TrimSpace(req.ObjectType), strings.TrimSpace(req.ObjectID))
	}
	if lastID != "" {
		query = query.Where("id > ?", lastID)
	}

	rows := make([]activityCommentMigrationRow, 0, activityCommentMigrationBatchSize)
	err := query.Order("id ASC").Limit(activityCommentMigrationBatchSize).Find(&rows).Error
	return rows, err
}

func (m *activityCommentMigration) loadUsers(rows []activityCommentMigrationRow) (map[string]*model.Users, error) {
	ids := make([]string, 0, len(rows)*2)
	seen := make(map[string]struct{}, len(rows)*2)
	appendID := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, row := range rows {
		appendID(row.CreatedBy)
		for _, id := range row.MentionedUserIDs {
			appendID(id)
		}
	}
	if len(ids) == 0 {
		return map[string]*model.Users{}, nil
	}

	var users []*model.Users
	// Query the table directly instead of UsersModel.FindByIDs: historical
	// snapshots must retain names for users that are now soft-deleted.
	if err := m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("users").
		Select("id, user_key, username, avatar_url, deleted_at").
		Where("id IN ?", ids).
		Find(&users).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]*model.Users, len(users))
	for _, user := range users {
		if user != nil {
			byID[user.Id] = user
		}
	}
	return byID, nil
}

func buildActivityCommentMigrationDocument(row activityCommentMigrationRow, users map[string]*model.Users) activityCommentDocument {
	itemType := types.ActivityItemTypeComment
	parentItemType := ""
	parentItemID := ""
	if row.ParentID.Valid && strings.TrimSpace(row.ParentID.String) != "" {
		itemType = types.ActivityItemTypeReply
		parentItemType = types.ActivityItemTypeComment
		parentItemID = strings.TrimSpace(row.ParentID.String)
	}

	author := activityEventActor{Type: activityActorUser, ID: row.CreatedBy, Name: "已注销用户"}
	if user := users[row.CreatedBy]; user != nil {
		author = userToActivityActor(user)
	}
	mentions := make([]activityMentionDocument, 0, len(row.MentionedUserIDs))
	for _, id := range row.MentionedUserIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if user := users[id]; user != nil {
			mentions = append(mentions, userToMentionDocument(user))
		} else {
			mentions = append(mentions, activityMentionDocument{UserID: id, Username: "已注销用户"})
		}
	}

	doc := activityCommentDocument{
		ID:             row.ID,
		ObjectType:     row.EntityType,
		ObjectID:       row.EntityID,
		ItemType:       itemType,
		ParentItemType: parentItemType,
		ParentItemID:   parentItemID,
		Author:         author,
		Content:        activityContentDocument{Format: "plain", Raw: row.Content},
		Mentions:       mentions,
		OccurredAt:     row.CreatedAt,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
		Edited:         row.UpdatedAt.After(row.CreatedAt),
		Sequence:       row.CreatedAt.UnixMilli(),
	}
	if row.UpdatedBy.Valid {
		doc.UpdatedBy = strings.TrimSpace(row.UpdatedBy.String)
	}
	if row.DeletedAt.Valid {
		deletedAt := row.DeletedAt.Time
		doc.DeletedAt = &deletedAt
	}
	doc.ContextSearch = activityCommentContextSearch(doc)
	return doc
}

func (m *activityCommentMigration) appendDataWarnings(rows []activityCommentMigrationRow, users map[string]*model.Users, resp *types.ActivityCommentMigrationResponse) error {
	for _, row := range rows {
		m.warnMissingUser(row.CreatedBy, row, users, resp)
		for _, id := range row.MentionedUserIDs {
			m.warnMissingUser(id, row, users, resp)
		}
	}
	if err := m.appendMissingObjectWarnings(rows, resp); err != nil {
		return err
	}
	return m.appendOrphanReplyWarnings(rows, resp)
}

func (m *activityCommentMigration) warnMissingUser(userID string, row activityCommentMigrationRow, users map[string]*model.Users, resp *types.ActivityCommentMigrationResponse) {
	userID = strings.TrimSpace(userID)
	if userID == "" || users[userID] != nil {
		return
	}
	key := "missing-user:" + userID
	if _, ok := m.warned[key]; ok {
		return
	}
	m.warned[key] = struct{}{}
	resp.Warnings = append(resp.Warnings, types.ActivityCommentMigrationIssue{
		CommentID:  row.ID,
		ObjectType: row.EntityType,
		ObjectID:   row.EntityID,
		Message:    fmt.Sprintf("user %s not found; snapshot uses 已注销用户", userID),
	})
}

func (m *activityCommentMigration) appendMissingObjectWarnings(rows []activityCommentMigrationRow, resp *types.ActivityCommentMigrationResponse) error {
	idsByType := map[string][]string{
		string(types.ActivityObjectTypeRequirement): {},
		string(types.ActivityObjectTypeBug):         {},
	}
	for _, row := range rows {
		key := "object-checked:" + row.EntityType + ":" + row.EntityID
		if _, ok := m.warned[key]; ok {
			continue
		}
		m.warned[key] = struct{}{}
		idsByType[row.EntityType] = append(idsByType[row.EntityType], row.EntityID)
	}
	for objectType, ids := range idsByType {
		if len(ids) == 0 {
			continue
		}
		table := "requirements"
		if objectType == string(types.ActivityObjectTypeBug) {
			table = "bugs"
		}
		var found []string
		if err := m.svcCtx.DefaultDB.WithContext(m.ctx).Table(table).Where("id IN ?", ids).Pluck("id", &found).Error; err != nil {
			return err
		}
		foundSet := make(map[string]struct{}, len(found))
		for _, id := range found {
			foundSet[id] = struct{}{}
		}
		for _, id := range ids {
			if _, ok := foundSet[id]; ok {
				continue
			}
			resp.Warnings = append(resp.Warnings, types.ActivityCommentMigrationIssue{
				ObjectType: objectType,
				ObjectID:   id,
				Message:    "business object not found; comments are migrated anyway",
			})
		}
	}
	return nil
}

func (m *activityCommentMigration) appendOrphanReplyWarnings(rows []activityCommentMigrationRow, resp *types.ActivityCommentMigrationResponse) error {
	parentIDs := make([]string, 0)
	seen := make(map[string]struct{})
	for _, row := range rows {
		if !row.ParentID.Valid || strings.TrimSpace(row.ParentID.String) == "" {
			continue
		}
		parentID := strings.TrimSpace(row.ParentID.String)
		if _, ok := seen[parentID]; ok {
			continue
		}
		seen[parentID] = struct{}{}
		parentIDs = append(parentIDs, parentID)
	}
	if len(parentIDs) == 0 {
		return nil
	}

	var parents []activityCommentMigrationParentRow
	if err := m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("requirement_comments").
		Select("id, entity_type, entity_id").
		Where("id IN ?", parentIDs).
		Find(&parents).Error; err != nil {
		return err
	}
	byID := make(map[string]activityCommentMigrationParentRow, len(parents))
	for _, parent := range parents {
		byID[parent.ID] = parent
	}
	for _, row := range rows {
		if !row.ParentID.Valid || strings.TrimSpace(row.ParentID.String) == "" {
			continue
		}
		parentID := strings.TrimSpace(row.ParentID.String)
		parent, ok := byID[parentID]
		if ok && parent.EntityType == row.EntityType && parent.EntityID == row.EntityID {
			continue
		}
		key := "orphan-reply:" + row.ID
		if _, warned := m.warned[key]; warned {
			continue
		}
		m.warned[key] = struct{}{}
		message := fmt.Sprintf("parent comment %s not found; reply is migrated anyway", parentID)
		if ok {
			message = fmt.Sprintf("parent comment %s belongs to another object; reply is migrated anyway", parentID)
		}
		resp.Warnings = append(resp.Warnings, types.ActivityCommentMigrationIssue{
			CommentID:  row.ID,
			ObjectType: row.EntityType,
			ObjectID:   row.EntityID,
			Message:    message,
		})
	}
	return nil
}

func (m *activityCommentMigration) migrateBatch(rows []activityCommentMigrationRow, docs []activityCommentDocument, req *types.ActivityCommentMigrationRequest, resp *types.ActivityCommentMigrationResponse) error {
	existing, err := m.findExisting(rows)
	if err != nil {
		return err
	}

	if req.DryRun {
		for _, row := range rows {
			_, exists := existing[activityCommentMigrationKey(row.EntityType, row.EntityID, row.ID)]
			switch {
			case !exists:
				resp.Inserted++
			case req.Overwrite:
				resp.Updated++
			default:
				resp.Skipped++
			}
		}
		return nil
	}

	models := make([]mongo.WriteModel, 0, len(rows))
	modelRows := make([]activityCommentMigrationRow, 0, len(rows))
	modelUpdates := make([]bool, 0, len(rows))
	for i, row := range rows {
		filter := bson.M{"object_type": row.EntityType, "object_id": row.EntityID, "id": row.ID}
		_, exists := existing[activityCommentMigrationKey(row.EntityType, row.EntityID, row.ID)]
		if exists && !req.Overwrite {
			resp.Skipped++
			continue
		}
		if exists {
			models = append(models, mongo.NewReplaceOneModel().SetFilter(filter).SetReplacement(docs[i]))
			modelUpdates = append(modelUpdates, true)
		} else {
			models = append(models, mongo.NewUpdateOneModel().SetFilter(filter).SetUpdate(bson.M{"$setOnInsert": docs[i]}).SetUpsert(true))
			modelUpdates = append(modelUpdates, false)
		}
		modelRows = append(modelRows, row)
	}
	if len(models) == 0 {
		return nil
	}

	_, bulkErr := m.collection.BulkWrite(m.ctx, models, options.BulkWrite().SetOrdered(false))
	failed := make(map[int]string)
	if bulkErr != nil {
		var writeException mongo.BulkWriteException
		if errors.As(bulkErr, &writeException) {
			if writeException.WriteConcernError != nil {
				for i := range models {
					failed[i] = writeException.WriteConcernError.Message
				}
			} else {
				for _, writeErr := range writeException.WriteErrors {
					failed[writeErr.Index] = writeErr.Message
				}
			}
		} else {
			for i := range models {
				failed[i] = bulkErr.Error()
			}
		}
	}
	for i, row := range modelRows {
		if message, ok := failed[i]; ok {
			resp.Failed++
			resp.Errors = append(resp.Errors, types.ActivityCommentMigrationIssue{
				CommentID:  row.ID,
				ObjectType: row.EntityType,
				ObjectID:   row.EntityID,
				Message:    message,
			})
			continue
		}
		if modelUpdates[i] {
			resp.Updated++
		} else {
			resp.Inserted++
		}
	}
	return nil
}

func (m *activityCommentMigration) findExisting(rows []activityCommentMigrationRow) (map[string]struct{}, error) {
	filters := make([]bson.M, 0, len(rows))
	for _, row := range rows {
		filters = append(filters, bson.M{"object_type": row.EntityType, "object_id": row.EntityID, "id": row.ID})
	}
	result := make(map[string]struct{}, len(rows))
	if len(filters) == 0 {
		return result, nil
	}
	cursor, err := m.collection.Find(m.ctx, bson.M{"$or": filters}, options.Find().SetProjection(bson.M{
		"_id": 0, "object_type": 1, "object_id": 1, "id": 1,
	}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(m.ctx)
	var found []struct {
		ObjectType string `bson:"object_type"`
		ObjectID   string `bson:"object_id"`
		ID         string `bson:"id"`
	}
	if err := cursor.All(m.ctx, &found); err != nil {
		return nil, err
	}
	for _, item := range found {
		result[activityCommentMigrationKey(item.ObjectType, item.ObjectID, item.ID)] = struct{}{}
	}
	return result, nil
}

func activityCommentMigrationKey(objectType, objectID, commentID string) string {
	return objectType + "\x00" + objectID + "\x00" + commentID
}
