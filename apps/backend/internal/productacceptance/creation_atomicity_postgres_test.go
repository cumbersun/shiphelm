package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestCreationFailuresRollbackEveryProjectionPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	for _, step := range []string{"mission", "members", "business", "record", "selection", "event"} {
		t.Run(step, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			tx := db.WithContext(ctx).Begin()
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
			req, selection, reviewer, pd, business, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, reviewer)
			exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
			seedCreationScope(t, tx, space, business)
			facts, err := json.Marshal(FrozenFacts{RequirementID: req, RequirementNo: "REQ-ATOMIC", Title: "atomic creation", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}})
			if err != nil {
				t.Fatal(err)
			}
			exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
			exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,reservation_active,assigned_at) VALUES (?,?,1,'leader','manual',?::jsonb,'{}',?,'assigned',true,clock_timestamp())`, selection, req, string(facts), reviewer)
			snapshot := func() string {
				t.Helper()
				var body string
				err := tx.Raw(`SELECT jsonb_build_object(
      'missions',(SELECT coalesce(jsonb_agg(to_jsonb(m) ORDER BY id),'[]') FROM missions m),
      'members',(SELECT coalesce(jsonb_agg(to_jsonb(m) ORDER BY id),'[]') FROM mission_members m),
      'business',(SELECT coalesce(jsonb_agg(to_jsonb(m) ORDER BY mission_id,business_id),'[]') FROM mission_business m),
      'records',(SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY mission_id),'[]') FROM mission_acceptance_records r),
      'deliveries',(SELECT coalesce(jsonb_agg(to_jsonb(d) ORDER BY id),'[]') FROM `+taskDeliveryRows+` d),
      'events',(SELECT coalesce(jsonb_agg(id ORDER BY id),'[]') FROM acceptance_test_events),
      'selection',(SELECT to_jsonb(s) FROM product_acceptance_selections s WHERE id=?),
      'claim',(SELECT to_jsonb(c) FROM product_acceptance_claims c WHERE requirement_id=?))::text`, selection, req).Row().Scan(&body)
				if err != nil {
					t.Fatal(err)
				}
				return body
			}
			before := snapshot()
			targets := map[string]string{"mission": "missions", "members": "mission_members", "business": "mission_business", "record": "mission_acceptance_records", "selection": "product_acceptance_selections"}
			if step != "event" {
				exec(`CREATE FUNCTION pg_temp.reject_acceptance_creation_step() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected creation persistence failure'; END $$`)
				operation := "INSERT"
				if step == "selection" {
					operation = "UPDATE"
				}
				exec("CREATE TRIGGER reject_acceptance_creation_step BEFORE " + operation + " ON " + targets[step] + " FOR EACH ROW EXECUTE FUNCTION pg_temp.reject_acceptance_creation_step()")
			}
			eventFailure := errors.New("injected creation event failure")
			calls := 0
			writer := func(bound *gorm.DB, event Event) error {
				calls++
				if err := bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error; err != nil {
					return err
				}
				if step == "event" {
					return eventFailure
				}
				return nil
			}
			store := NewStore(tx)
			input := CreateReviewInput{SelectionID: selection, RequirementURL: "https://codrive.test/board/" + req, CreatedAt: time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)}
			_, failure := store.CreateReview(ctx, input, writer)
			if step == "event" {
				if !errors.Is(failure, eventFailure) {
					t.Fatal("wrong event failure", failure)
				}
			} else if failure == nil || !strings.Contains(failure.Error(), "injected creation persistence failure") {
				t.Fatal("did not reach injected boundary", failure)
			}
			if after := snapshot(); after != before {
				t.Fatal("creation leaked a partial row or changed frozen assignment/reservation", before, after)
			}
			wantCalls := 0
			if step == "event" || step == "delivery" {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatal("wrong failure boundary", calls, wantCalls)
			}
			if step != "event" {
				exec("DROP TRIGGER reject_acceptance_creation_step ON " + targets[step])
			}
			successWriter := func(bound *gorm.DB, event Event) error {
				return bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error
			}
			mission, err := store.CreateReview(ctx, input, successWriter)
			if err != nil {
				t.Fatal("creation recovery", err)
			}
			var state struct {
				MissionID, ReviewerID string
				ReservationActive     bool
			}
			if err := tx.Table("product_acceptance_selections").Where("id=?", selection).Take(&state).Error; err != nil || state.MissionID != mission.ID || state.ReviewerID != reviewer || state.ReservationActive {
				t.Fatal("reservation promotion", state, err)
			}
			for _, table := range []string{"mission_members", "mission_business", "mission_acceptance_records"} {
				var count int64
				if err := tx.Table(table).Where("mission_id=?", mission.ID).Count(&count).Error; err != nil || count != 1 {
					t.Fatal("missing or duplicate recovered projection", table, count, err)
				}
			}
			after := snapshot()
			again, err := store.CreateReview(ctx, input, successWriter)
			if err != nil || again.ID != mission.ID || snapshot() != after {
				t.Fatal("recovery retry changed committed projections", again, err)
			}
		})
	}
}
