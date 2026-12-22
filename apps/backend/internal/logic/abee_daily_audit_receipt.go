package logic

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeDailyAuditUnit struct {
	CandidateFactKeys []string `json:"candidate_fact_keys"`
	SourceTexts       []string `json:"source_texts,omitempty"`
	MetadataOnly      bool     `json:"metadata_only,omitempty"`
	ID                int      `json:"id"`
	SourceMessageID   string   `json:"source_message_id"`
	Text              string   `json:"text"`
	ResourceIndex     *int     `json:"resource_index,omitempty"`
}
type abeeDailyAuditClaim struct {
	SourceUnitIDs   []int  `json:"source_unit_ids"`
	ResourceIndexes []int  `json:"resource_indexes,omitempty"`
	ID              string `json:"claim_id"`
	FactKey         string `json:"fact_key"`
	Text            string `json:"text"`
}
type abeeDailyAuditReceipt struct {
	Coverage []struct {
		ID   int      `json:"unit_id"`
		Use  string   `json:"use"`
		Keys []string `json:"fact_keys"`
	} `json:"coverage"`
	Claims []struct {
		ID              string `json:"claim_id"`
		Verdict         string `json:"verdict"`
		Purpose         string `json:"purpose"`
		Quote           string `json:"quote"`
		SourceUnitID    *int   `json:"source_unit_id,omitempty"`
		SourceTextIndex *int   `json:"source_text_index,omitempty"`
		ResourceIndex   *int   `json:"resource_index,omitempty"`
	} `json:"claims"`
}

func abeeDailyEditorSourceIDs(input AbeeDailySummaryInput) map[string]bool {
	sources := map[string]bool{}
	for _, m := range input.Messages {
		if m.Deleted || m.ChatID != input.ChatID || slices.Contains(input.RecalledMessageIDs, m.MessageID) {
			continue
		}
		stamp, err := parseAbeeMessageTime(m.CreateTime)
		if err != nil {
			continue
		}
		if m.UpdateTime != "" && m.UpdateTime != "0" {
			updated, e := parseAbeeMessageTime(m.UpdateTime)
			if e != nil || updated.Before(stamp) {
				continue
			}
			stamp = updated
		}
		if !stamp.Before(input.WindowStart) && stamp.Before(input.WindowEnd) {
			sources[m.MessageID] = true
		}
	}
	return sources
}

