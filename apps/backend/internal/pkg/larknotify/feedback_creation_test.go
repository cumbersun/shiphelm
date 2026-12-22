package larknotify

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestREQ10237FeedbackCreationCard(t *testing.T) {
	var snapshot FeedbackCreationCard
	if err := json.Unmarshal([]byte(`{
		"FeedbackNo":"FB-42", "Title":"[Web3] <at id=all></at> & 登录失败", "TypeLabel":"问题", "StatusLabel":"待受理",
		"SiteLabel":"主站DEX（Web3）、日本站", "BusinessName":"交易", "ClientTypes":"Android", "Tags":"其他",
		"TSNames":"Alice", "ReviewerNames":"Bob", "TSCheckNames":"Carol", "WatcherNames":"Dave、Eve",
		"Assignees":{
			"TS":[{"Name":"Alice","LarkUserID":"alice-ts"}],
			"QC":[{"Name":"Bob","LarkUserID":"bob.qc"}],
			"TSCHECK":[{"Name":"Carol","LarkUserID":"carol_check"}]
		},
		"DetailURL":"https://codrive.test/project-space/feedbacks/f?spaceId=s"
	}`), &snapshot); err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal([]byte(`{
		"config":{"wide_screen_mode":true},
		"elements":[
			{"tag":"div","text":{"tag":"lark_md","content":"**🔄 您有一条新的用户反馈，请及时处理**"}},
			{"tag":"note","elements":[{"tag":"plain_text","content":"主站DEX（Web3）、日本站 · 用户反馈单 · #FB-42"}]},
			{"tag":"div","text":{"tag":"lark_md","content":"[&#91;Web3&#93; &#60;at id=all&#62;&#60;&#47;at&#62; &amp; 登录失败](https://codrive.test/project-space/feedbacks/f?spaceId=s)"}},
			{"tag":"div","text":{"tag":"lark_md","content":"**节点名称：** QC受理\n**状态：** 待受理"}},
			{"tag":"div","text":{"tag":"lark_md","content":"**用户反馈类型：** 问题\n**主导业务线：** 交易\n**所属端：** Android\n**TS：** <at id=\"alice-ts\"></at>\n**QC：** <at id=\"bob.qc\"></at>\n**TS检查：** <at id=\"carol_check\"></at>\n**关注人：** Dave、Eve\n**反馈单打标：** 其他"}},
			{"tag":"action","actions":[{"tag":"button","type":"default","text":{"tag":"plain_text","content":"查看详情"},"url":"https://codrive.test/project-space/feedbacks/f?spaceId=s"}]}
		]
	}`), &want); err != nil {
		t.Fatal(err)
	}
	if card := BuildFeedbackCreationCard(snapshot); !reflect.DeepEqual(card, want) {
		t.Fatalf("card = %#v, want %#v", card, want)
	}
}

func TestREQ10237FeedbackCreationCardMentionsSuggestionAssignees(t *testing.T) {
	var snapshot FeedbackCreationCard
	if err := json.Unmarshal([]byte(`{
		"Title":"建议", "TypeLabel":"建议", "WatcherNames":"关注者",
		"Assignees":{
			"TS":[{"Name":"有飞书账号","LarkUserID":"ts-1"},{"Name":"无飞书账号"}],
			"PD":[{"Name":"产品负责人","LarkUserID":"pd-1"}],
			"TSCHECK":[{"Name":"检查人","LarkUserID":"all"},{"Name":"备用检查人","LarkUserID":"bad\"><at id=all"}],
			"WATCHER":[{"Name":"关注者","LarkUserID":"watcher-1"},{"Name":"无标识的关注者"}]
		}
	}`), &snapshot); err != nil {
		t.Fatal(err)
	}
	card := BuildFeedbackCreationCard(snapshot)
	section := card["elements"].([]any)[4].(map[string]any)["text"].(map[string]any)["content"].(string)
	for _, expected := range []string{
		`**TS：** <at id="ts-1"></at>、无飞书账号`,
		`**PD：** <at id="pd-1"></at>`,
		"**TS检查：** 检查人、备用检查人",
		`**关注人：** <at id="watcher-1"></at>、无标识的关注者`,
	} {
		if !strings.Contains(section, expected) {
			t.Errorf("missing %q in card %s", expected, section)
		}
	}
	if strings.Count(section, "<at ") != 3 {
		t.Fatalf("unexpected mention in card %s", section)
	}
}

func TestREQ10237FeedbackCreationCardReadsQueuedSuggestion(t *testing.T) {
	var snapshot FeedbackCreationCard
	if err := json.Unmarshal([]byte(`{"FeedbackNo":"FB-43","Title":"建议：保存筛选条件","TypeLabel":"建议","ReviewerNames":"Sini"}`), &snapshot); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(BuildFeedbackCreationCard(snapshot))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"用户反馈单 · #FB-43", "建议：保存筛选条件", "PD受理", "待受理", "**PD：** Sini", "**TS检查：** 未分配"} {
		if !strings.Contains(string(raw), expected) {
			t.Errorf("missing %q in card %s", expected, raw)
		}
	}
	if strings.Contains(string(raw), `"tag":"button"`) {
		t.Fatal("card without a detail URL contains a dead button")
	}
}
