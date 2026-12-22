package logic

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

var errDailyUnverifiedFactReference = errors.New("daily fact object reference unverified")

// Shared by both generation paths and retry feedback; rendering stays in Backend.
const abeeDailyFactsInstruction = "facts 为非空数组，每项只含 key、category、title、conclusion、source_message_ids、synced_message_id，以及可选 reference、strong_blocker。category 仅 important_change/plan/todo/blocker/stage_result。source_message_ids 必须是当前群当前窗口未撤回的真实消息，synced_message_id 必须在其中，指向该结论最后实际同步的消息。reference 仅使用该事项已核实的原对象锚点，无对象则省略；strong_blocker 只用于仍阻断工作的 blocker。title/conclusion 仅纯文本，不写链接、原消息跳转、by、消息同步时间戳、栏目、旧变化标签或人员 mention 标记；姓名按可靠输入写自然姓名，Backend 生成可信对象链接、实际来源时间和最终版式。正文提及其他需求时，优先用其已核实 object_title 中可读的中文短名并保留区分信息，原标题无中文则保留可读原标题，不编造中文名称。内部 object_id 和 UUID 片段只用于匹配，不得作为正文中的名称；不得以本群需求替代明确引用的其他需求。recent_context 是同群前两个短窗的原始对话背景，只用于消解指代和承接已确认结论，不是新消息或已发布基线，不得仅凭背景重新发卡。对同一对象同一问题，按原消息时序保留最后明确结论；后窗重问或澄清对象不撤销此前答复，只有后续明确变更才覆盖。背景未覆盖的历史应承认未知，不编造。内容筛选、阶段结果资格、状态冲突处理和成稿方法统一按本轮绑定的日报 Skill 执行。"

// Facts are an optional, versioned delivery contract. They retain provenance
// internally; model prose never chooses a message URL or a display timestamp.
type abeeDailyFact struct {
	Key              string   `json:"key"`
	Category         string   `json:"category"`
	Title            string   `json:"title"`
	Conclusion       string   `json:"conclusion"`
	SourceMessageIDs []string `json:"source_message_ids"`
	SyncedMessageID  string   `json:"synced_message_id"`
	Reference        string   `json:"reference,omitempty"`
	StrongBlocker    bool     `json:"strong_blocker,omitempty"`
}

var abeeDailyFactForbiddenMarkup = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://|<at\b`)

