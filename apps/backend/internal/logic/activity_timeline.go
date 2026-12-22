package logic

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/pkg/tool"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	xhtml "golang.org/x/net/html"
	"gorm.io/gorm"

	contextsearch "gateai_aicp/packages/context-search"
)

const (
	activityCommentsCollection  = "activity_comments"
	activityTopicStatusOpen     = "open"
	activityTopicStatusResolved = "resolved"
)

var (
	ErrActivityStoreNotConfigured = errors.New("activity store is not configured")
	ErrActivityInvalidRequest     = errors.New("invalid activity request")
	ErrActivityValidation         = errors.New("activity validation error")
	ErrActivityForbidden          = errors.New("activity forbidden")
	ErrActivityNotFound           = errors.New("activity item not found")
	ErrActivityConflict           = errors.New("activity item conflict")
)

type activityContentDocument struct {
	Format string `bson:"format"`
	Raw    string `bson:"raw"`
}

type activityMentionDocument struct {
	UserID    string `bson:"user_id"`
	UserKey   string `bson:"user_key,omitempty"`
	Username  string `bson:"username"`
	AvatarURL string `bson:"avatar_url,omitempty"`
}

type activityContextSearchDocument struct {
	Terms           string    `bson:"terms"`
	ExactTerms      []string  `bson:"exactTerms,omitempty"`
	Version         int       `bson:"version"`
	ExactVersion    int       `bson:"exactVersion"`
	SourceUpdatedAt time.Time `bson:"sourceUpdatedAt"`
}

type activityCommentDocument struct {
	PublishCollab      *activityCollabPublishIntent `bson:"publish_collab,omitempty" json:"-"`
	PublishRequestHash string                       `bson:"publish_request_hash,omitempty"`
	PublishReady       bool                         `bson:"publish_ready,omitempty"`
	ManualCollabFailed bool                         `bson:"manual_collab_failed,omitempty" json:"-"`

	CollabDelivery   *activityCollabDelivery         `bson:"collab_sync,omitempty" json:"-"`
	ReplyRequestHash string                          `bson:"reply_request_hash,omitempty"`
	ReplyReady       bool                            `bson:"reply_ready,omitempty"`
	ID               string                          `bson:"id"`
	ObjectType       string                          `bson:"object_type"`
	ObjectID         string                          `bson:"object_id"`
	ItemType         string                          `bson:"item_type"`
	SubType          string                          `bson:"sub_type,omitempty"`
	ParentItemType   string                          `bson:"parent_item_type,omitempty"`
	ParentItemID     string                          `bson:"parent_item_id,omitempty"`
	Author           activityEventActor              `bson:"author"`
	Title            string                          `bson:"title,omitempty"`
	Content          activityContentDocument         `bson:"content"`
	Mentions         []activityMentionDocument       `bson:"mentions,omitempty"`
	Attachments      []types.ActivityAttachmentData  `bson:"-" json:"-"`
	Status           string                          `bson:"status,omitempty"`
	Detail           map[string]any                  `bson:"detail,omitempty"`
	OccurredAt       time.Time                       `bson:"occurred_at"`
	CreatedAt        time.Time                       `bson:"created_at"`
	UpdatedAt        time.Time                       `bson:"updated_at"`
	Edited           bool                            `bson:"edited,omitempty"`
	Sequence         int64                           `bson:"sequence"`
	DeletedAt        *time.Time                      `bson:"deleted_at,omitempty"`
	UpdatedBy        string                          `bson:"updated_by,omitempty"`
	DeletedBy        string                          `bson:"deleted_by,omitempty"`
	ReplyToItemID    string                          `bson:"reply_to_item_id,omitempty"`
	ReplyToAuthor    activityEventActor              `bson:"reply_to_author,omitempty"`
	WorkbenchReadBy  []string                        `bson:"workbench_read_by,omitempty"`
	ContextSearch    *activityContextSearchDocument  `bson:"contextSearch,omitempty" json:"-"`
	CommentRevision  int64                           `bson:"comment_revision,omitempty"`
	Origin           *types.ActivityOrigin           `bson:"origin,omitempty"`
	TaskProgress     *types.TaskProgressActivityData `bson:"task_progress,omitempty"`
	BugProgress      *types.BugProgressActivityData  `bson:"bug_progress,omitempty"`
}

func activityCommentContextSearch(doc activityCommentDocument) *activityContextSearchDocument {
	if doc.DeletedAt != nil || (doc.ItemType != types.ActivityItemTypeComment && doc.ItemType != types.ActivityItemTypeReply) {
		return nil
	}
	content := strings.TrimSpace(doc.Content.Raw)
	if doc.Content.Format == types.ActivityContentFormatHTML {
		content = strings.TrimSpace(contextsearch.HTMLText(content))
	}
	terms := contextsearch.Tokenizer{}.Terms(content)
	if terms == "" {
		return nil
	}
	return &activityContextSearchDocument{
		Terms: terms, ExactTerms: contextsearch.ExactTerms(content),
		Version: contextsearch.TokenizerVersion, ExactVersion: contextsearch.ExactExtractorVersion,
		SourceUpdatedAt: doc.UpdatedAt,
	}
}

// ActivityMentionInboxItem is the minimal Activity projection consumed by the
// personal workbench. Business labels are hydrated by the workbench handler
// from PostgreSQL so Mongo remains the source of truth for comment content.
type ActivityMentionInboxItem struct {
	ID                      string
	ParentItemID            string
	ObjectType              string
	ObjectID                string
	Content                 string
	OccurredAt              time.Time
	AuthorID                string
	AuthorName              string
	AuthorAvatar            string
	Read                    bool
	Origin                  *types.ActivityOrigin
	TaskProgress            *types.TaskProgressActivityData
	TaskProgressHandlerName string
	BugProgress             *types.BugProgressActivityData
	BugProgressHandlerName  string
}

// The inbox lists every recent message to sort, filter and check visibility, so
// it only reads the fields those steps need; page details are loaded by ID.
var activityMentionInboxSummaryProjection = bson.D{
	{Key: "id", Value: 1}, {Key: "parent_item_id", Value: 1}, {Key: "object_type", Value: 1}, {Key: "object_id", Value: 1},
	{Key: "author", Value: 1}, {Key: "occurred_at", Value: 1}, {Key: "sequence", Value: 1}, {Key: "workbench_read_by", Value: 1},
}

type activityMentionInboxStore interface {
	ListMentionInbox(context.Context, string, time.Time, []string, []string) ([]activityCommentDocument, error)
	FindMentionInboxDetails(context.Context, []string) ([]activityCommentDocument, error)
	MarkMentionInboxRead(context.Context, string, string, time.Time, []string, []string) (bool, error)
}

type activityTimelineFilter struct {
	OccurredAfter      time.Time
	ObjectType         string
	ObjectID           string
	ItemTypes          []string
	ParentType         string
	ParentID           string
	Cursor             *activityCursor
	PageSize           int
	Ascending          bool
	IncludeDeleted     bool
	ExcludedEventTypes []string
	// EventTypes 非空时仅匹配这些 event_type（用于存在性探测等）。
	EventTypes   []string
	OperationIDs []string
}

const syntheticProjectCreatedEventIDPrefix = "synthetic:project_created:"

type activityCursor struct {
	OccurredAt int64  `json:"occurredAt"`
	Sequence   int64  `json:"sequence"`
	ID         string `json:"id"`
}

type activityTimelineStore interface {
	NextSequence(context.Context) (int64, error)
	InsertComment(context.Context, activityCommentDocument) error
	GetComment(context.Context, string, string) (activityCommentDocument, error)
	LookupComment(context.Context, string, string) (activityCommentDocument, error)
	GetSystemEvent(context.Context, string) (activityEventDocument, error)
	UpdateComment(context.Context, activityCommentDocument) (activityCommentDocument, error)
	SoftDeleteComment(context.Context, string, string, string, time.Time) error
	ListComments(context.Context, activityTimelineFilter) ([]activityCommentDocument, error)
	ListEvents(context.Context, activityTimelineFilter) ([]activityEventDocument, error)
	ListReplyPreviews(context.Context, []activityParentRef, int) (map[activityParentRef][]activityCommentDocument, error)
	CountReplies(context.Context, []activityParentRef) (map[activityParentRef]int, error)
}

type activityParentRef struct {
	ItemType string
	ItemID   string
}

type mongoActivityStore struct {
	db       *mongo.Database
	comments *mongo.Collection
	events   *mongo.Collection
	sequence activityEventStore
}

func newMongoActivityStore(db *mongo.Database) activityTimelineStore {
	if db == nil {
		return nil
	}
	return &mongoActivityStore{
		db:       db,
		comments: db.Collection(activityCommentsCollection),
		events:   db.Collection(activityEventsCollection),
		sequence: newMongoActivityEventStore(db),
	}
}

func (s *mongoActivityStore) NextSequence(ctx context.Context) (int64, error) {
	if s == nil || s.sequence == nil {
		return 0, ErrActivityStoreNotConfigured
	}
	return s.sequence.NextSequence(ctx)
}

func (s *mongoActivityStore) InsertComment(ctx context.Context, doc activityCommentDocument) error {
	if s == nil || s.comments == nil {
		return ErrActivityStoreNotConfigured
	}
	var value any = doc
	if doc.ReplyRequestHash != "" || doc.PublishRequestHash != "" {
		raw, err := bson.Marshal(doc)
		if err != nil {
			return err
		}
		var mapped bson.M
		if err = bson.Unmarshal(raw, &mapped); err != nil {
			return err
		}
		mapped["_id"] = doc.ID
		if doc.PublishCollab != nil && !doc.PublishReady {
			mapped["publish_ready"] = false
		}
		value = mapped
	}
	_, err := s.comments.InsertOne(ctx, value)
	return err
}

func (s *mongoActivityStore) GetComment(ctx context.Context, itemType, id string) (activityCommentDocument, error) {
	return s.findComment(ctx, itemType, id, false)
}

func (s *mongoActivityStore) LookupComment(ctx context.Context, itemType, id string) (activityCommentDocument, error) {
	return s.findComment(ctx, itemType, id, true)
}

func (s *mongoActivityStore) findComment(ctx context.Context, itemType, id string, includeDeleted bool) (activityCommentDocument, error) {
	if s == nil || s.comments == nil {
		return activityCommentDocument{}, ErrActivityStoreNotConfigured
	}
	filter := bson.M{"id": strings.TrimSpace(id)}
	if !includeDeleted {
		filter["deleted_at"] = bson.M{"$exists": false}
		filter["publish_ready"] = bson.M{"$ne": false}
	}
	if strings.TrimSpace(itemType) != "" {
		filter["item_type"] = strings.TrimSpace(itemType)
	}
	var doc activityCommentDocument
	err := s.comments.FindOne(ctx, filter).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return activityCommentDocument{}, ErrActivityNotFound
	}
	if err != nil {
		return activityCommentDocument{}, err
	}
	return doc, nil
}

func (s *mongoActivityStore) GetSystemEvent(ctx context.Context, id string) (activityEventDocument, error) {
	if s == nil || s.events == nil {
		return activityEventDocument{}, ErrActivityStoreNotConfigured
	}
	var doc activityEventDocument
	err := s.events.FindOne(ctx, bson.M{"event_id": strings.TrimSpace(id)}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return activityEventDocument{}, ErrActivityNotFound
	}
	if err != nil {
		return activityEventDocument{}, err
	}
	return doc, nil
}

func (s *mongoActivityStore) UpdateComment(ctx context.Context, doc activityCommentDocument) (activityCommentDocument, error) {
	if s == nil || s.comments == nil {
		return activityCommentDocument{}, ErrActivityStoreNotConfigured
	}
	update := bson.M{
		"content":          doc.Content,
		"mentions":         doc.Mentions,
		"updated_at":       doc.UpdatedAt,
		"updated_by":       doc.UpdatedBy,
		"edited":           doc.Edited,
		"comment_revision": doc.CommentRevision,
		"contextSearch":    activityCommentContextSearch(doc),
	}
	if doc.PublishRequestHash != "" {
		update["publish_ready"] = doc.PublishReady
	}
	if doc.ReplyRequestHash != "" {
		update["reply_request_hash"] = doc.ReplyRequestHash
		update["reply_ready"] = doc.ReplyReady
	}
	if doc.ItemType == types.ActivityItemTypeTopic {
		update["title"] = doc.Title
		update["status"] = doc.Status
		update["detail"] = doc.Detail
	}
	var out activityCommentDocument
	err := s.comments.FindOneAndUpdate(
		ctx,
		bson.M{"id": doc.ID, "item_type": doc.ItemType, "deleted_at": bson.M{"$exists": false}},
		bson.M{"$set": update},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&out)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return activityCommentDocument{}, ErrActivityNotFound
	}
	if err != nil {
		return activityCommentDocument{}, err
	}
	return out, nil
}

func (s *mongoActivityStore) SoftDeleteComment(ctx context.Context, itemType, id, deletedBy string, at time.Time) error {
	if s == nil || s.comments == nil {
		return ErrActivityStoreNotConfigured
	}
	res, err := s.comments.UpdateOne(ctx,
		bson.M{"id": strings.TrimSpace(id), "item_type": strings.TrimSpace(itemType), "deleted_at": bson.M{"$exists": false}},
		bson.M{
			"$set":   bson.M{"deleted_at": at, "updated_at": at, "deleted_by": deletedBy, "updated_by": deletedBy},
			"$inc":   bson.M{"comment_revision": 1},
			"$unset": bson.M{"contextSearch": ""},
		},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrActivityNotFound
	}
	return nil
}

