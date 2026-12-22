package logic

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// TestDecodeAgentCommentSaveArgumentsValidatesTopLevelComment 验证协议只接受完整的顶层评论参数，
// 且 entity_type 必须是本批支持的三类实体之一（bug/requirement/project）。
func TestDecodeAgentCommentSaveArgumentsValidatesTopLevelComment(t *testing.T) {
	valid := json.RawMessage(`{"entity_type":"bug","entity_id":" bug-1 ","content":" 评论正文 ","mentioned_user_ids":["user-1","user-2"]}`)
	arguments, err := decodeAgentCommentSaveArguments(valid)
	if err != nil {
		t.Fatal(err)
	}
	if arguments.EntityType != "bug" || arguments.EntityID != "bug-1" || arguments.Content != "评论正文" ||
		!reflect.DeepEqual(arguments.MentionedUserIDs, []string{"user-1", "user-2"}) {
		t.Fatalf("arguments=%+v", arguments)
	}

	// entity_type 大小写不敏感，requirement/project 同样放行。
	for _, entityType := range []string{"requirement", "PROJECT"} {
		raw := json.RawMessage(`{"entity_type":"` + entityType + `","entity_id":"e-1","content":"正文"}`)
		if _, err := decodeAgentCommentSaveArguments(raw); err != nil {
			t.Fatalf("entity_type=%s: unexpected error %v", entityType, err)
		}
	}

	for name, raw := range map[string]json.RawMessage{
		"missing entity_type":     json.RawMessage(`{"entity_id":"bug-1","content":"评论正文"}`),
		"unsupported entity_type": json.RawMessage(`{"entity_type":"card","entity_id":"card-1","content":"评论正文"}`),
		"missing entity_id":       json.RawMessage(`{"entity_type":"bug","content":"评论正文"}`),
		"blank content":           json.RawMessage(`{"entity_type":"bug","entity_id":"bug-1","content":"  "}`),
		"duplicate mentions":      json.RawMessage(`{"entity_type":"bug","entity_id":"bug-1","content":"评论正文","mentioned_user_ids":["user-1","user-1"]}`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeAgentCommentSaveArguments(raw); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

// TestSaveCommentWithPlatformLogicForwardsEntityTypeAndID 验证 Agent 按 entity_type/entity_id 转发，
// 不再像旧版 bug.comment.create 那样固定写死 bug 实体。
func TestSaveCommentWithPlatformLogicForwardsEntityTypeAndID(t *testing.T) {
	var captured *types.CreateCommentRequest
	logic := &AgentMCPLogic{ctx: context.Background()}
	logic.commentSaveOverride = func(req *types.CreateCommentRequest) (*types.Comment, error) {
		copy := *req
		captured = &copy
		return &types.Comment{
			ID:         "comment-1",
			EntityType: types.CommentEntityTypeRequirement,
			Content:    "评论正文",
			Author:     &types.LifecycleUserSummary{ID: "user-3", Username: "评论人"},
			MentionedUsers: []types.LifecycleUserSummary{
				{ID: "user-1", Username: "张三"},
				{ID: "user-2", Username: "李四"},
			},
			CreatedAt: 1785056400,
		}, nil
	}

	response, err := logic.saveCommentWithPlatformLogic(types.AgentCommentSaveArguments{
		EntityType: "requirement", EntityID: "req-1", Content: "评论正文", MentionedUserIDs: []string{"user-1", "user-2"},
	}, "user-3", "act-1")
	if err != nil {
		t.Fatal(err)
	}
	if captured == nil || captured.EntityType != "requirement" || captured.EntityID != "req-1" || captured.ParentID != nil {
		t.Fatalf("captured request=%+v", captured)
	}
	if captured.Content != "评论正文" || !reflect.DeepEqual(captured.MentionedUserIDs, []string{"user-1", "user-2"}) {
		t.Fatalf("captured request=%+v", captured)
	}
	result, ok := response.Result.(map[string]any)
	if !ok || result["id"] != "comment-1" || result["entity_type"] != "requirement" || result["entity_id"] != "req-1" || result["created_by_user_id"] != "user-3" {
		t.Fatalf("response=%+v", response)
	}
	if !reflect.DeepEqual(result["mentioned_user_ids"], []string{"user-1", "user-2"}) {
		t.Fatalf("mentioned_user_ids=%v", result["mentioned_user_ids"])
	}
}
