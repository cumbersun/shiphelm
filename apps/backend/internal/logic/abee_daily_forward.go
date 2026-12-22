package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeDailyMessageReader interface {
	GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error)
}

type abeeDailyChatDetailReader interface {
	GetChat(context.Context, string) (larkopenapi.ChatSummary, error)
}

// Resolve names only for chats identified inside a received forward envelope.
// A failed metadata lookup must not block a summary or turn an ID into a name.
func abeeDailyForwardSourceNames(ctx context.Context, reader AbeeDailyHistoryReader, chatID string, messages []larkopenapi.ChatMessage) map[string]string {
	wanted := map[string]bool{}
	for _, message := range messages {
		if message.UpperMessageID != "" && message.ChatID != "" && message.ChatID != chatID {
			wanted[message.ChatID] = true
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	names := map[string]string{}
	if chats, err := reader.ListChats(ctx); err == nil {
		for _, chat := range chats {
			if wanted[chat.ChatID] && strings.TrimSpace(chat.Name) != "" && chat.Name != chat.ChatID {
				names[chat.ChatID] = strings.TrimSpace(chat.Name)
			}
		}
	}
	if detail, ok := reader.(abeeDailyChatDetailReader); ok {
		for sourceID := range wanted {
			if names[sourceID] != "" {
				continue
			}
			if chat, err := detail.GetChat(ctx, sourceID); err == nil && strings.TrimSpace(chat.Name) != "" && chat.Name != sourceID {
				names[sourceID] = strings.TrimSpace(chat.Name)
			}
		}
	}
	return names
}

// Expand only the envelope delivered to this chat. Foreign chat IDs in its
// children are provenance, never permission to enumerate the source chat.
func expandAbeeDailyForwards(ctx context.Context, reader AbeeDailyHistoryReader, result *AbeeDailyCollection, end time.Time) {
	lookup, ok := reader.(abeeDailyMessageReader)
	for _, parent := range append(append([]larkopenapi.ChatMessage(nil), result.Messages...), result.ContextMessages...) {
		if parent.MsgType != "merge_forward" || parent.Deleted {
			continue
		}
		if !ok {
			result.Warnings = append(result.Warnings, "转发消息 "+parent.MessageID+" 暂无法读取正文")
			continue
		}
		items, err := lookup.GetMessageContents(ctx, parent.MessageID)
		if err != nil {
			result.Warnings = append(result.Warnings, "转发消息 "+parent.MessageID+" 正文读取失败，不能据此认定没有内容")
			continue
		}
		children, err := abeeDailyForwardChildren(parent, items)
		if err != nil {
			result.Warnings = append(result.Warnings, "转发消息 "+parent.MessageID+" 正文不完整，不能据此认定没有内容")
			continue
		}
		for _, child := range children {
			created, createErr := parseAbeeMessageTime(child.CreateTime)
			updated, updateErr := parseAbeeMessageTime(child.UpdateTime)
			if createErr != nil || !created.Before(end) || (child.UpdateTime != "" && (updateErr != nil || !updated.Before(end))) {
				err = fmt.Errorf("forward child is outside frozen snapshot")
				break
			}
		}
		if err != nil {
			result.Warnings = append(result.Warnings, "转发消息 "+parent.MessageID+" 包含无法还原本窗口时点的内容，本轮未采用其正文")
			continue
		}
		result.ContextMessages = append(result.ContextMessages, children...)
	}
}

func abeeDailyForwardChildren(parent larkopenapi.ChatMessage, items []larkopenapi.ChatMessage) ([]larkopenapi.ChatMessage, error) {
	nodes := map[string]larkopenapi.ChatMessage{}
	for _, m := range items {
		if m.MessageID == "" {
			return nil, fmt.Errorf("forward child has no ID")
		}
		if _, exists := nodes[m.MessageID]; exists {
			return nil, fmt.Errorf("duplicate forward child")
		}
		nodes[m.MessageID] = m
	}
	envelope, ok := nodes[parent.MessageID]
	if !ok || envelope.MsgType != "merge_forward" || (envelope.ChatID != "" && envelope.ChatID != parent.ChatID) {
		return nil, fmt.Errorf("forward envelope does not match destination")
	}
	var children []larkopenapi.ChatMessage
	for _, m := range items {
		if m.MessageID == parent.MessageID {
			continue
		}
		seen := map[string]bool{m.MessageID: true}
		upper := m.UpperMessageID
		for upper != parent.MessageID {
			node, exists := nodes[upper]
			if !exists || seen[upper] || node.MsgType != "merge_forward" {
				return nil, fmt.Errorf("unrelated forward child")
			}
			seen[upper] = true
			upper = node.UpperMessageID
		}
		children = append(children, m)
	}
	if len(children) == 0 {
		return nil, fmt.Errorf("forward content unavailable")
	}
	return children, nil
}
