package logic

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type catalogListModel struct {
	model.QueryViewModel
	filters []model.QueryViewListFilter
	failure error
}

func (m *catalogListModel) List(_ context.Context, filter model.QueryViewListFilter) ([]*model.QueryView, int64, error) {
	m.filters = append(m.filters, filter)
	if m.failure != nil {
		return nil, 0, m.failure
	}
	rows := []*model.QueryView{}
	for i := (filter.Page - 1) * filter.PageSize; i < filter.Page*filter.PageSize && i < 101; i++ {
		rows = append(rows, &model.QueryView{Id: fmt.Sprintf("view-%d", i)})
	}
	return rows, 101, nil
}
func TestQueryViewCatalogIncludesPathsBeyondFirstViewPage(t *testing.T) {
	conn, mock, _ := sqlmock.New()
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	views := &catalogListModel{}
	l := NewQueryViewLogic(ctx, &svc.ServiceContext{DefaultDB: db, Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true}}, ModelStores: svc.ModelStores{QueryViewModel: views}})
	l.managementOnce.Do(func() { l.managementActorValue = queryviews.Actor{ID: "viewer", Admin: true} })
	mock.ExpectQuery("SELECT.*FROM query_view_folders").WillReturnRows(sqlmock.NewRows([]string{"id", "parent_id", "space_id", "scope", "owner_id"}).AddRow("root", "", "space", "personal", "owner").AddRow("child", "root", "space", "personal", "owner"))
	expected := mock.ExpectQuery("SELECT DISTINCT folder_id FROM query_view_settings WHERE view_id IN")
	// Only the last page's visible view lives in the private directory.
	args := make([]driver.Value, 101)
	for i := range args {
		args[i] = fmt.Sprintf("view-%d", i)
	}
	expected.WithArgs(args...).WillReturnRows(sqlmock.NewRows([]string{"folder_id"}).AddRow("child"))
	mock.ExpectQuery("SELECT DISTINCT b.id").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id"}))
	mock.ExpectQuery("SELECT kind,target_id AS id").WillReturnRows(sqlmock.NewRows([]string{"kind", "id"}))
	catalog, err := l.ManagementCatalog("space")
	if err != nil {
		t.Fatal(err)
	}
	if len(views.filters) != 2 || views.filters[1].Page != 2 || views.filters[0].PersonalOwnerID != "viewer" || views.filters[0].ReadableOwnerID != "" {
		t.Fatalf("wrong ACL or pagination: %+v", views.filters)
	}
	if len(catalog.Folders) != 2 || !catalog.Folders[0].DisplayOnly || !catalog.Folders[1].DisplayOnly || catalog.Folders[0].CanMaintain {
		t.Fatalf("lost path or expanded permissions: %+v", catalog.Folders)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestQueryViewCatalogFailsClosedOnViewListError(t *testing.T) {
	want := errors.New("view authorization unavailable")
	views := &catalogListModel{failure: want}
	l := NewQueryViewLogic(context.Background(), &svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true}}, ModelStores: svc.ModelStores{QueryViewModel: views}})
	l.managementOnce.Do(func() { l.managementActorValue = queryviews.Actor{ID: "viewer"} })
	if _, err := l.ManagementCatalog("space"); !errors.Is(err, want) {
		t.Fatalf("got %v", err)
	}
	if len(views.filters) != 1 || views.filters[0].ReadableOwnerID != "viewer" || views.filters[0].PersonalOwnerID != "viewer" {
		t.Fatalf("ordinary user ACL lost: %+v", views.filters)
	}
}
