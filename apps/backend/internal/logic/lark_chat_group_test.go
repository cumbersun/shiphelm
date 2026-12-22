package logic

import (
	"strings"
	"testing"
)

func TestBuildLarkChatName(t *testing.T) {
	cases := []struct {
		name       string
		objectType string
		title      string
		objectID   string
		code       string
		custom     string
		want       string
	}{
		{"需求默认名", larkChatObjectRequirement, "自动拉群", "2644b208", "REQ-1234", "", "自动拉群 - 需求群【REQ-1234】"},
		{"需求缺编号", larkChatObjectRequirement, "自动拉群", "2644b208", "", "", "自动拉群 - 需求群"},
		{"项目默认名", larkChatObjectProject, "GateCodrive", "3896d297", "PRJ-1234", "", "GateCodrive - 项目群"},
		{"需求空标题兜底", larkChatObjectRequirement, "  ", "2644b208", "REQ-1234", "", "需求-2644b208【REQ-1234】"},
		{"项目空标题兜底", larkChatObjectProject, "", "3896d297", "", "", "项目-3896d297"},
		{"自定义名优先", larkChatObjectRequirement, "自动拉群", "2644b208", "REQ-1234", " 我的群 ", "我的群"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := buildLarkChatName(c.objectType, c.title, c.objectID, c.code, c.custom); got != c.want {
				t.Fatalf("buildLarkChatName = %q, want %q", got, c.want)
			}
		})
	}
}

func TestBuildLarkChatNameTruncatesByRune(t *testing.T) {
	title := strings.Repeat("需", 80)
	got := buildLarkChatName(larkChatObjectRequirement, title, "id", "REQ-1234", "")
	if n := len([]rune(got)); n != larkChatNameMaxRunes {
		t.Fatalf("rune length = %d, want %d", n, larkChatNameMaxRunes)
	}
	// 按 rune 截断，不能截出半个字符
	if !strings.HasSuffix(got, " - 需求群【REQ-1234】") {
		t.Fatalf("truncated name %q lost the requirement number", got)
	}
}

func TestCollectLarkChatMembersDedupesAndKeepsInitiator(t *testing.T) {
	initiator := larkChatCandidate{UserID: "u-initiator", ReceiveID: "wick-fe"}
	rows := []larkChatCandidate{
		{UserID: "u-pd", ReceiveID: "vivienne-pm", RoleKey: "PD", SortOrder: 1},
		{UserID: "u-dev", ReceiveID: "wick-fe2", RoleKey: "DEV", SortOrder: 2},
		{UserID: "u-dev", ReceiveID: "wick-fe2", RoleKey: "QC", SortOrder: 3}, // 同一人多角色
		{UserID: "u-no-lark", ReceiveID: "", RoleKey: "UI", SortOrder: 4},     // 拿不到飞书标识
		{UserID: "u-initiator", ReceiveID: "wick-fe", RoleKey: "DEV", SortOrder: 5},
	}

	members, skipped := collectLarkChatMembers(rows, initiator)

	gotIDs := make([]string, 0, len(members))
	for _, m := range members {
		gotIDs = append(gotIDs, m.ReceiveID)
	}
	want := []string{"vivienne-pm", "wick-fe2", "wick-fe"}
	if strings.Join(gotIDs, ",") != strings.Join(want, ",") {
		t.Fatalf("members = %v, want %v", gotIDs, want)
	}
	if len(skipped) != 1 || skipped[0].UserID != "u-no-lark" {
		t.Fatalf("skipped = %+v, want only u-no-lark", skipped)
	}
}

func TestCollectLarkChatMembersAddsInitiatorWhenAbsent(t *testing.T) {
	initiator := larkChatCandidate{UserID: "u-initiator", ReceiveID: "wick-fe"}
	members, _ := collectLarkChatMembers([]larkChatCandidate{
		{UserID: "u-pd", ReceiveID: "vivienne-pm", RoleKey: "PD"},
	}, initiator)
	if len(members) != 2 || members[1].UserID != "u-initiator" {
		t.Fatalf("initiator not appended: %+v", members)
	}
}

