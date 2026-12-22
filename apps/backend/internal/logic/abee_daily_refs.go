package logic

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

var abeeDailyObjectCode = regexp.MustCompile(`(?i)\b(?:REQ|BUG|WI)-[0-9]+\b`)
var abeeDailyURL = regexp.MustCompile(`https?://[^\s<>"']+`)

// ExtractAbeeDailyAuthorRefs captures explicit Codrive object codes and links
// from complete Lark message bodies, then partitions them by the actual Lark
// sender. Implicit mentions still need separate discovery before D4 is complete.
func ExtractAbeeDailyAuthorRefs(messages []larkopenapi.ChatMessage) ([]AbeeDailyVerifyInput, error) {
	byAuthor := make(map[string]*AbeeDailyVerifyInput)
	seen := make(map[string]bool)
	count := 0
	for _, message := range messages {
		if message.Deleted || message.Sender.SenderType == "app" || strings.TrimSpace(message.Body.Content) == "" {
			continue
		}
		if len(message.Body.Content) > 65536 {
			return nil, fmt.Errorf("Abee daily reference source exceeds size limit")
		}
		var body any
		if err := json.Unmarshal([]byte(message.Body.Content), &body); err != nil {
			// Lark can return a plain-text body for some history messages.
			// Keep the original sender boundary and inspect the text directly.
			body = message.Body.Content
		}
		refs := make(map[string]bool)
		walkAbeeDailyStrings(body, func(value string) {
			for _, code := range abeeDailyObjectCode.FindAllString(value, -1) {
				refs[strings.ToUpper(code)] = true
			}
			for _, raw := range abeeDailyURL.FindAllString(value, -1) {
				raw = strings.TrimRight(raw, ".,;:!?，。；：！？)]}")
				if isAbeeDailyObjectURL(raw) {
					refs[raw] = true
				}
			}
		})
		if len(refs) == 0 {
			continue
		}
		if strings.TrimSpace(message.MessageID) == "" || strings.TrimSpace(message.Sender.ID) == "" || message.Sender.SenderType != "user" {
			return nil, fmt.Errorf("Abee daily reference lacks a verified user source")
		}
		group := byAuthor[message.Sender.ID]
		if group == nil {
			group = &AbeeDailyVerifyInput{AuthorLarkID: message.Sender.ID}
			byAuthor[message.Sender.ID] = group
		}
		group.Messages = append(group.Messages, message)
		for ref := range refs {
			key := message.MessageID + "\x00" + ref
			if seen[key] {
				continue
			}
			seen[key] = true
			group.References = append(group.References, AbeeDailyReference{SourceMessageID: message.MessageID, Reference: ref})
			count++
			if count > 1000 {
				return nil, fmt.Errorf("Abee daily reference count exceeds limit")
			}
		}
	}
	authors := make([]string, 0, len(byAuthor))
	for author := range byAuthor {
		authors = append(authors, author)
	}
	sort.Strings(authors)
	groups := make([]AbeeDailyVerifyInput, 0, len(authors))
	for _, author := range authors {
		group := byAuthor[author]
		sort.Slice(group.References, func(i, j int) bool {
			a, b := group.References[i], group.References[j]
			if a.SourceMessageID != b.SourceMessageID {
				return a.SourceMessageID < b.SourceMessageID
			}
			return a.Reference < b.Reference
		})
		groups = append(groups, *group)
	}
	return groups, nil
}

func walkAbeeDailyStrings(value any, visit func(string)) {
	switch value := value.(type) {
	case string:
		visit(value)
	case []any:
		for _, item := range value {
			walkAbeeDailyStrings(item, visit)
		}
	case map[string]any:
		for _, item := range value {
			walkAbeeDailyStrings(item, visit)
		}
	}
}

func isAbeeDailyObjectURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return false
	}
	path := strings.ToLower(strings.TrimRight(parsed.Path, "/"))
	if strings.HasPrefix(path, "/project-space/requirements/") || strings.HasPrefix(path, "/project-space/bugs/") || strings.HasPrefix(path, "/project-space/projects/") {
		return true
	}
	query := parsed.Query()
	if path == "/project-space/requirements-v2" {
		return query.Get("requirementId") != "" || query.Get("previewRequirementId") != "" || query.Get("workItemId") != ""
	}
	return path == "/project-space/tasks" && query.Get("independentTask") != ""
}
