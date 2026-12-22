package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type attachmentNameBugs struct{ model.BugsModel }

func (*attachmentNameBugs) FindOne(context.Context, string) (*model.Bugs, error) {
	return &model.Bugs{Id: "item-1"}, nil
}

// Exercise JSON handlers, business logic and the real SQL model together;
// only the database driver is replaced, including its returned column contract.
func TestAttachmentOriginalFileNameContract(t *testing.T) {
	for _, entity := range []string{"requirement", "bug"} {
		for _, name := range []string{"需求说明（最终版）.md", "report final.PNG", ""} {
			t.Run(entity+"/"+name, func(t *testing.T) {
				db, mock, err := sqlmock.New()
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				service := &svc.ServiceContext{ModelStores: svc.ModelStores{AttachmentsModel: model.NewAttachmentsModel(sqlx.NewSqlConnFromDB(db)), BugsModel: &attachmentNameBugs{}}}
				fileURL := "https://cdn.example.com/material_20260915_080000_123456.md"
				payload := map[string]string{"entityType": entity, "entityId": "item-1", "fileUrl": fileURL}
				if name != "" {
					payload["fileName"] = name
				}
				body, _ := json.Marshal(payload)
				mock.ExpectQuery(`select count\(\*\) from .*attachments`).WithArgs(entity, "item-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
				insert := `insert into "public"."attachments" (id, entity_type, entity_id, file_url, file_name, created_at) values ($1, $2, $3, $4, $5, $6)`
				mock.ExpectExec(regexp.QuoteMeta(insert)).WithArgs(sqlmock.AnyArg(), entity, "item-1", fileURL, name, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
				rec := httptest.NewRecorder()
				CreateAttachmentHandler(service).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/attachments", strings.NewReader(string(body))))
				if rec.Code != http.StatusCreated {
					t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
				}
				var created struct {
					Data map[string]any `json:"data"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
					t.Fatal(err)
				}
				if name != "" && created.Data["fileName"] != name {
					t.Fatalf("create lost original name: %+v", created.Data)
				}
				mock.ExpectQuery(`select count\(\*\) from .*attachments`).WithArgs(entity, "item-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
				query := `select id, entity_type, entity_id, file_url, file_name, created_at from "public"."attachments" where entity_type = $1 and entity_id = $2 order by created_at desc limit $3 offset $4`
				mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(entity, "item-1", 20, 0).WillReturnRows(sqlmock.NewRows([]string{"id", "entity_type", "entity_id", "file_url", "file_name", "created_at"}).AddRow("a", entity, "item-1", fileURL, name, time.Now()))
				rec = httptest.NewRecorder()
				ListAttachmentsHandler(service).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/attachments?entityType="+entity+"&entityId=item-1", nil))
				if rec.Code != http.StatusOK {
					t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
				}
				var list struct {
					Data struct {
						List []map[string]any `json:"list"`
					} `json:"data"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
					t.Fatal(err)
				}
				if len(list.Data.List) != 1 || list.Data.List[0]["fileUrl"] != fileURL {
					t.Fatalf("list changed URL: %+v", list)
				}
				if name != "" && list.Data.List[0]["fileName"] != name {
					t.Fatalf("reload lost original name: %+v", list)
				}
				singleQuery := `select id, entity_type, entity_id, file_url, file_name, created_at from "public"."attachments" where id = $1 limit 1`
				mock.ExpectQuery(regexp.QuoteMeta(singleQuery)).WithArgs("a").WillReturnRows(sqlmock.NewRows([]string{"id", "entity_type", "entity_id", "file_url", "file_name", "created_at"}).AddRow("a", entity, "item-1", fileURL, name, time.Now()))
				stored, err := service.AttachmentsModel.FindOne(context.Background(), "a")
				if err != nil || stored.FileName != name || stored.FileUrl != fileURL {
					t.Fatalf("single attachment metadata: row=%+v err=%v", stored, err)
				}
				if err := mock.ExpectationsWereMet(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