func (s *mongoActivityStore) ListComments(ctx context.Context, filter activityTimelineFilter) ([]activityCommentDocument, error) {
	if s == nil || s.comments == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	q := bson.M{"publish_ready": bson.M{"$ne": false}}
	if !filter.IncludeDeleted {
		q["deleted_at"] = bson.M{"$exists": false}
	}
	if filter.ObjectType != "" {
		q["object_type"] = filter.ObjectType
	}
	if filter.ObjectID != "" {
		q["object_id"] = filter.ObjectID
	}
	if len(filter.ItemTypes) > 0 {
		q["item_type"] = bson.M{"$in": filter.ItemTypes}
	}
	if filter.ParentType != "" || filter.ParentID != "" {
		q["parent_item_type"] = filter.ParentType
		q["parent_item_id"] = filter.ParentID
	} else {
		q["parent_item_id"] = bson.M{"$exists": false}
	}
	if !filter.OccurredAfter.IsZero() {
		q["occurred_at"] = bson.M{"$gte": filter.OccurredAfter}
	}
	addCursorFilter(q, filter.Cursor, filter.Ascending, "id")
	sortDir := -1
	if filter.Ascending {
		sortDir = 1
	}
	opts := options.Find().SetSort(bson.D{{Key: "occurred_at", Value: sortDir}, {Key: "sequence", Value: sortDir}, {Key: "id", Value: sortDir}}).SetLimit(int64(filter.PageSize))
	cur, err := s.comments.Find(ctx, q, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var docs []activityCommentDocument
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	if docs == nil {
		docs = []activityCommentDocument{}
	}
	return docs, nil
}

func (s *mongoActivityStore) ListEvents(ctx context.Context, filter activityTimelineFilter) ([]activityEventDocument, error) {
	if s == nil || s.events == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	q := bson.M{"object_type": filter.ObjectType, "object_id": filter.ObjectID}
	if len(filter.OperationIDs) > 0 {
		q["operation_id"] = bson.M{"$in": filter.OperationIDs}
	}
	switch {
	case len(filter.EventTypes) > 0:
		q["event_type"] = bson.M{"$in": filter.EventTypes}
	case len(filter.ExcludedEventTypes) > 0:
		q["event_type"] = bson.M{"$nin": filter.ExcludedEventTypes}
	}
	addCursorFilter(q, filter.Cursor, false, "event_id")
	opts := options.Find().SetSort(bson.D{{Key: "occurred_at", Value: -1}, {Key: "sequence", Value: -1}, {Key: "event_id", Value: -1}}).SetLimit(int64(filter.PageSize))
	cur, err := s.events.Find(ctx, q, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var docs []activityEventDocument
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	if docs == nil {
		docs = []activityEventDocument{}
	}
	return docs, nil
}

func (s *mongoActivityStore) ListReplyPreviews(ctx context.Context, parents []activityParentRef, limit int) (map[activityParentRef][]activityCommentDocument, error) {
	result := make(map[activityParentRef][]activityCommentDocument, len(parents))
	if len(parents) == 0 || limit <= 0 {
		return result, nil
	}
	if s == nil || s.comments == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	or := make([]bson.M, 0, len(parents))
	seen := make(map[activityParentRef]struct{}, len(parents))
	for _, parent := range parents {
		if parent.ItemType == "" || parent.ItemID == "" {
			continue
		}
		if _, exists := seen[parent]; exists {
			continue
		}
		seen[parent] = struct{}{}
		or = append(or, bson.M{"parent_item_type": parent.ItemType, "parent_item_id": parent.ItemID})
	}
	if len(or) == 0 {
		return result, nil
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"item_type": types.ActivityItemTypeReply, "publish_ready": bson.M{"$ne": false}, "$or": or}}},
		{{Key: "$sort", Value: bson.D{{Key: "parent_item_type", Value: 1}, {Key: "parent_item_id", Value: 1}, {Key: "occurred_at", Value: 1}, {Key: "sequence", Value: 1}, {Key: "id", Value: 1}}}},
		{{Key: "$group", Value: bson.M{"_id": bson.M{"parent_item_type": "$parent_item_type", "parent_item_id": "$parent_item_id"}, "replies": bson.M{"$push": "$$ROOT"}}}},
		{{Key: "$project", Value: bson.M{"replies": bson.M{"$slice": bson.A{"$replies", limit}}}}},
	}
	cur, err := s.comments.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var rows []struct {
		ID struct {
			ParentItemType string `bson:"parent_item_type"`
			ParentItemID   string `bson:"parent_item_id"`
		} `bson:"_id"`
		Replies []activityCommentDocument `bson:"replies"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[activityParentRef{ItemType: row.ID.ParentItemType, ItemID: row.ID.ParentItemID}] = row.Replies
	}
	return result, nil
}
func (s *mongoActivityStore) CountReplies(ctx context.Context, parents []activityParentRef) (map[activityParentRef]int, error) {
	result := make(map[activityParentRef]int, len(parents))
	if len(parents) == 0 {
		return result, nil
	}
	if s == nil || s.comments == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	or := make([]bson.M, 0, len(parents))
	for _, parent := range parents {
		or = append(or, bson.M{"parent_item_type": parent.ItemType, "parent_item_id": parent.ItemID})
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"item_type": types.ActivityItemTypeReply, "publish_ready": bson.M{"$ne": false}, "$or": or}}},
		{{Key: "$group", Value: bson.M{"_id": bson.M{"parent_item_type": "$parent_item_type", "parent_item_id": "$parent_item_id"}, "count": bson.M{"$sum": 1}}}},
	}
	cur, err := s.comments.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var rows []struct {
		ID struct {
			ParentItemType string `bson:"parent_item_type"`
			ParentItemID   string `bson:"parent_item_id"`
		} `bson:"_id"`
		Count int `bson:"count"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[activityParentRef{ItemType: row.ID.ParentItemType, ItemID: row.ID.ParentItemID}] = row.Count
	}
	return result, nil
}

func (s *mongoActivityStore) ListMentionInbox(ctx context.Context, userID string, since time.Time, assignedTaskIDs, assignedBugIDs []string) ([]activityCommentDocument, error) {
	if s == nil || s.comments == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return []activityCommentDocument{}, nil
	}
	filter := activityWorkbenchInboxFilter(userID, since, assignedTaskIDs, assignedBugIDs)
	opts := options.Find().SetSort(bson.D{{Key: "occurred_at", Value: -1}, {Key: "sequence", Value: -1}, {Key: "id", Value: -1}}).SetProjection(activityMentionInboxSummaryProjection)
	cur, err := s.comments.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	docs := make([]activityCommentDocument, 0)
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	return docs, nil
}

func (s *mongoActivityStore) FindMentionInboxDetails(ctx context.Context, ids []string) ([]activityCommentDocument, error) {
	if s == nil || s.comments == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	docs := make([]activityCommentDocument, 0, len(ids))
	if len(ids) == 0 {
		return docs, nil
	}
	filter := bson.M{"id": bson.M{"$in": ids}, "deleted_at": bson.M{"$exists": false}, "publish_ready": bson.M{"$ne": false}}
	cur, err := s.comments.Find(ctx, filter, options.Find().SetProjection(bson.D{{Key: "contextSearch", Value: 0}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	return docs, nil
}

func (s *mongoActivityStore) MarkMentionInboxRead(ctx context.Context, userID, commentID string, since time.Time, assignedTaskIDs, assignedBugIDs []string) (bool, error) {
	if s == nil || s.comments == nil {
		return false, ErrActivityStoreNotConfigured
	}
	userID = strings.TrimSpace(userID)
	commentID = strings.TrimSpace(commentID)
	if userID == "" || commentID == "" {
		return false, nil
	}
	filter := activityWorkbenchInboxFilter(userID, since, assignedTaskIDs, assignedBugIDs)
	filter["id"] = commentID
	result, err := s.comments.UpdateOne(
		ctx,
		filter,
		bson.M{"$addToSet": bson.M{"workbench_read_by": userID}},
	)
	if err != nil {
		return false, err
	}
	return result.MatchedCount > 0, nil
}

func addCursorFilter(q bson.M, cursor *activityCursor, ascending bool, idField string) {
	if cursor == nil {
		return
	}
	occurredAt := time.UnixMilli(cursor.OccurredAt).UTC()
	cmpTime, cmpSequence, cmpID := "$lt", "$lt", "$lt"
	if ascending {
		cmpTime, cmpSequence, cmpID = "$gt", "$gt", "$gt"
	}
	q["$or"] = bson.A{
		bson.M{"occurred_at": bson.M{cmpTime: occurredAt}},
		bson.M{"occurred_at": occurredAt, "sequence": bson.M{cmpSequence: cursor.Sequence}},
		bson.M{"occurred_at": occurredAt, "sequence": cursor.Sequence, idField: bson.M{cmpID: cursor.ID}},
	}
}

type ActivityLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
	store  activityTimelineStore
	now    func() time.Time
	// mentionNotify is optional; tests use it to observe @ mention push without Lark.
	mentionNotify func(activityCommentDocument, types.ActivityTimelineItem)
}

func NewActivityLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ActivityLogic {
	return &ActivityLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
		store:  activityStoreFromServiceContext(svcCtx),
		now:    func() time.Time { return time.Now().UTC() },
	}
}

func activityStoreFromServiceContext(svcCtx *svc.ServiceContext) activityTimelineStore {
	if svcCtx == nil {
		return nil
	}
	return newMongoActivityStore(svcCtx.MongoDB)
}

func (l *ActivityLogic) ListTimeline(query *types.ActivityTimelineQuery) (*types.ActivityTimelineResponse, error) {
	if l == nil || l.store == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	objectType, objectID, err := normalizeActivityObject(query.ObjectType, query.ObjectID)
	if err != nil {
		return nil, err
	}
	if err := l.authorizeFeedbackActivityObject(objectType, objectID); err != nil {
		return nil, err
	}
	readOnly, err := l.feedbackActivityReadOnly(objectType, objectID)
	if err != nil {
		return nil, err
	}
	var collabSyncTargets *types.ActivityCollabSyncTargets
	withCollabStatus := false
	if query.IncludeCollabSyncTargets {
		collabSyncTargets = l.activityCollabSyncTargets(objectType, objectID, readOnly)
		withCollabStatus = collabSyncTargets != nil ||
			(readOnly && l.canReadActivityCollabDelivery(objectType, objectID))
	}
	pageSize := normalizeActivityPageSize(query.PageSize)
	cursor, err := decodeActivityCursor(strings.TrimSpace(query.Cursor))
	if err != nil {
		return nil, err
	}
	itemTypes, err := normalizeTimelineItemTypes(query.ItemTypes)
	if err != nil {
		return nil, err
	}
	includeSystem := parseActivityOptionalBool(query.IncludeSystemEvents, true)
	includePreview := parseActivityOptionalBool(query.IncludeReplyPreview, true)
	replyPreviewLimit := normalizeReplyPreviewLimit(query.ReplyPreviewLimit)

	commentTypes := filterCommentTimelineTypes(itemTypes)
	// Every source receives the same global cursor. Fetching pageSize + 1 from
	// each source is sufficient for a two-way merge: no source can contribute
	// more than pageSize entries to one global page.
	fetchLimit := pageSize + 1
	var comments []activityCommentDocument
	if len(commentTypes) > 0 {
		comments, err = l.store.ListComments(l.ctx, activityTimelineFilter{ObjectType: objectType, ObjectID: objectID, ItemTypes: commentTypes, Cursor: cursor, PageSize: fetchLimit, IncludeDeleted: true})
		if err != nil {
			return nil, err
		}
	}
	var events []activityEventDocument
	if includeSystem && timelineWantsSystemEvents(itemTypes) {
		eventCursor := cursor
		for {
			batch, fetchErr := l.store.ListEvents(l.ctx, activityTimelineFilter{
				ObjectType: objectType, ObjectID: objectID, Cursor: eventCursor, PageSize: fetchLimit,
				ExcludedEventTypes: excludedActivityEventTypesForTimeline(objectType),
			})
			if fetchErr != nil {
				return nil, fetchErr
			}
			batch = l.appendSyntheticProjectCreatedIfNeeded(objectType, objectID, eventCursor, batch)
			events = append(events, l.filterAndHydrateEvents(batch)...)
			// Feedback saves can now be audit-only. Continue through those rows
			// so an empty filtered batch cannot hide older milestones/comments.
			if objectType != "feedback" || len(events) >= fetchLimit || len(batch) < fetchLimit {
				break
			}
			last := batch[len(batch)-1]
			next := activityCursor{OccurredAt: last.OccurredAt.UnixMilli(), Sequence: last.Sequence, ID: last.EventID}
			if eventCursor != nil && next == *eventCursor {
				return nil, errors.New("activity event cursor did not advance")
			}
			eventCursor = &next
		}
		if objectType == "feedback" {
			events = l.mergeCommittedFeedbackTransitions(objectID, cursor, fetchLimit, events)
		}
	}

	entries := mergeActivityTimelineEntries(comments, events)
	hasMore := len(entries) > pageSize
	if hasMore {
		entries = entries[:pageSize]
	}
	if err := l.hydrateTimelineEntryAttachments(entries); err != nil {
		return nil, err
	}

	parents := make([]activityParentRef, 0, len(entries))
	for _, entry := range entries {
		parent := entry.parentRef()
		if parent.ItemType == types.ActivityItemTypeSystemEvent {
			continue
		}
		parents = append(parents, parent)
	}
	replyCounts, err := l.store.CountReplies(l.ctx, parents)
	if err != nil {
		return nil, err
	}
	previewMap := map[activityParentRef][]types.ActivityReply{}
	if includePreview && replyPreviewLimit > 0 {
		previewDocs, err := l.store.ListReplyPreviews(l.ctx, parents, replyPreviewLimit)
		if err != nil {
			return nil, err
		}
		previewDocRefs := make([]*activityCommentDocument, 0)
		for _, docs := range previewDocs {
			for i := range docs {
				previewDocRefs = append(previewDocRefs, &docs[i])
			}
		}
		if err := l.hydrateActivityAttachmentDocuments(previewDocRefs); err != nil {
			return nil, err
		}
		currentUserID := l.currentUserID()
		for parent, docs := range previewDocs {
			replies := make([]types.ActivityReply, 0, len(docs))
			for _, doc := range docs {
				reply := commentDocumentToReply(doc, currentUserID)
				replies = append(replies, reply)
			}
			previewMap[parent] = replies
		}
	}

	currentUserID := l.currentUserID()
	taskProgressCommentIDs := make([]string, 0)
	for _, entry := range entries {
		if entry.comment != nil && (entry.comment.TaskProgress != nil || entry.comment.BugProgress != nil) {
			taskProgressCommentIDs = append(taskProgressCommentIDs, entry.comment.ID)
		}
	}
	feedbackByCommentID := map[string]string{}
	if l.svcCtx != nil && l.svcCtx.TaskProgress != nil {
		feedbackByCommentID, err = l.svcCtx.TaskProgress.FeedbackByCommentIDs(l.ctx, currentUserID, taskProgressCommentIDs)
		if err != nil {
			return nil, err
		}
	}
	items := make([]types.ActivityTimelineItem, 0, len(entries))
	for _, entry := range entries {
		parent := entry.parentRef()
		item := entry.toTimelineItem(currentUserID)
		if withCollabStatus && entry.comment != nil {
			item.CollabSync = activityCollabStatus(*entry.comment, currentUserID, l.now())
		}
		item.ReplyCount = replyCounts[parent]
		item.ReplyPreview = previewMap[parent]
		if item.ReplyPreview == nil {
			item.ReplyPreview = []types.ActivityReply{}
		}
		if item.TaskProgress != nil {
			if feedback, ok := feedbackByCommentID[item.ID]; ok {
				item.TaskProgress.Feedback = &feedback
			}
		}
		if item.BugProgress != nil {
			if feedback, ok := feedbackByCommentID[item.ID]; ok {
				item.BugProgress.Feedback = &feedback
			}
		}
		items = append(items, item)
	}

	nextCursor := ""
	if hasMore && len(entries) > 0 {
		nextCursor = encodeActivityCursor(entries[len(entries)-1].cursor())
	}
	permissions := resolveActivityTimelinePermissions(true)
	if readOnly {
		permissions.CanComment, permissions.CanCreateTopic, permissions.CanReply, permissions.CanMention = false, false, false, false
		for i := range items {
			items[i].Permissions = types.ActivityItemPermissions{}
			for j := range items[i].ReplyPreview {
				items[i].ReplyPreview[j].Permissions = types.ActivityItemPermissions{}
			}
		}
	}
	requirementID, spaceID := l.resolveActivityObjectContext(objectType, objectID)
	return &types.ActivityTimelineResponse{
		ObjectType:        objectType,
		ObjectID:          objectID,
		RequirementID:     requirementID,
		SpaceID:           spaceID,
		Items:             items,
		NextCursor:        nextCursor,
		HasMore:           hasMore,
		Permissions:       permissions,
		ServerTime:        l.now().UnixMilli(),
		CollabSyncTargets: collabSyncTargets,
	}, nil
}

// ListMentionInbox returns explicit mentions and Abee progress comments on
// the user's currently assigned tasks and Bugs during the same seven-day window. The
// workbench still hydrates and authorizes each entity by its real object type.
// The Mongo store returns summaries only; LoadMentionInboxDetails fills content.
func (l *ActivityLogic) ListMentionInbox(userID string, since time.Time) ([]ActivityMentionInboxItem, error) {
	if l == nil || l.store == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	store, ok := l.store.(activityMentionInboxStore)
	if !ok {
		return nil, ErrActivityStoreNotConfigured
	}
	userID = strings.TrimSpace(userID)
	assignedTaskIDs, err := l.workbenchInboxAssignedTaskIDs(userID)
	if err != nil {
		return nil, err
	}
	assignedBugIDs, err := l.workbenchInboxAssignedBugIDs(userID)
	if err != nil {
		return nil, err
	}
	docs, err := store.ListMentionInbox(l.ctx, userID, since, assignedTaskIDs, assignedBugIDs)
	if err != nil {
		return nil, err
	}
	items := make([]ActivityMentionInboxItem, 0, len(docs))
	for _, doc := range docs {
		read := false
		for _, readUserID := range doc.WorkbenchReadBy {
			if strings.TrimSpace(readUserID) == userID {
				read = true
				break
			}
		}
		items = append(items, ActivityMentionInboxItem{
			ID:           strings.TrimSpace(doc.ID),
			ParentItemID: strings.TrimSpace(doc.ParentItemID),
			ObjectType:   strings.TrimSpace(doc.ObjectType),
			ObjectID:     strings.TrimSpace(doc.ObjectID),
			Content:      activityMentionInboxContent(doc),
			OccurredAt:   doc.OccurredAt.UTC(),
			AuthorID:     strings.TrimSpace(doc.Author.ID),
			AuthorName:   strings.TrimSpace(doc.Author.Name),
			AuthorAvatar: strings.TrimSpace(doc.Author.AvatarURL),
			Read:         read,
			Origin:       doc.Origin,
			TaskProgress: doc.TaskProgress,
			BugProgress:  doc.BugProgress,
		})
	}
	return items, nil
}

// LoadMentionInboxDetails fills the content fields ListMentionInbox leaves out,
// for one page of items in a single query. Items whose comment disappeared in
// between are dropped; order and read state are kept from the summary.
func (l *ActivityLogic) LoadMentionInboxDetails(items []ActivityMentionInboxItem) ([]ActivityMentionInboxItem, error) {
	if len(items) == 0 {
		return items, nil
	}
	if l == nil || l.store == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	store, ok := l.store.(activityMentionInboxStore)
	if !ok {
		return nil, ErrActivityStoreNotConfigured
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	docs, err := store.FindMentionInboxDetails(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]activityCommentDocument, len(docs))
	for _, doc := range docs {
		byID[strings.TrimSpace(doc.ID)] = doc
	}
	out := make([]ActivityMentionInboxItem, 0, len(items))
	for _, item := range items {
		doc, found := byID[item.ID]
		if !found {
			continue
		}
		item.Content = activityMentionInboxContent(doc)
		item.Origin = doc.Origin
		item.TaskProgress = doc.TaskProgress
		item.BugProgress = doc.BugProgress
		out = append(out, item)
	}
	return out, nil
}

func activityMentionInboxContent(doc activityCommentDocument) string {
	if content := strings.TrimSpace(doc.Content.Raw); content != "" {
		return content
	}
	return strings.TrimSpace(doc.Title)
}

// MarkMentionInboxRead persists per-user Activity inbox state directly beside
// the Mongo comment. It rechecks current assignment rather than trusting the
// comment's historical next handler. Callers can fall back to the legacy PG inbox.
func (l *ActivityLogic) MarkMentionInboxRead(userID, commentID string) (bool, error) {
	if l == nil || l.store == nil {
		return false, ErrActivityStoreNotConfigured
	}
	store, ok := l.store.(activityMentionInboxStore)
	if !ok {
		return false, ErrActivityStoreNotConfigured
	}
	userID = strings.TrimSpace(userID)
	assignedTaskIDs, err := l.workbenchInboxAssignedTaskIDs(userID)
	if err != nil {
		return false, err
	}
	assignedBugIDs, err := l.workbenchInboxAssignedBugIDs(userID)
	if err != nil {
		return false, err
	}
	return store.MarkMentionInboxRead(l.ctx, userID, commentID, l.now().Add(-7*24*time.Hour), assignedTaskIDs, assignedBugIDs)
}

func (l *ActivityLogic) CreateComment(req *types.CreateActivityCommentRequest) (*types.ActivityTimelineItem, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrActivityInvalidRequest)
	}
	var publish activityCollabPublish
	if req.CollabSync != nil {
		if !validActivityCollabPublish(req.ClientRequestID, req.CollabSync) {
			return nil, ErrActivityInvalidRequest
		}
		raw, _ := json.Marshal(req)
		publish = activityCollabPublish{
			id:   uuid.NewSHA1(uuid.NameSpaceOID, []byte(notifications.Key("activity-comment", l.currentUserID(), strings.TrimSpace(req.ObjectType), strings.TrimSpace(req.ObjectID), req.ClientRequestID))).String(),
			hash: notifications.Key(string(raw)),
			sync: req.CollabSync,
		}
	}
	return l.createTopLevel(types.ActivityItemTypeComment, req.ObjectType, req.ObjectID, "", req.Content, req.ContentFormat, req.MentionedUserIDs, req.Attachments, req.UserType, "", nil, publish)
}

