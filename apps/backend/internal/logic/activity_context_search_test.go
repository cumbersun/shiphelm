package logic

import (
	"slices"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"
	contextsearch "gateai_aicp/packages/context-search"
)

func TestActivityCommentContextSearchIndexesCommentAndReplyOnly(t *testing.T) {
	t.Parallel()

	updatedAt := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	for _, itemType := range []string{types.ActivityItemTypeComment, types.ActivityItemTypeReply} {
		doc := activityCommentDocument{
			ItemType:  itemType,
			Content:   activityContentDocument{Format: types.ActivityContentFormatHTML, Raw: "<p>marker MCPPROD_20260901_COMMENT_001</p>"},
			UpdatedAt: updatedAt,
		}
		search := activityCommentContextSearch(doc)
		if search == nil {
			t.Fatalf("%s derivative = nil", itemType)
		}
		if search.Version != contextsearch.TokenizerVersion || search.ExactVersion != contextsearch.ExactExtractorVersion {
			t.Fatalf("%s derivative versions = %+v", itemType, search)
		}
		if !search.SourceUpdatedAt.Equal(updatedAt) || !strings.Contains(search.Terms, "mcpprod_20260901_comment_001") {
			t.Fatalf("%s derivative = %+v", itemType, search)
		}
		if !slices.Contains(search.ExactTerms, "mcpprod_20260901_comment_001") {
			t.Fatalf("%s exact terms = %#v", itemType, search.ExactTerms)
		}
	}

	topic := activityCommentContextSearch(activityCommentDocument{
		ItemType: types.ActivityItemTypeTopic,
		Content:  activityContentDocument{Format: types.ActivityContentFormatMarkdown, Raw: "must not index"},
	})
	if topic != nil {
		t.Fatalf("topic derivative = %+v, want nil", topic)
	}
}

func TestActivityCommentContextSearchExcludesDeletedItems(t *testing.T) {
	t.Parallel()

	deletedAt := time.Now()
	search := activityCommentContextSearch(activityCommentDocument{
		ItemType:  types.ActivityItemTypeComment,
		Content:   activityContentDocument{Format: types.ActivityContentFormatMarkdown, Raw: "deleted body"},
		DeletedAt: &deletedAt,
	})
	if search != nil {
		t.Fatalf("deleted comment derivative = %+v, want nil", search)
	}
}
