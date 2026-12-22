package localconversation

import (
	"context"
	"os"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// A temporary table shadows the product table and is rolled back even on failure.
func TestGeneratedTitlePostgreSQL(t *testing.T) {
	dsn := os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	tx := db.Begin()
	defer tx.Rollback()
	must := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	must(`CREATE TEMP TABLE local_conversations (id text PRIMARY KEY,user_id text,title text,state_version bigint,updated_at timestamptz)`)
	must(`INSERT INTO local_conversations VALUES ('c','u','新会话',1,now())`)
	repo := &sqlRepository{db: tx}
	ctx := context.Background()
	if err := repo.SetGeneratedTitle(ctx, "other", "c", 1, "错误标题"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetGeneratedTitle(ctx, "u", "c", 1, "新增 Git 信息栏"); err != nil {
		t.Fatal(err)
	}
	var title string
	tx.Raw(`SELECT title FROM local_conversations WHERE id='c'`).Scan(&title)
	if title != "新增 Git 信息栏" {
		t.Fatal(title)
	}
	if err := repo.SetGeneratedTitle(ctx, "u", "c", 1, "重复覆盖"); err != nil {
		t.Fatal(err)
	}
	tx.Raw(`SELECT title FROM local_conversations WHERE id='c'`).Scan(&title)
	if title != "新增 Git 信息栏" {
		t.Fatal(title)
	}
	// Even a manual rename back to the placeholder invalidates pending generation.
	must(`UPDATE local_conversations SET title='新会话',state_version=1 WHERE id='c'`)
	manual := "新会话"
	if _, err := repo.PatchConversation(ctx, "u", "c", ConversationPatch{Title: &manual}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetGeneratedTitle(ctx, "u", "c", 1, "迟到标题"); err != nil {
		t.Fatal(err)
	}
	tx.Raw(`SELECT title FROM local_conversations WHERE id='c'`).Scan(&title)
	if title != "新会话" {
		t.Fatal(title)
	}
}
