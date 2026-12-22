package contextrepo

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

func TestActivityCommentBackfillRowDecodesNestedContent(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 9, 1, 8, 30, 0, 0, time.UTC)
	body, err := bson.Marshal(bson.M{
		"id": "comment-1", "updated_at": now,
		"content": bson.M{"raw": "<p>unique marker</p>", "format": "html"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var row activityCommentBackfillRow
	if err := bson.Unmarshal(body, &row); err != nil {
		t.Fatal(err)
	}
	item := row.backfillItem()
	if item.ID != "comment-1" || item.Content != "<p>unique marker</p>" || item.ContentFormat != "html" || !item.UpdatedAt.Equal(now) {
		t.Fatalf("item = %#v", item)
	}
}

func TestActivityCommentContextIndexesMatchBackendOwnershipNames(t *testing.T) {
	t.Parallel()

	models := originalCollectionIndexModels(CollectionActivityComments)
	want := map[string]bool{
		"activity_comment_context_terms_v1": false,
		"activity_comment_context_exact_v1": false,
	}
	for _, model := range models {
		if model.Options == nil || model.Options.Name == nil {
			continue
		}
		if _, tracked := want[*model.Options.Name]; tracked {
			want[*model.Options.Name] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Fatalf("missing shared Activity index name %q", name)
		}
	}
}
