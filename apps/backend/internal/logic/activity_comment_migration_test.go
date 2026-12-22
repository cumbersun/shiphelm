package logic

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

func TestValidateActivityCommentMigrationRequest(t *testing.T) {
	objectID := uuid.NewString()
	tests := []struct {
		name    string
		req     *types.ActivityCommentMigrationRequest
		wantErr string
	}{
		{name: "full", req: &types.ActivityCommentMigrationRequest{MigrateAll: true}},
		{name: "requirement", req: &types.ActivityCommentMigrationRequest{ObjectType: "requirement", ObjectID: objectID}},
		{name: "bug", req: &types.ActivityCommentMigrationRequest{ObjectType: "bug", ObjectID: objectID}},
		{name: "missing explicit scope", req: &types.ActivityCommentMigrationRequest{}, wantErr: "objectType and objectId are required"},
		{name: "mixed full and single", req: &types.ActivityCommentMigrationRequest{MigrateAll: true, ObjectType: "bug", ObjectID: objectID}, wantErr: "cannot be combined"},
		{name: "project rejected", req: &types.ActivityCommentMigrationRequest{ObjectType: "project", ObjectID: objectID}, wantErr: "requirement or bug"},
		{name: "invalid id", req: &types.ActivityCommentMigrationRequest{ObjectType: "bug", ObjectID: "not-a-uuid"}, wantErr: "must be a UUID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateActivityCommentMigrationRequest(tt.req)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestBuildActivityCommentMigrationDocument(t *testing.T) {
	createdAt := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(time.Hour)
	deletedAt := updatedAt.Add(time.Hour)
	authorID := uuid.NewString()
	mentionID := uuid.NewString()
	missingMentionID := uuid.NewString()
	parentID := uuid.NewString()
	row := activityCommentMigrationRow{
		ID: uuid.NewString(), EntityType: "bug", EntityID: uuid.NewString(),
		ParentID: sql.NullString{String: parentID, Valid: true},
		Content:  "# 原样内容", MentionedUserIDs: pq.StringArray{mentionID, missingMentionID},
		CreatedBy: authorID, UpdatedBy: sql.NullString{String: authorID, Valid: true},
		CreatedAt: createdAt, UpdatedAt: updatedAt, DeletedAt: sql.NullTime{Time: deletedAt, Valid: true},
	}
	users := map[string]*model.Users{
		authorID:  {Id: authorID, Username: "作者", DeletedAt: sql.NullTime{Time: deletedAt, Valid: true}},
		mentionID: {Id: mentionID, Username: "成员"},
	}

	doc := buildActivityCommentMigrationDocument(row, users)
	if doc.ID != row.ID || doc.ObjectType != "bug" || doc.ObjectID != row.EntityID {
		t.Fatalf("identity fields not preserved: %+v", doc)
	}
	if doc.ItemType != types.ActivityItemTypeReply || doc.ParentItemType != types.ActivityItemTypeComment || doc.ParentItemID != parentID {
		t.Fatalf("reply mapping is incorrect: %+v", doc)
	}
	if doc.Content.Format != "plain" || doc.Content.Raw != row.Content {
		t.Fatalf("content was not preserved: %+v", doc.Content)
	}
	if doc.Author.Name != "作者" || len(doc.Mentions) != 2 || doc.Mentions[0].Username != "成员" || doc.Mentions[1].Username != "已注销用户" {
		t.Fatalf("user snapshots are incorrect: author=%+v mentions=%+v", doc.Author, doc.Mentions)
	}
	if doc.DeletedAt == nil || !doc.DeletedAt.Equal(deletedAt) || !doc.Edited || doc.UpdatedBy != authorID {
		t.Fatalf("historical state is incorrect: %+v", doc)
	}
	if doc.Sequence != createdAt.UnixMilli() {
		t.Fatalf("sequence = %d, want %d", doc.Sequence, createdAt.UnixMilli())
	}
}

func TestBuildActivityCommentMigrationDocumentMissingAuthor(t *testing.T) {
	createdAt := time.Now().UTC()
	authorID := uuid.NewString()
	doc := buildActivityCommentMigrationDocument(activityCommentMigrationRow{
		ID: uuid.NewString(), EntityType: "requirement", EntityID: uuid.NewString(),
		CreatedBy: authorID, CreatedAt: createdAt, UpdatedAt: createdAt,
	}, map[string]*model.Users{})
	if doc.Author.ID != authorID || doc.Author.Name != "已注销用户" {
		t.Fatalf("missing author fallback = %+v", doc.Author)
	}
	if doc.ItemType != types.ActivityItemTypeComment || doc.ParentItemID != "" {
		t.Fatalf("top-level mapping is incorrect: %+v", doc)
	}
}
