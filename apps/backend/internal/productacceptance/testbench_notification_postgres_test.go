package productacceptance

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestReviewCreationUsesOrdinaryNotificationPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_NOTIFY_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable product_acceptance_notify_ database")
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
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_notify_") {
		t.Fatal("disposable notification test database required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(reviewRuntimeBaseSQL(t))
	exec(compactSQL(t, "../../sql/releases/REQ-5263-preproduction/01_schema.sql"))
	seedRun := func(run Run) {
		run.Environment = "test"
		if run.PolicyKey == "" {
			run.PolicyKey = "leader-recovery"
		}
		week := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
		var n int64
		if err := tx.Model(&Run{}).Where("policy_key=?", run.PolicyKey).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		run.WeekStart = week.AddDate(0, 0, int(n)*7)
		run.InitialWeekStart = week
		run.ScheduledAt = run.WeekStart.Add(4 * 24 * time.Hour)
		run.CutoffAt = run.ScheduledAt
		run.ConfigSnapshot = json.RawMessage(`{}`)
		run.RandomState = json.RawMessage(`{}`)
		run.AlgorithmVersion = AlgorithmVersion
		if err := tx.Create(&run).Error; err != nil {
			t.Fatal(err)
		}
	}

	reviewer, space, business := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO users(id,status,deleted_at) VALUES (?,'ACTIVE',NULL)`, reviewer)
	exec(`INSERT INTO business(id,status,deleted_at) VALUES (?,'ACTIVE',NULL)`, business)
	exec(`INSERT INTO spaces(id,status,deleted_at) VALUES (?,'ACTIVE',NULL)`, space)
	exec(`INSERT INTO space_business VALUES (?,?,NULL)`, space, business)
	for _, policy := range []string{TestBenchPolicyPrefix + "qa-notify", "weekly-v1"} {
		for _, tc := range []struct {
			mode string
			days int
			due  string
		}{{"mandatory", 3, "2026-11-11"}, {"random", 5, "2026-11-13"}} {
			t.Run(policy+"/"+tc.mode, func(t *testing.T) {
				run, req, selection := uuid.NewString(), uuid.NewString(), uuid.NewString()
				owner := "notification-test"
				until := time.Now().Add(time.Hour)
				seedRun(Run{ID: run, State: "generating", PolicyKey: policy, LeaseOwner: &owner, LeaseUntil: &until, FencingToken: 1})
				body, _ := json.Marshal(FrozenFacts{RequirementID: req, RequirementNo: "REQ-NOTIFY", Title: "notification regression", SpaceID: space, BusinessID: business, ExecutionPDID: uuid.NewString(), SnapshotIDs: []string{uuid.NewString()}})
				state := "assigned"
				exec(`INSERT INTO product_acceptance_claims(requirement_id,run_id,state,source) VALUES (?,?,'committed','automatic')`, req, run)
				exec(`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,state) VALUES (?,?,?,1,'leader',?,?::jsonb,'{}',?,?,'assigned')`, selection, run, req, tc.mode, string(body), reviewer, state)
				notified := []string{}
				store := NewStore(tx).WithTaskCreated(func(row *model.Mission, members []model.MissionMember) {
					if len(members) != 1 || members[0].UserID != reviewer {
						t.Fatal("wrong ordinary notification recipient", members)
					}
					notified = append(notified, row.ID)
				})
				created := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
				input := CreateReviewInput{RunOwner: owner, FencingToken: 1, SelectionID: selection, RequirementURL: "https://codrive.test/board/" + req, CreatedAt: created}
				writer := func(_ *gorm.DB, _ Event) error { return nil }
				mission, err := store.CreateReview(context.Background(), input, writer)
				if err != nil {
					t.Fatal(err)
				}
				var deliveries []Delivery
				if err := tx.Table(taskDeliveryRows+" AS d").Where("mission_id=?", mission.ID).Find(&deliveries).Error; err != nil {
					t.Fatal(err)
				}
				if len(deliveries) != 0 || len(notified) != 1 || notified[0] != mission.ID {
					t.Fatalf("creation must invoke ordinary notification once without private delivery: %+v", deliveries)
				}
				if got := mission.PlannedEndAt.Time.Add(-time.Nanosecond).In(shanghai()).Format("2006-01-02"); got != tc.due {
					t.Fatalf("%s deadline=%s want %s", tc.mode, got, tc.due)
				}
				input.CreatedAt = created.AddDate(0, 0, 10)
				if _, err := store.CreateReview(context.Background(), input, writer); err != nil {
					t.Fatal(err)
				}
				var count int64
				if err := tx.Table(taskDeliveryRows+" AS d").Where("mission_id=?", mission.ID).Count(&count).Error; err != nil || count != 0 || len(notified) != 1 {
					t.Fatalf("creation retry duplicated notification: %d %v", count, err)
				}
				var persisted model.Mission
				if err := tx.Where("id=?", mission.ID).Take(&persisted).Error; err != nil || !persisted.PlannedEndAt.Time.Equal(mission.PlannedEndAt.Time) {
					t.Fatalf("retry reset original deadline: %+v %v", persisted, err)
				}
			})
		}
	}
	for _, prior := range []string{"selected", "error", "assigned"} {
		t.Run("skip unconfigured Leader/"+prior, func(t *testing.T) {
			ownerReviewer := seedQualifiedReviewOwner(t, tx, business, space)
			run, req, leaderSelection, ownerSelection, role := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			owner := "leader-recovery"
			until := time.Now().Add(time.Hour)
			roster, _ := json.Marshal(ReviewerRoster{Errors: map[string]string{business: "leader_mapping_missing"}, Owners: map[string][]string{business: {ownerReviewer}}, OwnerIdentities: map[string][]OwnerIdentity{business: {{UserID: ownerReviewer, SpaceID: space}}}})
			seedRun(Run{ID: run, State: "completed_with_errors", ReviewerRoster: roster, LeaseOwner: &owner, LeaseUntil: &until, FencingToken: 1})
			body, _ := json.Marshal(FrozenFacts{RequirementID: req, RequirementNo: "REQ-SKIP", Title: "unconfigured leader", SpaceID: space, BusinessID: business, ExecutionPDID: uuid.NewString(), SnapshotIDs: []string{uuid.NewString()}})
			exec(`INSERT INTO product_acceptance_claims(requirement_id,run_id,state,source) VALUES (?,?,'committed','automatic')`, req, run)
			for _, item := range []struct{ id, role string }{{leaderSelection, "leader"}, {ownerSelection, "owner"}} {
				exec(`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,state) VALUES (?,?,?,1,?,'mandatory',?::jsonb,'{}','selected')`, item.id, run, req, item.role, string(body))
			}
			if prior == "error" {
				exec(`UPDATE product_acceptance_selections SET state='error',diagnostic='{"stage":"generation","message":"Leader resolution: leader_mapping_missing"}' WHERE id=?`, leaderSelection)
			}
			if prior == "assigned" {
				exec(`UPDATE product_acceptance_selections SET state='assigned',reviewer_id=?,assignment_state='pending_pmo',assignment_reason='leader_mapping_missing',reservation_active=true WHERE id=?`, ownerReviewer, leaderSelection)
			}
			exec(`INSERT INTO roles(id,role_key,status,deleted_at) VALUES (?,'PMO','ACTIVE',NULL)`, role)
			exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,member_type) VALUES (?,?,?,?,'PARTICIPANT')`, uuid.NewString(), req, ownerReviewer, role)
			notified := []string{}
			store := NewStore(tx).WithTaskCreated(func(row *model.Mission, members []model.MissionMember) {
				if len(members) != 1 || members[0].UserID != ownerReviewer {
					t.Fatal("wrong ordinary notification recipient", members)
				}
				notified = append(notified, row.ID)
			})
			input := ResumeRunInput{RunID: run, Owner: owner, FencingToken: 1, Now: time.Now, RequirementURL: func(f FrozenFacts) (string, error) { return "https://codrive.test/board/" + f.RequirementID, nil }}
			writer := func(_ *gorm.DB, _ Event) error { return nil }
			progress, err := store.ResumeRun(context.Background(), input, writer)
			if err != nil || progress.State != "completed" || progress.Created != 1 || progress.Failed != 0 {
				t.Fatalf("only Owner should be created: %+v %v", progress, err)
			}
			var record Record
			if err := tx.Where("selection_id=?", ownerSelection).Take(&record).Error; err != nil || record.Role != Owner || record.ReviewerID != ownerReviewer || record.AssignmentState != "assigned" {
				t.Fatalf("qualified Owner assignment changed: %+v %v", record, err)
			}
			var count int64
			if err := tx.Model(&Record{}).Where("selection_id=?", leaderSelection).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("Leader task was created", count, err)
			}
			var decision struct {
				SelectionRecord
				ReservationActive bool
				Diagnostic        json.RawMessage
			}
			if err := tx.Table("product_acceptance_selections").Where("id=?", leaderSelection).Take(&decision).Error; err != nil || decision.AssignmentReason == nil || *decision.AssignmentReason != "leader_mapping_missing" || decision.ReviewerID != nil || decision.AssignmentState != nil || decision.ReservationActive || len(decision.Diagnostic) > 0 && string(decision.Diagnostic) != "null" {
				t.Fatalf("skip did not clear old pending/error state: %+v %v", decision, err)
			}
			if err := tx.Table(taskDeliveryRows+" AS d").Where("mission_id=?", record.MissionID).Count(&count).Error; err != nil || count != 0 || len(notified) != 1 || notified[0] != record.MissionID {
				t.Fatal("Owner ordinary notice missing", count, err)
			}
			if err := tx.Table(taskDeliveryRows+" AS d").Joins("JOIN mission_acceptance_records ar ON ar.mission_id=d.mission_id").Where("ar.requirement_id=? AND ar.role='leader'", req).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("Leader notification queued", count, err)
			}
			issues, err := store.activeAlertIssues(context.Background(), AlertScope{Environment: "test", PolicyKey: "leader-recovery"})
			if err != nil {
				t.Fatal(err)
			}
			for _, issue := range issues {
				if issue.RequirementID == req && issue.Role == string(Leader) {
					t.Fatal("skip generated an alert", issue)
				}
			}
			progress, err = store.ResumeRun(context.Background(), input, writer)
			if err != nil || progress.Created != 0 || progress.Failed != 0 || progress.State != "completed" {
				t.Fatal("skip did not remain terminal", progress, err)
			}
			if err := tx.Model(&Record{}).Where("requirement_id=?", req).Count(&count).Error; err != nil || count != 1 {
				t.Fatal("retry created another task", count, err)
			}
		})
	}
}
