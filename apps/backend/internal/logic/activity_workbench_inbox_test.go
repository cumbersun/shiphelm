package logic

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const assignedInboxTasksSQL = `SELECT id::text FROM "work_items" WHERE assignee_user_id = $1 AND deleted_at IS NULL`

const assignedInboxBugsSQL = `SELECT id::text FROM "bugs" WHERE bugs.deleted_at IS NULL AND EXISTS (
    SELECT 1 FROM bug_work_items bw
    JOIN work_items wi ON wi.id = bw.work_item_id
    WHERE bw.bug_id = bugs.id AND wi.assignee_user_id = $1 AND wi.deleted_at IS NULL
)`

func inboxTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	return db, mock
}

func assertInboxBSON(t *testing.T, got bson.Raw, want bson.M) {
	t.Helper()
	var actual, expected bson.M
	if err := bson.Unmarshal(got, &actual); err != nil {
		t.Fatal(err)
	}
	raw, err := bson.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := bson.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("Mongo contract mismatch\ngot: %#v\nwant: %#v", actual, expected)
	}
}

// Exercise real GORM/Mongo serialization with mocked transports; no database or
// Lark service is contacted. The full filter prevents unrelated chats, old or
// deleted comments, and another assignee's task from entering the new branch.
func TestActivityAbeeInboxQueryAndReadContract(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, operation := range []string{"list", "read"} {
		for _, assigned := range []bool{true, false} {
			name := operation + "/current-assignee"
			if !assigned {
				name = operation + "/reassigned-or-unassigned"
			}
			mt.Run(name, func(mt *mtest.T) {
				db, mock := inboxTestDB(mt.T)
				rows := sqlmock.NewRows([]string{"id"})
				if assigned {
					rows.AddRow("task-owned")
				}
				mock.ExpectQuery(regexp.QuoteMeta(assignedInboxTasksSQL)).WithArgs("user-1").WillReturnRows(rows)
				mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WithArgs("user-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
				now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
				l := NewActivityLogic(context.Background(), &svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB})
				l.now = func() time.Time { return now }
				l.mentionNotify = func(activityCommentDocument, types.ActivityTimelineItem) { mt.Fatal("inbox must not notify Lark") }
				filter := bson.M{
					"object_type":      bson.M{"$in": bson.A{"requirement", "task", "project", "bug", "mission"}},
					"item_type":        bson.M{"$in": bson.A{"comment", "topic", "reply"}},
					"occurred_at":      bson.M{"$gte": now.Add(-7 * 24 * time.Hour)},
					"deleted_at":       bson.M{"$exists": false},
					"publish_ready":    bson.M{"$ne": false},
					"mentions.user_id": "user-1",
				}
				if assigned {
					delete(filter, "mentions.user_id")
					filter["$or"] = bson.A{
						bson.M{"mentions.user_id": "user-1"},
						bson.M{
							"object_type": "task", "object_id": bson.M{"$in": []string{"task-owned"}},
							"item_type": "comment", "author.type": "system", "author.id": "abee",
							"origin.type": bson.M{"$in": bson.A{"task_progress_comment", "task_progress_daily"}},
						},
					}
				}
				if operation == "list" {
					doc := bson.D{
						{Key: "id", Value: "abee-1"}, {Key: "object_type", Value: "task"}, {Key: "object_id", Value: "task-owned"},
						{Key: "author", Value: bson.M{"id": "abee", "name": "Abee", "type": "system"}},
						{Key: "content", Value: bson.M{"raw": "任务推进建议"}}, {Key: "occurred_at", Value: now},
						{Key: "origin", Value: bson.M{"type": "task_progress_comment", "ref_id": "result-1"}},
						{Key: "task_progress", Value: bson.M{"result_id": "result-1", "urgency": "RED", "action_text": "处理依赖", "reason_text": "等待接口", "next_handler_user_id": "handler-1"}},
						{Key: "workbench_read_by", Value: bson.A{"user-1"}},
					}
					if !assigned {
						// Explicit mentions remain eligible after reassignment.
						doc = append(doc, bson.E{Key: "mentions", Value: bson.A{bson.M{"user_id": "user-1"}}})
					}
					mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch, doc))
					items, err := l.ListMentionInbox("user-1", now.Add(-7*24*time.Hour))
					if err != nil || len(items) != 1 || items[0].ObjectID != "task-owned" || items[0].AuthorName != "Abee" || !items[0].Read {
						mt.Fatalf("projection: %#v, err=%v", items, err)
					}
					if items[0].TaskProgress == nil || items[0].TaskProgress.ReasonText != "等待接口" || items[0].Origin == nil || items[0].Origin.RefID != "result-1" {
						mt.Fatalf("structured Mongo fields lost in inbox projection: %#v", items[0])
					}
					event := mt.GetStartedEvent()
					assertInboxBSON(mt.T, event.Command.Lookup("filter").Document(), filter)
					assertInboxPublishReadyAndOwnershipSemantics(mt.T, event.Command.Lookup("filter").Document(), now, "task", "task-owned", "task_progress_comment", assigned)
				} else {
					matches := 0
					if assigned {
						matches = 1
					}
					mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: matches}, bson.E{Key: "nModified", Value: matches}))
					matched, err := l.MarkMentionInboxRead("user-1", "abee-1")
					if err != nil || matched != assigned {
						mt.Fatalf("read: matched=%v, err=%v", matched, err)
					}
					filter["id"] = "abee-1"
					update := mt.GetStartedEvent().Command.Lookup("updates").Array().Index(0).Value().Document()
					assertInboxBSON(mt.T, update.Lookup("q").Document(), filter)
					assertInboxPublishReadyAndOwnershipSemantics(mt.T, update.Lookup("q").Document(), now, "task", "task-owned", "task_progress_comment", assigned)
					assertInboxBSON(mt.T, update.Lookup("u").Document(), bson.M{"$addToSet": bson.M{"workbench_read_by": "user-1"}})
				}
				if err := mock.ExpectationsWereMet(); err != nil {
					mt.Fatal(err)
				}
			})
		}
	}
}

