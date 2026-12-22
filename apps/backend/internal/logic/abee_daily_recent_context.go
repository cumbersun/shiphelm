package logic

import (
	"context"
	"fmt"
	"sort"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

// Recurring windows can split a chat conversation across distinct roots. Read
// the preceding two windows as background, independently of publication state.
// This never makes an empty window active and never promotes UNKNOWN drafts to
// published evidence. Long-lived topics still use the existing thread history.
func collectAbeeDailyRecentContext(ctx context.Context, reader AbeeDailyHistoryReader, job repo.AbeeDailySummaryJob, c *AbeeDailyCollection) error {
	if job.RunKind != "debug" {
		return nil
	}
	width := job.WindowEnd.Sub(job.WindowStart)
	if reader == nil || width <= 0 || width > time.Hour {
		return fmt.Errorf("daily recent context requires bounded recurring window")
	}
	start := job.WindowStart.Add(-2 * width)
	if job.MembershipJoinedAt != nil && job.MembershipJoinedAt.After(start) {
		start = *job.MembershipJoinedAt
	}
	if !start.Before(job.WindowStart) {
		return nil
	}
	messages, err := reader.ListChatMessages(ctx, job.ChatID, start, job.WindowStart)
	if err != nil {
		return fmt.Errorf("read daily recent conversation: %w", err)
	}
	// This is a seconds-precision history query, too. Keep its exact
	// half-open source scope without rejecting a rounded API edge or using
	// that edge to discover a topic from the current/future window.
	scoped := make([]larkopenapi.ChatMessage, 0, len(messages))
	for _, m := range messages {
		include, e := abeeHistoryMessageInWindow(m, job.ChatID, start, job.WindowStart)
		if e != nil || m.ChatID != job.ChatID {
			return fmt.Errorf("daily recent conversation outside requested scope")
		}
		if include {
			scoped = append(scoped, m)
		}
	}
	messages = scoped
	// Root metadata can acquire its thread_id only when the first reply is
	// posted. Refresh bounded recent roots before declaring a window quiet;
	// an unmentioned first reply need not have a webhook-indexed message ID.
	known := map[string]bool{}
	ids := append([]string(nil), c.ThreadIDs...)
	for _, id := range ids {
		known[id] = true
	}
	discovered := false
	for _, m := range messages {
		if !m.Deleted && m.ThreadID != "" && !known[m.ThreadID] {
			known[m.ThreadID] = true
			ids = append(ids, m.ThreadID)
			discovered = true
		}
	}
	if discovered {
		currentIDs := make([]string, 0, len(c.Messages))
		for _, m := range c.Messages {
			currentIDs = append(currentIDs, m.MessageID)
		}
		refreshed, e := collectAbeeDailyMessagesWithEditIsolation(ctx, reader, job.ChatID, job.WindowStart, job.WindowEnd, ids, currentIDs...)
		if e != nil {
			return fmt.Errorf("collect new recent topic: %w", e)
		}
		refreshed.RecalledMessageIDs = c.RecalledMessageIDs
		*c = refreshed
	}
	if len(c.Messages) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, m := range c.ContextMessages {
		seen[m.MessageID] = true
	}
	for _, m := range messages {
		created, _ := parseAbeeMessageTime(m.CreateTime)
		if m.Deleted || m.Sender.SenderType != "user" || (m.MsgType != "text" && m.MsgType != "post") || seen[m.MessageID] {
			continue
		}
		if m.UpdateTime != "" && m.UpdateTime != "0" {
			updated, e := parseAbeeMessageTime(m.UpdateTime)
			if e != nil || updated.Before(created) || !updated.Before(job.WindowEnd) {
				continue
			}
		}
		seen[m.MessageID] = true
		c.RecentContextMessages = append(c.RecentContextMessages, m)
	}
	sort.Slice(c.RecentContextMessages, func(i, j int) bool {
		a, _ := parseAbeeMessageTime(c.RecentContextMessages[i].CreateTime)
		b, _ := parseAbeeMessageTime(c.RecentContextMessages[j].CreateTime)
		return a.Before(b)
	})
	return nil
}

func abeeDailyRecentPromptEvidence(input AbeeDailySummaryInput) ([]abeeDailyPromptEvidence, error) {
	out := []abeeDailyPromptEvidence{}
	seen := map[string]bool{}
	width := input.WindowEnd.Sub(input.WindowStart)
	for _, m := range input.RecentContextMessages {
		created, e := parseAbeeMessageTime(m.CreateTime)
		if e != nil || width <= 0 || width > time.Hour || m.MessageID == "" || seen[m.MessageID] || m.Deleted || m.ChatID != input.ChatID || m.Sender.SenderType != "user" || (m.MsgType != "text" && m.MsgType != "post") || created.Before(input.WindowStart.Add(-2*width)) || !created.Before(input.WindowStart) {
			return nil, fmt.Errorf("invalid daily recent context")
		}
		if m.UpdateTime != "" && m.UpdateTime != "0" {
			updated, e := parseAbeeMessageTime(m.UpdateTime)
			if e != nil || updated.Before(created) || !updated.Before(input.WindowEnd) {
				return nil, fmt.Errorf("daily recent context changed after window")
			}
		}
		seen[m.MessageID] = true
		content, mentions := readableAbeeDailyMessageContent(m, input.UserDisplayNames)
		out = append(out, abeeDailyPromptEvidence{MessageID: m.MessageID, SenderLarkID: m.Sender.ID, SenderName: input.UserDisplayNames[m.Sender.ID], SenderType: m.Sender.SenderType, CreatedAt: created.In(abeeDailyZone).Format(time.RFC3339), MessageType: m.MsgType, ContentJSON: content, Mentions: mentions})
	}
	return out, nil
}
