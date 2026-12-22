package console

import (
	"context"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"testing"
)

func TestRecordAuthorsResolveCreatorAndLastEditor(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"CREATE TABLE users(id text,username text,user_key text,avatar_url text)", "INSERT INTO users VALUES('a','创建者','creator','a.png'),('b','修改者','editor','b.png')"} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	records := []RecordAuthors{{CreatedBy: "a", UpdatedBy: "b"}, {CreatedBy: "gone"}}
	if err := LoadRecordAuthors(context.Background(), db, []*RecordAuthors{&records[0], &records[1]}); err != nil {
		t.Fatal(err)
	}
	if records[0].CreatedUser.Name != "创建者" || records[0].UpdatedUser.Name != "修改者" || records[0].UpdatedUser.AvatarURL != "b.png" || records[1].CreatedUser != nil || records[1].UpdatedUser != nil {
		t.Fatalf("wrong author mapping: %+v", records)
	}
}
