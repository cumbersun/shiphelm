package console

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestAuditPersonAvatars(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE TABLE users (id text primary key, avatar_url text, deleted_at datetime)",
		"CREATE TABLE console_audit_logs (id text primary key, actor_id text, actor_label text, resource_type text, resource_id text, target_label text, after_state blob, created_at datetime)",
		"INSERT INTO users VALUES ('11111111-1111-4111-8111-111111111111','actor.png',NULL), ('22222222-2222-4222-8222-222222222222','target.png',NULL)",
		"INSERT INTO console_audit_logs VALUES ('1','11111111-1111-4111-8111-111111111111','历史姓名','member','22222222-2222-4222-8222-222222222222','历史成员',x'7b7d',NULL), ('2',NULL,'系统','announcement','22222222-2222-4222-8222-222222222222','公告',x'7b7d',NULL)",
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := Store{DB: db}
	page, err := store.Audits(context.Background(), Filters{Page: 1, PageSize: 20})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("list: %v, %v", page, err)
	}
	for _, row := range page.Items {
		detail, err := store.Audit(context.Background(), row.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range []Audit{row, detail} {
			raw, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			if a.ID == "1" && (fields["actorAvatarUrl"] != "actor.png" || fields["targetAvatarUrl"] != "target.png" || a.ActorLabel != "历史姓名") {
				t.Fatal(fields)
			}
			if a.ID == "2" && (fields["actorAvatarUrl"] != nil || fields["targetAvatarUrl"] != nil) {
				t.Fatal(fields)
			}
		}
	}
}