func TestActivityAbeeInboxOwnershipFailureStopsQueryAndRead(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, operation := range []string{"list", "read"} {
		mt.Run(operation, func(mt *mtest.T) {
			db, mock := inboxTestDB(mt.T)
			failure := errors.New("ownership lookup unavailable")
			mock.ExpectQuery(regexp.QuoteMeta(assignedInboxTasksSQL)).WithArgs("user-1").WillReturnError(failure)
			l := NewActivityLogic(context.Background(), &svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB})
			var err error
			if operation == "list" {
				_, err = l.ListMentionInbox("user-1", time.Now().Add(-7*24*time.Hour))
			} else {
				_, err = l.MarkMentionInboxRead("user-1", "abee-1")
			}
			if !errors.Is(err, failure) {
				mt.Fatalf("expected ownership failure, got %v", err)
			}
			if mt.GetStartedEvent() != nil {
				mt.Fatal("Mongo must not be queried after ownership failure")
			}
		})
	}
}

func TestActivityAbeeInboxExcludesConfiguredSpaces(t *testing.T) {
	db, mock := inboxTestDB(t)
	mock.ExpectQuery(`SELECT id::text FROM "work_items" WHERE .*assignee_user_id = \$1 AND deleted_at IS NULL.*NOT EXISTS.*`).
		WithArgs("user-1", "space-hidden").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("task-visible"))
	l := NewActivityLogic(context.Background(), &svc.ServiceContext{
		DefaultDB: db,
		Config:    config.Config{Workbench: config.WorkbenchConf{ExcludedSpaceIDs: []string{"space-hidden"}}},
	})
	ids, err := l.workbenchInboxAssignedTaskIDs("user-1")
	if err != nil || !reflect.DeepEqual(ids, []string{"task-visible"}) {
		t.Fatalf("assigned tasks: %v, error=%v", ids, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestActivityAbeeInboxMongoFailureIsReturned(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, operation := range []string{"list", "read"} {
		mt.Run(operation, func(mt *mtest.T) {
			db, mock := inboxTestDB(mt.T)
			mock.ExpectQuery(regexp.QuoteMeta(assignedInboxTasksSQL)).WithArgs("user-1").
				WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("task-owned"))
			mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WithArgs("user-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 2, Message: "inbox unavailable"}))
			l := NewActivityLogic(context.Background(), &svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB})
			var err error
			if operation == "list" {
				_, err = l.ListMentionInbox("user-1", time.Now().Add(-7*24*time.Hour))
			} else {
				var matched bool
				matched, err = l.MarkMentionInboxRead("user-1", "abee-1")
				if matched {
					mt.Fatal("failed read update reported success")
				}
			}
			if err == nil {
				mt.Fatal("Mongo error was swallowed")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

func TestActivityBugAbeeInboxQueryAndReadContract(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, operation := range []string{"list", "read"} {
		for _, assigned := range []bool{true, false} {
			name := operation + "/current-assignee"
			if !assigned {
				name = operation + "/reassigned-or-unassigned"
			}
			mt.Run(name, func(mt *mtest.T) {
				db, mock := inboxTestDB(mt.T)
				rows := sqlmock.NewRows([]string{"id"})
				if assigned {
					rows.AddRow("bug-owned")
				}
				mock.ExpectQuery(regexp.QuoteMeta(assignedInboxTasksSQL)).WithArgs("user-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
				mock.ExpectQuery(regexp.QuoteMeta(assignedInboxBugsSQL)).WithArgs("user-1").WillReturnRows(rows)
				now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
				l := NewActivityLogic(context.Background(), &svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB})
				l.now = func() time.Time { return now }
				l.mentionNotify = func(activityCommentDocument, types.ActivityTimelineItem) { mt.Fatal("inbox must not notify Lark") }
				filter := bson.M{
					"object_type":      bson.M{"$in": bson.A{"requirement", "task", "project", "bug", "mission"}},
					"item_type":        bson.M{"$in": bson.A{"comment", "topic", "reply"}},
					"occurred_at":      bson.M{"$gte": now.Add(-7 * 24 * time.Hour)},
					"deleted_at":       bson.M{"$exists": false},
					"publish_ready":    bson.M{"$ne": false},
					"mentions.user_id": "user-1",
				}
				if assigned {
					delete(filter, "mentions.user_id")
					filter["$or"] = bson.A{
						bson.M{"mentions.user_id": "user-1"},
						bson.M{
							"object_type": "bug", "object_id": bson.M{"$in": []string{"bug-owned"}},
							"item_type": "comment", "author.type": "system", "author.id": "abee",
							"origin.type": "bug_progress",
						},
					}
				}
				if operation == "list" {
					doc := bson.D{
						{Key: "id", Value: "abee-1"}, {Key: "object_type", Value: "bug"}, {Key: "object_id", Value: "bug-owned"},
						{Key: "author", Value: bson.M{"id": "abee", "name": "Abee", "type": "system"}},
						{Key: "content", Value: bson.M{"raw": "Bug 推进建议"}}, {Key: "occurred_at", Value: now},
						{Key: "origin", Value: bson.M{"type": "bug_progress", "ref_id": "result-1"}},
						{Key: "bug_progress", Value: bson.M{"result_id": "result-1", "urgency": "RED", "action_text": "修复缺陷", "reason_text": "已超过修复时限", "next_handler_user_ids": bson.A{"handler-1"}}},
						{Key: "workbench_read_by", Value: bson.A{"user-1"}},
					}
					if !assigned {
						// Explicit mentions remain eligible after reassignment.
						doc = append(doc, bson.E{Key: "mentions", Value: bson.A{bson.M{"user_id": "user-1"}}})
					}
					mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch, doc))
					items, err := l.ListMentionInbox("user-1", now.Add(-7*24*time.Hour))
					if err != nil || len(items) != 1 || items[0].ObjectID != "bug-owned" || items[0].AuthorName != "Abee" || !items[0].Read {
						mt.Fatalf("projection: %#v, err=%v", items, err)
					}
					if items[0].BugProgress == nil || items[0].BugProgress.ReasonText != "已超过修复时限" || items[0].Origin == nil || items[0].Origin.RefID != "result-1" {
						mt.Fatalf("structured Mongo fields lost in inbox projection: %#v", items[0])
					}
					event := mt.GetStartedEvent()
					assertInboxBSON(mt.T, event.Command.Lookup("filter").Document(), filter)
					assertInboxPublishReadyAndOwnershipSemantics(mt.T, event.Command.Lookup("filter").Document(), now, "bug", "bug-owned", "bug_progress", assigned)
				} else {
					matches := 0
					if assigned {
						matches = 1
					}
					mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: matches}, bson.E{Key: "nModified", Value: matches}))
					matched, err := l.MarkMentionInboxRead("user-1", "abee-1")
					if err != nil || matched != assigned {
						mt.Fatalf("read: matched=%v, err=%v", matched, err)
					}
					filter["id"] = "abee-1"
					update := mt.GetStartedEvent().Command.Lookup("updates").Array().Index(0).Value().Document()
					assertInboxBSON(mt.T, update.Lookup("q").Document(), filter)
					assertInboxPublishReadyAndOwnershipSemantics(mt.T, update.Lookup("q").Document(), now, "bug", "bug-owned", "bug_progress", assigned)
					assertInboxBSON(mt.T, update.Lookup("u").Document(), bson.M{"$addToSet": bson.M{"workbench_read_by": "user-1"}})
				}
				if err := mock.ExpectationsWereMet(); err != nil {
					mt.Fatal(err)
				}
			})
		}
	}
}

func TestActivityBugAbeeInboxExcludesConfiguredSpaces(t *testing.T) {
	db, mock := inboxTestDB(t)
	mock.ExpectQuery(`SELECT id::text FROM "bugs" WHERE .*bugs.deleted_at IS NULL AND EXISTS.*bug_work_items.*work_items.*wi.assignee_user_id = \$1 AND wi.deleted_at IS NULL.*space_id IS NULL OR space_id::text NOT IN.*NOT EXISTS.*bugs.project_id.*NOT EXISTS.*bugs.requirement_id.*`).
		WithArgs("user-1", "space-hidden", "space-hidden", "space-hidden").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("bug-visible"))
	l := NewActivityLogic(context.Background(), &svc.ServiceContext{
		DefaultDB: db, Config: config.Config{Workbench: config.WorkbenchConf{ExcludedSpaceIDs: []string{"space-hidden"}}},
	})
	ids, err := l.workbenchInboxAssignedBugIDs("user-1")
	if err != nil || !reflect.DeepEqual(ids, []string{"bug-visible"}) {
		t.Fatalf("assigned bugs: %v, error=%v", ids, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestActivityBugAbeeInboxOwnershipFailureStopsQueryAndRead(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, operation := range []string{"list", "read"} {
		mt.Run(operation, func(mt *mtest.T) {
			db, mock := inboxTestDB(mt.T)
			failure := errors.New("bug ownership lookup unavailable")
			mock.ExpectQuery(regexp.QuoteMeta(assignedInboxTasksSQL)).WithArgs("user-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WithArgs("user-1").WillReturnError(failure)
			l := NewActivityLogic(context.Background(), &svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB})
			var err error
			if operation == "list" {
				_, err = l.ListMentionInbox("user-1", time.Now().Add(-7*24*time.Hour))
			} else {
				_, err = l.MarkMentionInboxRead("user-1", "bug-comment")
			}
			if !errors.Is(err, failure) {
				mt.Fatalf("expected bug ownership failure, got %v", err)
			}
			if mt.GetStartedEvent() != nil {
				mt.Fatal("Mongo must not be queried after ownership failure")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

func assertInboxPublishReadyAndOwnershipSemantics(
	t *testing.T,
	rawFilter bson.Raw,
	now time.Time,
	objectType, ownedObjectID, originType string,
	assigned bool,
) {
	t.Helper()
	var filter bson.M
	if err := bson.Unmarshal(rawFilter, &filter); err != nil {
		t.Fatalf("unmarshal emitted inbox filter: %v", err)
	}
	base := func(objectID string, mentions []string) bson.M {
		doc := bson.M{
			"id":          "abee-1",
			"object_type": objectType,
			"object_id":   objectID,
			"item_type":   "comment",
			"occurred_at": now,
			"author":      bson.M{"id": "abee", "type": "system"},
			"origin":      bson.M{"type": originType},
		}
		if len(mentions) > 0 {
			arr := make(bson.A, 0, len(mentions))
			for _, u := range mentions {
				arr = append(arr, bson.M{"user_id": u})
			}
			doc["mentions"] = arr
		}
		return doc
	}

	// 1. publish_ready=false must always be excluded (both explicit mention and assigned Abee comment).
	unpublishedMention := base(ownedObjectID, []string{"user-1"})
	unpublishedMention["publish_ready"] = false
	if inboxFilterMatchesDoc(filter, unpublishedMention) {
		t.Fatalf("publish_ready=false mention document must be excluded by inbox filter: %#v", filter)
	}
	unpublishedAbee := base(ownedObjectID, nil)
	unpublishedAbee["publish_ready"] = false
	if inboxFilterMatchesDoc(filter, unpublishedAbee) {
		t.Fatalf("publish_ready=false Abee document must be excluded by inbox filter: %#v", filter)
	}

	// 2. Legacy documents missing publish_ready remain eligible (backward compatibility).
	legacyMention := base(ownedObjectID, []string{"user-1"})
	if !inboxFilterMatchesDoc(filter, legacyMention) {
		t.Fatalf("legacy document without publish_ready must remain eligible for mentions: %#v", filter)
	}
	// 3. Explicit publish_ready=true documents remain eligible.
	readyMention := base(ownedObjectID, []string{"user-1"})
	readyMention["publish_ready"] = true
	if !inboxFilterMatchesDoc(filter, readyMention) {
		t.Fatalf("publish_ready=true mention document must be eligible: %#v", filter)
	}

	// 4. Soft-deleted documents are always excluded.
	deletedDoc := base(ownedObjectID, []string{"user-1"})
	deletedDoc["deleted_at"] = now
	if inboxFilterMatchesDoc(filter, deletedDoc) {
		t.Fatalf("deleted document must be excluded by inbox filter: %#v", filter)
	}

	// 5. Ownership / visibility boundary for unmentioned Abee comments.
	ownedAbeeLegacy := base(ownedObjectID, nil)
	if got := inboxFilterMatchesDoc(filter, ownedAbeeLegacy); got != assigned {
		t.Fatalf("owned legacy Abee comment eligibility = %v, want %v (assigned=%v)", got, assigned, assigned)
	}
	otherOwnersAbee := base("other-object", nil)
	if inboxFilterMatchesDoc(filter, otherOwnersAbee) {
		t.Fatalf("another owner's unmentioned Abee comment must never match inbox filter: %#v", filter)
	}
}

func inboxFilterMatchesDoc(filter, doc bson.M) bool {
	for key, cond := range filter {
		if key == "$or" {
			branches, ok := cond.(bson.A)
			if !ok {
				return false
			}
			matched := false
			for _, branch := range branches {
				if m, ok := branch.(bson.M); ok && inboxFilterMatchesDoc(m, doc) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
			continue
		}
		if !inboxFieldMatchesCond(doc, key, cond) {
			return false
		}
	}
	return true
}

func inboxFieldMatchesCond(doc bson.M, dottedKey string, cond any) bool {
	val, exists := inboxLookupField(doc, dottedKey)
	if ops, ok := cond.(bson.M); ok {
		for op, target := range ops {
			switch op {
			case "$exists":
				wantExists, _ := target.(bool)
				if exists != wantExists {
					return false
				}
			case "$ne":
				if exists && reflect.DeepEqual(val, target) {
					return false
				}
			case "$in":
				if !exists || !inboxInArray(val, target) {
					return false
				}
			case "$gte":
				docTime, ok1 := inboxAsTime(val)
				condTime, ok2 := inboxAsTime(target)
				if !exists || !ok1 || !ok2 || docTime.Before(condTime) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	if !exists {
		return false
	}
	if arr, ok := val.(bson.A); ok {
		for _, item := range arr {
			if reflect.DeepEqual(item, cond) {
				return true
			}
		}
		return false
	}
	return reflect.DeepEqual(val, cond)
}

func inboxLookupField(doc bson.M, dottedKey string) (any, bool) {
	var cur any = doc
	parts := splitDotted(dottedKey)
	for i, part := range parts {
		switch node := cur.(type) {
		case bson.M:
			v, ok := node[part]
			if !ok {
				return nil, false
			}
			cur = v
		case bson.A:
			collected := make(bson.A, 0, len(node))
			rest := joinDotted(parts[i:])
			for _, elem := range node {
				if m, ok := elem.(bson.M); ok {
					if v, ok := inboxLookupField(m, rest); ok {
						collected = append(collected, v)
					}
				}
			}
			if len(collected) == 0 {
				return nil, false
			}
			return collected, true
		default:
			return nil, false
		}
	}
	return cur, true
}

func splitDotted(key string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(key); i++ {
		if key[i] == '.' {
			parts = append(parts, key[start:i])
			start = i + 1
		}
	}
	return append(parts, key[start:])
}

func joinDotted(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += "."
		}
		out += p
	}
	return out
}

func inboxInArray(val, arr any) bool {
	if slice, ok := arr.(bson.A); ok {
		for _, item := range slice {
			if reflect.DeepEqual(val, item) {
				return true
			}
		}
	}
	return false
}

func inboxAsTime(v any) (time.Time, bool) {
	switch tv := v.(type) {
	case time.Time:
		return tv.UTC(), true
	case primitive.DateTime:
		return tv.Time().UTC(), true
	default:
		return time.Time{}, false
	}
}
