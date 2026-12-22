package logic

import (
	"slices"
	"strings"
)

// Expose the same validated scopes used below to both editing passes. Historical
// baseline IDs remain available as context, never implicit source permissions.
func abeeDailyEditorSourceScopes(publication, issues, recalled, previous, modified map[string]bool) map[string][]string {
	listed := func(scope map[string]bool) []string {
		ids := make([]string, 0, len(scope))
		for id, allowed := range scope {
			if allowed {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		return ids
	}
	return map[string][]string{"publication_source_message_ids": listed(publication), "issue_source_message_ids": listed(issues), "recalled_source_message_ids": listed(recalled), "previous_item_keys": listed(previous), "post_window_modified_source_message_ids": listed(modified)}
}

// Internal review issues may explain selection using supplied, scope-checked
// background. This set must never be used to validate published fact sources.
func abeeDailyEditorIssueSourceIDs(input AbeeDailySummaryInput, current map[string]bool) map[string]bool {
	sources := make(map[string]bool, len(current))
	for id, valid := range current {
		sources[id] = valid
	}
	if recent, err := abeeDailyRecentPromptEvidence(input); err == nil {
		for _, m := range recent {
			if !slices.Contains(input.RecalledMessageIDs, m.MessageID) {
				sources[m.MessageID] = true
			}
		}
	}
	for _, parent := range input.ContextMessages {
		if parent.MessageID == "" || parent.Deleted || parent.ChatID != input.ChatID || slices.Contains(input.RecalledMessageIDs, parent.MessageID) {
			continue
		}
		created, err := parseAbeeMessageTime(parent.CreateTime)
		if err != nil || !created.Before(input.WindowEnd) {
			continue
		}
		if parent.UpdateTime != "" && parent.UpdateTime != "0" {
			updated, err := parseAbeeMessageTime(parent.UpdateTime)
			if err != nil || updated.Before(created) || !updated.Before(input.WindowEnd) {
				continue
			}
		}
		for _, m := range input.Messages {
			if current[m.MessageID] && (m.ParentID == parent.MessageID || m.RootID == parent.MessageID || m.MsgType == "merge_forward" && parent.UpperMessageID == m.MessageID) {
				sources[parent.MessageID] = true
				break
			}
		}
	}
	return sources
}

// These metadata witnesses never enter the publication or general issue-source
// whitelist. A tombstone proves omission only; it cannot recover deleted text.
func abeeDailyEditorIssueMetadata(input AbeeDailySummaryInput) (map[string]bool, map[string]bool) {
	recalled, previous := map[string]bool{}, map[string]bool{}
	for _, item := range input.PreviousItems {
		if item.Key != "" {
			previous[item.Key] = true
		}
	}
	for _, m := range input.Messages {
		if !m.Deleted || m.MessageID == "" || m.ChatID != input.ChatID {
			continue
		}
		at, err := parseAbeeMessageTime(m.CreateTime)
		if err == nil && !at.Before(input.WindowStart) && at.Before(input.WindowEnd) {
			recalled[m.MessageID] = true
		}
	}
	return recalled, previous
}

// This exact warning is emitted only by the scoped Backend collector. It
// witnesses that an old version is unavailable, never what the text used to say.
const abeeDailyPostWindowOmissionSuffix = " 在窗口结束后发生修改；原版本不可读取，本窗不采用其内容，请勿据此推断原话或事项状态。"

func abeeDailyPostWindowOmissionWarning(id string) string {
	return "消息 " + id + abeeDailyPostWindowOmissionSuffix
}
func abeeDailyModifiedOmissionMetadata(input AbeeDailySummaryInput) map[string]bool {
	out := map[string]bool{}
	for _, warning := range input.InputWarnings {
		id, prefix := strings.CutPrefix(warning, "消息 ")
		id, suffix := strings.CutSuffix(id, abeeDailyPostWindowOmissionSuffix)
		if prefix && suffix && strings.HasPrefix(id, "om_") && len(id) <= 128 && !strings.ContainsAny(id, " \t\r\n") {
			out[id] = true
		}
	}
	return out
}
