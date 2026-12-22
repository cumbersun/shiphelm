package logic

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type activityTaskProgressSQLProbe struct {
	logger.Interface
	calls int
}

func (p *activityTaskProgressSQLProbe) LogMode(logger.LogLevel) logger.Interface { return p }

func (p *activityTaskProgressSQLProbe) Trace(context.Context, time.Time, func() (string, int64), error) {
	p.calls++
}

type fakeActivityStore struct {
	sequence           int64
	comments           []activityCommentDocument
	events             []activityEventDocument
	inserted           []activityCommentDocument
	previewCallParents [][]activityParentRef
	detailCalls        [][]string
}

type activityDeleteAttachmentModel struct {
	rows []*model.ActivityAttachment
}

func (m *activityDeleteAttachmentModel) Insert(context.Context, *model.ActivityAttachment) error {
	return nil
}

func (m *activityDeleteAttachmentModel) FindByItem(context.Context, string, string) ([]*model.ActivityAttachment, error) {
	return m.rows, nil
}

func (m *activityDeleteAttachmentModel) FindByItems(context.Context, string, []string) ([]*model.ActivityAttachment, error) {
	return m.rows, nil
}

func (m *activityDeleteAttachmentModel) FindByID(context.Context, string) (*model.ActivityAttachment, error) {
	if len(m.rows) == 0 {
		return nil, errors.New("not found")
	}
	return m.rows[0], nil
}

func (s *fakeActivityStore) NextSequence(context.Context) (int64, error) {
	s.sequence++
	return s.sequence, nil
}

func (s *fakeActivityStore) InsertComment(_ context.Context, doc activityCommentDocument) error {
	s.inserted = append(s.inserted, doc)
	s.comments = append(s.comments, doc)
	return nil
}

func (s *fakeActivityStore) GetComment(_ context.Context, itemType, id string) (activityCommentDocument, error) {
	return s.lookupComment(itemType, id, false)
}

func (s *fakeActivityStore) LookupComment(_ context.Context, itemType, id string) (activityCommentDocument, error) {
	return s.lookupComment(itemType, id, true)
}

func (s *fakeActivityStore) lookupComment(itemType, id string, includeDeleted bool) (activityCommentDocument, error) {
	for _, doc := range s.comments {
		if doc.ID == id && (itemType == "" || doc.ItemType == itemType) && (includeDeleted || doc.DeletedAt == nil) {
			return doc, nil
		}
	}
	return activityCommentDocument{}, ErrActivityNotFound
}

func (s *fakeActivityStore) GetSystemEvent(_ context.Context, id string) (activityEventDocument, error) {
	for _, doc := range s.events {
		if doc.EventID == id {
			return doc, nil
		}
	}
	return activityEventDocument{}, ErrActivityNotFound
}

func (s *fakeActivityStore) UpdateComment(_ context.Context, next activityCommentDocument) (activityCommentDocument, error) {
	for i, doc := range s.comments {
		if doc.ID == next.ID && doc.ItemType == next.ItemType && doc.DeletedAt == nil {
			s.comments[i] = next
			return next, nil
		}
	}
	return activityCommentDocument{}, ErrActivityNotFound
}

func (s *fakeActivityStore) SoftDeleteComment(_ context.Context, itemType, id, deletedBy string, at time.Time) error {
	for i, doc := range s.comments {
		if doc.ID == id && doc.ItemType == itemType && doc.DeletedAt == nil {
			s.comments[i].DeletedAt = &at
			s.comments[i].DeletedBy = deletedBy
			return nil
		}
	}
	return ErrActivityNotFound
}

func (s *fakeActivityStore) ListComments(_ context.Context, filter activityTimelineFilter) ([]activityCommentDocument, error) {
	out := make([]activityCommentDocument, 0, len(s.comments))
	allowed := make(map[string]struct{}, len(filter.ItemTypes))
	for _, itemType := range filter.ItemTypes {
		allowed[itemType] = struct{}{}
	}
	for _, doc := range s.comments {
		if doc.DeletedAt != nil && !filter.IncludeDeleted {
			continue
		}
		if filter.ObjectType != "" && doc.ObjectType != filter.ObjectType {
			continue
		}
		if filter.ObjectID != "" && doc.ObjectID != filter.ObjectID {
			continue
		}
		if len(allowed) > 0 {
			if _, ok := allowed[doc.ItemType]; !ok {
				continue
			}
		}
		if filter.ParentType != "" || filter.ParentID != "" {
			if doc.ParentItemType != filter.ParentType || doc.ParentItemID != filter.ParentID {
				continue
			}
		} else if doc.ParentItemID != "" {
			continue
		}
		entry := activityTimelineEntry{id: doc.ID, occurredAt: doc.OccurredAt, sequence: doc.Sequence}
		if !fakeCursorAllows(entry, filter.Cursor, filter.Ascending) {
			continue
		}
		out = append(out, doc)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return activityEntryLess(activityTimelineEntry{id: out[i].ID, occurredAt: out[i].OccurredAt, sequence: out[i].Sequence}, activityTimelineEntry{id: out[j].ID, occurredAt: out[j].OccurredAt, sequence: out[j].Sequence}, filter.Ascending)
	})
	if filter.PageSize > 0 && len(out) > filter.PageSize {
		out = out[:filter.PageSize]
	}
	return out, nil
}

func (s *fakeActivityStore) ListEvents(_ context.Context, filter activityTimelineFilter) ([]activityEventDocument, error) {
	out := make([]activityEventDocument, 0, len(s.events))
	excluded := make(map[string]struct{}, len(filter.ExcludedEventTypes))
	for _, eventType := range filter.ExcludedEventTypes {
		excluded[eventType] = struct{}{}
	}
	included := make(map[string]struct{}, len(filter.EventTypes))
	for _, eventType := range filter.EventTypes {
		included[eventType] = struct{}{}
	}
	for _, doc := range s.events {
		if doc.ObjectType != filter.ObjectType || doc.ObjectID != filter.ObjectID {
			continue
		}
		if len(filter.OperationIDs) > 0 && !slices.Contains(filter.OperationIDs, doc.OperationID) {
			continue
		}
		if len(included) > 0 {
			if _, ok := included[doc.EventType]; !ok {
				continue
			}
		} else if _, hidden := excluded[doc.EventType]; hidden {
			continue
		}
		entry := activityTimelineEntry{id: doc.EventID, occurredAt: doc.OccurredAt, sequence: doc.Sequence}
		if !activityCursorAllows(entry, filter.Cursor, false) {
			continue
		}
		out = append(out, doc)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return activityEntryLess(activityTimelineEntry{id: out[i].EventID, occurredAt: out[i].OccurredAt, sequence: out[i].Sequence}, activityTimelineEntry{id: out[j].EventID, occurredAt: out[j].OccurredAt, sequence: out[j].Sequence}, false)
	})
	if filter.PageSize > 0 && len(out) > filter.PageSize {
		out = out[:filter.PageSize]
	}
	return out, nil
}

func (s *fakeActivityStore) ListReplyPreviews(_ context.Context, parents []activityParentRef, limit int) (map[activityParentRef][]activityCommentDocument, error) {
	s.previewCallParents = append(s.previewCallParents, append([]activityParentRef(nil), parents...))
	previews := make(map[activityParentRef][]activityCommentDocument, len(parents))
	for _, parent := range parents {
		for _, doc := range s.comments {
			if doc.ItemType != types.ActivityItemTypeReply || doc.ParentItemType != parent.ItemType || doc.ParentItemID != parent.ItemID {
				continue
			}
			previews[parent] = append(previews[parent], doc)
		}
		sort.SliceStable(previews[parent], func(i, j int) bool {
			return activityEntryLess(activityTimelineEntry{id: previews[parent][i].ID, occurredAt: previews[parent][i].OccurredAt, sequence: previews[parent][i].Sequence}, activityTimelineEntry{id: previews[parent][j].ID, occurredAt: previews[parent][j].OccurredAt, sequence: previews[parent][j].Sequence}, true)
		})
		if len(previews[parent]) > limit {
			previews[parent] = previews[parent][:limit]
		}
	}
	return previews, nil
}

func (s *fakeActivityStore) CountReplies(_ context.Context, parents []activityParentRef) (map[activityParentRef]int, error) {
	counts := make(map[activityParentRef]int, len(parents))
	wanted := make(map[activityParentRef]struct{}, len(parents))
	for _, parent := range parents {
		wanted[parent] = struct{}{}
	}
	for _, doc := range s.comments {
		if doc.ItemType != types.ActivityItemTypeReply {
			continue
		}
		parent := activityParentRef{ItemType: doc.ParentItemType, ItemID: doc.ParentItemID}
		if _, ok := wanted[parent]; ok {
			counts[parent]++
		}
	}
	return counts, nil
}