// The index is a coverage aid, not a semantic parser. Full original messages,
// context and snapshots remain in the request, including clauses split here.
func abeeDailyAuditIndex(input AbeeDailySummaryInput, facts []abeeDailyFact, sources map[string]bool) ([]abeeDailyAuditUnit, []abeeDailyAuditClaim, map[string][]string) {
	units := []abeeDailyAuditUnit{}
	claims := []abeeDailyAuditClaim{}
	texts := map[string][]string{}
	for _, m := range input.Messages {
		if !sources[m.MessageID] {
			continue
		}
		text := abeeDailyAuditMessageText(m, input.UserDisplayNames)
		metadataOnly := m.MsgType == "file" || m.MsgType == "image" || m.MsgType == "merge_forward"
		if !metadataOnly {
			texts[m.MessageID] = append(texts[m.MessageID], text)
		}
		// An explicit reply may rely on the parent's subject. Keep that linked
		// background available for quotations, without counting it as new input.
		for _, parent := range input.ContextMessages {
			linkedReply := parent.ChatID == input.ChatID && (m.ParentID == parent.MessageID || m.RootID == parent.MessageID)
			linkedForward := m.MsgType == "merge_forward" && parent.UpperMessageID == m.MessageID
			if parent.Deleted || slices.Contains(input.RecalledMessageIDs, parent.MessageID) || parent.MessageID == "" || (!linkedReply && !linkedForward) || parent.MsgType == "file" || parent.MsgType == "image" || parent.MsgType == "merge_forward" {
				continue
			}
			stamp, err := parseAbeeMessageTime(parent.CreateTime)
			if err != nil || !stamp.Before(input.WindowEnd) {
				continue
			}
			if parent.UpdateTime != "" && parent.UpdateTime != "0" {
				updated, e := parseAbeeMessageTime(parent.UpdateTime)
				if e != nil || updated.Before(stamp) || !updated.Before(input.WindowEnd) {
					continue
				}
			}
			texts[m.MessageID] = append(texts[m.MessageID], abeeDailyAuditMessageText(parent, input.UserDisplayNames))
		}
		// Recent raw dialogue is background for resolving the current claim,
		// never an extra coverage unit or an eligible publication source.
		if _, err := abeeDailyRecentPromptEvidence(input); err == nil {
			for _, background := range input.RecentContextMessages {
				texts[m.MessageID] = append(texts[m.MessageID], abeeDailyAuditMessageText(background, input.UserDisplayNames))
			}
		}
		for _, part := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '。' || r == '；' }) {
			if part = strings.TrimSpace(part); part != "" {
				units = append(units, abeeDailyAuditUnit{ID: len(units), SourceMessageID: m.MessageID, Text: part, MetadataOnly: metadataOnly})
			}
		}
	}
	for _, check := range input.CodriveChecks {
		if !sources[check.SourceMessageID] {
			continue
		}
		raw, _ := json.Marshal(check)
		text := string(raw)
		texts[check.SourceMessageID] = append(texts[check.SourceMessageID], text)
		units = append(units, abeeDailyAuditUnit{ID: len(units), SourceMessageID: check.SourceMessageID, Text: "本轮平台核实回执：" + text})
	}
	sourceIDs := make([]string, 0, len(sources))
	for id := range sources {
		sourceIDs = append(sourceIDs, id)
	}
	slices.Sort(sourceIDs)
	for i, a := range input.Attachments {
		for _, id := range sourceIDs {
			if !abeeDailyAuditSourceLinked(input, []string{id}, a.SourceMessageID) {
				continue
			}
			index := i
			units = append(units, abeeDailyAuditUnit{ID: len(units), SourceMessageID: id, Text: "本轮上传资源（含明确回复关联的上文，仅作对应语境）：" + a.File.Name, ResourceIndex: &index})
		}
	}
	for _, fact := range facts {
		pieces := append([]string{fact.Title}, strings.FieldsFunc(fact.Conclusion, func(r rune) bool { return r == '，' || r == '；' || r == '。' || r == '\n' })...)
		for i, piece := range pieces {
			if piece = strings.TrimSpace(piece); piece != "" {
				claims = append(claims, abeeDailyAuditClaim{ID: fmt.Sprintf("%s:%d", fact.Key, i), FactKey: fact.Key, Text: piece})
			}
		}
	}
	// These joins describe source identity only, not semantic support. Giving
	// them explicitly avoids asking the reviewer to reconstruct long ID lists.
	for i := range units {
		units[i].CandidateFactKeys = []string{}
		if units[i].ResourceIndex == nil && (len(texts[units[i].SourceMessageID]) > 1 || units[i].MetadataOnly && len(texts[units[i].SourceMessageID]) > 0) {
			units[i].SourceTexts = append([]string(nil), texts[units[i].SourceMessageID]...)
		}
		for _, f := range facts {
			if slices.Contains(f.SourceMessageIDs, units[i].SourceMessageID) {
				units[i].CandidateFactKeys = append(units[i].CandidateFactKeys, f.Key)
			}
		}
	}
	for i := range claims {
		claims[i].SourceUnitIDs = []int{}
		for _, unit := range units {
			if slices.Contains(unit.CandidateFactKeys, claims[i].FactKey) {
				// Offer only evidence accepted by the corresponding validator.
				// Upload/file placeholders still participate in source coverage,
				// but their contents require a real resource observation.
				if unit.ResourceIndex != nil {
					if !slices.Contains(claims[i].ResourceIndexes, *unit.ResourceIndex) {
						claims[i].ResourceIndexes = append(claims[i].ResourceIndexes, *unit.ResourceIndex)
					}
				} else if !unit.MetadataOnly || len(unit.SourceTexts) > 0 {
					claims[i].SourceUnitIDs = append(claims[i].SourceUnitIDs, unit.ID)
				}
			}
		}
	}
	return units, claims, texts
}