func (l *ActivityLogic) CreateTopic(req *types.CreateActivityTopicRequest) (*types.ActivityTimelineItem, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrActivityInvalidRequest)
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: title must not be blank", ErrActivityValidation)
	}
	if len([]rune(title)) > types.ActivityTopicTitleMaxLength {
		return nil, fmt.Errorf("%w: title exceeds maximum length of %d", ErrActivityValidation, types.ActivityTopicTitleMaxLength)
	}
	// 校验并组装 detail
	var detail map[string]any
	if req.SubType == types.ActivityTopicSubTypeProgress && req.RiskType != "" {
		var err error
		detail, err = l.validateAndBuildRiskDetail(req.RiskType)
		if err != nil {
			return nil, err
		}
	}
	item, err := l.createTopLevel(types.ActivityItemTypeTopic, req.ObjectType, req.ObjectID, title, req.Content, req.ContentFormat, req.MentionedUserIDs, req.Attachments, "", req.SubType, detail, activityCollabPublish{})
	if err != nil {
		return nil, err
	}
	// 进展 topic 创建后同步刷新项目健康度
	if req.ObjectType == "project" && req.SubType == "progress" {
		l.syncProjectHealthStatusFromProgress(req.ObjectID)
	}
	return item, nil
}

func (l *ActivityLogic) validateAndBuildRiskDetail(riskType string) (map[string]any, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.EnumConfigsModel == nil {
		return nil, fmt.Errorf("enum config model is not configured")
	}
	rows, err := l.svcCtx.EnumConfigsModel.FindByEntityTypeAndKeys(l.ctx, "project", []string{"healthStatus"}, false)
	if err != nil {
		return nil, fmt.Errorf("query healthStatus enum configs: %w", err)
	}
	allowed := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row != nil {
			allowed[row.ItemKey] = struct{}{}
		}
	}
	if _, ok := allowed[riskType]; !ok {
		supported := make([]string, 0, len(allowed))
		for k := range allowed {
			supported = append(supported, k)
		}
		sort.Strings(supported)
		return nil, fmt.Errorf("%w: unsupported riskType %q; supported active values: %s", ErrActivityValidation, riskType, strings.Join(supported, ", "))
	}
	return map[string]any{"riskType": riskType}, nil
}

// syncProjectHealthStatusFromProgress 查询项目最新一条进展 topic 的 riskType，与当前 health_status 不一致时同步刷新。
func (l *ActivityLogic) syncProjectHealthStatusFromProgress(projectID string) {
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectRepo == nil || l.store == nil {
		return
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return
	}
	docs, err := l.store.ListComments(l.ctx, activityTimelineFilter{
		ObjectType: "project", ObjectID: projectID,
		ItemTypes: []string{types.ActivityItemTypeTopic},
		PageSize:  50,
	})
	if err != nil {
		return
	}
	latestRiskType := ""
	for _, doc := range docs {
		if doc.SubType == "progress" && doc.Detail != nil {
			if rt, ok := doc.Detail["riskType"].(string); ok && rt != "" {
				latestRiskType = rt
				break
			}
		}
	}
	current, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return
	}
	if strings.EqualFold(current.HealthStatus, latestRiskType) {
		return
	}
	newHealth := latestRiskType
	if newHealth == "" {
		newHealth = "normal"
	}
	actor := strings.TrimSpace(current.UpdatedBy)
	if actor == "" {
		actor = strings.TrimSpace(current.CreatedBy)
	}
	if err := l.svcCtx.ProjectRepo.UpdateHealthStatus(l.ctx, projectID, newHealth, actor); err != nil {
		return
	}
	before := repo.ProjectRecord{HealthStatus: current.HealthStatus}
	after := repo.ProjectRecord{HealthStatus: newHealth}
	_ = enqueueProjectPatchActivityEvents(l.ctx, l.svcCtx, before, after)
}

func (l *ActivityLogic) createTopLevel(itemType, objectTypeRaw, objectIDRaw, title, contentRaw, formatRaw string, mentionedIDs []string, attachmentInputs []types.ActivityAttachmentInput, userType, subType string, detail map[string]any, publish activityCollabPublish) (*types.ActivityTimelineItem, error) {
	if l == nil || l.store == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	objectType, objectID, err := normalizeActivityObject(objectTypeRaw, objectIDRaw)
	if err != nil {
		return nil, err
	}
	if err := l.authorizeFeedbackActivityMutation(objectType, objectID); err != nil {
		return nil, err
	}
	maxLen := types.ActivityCommentPlainTextMaxLength
	if itemType == types.ActivityItemTypeTopic {
		maxLen = types.ActivityTopicPlainTextMaxLength
	}
	content, _, err := normalizeActivityContent(contentRaw, formatRaw, maxLen, len(attachmentInputs) > 0)
	if err != nil {
		return nil, err
	}
	actor, err := l.resolveActivityCommentActor(userType)
	if err != nil {
		return nil, err
	}
	if publish.id != "" {
		if actor.Type != activityActorUser {
			return nil, ErrActivityForbidden
		}
		existing, err := l.store.LookupComment(l.ctx, itemType, publish.id)
		if err == nil {
			if existing.PublishRequestHash != publish.hash || existing.DeletedAt != nil {
				return nil, ErrActivityConflict
			}
			if err := l.completeCollabPublish(&existing); err != nil {
				return nil, err
			}
			if err := l.hydrateActivityAttachmentDocuments([]*activityCommentDocument{&existing}); err != nil {
				return nil, err
			}
			item := commentDocumentToTimelineItem(existing, l.currentUserID())
			item.CollabSync = l.syncPublishedActivity(existing, publish.sync)
			return &item, nil
		}
		if !errors.Is(err, ErrActivityNotFound) {
			return nil, err
		}
	}
	mentions, err := l.snapshotMentionUsers(mentionedIDs)
	if err != nil {
		return nil, err
	}
	now := l.now().UTC()
	sequence, err := l.store.NextSequence(l.ctx)
	if err != nil {
		return nil, err
	}
	doc := activityCommentDocument{
		ID:              uuid.NewString(),
		ObjectType:      objectType,
		ObjectID:        objectID,
		ItemType:        itemType,
		SubType:         subType,
		Author:          actor,
		Title:           title,
		Content:         activityContentDocument{Format: content.Format, Raw: content.Raw},
		Mentions:        mentions,
		Detail:          detail,
		OccurredAt:      now,
		CreatedAt:       now,
		UpdatedAt:       now,
		Sequence:        sequence,
		CommentRevision: 1,
	}
	if publish.id != "" {
		doc.ID = publish.id
		doc.PublishRequestHash = publish.hash
		doc.PublishReady = len(attachmentInputs) == 0
		l.captureCollabPublish(&doc, publish.sync, attachmentInputs)
	}
	if itemType == types.ActivityItemTypeTopic {
		doc.Status = activityTopicStatusOpen
	}
	doc.ContextSearch = activityCommentContextSearch(doc)
	if err := l.store.InsertComment(l.ctx, doc); err != nil {
		if publish.id != "" && mongo.IsDuplicateKeyError(err) {
			return nil, ErrActivityConflict
		}
		return nil, err
	}
	wasPending := doc.PublishCollab != nil && !doc.PublishReady
	if doc.PublishCollab != nil {
		if err := l.completeCollabPublish(&doc); err != nil {
			return nil, err
		}
	} else {
		attachments, err := l.bindActivityAttachments(doc, attachmentInputs)
		if err != nil {
			_ = l.store.SoftDeleteComment(l.ctx, doc.ItemType, doc.ID, doc.Author.ID, l.now().UTC())
			return nil, err
		}
		doc.Attachments = attachments
		if publish.id != "" && !doc.PublishReady {
			doc.PublishReady = true
			if _, err := l.store.UpdateComment(l.ctx, doc); err != nil {
				return nil, err
			}
		}
	}
	item := commentDocumentToTimelineItem(doc, l.currentUserID())
	if !wasPending {
		l.onActivityPublished(doc, item)
	}
	item.CollabSync = l.syncPublishedActivity(doc, publish.sync)
	return &item, nil
}

func (l *ActivityLogic) CreateReply(parentItemType, itemID string, req *types.CreateActivityReplyRequest) (*types.ActivityReply, error) {
	if l == nil || l.store == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrActivityInvalidRequest)
	}
	if req.CollabSync != nil {
		return nil, fmt.Errorf("%w: collaboration sync is only supported for top-level comments", ErrActivityInvalidRequest)
	}
	parentType, err := normalizeReplyParentType(parentItemType)
	if err != nil {
		return nil, err
	}
	parentID := strings.TrimSpace(itemID)
	if parentID == "" {
		return nil, fmt.Errorf("%w: itemId is required", ErrActivityInvalidRequest)
	}
	thread, err := l.resolveReplyThread(parentType, parentID)
	if err != nil {
		return nil, err
	}
	if err := l.authorizeFeedbackActivityMutation(thread.objectType, thread.objectID); err != nil {
		return nil, err
	}
	actor, err := l.resolveActivityCommentActor(req.UserType)
	if err != nil {
		return nil, err
	}
	if !allowsSelfActivityReply(thread) && isSelfActivityReply(actor.ID, thread.targetAuthorID) {
		return nil, ErrActivityForbidden
	}
	content, _, err := normalizeActivityContent(req.Content, req.ContentFormat, types.ActivityCommentPlainTextMaxLength, len(req.Attachments) > 0)
	if err != nil {
		return nil, err
	}
	mentions, err := l.snapshotMentionUsers(req.MentionedUserIDs)
	if err != nil {
		return nil, err
	}
	replyID, requestHash := uuid.NewString(), ""
	if req.ClientRequestID != "" {
		if len(req.ClientRequestID) < 8 || len(req.ClientRequestID) > 100 {
			return nil, ErrActivityInvalidRequest
		}
		replyID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(l.currentUserID()+":"+req.ClientRequestID)).String()
		raw, _ := json.Marshal(req)
		requestHash = notifications.Key(parentType, parentID, string(raw))
		existing, lookupErr := l.store.LookupComment(l.ctx, "reply", replyID)
		if lookupErr == nil {
			if existing.ReplyRequestHash != requestHash || existing.DeletedAt != nil {
				return nil, ErrActivityConflict
			}
			if err := l.completeCollabPublish(&existing); err != nil {
				return nil, err
			}
			if !existing.ReplyReady {
				return nil, ErrActivityConflict
			}
			if err := l.hydrateActivityAttachmentDocuments([]*activityCommentDocument{&existing}); err != nil {
				return nil, err
			}
			reply := commentDocumentToReply(existing, l.currentUserID())
			return &reply, nil
		}
		if !errors.Is(lookupErr, ErrActivityNotFound) {
			return nil, lookupErr
		}
	}
	now := l.now().UTC()
	sequence, err := l.store.NextSequence(l.ctx)
	if err != nil {
		return nil, err
	}
	doc := activityCommentDocument{
		ID:               replyID,
		ReplyRequestHash: requestHash,
		ObjectType:       thread.objectType,
		ObjectID:         thread.objectID,
		ItemType:         types.ActivityItemTypeReply,
		ParentItemType:   thread.rootType,
		ParentItemID:     thread.rootID,
		Author:           actor,
		Content:          activityContentDocument{Format: content.Format, Raw: content.Raw},
		Mentions:         mentions,
		OccurredAt:       now,
		CreatedAt:        now,
		UpdatedAt:        now,
		Sequence:         sequence,
		CommentRevision:  1,
	}
	if thread.replyTo != nil {
		doc.ReplyToItemID = thread.replyTo.ID
		doc.ReplyToAuthor = thread.replyTo.Author
	}
	doc.ContextSearch = activityCommentContextSearch(doc)
	if err := l.store.InsertComment(l.ctx, doc); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return nil, ErrActivityConflict
		}
		return nil, err
	}
	attachments, err := l.bindActivityAttachments(doc, req.Attachments)
	if err != nil {
		_ = l.store.SoftDeleteComment(l.ctx, doc.ItemType, doc.ID, doc.Author.ID, l.now().UTC())
		return nil, err
	}
	doc.Attachments = attachments
	if requestHash != "" {
		doc.ReplyReady = true
		if _, err = l.store.UpdateComment(l.ctx, doc); err != nil {
			return nil, err
		}
	}
	reply := commentDocumentToReply(doc, l.currentUserID())
	notifyParentType, notifyParentID := thread.rootType, thread.rootID
	if thread.replyTo != nil {
		notifyParentType, notifyParentID = types.ActivityItemTypeReply, thread.replyTo.ID
	}
	l.notifyReply(doc, notifyParentType, notifyParentID)
	l.enqueueActivityTaskProgressTrigger(doc, "CREATED", thread.taskProgressRoot)
	return &reply, nil
}