func (s *fakeActivityStore) ListMentionInbox(_ context.Context, userID string, since time.Time, _ []string, _ []string) ([]activityCommentDocument, error) {
	out := make([]activityCommentDocument, 0)
	for _, doc := range s.comments {
		if doc.DeletedAt != nil || (doc.ObjectType != string(types.ActivityObjectTypeRequirement) && doc.ObjectType != string(types.ActivityObjectTypeTask) && doc.ObjectType != string(types.ActivityObjectTypeProject) && doc.ObjectType != string(types.ActivityObjectTypeBug) && doc.ObjectType != string(types.ActivityObjectTypeMission)) || doc.OccurredAt.Before(since) {
			continue
		}
		if doc.ItemType != types.ActivityItemTypeComment && doc.ItemType != types.ActivityItemTypeTopic && doc.ItemType != types.ActivityItemTypeReply {
			continue
		}
		mentioned := false
		for _, mention := range doc.Mentions {
			if mention.UserID == userID {
				mentioned = true
				break
			}
		}
		if mentioned {
			out = append(out, doc)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].OccurredAt.Equal(out[j].OccurredAt) {
			return out[i].Sequence > out[j].Sequence
		}
		return out[i].OccurredAt.After(out[j].OccurredAt)
	})
	return out, nil
}

func (s *fakeActivityStore) FindMentionInboxDetails(_ context.Context, ids []string) ([]activityCommentDocument, error) {
	s.detailCalls = append(s.detailCalls, ids)
	wanted := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		wanted[id] = struct{}{}
	}
	out := make([]activityCommentDocument, 0, len(ids))
	for _, doc := range s.comments {
		if _, ok := wanted[doc.ID]; ok && doc.DeletedAt == nil {
			out = append(out, doc)
		}
	}
	return out, nil
}

func (s *fakeActivityStore) MarkMentionInboxRead(_ context.Context, userID, commentID string, _ time.Time, _ []string, _ []string) (bool, error) {
	for i := range s.comments {
		doc := &s.comments[i]
		if doc.ID != commentID || doc.DeletedAt != nil {
			continue
		}
		mentioned := false
		for _, mention := range doc.Mentions {
			if mention.UserID == userID {
				mentioned = true
				break
			}
		}
		if !mentioned {
			return false, nil
		}
		for _, readUserID := range doc.WorkbenchReadBy {
			if readUserID == userID {
				return true, nil
			}
		}
		doc.WorkbenchReadBy = append(doc.WorkbenchReadBy, userID)
		return true, nil
	}
	return false, nil
}

func fakeCursorAllows(entry activityTimelineEntry, cursor *activityCursor, ascending bool) bool {
	return activityCursorAllows(entry, cursor, ascending)
}

func newTestActivityLogic(store *fakeActivityStore, userID string, now time.Time) *ActivityLogic {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, userID)
	return &ActivityLogic{ctx: ctx, store: store, now: func() time.Time { return now }}
}

func TestActivityMentionInboxListsRecentMentionsAndTracksReadState(t *testing.T) {
	base := time.Date(2026, 8, 24, 10, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{comments: []activityCommentDocument{
		{
			ID: "comment-new", ObjectType: string(types.ActivityObjectTypeRequirement), ObjectID: "req-1", ItemType: types.ActivityItemTypeComment,
			Author: activityEventActor{ID: "author-1", Name: "Ann", AvatarURL: "ann.png"}, Content: activityContentDocument{Raw: "@User 请确认"},
			Mentions: []activityMentionDocument{{UserID: "user-1", Username: "User"}}, OccurredAt: base.Add(-time.Hour), Sequence: 4,
		},
		{
			ID: "reply-read", ObjectType: string(types.ActivityObjectTypeRequirement), ObjectID: "req-2", ItemType: types.ActivityItemTypeReply,
			ParentItemType: types.ActivityItemTypeComment, ParentItemID: "comment-parent",
			Author: activityEventActor{ID: "author-2", Name: "Bob"}, Content: activityContentDocument{Raw: "已处理"},
			Mentions: []activityMentionDocument{{UserID: "user-1", Username: "User"}}, WorkbenchReadBy: []string{"user-1"}, OccurredAt: base.Add(-2 * time.Hour), Sequence: 3,
		},
		{
			ID: "bug-comment", ObjectType: string(types.ActivityObjectTypeBug), ObjectID: "bug-1", ItemType: types.ActivityItemTypeComment,
			Author: activityEventActor{ID: "author-3", Name: "Cat"}, Content: activityContentDocument{Raw: "请处理 BUG"},
			Mentions: []activityMentionDocument{{UserID: "user-1", Username: "User"}}, OccurredAt: base.Add(-90 * time.Minute), Sequence: 6,
		},
		{
			ID: "task-comment", ObjectType: string(types.ActivityObjectTypeTask), ObjectID: "task-1", ItemType: types.ActivityItemTypeComment,
			Author: activityEventActor{ID: "author-4", Name: "Dan"}, Content: activityContentDocument{Raw: "请处理任务"},
			Mentions: []activityMentionDocument{{UserID: "user-1", Username: "User"}}, OccurredAt: base.Add(-45 * time.Minute), Sequence: 8,
		},
		{
			ID: "project-topic", ObjectType: string(types.ActivityObjectTypeProject), ObjectID: "project-1", ItemType: types.ActivityItemTypeTopic,
			Author: activityEventActor{ID: "author-5", Name: "Eva"}, Title: "项目风险确认",
			Mentions: []activityMentionDocument{{UserID: "user-1", Username: "User"}}, OccurredAt: base.Add(-75 * time.Minute), Sequence: 7,
		},
		{
			ID: "comment-old", ObjectType: string(types.ActivityObjectTypeRequirement), ObjectID: "req-3", ItemType: types.ActivityItemTypeComment,
			Mentions: []activityMentionDocument{{UserID: "user-1", Username: "User"}}, OccurredAt: base.Add(-8 * 24 * time.Hour), Sequence: 2,
		},
		{
			ID: "comment-other-user", ObjectType: string(types.ActivityObjectTypeRequirement), ObjectID: "req-4", ItemType: types.ActivityItemTypeComment,
			Mentions: []activityMentionDocument{{UserID: "user-2", Username: "Other"}}, OccurredAt: base.Add(-30 * time.Minute), Sequence: 5,
		},
	}}
	logic := newTestActivityLogic(store, "user-1", base)

	items, err := logic.ListMentionInbox("user-1", base.Add(-7*24*time.Hour))
	if err != nil {
		t.Fatalf("ListMentionInbox() error = %v", err)
	}
	if len(items) != 5 || items[0].ID != "task-comment" || items[1].ID != "comment-new" || items[2].ID != "project-topic" || items[3].ID != "bug-comment" || items[4].ID != "reply-read" {
		t.Fatalf("ListMentionInbox() items = %#v", items)
	}
	if items[0].Read || !items[4].Read || items[0].ObjectType != "task" || items[2].ObjectType != "project" || items[3].ObjectType != "bug" || items[3].ObjectID != "bug-1" || items[4].ParentItemID != "comment-parent" {
		t.Fatalf("ListMentionInbox() projection = %#v", items)
	}

	matched, err := logic.MarkMentionInboxRead("user-1", "comment-new")
	if err != nil || !matched {
		t.Fatalf("MarkMentionInboxRead() matched = %v, error = %v", matched, err)
	}
	items, err = logic.ListMentionInbox("user-1", base.Add(-7*24*time.Hour))
	if err != nil || !items[1].Read {
		t.Fatalf("read state after mark = %#v, error = %v", items, err)
	}
}

func TestActivityMentionInboxLoadsPageDetailsByID(t *testing.T) {
	base := time.Date(2026, 10, 30, 8, 0, 0, 0, time.UTC)
	progress := &types.TaskProgressActivityData{NextHandlerUserID: "user-9"}
	bugProgress := &types.BugProgressActivityData{NextHandlerUserIDs: []string{"user-9"}}
	origin := &types.ActivityOrigin{Type: "task_progress_daily"}
	store := &fakeActivityStore{comments: []activityCommentDocument{
		{ID: "comment-1", ObjectType: "task", ObjectID: "task-1", Content: activityContentDocument{Raw: "  今日进展  "}, Origin: origin, TaskProgress: progress, OccurredAt: base},
		{ID: "topic-1", ObjectType: "project", ObjectID: "project-1", Title: "项目风险确认", OccurredAt: base},
		{ID: "bug-comment-1", ObjectType: "bug", ObjectID: "bug-1", Content: activityContentDocument{Raw: "Bug 进展"}, BugProgress: bugProgress, OccurredAt: base},
	}}
	logic := newTestActivityLogic(store, "user-1", base)
	summary := []ActivityMentionInboxItem{
		{ID: "topic-1", ObjectType: "project", ObjectID: "project-1", Read: true},
		{ID: "comment-1", ObjectType: "task", ObjectID: "task-1"},
		{ID: "comment-gone", ObjectType: "task", ObjectID: "task-2"},
		{ID: "bug-comment-1", ObjectType: "bug", ObjectID: "bug-1"},
	}

	items, err := logic.LoadMentionInboxDetails(summary)
	if err != nil {
		t.Fatalf("LoadMentionInboxDetails() error = %v", err)
	}
	if len(items) != 3 || items[0].ID != "topic-1" || items[1].ID != "comment-1" || items[2].ID != "bug-comment-1" {
		t.Fatalf("details keep page order and drop missing docs: %#v", items)
	}
	if items[0].Content != "项目风险确认" || !items[0].Read || items[1].Content != "今日进展" || items[1].Origin != origin || items[1].TaskProgress != progress || items[2].BugProgress != bugProgress {
		t.Fatalf("details = %#v", items)
	}
	if len(store.detailCalls) != 1 || len(store.detailCalls[0]) != 4 {
		t.Fatalf("details must load the whole page in one query: %#v", store.detailCalls)
	}
}

func TestActivityTimelineMergesSystemEventsAndCommentsWithCursor(t *testing.T) {
	base := time.Date(2026, 8, 11, 9, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{
		comments: []activityCommentDocument{
			{ID: "comment-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeComment, Author: activityEventActor{Type: activityActorUser, ID: "u1", Name: "Ann"}, Content: activityContentDocument{Format: "markdown", Raw: "comment"}, OccurredAt: base.Add(-time.Minute), CreatedAt: base.Add(-time.Minute), UpdatedAt: base.Add(-time.Minute), Sequence: 2},
			{ID: "topic-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeTopic, Author: activityEventActor{Type: activityActorUser, ID: "u2", Name: "Bob"}, Title: "topic", Status: activityTopicStatusOpen, Content: activityContentDocument{Format: "markdown", Raw: "topic"}, OccurredAt: base.Add(-2 * time.Minute), CreatedAt: base.Add(-2 * time.Minute), UpdatedAt: base.Add(-2 * time.Minute), Sequence: 3},
			{ID: "reply-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeReply, ParentItemType: types.ActivityItemTypeComment, ParentItemID: "comment-1", Author: activityEventActor{Type: activityActorUser, ID: "u3", Name: "Cat"}, Content: activityContentDocument{Format: "markdown", Raw: "reply"}, OccurredAt: base.Add(-30 * time.Second), CreatedAt: base.Add(-30 * time.Second), UpdatedAt: base.Add(-30 * time.Second), Sequence: 4},
		},
		events: []activityEventDocument{{EventID: "event-1", ObjectType: "requirement", ObjectID: "req-1", EventType: "requirement_status_changed", ActionType: "update", Actor: activityEventActor{Type: activityActorSystem, Name: "Codrive 系统", SystemKey: "codrive_system"}, Summary: "系统事件", Source: "web", OccurredAt: base, CreatedAt: base, Sequence: 1}},
	}
	logic := newTestActivityLogic(store, "u1", base)

	first, err := logic.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "requirement", ObjectID: "req-1", PageSize: 2})
	if err != nil {
		t.Fatalf("ListTimeline first page error = %v", err)
	}
	if len(store.previewCallParents) != 1 || len(store.previewCallParents[0]) != 1 {
		t.Fatalf("reply previews should use one batched store call: %+v", store.previewCallParents)
	}
	if got := []string{first.Items[0].ID, first.Items[1].ID}; strings.Join(got, ",") != "event-1,comment-1" {
		t.Fatalf("first page ids = %v", got)
	}
	if !first.HasMore || first.NextCursor == "" {
		t.Fatalf("expected next cursor on first page: %+v", first)
	}
	if first.Items[0].Permissions.CanEdit || first.Items[0].Permissions.CanDelete {
		t.Fatalf("system events must not be editable: %+v", first.Items[0])
	}
	if !first.Items[0].Permissions.CanReply {
		t.Fatalf("system events should allow discussion replies: %+v", first.Items[0])
	}
	if first.Items[0].ReplyCount != 0 || len(first.Items[0].ReplyPreview) != 0 {
		t.Fatalf("system event line must not inline reply preview: %+v", first.Items[0])
	}
	if !first.Items[1].Permissions.CanReply {
		t.Fatalf("first-level comments stay replyable to the author: %+v", first.Items[1])
	}
	if first.Items[1].ReplyCount != 1 || len(first.Items[1].ReplyPreview) != 1 || first.Items[1].ReplyPreview[0].ID != "reply-1" {
		t.Fatalf("reply preview/count not populated: %+v", first.Items[1])
	}

	if _, err := logic.CreateReply(types.ActivityItemTypeSystemEvent, "event-1", &types.CreateActivityReplyRequest{Content: "<p>got it</p>", ContentFormat: types.ActivityContentFormatHTML}); err != nil {
		t.Fatalf("CreateReply on system event error = %v", err)
	}

	second, err := logic.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "requirement", ObjectID: "req-1", PageSize: 2, Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("ListTimeline second page error = %v", err)
	}
	if len(second.Items) != 1 || second.Items[0].ID != "topic-1" || second.HasMore {
		t.Fatalf("second page = %+v", second)
	}

	withoutSystem, err := logic.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "requirement", ObjectID: "req-1", PageSize: 2, IncludeSystemEvents: "false"})
	if err != nil {
		t.Fatalf("ListTimeline without system error = %v", err)
	}
	if len(withoutSystem.Items) != 2 || withoutSystem.Items[0].ItemType == types.ActivityItemTypeSystemEvent || !withoutSystem.Permissions.CanViewSystemEvents {
		t.Fatalf("system events should be filtered without removing permission to re-enable them: %+v", withoutSystem)
	}
}

