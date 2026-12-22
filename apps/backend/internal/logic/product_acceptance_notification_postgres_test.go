package logic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/productacceptance"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// The provider and user directory are dependency substitutes. Queue claiming,
// production sender, Lark client HTTP serialization and SQL receipts are real.
func TestAcceptanceNotificationHTTPDeliveryPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_NOTICE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance notification database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_notice_") {
		t.Fatalf("dedicated disposable database required: %s %v %v", name, marker, err)
	}
	// This database is an owned clone. Keep all template intents outside the
	// due window, so no unrelated fixture can reach even the local provider.
	if err := db.Exec(`UPDATE product_acceptance_deliveries SET next_attempt_at=clock_timestamp()+interval '100 years' WHERE state IN ('pending','error')`).Error; err != nil {
		t.Fatal(err)
	}
	var target struct{ MissionID, ReviewerID, RequirementID, AssignmentState, SpaceID, MissionNo, Title string }
	if err := db.Raw(`SELECT ar.mission_id,ar.reviewer_id,ar.requirement_id,ar.assignment_state,m.space_id,m.mission_no,m.title FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id WHERE m.title LIKE '%REQ-PREPARED%' AND ar.role='owner' LIMIT 1`).Scan(&target).Error; err != nil || target.MissionID == "" {
		t.Fatalf("published fixture missing: %+v %v", target, err)
	}
	if err := db.Exec(`UPDATE missions SET status='pending',deleted_at=NULL WHERE id=?`, target.MissionID).Error; err != nil {
		t.Fatal(err)
	}
	var before struct {
		Status                                  string
		PlannedStartAt, PlannedEndAt, UpdatedAt *time.Time
	}
	if err := db.Table("missions").Where("id=?", target.MissionID).Take(&before).Error; err != nil {
		t.Fatal(err)
	}
	store := productacceptance.NewStore(db)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	for _, scenario := range []string{"provider_failure", "accepted_response_lost"} {
		t.Run(scenario, func(t *testing.T) {
			id := uuid.NewString()
			payload := productacceptance.DeliveryPayload{MissionID: target.MissionID, MissionNo: target.MissionNo, Title: target.Title, SpaceID: target.SpaceID, RequirementID: target.RequirementID, RequirementURL: "https://codrive.test/board/" + target.RequirementID, AssignmentState: target.AssignmentState}
			if before.PlannedEndAt != nil {
				payload.PlannedEndAt = *before.PlannedEndAt
			}
			body, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`INSERT INTO product_acceptance_deliveries(id,mission_id,recipient_id,event_key,payload,next_attempt_at) VALUES (?,?,?,?,?::jsonb,clock_timestamp()-interval '1 second')`, id, target.MissionID, target.ReviewerID, uuid.NewString(), string(body)).Error; err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var requests []map[string]string
			accepted := map[string]string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
					_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"local-test-token","expire":7200}`))
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/open-apis/im/v1/messages" || r.URL.Query().Get("receive_id_type") != "open_id" || r.Header.Get("Authorization") != "Bearer local-test-token" {
					t.Errorf("invalid provider request: %s %s", r.Method, r.URL)
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				var command map[string]string
				if err := json.NewDecoder(r.Body).Decode(&command); err != nil {
					t.Error(err)
					return
				}
				// A separate connection observes the committed claim before HTTP.
				var state string
				if err := db.Table("product_acceptance_deliveries").Select("state").Where("id=?", id).Scan(&state).Error; err != nil || state != "sending" {
					t.Errorf("HTTP before committed SQL claim: %s %v", state, err)
				}
				mu.Lock()
				defer mu.Unlock()
				requests = append(requests, command)
				if len(requests) == 1 && scenario == "provider_failure" {
					http.Error(w, "local provider unavailable", http.StatusServiceUnavailable)
					return
				}
				accepted[command["uuid"]] = "om-local-delivery"
				if len(requests) == 1 && scenario == "accepted_response_lost" {
					connection, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					_ = connection.Close()
					return
				}
				_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om-local-delivery"}}`))
			}))
			defer server.Close()
			client := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "local-test-app", AppSecret: "local-test-secret"})
			conf := &config.Config{LarkNotify: config.LarkNotifyConf{BoardBaseURL: "https://codrive.test"}}
			sender := acceptanceNotificationSender{client: client, config: conf, users: acceptanceNoticeUsers{user: &model.Users{Id: target.ReviewerID, Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_local_reviewer"}`}}}
			if handled, err := store.ProcessDelivery(ctx, "notice-http-test", sender); !handled || err == nil {
				t.Fatalf("first failure hidden: %v %v", handled, err)
			}
			var failed productacceptance.Delivery
			if err := db.Where("id=?", id).Take(&failed).Error; err != nil || failed.State != "error" || failed.AttemptCount != 1 || !failed.NextAttemptAt.After(time.Now()) || failed.MessageID != nil || failed.LeaseOwner != nil {
				t.Fatalf("failure receipt: %+v %v", failed, err)
			}
			diagnostic := func(want bool) {
				t.Helper()
				page, err := store.Diagnostics(ctx, productacceptance.ManagementActor{UserID: uuid.NewString(), CanManage: true}, productacceptance.DiagnosticsQuery{RequirementID: target.RequirementID, PageSize: 100})
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, entry := range page.Entries {
					if entry.Kind == "delivery" && entry.ID == id {
						found = true
						if entry.Message != "notification_failed" || entry.Attempts != 1 || entry.NextAttemptAt == nil || entry.MissionID != target.MissionID {
							t.Fatalf("unsafe or incomplete retry diagnostic: %+v", entry)
						}
					}
				}
				if found != want {
					t.Fatalf("active exception visibility=%v want=%v", found, want)
				}
			}
			diagnostic(true)
			if handled, err := store.ProcessDelivery(ctx, "notice-http-test", sender); handled || err != nil {
				t.Fatalf("backoff ignored: %v %v", handled, err)
			}
			// Advance this intent only; do not wait out production backoff.
			if err := db.Exec(`UPDATE product_acceptance_deliveries SET next_attempt_at=clock_timestamp()-interval '1 second' WHERE id=?`, id).Error; err != nil {
				t.Fatal(err)
			}
			if handled, err := store.ProcessDelivery(ctx, "notice-http-test", sender); !handled || err != nil {
				t.Fatalf("recovery: %v %v", handled, err)
			}
			var sent productacceptance.Delivery
			if err := db.Where("id=?", id).Take(&sent).Error; err != nil || sent.State != "sent" || sent.AttemptCount != 2 || sent.MessageID == nil || *sent.MessageID != "om-local-delivery" || sent.LeaseOwner != nil {
				t.Fatalf("success receipt: %+v %v", sent, err)
			}
			diagnostic(false)
			if handled, err := store.ProcessDelivery(ctx, "notice-http-test", sender); handled || err != nil {
				t.Fatalf("sent intent was reclaimed: %v %v", handled, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(requests) != 2 || len(accepted) != 1 || !reflect.DeepEqual(requests[0], requests[1]) {
				t.Fatalf("retry changed intent/message: %+v %+v", requests, accepted)
			}
			command := requests[0]
			var content struct{ Text string }
			if err := json.Unmarshal([]byte(command["content"]), &content); err != nil || command["uuid"] != id || command["receive_id"] != "ou_local_reviewer" || command["msg_type"] != "text" {
				t.Fatalf("provider body: %+v %v", command, err)
			}
			for _, want := range []string{"5 个工作日", "不阻塞上线", "independentTask=" + target.MissionID, payload.RequirementURL, formatMissionNo(target.MissionNo)} {
				if !strings.Contains(content.Text, want) {
					t.Fatalf("plain message missing %s: %s", want, content.Text)
				}
			}
			var after = before
			if err := db.Table("missions").Where("id=?", target.MissionID).Take(&after).Error; err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("delivery changed task/version/schedule: before=%+v after=%+v %v", before, after, err)
			}
		})
	}
}