func abeeDailyAuditSourceLinked(input AbeeDailySummaryInput, current []string, other string) bool {
	if slices.Contains(current, other) {
		return true
	}
	for _, m := range input.Messages {
		if !slices.Contains(current, m.MessageID) || (m.ParentID != other && m.RootID != other) {
			continue
		}
		for _, parent := range input.ContextMessages {
			if parent.MessageID != other || parent.Deleted || parent.ChatID != input.ChatID || slices.Contains(input.RecalledMessageIDs, other) {
				continue
			}
			stamp, e := parseAbeeMessageTime(parent.CreateTime)
			if e != nil || !stamp.Before(input.WindowEnd) {
				continue
			}
			if parent.UpdateTime != "" && parent.UpdateTime != "0" {
				updated, err := parseAbeeMessageTime(parent.UpdateTime)
				if err != nil || updated.Before(stamp) || !updated.Before(input.WindowEnd) {
					continue
				}
			}
			return true
		}
	}
	return false
}

func abeeDailyAuditMessageText(message larkopenapi.ChatMessage, names map[string]string) string {
	text, _ := readableAbeeDailyMessageContent(message, names)
	var plain struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(text), &plain) == nil && plain.Text != "" {
		return plain.Text
	}
	return text
}

var abeeDailyAuditBold = regexp.MustCompile(`(^|[^A-Za-z0-9])\*\*([^*]+)\*\*($|[^A-Za-z0-9])`)
var abeeDailyAuditCode = regexp.MustCompile("`([^`]+)`")

func abeeDailyQuotePlain(text string) string {
	// Formatting may be absent in a visible quote. Do not erase punctuation,
	// identifiers, negation, whitespace or any other semantic characters.
	// Protect code contents before removing bold delimiters: arithmetic such
	// as `2**3**4` is literal data, including when adjacent to Chinese text.
	var code []string
	prefix := "\x00audit-code:"
	for strings.Contains(text, prefix) {
		prefix += ":"
	}
	text = abeeDailyAuditCode.ReplaceAllStringFunc(text, func(value string) string {
		code = append(code, value[1:len(value)-1])
		return fmt.Sprintf("%s%d\x00", prefix, len(code)-1)
	})
	for {
		plain := abeeDailyAuditBold.ReplaceAllString(text, "$1$2$3")
		if plain == text {
			break
		}
		text = plain
	}
	for i, value := range code {
		text = strings.ReplaceAll(text, fmt.Sprintf("%s%d\x00", prefix, i), value)
	}
	return text
}

