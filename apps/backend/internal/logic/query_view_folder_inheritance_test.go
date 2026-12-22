package logic

import (
	"context"
	"database/sql"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

func TestManagedViewPermissionsIndependentOfFolder(t *testing.T) {
	for _, actor := range []queryviews.Actor{{ID: "owner"}, {ID: "editor"}, {ID: "manager", ManagedSpaces: []string{"space"}}, {ID: "system", Admin: true}} {
		t.Run(actor.ID, func(t *testing.T) {
			db, mock, _ := sqlmock.New()
			defer db.Close()
			orm, _ := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
			l := NewQueryViewLogic(context.Background(), &svc.ServiceContext{DefaultDB: orm})
			l.managementOnce.Do(func() { l.managementActorValue = actor })
			mock.ExpectQuery("SELECT.*query_view_settings").WillReturnRows(sqlmock.NewRows([]string{"folder_id", "settings"}).AddRow("folder", `{}`))
			settings, p, err := l.managedPermissions(&model.QueryView{Id: "view", Scope: "personal", CreatedBy: "owner"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			owner := actor.ID == "owner"
			if settings.Ownership != "personal" || p == nil || p.CanEdit != owner || p.CanEditInfo != owner || !p.CanCopy {
				t.Fatalf("view ACL overwritten: %+v %+v", settings, p)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPersonalViewExplicitCollaboratorCanEditViewInfo(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	orm, _ := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	l := NewQueryViewLogic(context.Background(), &svc.ServiceContext{DefaultDB: orm})
	l.managementOnce.Do(func() { l.managementActorValue = queryviews.Actor{ID: "editor"} })
	mock.ExpectQuery("SELECT.*query_view_settings").WillReturnRows(sqlmock.NewRows([]string{"folder_id", "settings"}).AddRow("folder", `{}`))
	_, permissions, err := l.managedPermissions(&model.QueryView{Id: "view", Scope: "personal", CreatedBy: "owner"}, []*model.QueryViewMembers{{Permission: "write", UserId: sql.NullString{String: "editor", Valid: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if !permissions.CanEdit || !permissions.CanEditInfo || permissions.CanDelete || !permissions.CanChangeVisibility {
		t.Fatalf("unexpected personal collaborator permissions: %+v", permissions)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestUnfiledViewPermissionsFollowViewRoles(t *testing.T) {
	for _, scope := range []string{"space", "personal"} {
		for _, role := range []string{"owner", "collaborator", "reader", "admin"} {
			t.Run(scope+"/"+role, func(t *testing.T) {
				db, mock, err := sqlmock.New()
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				orm, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
				if err != nil {
					t.Fatal(err)
				}
				l := NewQueryViewLogic(context.Background(), &svc.ServiceContext{DefaultDB: orm})
				l.managementOnce.Do(func() { l.managementActorValue = queryviews.Actor{ID: role, Admin: role == "admin"} })
				mock.ExpectQuery("SELECT.*query_view_settings").WillReturnRows(sqlmock.NewRows([]string{"folder_id", "settings"}))
				members := []*model.QueryViewMembers{{Permission: "write", UserId: sql.NullString{String: "collaborator", Valid: true}}}
				settings, p, err := l.managedPermissions(&model.QueryView{Id: "view", Scope: scope, CreatedBy: "owner"}, members)
				if err != nil {
					t.Fatal(err)
				}
				maintain := role == "owner" || (role == "admin" && scope == "space")
				if p == nil || p.CanEditInfo != (maintain || role == "collaborator") || p.CanDelete != maintain || p.CanChangeVisibility != (maintain || role == "collaborator") || p.CanEdit != (maintain || role == "collaborator") || settings.FolderID != "" || !p.CanCopy {
					t.Fatalf("unfiled view bypasses role matrix: %+v", p)
				}
				if err := mock.ExpectationsWereMet(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
