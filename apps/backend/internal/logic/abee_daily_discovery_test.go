package logic

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type dailyDiscoveryAsker struct {
	reply string
	input larkabee.AskInput
}

func (f *dailyDiscoveryAsker) AskWithSnapshot(_ context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	f.input = input
	return f.reply, nil, nil
}

func dailyDiscoveryInput() AbeeDailySummaryInput {
	start := time.Date(2026, 10, 8, 17, 30, 0, 0, abeeDailyZone)
	message := dailyRefMessage("om_one", "ou_one", `{"text":"入金流程交互体验优化那条需求，明早确认回归范围"}`)
	message.ChatID = "oc_group"
	message.CreateTime = strconv.FormatInt(start.Add(time.Minute).UnixMilli(), 10)
	return AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-10-08", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), Messages: []larkopenapi.ChatMessage{message}, CallerUserID: "creator", CallerSessionToken: "creator-session"}
}

func TestDiscoverAbeeDailyReferencesBindsExactSourcePhrase(t *testing.T) {
	input := dailyDiscoveryInput()
	asker := &dailyDiscoveryAsker{reply: `{"schema_version":"1","references":[{"source_message_id":"om_one","reference":"入金流程交互体验优化","claim_kind":"fact"}]}`}
	refs, err := DiscoverAbeeDailyReferences(context.Background(), asker, input)
	if err != nil || len(refs) != 1 || refs[0].Reference != "入金流程交互体验优化" || asker.input.UserID != "creator" || asker.input.SessionToken != "creator-session" || asker.input.ConversationID != "" {
		t.Fatalf("discovery refs=%+v input=%+v err=%v", refs, asker.input, err)
	}
	if !strings.Contains(asker.input.Prompt, `"mode":"discover_codrive_references"`) {
		t.Fatalf("discovery mode missing: %s", asker.input.Prompt)
	}
	for _, required := range []string{`"schema_version":"1"`, `"references":[]`, `source_message_id`, `claim_kind`} {
		if !strings.Contains(asker.input.Prompt, required) {
			t.Fatalf("discovery output contract missing %q: %s", required, asker.input.Prompt)
		}
	}
}

func TestDiscoverAbeeDailyReferencesAcceptsMatchingEchoedMode(t *testing.T) {
	input := dailyDiscoveryInput()
	asker := &dailyDiscoveryAsker{reply: `{"mode":"discover_codrive_references","schema_version":"1","references":[{"source_message_id":"om_one","reference":"入金流程交互体验优化","claim_kind":"fact"}]}`}
	refs, err := DiscoverAbeeDailyReferences(context.Background(), asker, input)
	if err != nil || len(refs) != 1 || refs[0].Reference != "入金流程交互体验优化" {
		t.Fatalf("discovery refs=%+v err=%v", refs, err)
	}
}

func TestDiscoverAbeeDailyReferencesAcceptsPhraseAliasAndIgnoresExtraMetadata(t *testing.T) {
	input := dailyDiscoveryInput()
	asker := &dailyDiscoveryAsker{reply: `{"schema_version":"1","references":[{"source_message_id":"om_one","phrase":"入金流程交互体验优化","claim_kind":"fact","confidence":0.91,"author_id":"ou_untrusted"}]}`}
	refs, err := DiscoverAbeeDailyReferences(context.Background(), asker, input)
	if err != nil || len(refs) != 1 || refs[0].Reference != "入金流程交互体验优化" {
		t.Fatalf("phrase alias refs=%+v err=%v", refs, err)
	}
	groups, err := MergeAbeeDailyDiscoveredReferences(input.Messages, nil, refs)
	if err != nil || len(groups) != 1 || groups[0].AuthorLarkID != "ou_one" {
		t.Fatalf("model metadata must not override source author: groups=%+v err=%v", groups, err)
	}
}

func TestDiscoverAbeeDailyReferencesDropsConflictingPhraseAliases(t *testing.T) {
	input := dailyDiscoveryInput()
	reply := `{"schema_version":"1","references":[{"source_message_id":"om_one","reference":"入金流程交互体验优化","phrase":"其他事项","claim_kind":"fact"}]}`
	refs, err := DiscoverAbeeDailyReferences(context.Background(), &dailyDiscoveryAsker{reply: reply}, input)
	if err != nil || len(refs) != 0 {
		t.Fatalf("unsupported candidate should be dropped without aborting discovery: refs=%+v err=%v", refs, err)
	}
}

func TestDiscoverAbeeDailyReferencesAcceptsMatchingMessageIDEcho(t *testing.T) {
	input := dailyDiscoveryInput()
	for _, reply := range []string{
		`{"message_id":"om_one","schema_version":"1","references":[{"source_message_id":"om_one","reference":"入金流程交互体验优化","claim_kind":"fact"}]}`,
		`{"schema_version":"1","references":[{"message_id":"om_one","reference":"入金流程交互体验优化","claim_kind":"fact"}]}`,
	} {
		refs, err := DiscoverAbeeDailyReferences(context.Background(), &dailyDiscoveryAsker{reply: reply}, input)
		if err != nil || len(refs) != 1 || refs[0].SourceMessageID != "om_one" {
			t.Fatalf("matching message_id echo was rejected: refs=%+v err=%v reply=%s", refs, err, reply)
		}
	}
}

