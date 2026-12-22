package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAgentBugPeopleOptionalEnrichment(t *testing.T) {
	const creator = "00000000-0000-0000-0000-000000000001"
	const assignee = "00000000-0000-0000-0000-000000000002"
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "complete", true: "missing_profile_table"}[fail], func(t *testing.T) {
			raw, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("SELECT id::text AS id.*FROM bugs").WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "assignee_id"}).AddRow("bug", creator, assignee))
			mock.ExpectQuery("SELECT id::text AS id.*FROM users").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "avatar_url", "extra"}).AddRow(creator, "Creator", "creator.png", `{}`).AddRow(assignee, "Assignee", "assignee.png", `{}`))
			q := mock.ExpectQuery("SELECT user_id::text AS user_id.*FROM resource_pool_profiles")
			if fail {
				q.WillReturnError(errors.New("table missing"))
			} else {
				q.WillReturnRows(sqlmock.NewRows([]string{"user_id", "open_id"}).AddRow(creator, "ou_creator").AddRow(assignee, "ou_assignee"))
			}
			items := []types.AgentBugListItem{{ID: "bug", Title: "unchanged", Assignees: []types.AssigneeInfo{{UserId: assignee, UserName: "Original"}}}}
			NewAgentMCPLogic(context.Background(), &svc.ServiceContext{DefaultDB: db}).enrichAgentBugPeople(items)
			item := items[0]
			if item.Title != "unchanged" || item.Assignees[0].UserName != "Original" || item.CreatedByName != "Creator" || item.CreatedByAvatarURL != "creator.png" || len(item.AssigneeProfiles) != 1 || item.AssigneeProfiles[0].AvatarURL != "assignee.png" {
				t.Fatalf("unexpected item: %+v", item)
			}
			if fail && (item.CreatedByLarkOpenID != "" || item.AssigneeProfiles[0].LarkOpenID != "") {
				t.Fatal("missing profile should not yield open ID")
			}
			if !fail && (item.CreatedByLarkOpenID != "ou_creator" || item.AssigneeProfiles[0].LarkOpenID != "ou_assignee") {
				t.Fatal("missing open IDs")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
