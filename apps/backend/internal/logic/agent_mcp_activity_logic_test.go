package logic

import (
	"encoding/base64"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestNormalizeAgentActivityObjectTypeAcceptsTheFourObjectTypes(t *testing.T) {
	for _, raw := range []string{"requirement", "task", "project", "bug", "feedback", "  BUG  "} {
		if _, err := normalizeAgentActivityObjectType(raw); err != nil {
			t.Fatalf("object type %q must be accepted: %v", raw, err)
		}
	}
	for _, raw := range []string{"", "card", "issue", "user"} {
		if _, err := normalizeAgentActivityObjectType(raw); err == nil {
			t.Fatalf("object type %q must be rejected", raw)
		}
	}
}

// 系统事件没有正文，只有一句脱敏摘要。不回退到 summary，模型看到的就是一条空白事件。
func TestToAgentActivityItemFallsBackToSystemEventSummary(t *testing.T) {
	item := toAgentActivityItemFromTimeline(types.ActivityTimelineItem{
		ID: "evt-1", ItemType: types.ActivityItemTypeSystemEvent,
		ObjectType: "requirement", ObjectID: "req-1",
		EventType: "status_changed",
		Summary:   "将需求状态从 需求测试 变更为 需求开发",
		Actor:     &types.ActivityActor{ID: "user-1", Name: "Sally"},
	})

	if item.Content != "将需求状态从 需求测试 变更为 需求开发" {
		t.Fatalf("content=%q", item.Content)
	}
	if item.AuthorUserID != "user-1" || item.AuthorName != "Sally" {
		t.Fatalf("system event actor lost: %+v", item)
	}
	if item.MentionedUserIDs == nil || item.Attachments == nil {
		t.Fatal("array fields must never be nil; null breaks caller-side array validation")
	}
}

func TestToAgentActivityItemKeepsCommentBodyOverSummary(t *testing.T) {
	item := toAgentActivityItemFromTimeline(types.ActivityTimelineItem{
		ID: "c-1", ItemType: types.ActivityItemTypeComment,
		Content: &types.ActivityRichTextContent{Format: "markdown", Raw: "这里是评论正文"},
		Summary: "不应该用到的摘要",
		Author:  &types.ActivityActor{ID: "user-2", Name: "Jory"},
	})

	if item.Content != "这里是评论正文" {
		t.Fatalf("content=%q", item.Content)
	}
}

func TestDecodeAgentActivitySaveArgumentsRequiresCreateFields(t *testing.T) {
	cases := []struct{ name, raw string }{
		{"unknown item type", `{"item_type":"note","content":"x"}`},
		{"comment without object", `{"item_type":"comment","content":"x"}`},
		{"topic without title", `{"item_type":"topic","object_type":"bug","object_id":"b1","content":"x"}`},
		{"reply without parent", `{"item_type":"reply","content":"x"}`},
		{"empty content", `{"item_type":"comment","object_type":"bug","object_id":"b1","content":"   "}`},
		{"status on non-topic", `{"item_type":"comment","object_type":"bug","object_id":"b1","content":"x","status":"resolved"}`},
		{"bad status", `{"id":"t1","item_type":"topic","status":"done"}`},
		{"blank mention", `{"item_type":"comment","object_type":"bug","object_id":"b1","content":"x","mentioned_user_ids":["u1","  "]}`},
		{"duplicate mention", `{"item_type":"comment","object_type":"bug","object_id":"b1","content":"x","mentioned_user_ids":["u1","u1"]}`},
	}
	for _, tc := range cases {
		if _, err := decodeAgentActivitySaveArguments([]byte(tc.raw)); err == nil {
			t.Fatalf("%s must be rejected", tc.name)
		}
	}
}

func TestDecodeAgentActivitySaveArgumentsAcceptsValidShapes(t *testing.T) {
	cases := []struct{ name, raw string }{
		{"create comment", `{"item_type":"comment","object_type":"bug","object_id":"b1","content":"x"}`},
		{"create topic", `{"item_type":"topic","object_type":"bug","object_id":"b1","title":"T","content":"x"}`},
		{"create reply", `{"item_type":"reply","parent_item_id":"c1","content":"x"}`},
		{"update comment", `{"id":"c1","item_type":"comment","content":"x"}`},
		// 标记话题已解决时允许不带正文——这是最常见的一种更新。
		{"resolve topic without content", `{"id":"t1","item_type":"topic","status":"resolved"}`},
	}
	for _, tc := range cases {
		if _, err := decodeAgentActivitySaveArguments([]byte(tc.raw)); err != nil {
			t.Fatalf("%s must be accepted: %v", tc.name, err)
		}
	}
}

// 更新非话题条目时必须带正文，否则等于用一次空更新把内容清掉。
func TestDecodeAgentActivitySaveArgumentsRejectsContentlessUpdate(t *testing.T) {
	if _, err := decodeAgentActivitySaveArguments([]byte(`{"id":"c1","item_type":"comment"}`)); err == nil {
		t.Fatal("contentless comment update must be rejected")
	}
}

func TestAgentMultipartFileHeaderRoundTripsInlineContent(t *testing.T) {
	header, err := agentMultipartFileHeader("screenshot.png", "image/png", []byte("binary-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if header.Filename != "screenshot.png" {
		t.Fatalf("filename=%q", header.Filename)
	}
	if header.Size != int64(len("binary-bytes")) {
		t.Fatalf("size=%d", header.Size)
	}
	file, err := header.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	buffer := make([]byte, header.Size)
	if _, err := file.Read(buffer); err != nil {
		t.Fatal(err)
	}
	if string(buffer) != "binary-bytes" {
		t.Fatalf("content=%q", string(buffer))
	}
}

func TestUploadAgentActivityAttachmentsRejectsBadInput(t *testing.T) {
	l := &AgentMCPLogic{}
	oversized := base64.StdEncoding.EncodeToString(make([]byte, agentActivityMaxAttachmentBytes+1))

	cases := []struct {
		name   string
		inputs []types.AgentActivityAttachmentInput
		expect string
	}{
		{"missing name", []types.AgentActivityAttachmentInput{{ContentBase64: "eA=="}}, "file_name"},
		{"empty content", []types.AgentActivityAttachmentInput{{FileName: "a.png"}}, "content_base64"},
		{"bad base64", []types.AgentActivityAttachmentInput{{FileName: "a.png", ContentBase64: "!!!not-base64!!!"}}, "base64"},
		{"oversized", []types.AgentActivityAttachmentInput{{FileName: "a.png", ContentBase64: oversized}}, "inline limit"},
	}
	for _, tc := range cases {
		_, err := l.uploadAgentActivityAttachments(tc.inputs)
		if err == nil || !strings.Contains(err.Error(), tc.expect) {
			t.Fatalf("%s: err=%v want mention of %q", tc.name, err, tc.expect)
		}
	}
}

func TestUploadAgentActivityAttachmentsRejectsTooMany(t *testing.T) {
	l := &AgentMCPLogic{}
	inputs := make([]types.AgentActivityAttachmentInput, agentActivityMaxAttachments+1)
	for i := range inputs {
		inputs[i] = types.AgentActivityAttachmentInput{FileName: "a.png", ContentBase64: "eA=="}
	}

	if _, err := l.uploadAgentActivityAttachments(inputs); err == nil {
		t.Fatal("attachment count over the cap must be rejected")
	}
}

func TestUploadAgentActivityAttachmentsIsNoopWhenEmpty(t *testing.T) {
	l := &AgentMCPLogic{}
	result, err := l.uploadAgentActivityAttachments(nil)
	if err != nil || result != nil {
		t.Fatalf("result=%v err=%v", result, err)
	}
}