func TestDiscoverAbeeDailyReferencesRejectsMismatchedMessageIDEcho(t *testing.T) {
	input := dailyDiscoveryInput()
	for _, reply := range []string{
		`{"message_id":"om_fake","schema_version":"1","references":[]}`,
		`{"schema_version":"1","references":[{"source_message_id":"om_one","message_id":"om_fake","reference":"入金流程交互体验优化","claim_kind":"fact"}]}`,
	} {
		if _, err := DiscoverAbeeDailyReferences(context.Background(), &dailyDiscoveryAsker{reply: reply}, input); err == nil {
			t.Fatalf("mismatched message_id echo accepted: %s", reply)
		}
	}
}

func TestDiscoverAbeeDailyReferencesDropsInventedOrUnboundCandidates(t *testing.T) {
	input := dailyDiscoveryInput()
	for _, reply := range []string{
		`{"schema_version":"1","references":[{"source_message_id":"om_fake","reference":"入金流程交互体验优化","claim_kind":"fact"}]}`,
		`{"schema_version":"1","references":[{"source_message_id":"om_one","reference":"并不存在的需求","claim_kind":"fact"}]}`,
		`{"schema_version":"1","references":[{"source_message_id":"om_one","reference":"入金流程交互体验优化","claim_kind":"question"}]}`,
	} {
		if refs, err := DiscoverAbeeDailyReferences(context.Background(), &dailyDiscoveryAsker{reply: reply}, input); err != nil || len(refs) != 0 {
			t.Fatalf("unsupported candidate should be dropped without aborting discovery: refs=%+v err=%v", refs, err)
		}
	}
	if _, err := DiscoverAbeeDailyReferences(context.Background(), &dailyDiscoveryAsker{reply: `{"mode":"one_shot_daily_summary","schema_version":"1","references":[]}`}, input); err == nil {
		t.Fatal("wrong discovery mode must still be rejected")
	}
}

func TestDiscoverAbeeDailyReferencesDropsUnboundCandidatesWithoutBlockingSummary(t *testing.T) {
	input := dailyDiscoveryInput()
	answer := `{"schema_version":"1","references":[{"source_message_id":"om_one","reference":"并不存在的需求","claim_kind":"fact"},{"source_message_id":"om_one","reference":"入金流程交互体验优化","claim_kind":"fact"}]}`
	refs, err := DiscoverAbeeDailyReferences(context.Background(), &dailyDiscoveryAsker{reply: answer}, input)
	if err != nil || len(refs) != 1 || refs[0].Reference != "入金流程交互体验优化" {
		t.Fatalf("one unsupported candidate must be discarded without losing supported evidence: refs=%+v err=%v", refs, err)
	}
}

func TestDiscoverAbeeDailyReferencesKeepsExternalLinksOutOfCodriveVerification(t *testing.T) {
	input := dailyDiscoveryInput()
	input.Messages[0].Body.Content = `{"text":"修复见 https://git.fulltrust.link/team/project/-/merge_requests/1021 ，关联需求 REQ-5237"}`
	answer := `{"schema_version":"1","references":[{"source_message_id":"om_one","reference":"https://git.fulltrust.link/team/project/-/merge_requests/1021","claim_kind":"fact"},{"source_message_id":"om_one","reference":"REQ-5237","claim_kind":"fact"}]}`
	refs, err := DiscoverAbeeDailyReferences(context.Background(), &dailyDiscoveryAsker{reply: answer}, input)
	if err != nil || len(refs) != 1 || refs[0].Reference != "REQ-5237" {
		t.Fatalf("external URL must remain source evidence, not a Codrive reference: refs=%+v err=%v", refs, err)
	}
}

func TestDiscoverAbeeDailyReferencesReportsSafeSchemaFailureCategory(t *testing.T) {
	tests := []struct {
		name  string
		reply string
		want  string
	}{
		{name: "mode", reply: `{"mode":"one_shot_daily_summary","schema_version":"1","references":[]}`, want: "invalid mode"},
		{name: "schema version", reply: `{"schema_version":"2","references":[]}`, want: "unsupported schema version"},
		{name: "reference count", reply: `{"schema_version":"1"}`, want: "invalid reference count"},
		{name: "top-level message id", reply: `{"message_id":"om_fake","schema_version":"1","references":[]}`, want: "unknown message ID"},
		{name: "trailing JSON", reply: `{"schema_version":"1","references":[]} {}`, want: "trailing data"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := DiscoverAbeeDailyReferences(context.Background(), &dailyDiscoveryAsker{reply: tt.reply}, dailyDiscoveryInput())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error=%v, want safe category %q", err, tt.want)
			}
		})
	}
}

func TestMergeAbeeDailyDiscoveredReferencesUsesActualSender(t *testing.T) {
	input := dailyDiscoveryInput()
	groups, err := MergeAbeeDailyDiscoveredReferences(input.Messages, nil, []AbeeDailyReference{{SourceMessageID: "om_one", Reference: "入金流程交互体验优化"}})
	if err != nil || len(groups) != 1 || groups[0].AuthorLarkID != "ou_one" || len(groups[0].References) != 1 {
		t.Fatalf("merged groups=%+v err=%v", groups, err)
	}
	if _, err := MergeAbeeDailyDiscoveredReferences(input.Messages, nil, []AbeeDailyReference{{SourceMessageID: "om_one", Reference: "不存在的对象"}}); err == nil {
		t.Fatal("unbound phrase accepted")
	}
}
