package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAlertsUseConfiguredRecipient(t *testing.T) {
	for _, tc := range []struct {
		name      string
		users     []string
		failure   error
		wantError bool
	}{
		{"active configured account", []string{"hankin"}, nil, false},
		{"missing or inactive account", nil, nil, true},
		{"ambiguous account", []string{"hankin", "duplicate"}, nil, true},
		{"SQL failure", nil, errors.New("database unavailable"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			query := mock.ExpectQuery(`SELECT id::text FROM users WHERE user_key=`).WithArgs("Hankin-BE")
			if tc.failure != nil {
				query.WillReturnError(tc.failure)
			} else {
				rows := sqlmock.NewRows([]string{"id"})
				for _, id := range tc.users {
					rows.AddRow(id)
				}
				query.WillReturnRows(rows)
			}
			var scope AlertScope
			if err := json.Unmarshal([]byte(`{"Environment":"test","PolicyKey":"weekly-v1","AlertRecipientUserKey":"Hankin-BE"}`), &scope); err != nil {
				t.Fatal(err)
			}
			issues := []AlertIssue{{Kind: "selection", ID: "a", RequirementID: "req-a", ExecutionPDID: "hankin"}, {Kind: "missed_schedule", ID: "b"}}
			grouped, allowed, unrouted, err := NewStore(db).routeAlertIssues(context.Background(), scope, issues)
			if (err != nil) != tc.wantError || (tc.failure != nil && !errors.Is(err, tc.failure)) {
				t.Fatalf("lost configuration or SQL failure: %v", err)
			}
			if !tc.wantError && (len(grouped) != 1 || len(grouped["hankin"]) != 2 || !allowed["hankin"] || unrouted != 0) {
				t.Fatalf("wrong digest recipient: %+v allowed=%+v unrouted=%d", grouped, allowed, unrouted)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestConfiguredAlertDeliveryRechecksCurrentRecipient(t *testing.T) {
	for _, tc := range []struct {
		recipient string
		resolved  bool
	}{{"former-recipient", true}, {"current-recipient", true}, {"current-recipient", false}} {
		recipient := tc.recipient
		name := recipient + "/active"
		if tc.resolved {
			name = recipient + "/resolved"
		}
		t.Run(name, func(t *testing.T) {
			connection, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			issue := AlertIssue{Kind: "selection", ID: "issue", RequirementID: "private-req", Stage: "generation", ReasonCode: "generation_failed", Reason: "requirement PMO missing or ambiguous: token=private-secret"}
			delta := alertDelta{Changed: []AlertIssue{}, Resolved: []AlertIssue{}}
			if tc.resolved {
				delta.Resolved = append(delta.Resolved, issue)
			} else {
				delta.Changed = append(delta.Changed, issue)
			}
			payload, _ := json.Marshal(delta)
			mock.ExpectQuery(`WITH ready AS .*UPDATE product_acceptance_action_receipts`).WithArgs("alert", "alert", "test", "weekly-v1", "worker", int64(120000)).WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "policy_key", "recipient_id", "version", "payload", "lease_owner", "lease_token", "attempt_count"}).AddRow("delivery", "test", "weekly-v1", recipient, 1, payload, "worker", 1, 1))
			rows := sqlmock.NewRows([]string{"kind", "id", "requirement_id", "stage", "reason_code", "reason"})
			if !tc.resolved {
				rows.AddRow(issue.Kind, issue.ID, issue.RequirementID, issue.Stage, issue.ReasonCode, issue.Reason)
			}
			mock.ExpectQuery(`SELECT 'candidate' AS kind`).WithArgs("test", "weekly-v1", "test", "weekly-v1", "test", "weekly-v1").WillReturnRows(rows)
			mock.ExpectQuery(`SELECT id::text FROM users WHERE user_key=`).WithArgs("replacement").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("current-recipient"))
			state, message, diagnostic := "skipped", "", "recipient authorization changed"
			if recipient == "current-recipient" {
				mock.ExpectQuery(`SELECT count\(\*\) FROM .*product_acceptance_action_receipts`).WithArgs("test", "weekly-v1", recipient, int64(1)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
				state, message, diagnostic = "sent", "provider-message", ""
			}
			mock.ExpectExec(`UPDATE product_acceptance_action_receipts SET response=`).WithArgs(state, message, diagnostic, state, state, sqlmock.AnyArg(), "delivery", "alert", "worker", int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
			calls := 0
			sender := testAlertSender(func(_ context.Context, notice AlertNotice) (string, error) {
				calls++
				if notice.RecipientID != "current-recipient" || notice.HasResolved != tc.resolved || notice.HasActive == tc.resolved || notice.Environment != "test" || len(notice.Details) != 1 || notice.Details[0].ReasonCode != "requirement_pmo_unavailable" || notice.Details[0].Resolved != tc.resolved {
					t.Fatalf("wrong operational notice: %+v", notice)
				}
				return "provider-message", nil
			})
			handled, err := NewStore(db).ProcessAlertDelivery(context.Background(), "worker", func() (AlertScope, error) {
				return AlertScope{Environment: "test", PolicyKey: "weekly-v1", AlertRecipientUserKey: "replacement"}, nil
			}, sender)
			if err != nil || !handled || (recipient == "current-recipient" && calls != 1) || (recipient != "current-recipient" && calls != 0) {
				t.Fatalf("recipient recheck: handled=%t calls=%d err=%v", handled, calls, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