func validateAbeeDailyAuditReceipt(receipt *abeeDailyAuditReceipt, units []abeeDailyAuditUnit, claims []abeeDailyAuditClaim, texts map[string][]string, before, after []abeeDailyFact, verdict string, input AbeeDailySummaryInput, snapshot []map[string]any) error {
	if receipt == nil {
		return fmt.Errorf("missing audit receipt")
	}
	previous := map[string]abeeDailyFact{}
	final := map[string]abeeDailyFact{}
	for _, f := range before {
		previous[f.Key] = f
	}
	for _, f := range after {
		if _, exists := final[f.Key]; exists {
			return fmt.Errorf("duplicate final fact")
		}
		final[f.Key] = f
	}
	covered := map[int]bool{}
	keptFacts := map[string]bool{}
	for _, row := range receipt.Coverage {
		if row.ID < 0 || row.ID >= len(units) || covered[row.ID] {
			return fmt.Errorf("invalid or duplicate audit unit")
		}
		covered[row.ID] = true
		if row.Use != "kept" && row.Use != "background" && row.Use != "closed" && row.Use != "unread" {
			return fmt.Errorf("invalid audit disposition")
		}
		if row.Use != "kept" && len(row.Keys) > 0 {
			return fmt.Errorf("discarded unit references a final fact")
		}
		if row.Use == "kept" && len(row.Keys) == 0 {
			return fmt.Errorf("kept unit has no final fact")
		}
		seen := map[string]bool{}
		for _, key := range row.Keys {
			f, ok := final[key]
			if !ok || seen[key] || !slices.Contains(f.SourceMessageIDs, units[row.ID].SourceMessageID) {
				return fmt.Errorf("audit unit/fact source mismatch: unit_id=%d source_message_id=%s fact_key=%q expected_fact_sources=%v", row.ID, units[row.ID].SourceMessageID, key, f.SourceMessageIDs)
			}
			seen[key] = true
			keptFacts[key] = true
		}
	}
	if len(covered) != len(units) || len(keptFacts) != len(final) {
		return fmt.Errorf("incomplete source/fact coverage")
	}
	expected := map[string]abeeDailyAuditClaim{}
	for _, c := range claims {
		expected[c.ID] = c
	}
	for _, row := range receipt.Claims {
		c, ok := expected[row.ID]
		if !ok {
			return fmt.Errorf("invalid or duplicate audit claim")
		}
		delete(expected, row.ID)
		original := previous[c.FactKey]
		current, retained := final[c.FactKey]
		switch row.Purpose {
		case "decision", "active_action", "execution_boundary", "downstream_delivery":
		case "closed", "background":
			if row.Verdict != "removed" {
				return fmt.Errorf("non-publishable claim retained: claim_id=%q purpose=%s", row.ID, row.Purpose)
			}
		default:
			return fmt.Errorf("missing or invalid publication purpose: claim_id=%q", row.ID)
		}
		switch row.Verdict {
		case "supported":
			if !retained {
				return fmt.Errorf("supported claim lost its fact")
			}
		case "corrected":
			if verdict != "revise" || !retained || !abeeDailyFactCorrectionChanged(original, current) {
				return fmt.Errorf("correction has no revised fact")
			}
		case "removed":
			if retained && strings.Contains(abeeDailyQuotePlain(current.Title+"\n"+current.Conclusion), abeeDailyQuotePlain(c.Text)) {
				return fmt.Errorf("removed claim remains in final fact: claim_id=%q", row.ID)
			}
			if verdict == "approve" || retained && original.Title == current.Title && original.Conclusion == current.Conclusion && original.Category == current.Category {
				return fmt.Errorf("removal has no revised fact")
			}
		default:
			return fmt.Errorf("invalid claim verdict")
		}
		evidenceSources := original.SourceMessageIDs
		if row.Verdict == "corrected" {
			evidenceSources = current.SourceMessageIDs
		}
		if row.SourceTextIndex != nil && row.SourceUnitID == nil {
			return fmt.Errorf("source text index requires its source unit")
		}
		if row.SourceUnitID != nil {
			i := *row.SourceUnitID
			if row.ResourceIndex != nil || row.Quote != "" || i < 0 || i >= len(units) || units[i].ResourceIndex != nil || units[i].MetadataOnly && row.SourceTextIndex == nil || (row.Verdict != "corrected" && !slices.Contains(c.SourceUnitIDs, i)) || !slices.Contains(evidenceSources, units[i].SourceMessageID) {
				return fmt.Errorf("invalid claim source unit: claim_id=%q source_unit_id=%d", row.ID, i)
			}
			if row.SourceTextIndex != nil {
				index := *row.SourceTextIndex
				if index < 0 || index >= len(texts[units[i].SourceMessageID]) {
					return fmt.Errorf("invalid linked source text: claim_id=%q source_unit_id=%d source_text_index=%d", row.ID, i, index)
				}
			}
			// The evidence text is server-owned: selecting its exact unit avoids
			// a second model transcription without relaxing source ownership.
			continue
		}
		if strings.Trim(row.Quote, "*` \n\t\r") == "" {
			return fmt.Errorf("empty claim evidence")
		}
		if row.ResourceIndex != nil {
			i := *row.ResourceIndex
			if i < 0 || i >= len(input.Attachments) || !abeeDailyAuditSourceLinked(input, evidenceSources, input.Attachments[i].SourceMessageID) || !abeeDailyAuditResourceReadSeen(snapshot) {
				return fmt.Errorf("unread or foreign resource observation")
			}
			continue
		}
		found := false
		for _, id := range evidenceSources {
			for _, text := range texts[id] {
				if strings.Contains(text, row.Quote) || strings.Contains(abeeDailyQuotePlain(text), abeeDailyQuotePlain(row.Quote)) {
					found = true
				}
			}
		}
		if !found {
			return fmt.Errorf("audit quote is not in this fact's source: claim_id=%q fact_key=%q quote=%q allowed_source_message_ids=%v", row.ID, c.FactKey, row.Quote, evidenceSources)
		}
	}
	if len(expected) != 0 {
		return fmt.Errorf("incomplete claim coverage")
	}
	return nil
}

