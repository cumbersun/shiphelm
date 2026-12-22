package logic

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeDailyHistoryMention struct {
	Key  string `json:"key"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ResolveAbeeDailyDisplayNames prefers scoped history mention metadata, then
// uses the shared identity resolver for remaining authors/members. Missing
// mappings remain missing; IDs are never turned into guessed display names.
func ResolveAbeeDailyDisplayNames(ctx context.Context, messages []larkopenapi.ChatMessage, resolver larkabee.UserIdentityResolver) map[string]string {
	names := make(map[string]string)
	// History API mention metadata carries the actual Lark identity and display
	// name, including members who are not bound to Codrive.
	for _, message := range messages {
		for _, raw := range message.Mentions {
			var m abeeDailyHistoryMention
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			id, name := strings.TrimSpace(m.ID), strings.TrimSpace(m.Name)
			if id != "" && id != "all" && name != "" && !isAbeeDailyMentionPlaceholder(name) {
				names[id] = name
			}
		}
	}
	if resolver == nil {
		return names
	}
	seen := make(map[string]bool)
	ids := make([]string, 0, len(messages))
	for _, message := range messages {
		id := strings.TrimSpace(message.Sender.ID)
		if id != "" && message.Sender.SenderType == "user" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
		for _, raw := range message.Mentions {
			var mention abeeDailyHistoryMention
			if json.Unmarshal(raw, &mention) != nil {
				continue
			}
			id = strings.TrimSpace(mention.ID)
			if id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		identity, err := resolver.Resolve(ctx, id)
		if err == nil && names[id] == "" && strings.TrimSpace(identity.UserName) != "" {
			names[id] = strings.TrimSpace(identity.UserName)
		}
	}
	return names
}

// readableAbeeDailyMessageContent replaces only Lark's exact mention tokens
// with names returned by the history API. It also passes the mapping explicitly
// so the model can attribute actions without exposing placeholder IDs.
func readableAbeeDailyMessageContent(message larkopenapi.ChatMessage, displayNames map[string]string) (string, []abeeDailyPromptMention) {
	mentions := make([]abeeDailyPromptMention, 0, len(message.Mentions))
	replacements := make(map[string]string)
	for _, raw := range message.Mentions {
		var mention abeeDailyHistoryMention
		if json.Unmarshal(raw, &mention) != nil {
			continue
		}
		key := strings.TrimSpace(mention.Key)
		name := strings.TrimSpace(mention.Name)
		if resolved := strings.TrimSpace(displayNames[strings.TrimSpace(mention.ID)]); resolved != "" {
			name = resolved
		}
		if key == "" || name == "" || isAbeeDailyMentionPlaceholder(name) {
			continue
		}
		mentions = append(mentions, abeeDailyPromptMention{Name: name})
		replacements[key] = "@" + name
	}
	if len(replacements) == 0 {
		return message.Body.Content, mentions
	}
	var body any
	if json.Unmarshal([]byte(message.Body.Content), &body) != nil {
		content := message.Body.Content
		for key, value := range replacements {
			content = strings.ReplaceAll(content, key, value)
		}
		return content, mentions
	}
	var replace func(any) any
	replace = func(value any) any {
		switch value := value.(type) {
		case string:
			for key, name := range replacements {
				value = strings.ReplaceAll(value, key, name)
			}
			return value
		case []any:
			for i := range value {
				value[i] = replace(value[i])
			}
		case map[string]any:
			for key := range value {
				value[key] = replace(value[key])
			}
		}
		return value
	}
	readable, err := json.Marshal(replace(body))
	if err != nil {
		return message.Body.Content, mentions
	}
	return string(readable), mentions
}

func isAbeeDailyMentionPlaceholder(name string) bool {
	name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "@"))
	return name == "" || strings.HasPrefix(name, "_user_")
}
