package logic

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

func TestREQ10237FeedbackChatRouting(t *testing.T) {
	ids := map[string]string{"cex": "oc_cex", "web3": "oc_web3", "regional": "oc_regional"}
	for _, tc := range []struct {
		sites types.FeedbackSites
		want  []string
	}{
		{types.FeedbackSites{"主站"}, []string{"oc_cex"}},
		{types.FeedbackSites{"主站CEX"}, []string{"oc_cex"}},
		{types.FeedbackSites{"主站DEX（Web3）"}, []string{"oc_web3"}},
		{types.FeedbackSites{"日本站", "英国站", "全局"}, []string{"oc_regional"}},
		{types.FeedbackSites{"主站CEX", "日本站", "主站DEX（Web3）", "英国站"}, []string{"oc_cex", "oc_regional", "oc_web3"}},
	} {
		groups, err := resolveFeedbackChatGroups(tc.sites, ids)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, group := range groups {
			got = append(got, group.ChatID)
			if group.Name == "" || group.ChatURL != larkChatApplink(group.ChatID) {
				t.Fatalf("incomplete group: %#v", group)
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%v => %v want %v", tc.sites, got, tc.want)
		}
	}
	groups, err := resolveFeedbackChatGroups(types.FeedbackSites{"主站CEX", "主站DEX（Web3）", "日本站"}, map[string]string{"cex": "oc_same", "web3": "oc_same", "regional": "oc_same"})
	if err != nil || len(groups) != 1 {
		t.Fatalf("must deduplicate by chat ID: %v %v", groups, err)
	}
	if _, err := resolveFeedbackChatGroups(types.FeedbackSites{"主站CEX", "主站DEX（Web3）"}, map[string]string{"cex": "oc_cex"}); err == nil {
		t.Fatal("missing route must not silently drop a group")
	}
	if _, err := resolveFeedbackChatGroups(types.FeedbackSites{"unknown"}, ids); err == nil {
		t.Fatal("unknown site accepted")
	}
}

type feedbackChatSender struct {
	calls, keys []string
	fail        string
}

func (s *feedbackChatSender) SendMessageWithUUID(_ context.Context, id, kind, messageType, content, key string) (string, error) {
	if kind != "chat_id" || messageType != "interactive" {
		return "", errors.New("wrong group transport")
	}
	s.calls, s.keys = append(s.calls, id), append(s.keys, key)
	if id == s.fail {
		return "", errors.New("temporary send failure")
	}
	return "message:" + id, nil
}

func TestREQ10237GroupReceiptsRetryOnlyMissingTargets(t *testing.T) {
	notice := &FeedbackNotification{Action: "create", CollaborationGroups: []types.FeedbackCollaborationGroup{{ChatID: "a"}, {ChatID: "b"}, {ChatID: "b"}}, CreationCard: &larknotify.FeedbackCreationCard{Title: "创建时标题"}}
	sender := &feedbackChatSender{fail: "b"}
	receipts := map[string]string{}
	save := func(key, id string) error { receipts[key] = id; return nil }
	if err := deliverFeedbackCreationGroups(context.Background(), sender, "f", notice, receipts, save); err == nil {
		t.Fatal("send error lost")
	}
	sender.fail = ""
	if err := deliverFeedbackCreationGroups(context.Background(), sender, "f", notice, receipts, save); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sender.calls, []string{"a", "b", "b"}) || sender.keys[1] != sender.keys[2] {
		t.Fatalf("retry duplicated successful targets or changed UUID: %#v", sender)
	}
	if receipts["chat:a"] == "" || receipts["chat:b"] == "" {
		t.Fatal(receipts)
	}
	if err := deliverFeedbackCreationGroups(context.Background(), sender, "f", notice, receipts, save); err != nil || len(sender.calls) != 3 {
		t.Fatal("delivery replay resent creation card", err)
	}
}

