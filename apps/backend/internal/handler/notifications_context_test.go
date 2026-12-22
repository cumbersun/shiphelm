package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestNotificationContextBatchHydration(t *testing.T) {
	requirements := &batchRequirementsModel{rows: map[string]*model.Requirements{
		"req": {Id: "req", Title: " 登录改版 ", RequirementNo: " REQ-42 ", ProjectId: sql.NullString{String: "project", Valid: true}},
	}}
	tasks := &batchWorkItemsModel{rows: map[string]*model.WorkItems{
		"task-a": {Id: "task-a", Title: "需求方案设计", RequirementId: "req"},
		"task-b": {Id: "task-b", Title: "开发", RequirementId: "req"},
		"orphan": {Id: "orphan", Title: "旧任务", RequirementId: "missing"},
	}}
	projects := &batchProjectsModel{rows: map[string]*model.Projects{"project": {Id: "project", Name: " 官网项目 "}}}
	bugs := &batchBugsModel{rows: map[string]*model.Bugs{"bug": {Id: "bug", Title: "登录失败", BugNo: "BUG-1", RequirementId: sql.NullString{String: "req", Valid: true}}}}
	s := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, WorkItemsModel: tasks, ProjectsModel: projects, BugsModel: bugs}}
	items := []logic.ActivityMentionInboxItem{{ObjectType: "task", ObjectID: "task-a"}, {ObjectType: "task", ObjectID: "task-b"}, {ObjectType: "task", ObjectID: "orphan"}, {ObjectType: "bug", ObjectID: "bug"}, {ObjectType: "requirement", ObjectID: "req"}, {ObjectType: "task", ObjectID: "hidden"}}
	visible := map[string]bool{}
	for _, item := range items[:5] {
		visible[activityMentionObjectKey(item.ObjectType, item.ObjectID)] = true
	}
	hydration, err := loadActivityMentionHydration(context.Background(), s, items, visible)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items[:2] {
		g := hydrateNotificationGroup(notifications.Group{ObjectType: item.ObjectType, ObjectID: item.ObjectID}, hydration[activityMentionObjectKey(item.ObjectType, item.ObjectID)])
		if g.RequirementTitle != "登录改版" || g.RequirementNo != "REQ-42" || g.ProjectName != "官网项目" || g.ObjectTitle == "" || g.ObjectNo != "" {
			t.Fatalf("unexpected context: %+v", g)
		}
		// List snapshots are BSON; the browser contract is JSON. Both must retain context.
		encoded, err := bson.Marshal(g)
		if err != nil {
			t.Fatal(err)
		}
		var restored notifications.Group
		if err := bson.Unmarshal(encoded, &restored); err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(restored)
		if err != nil {
			t.Fatal(err)
		}
		var response map[string]any
		if err := json.Unmarshal(payload, &response); err != nil {
			t.Fatal(err)
		}
		if response["requirementTitle"] != "登录改版" || response["requirementNo"] != "REQ-42" || response["projectName"] != "官网项目" {
			t.Fatalf("lost context: %s", payload)
		}
	}
	if hydration[activityMentionObjectKey("bug", "bug")].RequirementNo != "REQ-42" || hydration[activityMentionObjectKey("requirement", "req")].ObjectNo != "REQ-42" {
		t.Fatal("lost bug or requirement identity")
	}
	if hydration[activityMentionObjectKey("task", "orphan")].RequirementTitle != "" {
		t.Fatal("invented missing requirement context")
	}
	if _, ok := hydration[activityMentionObjectKey("task", "hidden")]; ok {
		t.Fatal("hydrated invisible object")
	}
	if requirements.findByIDsCalls != 1 || tasks.findByIDsCalls != 1 || projects.findByIDsCalls != 1 || bugs.findByIDsCalls != 1 {
		t.Fatal("context must be loaded once per entity type")
	}
}

func TestNotificationTaskNumbersBatch(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "numbers and null fallback", true: "database error"}[fail], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			hydration := map[string]activityMentionHydration{
				activityMentionObjectKey("task", "a"): {ObjectType: "task", ObjectID: "a"},
				activityMentionObjectKey("task", "b"): {ObjectType: "task", ObjectID: "b"},
				activityMentionObjectKey("bug", "c"):  {ObjectType: "bug", ObjectID: "c", ObjectNo: "BUG-1"},
			}
			query := mock.ExpectQuery(`SELECT id, work_item_no FROM "work_items" WHERE id IN \(\$1,\$2\) AND deleted_at IS NULL`).WithArgs("a", "b")
			if fail {
				query.WillReturnError(errors.New("database unavailable"))
			} else {
				query.WillReturnRows(sqlmock.NewRows([]string{"id", "work_item_no"}).AddRow("a", " WI-12 ").AddRow("b", nil))
			}
			err = hydrateNotificationTaskNumbers(context.Background(), gormDB, hydration)
			if (err != nil) != fail {
				t.Fatalf("unexpected error: %v", err)
			}
			if !fail && (hydration[activityMentionObjectKey("task", "a")].ObjectNo != "WI-12" || hydration[activityMentionObjectKey("task", "b")].ObjectNo != "" || hydration[activityMentionObjectKey("bug", "c")].ObjectNo != "BUG-1") {
				t.Fatalf("unexpected numbers: %+v", hydration)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
