package logic

import (
	"context"
	"database/sql/driver"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSyncParticipantsEmptySlotsAndRoleValidation(t *testing.T) {
	for _, tc := range []struct {
		name           string
		users          []string
		memberType     string
		lookup         bool
		roleID         string
		dbErr          error
		wantErr        bool
		removeExisting bool
	}{
		{name: "empty deleted role", memberType: "PARTICIPANT"},
		{name: "whitespace users", users: []string{"", " ", "\t"}, memberType: "PARTICIPANT"},
		{name: "empty owner", memberType: "OWNER"},
		{name: "cleared slot still removes old participant", memberType: "PARTICIPANT", removeExisting: true},
		{name: "watcher remains unmanaged", users: []string{"11111111-1111-4111-8111-111111111111"}, memberType: "WATCHER"},
		{name: "assigned missing role rejected", users: []string{"11111111-1111-4111-8111-111111111111"}, memberType: "PARTICIPANT", lookup: true, wantErr: true},
		{name: "role database failure propagated", users: []string{"11111111-1111-4111-8111-111111111111"}, memberType: "OWNER", lookup: true, dbErr: errors.New("role lookup failed"), wantErr: true},
		{name: "assigned owner preserved", users: []string{" ", " 11111111-1111-4111-8111-111111111111 "}, memberType: "OWNER", lookup: true, roleID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			rows := sqlmock.NewRows([]string{"id", "user_id", "role_id", "member_type", "deleted_at"})
			// Watchers are always retained; assigned owners must not be removed/reinserted.
			rows.AddRow("watcher", "watcher-user", "watcher-role", "WATCHER", nil)
			if tc.removeExisting {
				rows.AddRow("removed-participant", "former-user", "former-role", "PARTICIPANT", nil)
			}
			if tc.roleID != "" {
				rows.AddRow("owner", "11111111-1111-4111-8111-111111111111", tc.roleID, "OWNER", nil)
			}
			mock.ExpectQuery(`SELECT id, user_id, role_id, .* FROM requirement_participants WHERE requirement_id =`).WithArgs("req-empty-slot").WillReturnRows(rows)
			if tc.lookup {
				q := mock.ExpectQuery(`SELECT id FROM roles WHERE role_key =`).WithArgs("OLD_ROLE")
				if tc.dbErr != nil {
					q.WillReturnError(tc.dbErr)
				} else {
					roles := sqlmock.NewRows([]string{"id"})
					if tc.roleID != "" {
						roles.AddRow(tc.roleID)
					}
					q.WillReturnRows(roles)
				}
			}
			if tc.removeExisting {
				mock.ExpectExec(`UPDATE requirement_participants SET deleted_at =`).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "removed-participant").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			err = syncParticipantsTable(&svc.ServiceContext{DefaultDB: db}, context.Background(), "req-empty-slot", []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "OLD_ROLE", MemberType: tc.memberType, Users: tc.users}})
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.dbErr != nil && !errors.Is(err, tc.dbErr) {
				t.Fatalf("database error lost: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type emptySlotRequirementStore struct {
	model.RequirementsModel
	row *model.Requirements
}

func (s emptySlotRequirementStore) FindOne(context.Context, string) (*model.Requirements, error) {
	return s.row, nil
}
func (s emptySlotRequirementStore) SyncReleasedDate(context.Context, string, []string) error {
	return nil
}

type preservedEmptySlotExtra struct{}

func (preservedEmptySlotExtra) Match(v driver.Value) bool {
	raw, ok := v.(string)
	if !ok {
		return false
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(raw, &extra); err != nil {
		return false
	}
	return len(extra.EnabledRoleKeys) == 2 && extra.EnabledRoleKeys[0] == "PD" && extra.EnabledRoleKeys[1] == "OLD_ROLE" && hasRequirementMemberGroup(extra.Members, "OLD_ROLE", "PARTICIPANT", nil)
}

func TestOrdinaryTaskTitleEditWithEmptyDeletedRoleSlot(t *testing.T) {
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	req := "11111111-1111-4111-8111-111111111111"
	row := &model.Requirements{Id: req, Status: "ACTIVE", Extra: `{"lifecycle":{"enabledRoleKeys":["PD","OLD_ROLE"],"members":[{"roleKey":"OLD_ROLE","memberType":"PARTICIPANT","users":[]}]}}`}
	work := &patchScheduleWorkItemStore{row: &model.WorkItems{Id: "task-audit", RequirementId: req, RequirementNodeId: "node-audit", WorkItemType: "requirement", Title: "原任务标题", Status: "pending"}}
	service := &svc.ServiceContext{DefaultDB: db}
	service.RequirementsModel = emptySlotRequirementStore{row: row}
	service.WorkItemsModel = work
	service.RequirementNodesModel = manualTypeNodeStore{node: &model.RequirementNodes{NodeCode: "implementation"}}
	mock.ExpectQuery(`SELECT wi.assignee_user_id as user_id`).WithArgs(req).WillReturnRows(sqlmock.NewRows([]string{"user_id", "node_code", "role_key"}))
	mock.ExpectQuery(`SELECT DISTINCT upper`).WithArgs(req).WillReturnRows(sqlmock.NewRows([]string{"role_key"}))
	mock.ExpectQuery(`(?is)SELECT upper\(trim\(r\.role_key\)\) AS role_key, rn\.skip_task_generation\s+FROM requirement_nodes rn`).WithArgs(req).WillReturnRows(sqlmock.NewRows([]string{"role_key", "skip_task_generation"}))
	mock.ExpectQuery(`SELECT rp.user_id,r.role_key,rp.member_type`).WithArgs(req).WillReturnRows(sqlmock.NewRows([]string{"user_id", "role_key", "member_type"}))
	mock.ExpectExec(`UPDATE requirements SET extra`).WithArgs(preservedEmptySlotExtra{}, sqlmock.AnyArg(), req).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT id, user_id, role_id, .* FROM requirement_participants WHERE requirement_id =`).WithArgs(req).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "role_id", "member_type", "deleted_at"}))

	title := "修改后的普通任务标题"
	saved, err := NewWorkItemService(context.Background(), service).patchRow(work.row.Id, &types.PatchWorkItemRequest{Title: &title})
	if pending := mock.ExpectationsWereMet(); pending != nil {
		t.Fatal(pending)
	}
	if err != nil {
		t.Fatalf("ordinary task title edit rejected by empty deleted role slot: %v", err)
	}
	if work.row.Title != title {
		t.Fatalf("title was not persisted: %#v", work.row)
	}
	if saved.Title != title || saved.Status != "pending" || saved.RequirementId != req {
		t.Fatalf("unexpected saved task: %#v", saved)
	}
}