func TestREQ10237GroupCardsOnlySendOnCreation(t *testing.T) {
	for _, action := range []string{
		"accept", "submit_suggestion_evaluation", "submit_issue_evaluation", "submit_processing",
		"auto_advance", "linked_status_changed", "progression_blocked", "confirm_pass",
		"return_processing", "return_confirmation", "suspend", "resume", "close", "terminate", "restart", "rollback_node", "save",
	} {
		t.Run(action, func(t *testing.T) {
			notice := &FeedbackNotification{
				Action:              action,
				CollaborationGroups: []types.FeedbackCollaborationGroup{{ChatID: "a"}},
				CreationCard:        &larknotify.FeedbackCreationCard{Title: "创建时标题"},
			}
			sender := &feedbackChatSender{}
			if err := deliverFeedbackCreationGroups(context.Background(), sender, "f", notice, nil, nil); err != nil || len(sender.calls) != 0 {
				t.Fatalf("non-creation event sent a card: calls=%v err=%v", sender.calls, err)
			}
		})
	}
}

func TestREQ10237GroupUnknownReceiptExpiresToReconciliation(t *testing.T) {
	now := time.Now()
	notice := &FeedbackNotification{Action: "create", CollaborationGroups: []types.FeedbackCollaborationGroup{{ChatID: "a"}, {ChatID: "b"}}}
	delivery := repo.FeedbackNotificationDelivery{FirstAttemptAt: now.Add(-time.Hour).Unix(), Attempts: 2, Receipts: map[string]string{"chat:a": "done"}}
	if !feedbackGroupsNeedReconciliation(notice, delivery, now) {
		t.Fatal("expired unknown group must not be blindly resent")
	}
	delivery.FirstAttemptAt = now.Add(-time.Minute).Unix()
	if feedbackGroupsNeedReconciliation(notice, delivery, now) {
		t.Fatal("normal retry blocked")
	}
	delivery.FirstAttemptAt = now.Add(-2 * time.Hour).Unix()
	delivery.Receipts["chat:b"] = "done"
	if feedbackGroupsNeedReconciliation(notice, delivery, now) {
		t.Fatal("completed group receipts should allow remaining personal delivery")
	}
}

func TestREQ10237SuggestionSourceCompatibility(t *testing.T) {
	for _, value := range []string{"客户", "问题转建议", "咨询转建议"} {
		if err := validateFeedbackSource("suggestion", &value, true); err != nil {
			t.Fatal(value, err)
		}
	}
	if err := validateFeedbackSource("suggestion", nil, true); err == nil {
		t.Fatal("new suggestion requires source")
	}
	if err := validateFeedbackSource("suggestion", nil, false); err != nil {
		t.Fatal("legacy suggestion must remain editable", err)
	}
	if err := validateFeedbackSource("issue", nil, true); err != nil {
		t.Fatal("issue must not require source", err)
	}
	for _, invalid := range []string{"", "其他", "<p>客户</p>"} {
		if err := validateFeedbackSource("suggestion", &invalid, false); err == nil {
			t.Fatal("invalid source accepted", invalid)
		}
	}
}

func TestREQ10237CreatorWatcherOnlyWhenExplicitlyChosen(t *testing.T) {
	actor := uuid.NewString()
	for _, explicit := range []bool{false, true} {
		request := FeedbackCreateRequest{FeedbackType: "suggestion", BusinessID: uuid.NewString()}
		if explicit {
			request.Participants = []FeedbackParticipantInput{{RoleCode: "WATCHER", UserID: actor}}
		}
		people, err := feedbackInitialParticipants(context.Background(), &feedbackPoolFake{}, request, actor)
		if err != nil {
			t.Fatal(err)
		}
		watcher, ts := false, false
		for _, person := range people {
			if person.UserID == actor {
				watcher = watcher || person.RoleCode == "WATCHER"
				ts = ts || person.RoleCode == "TS"
			}
		}
		if !ts || watcher != explicit {
			t.Fatalf("explicit=%v people=%v", explicit, people)
		}
	}
}
