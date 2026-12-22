package logic

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

// PrepareAbeeTodoTaskInput uses only the persisted intent and freshly
// re-collected source navigation. All-day timestamps encode the due date at
// UTC midnight; the target Lark tenant's displayed date needs test validation.
func PrepareAbeeTodoTaskInput(item repo.AbeeTodoItem, evidence AbeeTodoEvidence, appLinkHost string) (larkopenapi.TodoTaskInput, error) {
	if item.Status != "PRECHECKING" || item.ID == "" || item.ChatID == "" ||
		item.ChatID != evidence.ChatID || item.MembershipGeneration != evidence.MembershipGeneration ||
		item.SourceMessageID == "" || item.SourceVersion == "" || item.CreateToken == "" ||
		strings.TrimSpace(item.Summary) == "" || len(item.OwnerIDs()) == 0 {
		return larkopenapi.TodoTaskInput{}, fmt.Errorf("Abee TODO task input requires fresh claimed intent")
	}
	matched := false
	for _, source := range evidence.Sources {
		if source.Handle == item.SourceMessageID && source.Version == item.SourceVersion {
			matched = true
			break
		}
	}
	if !matched {
		return larkopenapi.TodoTaskInput{}, fmt.Errorf("Abee TODO source version does not match claimed intent")
	}
	date, err := time.Parse(time.DateOnly, item.DueDate)
	if err != nil || date.Format(time.DateOnly) != item.DueDate {
		return larkopenapi.TodoTaskInput{}, fmt.Errorf("Abee TODO due date is not an exact calendar day")
	}
	dueMillis, hasTime := date.UnixMilli(), false
	if item.DueAt != nil {
		if item.DueAt.IsZero() || item.DueAt.In(abeeDailyZone).Format(time.DateOnly) != item.DueDate {
			return larkopenapi.TodoTaskInput{}, fmt.Errorf("Abee TODO exact deadline conflicts with calendar day")
		}
		dueMillis, hasTime = item.DueAt.UnixMilli(), true
	}
	link, err := evidence.SourceMessageURL(item.SourceMessageID, appLinkHost)
	description := item.Description
	if err != nil {
		note := "来源为话题回复，来源链接定位到所属话题根消息。\n原回复：\n"
		link, err = abeeTodoThreadRootSource(item, evidence, appLinkHost)
		if err != nil {
			if link, err = abeeTodoSourceChatURL(item, evidence, appLinkHost); err != nil {
				return larkopenapi.TodoTaskInput{}, err
			}
			note = "无法直接定位到原消息，来源链接打开所在群。\n原消息：\n"
		}
		reply := strings.Join(evidence.parts[item.SourceMessageID], "\n")
		for _, source := range evidence.Sources {
			if source.Handle == item.SourceMessageID {
				reply = readableAbeeTodoMentionText(reply, source.Mentions)
				break
			}
		}
		description = strings.TrimSpace(description + "\n\n" + note + reply)
	}
	return larkopenapi.TodoTaskInput{
		Summary: item.Summary, Description: description,
		AssigneeOpenID: item.AssigneeOpenID, AssigneeOpenIDs: append([]string(nil), item.AssigneeOpenIDs...), DueUnixMillis: dueMillis, DueHasTime: hasTime,
		SourceURL: link, ClientToken: item.CreateToken, Extra: item.ID,
	}, nil
}

// A reply remains the witnessed intent. Only navigation falls back to its
// freshly witnessed root, with the full reply retained in the Task description.
func abeeTodoThreadRootSource(item repo.AbeeTodoItem, evidence AbeeTodoEvidence, host string) (string, error) {
	for _, source := range evidence.Sources {
		if source.Handle != item.SourceMessageID || source.Version != item.SourceVersion || source.ThreadID == "" || source.RootID == "" || source.FromOtherChat {
			continue
		}
		if strings.TrimSpace(strings.Join(evidence.parts[source.Handle], "\n")) == "" {
			break
		}
		for _, root := range append(append([]AbeeTodoEvidenceSource(nil), evidence.Sources...), evidence.ContextSources...) {
			if root.Handle != source.RootID || root.ThreadID != source.ThreadID || root.FromOtherChat || root.RootID != "" || root.ParentID != "" {
				continue
			}
			nav, ok := evidence.sourceNavigation[root.Handle]
			if !ok || nav.MessageID != root.Handle || nav.ThreadID != source.ThreadID || nav.Deleted {
				break
			}
			// This is a real top-level message carrying its own chat position.
			nav.ThreadID = ""
			return larkopenapi.TodoMessageSourceURL(nav, evidence.ChatID, host)
		}
	}
	return "", fmt.Errorf("Abee TODO reply has no freshly witnessed thread root navigation")
}

// A missing message position is a navigation gap, not doubt about the intent.
// The freshly witnessed source must still be live in this exact group and carry
// its own text, which the Task description keeps.
func abeeTodoSourceChatURL(item repo.AbeeTodoItem, evidence AbeeTodoEvidence, host string) (string, error) {
	nav, ok := evidence.sourceNavigation[item.SourceMessageID]
	if !ok || nav.MessageID != item.SourceMessageID || nav.ChatID != item.ChatID || nav.Deleted {
		return "", fmt.Errorf("Abee TODO source is not live in its group")
	}
	for _, source := range evidence.Sources {
		if source.Handle != item.SourceMessageID || source.Version != item.SourceVersion {
			continue
		}
		if source.FromOtherChat || strings.TrimSpace(strings.Join(evidence.parts[source.Handle], "\n")) == "" {
			break
		}
		return larkopenapi.TodoChatURL(item.ChatID, host)
	}
	return "", fmt.Errorf("Abee TODO source has no text to keep beside a group link")
}

var abeeTodoMentionToken = regexp.MustCompile(`@_user_[0-9]+`)

// Mention keys belong to one source message, never the entire conversation.
// Replace complete tokens in a single pass so _user_1 cannot corrupt _user_10
// or introduce another replacement through a member's display name.
func readableAbeeTodoMentionText(text string, mentions []json.RawMessage) string {
	names := map[string]string{}
	ids := map[string]string{}
	ambiguous := map[string]bool{}
	for _, raw := range mentions {
		var m struct{ Key, Name, ID string }
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		key := strings.TrimSpace(m.Key)
		name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m.Name), "@"))
		if key == "" || m.ID == "" || isAbeeDailyMentionPlaceholder(name) {
			continue
		}
		if ids[key] != "" && (ids[key] != m.ID || names[key] != name) {
			ambiguous[key] = true
		}
		ids[key] = m.ID
		names[key] = name
	}
	return abeeTodoMentionToken.ReplaceAllStringFunc(text, func(key string) string {
		if name := names[key]; name != "" && !ambiguous[key] {
			return "@" + name
		}
		return "@原消息提及成员"
	})
}
