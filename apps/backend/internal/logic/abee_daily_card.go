package logic

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const abeeDailyCardFooter = "以上内容由 Abee 自动总结，仅供参考，请以群内原消息为准。"

var abeeDailyListGap = regexp.MustCompile(`\n[\t ]*\n+[\t ]*([-*+] )`)
var abeeDailySafeMentionID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type abeeDailyCard struct {
	Config struct {
		WideScreenMode bool `json:"wide_screen_mode"`
	} `json:"config"`
	Header struct {
		Title struct {
			Tag     string `json:"tag"`
			Content string `json:"content"`
		} `json:"title"`
		Template string `json:"template"`
	} `json:"header"`
	Elements []abeeDailyCardElement `json:"elements"`
}

type abeeDailyCardElement struct {
	Tag  string `json:"tag"`
	Text struct {
		Tag     string `json:"tag"`
		Content string `json:"content"`
	} `json:"text"`
}

// RenderAbeeDailySummaryCard validates one author-written body against the
// structured state delta, then fills only trusted source times and card chrome.
func RenderAbeeDailySummaryCard(localDate string, chatID string, cardBody string, items []AbeeDailySummaryItem, mentionNames ...map[string]string) ([]byte, error) {
	day, err := time.Parse("2006-01-02", strings.TrimSpace(localDate))
	if err != nil || len(items) == 0 || strings.TrimSpace(chatID) == "" || strings.TrimSpace(cardBody) == "" || len(cardBody) > 12000 {
		return nil, fmt.Errorf("Abee daily card requires a valid date and visible items")
	}
	zone := time.FixedZone("UTC+08:00", 8*60*60)
	card := abeeDailyCard{}
	card.Config.WideScreenMode = true
	card.Header.Title.Tag = "plain_text"
	card.Header.Title.Content = "讨论总结 · " + day.In(zone).Format("01-02")
	card.Header.Template = "blue"
	body := compactAbeeDailyListSpacing(strings.TrimSpace(cardBody))
	sourceTimes := make(map[string]string)
	sourceCounts := make(map[string]int)
	itemSourceTimes := make(map[string][]string)
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" || strings.TrimSpace(item.Title) == "" || strings.TrimSpace(item.Summary) == "" {
			return nil, fmt.Errorf("Abee daily card contains an incomplete item")
		}
		label := ""
		switch item.Change {
		case "new":
			label = "新增"
		case "updated", "withdrawn":
			label = "有更新"
		case "completed":
			label = "已完成"
		default:
			return nil, fmt.Errorf("Abee daily card contains a non-publishable transition")
		}
		marker := "{{item:" + item.Key + "}}"
		markerCount := strings.Count(body, marker)
		// A one-item card has an unambiguous body-to-item mapping. Restore its
		// invisible bookkeeping marker when the model omits it; do not alter the
		// authored Markdown or relax multi-item coverage checks.
		if markerCount == 0 && len(items) == 1 {
			body = marker + body
			markerCount = 1
		}
		if markerCount != 1 {
			return nil, fmt.Errorf("Abee daily card must mention each visible item once")
		}
		markerStart := strings.Index(body, marker)
		markerEnd := markerStart + len(marker)
		segmentStart := strings.LastIndex(body[:markerStart], "\n") + 1
		segmentEnd := len(body)
		for _, other := range items {
			if other.Key == item.Key {
				continue
			}
			if next := strings.Index(body[markerEnd:], "{{item:"+other.Key+"}}"); next >= 0 {
				nextMarker := markerEnd + next
				nextLine := strings.LastIndex(body[:nextMarker], "\n") + 1
				if nextLine <= markerStart {
					nextLine = nextMarker
				}
				if nextLine < segmentEnd {
					segmentEnd = nextLine
				}
			}
		}
		segment := body[segmentStart:segmentEnd]
		labels := []string{"〔新增〕", "〔有更新〕", "〔已完成〕"}
		foundLabel := ""
		for _, candidate := range labels {
			if strings.Contains(segment, candidate) {
				if foundLabel != "" {
					return nil, fmt.Errorf("Abee daily card item has conflicting change labels")
				}
				foundLabel = candidate
			}
		}
		if foundLabel != "" && foundLabel != "〔"+label+"〕" {
			return nil, fmt.Errorf("Abee daily card item has a conflicting change label")
		}
		if foundLabel == "" {
			// The structured transition is authoritative. Keep the model-authored
			// prose intact while making the change visible if the model omitted its
			// required label; do not turn a transient formatting miss into a failed
			// job that blocks later debug windows.
			afterMarker := body[markerEnd:segmentEnd]
			prefixEnd := 0
			for prefixEnd < len(afterMarker) && (afterMarker[prefixEnd] == ' ' || afterMarker[prefixEnd] == '\t') {
				prefixEnd++
			}
			for _, bullet := range []string{"- ", "* ", "+ "} {
				if strings.HasPrefix(afterMarker[prefixEnd:], bullet) {
					prefixEnd += len(bullet)
					break
				}
			}
			body = body[:markerEnd+prefixEnd] + "〔" + label + "〕 " + body[markerEnd+prefixEnd:]
		}
		if len(item.SourceMessageIDs) == 0 || len(item.SourceMessageIDs) != len(item.SourceTimes) {
			return nil, fmt.Errorf("Abee daily card item has no aligned source")
		}
		for i, raw := range item.SourceTimes {
			at, parseErr := time.Parse(time.RFC3339, raw)
			if parseErr != nil {
				return nil, fmt.Errorf("Abee daily card contains invalid source time")
			}
			sourceMarker := "{{source:" + item.SourceMessageIDs[i] + "}}"
			if strings.Count(segment, sourceMarker) != 1 {
				return nil, fmt.Errorf("Abee daily card must cite each item source once")
			}
			stamp := at.In(zone).Format("01-02 15:04")
			if old := sourceTimes[sourceMarker]; old != "" && old != stamp {
				return nil, fmt.Errorf("Abee daily card source has conflicting times")
			}
			sourceTimes[sourceMarker] = stamp
			sourceCounts[sourceMarker]++
			itemSourceTimes[item.Key] = append(itemSourceTimes[item.Key], stamp)
		}
	}
	// Models may omit punctuation between source placeholders. Separate every
	// adjacent rendered timestamp while preserving the first "群内讨论" label.
	body = strings.ReplaceAll(body, "}}{{source:", "}}、{{source:")
	for marker, count := range sourceCounts {
		if strings.Count(body, marker) != count {
			return nil, fmt.Errorf("Abee daily card has unmatched source references")
		}
		body = strings.ReplaceAll(body, marker, sourceTimes[marker])
	}
	for _, item := range items {
		marker := "{{item:" + item.Key + "}}"
		start := strings.Index(body, marker)
		if start < 0 {
			continue
		}
		contentStart := start + len(marker)
		contentEnd := len(body)
		for _, other := range items {
			if other.Key == item.Key {
				continue
			}
			if next := strings.Index(body[contentStart:], "{{item:"+other.Key+"}}"); next >= 0 && contentStart+next < contentEnd {
				contentEnd = contentStart + next
			}
		}
		segment := body[contentStart:contentEnd]
		for _, stamp := range itemSourceTimes[item.Key] {
			segment = collapseRepeatedAbeeDailySourceTime(segment, stamp)
		}
		body = body[:contentStart] + segment + body[contentEnd:]
	}
	for _, item := range items {
		body = strings.Replace(body, "{{item:"+item.Key+"}}", "", 1)
	}
	for _, item := range items {
		for _, stamp := range itemSourceTimes[item.Key] {
			body = separateAbeeDailySourceTimes(body, stamp)
		}
	}
	if strings.Contains(body, "{{") || strings.Contains(body, "}}") {
		return nil, fmt.Errorf("Abee daily card has an unknown placeholder")
	}
	var content abeeDailyCardElement
	content.Tag, content.Text.Tag, content.Text.Content = "div", "lark_md", strings.TrimSpace(body)
	if len(mentionNames) > 0 {
		content.Text.Content = renderAbeeDailyMentions(content.Text.Content, mentionNames[0])
	}
	card.Elements = append(card.Elements, content)
	var footer abeeDailyCardElement
	footer.Tag, footer.Text.Tag, footer.Text.Content = "div", "lark_md", "*"+abeeDailyCardFooter+"*"
	card.Elements = append(card.Elements, footer)
	data, err := json.Marshal(card)
	if err != nil {
		return nil, fmt.Errorf("marshal Abee daily card: %w", err)
	}
	return data, nil
}

