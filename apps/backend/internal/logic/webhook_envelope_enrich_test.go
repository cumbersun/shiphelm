package logic

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

// 能返回"上一条状态"的假仓库：在 fakeWebhookRepo 之上只覆盖这一个方法。
type fakeRepoWithPrevStatus struct {
	*fakeWebhookRepo
	prev string // 上一条快照的 JSON；空串 = 查不到
}

func (f *fakeRepoWithPrevStatus) FindPreviousObjectSnapshot(context.Context, string, string, int64) (json.RawMessage, bool, error) {
	if f.prev == "" {
		return nil, false, nil
	}
	return json.RawMessage(f.prev), true, nil
}

func enrichWith(t *testing.T, prev string, row repo.NexusOutboxRow) map[string]any {
	t.Helper()
	svcCtx := newWebhookTestServiceContext(&fakeRepoWithPrevStatus{fakeWebhookRepo: &fakeWebhookRepo{}, prev: prev})
	svcCtx.Config.Webhook.UserSubscriptions.WebBaseURL = "https://codrive.example.com"
	logic := NewWebhookLogic(context.Background(), svcCtx)
	var out map[string]any
	if err := json.Unmarshal(logic.enrichUserFanoutEnvelope(row), &out); err != nil {
		t.Fatalf("增强后不是合法 JSON：%v", err)
	}
	return out
}

// 对标 GitLab 的 changes 块：状态变更事件必须带"从 → 到"，且用平台枚举翻中文。
func TestEnrichAddsNormalizedObjectAndStatusChange(t *testing.T) {
	row := repo.NexusOutboxRow{
		ID: 90847, EventType: "bug.status_changed", ObjectType: "bug", ObjectID: "d16369aa",
		Payload: json.RawMessage(`{"eventId":"e1","eventType":"bug.status_changed","actor":{"id":"u1","name":"Jory"},
			"scope":{"spaceId":"sp1","requirementId":"r1"},"object":{"type":"bug","id":"d16369aa"},
			"payload":{"bugNo":"BUG-1198","title":"超长","status":"suspended"},
			"links":{"requirement":{"id":"r1","type":"ticket"}}}`),
	}
	out := enrichWith(t, `{"bugNo":"BUG-1198","title":"超长","status":"reopened"}`, row)

	object := out["object"].(map[string]any)
	for key, want := range map[string]string{"no": "BUG-1198", "title": "超长", "status": "suspended", "status_label": "已挂起", "url": "https://codrive.example.com/project-space/bugs/d16369aa?spaceId=sp1"} {
		if got, _ := object[key].(string); got != want {
			t.Fatalf("object.%s = %q, want %q", key, got, want)
		}
	}
	change := out["changes"].(map[string]any)["status"].(map[string]any)
	for key, want := range map[string]string{"kind": "value", "label": "状态", "from": "reopened", "to": "suspended", "from_label": "重新打开", "to_label": "已挂起"} {
		if got, _ := change[key].(string); got != want {
			t.Fatalf("changes.status.%s = %q, want %q", key, got, want)
		}
	}
	lines, _ := out["change_lines"].([]any)
	if len(lines) != 1 || lines[0] != "状态：重新打开 → 已挂起" {
		t.Fatalf("change_lines 不对：%v", lines)
	}
	link := out["links"].(map[string]any)["requirement"].(map[string]any)
	if got, _ := link["url"].(string); got != "https://codrive.example.com/project-space/requirements/r1?spaceId=sp1" {
		t.Fatalf("links.requirement.url = %q", got)
	}
	// 原有字段一个不丢
	if out["eventId"] != "e1" || out["payload"].(map[string]any)["bugNo"] != "BUG-1198" {
		t.Fatal("增强把原字段弄丢了")
	}
}

// 对象的第一条事件查不到"上一条"，不许编一个"从空到 X"；状态没变也不该出 changes。
func TestEnrichOmitsChangesWhenNoPreviousOrUnchanged(t *testing.T) {
	row := repo.NexusOutboxRow{
		ID: 1, EventType: "bug.status_changed", ObjectType: "bug", ObjectID: "b1",
		Payload: json.RawMessage(`{"object":{"type":"bug","id":"b1"},"payload":{"status":"new"}}`),
	}
	if _, has := enrichWith(t, "", row)["changes"]; has {
		t.Fatal("第一条事件不该有 changes")
	}
	if _, has := enrichWith(t, `{"status":"new"}`, row)["changes"]; has {
		t.Fatal("状态没变不该有 changes")
	}
	// created / deleted 这类没有"前后"可比的事件，即使能查到上一条也不算
	row.EventType = "bug.created"
	if _, has := enrichWith(t, `{"status":"handling"}`, row)["changes"]; has {
		t.Fatal("created 事件不该有 changes")
	}
}

// 快照不是合法 JSON：原样返回，不影响推送。
func TestEnrichFallsBackOnBadPayload(t *testing.T) {
	row := repo.NexusOutboxRow{ID: 1, EventType: "bug.updated", Payload: json.RawMessage(`not json`)}
	svcCtx := newWebhookTestServiceContext(&fakeWebhookRepo{})
	got := NewWebhookLogic(context.Background(), svcCtx).enrichUserFanoutEnvelope(row)
	if string(got) != "not json" {
		t.Fatalf("坏快照应原样返回，got %q", got)
	}
}

// 状态翻译走平台枚举真源；认不出返回空，绝不编。
func TestWebhookStatusLabelUsesPlatformEnums(t *testing.T) {
	cases := map[[2]string]string{
		{"bug", "reopened"}:            "重新打开",
		{"bug", "suspended"}:           "已挂起",
		{"requirement", "in_progress"}: "",
		{"work_item", "in_progress"}:   "进行中",
		{"node", "pending"}:            "待开始",
		{"bug", "brand_new"}:           "",
		{"artifact", "x"}:              "",
	}
	for in, want := range cases {
		if got := webhookStatusLabel(in[0], in[1]); (want != "" && got != want) || (want == "" && got != "" && in[0] != "requirement") {
			t.Fatalf("label(%s,%s) = %q, want %q", in[0], in[1], got, want)
		}
	}
}
