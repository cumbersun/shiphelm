package larknotify

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func TestBuildPushPostRows_DemandLabelAndOrder(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Mode = "dev"
	cfg.LarkNotify.BoardBaseURL = "https://board.example.com"
	p := LifecyclePush{
		PostTitle:           "🔄 需求已重启，操作人：alice",
		RequirementTitle:    "Lark通知测试001",
		RequirementID:       "rid-board-1",
		OperatorDisplayName: "alice",
		ActionLine:          "\n1) 更新对象：本需求\n2) 本次操作：重启",
		ExtraLines:          []string{"📎 归属：项目「P」 › 本需求", "📊 快照：需求 🟢 进行中"},
	}
	rows := buildPushPostRows(cfg, p, p.RequirementID)
	var flat []string
	var sawDemandLink bool
	for _, row := range rows {
		for _, it := range row {
			if it.Tag == "a" && it.Text == "Lark通知测试001" && strings.Contains(it.Href, "board.example.com/board/rid-board-1") {
				sawDemandLink = true
			}
			if it.Tag == "text" && it.Text != "" {
				flat = append(flat, it.Text)
			}
		}
	}
	s := strings.Join(flat, "|")
	if !strings.Contains(s, "📌 需求：") {
		t.Fatalf("expected 需求 label, got %q", s)
	}
	if !sawDemandLink {
		t.Fatalf("expected requirement title as link to board, rows=%+v", rows)
	}
	if strings.Contains(s, "🔗 看板") {
		t.Fatalf("board should be inlined into 需求 line, not footer: %q", s)
	}
	if strings.Contains(s, "👤 操作人：") {
		t.Fatalf("operator should not duplicate in body: %q", s)
	}
	if !strings.Contains(s, lifecyclePostSeparator) {
		t.Fatalf("expected separator in body: %q", s)
	}
	idxReq := strings.Index(s, "📌 需求：")
	idxSep1 := strings.Index(s, lifecyclePostSeparator)
	idxExtra := strings.Index(s, "📎 归属：")
	idxOp := strings.Index(s, "⚡ 操作：")
	if idxReq < 0 || idxSep1 < 0 || idxExtra < 0 || idxOp < 0 {
		t.Fatalf("missing segments: %q", s)
	}
	if !(idxReq < idxSep1 && idxSep1 < idxExtra && idxExtra < idxOp) {
		t.Fatalf("expected order 需求|分隔|补充|…|操作, got %q", s)
	}
}
