package logic

import (
	"context"
	"database/sql"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

type performanceListModel struct{ model.QueryViewModel }

func (*performanceListModel) List(context.Context, model.QueryViewListFilter) ([]*model.QueryView, int64, error) {
	return nil, 0, nil
}

type performancePinsModel struct {
	model.QueryViewPinsModel
	calls int
}

func (m *performancePinsModel) ListPinnedViews(context.Context, string) ([]*model.QueryViewPinWithView, error) {
	m.calls++
	return nil, errors.New("pins reached")
}

func TestListOmitPinnedIsOptIn(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	for _, omit := range []bool{false, true} {
		pins := &performancePinsModel{}
		l := NewQueryViewLogic(ctx, &svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true}}, ModelStores: svc.ModelStores{QueryViewModel: &performanceListModel{}, QueryViewPinsModel: pins}})
		response, err := l.List(&ListQueryViewsRequest{Entity: "requirement", SpaceID: "space", Page: 2, OmitPinned: omit})
		if omit {
			if err != nil || pins.calls != 0 || response.PinnedViews == nil {
				t.Fatalf("opt-out: %+v %v calls=%d", response, err, pins.calls)
			}
		} else if err == nil || pins.calls != 1 {
			t.Fatalf("default must preserve pins: %v calls=%d", err, pins.calls)
		}
	}
}

func TestListBatchPermissionsMatchIndividualReads(t *testing.T) {
	conn, mock, _ := sqlmock.New()
	defer conn.Close()
	db, _ := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	for _, actor := range []queryviews.Actor{{ID: "owner"}, {ID: "editor"}, {ID: "reader"}, {ID: "admin", Admin: true}, {ID: "pmo", Managed: []string{"biz"}}, {ID: "space-admin", ManagedSpaces: []string{"space"}}} {
		l := NewQueryViewLogic(context.Background(), &svc.ServiceContext{DefaultDB: db, Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true}}})
		l.managementOnce.Do(func() { l.managementActorValue = actor })
		mock.ExpectQuery("SELECT.*query_view_settings.*IN").WillReturnRows(sqlmock.NewRows([]string{"view_id", "folder_id", "settings", "revision"}).AddRow("view", "personal", `{}`, 4).AddRow("space-view", "space-folder", `{}`, 1))
		mock.ExpectQuery("SELECT.*FROM query_view_folders").WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "business_id", "scope", "owner_id", "read_user_ids", "write_user_ids"}).AddRow("personal", "space", "biz", "personal", "owner", `["reader"]`, `["editor"]`).AddRow("space-folder", "space", "biz", "space", "", `[]`, `[]`))
		if err := l.preloadListManagement([]string{"view", "space-view", "legacy"}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"view", "space-view", "legacy"} {
			row := &model.QueryView{Id: id, CreatedBy: "editor", SpaceId: sql.NullString{String: "space", Valid: true}}
			_, p, err := l.managedPermissions(row, nil)
			if err != nil {
				t.Fatal(err)
			}
			wantEdit := actor.ID == "editor" || actor.Admin
			if p == nil || p.CanEdit != wantEdit || p.CanEditInfo != wantEdit || !p.CanCopy {
				t.Fatalf("%s %s: view ACL overwritten: %+v", actor.ID, id, p)
			}
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListBatchKeepsPinnedViewsOutsideCurrentPageReadable(t *testing.T) {
	conn, mock, _ := sqlmock.New()
	defer conn.Close()
	db, _ := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	l := NewQueryViewLogic(context.Background(), &svc.ServiceContext{DefaultDB: db, Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true}}})
	l.managementOnce.Do(func() { l.managementActorValue = queryviews.Actor{ID: "owner"} })
	l.listManagement = &queryViewListManagement{settings: map[string]queryviews.Settings{"page-view": {FolderID: "page-folder"}}, folders: map[string]queryviews.Folder{}}
	mock.ExpectQuery("SELECT.*query_view_settings").WillReturnRows(sqlmock.NewRows([]string{"folder_id", "settings", "revision"}).AddRow("pin-folder", `{}`, 5))
	settings, p, err := l.managedPermissions(&model.QueryView{Id: "pinned"}, nil)
	if err != nil || settings.Revision != 5 || p == nil || !p.CanCopy {
		t.Fatalf("pinned view changed: %+v %+v %v", settings, p, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