func (l *ActivityLogic) ListReplies(parentItemType, itemID string, query *types.ActivityRepliesQuery) (*types.ActivityRepliesResponse, error) {
	parentType, err := normalizeReplyParentType(parentItemType)
	if err != nil {
		return nil, err
	}
	parentID := strings.TrimSpace(itemID)
	if parentID == "" {
		return nil, fmt.Errorf("%w: itemId is required", ErrActivityInvalidRequest)
	}
	objectType, objectID, err := l.resolveParentObject(parentType, parentID)
	if err != nil {
		return nil, err
	}
	if err := l.authorizeFeedbackActivityObject(objectType, objectID); err != nil {
		return nil, err
	}
	pageSize := normalizeActivityPageSize(0)
	cursorText := ""
	if query != nil {
		pageSize = normalizeActivityPageSize(query.PageSize)
		cursorText = query.Cursor
	}
	readOnly, err := l.feedbackActivityReadOnly(objectType, objectID)
	if err != nil {
		return nil, err
	}
	replies, nextCursor, hasMore, err := l.listRepliesPage(parentType, parentID, pageSize, cursorText)
	if err != nil {
		return nil, err
	}
	if readOnly {
		for i := range replies {
			replies[i].Permissions = types.ActivityItemPermissions{}
		}
	}
	return &types.ActivityRepliesResponse{ParentItemType: parentType, ItemID: parentID, Replies: replies, NextCursor: nextCursor, HasMore: hasMore}, nil
}

func (l *ActivityLogic) listRepliesPage(parentType, parentID string, pageSize int, cursorText string, starts ...time.Time) ([]types.ActivityReply, string, bool, error) {
	if l == nil || l.store == nil {
		return nil, "", false, ErrActivityStoreNotConfigured
	}
	cursor, err := decodeActivityCursor(strings.TrimSpace(cursorText))
	if err != nil {
		return nil, "", false, err
	}
	start := time.Time{}
	if len(starts) > 0 {
		start = starts[0]
	}
	docs, err := l.store.ListComments(l.ctx, activityTimelineFilter{OccurredAfter: start, ItemTypes: []string{types.ActivityItemTypeReply}, ParentType: parentType, ParentID: parentID, Cursor: cursor, PageSize: pageSize + 1, Ascending: true, IncludeDeleted: true})
	if err != nil {
		return nil, "", false, err
	}
	sort.SliceStable(docs, func(i, j int) bool {
		return activityEntryLess(activityTimelineEntry{id: docs[i].ID, occurredAt: docs[i].OccurredAt, sequence: docs[i].Sequence}, activityTimelineEntry{id: docs[j].ID, occurredAt: docs[j].OccurredAt, sequence: docs[j].Sequence}, true)
	})
	if err := l.hydrateAttachments(docs); err != nil {
		return nil, "", false, err
	}
	hasMore := len(docs) > pageSize
	if hasMore {
		docs = docs[:pageSize]
	}
	replies := make([]types.ActivityReply, 0, len(docs))
	currentUserID := l.currentUserID()
	for _, doc := range docs {
		replies = append(replies, commentDocumentToReply(doc, currentUserID))
	}
	nextCursor := ""
	if hasMore && len(docs) > 0 {
		last := docs[len(docs)-1]
		nextCursor = encodeActivityCursor(activityCursor{OccurredAt: last.OccurredAt.UnixMilli(), Sequence: last.Sequence, ID: last.ID})
	}
	return replies, nextCursor, hasMore, nil
}

func (l *ActivityLogic) PatchComment(commentID string, req *types.UpdateActivityCommentRequest) (*types.ActivityTimelineItem, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrActivityInvalidRequest)
	}
	doc, err := l.patchCommentLike(types.ActivityItemTypeComment, strings.TrimSpace(commentID), nil, &req.Content, req.ContentFormat, req.MentionedUserIDs, nil, req.Attachments, req.RetainedAttachmentIDs, nil)
	if err != nil {
		return nil, err
	}
	if err := l.hydrateActivityAttachments(&doc); err != nil {
		return nil, err
	}
	item := commentDocumentToTimelineItem(doc, l.currentUserID())
	l.notifyActivityMentions(doc, item)
	l.enqueueActivityTaskProgressTrigger(doc, "UPDATED", false)
	return &item, nil
}

func (l *ActivityLogic) PatchTopic(topicID string, req *types.UpdateActivityTopicRequest) (*types.ActivityTimelineItem, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrActivityInvalidRequest)
	}
	var detail *map[string]any
	if req.RiskType != nil {
		// subType=progress 时校验；非 progress 传 riskType 会在 validateAndBuild 中忽略（但不应报错，前端可自由传）
		d, err := l.validateAndBuildRiskDetail(*req.RiskType)
		if err != nil {
			return nil, err
		}
		detail = &d
	}
	doc, err := l.patchCommentLike(types.ActivityItemTypeTopic, strings.TrimSpace(topicID), req.Title, req.Content, req.ContentFormat, req.MentionedUserIDs, req.Status, nil, nil, detail)
	if err != nil {
		return nil, err
	}
	if err := l.hydrateActivityAttachments(&doc); err != nil {
		return nil, err
	}
	item := commentDocumentToTimelineItem(doc, l.currentUserID())
	if req.Content != nil {
		l.notifyActivityMentions(doc, item)
	}
	// 进展 topic 编辑后同步刷新项目健康度
	if doc.ObjectType == "project" && doc.SubType == "progress" {
		l.syncProjectHealthStatusFromProgress(doc.ObjectID)
	}
	return &item, nil
}

func (l *ActivityLogic) PatchReply(replyID string, req *types.UpdateActivityReplyRequest) (*types.ActivityReply, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrActivityInvalidRequest)
	}
	doc, err := l.patchCommentLike(types.ActivityItemTypeReply, strings.TrimSpace(replyID), nil, &req.Content, req.ContentFormat, req.MentionedUserIDs, nil, req.Attachments, req.RetainedAttachmentIDs, nil)
	if err != nil {
		return nil, err
	}
	if err := l.hydrateActivityAttachments(&doc); err != nil {
		return nil, err
	}
	reply := commentDocumentToReply(doc, l.currentUserID())
	l.notifyActivityMentions(doc, types.ActivityTimelineItem{ID: reply.ID, ObjectID: reply.ObjectID, ObjectType: reply.ObjectType})
	l.enqueueActivityTaskProgressTrigger(doc, "UPDATED", l.replyTargetsTaskProgress(doc))
	return &reply, nil
}

func (l *ActivityLogic) patchCommentLike(itemType, id string, title *string, content *string, format string, mentionedIDs []string, status *string, attachmentInputs []types.ActivityAttachmentInput, retainedAttachmentIDs *[]string, detail *map[string]any) (activityCommentDocument, error) {
	if l == nil || l.store == nil {
		return activityCommentDocument{}, ErrActivityStoreNotConfigured
	}
	if id == "" {
		return activityCommentDocument{}, fmt.Errorf("%w: id is required", ErrActivityInvalidRequest)
	}
	existing, err := l.store.GetComment(l.ctx, itemType, id)
	if err != nil {
		return activityCommentDocument{}, err
	}
	if err := l.authorizeFeedbackActivityMutation(existing.ObjectType, existing.ObjectID); err != nil {
		return activityCommentDocument{}, err
	}
	currentUserID := l.currentUserID()
	if currentUserID == "" {
		return activityCommentDocument{}, ErrActivityForbidden
	}
	// 创建者、系统管理员、空间管理员可编辑
	isAdmin := IsAdminFromCtx(l.ctx) || IsSpaceAdminFromCtx(l.ctx)
	if strings.TrimSpace(existing.Author.ID) != currentUserID && !isAdmin {
		return activityCommentDocument{}, fmt.Errorf("%w: 仅创建人、系统管理员或空间管理员可编辑此%s", ErrActivityForbidden, itemType)
	}
	if existing.DeletedAt != nil {
		return activityCommentDocument{}, ErrActivityConflict
	}
	next := existing
	topicResolved := false
	if content != nil {
		maxLen := types.ActivityCommentPlainTextMaxLength
		if itemType == types.ActivityItemTypeTopic {
			maxLen = types.ActivityTopicPlainTextMaxLength
		}
		normalized, _, err := normalizeActivityContent(*content, format, maxLen, itemType == types.ActivityItemTypeReply && (len(attachmentInputs) > 0 || (retainedAttachmentIDs != nil && len(*retainedAttachmentIDs) > 0)))
		if err != nil {
			return activityCommentDocument{}, err
		}
		next.Content = activityContentDocument{Format: normalized.Format, Raw: normalized.Raw}
		mentions, err := l.snapshotMentionUsers(mentionedIDs)
		if err != nil {
			return activityCommentDocument{}, err
		}
		next.Mentions = mentions
		if next.Content.Raw != existing.Content.Raw || next.Content.Format != existing.Content.Format {
			next.Edited = true
		}
	}
	if title != nil {
		nextTitle := strings.TrimSpace(*title)
		if nextTitle == "" {
			return activityCommentDocument{}, fmt.Errorf("%w: title must not be blank", ErrActivityValidation)
		}
		if len([]rune(nextTitle)) > types.ActivityTopicTitleMaxLength {
			return activityCommentDocument{}, fmt.Errorf("%w: title exceeds maximum length of %d", ErrActivityValidation, types.ActivityTopicTitleMaxLength)
		}
		next.Title = nextTitle
		if next.Title != existing.Title {
			next.Edited = true
		}
	}
	if status != nil {
		normalizedStatus, err := normalizeTopicStatus(*status)
		if err != nil {
			return activityCommentDocument{}, err
		}
		if existing.Status != activityTopicStatusResolved && normalizedStatus == activityTopicStatusResolved {
			topicResolved = true
		}
		next.Status = normalizedStatus
	}
	if detail != nil {
		next.Detail = *detail
	}
	newAttachments := []types.ActivityAttachmentData(nil)
	if len(attachmentInputs) > 0 {
		var err error
		newAttachments, err = l.bindActivityAttachments(next, attachmentInputs)
		if err != nil {
			return activityCommentDocument{}, err
		}
	}
	if retainedAttachmentIDs != nil {
		retainedIDs := append([]string(nil), (*retainedAttachmentIDs)...)
		for _, attachment := range newAttachments {
			retainedIDs = append(retainedIDs, attachment.ID)
		}
		if err := l.retainActivityAttachments(next, retainedIDs); err != nil {
			return activityCommentDocument{}, err
		}
	}
	next.UpdatedAt = l.now().UTC()
	next.UpdatedBy = currentUserID
	next.CommentRevision = max(existing.CommentRevision, 1) + 1
	updated, err := l.store.UpdateComment(l.ctx, next)
	if err == nil && topicResolved {
		l.notifyTopicResolved(updated)
	}
	return updated, err
}

func (l *ActivityLogic) DeleteComment(id string) (types.ActivityDeletedItemRef, error) {
	return l.deleteCommentLike(types.ActivityItemTypeComment, id)
}
func (l *ActivityLogic) DeleteTopic(id string) error {
	// 删除前读取 topic 信息，用于删除后同步健康度
	doc, err := l.store.GetComment(l.ctx, types.ActivityItemTypeTopic, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if _, err := l.deleteCommentLike(types.ActivityItemTypeTopic, id); err != nil {
		return err
	}
	// 进展 topic 删除后同步刷新项目健康度
	if doc.ObjectType == "project" && doc.SubType == "progress" {
		l.syncProjectHealthStatusFromProgress(doc.ObjectID)
	}
	return nil
}
func (l *ActivityLogic) DeleteReply(id string) (types.ActivityDeletedItemRef, error) {
	return l.deleteCommentLike(types.ActivityItemTypeReply, id)
}

// deleteCommentLike 软删一条动态区条目，并把它所挂的宿主一并返回。
//
// 返回宿主不是给前端用的，是给下游事件用的：删除请求没有 body、原先响应也是空的，
// event-consumer 的 activity payload builder 因此取不到 objectType / objectId，
// 发出去的 activity.*.deleted 事件宿主为空，webhook 扇出判不出该推给谁。
// 宿主信息在删除前的 existing 里本来就有，顺手带出来即可，不必额外查一次。
func (l *ActivityLogic) deleteCommentLike(itemType, id string) (types.ActivityDeletedItemRef, error) {
	if l == nil || l.store == nil {
		return types.ActivityDeletedItemRef{}, ErrActivityStoreNotConfigured
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return types.ActivityDeletedItemRef{}, fmt.Errorf("%w: id is required", ErrActivityInvalidRequest)
	}
	existing, err := l.store.GetComment(l.ctx, itemType, id)
	if errors.Is(err, ErrActivityNotFound) {
		// 已经不在了：保持原来的幂等语义（不报错），宿主自然也无从谈起。
		return types.ActivityDeletedItemRef{}, nil
	}
	if err != nil {
		return types.ActivityDeletedItemRef{}, err
	}
	if err := l.authorizeFeedbackActivityMutation(existing.ObjectType, existing.ObjectID); err != nil {
		return types.ActivityDeletedItemRef{}, err
	}
	currentUserID := l.currentUserID()
	if currentUserID == "" || strings.TrimSpace(existing.Author.ID) != currentUserID {
		return types.ActivityDeletedItemRef{}, ErrActivityForbidden
	}
	ref := types.ActivityDeletedItemRef{
		ID:         strings.TrimSpace(existing.ID),
		ItemType:   strings.TrimSpace(existing.ItemType),
		ObjectType: strings.TrimSpace(existing.ObjectType),
		ObjectID:   strings.TrimSpace(existing.ObjectID),
	}
	attachmentIDs := l.activityAttachmentIDs(existing.ItemType, existing.ID)
	if err := l.store.SoftDeleteComment(l.ctx, itemType, id, currentUserID, l.now().UTC()); errors.Is(err, ErrActivityNotFound) {
		return types.ActivityDeletedItemRef{}, nil
	} else {
		if err != nil {
			return types.ActivityDeletedItemRef{}, err
		}
		for _, attachmentID := range attachmentIDs {
			dispatchContextFileChange(l.ctx, l.svcCtx, "activity_attachment", attachmentID)
		}
		return ref, nil
	}
}

func (l *ActivityLogic) activityAttachmentIDs(itemType, itemID string) []string {
	if l == nil || l.svcCtx == nil || l.svcCtx.ActivityAttachmentsModel == nil {
		return nil
	}
	attachments, err := l.svcCtx.ActivityAttachmentsModel.FindByItem(l.ctx, itemType, itemID)
	if err != nil {
		l.Errorf("[context-sync] list activity attachments before parent deletion failed item_type=%s item_id=%s error_type=%T", itemType, itemID, err)
		return nil
	}
	ids := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		if attachment != nil && strings.TrimSpace(attachment.ID) != "" {
			ids = append(ids, strings.TrimSpace(attachment.ID))
		}
	}
	return ids
}

