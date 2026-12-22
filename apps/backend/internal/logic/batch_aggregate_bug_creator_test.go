package logic

import (
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
)

func TestAssembleBugListIncludesCreatorAvatar(t *testing.T) {
	bug := &model.Bugs{
		Id:        "bug-1",
		CreatedBy: sql.NullString{String: "user-1", Valid: true},
	}
	creator := &model.Users{
		Id:        "user-1",
		Username:  "创建人",
		AvatarURL: sql.NullString{String: "https://example.com/creator.png", Valid: true},
	}

	item := (&BatchAPILogic{}).assembleBugList(
		bug,
		nil,
		nil,
		map[string]*model.Users{creator.Id: creator},
		nil,
		nil,
		nil,
		nil,
		nil,
	)

	if item.CreatedByAvatarURL != creator.AvatarURL.String {
		t.Fatalf("creator avatar = %q, want %q", item.CreatedByAvatarURL, creator.AvatarURL.String)
	}
}
