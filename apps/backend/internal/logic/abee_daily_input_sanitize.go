package logic

import (
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"github.com/zeromicro/go-zero/core/logx"
)

// sanitizeAbeeDailySummaryInput 在日报输入组装完成、第一次使用之前调用一次。
//
// BuildAbeeDailySummaryPrompt 的逐条检查原来是「任何一条不合格就让整份日报失败」，
// 重试也一样失败，群里就收不到日报。这里按同样的判定条件，把不合格的单条剔除
// （别的群的消息、窗口外消息、无来源的核实结果等仍然进不了日报），其余照常生成。
// 返回剔除原因，供调用方记日志；不会修改调用方传入的切片。
func sanitizeAbeeDailySummaryInput(input AbeeDailySummaryInput) (AbeeDailySummaryInput, []string) {
	var dropped []string
	drop := func(kind, id, reason string) { dropped = append(dropped, kind+":"+id+":"+reason) }

	if r := input.GroupRequirement; r != nil {
		if (input.GroupScope != "auto_requirement" && input.GroupScope != "manual_requirement") || strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.Title) == "" || (r.URL != "" && !abeeDailyTrustedObjectURL(r.URL, input.trustedObjectOrigin)) {
			drop("group_requirement", r.ID, "invalid")
			input.GroupRequirement = nil
		}
	}

	inWindow := func(at time.Time) bool {
		return !at.IsZero() && !at.Before(input.WindowStart) && at.Before(input.WindowEnd)
	}
	seen := map[string]bool{}
	messages := make([]larkopenapi.ChatMessage, 0, len(input.Messages))
	keepMessage := func(m larkopenapi.ChatMessage) bool {
		if strings.TrimSpace(m.MessageID) == "" || (m.ChatID != "" && m.ChatID != input.ChatID) {
			drop("message", m.MessageID, "foreign_or_missing_identity")
			return false
		}
		if seen[m.MessageID] {
			return false
		}
		created, err := parseAbeeMessageTime(m.CreateTime)
		if err != nil {
			drop("message", m.MessageID, "invalid_create_time")
			return false
		}
		var updated time.Time
		if m.UpdateTime != "" {
			if updated, err = parseAbeeMessageTime(m.UpdateTime); err != nil {
				drop("message", m.MessageID, "invalid_update_time")
				return false
			}
		}
		if !inWindow(created) && !inWindow(updated) {
			drop("message", m.MessageID, "outside_window")
			return false
		}
		seen[m.MessageID] = true
		messages = append(messages, m)
		return true
	}
	for _, m := range input.Messages {
		keepMessage(m)
	}

	// 当天窗口内本群发出的话题原帖本身就是当天消息：按当天消息处理，不再当作「背景」去校验。
	context := make([]larkopenapi.ChatMessage, 0, len(input.ContextMessages))
	for _, m := range input.ContextMessages {
		created, err := parseAbeeMessageTime(m.CreateTime)
		if err == nil && m.UpperMessageID == "" && m.MessageID != "" && (m.ChatID == "" || m.ChatID == input.ChatID) && inWindow(created) {
			if !seen[m.MessageID] {
				keepMessage(m)
			}
			continue
		}
		context = append(context, m)
	}
	input.Messages = messages

	sourceIDs := map[string]bool{}
	for _, m := range input.Messages {
		if !m.Deleted {
			sourceIDs[m.MessageID] = true
		}
	}

	// 背景之间有转发链依赖：剔除一条后可能让另一条失去关联，反复过滤到稳定为止。
	for {
		kept := filterAbeeDailyBackground(input, context, sourceIDs, drop)
		if len(kept) == len(context) {
			break
		}
		context = kept
	}
	input.ContextMessages = context

	recent := make([]larkopenapi.ChatMessage, 0, len(input.RecentContextMessages))
	recentSeen := map[string]bool{}
	for _, m := range input.RecentContextMessages {
		one := input
		one.RecentContextMessages = []larkopenapi.ChatMessage{m}
		if _, err := abeeDailyRecentPromptEvidence(one); err != nil || recentSeen[m.MessageID] {
			drop("recent_context", m.MessageID, "invalid")
			continue
		}
		recentSeen[m.MessageID] = true
		recent = append(recent, m)
	}
	input.RecentContextMessages = recent

	refs := make([]AbeeDailyReference, 0, len(input.VerifiedReferences))
	for _, ref := range input.VerifiedReferences {
		if !sourceIDs[ref.SourceMessageID] || strings.TrimSpace(ref.Reference) == "" || (ref.URL != "" && !abeeDailyTrustedObjectURL(ref.URL, input.trustedObjectOrigin)) {
			drop("verified_reference", ref.Reference, "no_source_or_untrusted_url")
			continue
		}
		refs = append(refs, ref)
	}
	if input.VerifiedReferences != nil {
		input.VerifiedReferences = refs
	}

	checks := make([]AbeeDailyCodriveCheck, 0, len(input.CodriveChecks))
	for _, check := range input.CodriveChecks {
		if !sourceIDs[check.SourceMessageID] || strings.TrimSpace(check.Reference) == "" || !validAbeeDailyCodriveCheckStatus(check.Status) {
			drop("codrive_check", check.Reference, "no_source_or_invalid_status")
			continue
		}
		checks = append(checks, check)
	}
	if input.CodriveChecks != nil {
		input.CodriveChecks = checks
	}

	attachmentSources := map[string]bool{}
	for id := range sourceIDs {
		attachmentSources[id] = true
	}
	for _, m := range input.ContextMessages {
		if !m.Deleted {
			attachmentSources[m.MessageID] = true
		}
	}
	attachments := make([]AbeeDailyAttachment, 0, len(input.Attachments))
	for _, a := range input.Attachments {
		if !attachmentSources[a.SourceMessageID] || strings.TrimSpace(a.File.Name) == "" || len(a.File.Data) == 0 {
			drop("attachment", a.SourceMessageID, "no_source_or_content")
			continue
		}
		attachments = append(attachments, a)
	}
	if input.Attachments != nil {
		input.Attachments = attachments
	}
	return input, dropped
}