type activityReplyThread struct {
	rootType         string
	rootID           string
	objectType       string
	objectID         string
	targetAuthorID   string
	replyTo          *activityCommentDocument
	taskProgressRoot bool
}

func isTaskProgressComment(document activityCommentDocument) bool {
	if document.Origin == nil {
		return false
	}
	return document.Origin.Type == "task_progress_comment" || document.Origin.Type == "task_progress_daily"
}

func (l *ActivityLogic) replyTargetsTaskProgress(document activityCommentDocument) bool {
	if l == nil || l.store == nil || document.ItemType != types.ActivityItemTypeReply || document.ParentItemID == "" {
		return false
	}
	root, err := l.store.LookupComment(l.ctx, document.ParentItemType, document.ParentItemID)
	return err == nil && isTaskProgressComment(root)
}

func (l *ActivityLogic) enqueueActivityTaskProgressTrigger(document activityCommentDocument, operation string, abeeReply bool) {
	if l == nil || l.svcCtx == nil || l.svcCtx.TaskProgress == nil || document.ItemType == types.ActivityItemTypeTopic {
		return
	}
	input := taskprogress.TriggerInput{
		Operation: operation, CommentID: document.ID, CommentRevision: max(document.CommentRevision, 1),
	}
	switch {
	case abeeReply && document.ObjectType == string(types.ActivityObjectTypeTask):
		input.WorkItemID = document.ObjectID
		input.TriggerType = taskprogress.TriggerAbeeCommentReplied
		input.CommentSource = "ABEE_REPLY"
	case document.ObjectType == string(types.ActivityObjectTypeTask):
		input.WorkItemID = document.ObjectID
		input.TriggerType = taskprogress.TriggerWorkItemCommentChanged
		input.CommentSource = "WORK_ITEM"
	case document.ObjectType == string(types.ActivityObjectTypeRequirement):
		input.RequirementID = document.ObjectID
		input.TriggerType = taskprogress.TriggerRequirementCommentChanged
		input.CommentSource = "REQUIREMENT"
	default:
		return
	}
	if err := l.svcCtx.TaskProgress.EnqueueTrigger(l.ctx, input); err != nil {
		l.Errorf("TaskProgress comment trigger enqueue failed object_type=%s object_id=%s comment_id=%s: %v", document.ObjectType, document.ObjectID, document.ID, err)
	}
}

func (l *ActivityLogic) resolveReplyThread(parentType, parentID string) (activityReplyThread, error) {
	switch parentType {
	case types.ActivityItemTypeComment, types.ActivityItemTypeTopic:
		parent, err := l.store.LookupComment(l.ctx, parentType, parentID)
		if err != nil {
			return activityReplyThread{}, err
		}
		return activityReplyThread{rootType: parentType, rootID: parentID, objectType: parent.ObjectType, objectID: parent.ObjectID, targetAuthorID: parent.Author.ID, taskProgressRoot: isTaskProgressComment(parent)}, nil
	case types.ActivityItemTypeSystemEvent:
		event, err := l.store.GetSystemEvent(l.ctx, parentID)
		if err != nil {
			return activityReplyThread{}, err
		}
		return activityReplyThread{rootType: parentType, rootID: parentID, objectType: event.ObjectType, objectID: event.ObjectID, targetAuthorID: event.Actor.ID}, nil
	case types.ActivityItemTypeReply:
		current, err := l.store.LookupComment(l.ctx, types.ActivityItemTypeReply, parentID)
		if err != nil {
			return activityReplyThread{}, err
		}
		rootType, rootID := current.ParentItemType, current.ParentItemID
		for i := 0; i < 8 && rootType == types.ActivityItemTypeReply && rootID != ""; i++ {
			ancestor, lookupErr := l.store.LookupComment(l.ctx, types.ActivityItemTypeReply, rootID)
			if lookupErr != nil {
				break
			}
			rootType, rootID = ancestor.ParentItemType, ancestor.ParentItemID
		}
		if rootType == "" || rootID == "" {
			return activityReplyThread{}, fmt.Errorf("%w: reply thread root is missing", ErrActivityInvalidRequest)
		}
		taskProgressRoot := false
		if rootType == types.ActivityItemTypeComment {
			if root, lookupErr := l.store.LookupComment(l.ctx, rootType, rootID); lookupErr == nil {
				taskProgressRoot = isTaskProgressComment(root)
			}
		}
		return activityReplyThread{rootType: rootType, rootID: rootID, objectType: current.ObjectType, objectID: current.ObjectID, targetAuthorID: current.Author.ID, replyTo: &current, taskProgressRoot: taskProgressRoot}, nil
	default:
		return activityReplyThread{}, fmt.Errorf("%w: invalid parentItemType", ErrActivityInvalidRequest)
	}
}

func (l *ActivityLogic) resolveParentObject(parentType, parentID string) (string, string, error) {
	thread, err := l.resolveReplyThread(parentType, parentID)
	if err != nil {
		return "", "", err
	}
	return thread.objectType, thread.objectID, nil
}

func (l *ActivityLogic) onActivityPublished(doc activityCommentDocument, item types.ActivityTimelineItem) {
	l.notifyActivityMentions(doc, item)
	l.enqueueActivityTaskProgressTrigger(doc, "CREATED", false)
}

func (l *ActivityLogic) notifyActivityMentions(doc activityCommentDocument, item types.ActivityTimelineItem) {
	if l == nil || len(doc.Mentions) == 0 {
		return
	}
	if l.mentionNotify != nil {
		l.mentionNotify(doc, item)
		return
	}
	if l.svcCtx == nil {
		return
	}
	mentionedIDs := make([]string, 0, len(doc.Mentions))
	for _, mention := range doc.Mentions {
		mentionedIDs = append(mentionedIDs, mention.UserID)
	}
	targets := larknotify.ResolveCommentMentionDMTargets(l.ctx, larknotify.CommentMentionPush{MentionedUserIDs: mentionedIDs, CommenterUserID: doc.Author.ID}, l.svcCtx.UsersModel)
	entity := l.activityNotifyEntityDisplay(item.ObjectType, item.ObjectID)
	larknotify.SendCommentMentionAsync(l.ctx, l.svcCtx.ConfPtr(), larknotify.CommentMentionPush{
		EntityID:         item.ObjectID,
		EntityURL:        l.activityNotifyEntityURL(item.ObjectType, item.ObjectID),
		EntityNo:         entity.No,
		EntityTitle:      activityNotifyTypedTitle(item.ObjectType, entity.Title),
		CommentID:        doc.ID,
		ItemType:         doc.ItemType,
		ParentItemType:   doc.ParentItemType,
		ParentItemID:     doc.ParentItemID,
		CommenterUserID:  doc.Author.ID,
		CommenterName:    doc.Author.Name,
		Content:          doc.Content.Raw,
		CommentTime:      doc.CreatedAt,
		MentionedUserIDs: mentionedIDs,
	}, l.svcCtx.UsersModel, l.svcCtx.LarkOpenAPIClient, targets)
}

func (l *ActivityLogic) notifyReply(reply activityCommentDocument, parentType, parentID string) {
	if l == nil || l.svcCtx == nil {
		return
	}
	l.notifyActivityMentions(reply, types.ActivityTimelineItem{ID: reply.ID, ObjectID: reply.ObjectID, ObjectType: reply.ObjectType})
	var recipientID string
	switch parentType {
	case types.ActivityItemTypeComment, types.ActivityItemTypeTopic, types.ActivityItemTypeReply:
		parent, err := l.store.LookupComment(l.ctx, parentType, parentID)
		if err != nil {
			return
		}
		recipientID = parent.Author.ID
	case types.ActivityItemTypeSystemEvent:
		parent, err := l.store.GetSystemEvent(l.ctx, parentID)
		if err != nil {
			return
		}
		recipientID = parent.Actor.ID
	}
	if recipientID == "" || recipientID == reply.Author.ID {
		return
	}
	targets := larknotify.ResolveSingleUserDMTarget(l.ctx, recipientID, l.svcCtx.UsersModel)
	entity := l.activityNotifyEntityDisplay(reply.ObjectType, reply.ObjectID)
	larknotify.SendReplyNotificationAsync(l.svcCtx.ConfPtr(), larknotify.ReplyNotificationPush{
		EntityID:        reply.ObjectID,
		EntityURL:       l.activityNotifyEntityURL(reply.ObjectType, reply.ObjectID),
		EntityNo:        entity.No,
		EntityTitle:     activityNotifyTypedTitle(reply.ObjectType, entity.Title),
		ParentItemType:  reply.ParentItemType,
		ParentItemID:    reply.ParentItemID,
		ReplyID:         reply.ID,
		ReplierName:     reply.Author.Name,
		Content:         reply.Content.Raw,
		ReplyTime:       reply.CreatedAt,
		RecipientUserID: recipientID,
	}, l.svcCtx.LarkOpenAPIClient, targets)
}

func (l *ActivityLogic) notifyTopicResolved(topic activityCommentDocument) {
	if l == nil || l.svcCtx == nil || topic.Author.ID == "" || topic.Author.ID == l.currentUserID() {
		return
	}
	targets := larknotify.ResolveSingleUserDMTarget(l.ctx, topic.Author.ID, l.svcCtx.UsersModel)
	resolverName := l.currentUserID()
	if actor, err := l.currentActivityActor(); err == nil {
		resolverName = actor.Name
	}
	entity := l.activityNotifyEntityDisplay(topic.ObjectType, topic.ObjectID)
	larknotify.SendTopicResolvedAsync(l.svcCtx.ConfPtr(), larknotify.TopicResolvedPush{
		EntityID: topic.ObjectID, EntityURL: l.activityNotifyEntityURL(topic.ObjectType, topic.ObjectID), EntityNo: entity.No, EntityTitle: activityNotifyTypedTitle(topic.ObjectType, entity.Title), TopicTitle: topic.Title,
		ResolverName: resolverName, ResolvedTime: l.now().UTC(), RecipientUserID: topic.Author.ID,
	}, l.svcCtx.LarkOpenAPIClient, targets)
}

type activityNotifyEntityDisplay struct {
	Title string
	No    string
}

// activityNotifyEntityDisplay 查询动态对象的展示名称和业务编号。
// 通知卡片的 EntityTitle 必须使用真实业务标题，不能使用 requirement/task/bug 这种对象类型。
func (l *ActivityLogic) activityNotifyEntityDisplay(objectType, objectID string) activityNotifyEntityDisplay {
	fallback := activityNotifyEntityDisplay{Title: strings.TrimSpace(objectType)}
	if l == nil || l.svcCtx == nil {
		return fallback
	}

	objectType = strings.TrimSpace(objectType)
	objectID = strings.TrimSpace(objectID)
	switch objectType {
	case string(types.ActivityObjectTypeFeedback):
		if feedback, err := readAuthorizedFeedback(l.ctx, l.svcCtx, objectID); err == nil {
			fallback.Title = strings.TrimSpace(feedback.Title)
			fallback.No = strings.TrimSpace(feedback.FeedbackNo)
		}
	case string(types.ActivityObjectTypeRequirement):
		if l.svcCtx.RequirementsModel != nil {
			if requirement, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, objectID); err == nil && requirement != nil {
				fallback.Title = strings.TrimSpace(requirement.Title)
				fallback.No = strings.TrimSpace(requirement.RequirementNo)
			}
		}
	case string(types.ActivityObjectTypeTask):
		if l.svcCtx.WorkItemsModel != nil {
			if task, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, objectID); err == nil && task != nil {
				fallback.Title = strings.TrimSpace(task.Title)
			}
		}
	case string(types.ActivityObjectTypeBug):
		if l.svcCtx.BugsModel != nil {
			if bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, objectID); err == nil && bug != nil {
				fallback.Title = strings.TrimSpace(bug.Title)
				fallback.No = strings.TrimSpace(bug.BugNo)
			}
		}
	case string(types.ActivityObjectTypeMission):
		if l.svcCtx.MissionsModel != nil {
			if mission, err := l.svcCtx.MissionsModel.FindOne(l.ctx, objectID); err == nil && mission != nil {
				fallback.Title = strings.TrimSpace(mission.Title)
				fallback.No = formatMissionNo(mission.MissionNo)
			}
		}
	}
	if fallback.Title == "" {
		fallback.Title = objectType
	}
	return fallback
}

func activityNotifyTypedTitle(objectType, title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "当前对象"
	}
	switch strings.TrimSpace(objectType) {
	case string(types.ActivityObjectTypeFeedback):
		return "反馈单「" + title + "」"
	case string(types.ActivityObjectTypeRequirement):
		return "需求「" + title + "」"
	case string(types.ActivityObjectTypeTask):
		return "任务「" + title + "」"
	case string(types.ActivityObjectTypeProject):
		return "项目「" + title + "」"
	case string(types.ActivityObjectTypeBug):
		return "Bug「" + title + "」"
	case string(types.ActivityObjectTypeMission):
		return "临时任务「" + title + "」"
	default:
		return title
	}
}

func (l *ActivityLogic) activityNotifyEntityURL(objectType, objectID string) string {
	if l == nil || l.svcCtx == nil {
		return ""
	}
	objectType = strings.TrimSpace(objectType)
	objectID = strings.TrimSpace(objectID)
	if objectType == "" || objectID == "" {
		return ""
	}
	link := larknotify.ActivityObjectLink{ObjectType: objectType, ObjectID: objectID}
	switch objectType {
	case string(types.ActivityObjectTypeFeedback):
		row, err := readAuthorizedFeedback(l.ctx, l.svcCtx, objectID)
		if err != nil {
			return ""
		}
		link.SpaceID = row.SpaceID
	case string(types.ActivityObjectTypeBug):
		if l.svcCtx.BugsModel != nil {
			if bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, objectID); err == nil && bug != nil {
				if spaceID, err := resolveCanonicalBugSpaceForBug(l.ctx, l.svcCtx, bug); err == nil {
					link.SpaceID = spaceID
				}
			}
		}
	case string(types.ActivityObjectTypeRequirement):
		link.RequirementID = objectID
		if l.svcCtx.RequirementsModel != nil {
			if spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, objectID); err == nil {
				link.SpaceID = spaceID
			}
		}
	case string(types.ActivityObjectTypeTask):
		link.WorkItemID = objectID
		if l.svcCtx.WorkItemsModel != nil {
			if workItem, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, objectID); err == nil && workItem != nil {
				link.WorkItemID = strings.TrimSpace(workItem.Id)
				link.RequirementID = strings.TrimSpace(workItem.RequirementId)
			}
		}
		if link.RequirementID == "" && l.svcCtx.RequirementTasksModel != nil {
			if task, err := l.svcCtx.RequirementTasksModel.FindOne(l.ctx, objectID); err == nil && task != nil {
				if task.WorkItemId.Valid {
					if workItemID := strings.TrimSpace(task.WorkItemId.String); workItemID != "" {
						link.WorkItemID = workItemID
					}
				}
				if task.RequirementId.Valid {
					link.RequirementID = strings.TrimSpace(task.RequirementId.String)
				}
			}
		}
		if link.RequirementID != "" && l.svcCtx.RequirementsModel != nil {
			if spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, link.RequirementID); err == nil {
				link.SpaceID = spaceID
			}
		}
	case string(types.ActivityObjectTypeMission):
		return ""
	default:
		return ""
	}
	return larknotify.ActivityObjectURL(l.svcCtx.ConfPtr(), link)
}

