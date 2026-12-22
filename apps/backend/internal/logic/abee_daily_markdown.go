package logic

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"html"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// This version is assigned by Backend, never requested from the model.
const abeeDailyMarkdownVersion = "markdown"
const abeeDailyFactsVersion = "facts_v1"
const abeeDailyInputScopeNotice = "*信息范围：部分资料或核实信息未完整取得；本次仅总结已有证据，相关缺口仍待核实。*"

func parseAbeeDailyMarkdown(raw string, input AbeeDailySummaryInput, researchURLs map[string]bool) (AbeeDailySummaryResult, error) {
	// raw comes from a matched, successful final-delivery tool call, never assistant prose.
	var answer struct {
		Decision string          `json:"decision"`
		Markdown *string         `json:"markdown"`
		Facts    json.RawMessage `json:"facts"`
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	if err := decoder.Decode(&answer); err != nil {
		return AbeeDailySummaryResult{}, fmt.Errorf("parse Abee daily decision: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return AbeeDailySummaryResult{}, fmt.Errorf("Abee daily decision has trailing content")
	}
	if answer.Markdown == nil {
		return AbeeDailySummaryResult{}, fmt.Errorf("Abee daily decision is missing markdown")
	}
	body := strings.TrimSpace(*answer.Markdown)
	structured := len(answer.Facts) > 0
	var deliveredFacts []abeeDailyFact
	if structured {
		if answer.Decision != "publish" || body != "" {
			return AbeeDailySummaryResult{}, fmt.Errorf("daily facts require publish and empty legacy markdown")
		}
		var facts []abeeDailyFact
		decoder := json.NewDecoder(strings.NewReader(string(answer.Facts)))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&facts); err != nil {
			return AbeeDailySummaryResult{}, fmt.Errorf("parse daily facts: %w", err)
		}
		rendered, err := renderAbeeDailyFacts(facts, input)
		if err != nil {
			return AbeeDailySummaryResult{}, err
		}
		body = rendered
		deliveredFacts = facts
	}
	result := AbeeDailySummaryResult{SchemaVersion: abeeDailyMarkdownVersion, InputWarnings: append([]string(nil), input.InputWarnings...)}
	switch answer.Decision {
	case "skip":
		if body != "" {
			return AbeeDailySummaryResult{}, fmt.Errorf("Abee daily skip decision must have empty markdown")
		}
		result.Outcome = "no_change"
		if len(result.InputWarnings) > 0 {
			result.Outcome = "incomplete"
		}
		return result, nil
	case "publish":
		if body == "" || strings.Contains(body, "NO_SUMMARY") {
			return AbeeDailySummaryResult{}, fmt.Errorf("Abee daily publish decision has empty body or control marker")
		}
		result.Outcome = "changes"
	case "":
		return AbeeDailySummaryResult{}, fmt.Errorf("Abee daily decision is missing")
	default:
		return AbeeDailySummaryResult{}, fmt.Errorf("Abee daily decision is invalid")
	}
	if structured {
		result.SchemaVersion = abeeDailyFactsVersion
		for _, f := range deliveredFacts {
			row := repo.AbeeDailyDisplayFact{Key: f.Key, Category: f.Category, Title: f.Title, Conclusion: f.Conclusion, SourceMessageIDs: append([]string(nil), f.SourceMessageIDs...), Reference: f.Reference, StrongBlocker: f.StrongBlocker, SyncedMessageID: f.SyncedMessageID}
			row.SourceURL, row.SourceRootMessageID = abeeDailyFactSourceNavigation(input, f.SyncedMessageID)
			for _, m := range input.Messages {
				if m.MessageID == f.SyncedMessageID {
					raw := m.CreateTime
					if m.UpdateTime != "" && m.UpdateTime != "0" {
						raw = m.UpdateTime
					}
					ms, _ := strconv.ParseInt(raw, 10, 64)
					row.SyncedAt = time.UnixMilli(ms)
				}
			}
			for _, ref := range input.VerifiedReferences {
				if f.Reference != "" && ref.Reference == f.Reference && containsAbeeDailySource(f.SourceMessageIDs, ref.SourceMessageID) && abeeDailyTrustedObjectURL(ref.URL, input.trustedObjectOrigin) {
					row.ObjectURL = ref.URL
				}
			}
			for _, check := range input.CodriveChecks {
				if check.Status != "verified" || check.ObjectID == "" || check.Reference != f.Reference || !containsAbeeDailySource(f.SourceMessageIDs, check.SourceMessageID) {
					continue
				}
				if row.ObjectID != "" && (row.ObjectID != check.ObjectID || row.ObjectType != check.ObjectType) {
					return AbeeDailySummaryResult{}, fmt.Errorf("daily fact has ambiguous verified object identity")
				}
				row.ObjectType, row.ObjectID = check.ObjectType, check.ObjectID
			}
			row.EvidenceLinks = abeeDailyEvidenceLinks(input, f.SourceMessageIDs)
			result.displayFacts = append(result.displayFacts, row)
		}
		for _, f := range deliveredFacts {
			result.Items = append(result.Items, AbeeDailySummaryItem{Key: "fact:" + f.Key, Change: "updated", Title: f.Title, Kind: f.Category, Summary: f.Conclusion, SourceMessageIDs: append([]string(nil), f.SourceMessageIDs...), SyncedMessageID: f.SyncedMessageID})
		}
	}
	result.CardBody = body
	// A tool-using agent may prepend a report of what it did before the actual
	// summary. That report is not part of the card and must be rewritten.
	firstParagraph := strings.SplitN(body, "\n\n", 2)[0]
	if len([]rune(firstParagraph)) < 160 && !strings.HasPrefix(firstParagraph, "**") && ((strings.Contains(firstParagraph, "正文") && (strings.Contains(firstParagraph, "下面") || strings.Contains(firstParagraph, "以下"))) || strings.HasPrefix(firstParagraph, "已核对历史记录")) {
		return AbeeDailySummaryResult{}, fmt.Errorf("Abee daily summary contains an agent process preface")
	}
	// Only evidence-backed links remain clickable. Unknown links degrade to labels,
	// preserving useful prose without publishing invented destinations.
	allowed := map[string]bool{}
	for _, fact := range result.displayFacts {
		if fact.SourceURL != "" {
			allowed[fact.SourceURL] = true
		}
		for _, link := range fact.EvidenceLinks {
			if containsAbeeDailySource(fact.SourceMessageIDs, link.SourceMessageID) && safeAbeeDailyEvidenceURL(link.URL) {
				allowed[link.URL] = true
			}
		}
	}
	for _, message := range append(append([]larkopenapi.ChatMessage(nil), input.Messages...), input.ContextMessages...) {
		for _, link := range abeeDailyURLPattern.FindAllString(message.Body.Content, -1) {
			allowed[html.UnescapeString(strings.TrimRight(link, ".,;:!?)]}"))] = true
		}
	}
	for _, ref := range input.VerifiedReferences {
		if ref.URL != "" {
			allowed[ref.URL] = true
		}
	}
	if input.GroupRequirement != nil && input.GroupRequirement.URL != "" &&
		abeeDailyTrustedObjectURL(input.GroupRequirement.URL, input.trustedObjectOrigin) {
		allowed[input.GroupRequirement.URL] = true
	}
	for link := range researchURLs {
		allowed[link] = true
	}
	links := regexp.MustCompile(`\[([^\]]+)\]\(([^\s)]+)\)`)
	result.CardBody = links.ReplaceAllStringFunc(body, func(match string) string {
		parts := links.FindStringSubmatch(match)
		if allowed[html.UnescapeString(parts[2])] {
			return match
		}
		return parts[1]
	})
	// Mention identities are rendered exclusively from the trusted Lark map.
	selfClosing := regexp.MustCompile(`(?is)<at\b[^>]*?/\s*>`)
	result.CardBody = selfClosing.ReplaceAllString(result.CardBody, "")
	tags := regexp.MustCompile(`(?is)<at\b[^>]*>(.*?)</at>`)
	result.CardBody = tags.ReplaceAllString(result.CardBody, "@$1")
	result.CardBody = strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(result.CardBody)
	return result, nil
}

// The existing JSON column stores an internal baseline, not an LLM output contract.
// Keep the last published prose so the next window can distinguish new information.
func prepareAbeeDailyMarkdown(localDate, chatID string, previousJSON []byte, result AbeeDailySummaryResult, names map[string]string) (AbeeDailyPreparedPublication, error) {
	if result.Outcome == "no_change" {
		return AbeeDailyPreparedPublication{Outcome: "no_change", StateSnapshot: previousJSON}, nil
	}
	if result.Outcome != "changes" || strings.TrimSpace(result.CardBody) == "" {
		return AbeeDailyPreparedPublication{}, fmt.Errorf("Abee daily publication has no body")
	}
	day, err := time.Parse("2006-01-02", localDate)
	if err != nil || strings.TrimSpace(chatID) == "" {
		return AbeeDailyPreparedPublication{}, fmt.Errorf("Abee daily publication requires date and group")
	}
	card := abeeDailyCard{}
	card.Config.WideScreenMode = true
	card.Header.Title.Tag = "plain_text"
	card.Header.Title.Content = "讨论总结 · " + day.Format("01-02")
	if result.SchemaVersion == abeeDailyFactsVersion {
		card.Header.Title.Content = "昨日讨论总结 · " + day.Format("01-02")
	}
	card.Header.Template = "blue"
	var content, footer abeeDailyCardElement
	content.Tag, content.Text.Tag = "div", "lark_md"
	content.Text.Content = renderAbeeDailyMentions(result.CardBody, names)
	footer.Tag, footer.Text.Tag, footer.Text.Content = "div", "lark_md", "*"+abeeDailyCardFooter+"*"
	card.Elements = []abeeDailyCardElement{content}
	if len(result.InputWarnings) > 0 {
		var limit abeeDailyCardElement
		limit.Tag, limit.Text.Tag = "div", "lark_md"
		// Do not expose raw transport errors, identities or internal diagnostics.
		limit.Text.Content = abeeDailyInputScopeNotice
		card.Elements = append(card.Elements, limit)
	}
	card.Elements = append(card.Elements, footer)
	encoded, err := json.Marshal(card)
	if err != nil {
		return AbeeDailyPreparedPublication{}, err
	}
	baseline := []AbeeDailySummaryItem{{Key: "published_summary", Title: "已发布讨论总结", Change: "updated", Summary: result.CardBody}}
	if result.SchemaVersion == abeeDailyFactsVersion {
		baseline = append(baseline, result.Items...)
	}
	snapshot, err := json.Marshal(baseline)
	if err != nil {
		return AbeeDailyPreparedPublication{}, err
	}
	return AbeeDailyPreparedPublication{Outcome: "changes", StateSnapshot: snapshot, CardContent: encoded, DisplayFacts: result.displayFacts}, nil
}

// History links are evidence only after a successful call to the scoped reader;
// model tool arguments or error bodies cannot authorize new destinations.
func abeeDailyHistoryResultURLs(snapshot []map[string]any) map[string]bool {
	calls := map[string]bool{}
	urls := map[string]bool{}
	for _, message := range snapshot {
		if message["type"] != "ai" && message["type"] != "assistant" {
			continue
		}
		for _, raw := range anyToolCalls(message) {
			call, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			name, _ := call["name"].(string)
			name = canonicalAbeeToolName(name)
			id, _ := call["id"].(string)
			if id != "" && (name == "mcp_codrive_abee_daily_summaries" || name == "codrive.abee.daily_summaries") {
				calls[id] = true
			}
		}
	}
	for _, message := range snapshot {
		id, _ := message["tool_call_id"].(string)
		if message["type"] != "tool" || message["is_error"] == true || !calls[id] {
			continue
		}
		content, _ := message["content"].(string)
		var result struct {
			OK     bool   `json:"ok"`
			Status string `json:"status"`
			Result struct {
				Items []AbeeDailyReadItem `json:"items"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(content), &result) != nil || !result.OK || result.Status != "succeeded" {
			continue
		}
		for _, row := range result.Result.Items {
			for _, link := range abeeDailyURLPattern.FindAllString(row.Text, -1) {
				urls[html.UnescapeString(strings.TrimRight(link, ".,;:!?)]}"))] = true
			}
		}
	}
	return urls
}