// sanitizeAbeeDailyInputForJob 清洗并记录剔除了哪些条目（只记 ID 与原因，不记消息内容）。
func sanitizeAbeeDailyInputForJob(input AbeeDailySummaryInput, jobID string) AbeeDailySummaryInput {
	clean, dropped := sanitizeAbeeDailySummaryInput(input)
	if len(dropped) > 0 {
		logx.Infof("[abee-daily-summary] input items dropped instead of failing the report: job_id=%s chat_id=%s count=%d items=%s",
			jobID, input.ChatID, len(dropped), strings.Join(dropped, ","))
	}
	return clean
}

// filterAbeeDailyBackground 与 BuildAbeeDailySummaryPrompt 中背景消息的判定条件一致。
func filterAbeeDailyBackground(input AbeeDailySummaryInput, context []larkopenapi.ChatMessage, sourceIDs map[string]bool, drop func(string, string, string)) []larkopenapi.ChatMessage {
	nodes := map[string]larkopenapi.ChatMessage{}
	for _, m := range context {
		nodes[m.MessageID] = m
	}
	for _, m := range input.Messages {
		nodes[m.MessageID] = m
	}
	kept := make([]larkopenapi.ChatMessage, 0, len(context))
	for _, m := range context {
		created, err := parseAbeeMessageTime(m.CreateTime)
		forwarded := m.UpperMessageID != ""
		if err != nil || m.MessageID == "" || !created.Before(input.WindowEnd) || (!forwarded && ((m.ChatID != "" && m.ChatID != input.ChatID) || !created.Before(input.WindowStart))) {
			drop("background", m.MessageID, "invalid")
			continue
		}
		related := false
		if forwarded {
			visited := map[string]bool{m.MessageID: true}
			for upper := m.UpperMessageID; upper != "" && !visited[upper]; {
				visited[upper] = true
				node, ok := nodes[upper]
				if !ok || node.MsgType != "merge_forward" {
					break
				}
				if sourceIDs[upper] || abeeDailyBackgroundRelated(node, input.Messages, input.ChatID) {
					related = true
					break
				}
				upper = node.UpperMessageID
			}
		} else {
			for _, current := range input.Messages {
				if (m.ThreadID != "" && m.ThreadID == current.ThreadID) || m.MessageID == current.RootID || m.MessageID == current.ParentID {
					related = true
					break
				}
			}
		}
		if !related {
			drop("background", m.MessageID, "no_current_reply")
			continue
		}
		if m.UpdateTime != "" {
			updated, err := parseAbeeMessageTime(m.UpdateTime)
			if err != nil || !updated.Before(input.WindowEnd) {
				drop("background", m.MessageID, "changed_after_window")
				continue
			}
		}
		kept = append(kept, m)
	}
	return kept
}