// resolveActivityObjectContext 反查动态对象关联的需求 ID 与空间 ID，供 timeline 响应回填。
// 仅覆盖 requirement / task / bug 三类详情页对象；project 及 Models 未配置时返回空值。
func (l *ActivityLogic) resolveActivityObjectContext(objectType, objectID string) (requirementID, spaceID string) {
	if l == nil || l.svcCtx == nil {
		return "", ""
	}
	objectType = strings.TrimSpace(objectType)
	objectID = strings.TrimSpace(objectID)
	if objectType == "" || objectID == "" {
		return "", ""
	}

	switch objectType {
	case string(types.ActivityObjectTypeFeedback):
		if row, err := readAuthorizedFeedback(l.ctx, l.svcCtx, objectID); err == nil {
			return "", row.SpaceID
		}
		return "", ""
	case string(types.ActivityObjectTypeBug):
		if l.svcCtx.BugsModel == nil {
			return "", ""
		}
		bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, objectID)
		if err != nil || bug == nil {
			return "", ""
		}
		if bug.RequirementId.Valid {
			requirementID = strings.TrimSpace(bug.RequirementId.String)
		}
		if sid, err := resolveCanonicalBugSpaceForBug(l.ctx, l.svcCtx, bug); err == nil {
			spaceID = sid
		}
		return requirementID, spaceID

	case string(types.ActivityObjectTypeRequirement):
		requirementID = objectID
		if l.svcCtx.RequirementsModel != nil {
			if sid, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, objectID); err == nil {
				spaceID = sid
			}
		}
		return requirementID, spaceID

	case string(types.ActivityObjectTypeTask):
		if l.svcCtx.WorkItemsModel != nil {
			if wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, objectID); err == nil && wi != nil {
				requirementID = strings.TrimSpace(wi.RequirementId)
			}
		}
		if requirementID == "" && l.svcCtx.RequirementTasksModel != nil {
			if task, err := l.svcCtx.RequirementTasksModel.FindOne(l.ctx, objectID); err == nil && task != nil {
				if task.RequirementId.Valid {
					requirementID = strings.TrimSpace(task.RequirementId.String)
				}
			}
		}
		if requirementID != "" && l.svcCtx.RequirementsModel != nil {
			if sid, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, requirementID); err == nil {
				spaceID = sid
			}
		}
		return requirementID, spaceID
	case string(types.ActivityObjectTypeMission):
		if l.svcCtx.DefaultDB == nil {
			return "", ""
		}
		var row struct {
			SpaceID string `gorm:"column:space_id"`
		}
		err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("mission_business mb").
			Select("sb.space_id").
			Joins("JOIN space_business sb ON sb.business_id = mb.business_id AND sb.deleted_at IS NULL").
			Where("mb.mission_id = ? AND mb.deleted_at IS NULL", objectID).
			Order("mb.business_type ASC, mb.created_at ASC").
			Limit(1).
			Scan(&row).Error
		if err != nil {
			return "", ""
		}
		return "", strings.TrimSpace(row.SpaceID)
	}
	return "", ""
}

// hydrateActivityDetailTargetSpaces 为系统事件 detailTarget 中带 objectType/objectId 的
// 关联对象补全 spaceId，供前端跳转关联对象详情时使用。
// 与逐事件反查不同，这里先按目标类型收集整页目标，再分别批量查询：
//   - requirement / node：一次查询所有需求的空间映射；
//   - task：一次查询所有 work item 的 requirement_id，再回填空间。
//   - mission：一次查询当前空间与删除状态；查询故障不复用历史导航。
func (l *ActivityLogic) hydrateActivityDetailTargetSpaces(events []activityEventDocument) {
	if l == nil || l.svcCtx == nil || len(events) == 0 {
		return
	}
	type targetRef struct {
		index               int
		objectType          string
		objectID            string
		objectRequirementID string
	}
	refs := make([]targetRef, 0, len(events))
	requirementIDs := make([]string, 0, len(events))
	taskIDs := make([]string, 0, len(events))
	missionIDs := make([]string, 0, len(events))
	for i := range events {
		target := events[i].DetailTarget
		if len(target) == 0 {
			continue
		}
		objectType, _ := target["objectType"].(string)
		objectID, _ := target["objectId"].(string)
		objectType = strings.TrimSpace(objectType)
		objectID = strings.TrimSpace(objectID)
		if objectType == "" || objectID == "" {
			continue
		}
		ref := targetRef{index: i, objectType: objectType, objectID: objectID, objectRequirementID: strings.TrimSpace(events[i].ObjectID)}
		switch objectType {
		case string(types.ActivityObjectTypeRequirement):
			requirementIDs = append(requirementIDs, objectID)
		case string(types.ActivityObjectTypeTask):
			taskIDs = append(taskIDs, objectID)
		case "mission":
			missionIDs = append(missionIDs, objectID)
			// Navigation must use current task context, never a stale space or
			// deletion flag saved in the historical event. Failure stays unlinked.
			cloned := cloneActivityDetailTarget(target)
			delete(cloned, "spaceId")
			delete(cloned, "deleted")
			events[i].DetailTarget = cloned
			if events[i].Detail != nil {
				events[i].Detail.DetailTarget = cloned
			}
		case "node":
			requirementIDs = append(requirementIDs, ref.objectRequirementID)
		default:
			continue
		}
		refs = append(refs, ref)
	}
	if len(refs) == 0 {
		return
	}
	missionSpaceByID := map[string]string{}
	missionDeletedByID := map[string]bool{}
	missionLookupOK := false
	if len(missionIDs) > 0 && l.svcCtx.DefaultDB != nil {
		var rows []struct {
			ID, SpaceID string
			DeletedAt   sql.NullTime
		}
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("missions").Select("id,space_id,deleted_at").Where("id IN ?", missionIDs).Scan(&rows).Error; err == nil {
			missionLookupOK = true
			for _, id := range missionIDs {
				missionDeletedByID[id] = true
			}
			for _, row := range rows {
				if !row.DeletedAt.Valid {
					missionSpaceByID[row.ID] = row.SpaceID
					missionDeletedByID[row.ID] = false
				}
			}
		}
	}

	taskRequirementByID := map[string]string{}
	taskDeletedByID := map[string]bool{}
	if l.svcCtx.WorkItemsModel != nil && len(taskIDs) > 0 {
		if workItems, err := l.svcCtx.WorkItemsModel.FindByIDs(l.ctx, taskIDs); err == nil {
			foundTaskIDs := make(map[string]struct{}, len(workItems))
			for _, workItem := range workItems {
				if workItem == nil {
					continue
				}
				id := strings.TrimSpace(workItem.Id)
				if id == "" {
					continue
				}
				foundTaskIDs[id] = struct{}{}
				if requirementID := strings.TrimSpace(workItem.RequirementId); requirementID != "" {
					taskRequirementByID[id] = requirementID
					requirementIDs = append(requirementIDs, requirementID)
				}
			}
			for _, taskID := range taskIDs {
				if _, ok := foundTaskIDs[taskID]; !ok {
					taskDeletedByID[taskID] = true
				}
			}
		}
	}

	requirementSpaceByID := map[string]string{}
	if l.svcCtx.RequirementsModel != nil && len(requirementIDs) > 0 {
		if spaces, err := l.svcCtx.RequirementsModel.GetSpaceIDsByRequirementIDs(l.ctx, requirementIDs); err == nil {
			requirementSpaceByID = spaces
		}
	}

	for _, ref := range refs {
		if ref.objectType == "mission" {
			if !missionLookupOK {
				continue
			}
			target := cloneActivityDetailTarget(events[ref.index].DetailTarget)
			target["spaceId"] = missionSpaceByID[ref.objectID]
			if missionDeletedByID[ref.objectID] {
				target["deleted"] = true
			}
			events[ref.index].DetailTarget = target
			if events[ref.index].Detail != nil {
				events[ref.index].Detail.DetailTarget = target
			}
			continue
		}
		spaceID := ""
		switch ref.objectType {
		case string(types.ActivityObjectTypeRequirement):
			spaceID = requirementSpaceByID[ref.objectID]
		case string(types.ActivityObjectTypeTask):
			spaceID = requirementSpaceByID[taskRequirementByID[ref.objectID]]
		case "node":
			spaceID = requirementSpaceByID[ref.objectRequirementID]
		}
		if spaceID == "" && !taskDeletedByID[ref.objectID] {
			continue
		}
		target := events[ref.index].DetailTarget
		cloned := make(map[string]any, len(target)+1)
		for k, v := range target {
			cloned[k] = v
		}
		cloned["spaceId"] = spaceID
		if ref.objectType == string(types.ActivityObjectTypeTask) && taskDeletedByID[ref.objectID] {
			cloned["deleted"] = true
		}
		events[ref.index].DetailTarget = cloned
		if events[ref.index].Detail != nil {
			events[ref.index].Detail.DetailTarget = cloned
		}
	}
}

func (l *ActivityLogic) currentUserID() string {
	if l == nil || l.ctx == nil {
		return ""
	}
	uid, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(uid)
}

func (l *ActivityLogic) currentActivityActor() (activityEventActor, error) {
	userID := l.currentUserID()
	if userID == "" {
		return activityEventActor{}, ErrActivityForbidden
	}
	user := l.findUser(userID)
	if user == nil {
		return activityEventActor{Type: activityActorUser, ID: userID, Name: userID}, nil
	}
	return userToActivityActor(user), nil
}

// resolveActivityCommentActor：userType=abee 时评论作者记为系统角色 Abee；否则取当前登录用户。
func (l *ActivityLogic) resolveActivityCommentActor(userType string) (activityEventActor, error) {
	if strings.EqualFold(strings.TrimSpace(userType), "abee") {
		return activityEventActor{
			Type: activityActorSystem,
			ID:   "abee",
			Name: "Abee",
		}, nil
	}
	return l.currentActivityActor()
}

func (l *ActivityLogic) findUser(userID string) *model.Users {
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil || strings.TrimSpace(userID) == "" {
		return nil
	}
	user, err := l.svcCtx.UsersModel.FindOne(l.ctx, strings.TrimSpace(userID))
	if err != nil {
		return nil
	}
	return user
}

func (l *ActivityLogic) snapshotMentionUsers(ids []string) ([]activityMentionDocument, error) {
	ids = dedupActivityStrings(ids)
	if len(ids) == 0 {
		return nil, nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		mentions := make([]activityMentionDocument, 0, len(ids))
		for _, id := range ids {
			mentions = append(mentions, activityMentionDocument{UserID: id, Username: id})
		}
		return mentions, nil
	}
	users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*model.Users, len(users))
	for _, user := range users {
		if user != nil {
			byID[user.Id] = user
		}
	}
	mentions := make([]activityMentionDocument, 0, len(ids))
	for _, id := range ids {
		user := byID[id]
		if user == nil {
			return nil, fmt.Errorf("%w: mentioned user not found", ErrActivityValidation)
		}
		mentions = append(mentions, userToMentionDocument(user))
	}
	return mentions, nil
}

type activityTimelineEntry struct {
	id         string
	occurredAt time.Time
	sequence   int64
	comment    *activityCommentDocument
	event      *activityEventDocument
}

func (e activityTimelineEntry) cursor() activityCursor {
	return activityCursor{OccurredAt: e.occurredAt.UnixMilli(), Sequence: e.sequence, ID: e.id}
}

func (e activityTimelineEntry) parentRef() activityParentRef {
	if e.comment != nil {
		return activityParentRef{ItemType: e.comment.ItemType, ItemID: e.comment.ID}
	}
	return activityParentRef{ItemType: types.ActivityItemTypeSystemEvent, ItemID: e.id}
}

func (e activityTimelineEntry) toTimelineItem(currentUserID string) types.ActivityTimelineItem {
	if e.comment != nil {
		return commentDocumentToTimelineItem(*e.comment, currentUserID)
	}
	return eventDocumentToTimelineItem(*e.event, currentUserID)
}

func mergeActivityTimelineEntries(comments []activityCommentDocument, events []activityEventDocument) []activityTimelineEntry {
	entries := make([]activityTimelineEntry, 0, len(comments)+len(events))
	for i := range comments {
		entries = append(entries, activityTimelineEntry{id: comments[i].ID, occurredAt: comments[i].OccurredAt, sequence: comments[i].Sequence, comment: &comments[i]})
	}
	for i := range events {
		entries = append(entries, activityTimelineEntry{id: events[i].EventID, occurredAt: events[i].OccurredAt, sequence: events[i].Sequence, event: &events[i]})
	}
	sort.SliceStable(entries, func(i, j int) bool { return activityEntryLess(entries[i], entries[j], false) })
	return entries
}

func (l *ActivityLogic) hydrateTimelineEntryAttachments(entries []activityTimelineEntry) error {
	docs := make([]*activityCommentDocument, 0, len(entries))
	for i := range entries {
		if entries[i].comment != nil {
			docs = append(docs, entries[i].comment)
		}
	}
	return l.hydrateActivityAttachmentDocuments(docs)
}

func activityEntryLess(a, b activityTimelineEntry, ascending bool) bool {
	if !a.occurredAt.Equal(b.occurredAt) {
		if ascending {
			return a.occurredAt.Before(b.occurredAt)
		}
		return a.occurredAt.After(b.occurredAt)
	}
	if a.sequence != b.sequence {
		if ascending {
			return a.sequence < b.sequence
		}
		return a.sequence > b.sequence
	}
	if ascending {
		return a.id < b.id
	}
	return a.id > b.id
}

func commentDocumentToTimelineItem(doc activityCommentDocument, currentUserID string) types.ActivityTimelineItem {
	author := activityActorToResponse(doc.Author)
	deleted := doc.DeletedAt != nil
	content := types.ActivityRichTextContent{Format: doc.Content.Format, Raw: doc.Content.Raw}
	mentions := mentionDocumentsToResponse(doc.Mentions)
	attachments := append([]types.ActivityAttachmentData(nil), doc.Attachments...)
	title := doc.Title
	if deleted {
		content = types.ActivityRichTextContent{Format: types.ActivityContentFormatMarkdown, Raw: ""}
		mentions = nil
		attachments = nil
		title = ""
	}
	item := types.ActivityTimelineItem{
		ID:             doc.ID,
		ObjectType:     doc.ObjectType,
		ObjectID:       doc.ObjectID,
		ItemType:       doc.ItemType,
		SubType:        doc.SubType,
		OccurredAt:     doc.OccurredAt.UnixMilli(),
		CreatedAt:      doc.CreatedAt.UnixMilli(),
		Sequence:       doc.Sequence,
		Visibility:     types.ActivityItemVisibility{Visible: true},
		Permissions:    itemPermissions(doc.Author.ID, currentUserID, canReplyToTimelineItem(doc.ItemType, doc.Author.ID, currentUserID), deleted),
		ReplyPreview:   []types.ActivityReply{},
		Author:         &author,
		Content:        &content,
		MentionedUsers: mentions,
		Attachments:    attachments,
		UpdatedAt:      doc.UpdatedAt.UnixMilli(),
		Edited:         doc.Edited,
		Title:          title,
		Status:         doc.Status,
		Origin:         doc.Origin,
		TaskProgress:   doc.TaskProgress,
		BugProgress:    doc.BugProgress,
		Detail:         doc.Detail,
	}
	if deleted {
		v := doc.DeletedAt.UnixMilli()
		item.DeletedAt = &v
	}
	return item
}

func commentDocumentToReply(doc activityCommentDocument, currentUserID string) types.ActivityReply {
	deleted := doc.DeletedAt != nil
	content := types.ActivityRichTextContent{Format: doc.Content.Format, Raw: doc.Content.Raw}
	if deleted {
		content = types.ActivityRichTextContent{Format: types.ActivityContentFormatMarkdown, Raw: ""}
	}
	reply := types.ActivityReply{
		ID:             doc.ID,
		ParentItemID:   doc.ParentItemID,
		ParentItemType: doc.ParentItemType,
		ObjectType:     doc.ObjectType,
		ObjectID:       doc.ObjectID,
		Author:         activityActorToResponse(doc.Author),
		Content:        content,
		MentionedUsers: mentionDocumentsToResponse(doc.Mentions),
		Attachments:    append([]types.ActivityAttachmentData(nil), doc.Attachments...),
		CreatedAt:      doc.CreatedAt.UnixMilli(),
		UpdatedAt:      doc.UpdatedAt.UnixMilli(),
		Edited:         doc.Edited,
		Permissions:    replyItemPermissions(doc.Author.ID, currentUserID, deleted),
	}
	if deleted {
		at := doc.DeletedAt.UnixMilli()
		reply.DeletedAt = &at
	}
	if strings.TrimSpace(doc.ReplyToItemID) != "" {
		author := activityActorToResponse(doc.ReplyToAuthor)
		reply.ReplyTo = &types.ActivityReplyTarget{ID: doc.ReplyToItemID, Author: author}
	}
	return reply
}

