package logic

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAcceptanceMissionTimelineNavigationPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_NAVIGATION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated navigation database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_navigation_") {
		t.Fatal("dedicated fixture required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	active, deleted, missing, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := tx.Exec(`INSERT INTO missions(id,space_id,mission_no,title,status,task_type,created_at,updated_at,deleted_at)VALUES(?,?,'NAV-1','review','pending','acceptance',now(),now(),NULL),(?,?,'NAV-2','review','pending','acceptance',now(),now(),?)`, active, space, deleted, space, time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	service := &ActivityLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: tx}}
	events := []activityEventDocument{}
	for _, id := range []string{active, deleted, missing, active} {
		events = append(events, activityEventDocument{ObjectType: "requirement", ObjectID: uuid.NewString(), DetailTarget: map[string]any{"targetType": "relation", "objectType": "mission", "objectId": id, "spaceId": "old-space"}, Detail: &ActivityEventDetailInput{}})
	}
	service.hydrateActivityDetailTargetSpaces(events)
	for _, index := range []int{0, 3} {
		if events[index].DetailTarget["spaceId"] != space || events[index].DetailTarget["deleted"] == true {
			t.Fatal("current mission navigation lost", events[index])
		}
	}
	for _, index := range []int{1, 2} {
		if events[index].DetailTarget["deleted"] != true || events[index].DetailTarget["spaceId"] != "" {
			t.Fatal("unavailable mission navigable", events[index])
		}
	}
	// A real SQL failure strips stale navigation without pretending the task was
	// deleted. The outer transaction rolls back this test-only rename.
	if err := tx.Exec(`ALTER TABLE missions RENAME TO acceptance_test_hidden_missions`).Error; err != nil {
		t.Fatal(err)
	}
	service.hydrateActivityDetailTargetSpaces(events[:1])
	if _, ok := events[0].DetailTarget["spaceId"]; ok {
		t.Fatal("SQL failure trusted historical space", events[0])
	}
	if _, ok := events[0].DetailTarget["deleted"]; ok {
		t.Fatal("SQL failure became deletion", events[0])
	}
}
