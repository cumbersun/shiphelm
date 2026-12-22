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

func TestWorkbenchPeopleEnrichmentAndProfileFailure(t *testing.T) {
	const self = "00000000-0000-0000-0000-000000000001"
	const pd = "00000000-0000-0000-0000-000000000002"
	const creator = "00000000-0000-0000-0000-000000000003"
	for _, profileFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "complete", true: "profile_unavailable"}[profileFails], func(t *testing.T) {
			raw, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("SELECT id::text AS id.*FROM requirements").WillReturnRows(sqlmock.NewRows([]string{"id", "user_id"}).AddRow("req", pd))
			mock.ExpectQuery("SELECT id::text AS id.*FROM bugs").WillReturnRows(sqlmock.NewRows([]string{"id", "user_id"}).AddRow("bug", creator))
			mock.ExpectQuery("SELECT id::text AS id.*FROM users").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "avatar_url", "extra"}).AddRow(self, "Self", "self.png", `{}`).AddRow(pd, "PD", "pd.png", `{"feishu_open_id":"ou_fallback"}`).AddRow(creator, "Creator", "creator.png", `{}`))
			q := mock.ExpectQuery("SELECT user_id::text AS user_id.*to_jsonb\\(p\\).*FROM resource_pool_profiles")
			if profileFails {
				q.WillReturnError(errors.New("optional table unavailable"))
			} else {
				q.WillReturnRows(sqlmock.NewRows([]string{"user_id", "open_id"}).AddRow(pd, "ou_pd").AddRow(creator, "not-an-open-id"))
			}
			board := &types.AgentWorkbenchBoardResponse{Columns: []types.AgentWorkbenchColumn{{Rows: []types.AgentWorkbenchRow{{Requirement: &types.AgentRefView{ID: "req"}, BugID: "bug", Title: "unchanged"}}}}}
			NewAgentMCPLogic(context.Background(), &svc.ServiceContext{DefaultDB: db}).enrichWorkbenchPeople(board, self)
			row := board.Columns[0].Rows[0]
			if board.CurrentUser == nil || board.CurrentUser.AvatarURL != "self.png" || row.PD == nil || row.PD.AvatarURL != "pd.png" || row.BugCreator == nil || row.BugCreator.AvatarURL != "creator.png" || row.Title != "unchanged" {
				t.Fatalf("unexpected enrichment: %+v %+v", board.CurrentUser, row)
			}
			want := "ou_pd"
			if profileFails {
				want = "ou_fallback"
			}
			if row.PD.LarkOpenID != want || row.BugCreator.LarkOpenID != "" {
				t.Fatalf("invalid open IDs: %+v %+v", row.PD, row.BugCreator)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWorkbenchPeopleNilDatabaseAndInvalidOpenID(t *testing.T) {
	board := &types.AgentWorkbenchBoardResponse{Columns: []types.AgentWorkbenchColumn{{Rows: []types.AgentWorkbenchRow{{Title: "original"}}}}}
	NewAgentMCPLogic(context.Background(), &svc.ServiceContext{}).enrichWorkbenchPeople(board, "self")
	if board.Columns[0].Rows[0].Title != "original" || board.CurrentUser != nil {
		t.Fatal("original result changed")
	}
	for _, id := range []string{"", "ou_", "union_id", " user "} {
		if workbenchValidOpenID(id) != "" {
			t.Fatalf("accepted %q", id)
		}
	}
}