func (l *ActivityLogic) hydrateEventDisplays(events []activityEventDocument) {
	_ = l.filterAndHydrateEvents(events)
}

func (l *ActivityLogic) filterAndHydrateEvents(events []activityEventDocument) []activityEventDocument {
	var finder activityUserFinder
	if l != nil && l.svcCtx != nil && l.svcCtx.UsersModel != nil {
		finder = l.svcCtx.UsersModel
	}
	visible := make([]activityEventDocument, 0, len(events))
	for _, event := range events {
		summary, detail, ok := applyActivityEventViewerFilter(event.ObjectType, event.EventType, event.Summary, event.Detail)
		if !ok {
			continue
		}
		event.Summary = summary
		event.Detail = enrichActivityEventDetail(l.ctx, finder, event.ObjectType, event.EventType, detail)
		if event.ObjectType == "project" && isProjectActivityDisplayEvent(event.EventType) {
			// MCP and fallback text must use the same repaired tokens as the UI.
			event.Summary = renderActivitySummaryFromDetail(event.ObjectType, event.EventType, event.Detail)
		}
		if event.Detail != nil {
			event.DetailTarget = event.Detail.DetailTarget
			if event.ObjectType == "feedback" {
				for i, change := range event.Detail.Changes {
					if change.Field == "links" {
						ticket, err := readAuthorizedFeedback(l.ctx, l.svcCtx, event.ObjectID)
						if err == nil {
							event.Detail.Changes[i] = enrichFeedbackActivityLink(l.ctx, l.svcCtx, ticket, change)
						}
					}
				}
				event.Summary = renderActivitySummaryFromDetail(event.ObjectType, event.EventType, event.Detail)
			}
		}
		if l != nil && l.svcCtx != nil {
			hydrateNimbusReleaseSentence(l.svcCtx.Config.NimbusIntegration.BaseURL, &event)
			hydrateNimbusReleaseActor(l.ctx, l.svcCtx.UsersModel, &event)
		}
		visible = append(visible, event)
	}
	if l != nil && l.svcCtx != nil {
		hydrateLegacyActivityIterationDisplays(l.ctx, l.svcCtx.DefaultDB, visible)
	}
	l.hydrateActivityDetailTargetSpaces(visible)
	return visible
}

func hydrateLegacyActivityIterationDisplays(ctx context.Context, db *gorm.DB, events []activityEventDocument) {
	values := make([]any, 0)
	for _, event := range events {
		if event.Detail == nil {
			continue
		}
		for _, change := range event.Detail.Changes {
			if change.Field != "iteration" {
				continue
			}
			if activityIterationDisplayNeedsHydration(change.OldDisplay, change.OldValue) {
				values = append(values, change.OldValue)
			}
			if activityIterationDisplayNeedsHydration(change.NewDisplay, change.NewValue) {
				values = append(values, change.NewValue)
			}
		}
	}
	snapshots := loadActivityIterationDisplaySnapshots(ctx, db, values...)
	if len(snapshots) == 0 {
		return
	}
	for eventIndex := range events {
		detail := events[eventIndex].Detail
		if detail == nil {
			continue
		}
		for changeIndex := range detail.Changes {
			change := &detail.Changes[changeIndex]
			if change.Field != "iteration" {
				continue
			}
			if activityIterationDisplayNeedsHydration(change.OldDisplay, change.OldValue) {
				change.OldDisplay = activityIterationDisplaySnapshotForValue(snapshots, change.OldValue)
			}
			if activityIterationDisplayNeedsHydration(change.NewDisplay, change.NewValue) {
				change.NewDisplay = activityIterationDisplaySnapshotForValue(snapshots, change.NewValue)
			}
		}
	}
}

func activityIterationDisplayNeedsHydration(display *ActivityDisplaySnapshot, value any) bool {
	if value == nil {
		return false
	}
	id := strings.TrimSpace(fmt.Sprint(value))
	if id == "" {
		return false
	}
	return display == nil || strings.TrimSpace(display.Display) == id
}

func eventDocumentToTimelineItem(doc activityEventDocument, currentUserID string) types.ActivityTimelineItem {
	actor := activityActorToResponse(doc.Actor)
	canReply := canReplyToAuthor(doc.Actor.ID, currentUserID)
	if isSyntheticActivityEventID(doc.EventID) {
		canReply = false
	}
	return types.ActivityTimelineItem{
		ID:           doc.EventID,
		ObjectType:   doc.ObjectType,
		ObjectID:     doc.ObjectID,
		ItemType:     types.ActivityItemTypeSystemEvent,
		OccurredAt:   doc.OccurredAt.UnixMilli(),
		CreatedAt:    doc.CreatedAt.UnixMilli(),
		Sequence:     doc.Sequence,
		Visibility:   types.ActivityItemVisibility{Visible: true},
		Permissions:  systemEventItemPermissions(canReply),
		ReplyPreview: []types.ActivityReply{},
		EventType:    doc.EventType,
		ActionType:   doc.ActionType,
		Actor:        &actor,
		Summary:      doc.Summary,
		Detail:       doc.Detail,
		DetailTarget: doc.DetailTarget,
		Reason:       doc.Reason,
		Source:       doc.Source,
	}
}

func syntheticProjectCreatedEventID(projectID string) string {
	return syntheticProjectCreatedEventIDPrefix + strings.TrimSpace(projectID)
}

func isSyntheticActivityEventID(eventID string) bool {
	return strings.HasPrefix(strings.TrimSpace(eventID), "synthetic:")
}

func activityCursorAllows(entry activityTimelineEntry, cursor *activityCursor, ascending bool) bool {
	if cursor == nil {
		return true
	}
	cursorEntry := activityTimelineEntry{
		id: cursor.ID, occurredAt: time.UnixMilli(cursor.OccurredAt).UTC(), sequence: cursor.Sequence,
	}
	return activityEntryLess(cursorEntry, entry, ascending)
}

// appendSyntheticProjectCreatedIfNeeded 为功能上线前的存量项目补一条只读「创建了该项目」。
// 事件不落库；按 created_at 参与排序，新在前时自然落在历史末尾，并由分页裁剪决定是否出现在当前页。
func (l *ActivityLogic) appendSyntheticProjectCreatedIfNeeded(
	objectType, objectID string,
	cursor *activityCursor,
	events []activityEventDocument,
) []activityEventDocument {
	if objectType != "project" || strings.TrimSpace(objectID) == "" {
		return events
	}
	for _, event := range events {
		if event.EventType == "project_created" {
			return events
		}
	}
	if l == nil || l.store == nil || l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return events
	}
	existing, err := l.store.ListEvents(l.ctx, activityTimelineFilter{
		ObjectType: "project",
		ObjectID:   objectID,
		EventTypes: []string{"project_created"},
		PageSize:   1,
	})
	if err != nil || len(existing) > 0 {
		return events
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, objectID)
	if err != nil {
		return events
	}
	occurredAt := nonZeroActivityTime(project.CreatedAt)
	eventID := syntheticProjectCreatedEventID(objectID)
	if !activityCursorAllows(activityTimelineEntry{id: eventID, occurredAt: occurredAt, sequence: 0}, cursor, false) {
		return events
	}
	actor := l.resolveSyntheticProjectCreatedActor(project)
	synthetic := activityEventDocument{
		EventID:    eventID,
		ObjectType: "project",
		ObjectID:   objectID,
		EventType:  "project_created",
		ActionType: "create",
		Actor:      actor,
		Summary:    renderActivitySummaryFromDetail("project", "project_created", nil),
		Source:     "synthetic",
		OccurredAt: occurredAt,
		CreatedAt:  occurredAt,
		Sequence:   0,
		Status:     "synthetic",
	}
	return append(events, synthetic)
}

func (l *ActivityLogic) resolveSyntheticProjectCreatedActor(project repo.ProjectRecord) activityEventActor {
	userID := strings.TrimSpace(project.CreatedBy)
	if userID == "" {
		userID = strings.TrimSpace(project.OwnerUserID)
	}
	if userID == "" {
		return activityEventActor{Type: activityActorSystem, Name: "Codrive 系统", SystemKey: "codrive_system"}
	}
	actor := activityEventActor{Type: activityActorUser, ID: userID, Name: "已注销用户"}
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return actor
	}
	user, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID)
	if err != nil || user == nil {
		return actor
	}
	if name := strings.TrimSpace(user.Username); name != "" {
		actor.Name = name
	}
	if user.AvatarURL.Valid {
		actor.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
	}
	return actor
}

func itemPermissions(authorID, currentUserID string, canReply bool, deleted bool) types.ActivityItemPermissions {
	own := strings.TrimSpace(authorID) != "" && strings.TrimSpace(authorID) == strings.TrimSpace(currentUserID)
	return types.ActivityItemPermissions{CanReply: canReply, CanEdit: own && !deleted, CanDelete: own && !deleted}
}

func replyItemPermissions(authorID, currentUserID string, deleted bool) types.ActivityItemPermissions {
	canReply := strings.TrimSpace(currentUserID) != ""
	return itemPermissions(authorID, currentUserID, canReply, deleted)
}

func canReplyToTimelineItem(itemType, authorID, currentUserID string) bool {
	switch strings.TrimSpace(itemType) {
	case types.ActivityItemTypeComment, types.ActivityItemTypeTopic:
		return strings.TrimSpace(currentUserID) != ""
	default:
		return canReplyToAuthor(authorID, currentUserID)
	}
}

func canReplyToAuthor(authorID, currentUserID string) bool {
	currentUserID = strings.TrimSpace(currentUserID)
	if currentUserID == "" {
		return false
	}
	return !isSelfActivityReply(currentUserID, authorID)
}

func allowsSelfActivityReply(thread activityReplyThread) bool {
	switch thread.rootType {
	case types.ActivityItemTypeComment, types.ActivityItemTypeTopic:
		return true
	default:
		return false
	}
}

func isSelfActivityReply(actorID, targetAuthorID string) bool {
	actorID = strings.TrimSpace(actorID)
	targetAuthorID = strings.TrimSpace(targetAuthorID)
	if actorID == "" || targetAuthorID == "" {
		return false
	}
	return actorID == targetAuthorID
}

func activityTimelinePermissions() types.ActivityTimelinePermissions {
	return resolveActivityTimelinePermissions(true)
}

func userToActivityActor(user *model.Users) activityEventActor {
	if user == nil {
		return activityEventActor{}
	}
	actor := activityEventActor{Type: activityActorUser, ID: user.Id, Name: strings.TrimSpace(user.Username)}
	if actor.Name == "" {
		actor.Name = strings.TrimSpace(user.UserKey)
	}
	if actor.Name == "" {
		actor.Name = user.Id
	}
	if user.AvatarURL.Valid {
		actor.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
	}
	return actor
}

func userToMentionDocument(user *model.Users) activityMentionDocument {
	mention := activityMentionDocument{UserID: user.Id, UserKey: strings.TrimSpace(user.UserKey), Username: strings.TrimSpace(user.Username)}
	if mention.Username == "" {
		mention.Username = strings.TrimSpace(user.UserKey)
	}
	if mention.Username == "" {
		mention.Username = user.Id
	}
	if user.AvatarURL.Valid {
		mention.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
	}
	return mention
}

func activityActorToResponse(actor activityEventActor) types.ActivityActor {
	id := strings.TrimSpace(actor.ID)
	if strings.TrimSpace(actor.Type) == activityActorSystem && id == "" {
		id = "codrive-system"
	}
	return types.ActivityActor{ID: id, Type: actor.Type, Name: actor.Name, AvatarURL: actor.AvatarURL, SystemKey: actor.SystemKey}
}

func mentionDocumentsToResponse(docs []activityMentionDocument) []types.ActivityMentionUser {
	if len(docs) == 0 {
		return nil
	}
	out := make([]types.ActivityMentionUser, 0, len(docs))
	for _, doc := range docs {
		out = append(out, types.ActivityMentionUser{ID: doc.UserID, UserKey: doc.UserKey, Username: doc.Username, AvatarURL: doc.AvatarURL})
	}
	return out
}

func normalizeActivityObject(objectTypeRaw, objectIDRaw string) (string, string, error) {
	objectType := strings.TrimSpace(objectTypeRaw)
	objectID := strings.TrimSpace(objectIDRaw)
	switch objectType {
	case string(types.ActivityObjectTypeRequirement), string(types.ActivityObjectTypeTask), string(types.ActivityObjectTypeProject), string(types.ActivityObjectTypeBug), string(types.ActivityObjectTypeMission), string(types.ActivityObjectTypeFeedback):
	default:
		return "", "", fmt.Errorf("%w: objectType must be requirement, task, project, bug, mission or feedback", ErrActivityInvalidRequest)
	}
	if objectID == "" {
		return "", "", fmt.Errorf("%w: objectId is required", ErrActivityInvalidRequest)
	}
	return objectType, objectID, nil
}

func normalizeReplyParentType(parentTypeRaw string) (string, error) {
	parentType := strings.TrimSpace(parentTypeRaw)
	switch parentType {
	case types.ActivityItemTypeComment, types.ActivityItemTypeTopic, types.ActivityItemTypeReply, types.ActivityItemTypeSystemEvent:
		return parentType, nil
	default:
		return "", fmt.Errorf("%w: parentItemType must be comment, topic, reply or system_event", ErrActivityInvalidRequest)
	}
}

func normalizeTopicStatus(statusRaw string) (string, error) {
	status := strings.TrimSpace(statusRaw)
	switch status {
	case activityTopicStatusOpen, activityTopicStatusResolved:
		return status, nil
	default:
		return "", fmt.Errorf("%w: status must be open or resolved", ErrActivityValidation)
	}
}

func normalizeActivityPageSize(pageSize int) int {
	if pageSize <= 0 {
		return types.ActivityDefaultPageSize
	}
	if pageSize > types.ActivityMaxPageSize {
		return types.ActivityMaxPageSize
	}
	return pageSize
}

func normalizeReplyPreviewLimit(limit int) int {
	if limit <= 0 {
		return types.ActivityDefaultReplyPreviewLimit
	}
	if limit > types.ActivityMaxReplyPreviewLimit {
		return types.ActivityMaxReplyPreviewLimit
	}
	return limit
}

func parseActivityOptionalBool(raw string, def bool) bool {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return def
	}
	switch raw {
	case "1", "true", "yes", "y", "on":
		return true
	case "0", "false", "no", "n", "off":
		return false
	default:
		return def
	}
}

func normalizeTimelineItemTypes(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' })
	out := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, part := range parts {
		itemType := strings.TrimSpace(part)
		switch itemType {
		case types.ActivityItemTypeComment, types.ActivityItemTypeTopic, types.ActivityItemTypeReply, types.ActivityItemTypeSystemEvent:
		default:
			return nil, fmt.Errorf("%w: invalid itemType", ErrActivityInvalidRequest)
		}
		if itemType == types.ActivityItemTypeReply {
			continue
		}
		if _, ok := seen[itemType]; !ok {
			seen[itemType] = struct{}{}
			out = append(out, itemType)
		}
	}
	return out, nil
}

func filterCommentTimelineTypes(itemTypes []string) []string {
	if len(itemTypes) == 0 {
		return []string{types.ActivityItemTypeComment, types.ActivityItemTypeTopic}
	}
	out := make([]string, 0, len(itemTypes))
	for _, itemType := range itemTypes {
		if itemType == types.ActivityItemTypeComment || itemType == types.ActivityItemTypeTopic {
			out = append(out, itemType)
		}
	}
	return out
}

