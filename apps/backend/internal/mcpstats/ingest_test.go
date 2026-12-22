package mcpstats

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestRejectInvalidOutcome(t *testing.T) {
	if (Call{Outcome: "pending_sql"}).Valid() {
		t.Fatal("accepted incomplete event")
	}
}

func TestPostgresIngest(t *testing.T) {
	dsn := os.Getenv("MCP_STATS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.NewString()
	instance := uuid.NewString()
	now := time.Now().UTC().Truncate(time.Millisecond)
	c := Call{CallID: uuid.NewString(), Started: now, User: user, Tool: "codrive.user.me", Client: "cursor", Outcome: "success", Instance: instance}
	old := c
	old.CallID = uuid.NewString()
	old.Started = now.Add(-time.Hour)
	for _, calls := range [][]Call{{c}, {c, old}} {
		if err := Save(context.Background(), db, Batch{Calls: calls}); err != nil {
			t.Fatal(err)
		}
	}
	var n int64
	db.Table("mcp_stat_calls").Where("user_id=?", user).Count(&n)
	if n != 2 {
		t.Fatal(n)
	}
	var first time.Time
	if e := db.Raw("SELECT first_call_at FROM mcp_stat_users WHERE user_id=?", user).Scan(&first).Error; e != nil || !first.Equal(old.Started) {
		t.Fatal(first, e)
	}
	t.Cleanup(func() {
		db.Exec("DELETE FROM mcp_stat_calls WHERE user_id=?", user)
		db.Exec("DELETE FROM mcp_stat_users WHERE user_id=?", user)
	})
}
