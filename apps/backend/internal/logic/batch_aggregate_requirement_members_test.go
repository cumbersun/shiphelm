package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBuildMembersFromParticipantsSkipsWatchers(t *testing.T) {
	const requirementID = "req-1"
	pmo := &model.Roles{Id: "role-pmo", RoleKey: "PMO", Name: "PMO", SortOrder: 1}
	pd := &model.Roles{Id: "role-pd", RoleKey: "PD", Name: "PD", SortOrder: 2}
	users := map[string]*model.Users{
		"pmo-owner":       {Id: "pmo-owner", Username: "owner"},
		"pmo-participant": {Id: "pmo-participant", Username: "participant"},
		"pmo-blank":       {Id: "pmo-blank", Username: "blank-type"},
		"pmo-watcher":     {Id: "pmo-watcher", Username: "watcher"},
		"pd-watcher":      {Id: "pd-watcher", Username: "pd-watcher"},
	}
	participants := []*model.RequirementParticipants{
		{Id: "1", RequirementId: requirementID, UserId: "pmo-owner", RoleId: pmo.Id, MemberType: "OWNER"},
		{Id: "2", RequirementId: requirementID, UserId: "pmo-participant", RoleId: pmo.Id, MemberType: "PARTICIPANT"},
		{Id: "3", RequirementId: requirementID, UserId: "pmo-blank", RoleId: pmo.Id, MemberType: ""},
		{Id: "4", RequirementId: requirementID, UserId: "pmo-watcher", RoleId: pmo.Id, MemberType: "WATCHER"},
		{Id: "5", RequirementId: requirementID, UserId: "pd-watcher", RoleId: pd.Id, MemberType: "watcher"},
		{Id: "6", RequirementId: "other-req", UserId: "pmo-participant", RoleId: pmo.Id, MemberType: "PARTICIPANT"},
		{Id: "7", RequirementId: requirementID, UserId: "pmo-watcher", RoleId: pd.Id, MemberType: "WATCHER"},
		{Id: "8", RequirementId: "other-req", UserId: "pmo-owner", RoleId: pmo.Id, MemberType: "WATCHER"},
	}

	logic := &BatchAPILogic{}
	item := logic.assembleRequirementList(&model.Requirements{Id: requirementID}, users, map[string]*model.Roles{pmo.Id: pmo, pd.Id: pd}, nil, participants, nil, nil, nil, nil, nil)
	members := item.Members

	pmoGroup := findRoleGroup(members, "PMO")
	if pmoGroup == nil {
		t.Fatalf("missing PMO group: %#v", members)
	}
	got := userIDs(pmoGroup)
	want := []string{"pmo-blank", "pmo-owner", "pmo-participant"}
	if len(got) != len(want) {
		t.Fatalf("PMO users = %#v, want %#v", got, want)
	}
	for i, userID := range want {
		if got[i] != userID {
			t.Fatalf("PMO users = %#v, want %#v", got, want)
		}
	}
	if findRoleGroup(members, "PD") != nil {
		t.Fatalf("PD group should be omitted when it only has watchers: %#v", members)
	}
	watchers := []any{
		map[string]any{"id": "pmo-watcher", "username": "watcher"},
		map[string]any{"id": "pd-watcher", "username": "pd-watcher"},
	}
	payload, err := toMap(item)
	if err != nil || !reflect.DeepEqual(payload["watchers"], watchers) {
		t.Fatalf("watchers = %#v, want %#v, err=%v", payload["watchers"], watchers, err)
	}
	empty, err := toMap(logic.assembleRequirementList(&model.Requirements{Id: "req-empty"}, nil, nil, nil, participants, nil, nil, nil, nil, nil))
	if err != nil || !reflect.DeepEqual(empty["watchers"], []any{}) {
		t.Fatalf("empty watchers = %#v, err=%v", empty["watchers"], err)
	}
}

func findRoleGroup(groups []types.LifecycleProjectRoleGroup, roleKey string) *types.LifecycleProjectRoleGroup {
	for i := range groups {
		if groups[i].RoleKey == roleKey {
			return &groups[i]
		}
	}
	return nil
}

func userIDs(group *types.LifecycleProjectRoleGroup) []string {
	ids := make([]string, 0, len(group.Users))
	for _, user := range group.Users {
		ids = append(ids, user.UserID)
	}
	return ids
}

func TestRequirementListInformationFieldsContract(t *testing.T) {
	for _, populated := range []bool{false, true} {
		row := &model.Requirements{Id: "req-list"}
		want := map[string]any{"infoReviewRequirementType": nil, "infoReviewComplexity": nil, "infoReviewClientTypes": []any{}}
		if populated {
			row.InfoReviewRequirementType = sql.NullString{String: "其它", Valid: true}
			row.InfoReviewComplexity = sql.NullString{String: "L3", Valid: true}
			row.InfoReviewClientTypes = []string{"web", "BE"}
			want = map[string]any{"infoReviewRequirementType": "其它", "infoReviewComplexity": "L3", "infoReviewClientTypes": []any{"web", "BE"}}
		}
		item := (&BatchAPILogic{}).assembleRequirementList(row, nil, nil, nil, nil, nil, nil, nil, nil, nil)
		encoded, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(encoded, &got); err != nil {
			t.Fatal(err)
		}
		for key, value := range want {
			if !reflect.DeepEqual(got[key], value) {
				t.Errorf("populated=%v %s=%v want=%v", populated, key, got[key], value)
			}
		}
	}
}

func TestRequirementReviewResultsBatchBoundary(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	l := &BatchAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: db}}
	empty, err := l.loadRequirementReviewResults(context.Background(), nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty batch=%v err=%v", empty, err)
	}
	mock.ExpectQuery(`SELECT r.id, req_review_result.value AS review_result FROM requirements AS r LEFT JOIN LATERAL`).
		WithArgs("req-one", "req-two").WillReturnRows(sqlmock.NewRows([]string{"id", "review_result"}).AddRow("req-one", "passed").AddRow("req-two", "failed"))
	got, err := l.loadRequirementReviewResults(context.Background(), []string{"req-one", "req-two"})
	if err != nil || !reflect.DeepEqual(got, map[string]string{"req-one": "passed", "req-two": "failed"}) {
		t.Fatalf("batch=%v err=%v", got, err)
	}
	expected := errors.New("query unavailable")
	mock.ExpectQuery(`SELECT r.id, req_review_result.value`).WithArgs("req-one").WillReturnError(expected)
	if _, err := l.loadRequirementReviewResults(context.Background(), []string{"req-one"}); !errors.Is(err, expected) {
		t.Fatalf("must propagate read error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
