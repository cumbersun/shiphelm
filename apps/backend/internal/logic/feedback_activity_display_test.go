package logic

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackActivityDescriptionHidesHTMLAndImageAddresses(t *testing.T) {
	input := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "description", Label: "描述", OldValue: "<p>旧描述</p>", NewValue: `<p>新描述 &amp; 说明</p><img src="blob:private-url"><script>secret()</script>`}}}
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	store.events = []activityEventDocument{{EventID: "description", ObjectType: "feedback", ObjectID: "feedback-a", EventType: "feedback_save", Detail: input, OccurredAt: time.Now(), CreatedAt: time.Now()}}
	before, _ := json.Marshal(input)
	result, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event"})
	if err != nil || len(result.Items) != 0 {
		t.Fatalf("description edit should remain audit-only: %+v %v", result, err)
	}
	change := enrichFeedbackActivityChange(context.Background(), nil, input.Changes[0])
	if change.NewDisplay.Display != "新描述 & 说明 [图片]" {
		t.Fatalf("%+v", change)
	}
	after, _ := json.Marshal(input)
	if string(before) != string(after) {
		t.Fatal("mutated audit")
	}
}

func TestFeedbackActivityParticipantChangeOnlyShowsChangedRole(t *testing.T) {
	const a = "11111111-1111-4111-8111-111111111111"
	const b = "22222222-2222-4222-8222-222222222222"
	users := activityEventTestUsers{users: map[string]*model.Users{a: {Id: a, Username: "原处理人"}, b: {Id: b, Username: "新处理人"}}}
	before := []FeedbackParticipantInput{{RoleCode: "PD", UserID: a}, {RoleCode: "TS", UserID: a}, {RoleCode: "WATCHER", UserID: a}}
	after := []FeedbackParticipantInput{{RoleCode: "WATCHER", UserID: a}, {RoleCode: "TS", UserID: a}, {RoleCode: "TS", UserID: b}, {RoleCode: "PD", UserID: a}}
	input := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "participants", Label: "参与人", OldValue: before, NewValue: after}}}
	for _, legacy := range []bool{false, true} {
		if legacy {
			input.Changes[0].OldDisplay = feedbackParticipantDisplaySnapshot(context.Background(), users, before, nil)
			input.Changes[0].NewDisplay = feedbackParticipantDisplaySnapshot(context.Background(), users, after, nil)
		}
		wire, _ := bson.Marshal(input)
		var stored ActivityEventDetailInput
		bson.Unmarshal(wire, &stored)
		detail := enrichActivityEventDetail(context.Background(), users, "feedback", "feedback_save", &stored)
		c := detail.Changes[0]
		if c.OldDisplay.Display != "TS：原处理人" || c.NewDisplay.Display != "TS：原处理人、TS：新处理人" {
			t.Fatalf("%+v %+v", c.OldDisplay, c.NewDisplay)
		}
		summary := renderActivitySummaryFromDetail("feedback", "feedback_save", detail)
		if strings.Contains(summary, "PD：") || strings.Contains(summary, "WATCHER") || !strings.Contains(summary, "新处理人") {
			t.Fatal(summary)
		}
		if len(c.OldValue.(bson.A)) != 3 || len(c.NewValue.(bson.A)) != 4 {
			t.Fatal("raw audit filtered")
		}
	}
}