func renderAbeeDailyFacts(facts []abeeDailyFact, input AbeeDailySummaryInput) (string, error) {
	if len(facts) == 0 || input.ChatID == "" || !input.WindowStart.Before(input.WindowEnd) {
		return "", fmt.Errorf("daily facts require current group evidence")
	}
	categories := []string{"important_change", "plan", "todo", "blocker", "stage_result"}
	labels := map[string]string{"important_change": "重要变化", "plan": "计划", "todo": "待办", "blocker": "阻塞", "stage_result": "阶段结果"}
	sources := map[string]time.Time{}
	sourceLinks := map[string]string{}
	sourceRoots := map[string]string{}
	for _, m := range input.Messages {
		if m.Deleted || m.ChatID != input.ChatID || slices.Contains(input.RecalledMessageIDs, m.MessageID) {
			continue
		}
		ms, err := strconv.ParseInt(m.CreateTime, 10, 64)
		if err != nil || ms <= 0 {
			continue
		}
		stamp := time.UnixMilli(ms)
		if m.UpdateTime != "" && m.UpdateTime != "0" {
			updated, e := strconv.ParseInt(m.UpdateTime, 10, 64)
			if e != nil || updated < ms {
				continue
			}
			stamp = time.UnixMilli(updated)
		}
		if stamp.Before(input.WindowStart) || !stamp.Before(input.WindowEnd) {
			continue
		}
		if _, exists := sources[m.MessageID]; exists {
			return "", fmt.Errorf("daily facts have duplicate source identity")
		}
		sources[m.MessageID] = stamp
		sourceLinks[m.MessageID], sourceRoots[m.MessageID] = abeeDailyFactSourceNavigation(input, m.MessageID)
	}
	keys := map[string]bool{}
	conclusions := map[string][]string{}
	publishedConclusions, publishedSources := map[string]bool{}, map[string]bool{}
	hasPublishedFacts := false
	for _, item := range input.PreviousItems {
		if !strings.HasPrefix(item.Key, "fact:") {
			continue
		}
		hasPublishedFacts = true
		if fingerprint := abeeDailyFactFingerprint(item.Summary); fingerprint != "" {
			publishedConclusions[fingerprint] = true
		}
		for _, id := range item.SourceMessageIDs {
			publishedSources[id] = true
		}
	}
	columns := map[string][]string{}
	strong := false
	for _, f := range facts {
		key := strings.TrimSpace(f.Key)
		title := strings.TrimSpace(f.Title)
		conclusion := strings.TrimSpace(f.Conclusion)
		normalized := abeeDailyFactFingerprint(conclusion)
		if key == "" || keys[key] || normalized == "" || title == "" || labels[f.Category] == "" || len(f.SourceMessageIDs) == 0 || (f.StrongBlocker && f.Category != "blocker") {
			return "", fmt.Errorf("daily facts have duplicate or invalid content")
		}
		if strings.ContainsAny(title, "\r\n") || strings.Contains(conclusion, "\r") || abeeDailyFactForbiddenMarkup.MatchString(title+conclusion) {
			return "", fmt.Errorf("daily fact prose cannot embed links or mention identities")
		}
		if err := validateDailyFactObjectLabel(f, input); err != nil {
			return "", err
		}
		stamp, ok := sources[f.SyncedMessageID]
		if !ok || !slices.Contains(f.SourceMessageIDs, f.SyncedMessageID) {
			return "", fmt.Errorf("daily fact sync requires its current source")
		}
		unique := map[string]bool{}
		for _, id := range f.SourceMessageIDs {
			if _, ok := sources[id]; !ok || unique[id] {
				return "", fmt.Errorf("daily fact source unavailable")
			}
			unique[id] = true
		}
		if publishedConclusions[normalized] {
			return "", fmt.Errorf("daily fact repeats published content")
		}
		if f.Category == "stage_result" && hasPublishedFacts {
			fresh := false
			for _, id := range f.SourceMessageIDs {
				if !publishedSources[id] {
					fresh = true
					break
				}
			}
			if !fresh {
				return "", fmt.Errorf("daily stage result requires new evidence")
			}
		}
		keys[key] = true
		safeTitle := abeeDailyFactText(title)
		var destination string
		if f.Reference != "" {
			verified := false
			for _, ref := range input.VerifiedReferences {
				if (ref.Reference != f.Reference && ref.URL != f.Reference) || !unique[ref.SourceMessageID] {
					continue
				}
				verified = true
				if ref.URL != "" {
					if !abeeDailyTrustedObjectURL(ref.URL, input.trustedObjectOrigin) {
						return "", fmt.Errorf("daily fact object URL unverified")
					}
					if destination != "" && destination != ref.URL {
						return "", fmt.Errorf("daily fact object ambiguous")
					}
					destination = ref.URL
				}
			}
			if !verified {
				return "", errDailyUnverifiedFactReference
			}
			if destination != "" {
				if _, err := url.ParseRequestURI(destination); err != nil {
					return "", fmt.Errorf("daily fact object URL invalid")
				}
				safeTitle = "[" + safeTitle + "](" + destination + ")"
			}
		}
		// Identical status prose can describe distinct verified objects. An
		// unattributed fact or an alias of the same object remains a duplicate.
		for _, priorObject := range conclusions[normalized] {
			if destination == "" || priorObject == "" || priorObject == destination {
				return "", fmt.Errorf("daily facts have duplicate or invalid content")
			}
		}
		conclusions[normalized] = append(conclusions[normalized], destination)
		evidenceLinks := abeeDailyEvidenceLinks(input, f.SourceMessageIDs)
		if destination == "" {
			safeTitle = renderAbeeDailyEvidenceLinks(safeTitle, evidenceLinks, f.SourceMessageIDs)
		}
		prose := renderAbeeDailyEvidenceLinks(abeeDailyFactText(conclusion), evidenceLinks, f.SourceMessageIDs)
		columns[f.Category] = append(columns[f.Category], "· **"+safeTitle+"**："+strings.ReplaceAll(prose, "\n", "\n  ")+" "+dailyFactsSourceTime(stamp, sourceLinks[f.SyncedMessageID], sourceRoots[f.SyncedMessageID]))
		strong = strong || f.StrongBlocker
	}
	if strong {
		categories = []string{"blocker", "important_change", "plan", "todo", "stage_result"}
	}
	var blocks []string
	if len(facts) >= 4 && input.GroupRequirement != nil && input.GroupRequirement.Title != "" && abeeDailyTrustedObjectURL(input.GroupRequirement.URL, input.trustedObjectOrigin) {
		blocks = append(blocks, "本需求：["+abeeDailyFactText(input.GroupRequirement.Title)+"]("+input.GroupRequirement.URL+")")
	}
	for _, category := range categories {
		rows := columns[category]
		if len(rows) == 0 {
			continue
		}
		block := strings.Join(rows, "\n")
		if len(facts) >= 4 {
			block = "**【" + labels[category] + "】**\n" + block
		}
		blocks = append(blocks, block)
	}
	return strings.Join(blocks, "\n\n"), nil
}