func TestActivityTimelineBatchesReplyPreviewsAcrossParents(t *testing.T) {
	base := time.Date(2026, 8, 11, 9, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{comments: []activityCommentDocument{
		{ID: "comment-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeComment, Author: activityEventActor{Type: activityActorUser, ID: "u1"}, Content: activityContentDocument{Format: "markdown", Raw: "comment"}, OccurredAt: base.Add(2 * time.Minute), CreatedAt: base, UpdatedAt: base, Sequence: 6},
		{ID: "topic-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeTopic, Author: activityEventActor{Type: activityActorUser, ID: "u2"}, Content: activityContentDocument{Format: "markdown", Raw: "topic"}, OccurredAt: base.Add(time.Minute), CreatedAt: base, UpdatedAt: base, Sequence: 5},
		{ID: "comment-reply-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeReply, ParentItemType: types.ActivityItemTypeComment, ParentItemID: "comment-1", Author: activityEventActor{Type: activityActorUser, ID: "u2"}, Content: activityContentDocument{Format: "markdown", Raw: "first"}, OccurredAt: base, CreatedAt: base, UpdatedAt: base, Sequence: 1},
		{ID: "comment-reply-2", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeReply, ParentItemType: types.ActivityItemTypeComment, ParentItemID: "comment-1", Author: activityEventActor{Type: activityActorUser, ID: "u3"}, Content: activityContentDocument{Format: "markdown", Raw: "second"}, OccurredAt: base.Add(time.Second), CreatedAt: base, UpdatedAt: base, Sequence: 2},
		{ID: "topic-reply-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeReply, ParentItemType: types.ActivityItemTypeTopic, ParentItemID: "topic-1", Author: activityEventActor{Type: activityActorUser, ID: "u3"}, Content: activityContentDocument{Format: "markdown", Raw: "first"}, OccurredAt: base, CreatedAt: base, UpdatedAt: base, Sequence: 3},
	}}
	logic := newTestActivityLogic(store, "u1", base)

	got, err := logic.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "requirement", ObjectID: "req-1", PageSize: 20, ReplyPreviewLimit: 1})
	if err != nil {
		t.Fatalf("ListTimeline error = %v", err)
	}
	if len(store.previewCallParents) != 1 || len(store.previewCallParents[0]) != 2 {
		t.Fatalf("reply previews should make one batch request for both parents: %+v", store.previewCallParents)
	}
	if len(got.Items) != 2 || got.Items[0].ID != "comment-1" || got.Items[1].ID != "topic-1" {
		t.Fatalf("timeline items = %+v", got.Items)
	}
	if got.Items[0].ReplyCount != 2 || len(got.Items[0].ReplyPreview) != 1 || got.Items[0].ReplyPreview[0].ID != "comment-reply-1" {
		t.Fatalf("comment reply preview = %+v", got.Items[0])
	}
	if got.Items[1].ReplyCount != 1 || len(got.Items[1].ReplyPreview) != 1 || got.Items[1].ReplyPreview[0].ID != "topic-reply-1" {
		t.Fatalf("topic reply preview = %+v", got.Items[1])
	}
}

func TestActivityTimelineSkipsReplyPreviewBatchWhenDisabled(t *testing.T) {
	base := time.Date(2026, 8, 11, 9, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{comments: []activityCommentDocument{
		{ID: "comment-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeComment, Author: activityEventActor{Type: activityActorUser, ID: "u1"}, Content: activityContentDocument{Format: "markdown", Raw: "comment"}, OccurredAt: base, CreatedAt: base, UpdatedAt: base, Sequence: 2},
		{ID: "reply-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeReply, ParentItemType: types.ActivityItemTypeComment, ParentItemID: "comment-1", Author: activityEventActor{Type: activityActorUser, ID: "u2"}, Content: activityContentDocument{Format: "markdown", Raw: "reply"}, OccurredAt: base, CreatedAt: base, UpdatedAt: base, Sequence: 1},
	}}
	logic := newTestActivityLogic(store, "u1", base)

	got, err := logic.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "requirement", ObjectID: "req-1", PageSize: 20, IncludeReplyPreview: "false"})
	if err != nil {
		t.Fatalf("ListTimeline error = %v", err)
	}
	if len(store.previewCallParents) != 0 {
		t.Fatalf("disabled reply previews must not query preview batch: %+v", store.previewCallParents)
	}
	if len(got.Items) != 1 || got.Items[0].ReplyCount != 1 || len(got.Items[0].ReplyPreview) != 0 {
		t.Fatalf("timeline without reply preview = %+v", got.Items)
	}
}

func TestRequirementTimelineHidesRelatedTaskAndBugStatusEvents(t *testing.T) {
	base := time.Date(2026, 8, 11, 9, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{events: []activityEventDocument{
		{EventID: "node-started", ObjectType: "requirement", ObjectID: "req-1", EventType: "requirement_node_started", ActionType: "status_flow", Actor: activityEventActor{Type: activityActorUser, ID: "u1", Name: "Ann"}, Summary: "开始处理节点", OccurredAt: base.Add(4 * time.Minute), CreatedAt: base.Add(4 * time.Minute), Sequence: 5},
		{EventID: "task-linked", ObjectType: "requirement", ObjectID: "req-1", EventType: "requirement_task_linked", ActionType: "relation", Actor: activityEventActor{Type: activityActorUser, ID: "u1", Name: "Ann"}, Summary: "关联子任务", OccurredAt: base.Add(3 * time.Minute), CreatedAt: base.Add(3 * time.Minute), Sequence: 4},
		{EventID: "legacy-task-status", ObjectType: "requirement", ObjectID: "req-1", EventType: "task_status_changed", ActionType: "status_flow", Actor: activityEventActor{Type: activityActorUser, ID: "u1", Name: "Ann"}, Summary: "任务状态", OccurredAt: base.Add(2 * time.Minute), CreatedAt: base.Add(2 * time.Minute), Sequence: 3},
		{EventID: "legacy-bug-status", ObjectType: "requirement", ObjectID: "req-1", EventType: "bug_status_changed", ActionType: "status_flow", Actor: activityEventActor{Type: activityActorUser, ID: "u1", Name: "Ann"}, Summary: "BUG状态", OccurredAt: base.Add(time.Minute), CreatedAt: base.Add(time.Minute), Sequence: 2},
		{EventID: "requirement-status", ObjectType: "requirement", ObjectID: "req-1", EventType: "requirement_status_changed", ActionType: "status_flow", Actor: activityEventActor{Type: activityActorUser, ID: "u1", Name: "Ann"}, Summary: "需求状态", OccurredAt: base, CreatedAt: base, Sequence: 1},
	}}
	logic := newTestActivityLogic(store, "u1", base.Add(4*time.Minute))

	got, err := logic.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "requirement", ObjectID: "req-1", PageSize: 20})
	if err != nil {
		t.Fatalf("ListTimeline error = %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].ID != "requirement-status" {
		t.Fatalf("items = %+v", got.Items)
	}
}

func TestCreateActivityCommentStoresMarkdownAndSanitizedHTML(t *testing.T) {
	now := time.Date(2026, 8, 11, 10, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{sequence: 40}
	logic := newTestActivityLogic(store, "u1", now)
	markdown := "  **Hello @Lee**\n\n- first\n- second\n"

	item, err := logic.CreateComment(&types.CreateActivityCommentRequest{
		ObjectType: "bug", ObjectID: "bug-1", ContentFormat: types.ActivityContentFormatMarkdown, Content: markdown, MentionedUserIDs: []string{"u2", "u2"},
	})
	if err != nil {
		t.Fatalf("CreateComment markdown error = %v", err)
	}
	if item.ID == "" || item.ItemType != types.ActivityItemTypeComment || item.Sequence != 41 {
		t.Fatalf("created item = %+v", item)
	}
	if got := store.inserted[0].Content; got.Format != types.ActivityContentFormatMarkdown || got.Raw != markdown {
		t.Fatalf("stored markdown = %+v", got)
	}
	if len(store.inserted[0].Mentions) != 1 || store.inserted[0].Mentions[0].UserID != "u2" {
		t.Fatalf("mention snapshot = %+v", store.inserted[0].Mentions)
	}
	if store.inserted[0].Author.Type != activityActorUser || store.inserted[0].Author.ID != "u1" {
		t.Fatalf("default author = %+v", store.inserted[0].Author)
	}

	html := `<p>Hello <strong>world</strong><script>alert(1)</script><a href="javascript:alert(1)" onclick="evil()">bad</a><a href="https://example.test">safe</a></p>`
	if _, err := logic.CreateComment(&types.CreateActivityCommentRequest{
		ObjectType: "bug", ObjectID: "bug-1", ContentFormat: types.ActivityContentFormatHTML, Content: html,
	}); err != nil {
		t.Fatalf("CreateComment HTML error = %v", err)
	}
	storedHTML := store.inserted[1].Content
	if storedHTML.Format != types.ActivityContentFormatHTML || strings.Contains(storedHTML.Raw, "script") || strings.Contains(storedHTML.Raw, "javascript:") || strings.Contains(storedHTML.Raw, "onclick") || !strings.Contains(storedHTML.Raw, `href="https://example.test"`) {
		t.Fatalf("sanitized HTML = %+v", storedHTML)
	}

	for _, contentFormat := range []string{"", "plain", "rich_text"} {
		_, err := logic.CreateComment(&types.CreateActivityCommentRequest{ObjectType: "bug", ObjectID: "bug-1", ContentFormat: contentFormat, Content: "content"})
		if !errors.Is(err, ErrActivityInvalidRequest) {
			t.Fatalf("format %q error = %v, want invalid request", contentFormat, err)
		}
	}
}

func TestCreateActivityCommentSupportsMissionObjectType(t *testing.T) {
	now := time.Date(2026, 8, 11, 10, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{sequence: 10}
	logic := newTestActivityLogic(store, "u1", now)

	item, err := logic.CreateComment(&types.CreateActivityCommentRequest{
		ObjectType:    "mission",
		ObjectID:      "mission-1",
		ContentFormat: types.ActivityContentFormatMarkdown,
		Content:       "mission comment",
	})
	if err != nil {
		t.Fatalf("CreateComment mission error = %v", err)
	}
	if item.ObjectType != "mission" || item.ObjectID != "mission-1" || item.ItemType != types.ActivityItemTypeComment {
		t.Fatalf("mission comment item = %+v", item)
	}
	if len(store.inserted) != 1 || store.inserted[0].ObjectType != "mission" {
		t.Fatalf("stored mission comment = %+v", store.inserted)
	}
}

func TestActivityTimelineSupportsMissionSystemEvents(t *testing.T) {
	base := time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{
		events: []activityEventDocument{
			{
				EventID:    "event-mission-status",
				ObjectType: "mission",
				ObjectID:   "mission-1",
				EventType:  "mission_status_changed",
				ActionType: "status_flow",
				Actor:      activityEventActor{Type: activityActorUser, ID: "u1", Name: "Ann"},
				Summary:    "将临时任务状态从「待开始」变更为「进行中」",
				Detail: &ActivityEventDetailInput{
					Changes: []ActivityFieldChange{
						{Field: "status", Label: "状态", OldValue: "pending", NewValue: "in_progress"},
					},
					DetailTarget: map[string]any{"targetType": "field", "fieldKey": "status"},
				},
				Source:     "web",
				OccurredAt: base,
				CreatedAt:  base,
				Sequence:   12,
			},
		},
	}
	logic := newTestActivityLogic(store, "u1", base)

	got, err := logic.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "mission", ObjectID: "mission-1", PageSize: 20})
	if err != nil {
		t.Fatalf("ListTimeline mission error = %v", err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("timeline item count = %d, want 1", len(got.Items))
	}
	item := got.Items[0]
	if item.ID != "event-mission-status" || item.ObjectType != "mission" || item.ObjectID != "mission-1" || item.ItemType != types.ActivityItemTypeSystemEvent {
		t.Fatalf("timeline mission item = %+v", item)
	}
	if item.Summary != "将临时任务状态从「待开始」变更为「进行中」" {
		t.Fatalf("timeline mission summary = %q", item.Summary)
	}
}

func TestCreateActivityCommentWithAbeeUserTypeUsesSystemActor(t *testing.T) {
	now := time.Date(2026, 8, 11, 10, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{sequence: 50}
	logic := newTestActivityLogic(store, "u1", now)

	item, err := logic.CreateComment(&types.CreateActivityCommentRequest{
		ObjectType:    "requirement",
		ObjectID:      "req-1",
		ContentFormat: types.ActivityContentFormatMarkdown,
		Content:       "Abee says hi",
		UserType:      "abee",
	})
	if err != nil {
		t.Fatalf("CreateComment abee error = %v", err)
	}
	author := store.inserted[0].Author
	if author.Type != activityActorSystem || author.ID != "abee" || author.Name != "Abee" {
		t.Fatalf("abee author = %+v", author)
	}
	if item.Author.Type != activityActorSystem || item.Author.ID != "abee" || item.Author.Name != "Abee" {
		t.Fatalf("response author = %+v", item.Author)
	}
}

func TestCreateActivityReplyWithAbeeUserTypeUsesSystemActor(t *testing.T) {
	now := time.Date(2026, 8, 11, 10, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{sequence: 50, comments: []activityCommentDocument{{
		ID: "comment-parent", ObjectType: "bug", ObjectID: "bug-1", ItemType: types.ActivityItemTypeComment,
		Author:  activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"},
		Content: activityContentDocument{Format: types.ActivityContentFormatMarkdown, Raw: "parent"}, OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: 1,
	}}}
	logic := newTestActivityLogic(store, "u1", now)

	reply, err := logic.CreateReply(types.ActivityItemTypeComment, "comment-parent", &types.CreateActivityReplyRequest{
		ContentFormat: types.ActivityContentFormatMarkdown,
		Content:       "Abee reply",
		UserType:      "abee",
	})
	if err != nil {
		t.Fatalf("CreateReply abee error = %v", err)
	}
	author := store.inserted[0].Author
	if author.Type != activityActorSystem || author.ID != "abee" || author.Name != "Abee" {
		t.Fatalf("abee reply author = %+v", author)
	}
	if reply.Author.Type != activityActorSystem || reply.Author.ID != "abee" || reply.Author.Name != "Abee" {
		t.Fatalf("response author = %+v", reply.Author)
	}
	if reply.ParentItemType != types.ActivityItemTypeComment || reply.ParentItemID != "comment-parent" {
		t.Fatalf("reply parent = %s/%s", reply.ParentItemType, reply.ParentItemID)
	}
}

func TestCreateActivityCommentAndReplyAllowAttachmentOnlyContent(t *testing.T) {
	now := time.Date(2026, 8, 11, 10, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{sequence: 10, comments: []activityCommentDocument{{
		ID: "comment-parent", ObjectType: "bug", ObjectID: "bug-1", ItemType: types.ActivityItemTypeComment,
		Author:  activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"},
		Content: activityContentDocument{Format: types.ActivityContentFormatMarkdown, Raw: "parent"}, OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: 1,
	}}}
	logic, mock, closeDB := newAttachmentBindingLogic(t)
	defer closeDB()
	logic.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logic.ctx = context.WithValue(logic.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic.store = store
	logic.now = func() time.Time { return now }

	expectAttachmentBindingSuccess(mock, "object-comment", 12)
	comment, err := logic.CreateComment(&types.CreateActivityCommentRequest{
		ObjectType: "bug", ObjectID: "bug-1", ContentFormat: types.ActivityContentFormatMarkdown, Content: "  ",
		Attachments: []types.ActivityAttachmentInput{{StorageObjectID: "object-comment", FileName: "comment.txt"}},
	})
	if err != nil {
		t.Fatalf("CreateComment attachment-only error = %v", err)
	}
	if comment.Content.Raw != "  " || len(comment.Attachments) != 1 {
		t.Fatalf("comment = %+v", comment)
	}

	expectAttachmentBindingSuccess(mock, "object-reply", 13)
	reply, err := logic.CreateReply(types.ActivityItemTypeComment, "comment-parent", &types.CreateActivityReplyRequest{
		ContentFormat: types.ActivityContentFormatMarkdown, Content: "\n",
		Attachments: []types.ActivityAttachmentInput{{StorageObjectID: "object-reply", FileName: "reply.txt"}},
	})
	if err != nil {
		t.Fatalf("CreateReply attachment-only error = %v", err)
	}
	if reply.Content.Raw != "\n" || len(reply.Attachments) != 1 {
		t.Fatalf("reply = %+v", reply)
	}

	expectAttachmentBindingSuccess(mock, "object-reply-patch", 14)
	patched, err := logic.PatchReply(reply.ID, &types.UpdateActivityReplyRequest{
		ContentFormat: types.ActivityContentFormatMarkdown,
		Attachments:   []types.ActivityAttachmentInput{{StorageObjectID: "object-reply-patch", FileName: "reply-2.txt"}},
	})
	if err != nil {
		t.Fatalf("PatchReply attachment-only error = %v", err)
	}
	if patched.Content.Raw != "" {
		t.Fatalf("patched reply content = %+v", patched.Content)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestActivityContentFormatIsRequiredForAllContentMutations(t *testing.T) {
	now := time.Date(2026, 8, 11, 10, 0, 0, 0, time.UTC)
	parent := activityCommentDocument{
		ID: "comment-1", ObjectType: "bug", ObjectID: "bug-1", ItemType: types.ActivityItemTypeComment,
		Author:  activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"},
		Content: activityContentDocument{Format: types.ActivityContentFormatMarkdown, Raw: "parent"}, OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: 1,
	}
	store := &fakeActivityStore{sequence: 1, comments: []activityCommentDocument{parent}}
	logic := newTestActivityLogic(store, "owner", now)

	topic, err := logic.CreateTopic(&types.CreateActivityTopicRequest{ObjectType: "bug", ObjectID: "bug-1", Title: "Decision", Content: "<p>topic</p>", ContentFormat: types.ActivityContentFormatHTML})
	if err != nil {
		t.Fatalf("CreateTopic HTML error = %v", err)
	}
	if topic.Content == nil || topic.Content.Format != types.ActivityContentFormatHTML || topic.Content.Raw != "<p>topic</p>" {
		t.Fatalf("topic content = %+v", topic.Content)
	}

	reply, err := logic.CreateReply(types.ActivityItemTypeComment, parent.ID, &types.CreateActivityReplyRequest{Content: "<p>reply</p>", ContentFormat: types.ActivityContentFormatHTML})
	if err != nil {
		t.Fatalf("CreateReply HTML error = %v", err)
	}
	if reply.Content.Format != types.ActivityContentFormatHTML || reply.Content.Raw != "<p>reply</p>" {
		t.Fatalf("reply content = %+v", reply.Content)
	}

	for _, attempt := range []struct {
		name string
		call func() error
	}{
		{"create topic", func() error {
			_, err := logic.CreateTopic(&types.CreateActivityTopicRequest{ObjectType: "bug", ObjectID: "bug-1", Title: "Decision", Content: "topic", ContentFormat: "plain"})
			return err
		}},
		{"create reply", func() error {
			_, err := logic.CreateReply(types.ActivityItemTypeComment, parent.ID, &types.CreateActivityReplyRequest{Content: "reply", ContentFormat: ""})
			return err
		}},
		{"patch comment", func() error {
			_, err := logic.PatchComment(parent.ID, &types.UpdateActivityCommentRequest{Content: "comment", ContentFormat: "plain"})
			return err
		}},
		{"patch topic", func() error {
			content := "topic"
			_, err := logic.PatchTopic(topic.ID, &types.UpdateActivityTopicRequest{Content: &content, ContentFormat: "plain"})
			return err
		}},
		{"patch reply", func() error {
			_, err := logic.PatchReply(reply.ID, &types.UpdateActivityReplyRequest{Content: "reply", ContentFormat: "plain"})
			return err
		}},
	} {
		t.Run(attempt.name, func(t *testing.T) {
			if err := attempt.call(); !errors.Is(err, ErrActivityInvalidRequest) {
				t.Fatalf("error = %v, want invalid request", err)
			}
		})
	}
}

func TestActivityPatchAndDeleteEnforceAuthorAndSoftDeleteIdempotently(t *testing.T) {
	now := time.Date(2026, 8, 11, 11, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{comments: []activityCommentDocument{{ID: "comment-1", ObjectType: "project", ObjectID: "project-1", ItemType: types.ActivityItemTypeComment, Author: activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"}, Content: activityContentDocument{Format: "markdown", Raw: "old"}, OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: 1}}}

	stranger := newTestActivityLogic(store, "stranger", now)
	if _, err := stranger.PatchComment("comment-1", &types.UpdateActivityCommentRequest{Content: "new", ContentFormat: "markdown"}); !errors.Is(err, ErrActivityForbidden) {
		t.Fatalf("stranger patch err = %v", err)
	}

	owner := newTestActivityLogic(store, "owner", now.Add(time.Minute))
	patched, err := owner.PatchComment("comment-1", &types.UpdateActivityCommentRequest{Content: "new", ContentFormat: "markdown"})
	if err != nil {
		t.Fatalf("owner patch error = %v", err)
	}
	if patched.Content == nil || patched.Content.Raw != "new" || patched.Permissions.CanEdit != true {
		t.Fatalf("patched item = %+v", patched)
	}
	if _, err := owner.DeleteComment("comment-1"); err != nil {
		t.Fatalf("first delete error = %v", err)
	}
	if _, err := owner.DeleteComment("comment-1"); err != nil {
		t.Fatalf("second delete should be idempotent, got %v", err)
	}

	listed, err := owner.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "project", ObjectID: "project-1", PageSize: 20, IncludeSystemEvents: "false"})
	if err != nil {
		t.Fatalf("list after delete error = %v", err)
	}
	if len(listed.Items) != 1 {
		t.Fatalf("timeline after delete = %+v", listed.Items)
	}
	deleted := listed.Items[0]
	if deleted.DeletedAt == nil {
		t.Fatalf("soft-deleted comment missing deletedAt: %+v", deleted)
	}
	if deleted.Content == nil || deleted.Content.Raw != "" {
		t.Fatalf("soft-deleted comment should clear content: %+v", deleted.Content)
	}
	if deleted.Permissions.CanEdit || deleted.Permissions.CanDelete || !deleted.Permissions.CanReply {
		t.Fatalf("soft-deleted comment permissions = %#v", deleted.Permissions)
	}
}

func TestActivityDeleteCommentPublishesAttachmentInvalidation(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{comments: []activityCommentDocument{{
		ID: "comment-1", ObjectType: "requirement", ObjectID: "requirement-1", ItemType: types.ActivityItemTypeComment,
		Author: activityEventActor{Type: activityActorUser, ID: "owner"}, CreatedAt: now, UpdatedAt: now,
	}}}
	dispatcher := &attachmentContextSyncFake{}
	logic := newTestActivityLogic(store, "owner", now.Add(time.Minute))
	logic.svcCtx = &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			ActivityAttachmentsModel: &activityDeleteAttachmentModel{rows: []*model.ActivityAttachment{{ID: "attachment-1"}}},
		},
		ContextSyncDispatcher: dispatcher,
	}

	if _, err := logic.DeleteComment("comment-1"); err != nil {
		t.Fatal(err)
	}
	if len(dispatcher.calls) != 1 || dispatcher.calls[0].objectType != "activity_attachment" || dispatcher.calls[0].objectID != "attachment-1" {
		t.Fatalf("dispatches = %#v", dispatcher.calls)
	}
}

func TestActivityDeleteDoesNotEnqueueTaskProgress(t *testing.T) {
	now := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		itemType string
		object   string
		parent   *activityCommentDocument
	}{
		{name: "task comment", itemType: types.ActivityItemTypeComment, object: string(types.ActivityObjectTypeTask)},
		{name: "requirement comment", itemType: types.ActivityItemTypeComment, object: string(types.ActivityObjectTypeRequirement)},
		{name: "Abee reply", itemType: types.ActivityItemTypeReply, object: string(types.ActivityObjectTypeTask), parent: &activityCommentDocument{
			ID: "abee-comment", ItemType: types.ActivityItemTypeComment, Origin: &types.ActivityOrigin{Type: "task_progress_comment"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, _, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			probe := &activityTaskProgressSQLProbe{Interface: logger.Default}
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{
				DisableAutomaticPing: true, Logger: probe,
			})
			if err != nil {
				t.Fatal(err)
			}
			progress := taskprogress.NewService(db, nil)
			progress.EnableTriggers()

			comment := activityCommentDocument{
				ID: "comment-1", ItemType: tc.itemType, ObjectType: tc.object, ObjectID: "object-1",
				Author: activityEventActor{Type: activityActorUser, ID: "owner"}, CreatedAt: now, UpdatedAt: now,
			}
			if tc.parent != nil {
				comment.ParentItemType = tc.parent.ItemType
				comment.ParentItemID = tc.parent.ID
			}
			store := &fakeActivityStore{comments: []activityCommentDocument{comment}}
			if tc.parent != nil {
				store.comments = append(store.comments, *tc.parent)
			}
			logic := newTestActivityLogic(store, "owner", now)
			logic.Logger = logx.WithContext(logic.ctx)
			logic.svcCtx = &svc.ServiceContext{TaskProgress: progress}
			var deleteErr error
			// DeleteReply/DeleteComment 自 REQ-3732 起还会返回被删条目的宿主引用，
			// 供 webhook 事件补 links；这里只关心错误。
			if tc.itemType == types.ActivityItemTypeReply {
				_, deleteErr = logic.DeleteReply(comment.ID)
			} else {
				_, deleteErr = logic.DeleteComment(comment.ID)
			}
			if deleteErr != nil {
				t.Fatal(deleteErr)
			}
			if store.comments[0].DeletedAt == nil {
				t.Fatal("comment was not soft-deleted")
			}
			if probe.calls != 0 {
				t.Fatalf("TaskProgress database was queried %d times after deletion", probe.calls)
			}
		})
	}
}

func TestCreateReplyOnSoftDeletedCommentSucceeds(t *testing.T) {
	now := time.Date(2026, 8, 19, 12, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{sequence: 1, comments: []activityCommentDocument{{
		ID: "comment-1", ObjectType: "bug", ObjectID: "bug-1", ItemType: types.ActivityItemTypeComment,
		Author:     activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"},
		Content:    activityContentDocument{Format: "markdown", Raw: "gone"},
		OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: 1,
	}}}
	owner := newTestActivityLogic(store, "owner", now)
	if _, err := owner.DeleteComment("comment-1"); err != nil {
		t.Fatalf("delete comment: %v", err)
	}

	replier := newTestActivityLogic(store, "replier", now.Add(time.Minute))
	reply, err := replier.CreateReply(types.ActivityItemTypeComment, "comment-1", &types.CreateActivityReplyRequest{Content: "111", ContentFormat: "markdown"})
	if err != nil {
		t.Fatalf("reply to soft-deleted comment: %v", err)
	}
	if reply.ParentItemType != types.ActivityItemTypeComment || reply.ParentItemID != "comment-1" {
		t.Fatalf("reply parent = %s/%s", reply.ParentItemType, reply.ParentItemID)
	}

	listed, err := replier.ListReplies(types.ActivityItemTypeComment, "comment-1", &types.ActivityRepliesQuery{PageSize: 20})
	if err != nil {
		t.Fatalf("list replies under soft-deleted comment: %v", err)
	}
	if len(listed.Replies) != 1 || listed.Replies[0].ID != reply.ID {
		t.Fatalf("replies = %#v", listed.Replies)
	}
}

func TestPatchCommentNotifiesMentionsLikeCreate(t *testing.T) {
	now := time.Date(2026, 8, 19, 11, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{comments: []activityCommentDocument{{
		ID: "comment-1", ObjectType: "bug", ObjectID: "bug-1", ItemType: types.ActivityItemTypeComment,
		Author:     activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"},
		Content:    activityContentDocument{Format: "markdown", Raw: "old"},
		OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: 1,
	}}}
	var notified []string
	logic := newTestActivityLogic(store, "owner", now.Add(time.Minute))
	logic.mentionNotify = func(doc activityCommentDocument, item types.ActivityTimelineItem) {
		if item.ID != "comment-1" || item.ObjectType != "bug" || item.ObjectID != "bug-1" {
			t.Fatalf("mention item = %+v", item)
		}
		for _, mention := range doc.Mentions {
			notified = append(notified, mention.UserID)
		}
	}

	patched, err := logic.PatchComment("comment-1", &types.UpdateActivityCommentRequest{
		Content: "123456 @Steve", ContentFormat: "markdown", MentionedUserIDs: []string{"user-2", "owner"},
	})
	if err != nil {
		t.Fatalf("PatchComment error = %v", err)
	}
	if patched.Content == nil || patched.Content.Raw != "123456 @Steve" {
		t.Fatalf("patched content = %+v", patched.Content)
	}
	if got := strings.Join(notified, ","); got != "user-2,owner" {
		t.Fatalf("notified = %q, want user-2,owner", got)
	}
}

func TestPatchCommentWithoutMentionsSkipsLarkPush(t *testing.T) {
	now := time.Date(2026, 8, 19, 11, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{comments: []activityCommentDocument{{
		ID: "comment-1", ObjectType: "bug", ObjectID: "bug-1", ItemType: types.ActivityItemTypeComment,
		Author:     activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"},
		Content:    activityContentDocument{Format: "markdown", Raw: "old"},
		OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: 1,
	}}}
	called := false
	logic := newTestActivityLogic(store, "owner", now.Add(time.Minute))
	logic.mentionNotify = func(activityCommentDocument, types.ActivityTimelineItem) { called = true }

	if _, err := logic.PatchComment("comment-1", &types.UpdateActivityCommentRequest{Content: "plain edit", ContentFormat: "markdown"}); err != nil {
		t.Fatalf("PatchComment error = %v", err)
	}
	if called {
		t.Fatal("expected no mention push when mentionedUserIds is empty")
	}
}

func TestCreateReplyToReplyStaysOnThreadAndKeepsReplyTarget(t *testing.T) {
	now := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	topic := activityCommentDocument{
		ID: "topic-1", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeTopic,
		Author: activityEventActor{Type: activityActorUser, ID: "user-a", Name: "A"}, Title: "讨论",
		Content: activityContentDocument{Format: "markdown", Raw: "topic"}, OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: 1,
	}
	firstReply := activityCommentDocument{
		ID: "reply-b", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeReply,
		ParentItemType: types.ActivityItemTypeTopic, ParentItemID: "topic-1",
		Author:  activityEventActor{Type: activityActorUser, ID: "user-b", Name: "B"},
		Content: activityContentDocument{Format: "markdown", Raw: "first"}, OccurredAt: now.Add(time.Minute), CreatedAt: now.Add(time.Minute), UpdatedAt: now.Add(time.Minute), Sequence: 2,
	}
	store := &fakeActivityStore{sequence: 2, comments: []activityCommentDocument{topic, firstReply}}
	logic := newTestActivityLogic(store, "user-c", now.Add(2*time.Minute))

	created, err := logic.CreateReply(types.ActivityItemTypeReply, "reply-b", &types.CreateActivityReplyRequest{Content: "second", ContentFormat: "markdown"})
	if err != nil {
		t.Fatalf("create nested reply: %v", err)
	}
	if created.ParentItemType != types.ActivityItemTypeTopic || created.ParentItemID != "topic-1" {
		t.Fatalf("thread parent = %s/%s", created.ParentItemType, created.ParentItemID)
	}
	if created.ReplyTo == nil || created.ReplyTo.ID != "reply-b" || created.ReplyTo.Author.Name != "B" {
		t.Fatalf("replyTo = %#v", created.ReplyTo)
	}
	if !created.Permissions.CanReply || !created.Permissions.CanEdit || !created.Permissions.CanDelete {
		t.Fatalf("topic reply author should still be able to follow up: %#v", created.Permissions)
	}

	authorB := newTestActivityLogic(store, "user-b", now.Add(3*time.Minute))
	if _, err := authorB.DeleteReply("reply-b"); err != nil {
		t.Fatalf("soft delete reply: %v", err)
	}
	listed, err := logic.ListReplies(types.ActivityItemTypeTopic, "topic-1", &types.ActivityRepliesQuery{PageSize: 20})
	if err != nil {
		t.Fatalf("list replies: %v", err)
	}
	var deleted *types.ActivityReply
	for i := range listed.Replies {
		if listed.Replies[i].ID == "reply-b" {
			deleted = &listed.Replies[i]
		}
	}
	if deleted == nil || deleted.DeletedAt == nil {
		t.Fatalf("soft-deleted reply missing from list: %#v", listed.Replies)
	}
	if deleted.Content.Raw != "" || deleted.Permissions.CanEdit || deleted.Permissions.CanDelete || !deleted.Permissions.CanReply {
		t.Fatalf("deleted reply payload = %#v", deleted)
	}

	selfReply, err := authorB.CreateReply(types.ActivityItemTypeReply, "reply-b", &types.CreateActivityReplyRequest{Content: "self", ContentFormat: "markdown"})
	if err != nil {
		t.Fatalf("topic author self reply err = %v", err)
	}
	if selfReply.ReplyTo == nil || selfReply.ReplyTo.ID != "reply-b" {
		t.Fatalf("topic self reply target = %#v", selfReply.ReplyTo)
	}
	if !selfReply.Permissions.CanReply {
		t.Fatalf("topic self reply canReply = %#v", selfReply.Permissions)
	}
}

func TestCannotReplyToOwnActivityItems(t *testing.T) {
	now := time.Date(2026, 8, 14, 13, 0, 0, 0, time.UTC)
	store := &fakeActivityStore{
		sequence: 3,
		comments: []activityCommentDocument{
			{
				ID: "comment-own", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeComment,
				Author:  activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"},
				Content: activityContentDocument{Format: "markdown", Raw: "mine"}, OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: 1,
			},
			{
				ID: "topic-own", ObjectType: "requirement", ObjectID: "req-1", ItemType: types.ActivityItemTypeTopic,
				Author: activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"}, Title: "mine",
				Content: activityContentDocument{Format: "markdown", Raw: "topic"}, OccurredAt: now.Add(time.Minute), CreatedAt: now.Add(time.Minute), UpdatedAt: now.Add(time.Minute), Sequence: 2,
			},
		},
		events: []activityEventDocument{
			{EventID: "event-own", ObjectType: "requirement", ObjectID: "req-1", EventType: "requirement_status_changed", Actor: activityEventActor{Type: activityActorUser, ID: "owner", Name: "Owner"}, Summary: "status", OccurredAt: now.Add(2 * time.Minute), CreatedAt: now.Add(2 * time.Minute), Sequence: 3},
			{EventID: "event-system", ObjectType: "requirement", ObjectID: "req-1", EventType: "requirement_created", Actor: activityEventActor{Type: activityActorSystem, Name: "Codrive 系统", SystemKey: "codrive_system"}, Summary: "created", OccurredAt: now.Add(3 * time.Minute), CreatedAt: now.Add(3 * time.Minute), Sequence: 4},
		},
	}
	owner := newTestActivityLogic(store, "owner", now.Add(4*time.Minute))
	other := newTestActivityLogic(store, "other", now.Add(5*time.Minute))

	ownCommentReply, err := owner.CreateReply(types.ActivityItemTypeComment, "comment-own", &types.CreateActivityReplyRequest{Content: "on my comment", ContentFormat: "markdown"})
	if err != nil {
		t.Fatalf("own comment reply err = %v", err)
	}
	selfFollowUp, err := owner.CreateReply(types.ActivityItemTypeReply, ownCommentReply.ID, &types.CreateActivityReplyRequest{Content: "self", ContentFormat: "markdown"})
	if err != nil {
		t.Fatalf("comment-thread self reply err = %v", err)
	}
	if !selfFollowUp.Permissions.CanReply {
		t.Fatalf("comment-thread self reply canReply = %#v", selfFollowUp.Permissions)
	}
	if _, err := owner.CreateReply(types.ActivityItemTypeTopic, "topic-own", &types.CreateActivityReplyRequest{Content: "on my topic", ContentFormat: "markdown"}); err != nil {
		t.Fatalf("own topic reply err = %v", err)
	}
	if _, err := owner.CreateReply(types.ActivityItemTypeSystemEvent, "event-own", &types.CreateActivityReplyRequest{Content: "self", ContentFormat: "markdown"}); !errors.Is(err, ErrActivityForbidden) {
		t.Fatalf("own system event reply err = %v", err)
	}
	if _, err := owner.CreateReply(types.ActivityItemTypeSystemEvent, "event-system", &types.CreateActivityReplyRequest{Content: "ok", ContentFormat: "markdown"}); err != nil {
		t.Fatalf("system actor event reply err = %v", err)
	}
	created, err := other.CreateReply(types.ActivityItemTypeComment, "comment-own", &types.CreateActivityReplyRequest{Content: "ok", ContentFormat: "markdown"})
	if err != nil {
		t.Fatalf("other reply err = %v", err)
	}
	if !created.Permissions.CanReply {
		t.Fatalf("new reply author canReply = %#v", created.Permissions)
	}

	listed, err := owner.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "requirement", ObjectID: "req-1", PageSize: 20})
	if err != nil {
		t.Fatalf("list timeline: %v", err)
	}
	perms := map[string]types.ActivityItemPermissions{}
	for _, item := range listed.Items {
		perms[item.ID] = item.Permissions
	}
	if perms["event-own"].CanReply {
		t.Fatalf("own system event must hide reply: %#v", perms["event-own"])
	}
	if !perms["comment-own"].CanReply || !perms["topic-own"].CanReply {
		t.Fatalf("first-level comment/topic stay replyable to the author: %#v", perms)
	}
	if !perms["event-system"].CanReply {
		t.Fatalf("system-actor event should stay replyable: %#v", perms["event-system"])
	}

	replies, err := owner.ListReplies(types.ActivityItemTypeComment, "comment-own", &types.ActivityRepliesQuery{PageSize: 20})
	if err != nil {
		t.Fatalf("list replies: %v", err)
	}
	var othersReply *types.ActivityReply
	for i := range replies.Replies {
		if replies.Replies[i].ID == created.ID {
			othersReply = &replies.Replies[i]
		}
	}
	if othersReply == nil || !othersReply.Permissions.CanReply {
		t.Fatalf("owner should be able to reply to someone else's follow-up: %#v", replies.Replies)
	}
}
func TestCreateActivityCommentDoesNotRequireObjectAccess(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 8, 20, 10, 0, 0, 0, time.UTC)
	requirements := newFakeRequirementsModel()
	requirements.seed(&model.Requirements{Id: "req-1"})
	store := &fakeActivityStore{}
	logic := &ActivityLogic{
		ctx: ctxWithUserAndPermission("stranger", map[string]interface{}{
			"authorized_business_ids": []string{"biz-other"},
		}),
		svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements}},
		store:  store,
		now:    func() time.Time { return now },
	}

	item, err := logic.CreateComment(&types.CreateActivityCommentRequest{
		ObjectType:    string(types.ActivityObjectTypeRequirement),
		ObjectID:      "req-1",
		Content:       "visible to all logged-in users",
		ContentFormat: types.ActivityContentFormatMarkdown,
	})
	if err != nil {
		t.Fatalf("CreateComment() error = %v", err)
	}
	if item.ObjectID != "req-1" || len(store.inserted) != 1 {
		t.Fatalf("created item = %#v, inserted = %#v", item, store.inserted)
	}
}

func TestBuildUpdateProjectInputFromRecordPreservesExistingFields(t *testing.T) {
	t.Parallel()

	current := repo.ProjectRecord{
		ID: "project-1", Name: "Demo Project", Description: "Keep me", BusinessID: "biz-1",
		LeadBusinessID: "biz-2", Priority: "P1", Status: "active", HealthStatus: "normal",
		ProjectCode: "PRJ-001", Background: "background", ProjectType: "product",
	}
	input := buildUpdateProjectInputFromRecord(current, "owner")
	newHealth := "risk"
	input.HealthStatus = &newHealth

	if input.Name != current.Name || input.Description != current.Description {
		t.Fatalf("core fields cleared: %#v", input)
	}
	if input.BusinessID != current.BusinessID || input.LeadBusinessID != current.LeadBusinessID {
		t.Fatalf("business fields cleared: %#v", input)
	}
	if input.ProjectCode != current.ProjectCode || input.Background != current.Background {
		t.Fatalf("extended fields cleared: %#v", input)
	}
	if input.HealthStatus == nil || *input.HealthStatus != "risk" {
		t.Fatalf("health status override = %#v", input.HealthStatus)
	}
}

func TestProjectMilestoneIsStoredInExtraPayload(t *testing.T) {
	row := repo.ProjectRecord{Extra: []byte(`{"milestone":"完成联调"}`)}
	if got := resolveProjectMilestoneFromRecord(row); got != "完成联调" {
		t.Fatalf("resolveProjectMilestoneFromRecord() = %q", got)
	}
	payload := buildProjectExtraPayloadWithMilestone([]string{"owner-1"}, "wiki-1", "完成灰度发布")
	if got, ok := payload["milestone"].(string); !ok || got != "完成灰度发布" {
		t.Fatalf("milestone payload = %#v", payload)
	}
	if _, exists := buildProjectExtraPayloadWithMilestone(nil, "", "  ")["milestone"]; exists {
		t.Fatal("empty milestone should remove the extra payload key")
	}
}

type syntheticProjectCreatedRepo struct {
	repo.ProjectRepository
	project repo.ProjectRecord
}

func (r *syntheticProjectCreatedRepo) Get(context.Context, string) (repo.ProjectRecord, error) {
	return r.project, nil
}

type syntheticProjectCreatedUsersModel struct {
	model.UsersModel
	user *model.Users
}

func (m *syntheticProjectCreatedUsersModel) FindOne(context.Context, string) (*model.Users, error) {
	if m.user == nil {
		return nil, errors.New("user not found")
	}
	return m.user, nil
}

func TestActivityTimelineSynthesizesProjectCreatedForLegacyProjects(t *testing.T) {
	createdAt := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	newerAt := createdAt.Add(2 * time.Hour)
	store := &fakeActivityStore{
		events: []activityEventDocument{{
			EventID: "event-status", ObjectType: "project", ObjectID: "project-legacy",
			EventType: "project_status_changed", ActionType: "status_flow",
			Actor:   activityEventActor{Type: activityActorUser, ID: "u2", Name: "Bob"},
			Summary: "更新了状态", OccurredAt: newerAt, CreatedAt: newerAt, Sequence: 2,
		}},
	}
	logic := newTestActivityLogic(store, "viewer-1", newerAt)
	logic.svcCtx = &svc.ServiceContext{
		ProjectRepo: &syntheticProjectCreatedRepo{project: repo.ProjectRecord{
			ID: "project-legacy", CreatedAt: createdAt, CreatedBy: "creator-1",
		}},
		ModelStores: svc.ModelStores{UsersModel: &syntheticProjectCreatedUsersModel{
			user: &model.Users{Id: "creator-1", Username: "Alice"},
		}},
	}

	got, err := logic.ListTimeline(&types.ActivityTimelineQuery{
		ObjectType: "project", ObjectID: "project-legacy", PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListTimeline error = %v", err)
	}
	if len(got.Items) != 2 {
		t.Fatalf("items = %#v", got.Items)
	}
	if got.Items[0].ID != "event-status" {
		t.Fatalf("newest item should stay first, got %#v", got.Items[0])
	}
	created := got.Items[1]
	if created.ID != syntheticProjectCreatedEventID("project-legacy") {
		t.Fatalf("synthetic id = %q", created.ID)
	}
	if created.EventType != "project_created" || created.Source != "synthetic" {
		t.Fatalf("synthetic event = %#v", created)
	}
	if created.OccurredAt != createdAt.UnixMilli() {
		t.Fatalf("occurredAt = %d, want %d", created.OccurredAt, createdAt.UnixMilli())
	}
	if created.Actor == nil || created.Actor.ID != "creator-1" || created.Actor.Name != "Alice" {
		t.Fatalf("actor = %#v", created.Actor)
	}
	if !strings.Contains(created.Summary, "创建了该项目") {
		t.Fatalf("summary = %q", created.Summary)
	}
	if created.Permissions.CanReply || created.Permissions.CanEdit || created.Permissions.CanDelete {
		t.Fatalf("synthetic event must be read-only: %#v", created.Permissions)
	}
}

func TestActivityTimelineDoesNotSynthesizeProjectCreatedWhenPersisted(t *testing.T) {
	createdAt := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	store := &fakeActivityStore{
		events: []activityEventDocument{{
			EventID: "real-created", ObjectType: "project", ObjectID: "project-1",
			EventType: "project_created", ActionType: "create",
			Actor:   activityEventActor{Type: activityActorUser, ID: "creator-1", Name: "Alice"},
			Summary: "创建了该项目", Source: "web",
			OccurredAt: createdAt, CreatedAt: createdAt, Sequence: 1,
		}},
	}
	logic := newTestActivityLogic(store, "viewer-1", createdAt)
	logic.svcCtx = &svc.ServiceContext{
		ProjectRepo: &syntheticProjectCreatedRepo{project: repo.ProjectRecord{
			ID: "project-1", CreatedAt: createdAt, CreatedBy: "creator-1",
		}},
	}

	got, err := logic.ListTimeline(&types.ActivityTimelineQuery{
		ObjectType: "project", ObjectID: "project-1", PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListTimeline error = %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].ID != "real-created" || got.Items[0].Source != "web" {
		t.Fatalf("items = %#v", got.Items)
	}
}

func TestActivityTimelineSkipsSyntheticProjectCreatedWhenSystemEventsDisabled(t *testing.T) {
	createdAt := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	store := &fakeActivityStore{}
	logic := newTestActivityLogic(store, "viewer-1", createdAt)
	logic.svcCtx = &svc.ServiceContext{
		ProjectRepo: &syntheticProjectCreatedRepo{project: repo.ProjectRecord{
			ID: "project-legacy", CreatedAt: createdAt, CreatedBy: "creator-1",
		}},
	}

	got, err := logic.ListTimeline(&types.ActivityTimelineQuery{
		ObjectType: "project", ObjectID: "project-legacy", PageSize: 20, IncludeSystemEvents: "false",
	})
	if err != nil {
		t.Fatalf("ListTimeline error = %v", err)
	}
	if len(got.Items) != 0 {
		t.Fatalf("expected empty timeline, got %#v", got.Items)
	}
}

func TestActivityTimelineSyntheticProjectCreatedRespectsPagination(t *testing.T) {
	createdAt := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	store := &fakeActivityStore{
		events: []activityEventDocument{
			{
				EventID: "event-new", ObjectType: "project", ObjectID: "project-legacy",
				EventType: "project_status_changed", ActionType: "status_flow",
				Actor:   activityEventActor{Type: activityActorUser, ID: "u2", Name: "Bob"},
				Summary: "更新了状态", OccurredAt: createdAt.Add(3 * time.Hour), CreatedAt: createdAt.Add(3 * time.Hour), Sequence: 3,
			},
			{
				EventID: "event-mid", ObjectType: "project", ObjectID: "project-legacy",
				EventType: "project_level_changed", ActionType: "update",
				Actor:   activityEventActor{Type: activityActorUser, ID: "u2", Name: "Bob"},
				Summary: "更新了等级", OccurredAt: createdAt.Add(2 * time.Hour), CreatedAt: createdAt.Add(2 * time.Hour), Sequence: 2,
			},
		},
	}
	logic := newTestActivityLogic(store, "viewer-1", createdAt.Add(3*time.Hour))
	logic.svcCtx = &svc.ServiceContext{
		ProjectRepo: &syntheticProjectCreatedRepo{project: repo.ProjectRecord{
			ID: "project-legacy", CreatedAt: createdAt, CreatedBy: "creator-1",
		}},
	}

	first, err := logic.ListTimeline(&types.ActivityTimelineQuery{
		ObjectType: "project", ObjectID: "project-legacy", PageSize: 2,
	})
	if err != nil {
		t.Fatalf("first page error = %v", err)
	}
	if len(first.Items) != 2 || first.Items[0].ID != "event-new" || first.Items[1].ID != "event-mid" {
		t.Fatalf("first page = %#v", first.Items)
	}
	if !first.HasMore || first.NextCursor == "" {
		t.Fatalf("expected hasMore on first page: %+v", first)
	}

	second, err := logic.ListTimeline(&types.ActivityTimelineQuery{
		ObjectType: "project", ObjectID: "project-legacy", PageSize: 2, Cursor: first.NextCursor,
	})
	if err != nil {
		t.Fatalf("second page error = %v", err)
	}
	if len(second.Items) != 1 || second.Items[0].ID != syntheticProjectCreatedEventID("project-legacy") {
		t.Fatalf("second page should surface synthetic create at history end: %#v", second.Items)
	}
	if second.HasMore {
		t.Fatalf("second page should be last: %+v", second)
	}
}