func TestFeedbackActivityStructuredContentIsReadableAfterJSONAndBSON(t *testing.T) {
	for _, fixture := range []struct{ field, value, want string }{
		{"attributes", `{"site":"国际站","businessModule":"账户流水"}`, "国际站"},
		{"userInfo", `{"uid":"用户123","timezone":"UTC+8"}`, "用户123"},
		{"nodeData", `{"suggestionEvaluation":{"conclusion":"有效建议","reply":"<p>计划支持 &amp; 跟进</p>"}}`, "有效建议"},
	} {
		t.Run(fixture.field, func(t *testing.T) {
			encoded := base64.StdEncoding.EncodeToString([]byte(fixture.value))
			for name, raw := range map[string]any{"fresh": repo.JSONBytes(fixture.value), "legacy": encoded, "document": json.RawMessage(fixture.value)} {
				t.Run(name, func(t *testing.T) {
					input := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: fixture.field, Label: "内容", NewValue: raw}}}
					wire, err := json.Marshal(input)
					if err != nil {
						t.Fatal(err)
					}
					if err := json.Unmarshal(wire, input); err != nil {
						t.Fatal(err)
					}
					wire, err = bson.Marshal(input)
					if err != nil {
						t.Fatal(err)
					}
					if err := bson.Unmarshal(wire, input); err != nil {
						t.Fatal(err)
					}
					l, store := feedbackActivityLogic("reader", []string{"space-a"})
					store.events = []activityEventDocument{{EventID: "content", ObjectType: "feedback", ObjectID: "feedback-a", EventType: "feedback_save", Detail: input, Summary: encoded, OccurredAt: time.Now(), CreatedAt: time.Now()}}
					before, _ := json.Marshal(store.events)
					result, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event"})
					wantCount := 0
					if fixture.field == "nodeData" {
						wantCount = 1
					}
					if err != nil || len(result.Items) != wantCount {
						t.Fatalf("result=%+v err=%v", result, err)
					}
					if wantCount == 1 {
						got := result.Items[0]
						detail := got.Detail.(*ActivityEventDetailInput)
						if !strings.Contains(detail.Changes[0].NewDisplay.Display, fixture.want) || !strings.Contains(got.Summary, fixture.want) || strings.Contains(got.Summary, encoded) || strings.Contains(got.Summary, "回复内容") {
							t.Fatalf("%+v %s", detail, got.Summary)
						}
					}
					after, _ := json.Marshal(store.events)
					if string(before) != string(after) {
						t.Fatal("read mutated stored audit data")
					}
				})
			}
		})
	}
}

func TestFeedbackActivityJSONCommandPreservesObjectsInsteadOfBase64(t *testing.T) {
	input := []ActivityFieldChange{{Field: "attributes", NewValue: repo.JSONBytes(`{"site":"国际站"}`)}}
	normalized := normalizeFeedbackActivityJSONChanges(input)
	wire, err := json.Marshal(normalized)
	if err != nil || !strings.Contains(string(wire), `"newValue":{"site":"国际站"}`) {
		t.Fatalf("wire=%s err=%v", wire, err)
	}
	if _, ok := input[0].NewValue.(repo.JSONBytes); !ok {
		t.Fatal("changed input audit value")
	}
}

func TestFeedbackActivityStructuredChangeOnlyDisplaysModifiedFields(t *testing.T) {
	const unrelatedID = "11111111-1111-4111-8111-111111111111"
	input := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "attributes", Label: "属性",
		OldValue: repo.JSONBytes(`{"site":"旧站点","tagIds":["` + unrelatedID + `"],"clientTypes":["web"]}`),
		NewValue: repo.JSONBytes(`{"site":"新站点","tagIds":["` + unrelatedID + `"],"clientTypes":["web"]}`),
	}}}
	detail := enrichActivityEventDetail(context.Background(), nil, "feedback", "feedback_save", input)
	summary := renderActivitySummaryFromDetail("feedback", "feedback_save", detail)
	if !strings.Contains(summary, "所属站点：旧站点") || !strings.Contains(summary, "所属站点：新站点") || strings.Contains(summary, unrelatedID) || strings.Contains(summary, "所属端") {
		t.Fatal(summary)
	}
}

type feedbackActivityBugModel struct {
	model.BugsModel
	space   string
	owner   string
	title   string
	deleted bool
}

func (m *feedbackActivityBugModel) FindOne(_ context.Context, id string) (*model.Bugs, error) {
	owner := m.owner
	if owner == "" {
		owner = "reader"
	}
	title := m.title
	if title == "" {
		title = "修复账户流水"
	}
	return &model.Bugs{Id: id, BugNo: "BUG-123", Title: title, SpaceId: sql.NullString{String: m.space, Valid: true}, CreatedBy: sql.NullString{String: owner, Valid: true}, DeletedAt: sql.NullTime{Time: time.Now(), Valid: m.deleted}}, nil
}