func TestPickLarkChatOwner(t *testing.T) {
	initiator := larkChatCandidate{UserID: "u-initiator", ReceiveID: "wick-fe"}
	pd := larkChatCandidate{UserID: "u-pd", ReceiveID: "vivienne-pm", RoleKey: "PD"}
	pdNoLark := larkChatCandidate{UserID: "u-pd2", ReceiveID: "", RoleKey: "PD"}
	pmo := larkChatCandidate{UserID: "u-pmo", ReceiveID: "francis-pm", RoleKey: "PMO"}
	dev := larkChatCandidate{UserID: "u-dev", ReceiveID: "wick-fe2", RoleKey: "DEV"}

	cases := []struct {
		name    string
		members []larkChatCandidate
		want    string
	}{
		{"有 PD 取 PD", []larkChatCandidate{dev, pmo, pd}, "vivienne-pm"},
		{"PD 无飞书标识回落发起人", []larkChatCandidate{pdNoLark, dev, pmo}, "wick-fe"},
		{"无 PD 回落发起人（PMO 不当群主）", []larkChatCandidate{dev, pmo}, "wick-fe"},
		{"都没有回落发起人", []larkChatCandidate{dev}, "wick-fe"},
		{"空成员回落发起人", nil, "wick-fe"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := pickLarkChatOwner(c.members, initiator); got != c.want {
				t.Fatalf("pickLarkChatOwner = %q, want %q", got, c.want)
			}
		})
	}
}

func TestResolveLarkChatBotIDs(t *testing.T) {
	if got := resolveLarkChatBotIDs("", "cli_self"); got != nil {
		t.Fatalf("empty abee app id should invite nothing, got %v", got)
	}
	if got := resolveLarkChatBotIDs("cli_self", "cli_self"); got != nil {
		t.Fatalf("self app must not be invited again, got %v", got)
	}
	got := resolveLarkChatBotIDs("cli_abee", "cli_self")
	if len(got) != 1 || got[0] != "cli_abee" {
		t.Fatalf("bot ids = %v", got)
	}
}

func TestSplitLarkChatInvalidMembers(t *testing.T) {
	members := []larkChatCandidate{
		{UserID: "u1", ReceiveID: "vivienne-pm"},
		{UserID: "u2", UserName: "截断用户", ReceiveID: "truncated-key"},
	}
	kept, skipped := splitLarkChatInvalidMembers(members, []string{"truncated-key"})
	if len(kept) != 1 || kept[0].UserID != "u1" {
		t.Fatalf("kept = %+v", kept)
	}
	if len(skipped) != 1 || skipped[0].UserID != "u2" || skipped[0].Reason != larkChatSkipReasonRejected {
		t.Fatalf("skipped = %+v", skipped)
	}

	kept, skipped = splitLarkChatInvalidMembers(members, nil)
	if len(kept) != 2 || len(skipped) != 0 {
		t.Fatalf("no invalid should keep all: kept=%d skipped=%d", len(kept), len(skipped))
	}
}

func TestLarkChatMemberDigest(t *testing.T) {
	// 顺序无关、去重、忽略空值
	a := larkChatMemberDigest([]string{"u2", "u1", "u3"})
	b := larkChatMemberDigest([]string{"u3", "u2", "u1", "u1", "  "})
	if a == "" || a != b {
		t.Fatalf("digest should be order-insensitive and deduped: %q vs %q", a, b)
	}
	if larkChatMemberDigest(nil) != "" || larkChatMemberDigest([]string{" "}) != "" {
		t.Fatal("empty member set should produce an empty digest")
	}
	if larkChatMemberDigest([]string{"u1", "u2"}) == larkChatMemberDigest([]string{"u1", "u2", "u3"}) {
		t.Fatal("different member sets must produce different digests")
	}
}

func TestLarkChatApplink(t *testing.T) {
	if got := larkChatApplink(" oc_123 "); got != "https://applink.larksuite.com/client/chat/open?openChatId=oc_123" {
		t.Fatalf("applink = %q", got)
	}
	if got := larkChatApplink(""); got != "" {
		t.Fatalf("empty chat id should produce an empty link, got %q", got)
	}
}

func TestCollectLarkChatMembersWithoutInitiator(t *testing.T) {
	members, skipped := collectLarkChatMembersWithoutInitiator([]larkChatCandidate{
		{UserID: "u1", ReceiveID: "a"},
		{UserID: "u1", ReceiveID: "a"},
		{UserID: "u2", ReceiveID: ""},
	})
	if len(members) != 1 || members[0].UserID != "u1" {
		t.Fatalf("members = %+v", members)
	}
	if len(skipped) != 1 || skipped[0].UserID != "u2" {
		t.Fatalf("skipped = %+v", skipped)
	}
}