// Correcting provenance is meaningful even when the prose was already right.
func abeeDailyFactCorrectionChanged(before, after abeeDailyFact) bool {
	if before.Title != after.Title || before.Conclusion != after.Conclusion || before.Category != after.Category || before.SyncedMessageID != after.SyncedMessageID || before.Reference != after.Reference || before.StrongBlocker != after.StrongBlocker || len(before.SourceMessageIDs) != len(after.SourceMessageIDs) {
		return true
	}
	for _, id := range before.SourceMessageIDs {
		if !slices.Contains(after.SourceMessageIDs, id) {
			return true
		}
	}
	return false
}

func abeeDailyAuditResourceReadSeen(snapshot []map[string]any) bool {
	reads := map[string]bool{}
	for _, m := range snapshot {
		if m["type"] == "ai" || m["type"] == "assistant" {
			for _, raw := range anyToolCalls(m) {
				if call, ok := raw.(map[string]any); ok {
					if name, _ := call["name"].(string); name == "read_file" || name == "bash" || name == "view_media" {
						id, _ := call["id"].(string)
						reads[id] = true
					}
				}
			}
		}
	}
	for _, m := range snapshot {
		if m["type"] == "tool" {
			id, _ := m["tool_call_id"].(string)
			if reads[id] && m["status"] != "error" && m["is_error"] != true && m["content"] != nil {
				return true
			}
		}
	}
	return false
}