// Names come from Lark identities collected for this exact group window. The
// model may omit a parenthetical display suffix; render either form as one
// canonical, clickable Lark mention without trusting model-supplied IDs.
func renderAbeeDailyMentions(body string, namesByLarkID map[string]string) string {
	type person struct{ name, id string }
	aliases := make(map[string]person)
	for id, name := range namesByLarkID {
		if name == "" || !abeeDailySafeMentionID.MatchString(id) {
			continue
		}
		// Models can change bracket width without changing the verified identity.
		// Keep the original display label and reject collisions across these aliases.
		normalized := strings.NewReplacer("(", "（", ")", "）").Replace(name)
		base := strings.TrimSpace(strings.SplitN(normalized, "（", 2)[0])
		variants := []string{name, base}
		if suffix := strings.TrimSpace(strings.TrimPrefix(normalized, base)); strings.HasPrefix(suffix, "（") && strings.HasSuffix(suffix, "）") {
			nickname := strings.TrimSuffix(strings.TrimPrefix(suffix, "（"), "）")
			variants = append(variants, base+suffix, base+" "+suffix, base+"("+nickname+")", base+" ("+nickname+")")
		}
		for _, alias := range variants {
			if alias == "" {
				continue
			}
			if prior, exists := aliases[alias]; exists && prior.id != id {
				aliases[alias] = person{} // ambiguous names must remain plain text
			} else if !exists {
				aliases[alias] = person{name: name, id: id}
			}
		}
	}
	keys := make([]string, 0, len(aliases))
	for alias, person := range aliases {
		if person.id != "" {
			keys = append(keys, alias)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	var rendered strings.Builder
	for i := 0; i < len(body); {
		// Links and already-rendered mentions have their own identity/destination.
		// Never turn a name inside either one into a nested mention.
		if strings.HasPrefix(body[i:], "<at ") {
			if end := strings.Index(body[i:], "</at>"); end >= 0 {
				end += i + len("</at>")
				rendered.WriteString(body[i:end])
				i = end
				continue
			}
		}
		if body[i] == '[' {
			if labelEnd := strings.IndexByte(body[i:], ']'); labelEnd >= 0 && strings.HasPrefix(body[i+labelEnd:], "](") {
				if linkEnd := strings.IndexByte(body[i+labelEnd+2:], ')'); linkEnd >= 0 {
					end := i + labelEnd + 2 + linkEnd + 1
					rendered.WriteString(body[i:end])
					i = end
					continue
				}
			}
		}
		if strings.HasPrefix(body[i:], "https://") || strings.HasPrefix(body[i:], "http://") {
			end := i
			for end < len(body) && !unicode.IsSpace(rune(body[end])) {
				end++
			}
			rendered.WriteString(body[i:end])
			i = end
			continue
		}
		matched := false
		for _, alias := range keys {
			prefix := 0
			if body[i] == '@' {
				prefix = 1
			} else if utf8.RuneCountInString(alias) < 4 {
				continue // short bare names are too easy to match accidentally
			}
			if !strings.HasPrefix(body[i+prefix:], alias) {
				continue
			}
			if i > 0 {
				before, _ := utf8.DecodeLastRuneInString(body[:i])
				if unicode.IsLetter(before) || unicode.IsNumber(before) || before == '_' || before == '-' || before == '@' {
					continue
				}
			}
			baseEnd := i + prefix + len(alias)
			tail := strings.TrimLeft(body[baseEnd:], " ")
			if alias != aliases[alias].name && (strings.HasPrefix(tail, "（") || strings.HasPrefix(tail, "(")) {
				continue // a different nickname is not the verified full identity
			}
			end := baseEnd
			// Codrive's resolved username can omit Lark's parenthetical nickname.
			// Keep the visible suffix inside the mention instead of rendering it
			// again after Lark expands the user ID to its display name.
			if alias == aliases[alias].name && strings.HasPrefix(body[end:], "（") {
				if close := strings.Index(body[end:], "）"); close > 0 && utf8.RuneCountInString(body[end:end+close]) <= 12 && !strings.ContainsAny(body[end:end+close], " \t\n\r") {
					end += close + len("）")
				}
			}
			if end == baseEnd && end < len(body) {
				after, _ := utf8.DecodeRuneInString(body[end:])
				if (unicode.IsLetter(after) && !(after > unicode.MaxASCII && (strings.HasSuffix(alias, "）") || strings.HasSuffix(alias, ")")))) || unicode.IsNumber(after) || after == '_' || after == '-' {
					continue
				}
			}
			person := aliases[alias]
			label := person.name
			if end > baseEnd {
				label = body[i+prefix : end]
			}
			rendered.WriteString(`<at id="` + html.EscapeString(person.id) + `">` + html.EscapeString(label) + `</at>`)
			i = end
			matched = true
			break
		}
		if !matched {
			_, size := utf8.DecodeRuneInString(body[i:])
			rendered.WriteString(body[i : i+size])
			i += size
		}
	}
	return rendered.String()
}

func labelAbeeDailyWindowCard(data []byte, start, end time.Time) ([]byte, error) {
	if start.IsZero() || !start.Before(end) {
		return nil, fmt.Errorf("Abee daily card requires a valid window")
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil || len(card.Elements) < 2 {
		return nil, fmt.Errorf("Abee daily card is invalid")
	}
	zone := time.FixedZone("UTC+08:00", 8*60*60)
	suffix := ""
	if strings.HasSuffix(card.Header.Title.Content, " · 任务状态") {
		suffix = " · 任务状态"
	}
	card.Header.Title.Content = "讨论总结 · " + start.In(zone).Format("01-02 15:04") + "–" + end.In(zone).Format("01-02 15:04") + suffix
	encoded, err := json.Marshal(card)
	if err != nil {
		return nil, fmt.Errorf("marshal Abee daily card: %w", err)
	}
	return encoded, nil
}

// Lark renders blank lines as paragraph spacing. Keep Markdown-authored
// paragraph breaks, but collapse blank lines immediately before list items so
// consecutive items read as one compact list in the card.
func compactAbeeDailyListSpacing(body string) string {
	return abeeDailyListGap.ReplaceAllString(body, "\n$1")
}

func collapseRepeatedAbeeDailySourceTime(segment, stamp string) string {
	quotedStamp := regexp.QuoteMeta(stamp)
	pattern := regexp.MustCompile(`(群内讨论\s+` + quotedStamp + `)(?:[\s、，,；;|/]*(?:群内讨论\s+)?` + quotedStamp + `)+`)
	return pattern.ReplaceAllString(segment, "$1")
}

func separateAbeeDailySourceTimes(body, stamp string) string {
	// The model may put arbitrary prose or whitespace between placeholders; once
	// rendered, retain a readable delimiter before the next timestamp.
	pattern := regexp.MustCompile(`(\d{2}-\d{2} \d{2}:\d{2})\s+(\d{2}-\d{2} \d{2}:\d{2})`)
	return pattern.ReplaceAllString(body, "$1、$2")
}