func TestFeedbackActivityRelationNavigationRevalidatesTarget(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
	service := &svc.ServiceContext{}
	ticket := &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", FeedbackType: "issue"}
	for _, test := range []struct {
		name    string
		model   *feedbackActivityBugModel
		canOpen bool
	}{
		{"readable", &feedbackActivityBugModel{space: "space-a"}, true},
		{"deleted", &feedbackActivityBugModel{space: "space-a", deleted: true}, false},
		{"permission revoked", &feedbackActivityBugModel{space: "space-a", owner: "other-user"}, false},
		{"foreign space", &feedbackActivityBugModel{space: "foreign"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			service.BugsModel = test.model
			var frozen ActivityDisplaySnapshot
			if err := json.Unmarshal([]byte(`{"type":"relation","raw":"bug-id","display":"BUG-123 历史标题","relationTarget":{"objectType":"bug","objectId":"bug-id","spaceId":"space-a"}}`), &frozen); err != nil {
				t.Fatal(err)
			}
			for _, change := range []ActivityFieldChange{
				{Field: "links", NewValue: "bug-id", NewDisplay: &frozen},
				{Field: "links", OldValue: "bug-id", OldDisplay: &frozen},
			} {
				got := enrichFeedbackActivityLink(ctx, service, ticket, change)
				snapshot := got.NewDisplay
				if snapshot == nil {
					snapshot = got.OldDisplay
				}
				wire, _ := json.Marshal(snapshot)
				var value map[string]any
				_ = json.Unmarshal(wire, &value)
				target, ok := value["relationTarget"].(map[string]any)
				if ok != test.canOpen {
					t.Fatalf("canOpen=%v snapshot=%s", test.canOpen, wire)
				}
				if test.canOpen && (target["objectType"] != "bug" || target["objectId"] != "bug-id" || target["spaceId"] != "space-a" || snapshot.Display != "BUG-123 历史标题") {
					t.Fatal(string(wire))
				}
				if !test.canOpen && !strings.Contains(snapshot.Display, "已删除或不可访问") {
					t.Fatal(string(wire))
				}
				if frozen.Display != "BUG-123 历史标题" {
					t.Fatal("read projection mutated stored snapshot")
				}
				bsonWire, err := bson.Marshal(snapshot)
				if err != nil {
					t.Fatal(err)
				}
				var roundTrip ActivityDisplaySnapshot
				if err := bson.Unmarshal(bsonWire, &roundTrip); err != nil {
					t.Fatal(err)
				}
				jsonWire, _ := json.Marshal(roundTrip)
				if string(jsonWire) != string(wire) {
					t.Fatalf("BSON changed relation target: %s -> %s", wire, jsonWire)
				}
			}
		})
	}
	ticket.FeedbackType = "suggestion"
	service.RequirementsModel = &feedbackActivityRequirementModel{}
	change := enrichFeedbackActivityLink(ctx, service, ticket, ActivityFieldChange{Field: "links", NewValue: "req-id"})
	wire, _ := json.Marshal(change.NewDisplay)
	if !strings.Contains(string(wire), `"relationTarget":{"objectType":"requirement","objectId":"req-id","spaceId":"space-a"}`) {
		t.Fatal(string(wire))
	}
}

func TestFeedbackActivityLinkDoesNotRevealInaccessibleTarget(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
	service := &svc.ServiceContext{}
	service.BugsModel = &feedbackActivityBugModel{space: "space-a", owner: "other-user"}
	ticket := &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", FeedbackType: "issue"}
	for _, frozen := range []*ActivityDisplaySnapshot{nil, {Type: ActivityDisplayTypeRelation, Raw: "bug-id", Display: "BUG-123 修复账户流水"}} {
		got := enrichFeedbackActivityLink(ctx, service, ticket, ActivityFieldChange{Field: "links", NewValue: "bug-id", NewDisplay: frozen})
		if strings.Contains(got.NewDisplay.Display, "BUG-123") {
			t.Fatal("revealed an inaccessible Bug through activity")
		}
	}
}

func TestFeedbackActivityBugLinkSnapshotsAndScope(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	service := &svc.ServiceContext{}
	service.BugsModel = &feedbackActivityBugModel{space: "space-a"}
	ticket := &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", FeedbackType: "issue"}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
	for _, change := range []ActivityFieldChange{{Field: "links", NewValue: id}, {Field: "links", OldValue: id}} {
		got := enrichFeedbackActivityLink(ctx, service, ticket, change)
		snapshot := got.NewDisplay
		if snapshot == nil {
			snapshot = got.OldDisplay
		}
		if got.Label != "关联 Bug" || snapshot.Display != "BUG-123 修复账户流水" || snapshot.Raw != id {
			t.Fatalf("change=%+v snapshot=%+v", got, snapshot)
		}
		wire, _ := bson.Marshal(&ActivityEventDetailInput{Changes: []ActivityFieldChange{got}})
		var read ActivityEventDetailInput
		if err := bson.Unmarshal(wire, &read); err != nil {
			t.Fatal(err)
		}
		service.BugsModel = &feedbackActivityBugModel{space: "space-a", title: "新的标题"}
		frozen := enrichFeedbackActivityLink(ctx, service, ticket, read.Changes[0])
		if frozen.NewDisplay != nil && frozen.NewDisplay.Display != snapshot.Display || frozen.OldDisplay != nil && frozen.OldDisplay.Display != snapshot.Display {
			t.Fatal("lost frozen historical display")
		}
		service.BugsModel = &feedbackActivityBugModel{space: "space-a"}
	}
	service.BugsModel = &feedbackActivityBugModel{space: "foreign"}
	got := enrichFeedbackActivityLink(ctx, service, ticket, ActivityFieldChange{Field: "links", NewValue: id})
	if strings.Contains(got.NewDisplay.Display, "BUG-123") || strings.Contains(got.NewDisplay.Display, id) {
		t.Fatal("leaked cross-space target or UUID")
	}
}