func timelineWantsSystemEvents(itemTypes []string) bool {
	if len(itemTypes) == 0 {
		return true
	}
	for _, itemType := range itemTypes {
		if itemType == types.ActivityItemTypeSystemEvent {
			return true
		}
	}
	return false
}

func encodeActivityCursor(cursor activityCursor) string {
	payload, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(payload)
}

func decodeActivityCursor(raw string) (*activityCursor, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid cursor", ErrActivityInvalidRequest)
	}
	var cursor activityCursor
	if err := json.Unmarshal(payload, &cursor); err != nil || cursor.OccurredAt <= 0 || cursor.ID == "" {
		return nil, fmt.Errorf("%w: invalid cursor", ErrActivityInvalidRequest)
	}
	return &cursor, nil
}

func normalizeActivityContent(raw, format string, maxPlainText int, allowBlank bool) (types.ActivityRichTextContent, int, error) {
	format = strings.TrimSpace(format)
	var normalized, plain string
	switch format {
	case types.ActivityContentFormatMarkdown:
		normalized = raw
		plain = strings.TrimSpace(raw)
	case types.ActivityContentFormatHTML:
		var sanitizeErr error
		normalized, plain, sanitizeErr = sanitizeActivityHTML(raw)
		if sanitizeErr != nil {
			return types.ActivityRichTextContent{}, 0, fmt.Errorf("%w: invalid HTML content", ErrActivityInvalidRequest)
		}
	default:
		return types.ActivityRichTextContent{}, 0, fmt.Errorf("%w: contentFormat must be markdown or html", ErrActivityInvalidRequest)
	}
	plainLen := len([]rune(plain))
	if plainLen == 0 && !allowBlank {
		return types.ActivityRichTextContent{}, 0, fmt.Errorf("%w: content must not be blank", ErrActivityValidation)
	}
	if plainLen > maxPlainText {
		return types.ActivityRichTextContent{}, 0, fmt.Errorf("%w: content exceeds maximum length of %d", ErrActivityValidation, maxPlainText)
	}
	return types.ActivityRichTextContent{Format: format, Raw: normalized}, plainLen, nil
}

func dedupActivityStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func sanitizeActivityHTML(raw string) (string, string, error) {
	tokenizer := xhtml.NewTokenizer(strings.NewReader(raw))
	allowedTags := map[string]bool{"p": true, "br": true, "strong": true, "em": true, "s": true, "code": true, "ul": true, "ol": true, "li": true, "a": true, "span": true}
	voidTags := map[string]bool{"br": true}
	skipDepth := 0
	var output, plain strings.Builder
	for {
		tokenType := tokenizer.Next()
		switch tokenType {
		case xhtml.ErrorToken:
			if err := tokenizer.Err(); err != nil && !errors.Is(err, io.EOF) {
				return "", "", err
			}
			return output.String(), strings.TrimSpace(plain.String()), nil
		case xhtml.TextToken:
			if skipDepth > 0 {
				continue
			}
			text := tokenizer.Token().Data
			output.WriteString(stdhtml.EscapeString(text))
			plain.WriteString(text)
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			token := tokenizer.Token()
			tag := strings.ToLower(token.Data)
			if tag == "script" || tag == "style" {
				skipDepth++
				continue
			}
			if skipDepth > 0 || !allowedTags[tag] {
				continue
			}
			output.WriteByte('<')
			output.WriteString(tag)
			for _, attr := range sanitizedActivityHTMLAttrs(tag, token.Attr) {
				output.WriteByte(' ')
				output.WriteString(attr.Key)
				output.WriteString(`="`)
				output.WriteString(stdhtml.EscapeString(attr.Val))
				output.WriteByte('"')
			}
			output.WriteByte('>')
			if tag == "br" || tag == "p" || tag == "li" {
				plain.WriteByte('\n')
			}
		case xhtml.EndTagToken:
			tag := strings.ToLower(tokenizer.Token().Data)
			if tag == "script" || tag == "style" {
				if skipDepth > 0 {
					skipDepth--
				}
				continue
			}
			if skipDepth > 0 || !allowedTags[tag] || voidTags[tag] {
				continue
			}
			output.WriteString("</")
			output.WriteString(tag)
			output.WriteByte('>')
			if tag == "p" || tag == "li" {
				plain.WriteByte('\n')
			}
		}
	}
}

func sanitizedActivityHTMLAttrs(tag string, attrs []xhtml.Attribute) []xhtml.Attribute {
	allowed := make([]xhtml.Attribute, 0, 3)
	for _, attr := range attrs {
		key := strings.ToLower(strings.TrimSpace(attr.Key))
		value := strings.TrimSpace(attr.Val)
		if value == "" {
			continue
		}
		switch {
		case tag == "a" && (key == "target" || key == "rel"):
			allowed = append(allowed, xhtml.Attribute{Key: key, Val: value})
		case tag == "a" && key == "href":
			parsed, err := url.Parse(value)
			if err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https" || parsed.Scheme == "mailto") {
				allowed = append(allowed, xhtml.Attribute{Key: key, Val: value})
			}
		case tag == "span" && (key == "class" || key == "data-mention-user-id"):
			allowed = append(allowed, xhtml.Attribute{Key: key, Val: value})
		}
	}
	return allowed
}
func nullableActivityAttachmentStorageObjectID(value sql.NullString) string {
	if value.Valid {
		return strings.TrimSpace(value.String)
	}
	return ""
}

func (l *ActivityLogic) hydrateAttachments(docs []activityCommentDocument) error {
	refs := make([]*activityCommentDocument, len(docs))
	for i := range docs {
		refs[i] = &docs[i]
	}
	return l.hydrateActivityAttachmentDocuments(refs)
}

func (l *ActivityLogic) hydrateActivityAttachmentDocuments(docs []*activityCommentDocument) error {
	if len(docs) == 0 || l == nil || l.svcCtx == nil || l.svcCtx.ActivityAttachmentsModel == nil {
		return nil
	}
	itemIDsByType := make(map[string][]string)
	for _, doc := range docs {
		if doc == nil {
			continue
		}
		itemIDsByType[doc.ItemType] = append(itemIDsByType[doc.ItemType], doc.ID)
		doc.Attachments = []types.ActivityAttachmentData{}
	}
	attachmentsByItem := make(map[string][]types.ActivityAttachmentData)
	for itemType, itemIDs := range itemIDsByType {
		rows, err := l.svcCtx.ActivityAttachmentsModel.FindByItems(l.ctx, itemType, itemIDs)
		if err != nil {
			l.Errorf("load activity attachments itemType=%s itemCount=%d: %v", itemType, len(itemIDs), err)
			continue
		}
		for _, row := range rows {
			if row == nil {
				continue
			}
			key := row.ItemType + "\x00" + row.ItemID
			attachmentsByItem[key] = append(attachmentsByItem[key], types.ActivityAttachmentData{
				ID: row.ID, StorageObjectID: nullableActivityAttachmentStorageObjectID(row.StorageObjectID), FileName: row.FileName, FileSize: row.FileSize,
				ContentType: row.ContentType, CreatedAt: row.CreatedAt.UnixMilli(),
			})
		}
	}
	for _, doc := range docs {
		if doc == nil {
			continue
		}
		doc.Attachments = attachmentsByItem[doc.ItemType+"\x00"+doc.ID]
		if doc.Attachments == nil {
			doc.Attachments = []types.ActivityAttachmentData{}
		}
	}
	return nil
}

func (l *ActivityLogic) hydrateActivityAttachments(doc *activityCommentDocument) error {
	if doc == nil || l == nil || l.svcCtx == nil || l.svcCtx.ActivityAttachmentsModel == nil {
		return nil
	}
	rows, err := l.svcCtx.ActivityAttachmentsModel.FindByItem(l.ctx, doc.ItemType, doc.ID)
	if err != nil {
		// Attachments are optional enrichment. A missing table or empty result
		// must not take down the timeline.
		l.Errorf("load activity attachments itemType=%s itemID=%s: %v", doc.ItemType, doc.ID, err)
		doc.Attachments = []types.ActivityAttachmentData{}
		return nil
	}
	doc.Attachments = make([]types.ActivityAttachmentData, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		doc.Attachments = append(doc.Attachments, types.ActivityAttachmentData{
			ID: row.ID, StorageObjectID: nullableActivityAttachmentStorageObjectID(row.StorageObjectID), FileName: row.FileName, FileSize: row.FileSize,
			ContentType: row.ContentType, CreatedAt: row.CreatedAt.UnixMilli(),
		})
	}
	return nil
}

func (l *ActivityLogic) signActivityAttachmentDownloadURL(row *model.ActivityAttachment, disposition, contentType string) (string, error) {
	signer, objectKey, err := l.resolveActivityAttachmentSigner(row)
	if err != nil {
		return "", err
	}
	return signer.SignDownloadURL(l.ctx, objectKey, l.svcCtx.Conf().ObjectStorage.SignURLTTLSeconds, disposition, contentType)
}

func (l *ActivityLogic) resolveActivityAttachmentSigner(row *model.ActivityAttachment) (storage.Client, string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.StorageClient == nil {
		return nil, "", ErrActivityStoreNotConfigured
	}
	if row == nil {
		return nil, "", ErrActivityNotFound
	}
	objectKey := strings.TrimSpace(row.ObjectKey)
	if objectKey == "" {
		return nil, "", ErrActivityNotFound
	}
	storageObjectID := strings.TrimSpace(row.StorageObjectID.String)
	if !row.StorageObjectID.Valid || storageObjectID == "" || l.svcCtx.StorageObjectsModel == nil {
		return l.svcCtx.StorageClient, objectKey, nil
	}
	storageObject, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, storageObjectID)
	if err != nil {
		if model.IsNotFound(err) {
			return l.svcCtx.StorageClient, objectKey, nil
		}
		return nil, "", fmt.Errorf("load activity attachment storage object: %w", err)
	}
	if storageObject == nil {
		return l.svcCtx.StorageClient, objectKey, nil
	}
	if storageObject.DeletedAt.Valid {
		return nil, "", ErrActivityNotFound
	}
	if key := strings.TrimSpace(storageObject.ObjectKey); key != "" {
		objectKey = key
	}
	client, err := resolveStoredObjectClient(l.svcCtx, storageObject)
	if err != nil {
		return nil, "", fmt.Errorf("init activity attachment signer: %w", err)
	}
	return client, objectKey, nil
}

// Reuse the configured client or resolve the object's recorded bucket/region.
// Callers must establish the object's authorization and active state first.
func resolveStoredObjectClient(service *svc.ServiceContext, storageObject *model.StorageObject) (storage.Client, error) {
	bucket := strings.TrimSpace(storageObject.Bucket)
	provider := strings.ToLower(strings.TrimSpace(storageObject.Provider))
	if provider == "" {
		provider = strings.ToLower(strings.TrimSpace(service.Conf().ObjectStorage.Provider))
	}
	if provider == "" {
		provider = "s3"
	}
	region := strings.TrimSpace(storageObject.Region.String)
	if region == "" {
		region = strings.TrimSpace(service.Conf().ObjectStorage.Region)
	}
	if bucket == "" || region == "" {
		return service.StorageClient, nil
	}
	defaultProvider := strings.ToLower(strings.TrimSpace(service.Conf().ObjectStorage.Provider))
	if defaultProvider == "" {
		defaultProvider = "s3"
	}
	if provider == defaultProvider &&
		strings.EqualFold(bucket, strings.TrimSpace(service.Conf().ObjectStorage.Bucket)) &&
		strings.EqualFold(region, strings.TrimSpace(service.Conf().ObjectStorage.Region)) {
		return service.StorageClient, nil
	}
	configuredEndpoint := strings.TrimSpace(service.Conf().ObjectStorage.Endpoint)
	endpoint := ""
	if provider == defaultProvider {
		endpoint = configuredEndpoint
	}
	if provider == "cos" {
		if endpoint == "" && strings.Contains(strings.ToLower(configuredEndpoint), "myqcloud.com") {
			endpoint = configuredEndpoint
		}
		if endpoint == "" {
			endpoint = storage.COSEndpointFromRegion(region)
		}
	}
	signer, err := storage.NewS3Client(storage.S3Config{
		Provider:  provider,
		Bucket:    bucket,
		Region:    region,
		Endpoint:  endpoint,
		AccessKey: strings.TrimSpace(service.Conf().ObjectStorage.AccessKey),
		SecretKey: strings.TrimSpace(service.Conf().ObjectStorage.SecretKey),
	})
	if err != nil {
		return nil, err
	}
	return signer, nil
}

func (l *ActivityLogic) findActivityAttachment(attachmentID string) (*model.ActivityAttachment, error) {
	attachmentID = strings.TrimSpace(attachmentID)
	if attachmentID == "" {
		return nil, ErrActivityInvalidRequest
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.ActivityAttachmentsModel == nil || l.store == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	row, err := l.svcCtx.ActivityAttachmentsModel.FindByID(l.ctx, attachmentID)
	if err != nil {
		return nil, ErrActivityNotFound
	}
	if row == nil || strings.TrimSpace(row.ID) == "" {
		return nil, ErrActivityNotFound
	}
	item, err := l.store.LookupComment(l.ctx, row.ItemType, row.ItemID)
	if err != nil {
		return nil, ErrActivityNotFound
	}
	if err := l.authorizeFeedbackActivityObject(item.ObjectType, item.ObjectID); err != nil {
		return nil, err
	}
	return row, nil
}

// GetAttachmentDownload returns a download redirect target after confirming that
// the attachment remains bound to an activity item. The bytes never pass through
// the backend; the signed URL TTL limits access after issuance.
func (l *ActivityLogic) GetAttachmentDownload(attachmentID string) (string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.StorageClient == nil {
		return "", ErrActivityStoreNotConfigured
	}
	row, err := l.findActivityAttachment(attachmentID)
	if err != nil {
		return "", err
	}
	objectKey := strings.TrimSpace(row.ObjectKey)
	if objectKey == "" {
		fileURL := strings.TrimSpace(row.FileURL)
		if fileURL == "" {
			return "", ErrActivityNotFound
		}
		return fileURL, nil
	}
	fileName := strings.TrimSpace(row.FileName)
	if fileName == "" {
		fileName = "attachment"
	}
	contentType := strings.TrimSpace(row.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	disposition := tool.BuildAttachmentContentDisposition(fileName, "attachment")
	signedURL, err := l.signActivityAttachmentDownloadURL(row, disposition, contentType)
	if err != nil {
		return "", fmt.Errorf("sign activity attachment download URL: %w", err)
	}
	return signedURL, nil
}

// ActivityAttachmentContent is the raw file body for same-origin proxy downloads
// (e.g. browser → limen upload where signed CDN URLs are blocked by CORS).
type ActivityAttachmentContent struct {
	ID          string
	FileName    string
	ContentType string
	Body        []byte
}

// GetAttachmentContent reads attachment bytes via the storage client so the
// browser never has to fetch a cross-origin signed URL.
func (l *ActivityLogic) GetAttachmentContent(attachmentID string) (*ActivityAttachmentContent, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.StorageClient == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	row, err := l.findActivityAttachment(attachmentID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(row.ObjectKey) == "" {
		// Legacy rows that only keep an absolute FileURL cannot be proxied
		// through managed storage; callers should fall back to download-url.
		return nil, ErrActivityNotFound
	}
	signer, objectKey, err := l.resolveActivityAttachmentSigner(row)
	if err != nil {
		return nil, err
	}
	body, err := signer.Get(l.ctx, objectKey)
	if err != nil {
		return nil, fmt.Errorf("read activity attachment content: %w", err)
	}
	fileName := strings.TrimSpace(row.FileName)
	if fileName == "" {
		fileName = "attachment"
	}
	contentType := strings.TrimSpace(row.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return &ActivityAttachmentContent{
		ID:          row.ID,
		FileName:    fileName,
		ContentType: contentType,
		Body:        body,
	}, nil
}