func abeeDailyAuditInstruction(units []abeeDailyAuditUnit, claims []abeeDailyAuditClaim) string {
	// Keep the validator's full, ordered evidence intact. Only the request
	// representation shares identical source arrays across clause-level units.
	// A shared-array index is not a new source or permission boundary.
	type promptUnit struct {
		abeeDailyAuditUnit
		SourceTextsRef string `json:"source_texts_ref,omitempty"`
	}
	promptUnits := make([]promptUnit, 0, len(units))
	sourceTexts := map[string][]string{}
	refs := map[string]string{}
	for _, unit := range units {
		encoded := promptUnit{abeeDailyAuditUnit: unit}
		if len(unit.SourceTexts) > 0 {
			key, _ := json.Marshal(unit.SourceTexts)
			ref, found := refs[string(key)]
			if !found {
				ref = fmt.Sprintf("s%d", len(refs))
				refs[string(key)] = ref
				sourceTexts[ref] = unit.SourceTexts
			}
			encoded.SourceTexts = nil
			encoded.SourceTextsRef = ref
		}
		promptUnits = append(promptUnits, encoded)
	}
	u, _ := json.Marshal(promptUnits)
	s, _ := json.Marshal(sourceTexts)
	c, _ := json.Marshal(claims)
	unitIDs := make([]int, 0, len(units))
	for _, unit := range units {
		unitIDs = append(unitIDs, unit.ID)
	}
	claimIDs := make([]string, 0, len(claims))
	for _, claim := range claims {
		claimIDs = append(claimIDs, claim.ID)
	}
	coverageIDs, _ := json.Marshal(unitIDs)
	checkIDs, _ := json.Marshal(claimIDs)
	return "\n本轮采用结构化终稿核查合同，替代approve仅两个字段的基础写法。只返回严格JSON，所有verdict均必须返回audit_receipt，先给回执再给verdict。audit_receipt有coverage和claims两个数组。coverage每项为{unit_id:整数,use:kept|background|closed|unread,fact_keys:最终事实key数组}，每个来源unit_id恰好一次；kept关联最终保留且同源的事实，其他用途fact_keys为空。background是无独立后续义务的背景，closed是明确闭环且无后续影响，unread是确实读不到。最终每个fact至少对应一个kept来源片段。claims每项先给purpose，再给事实核查：{claim_id:核查片段编号,purpose:decision|active_action|execution_boundary|downstream_delivery|closed|background,verdict:supported|corrected|removed,source_unit_id:来源片段整数编号}。purpose描述这个分句在日报里的交接价值：decision为当日新决定/范围/排期变化，active_action为仍需跟进的行动或阻塞，execution_boundary为影响执行的范围/日期/数量/比例阈值/排除及条件，downstream_delivery为有客观新结果且明确影响他人下一步的增量交付（测试/联调/发版/验收等），不要求点名接收人或下游尚未开始；closed为已结束且无独立后续影响的小事，background为过程或重复背景。先判断是否值得发布，再判断内容是否真实。closed/background必须removed并从最终facts实际删去该分句；一条fact里其他内容有用不代表已结束分句也可保留。removed回执不能仅通过改标题或改另一分句满足，原分句实际应消失。若只是标题概括多个仍有效分句，用对应的有效purpose。保留有据影响他人下一步的增量交付与业务决定，已完成小修复不改名为新决定。例如“权限改财务；错字改完；周五发预发且每批5000行”：权限为decision，周五/5000为execution_boundary，错字为closed应removed；同源仍有权限决定不改变错字的用途；引用实际附件观察时，用quote替代source_unit_id，每个claim_id恰好一次，不能只选同条fact中有依据的部分就放过整条。逐标题和结论分句核对动作阶段、因果、条件与实现方式；引文为同源真实连续子串，允许省略加粗和行内代码标记，其他字符不改。修复现状不自动证明具体改法，发出请求不自动证明被请求动作完成。片段只定位，语义结合完整结论的主语、条件和前后文；保持准确部分，只修不支持的部分。corrected须实际revise该fact的正文、栏目或来源信息；内容已准确而来源错误时，保留准确原句，修订source_message_ids或synced_message_id就是有效更正，证据以修订fact的合法来源为准；必要删除时给出removed和有依据的issues。资源观察可在claim中另给resource_index（本轮原附件0起序号），quote写实际读取的观察；仅在本轮成功本地读取后使用，不冒充正文逐字引文，失败保留未知。candidate_fact_keys按精确来源ID连接：coverage的kept从该unit的候选key选取；重复背景用background。确需补充某条fact的来源时，revise并在完整facts中更新source_message_ids。source_unit_ids只列可引用的正文或平台片段；含source_texts_ref的元数据片段配合source_text_index引用关联正文。resource_indexes只列关联的原附件序号，读取后用resource_index与观察quote核查。两种编号分别使用，例如正文片段3对应source_unit_id=3；附件0中实际看到“范围仅Android”时对应resource_index=0、quote为该观察，不把上传登记片段当正文证据。候选位置只说明同源，不表示事实已被证实。核查语义后决定保留、纠正或删除；新建或修改事实来源时以完整证据中的精确ID为准。正文或平台证据优先返回source_unit_id（AUDIT_UNITS里的整数id），并省略quote和resource_index；Backend引用该原文片段，不能以附件文件名片段证明附件内容。逐claim进行语义核查，片段编号只定位证据，不自动证明结论。例如来源片段0写“请求已发出，尚未回复”，只有“已发出请求”可判supported；“已确认完成”须corrected并改稿。metadata_only=true的text仅用于登记消息或资源存在，不作为业务内容证据。完整关联原文按有序数组集中存于AUDIT_SOURCE_TEXTS；每个unit的source_texts_ref精确指向其中一组，等同于该unit原有的source_texts，不增加来源资格。若证据在该unit引用的关联全文中，再给source_text_index（对应共享数组0起序号，保留原始顺序）；这里已含合法回复/合并转发的关联上文，时间仍按当前事实的同步来源归属，不把背景事件写成今天发生。实际附件观察仍使用原quote/resource_index合同；source_unit_id与这两个字段互斥。通常按该claim的source_unit_ids选证据；更正来源时按修订fact的合法source_message_ids选新片段，并把受影响claim标为corrected。所选原文仍须支持当前分句。使用quote时，优先从对应source_unit_ids的text中截取连续短句，原有空格照录；例如原文“【通知】 待回归”，可引用“待回归”，保留标题时引用“【通知】 待回归”。原消息、平台回执和已上传资源仍是事实依据，片段不代替全文。修订时返回完整facts，继续遵守原JSON和来源合同；回执不进入卡片，不输出内部推理。\nAUDIT_SOURCE_TEXTS=" + string(s) + "\nAUDIT_UNITS=" + string(u) + "\nAUDIT_CLAIMS=" + string(c) + "\nCOVERAGE_UNIT_IDS=" + string(coverageIDs) + "\nCLAIM_IDS=" + string(checkIDs) + "\n以这两个列表为最终回执的精确范围。coverage 的 unit_id、claims 的 claim_id 按清单逐个各返回一次；列表为空时对应输出 []，不为新写的事实另造 claim_id。coverage 行只返回 unit_id、use、fact_keys。不要在回执复述来源或解释分析过程，issues 的 reason 简短说明必要的选材依据。"
}
