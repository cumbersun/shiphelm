package larknotify

import (
	"gateai_aicp/apps/backend/internal/config"
	"strings"
	"testing"
)

func TestRequirementCreatedCard(t *testing.T) {
	p := LifecyclePush{TemplateType: "requirement_created", RequirementTitle: "测试需求", RequirementNo: "REQ-7", ExtraLines: []string{"创建人：Wick", "类型：常规需求", "PMO：Sally"}}
	cfg := &config.Config{LarkNotify: config.LarkNotifyConf{BoardBaseURL: "https://codrive.test", BoardPathFormat: "/project-space/requirements/%s"}}
	got := buildPreparedMessage(cfg, p, "req-7")
	if got.MsgType != "interactive" {
		t.Fatalf("want interactive, got %s", got.MsgType)
	}
	for _, want := range []string{"🆕 需求创建成功", "测试需求", "创建人：Wick", "类型：常规需求", "PMO：Sally", "查看详情", "https://codrive.test/project-space/requirements/req-7"} {
		if !strings.Contains(got.Content, want) {
			t.Errorf("missing %q: %s", want, got.Content)
		}
	}
	if strings.Contains(got.Content, "状态变更") {
		t.Fatal("creation must not render a status-change card")
	}
}