// Fingerprints are only a strict duplicate guard. They deliberately ignore
// case, whitespace and punctuation; semantic paraphrase detection remains the
// reviewing expert's responsibility, not a claim this mechanical check makes.
func abeeDailyFactFingerprint(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func abeeDailyFactText(s string) string {
	// Keep natural language and scope boundaries, but never interpret model text
	// as headings, source links, column markup or identity-bearing mention tags.
	return strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`", "#", "\\#", "<", "&lt;", ">", "&gt;").Replace(s)
}

// Source links use provider navigation metadata. A reply may link to its
// verified topic root, but must retain that distinction in the final card.
func abeeDailyFactSourceURL(input AbeeDailySummaryInput, id string) string {
	link, _ := abeeDailyFactSourceNavigation(input, id)
	return link
}

func abeeDailyFactSourceNavigation(input AbeeDailySummaryInput, id string) (string, string) {
	var message *larkopenapi.ChatMessage
	for i := range input.Messages {
		m := &input.Messages[i]
		if m.MessageID == id {
			if message != nil || m.Deleted || m.ChatID != input.ChatID || m.UpperMessageID != "" || slices.Contains(input.RecalledMessageIDs, id) {
				return "", ""
			}
			message = m
		}
	}
	if message == nil {
		return "", ""
	}
	direct := *message
	if direct.ThreadID != "" && direct.ThreadMessagePosition == "-1" && direct.RootID == "" && direct.ParentID == "" {
		direct.ThreadID = ""
	}
	if link, err := larkopenapi.TodoMessageSourceURL(direct, input.ChatID, input.sourceAppLinkHost); err == nil {
		return link, ""
	}
	if message.MessageAppLink != "" || message.ThreadID == "" || message.RootID == "" || message.RootID == id || slices.Contains(input.RecalledMessageIDs, message.RootID) {
		return "", ""
	}
	var root *larkopenapi.ChatMessage
	// Older topic roots are frozen background sources. They may provide
	// navigation metadata without becoming current-window fact evidence.
	for _, sources := range [][]larkopenapi.ChatMessage{input.Messages, input.ContextMessages, input.RecentContextMessages} {
		for i := range sources {
			if sources[i].MessageID == message.RootID {
				if root != nil {
					return "", ""
				}
				root = &sources[i]
			}
		}
	}
	if root == nil || root.Deleted || root.ChatID != input.ChatID || root.UpperMessageID != "" || root.ThreadID != message.ThreadID || root.ThreadMessagePosition != "-1" || root.RootID != "" || root.ParentID != "" {
		return "", ""
	}
	navigation := *root
	navigation.ThreadID = ""
	link, err := larkopenapi.TodoMessageSourceURL(navigation, input.ChatID, input.sourceAppLinkHost)
	if err != nil {
		return "", ""
	}
	return link, root.MessageID
}

func dailyFactsSourceTime(at time.Time, sourceURL string, topicRoot ...string) string {
	label := at.In(abeeDailyZone).Format("15:04")
	if len(topicRoot) > 0 && topicRoot[0] != "" {
		label = "原话题 " + label
	}
	if link := safeAbeeDailyTodoSourceLink(sourceURL); link != "" {
		return "[" + label + "](" + link + ")"
	}
	return label
}