func TestFeedbackActivityLegacyUnlinkResolvesSoftDeletedSQLLink(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb}
	// The removed link ID doesn't identify a Bug; the SQL link retains its target.
	service.BugsModel = &feedbackActivityUnlinkBugModel{}
	mock.ExpectQuery(`SELECT .*feedback_links.*`).WithArgs("link-id", "feedback-a", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "feedback_id", "bug_id", "deleted_at"}).AddRow("link-id", "feedback-a", "bug-id", time.Now()))
	ticket := &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", FeedbackType: "issue"}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
	got := enrichFeedbackActivityLink(ctx, service, ticket, ActivityFieldChange{Field: "links", OldValue: "link-id", OldDisplay: &ActivityDisplaySnapshot{Type: ActivityDisplayTypeRelation, Raw: "link-id", Display: "link-id"}})
	if got.OldDisplay.Display != "BUG-123 修复账户流水" || got.OldValue != "link-id" || got.NewDisplay != nil {
		t.Fatalf("change=%+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type feedbackActivityUnlinkBugModel struct{ model.BugsModel }

func (*feedbackActivityUnlinkBugModel) FindOne(_ context.Context, id string) (*model.Bugs, error) {
	if id != "bug-id" {
		return nil, model.ErrNotFound
	}
	return &model.Bugs{Id: id, BugNo: "BUG-123", Title: "修复账户流水", SpaceId: sql.NullString{String: "space-a", Valid: true}, CreatedBy: sql.NullString{String: "reader", Valid: true}}, nil
}

type feedbackActivityRequirementModel struct {
	model.RequirementsModel
	deleted bool
}

func (m *feedbackActivityRequirementModel) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	return &model.Requirements{Id: id, RequirementNo: "REQ-4364", Title: "反馈中心", CreatedBy: sql.NullString{String: "reader", Valid: true}, DeletedAt: sql.NullTime{Time: time.Now(), Valid: m.deleted}}, nil
}
func (*feedbackActivityRequirementModel) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	return "space-a", nil
}

func TestFeedbackActivityLegacyLinkShowsRequirementNumberAndTitle(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	l.svcCtx.RequirementsModel = &feedbackActivityRequirementModel{}
	store.events = []activityEventDocument{{EventID: "link", ObjectType: "feedback", ObjectID: "feedback-a", EventType: "feedback_link", Summary: id, OccurredAt: time.Now(), CreatedAt: time.Now(), Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "links", Label: "关联", NewValue: id, NewDisplay: &ActivityDisplaySnapshot{Type: "text", Raw: id, Display: id}}}}}}
	result, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event"})
	if err != nil || len(result.Items) != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if !strings.Contains(result.Items[0].Summary, "REQ-4364 反馈中心") || strings.Contains(result.Items[0].Summary, id) {
		t.Fatal(result.Items[0].Summary)
	}
	wire, _ := json.Marshal(result.Items[0])
	if !strings.Contains(string(wire), `"relationTarget":{"objectType":"requirement","objectId":"`+id+`","spaceId":"space-a"}`) {
		t.Fatal(string(wire))
	}
}

func TestFeedbackActivityDeletedRequirementHasNoNavigationTarget(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
	service := &svc.ServiceContext{}
	service.RequirementsModel = &feedbackActivityRequirementModel{deleted: true}
	ticket := &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", FeedbackType: "suggestion"}
	frozen := &ActivityDisplaySnapshot{Type: ActivityDisplayTypeRelation, Raw: "req-id", Display: "REQ-4364 旧标题", RelationTarget: &ActivityDisplayRelationTarget{ObjectType: "requirement", ObjectID: "req-id", SpaceID: "space-a"}}
	got := enrichFeedbackActivityLink(ctx, service, ticket, ActivityFieldChange{Field: "links", NewValue: "req-id", NewDisplay: frozen})
	if got.NewDisplay.RelationTarget != nil || got.NewDisplay.Display != "需求（已删除或不可访问）" {
		t.Fatalf("deleted requirement should not keep a frozen link: %+v", got.NewDisplay)
	}
}
