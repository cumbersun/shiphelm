package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type deletePermissionSkills struct {
	model.SkillsModel
	visibility string
}

func (m *deletePermissionSkills) FindOne(context.Context, string) (*model.Skills, error) {
	return &model.Skills{Id: "s1", Visibility: sql.NullString{String: m.visibility, Valid: true}, CreatedBy: sql.NullString{String: "u1", Valid: true}}, nil
}

type deletePermissionGrants struct {
	model.SkillGrantsModel
	called bool
}

func (m *deletePermissionGrants) DeleteBySkillID(context.Context, string) error {
	m.called = true
	return nil
}

func TestDeleteSkillPermission(t *testing.T) {
	for _, tc := range []struct {
		name, visibility       string
		system, space, allowed bool
	}{
		{"public creator", "PUBLIC", false, false, false},
		{"public space admin creator", "PUBLIC", false, true, false},
		{"public system admin", "PUBLIC", true, false, true},
		{"private creator", "PRIVATE", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			if tc.allowed {
				for _, table := range []string{"requirement_template_node_skills", "skills"} {
					mock.ExpectBegin()
					mock.ExpectExec(`UPDATE "` + table + `"`).WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectCommit()
				}
			}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "u1")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.system, "is_space_admin": tc.space})
			grants := &deletePermissionGrants{}
			l := NewLifecycleAPILogic(ctx, &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{SkillsModel: &deletePermissionSkills{visibility: tc.visibility}, SkillGrantsModel: grants}})
			_, err = l.DeleteSpaceSkill("", "s1")
			if tc.allowed && err != nil {
				t.Fatal(err)
			}
			if !tc.allowed && !errors.Is(err, ErrPermSkillModify) {
				t.Fatalf("want permission rejection, got %v", err)
			}
			if grants.called != tc.allowed {
				t.Fatalf("grants deleted=%v want=%v", grants.called, tc.allowed)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
