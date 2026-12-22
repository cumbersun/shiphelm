package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
)

func TestCollaborationAssessmentNotificationTargetUsesStoredReceiveIDType(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	usersModel := model.NewUsersModel(sqlx.NewSqlConnFromDB(db))
	mock.ExpectQuery(`(?is)select .* from "public"\."users" where id = \$1 limit 1`).
		WithArgs("db-user-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_key", "username", "avatar_url", "department", "status",
			"last_login_at", "created_at", "updated_at", "created_by", "updated_by", "deleted_at", "extra",
		}).AddRow(
			"db-user-1", "lark-user-1", "经办人", nil, nil, "ACTIVE",
			nil, time.Now(), time.Now(), nil, nil, nil, `{}`,
		))

	receiveID, receiveIDType, err := resolveCollaborationAssessmentNotificationTarget(
		context.Background(), "db-user-1", usersModel,
	)
	if err != nil {
		t.Fatal(err)
	}
	if receiveID != "lark-user-1" || receiveIDType != "user_id" {
		t.Fatalf("target=(%q,%q), want=(%q,%q)", receiveID, receiveIDType, "lark-user-1", "user_id")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationAssessmentNotificationUsesResolvedReceiveIDType(t *testing.T) {
	client := &fakeLarkOpenAPIMessageSender{}
	if err := sendCollaborationAssessmentNotification(context.Background(), client, "lark-user-1", "user_id", "{}"); err != nil {
		t.Fatal(err)
	}
	if client.receiveID != "lark-user-1" || client.receiveIDType != "user_id" || client.msgType != "interactive" {
		t.Fatalf("destination=(%q,%q,%q)", client.receiveID, client.receiveIDType, client.msgType)
	}
}
func TestCollaborationAssessmentCompletionCardDisplaysTSNotificationForms(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		values []string
		want   string
	}{
		{name: "none", values: []string{review.CollaborationValueNone}, want: "TS 通知形式：不需要"},
		{name: "multiple", values: []string{review.CollaborationValueGroupMessage, review.CollaborationValueAnnouncement}, want: "TS 通知形式：群消息、公告"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decisions := review.CollaborationAIDecisions{TsNotificationForms: review.CollaborationTSDecision{Values: tt.values}}
			raw := collaborationAssessmentCompletionCard("https://example.test", "/project-space/requirements/req-1/work-items/wi-1?spaceId=space-1&cardId=__requirement_quality_review__", "需求", "REQ-1", decisions, false)
			var card struct {
				Elements []struct {
					Text struct {
						Content string `json:"content"`
					} `json:"text"`
				} `json:"elements"`
			}
			if err := json.Unmarshal([]byte(raw), &card); err != nil {
				t.Fatal(err)
			}
			if len(card.Elements) != 1 || !strings.Contains(card.Elements[0].Text.Content, tt.want) {
				t.Fatalf("card content=%q, want substring=%q", card.Elements[0].Text.Content, tt.want)
			}
		})
	}
}
