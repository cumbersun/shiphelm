package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/mongox"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type acceptanceTimelineUsers struct{ model.UsersModel }

func (acceptanceTimelineUsers) FindOne(_ context.Context, id string) (*model.Users, error) {
	return &model.Users{Id: id, Username: "复核人"}, nil
}

// Exercises the consumer's HTTP boundary using real Mongo persistence/indexes.
// Commands represent committed producer input; source qualification and SQL
// outbox delivery are covered separately by the logic integration test.
func TestAcceptanceTimelineHTTPMongo(t *testing.T) {
	uri := os.Getenv("PRODUCT_ACCEPTANCE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("requires disposable local MongoDB")
	}
	endpoint, err := url.Parse(uri)
	if err != nil || endpoint.Scheme != "mongodb" || (endpoint.Hostname() != "127.0.0.1" && endpoint.Hostname() != "localhost") {
		t.Fatal("local MongoDB required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetServerSelectionTimeout(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	if err := client.Ping(ctx, nil); err != nil {
		t.Fatal(err)
	}
	db := client.Database("product_acceptance_http_" + strings.ReplaceAll(uuid.NewString(), "-", ""))
	defer db.Drop(context.Background())
	if err := mongox.EnsureIndexes(ctx, db); err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{MongoDB: db, ModelStores: svc.ModelStores{UsersModel: acceptanceTimelineUsers{}}}
	requirement, mission, reviewer := uuid.NewString(), uuid.NewString(), uuid.NewString()
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	kinds := []string{"task_created", "result_confirmed", "result_changed", "task_completed", "task_completed"}
	for i := len(kinds) - 1; i >= 0; i-- {
		command := logic.CreateActivityEventCommand{
			ObjectType: "requirement", ObjectID: requirement,
			EventType: "product_acceptance." + kinds[i], ActionType: "update",
			Actor:      logic.ActivityEventActorInput{Type: "system", SystemKey: "codrive_system"},
			OccurredAt: at, Source: "system", SourceSequence: int64(i + 1),
			DedupeKey: uuid.NewString(), OperationID: uuid.NewString(),
			Detail: &logic.ActivityEventDetailInput{DetailTarget: map[string]any{
				"targetType": "relation", "objectType": "mission", "objectId": mission,
				"missionId": mission, "missionNo": "TASK-9001", "title": "产品验收复核",
				"oldResult": "passed", "newResult": "conditional_passed", "reviewerName": "复核人",
			}},
		}
		// Different result facts distinguish initial confirmation from change.
		if i == 1 {
			command.Detail.DetailTarget["newResult"] = "passed"
		}
		if i == 1 || i == 2 {
			command.Actor = logic.ActivityEventActorInput{Type: "user", UserID: reviewer}
		}
		for replay := 0; replay < 2; replay++ {
			if err := logic.CreateActivityEvent(ctx, service, command); err != nil {
				t.Fatal(err)
			}
		}
	}
	foreign := logic.CreateActivityEventCommand{ObjectType: "requirement", ObjectID: uuid.NewString(), EventType: "product_acceptance.task_completed", ActionType: "update", Actor: logic.ActivityEventActorInput{Type: "system", SystemKey: "codrive_system"}, OccurredAt: at.Add(time.Hour), Source: "system", DedupeKey: uuid.NewString()}
	if err := logic.CreateActivityEvent(ctx, service, foreign); err != nil {
		t.Fatal(err)
	}
	request := func(query url.Values) *httptest.ResponseRecorder {
		t.Helper()
		// Authentication is supplied at its boundary. This test invokes the
		// actual handler/logic/store, not deployment JWT/permission middleware.
		userCtx := context.WithValue(ctx, ctxkey.UserIDKey, uuid.NewString())
		r := httptest.NewRequest(http.MethodGet, "/api/activity/timeline?"+query.Encode(), nil).WithContext(userCtx)
		w := httptest.NewRecorder()
		ListActivityTimelineHandler(service)(w, r)
		return w
	}
	query := url.Values{"objectType": {"requirement"}, "objectId": {requirement}, "pageSize": {"2"}, "includeReplyPreview": {"false"}}
	seen := map[string]bool{}
	var items []types.ActivityTimelineItem
	for page := 0; page < 3; page++ {
		response := request(query)
		var body struct {
			Data types.ActivityTimelineResponse `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != http.StatusOK {
			t.Fatalf("timeline HTTP %d: %s (%v)", response.Code, response.Body.String(), err)
		}
		data := body.Data
		want := 2
		if page == 2 {
			want = 1
		}
		if data.ObjectID != requirement || data.RequirementID != requirement || len(data.Items) != want || !data.Permissions.CanView || data.HasMore != (page < 2) || (data.NextCursor != "") != data.HasMore {
			t.Fatalf("page %d contract: %+v", page, data)
		}
		for _, item := range data.Items {
			if seen[item.ID] || item.ObjectID != requirement || item.ItemType != "system_event" || !item.Visibility.Visible || item.Permissions.CanEdit || item.Permissions.CanDelete {
				t.Fatalf("duplicated/unsafe item: %+v", item)
			}
			seen[item.ID] = true
			target, ok := item.DetailTarget.(map[string]any)
			if !ok || target["objectType"] != "mission" || target["objectId"] != mission || target["missionNo"] != "TASK-9001" {
				t.Fatalf("HTTP relation target lost: %#v", item.DetailTarget)
			}
			items = append(items, item)
		}
		query.Set("cursor", data.NextCursor)
	}
	verbs := []string{"已完成", "已完成", "从「通过」变更为「条件通过」", "确认验收结果为「通过」", "创建了产品验收复核任务"}
	for i, item := range items {
		if item.Sequence != int64(5-i) || item.EventType != "product_acceptance."+kinds[4-i] || !strings.Contains(item.Summary, verbs[i]) || !strings.Contains(item.Summary, "TASK-9001") {
			t.Fatalf("event order or viewer text %d: %+v", i, item)
		}
		detail, ok := item.Detail.(map[string]any)
		if !ok {
			t.Fatalf("missing renderer detail: %#v", item.Detail)
		}
		sentence, ok := detail["sentence"].(map[string]any)
		verb, _ := sentence["verb"].(string)
		if !ok || sentence["template"] != "action" || !strings.Contains(verb, verbs[i]) {
			t.Fatalf("renderer sentence lost: %#v", detail)
		}
		if i == 2 || i == 3 {
			if item.Actor == nil || item.Actor.Type != "user" || item.Actor.ID != reviewer || item.Actor.Name != "复核人" {
				t.Fatalf("reviewer actor lost: %+v", item.Actor)
			}
		} else if item.Actor == nil || item.Actor.Type != "system" {
			t.Fatalf("system actor lost: %+v", item.Actor)
		}
	}
	query.Set("cursor", "invalid-cursor")
	if bad := request(query); bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid cursor HTTP %d: %s", bad.Code, bad.Body.String())
	}
	query.Del("cursor")
	query.Set("includeSystemEvents", "false")
	var hidden struct {
		Data types.ActivityTimelineResponse `json:"data"`
	}
	response := request(query)
	if err := json.Unmarshal(response.Body.Bytes(), &hidden); err != nil || response.Code != http.StatusOK || len(hidden.Data.Items) != 0 || hidden.Data.HasMore {
		t.Fatalf("system-event filter HTTP %d: %s (%v)", response.Code, response.Body.String(), err)
	}
}
