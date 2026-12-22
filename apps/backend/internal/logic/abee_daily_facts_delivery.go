package logic

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

func containsAbeeDailySource(ids []string, id string) bool {
	for _, s := range ids {
		if s == id {
			return true
		}
	}
	return false
}

// Compose only validated, persisted facts and fresh, scoped GET results. Matching
// requires source identity and (for Codrive) the exact reference, never a title.
// Ambiguous sources keep a separate checked row instead of rewriting a claim.
func composeAbeeDailyFactsCard(base []byte, facts []repo.AbeeDailyDisplayFact, tasks, changed []AbeeTodoStatusFact, objects []repo.AbeeDailyObjectFact, mentionNames ...map[string]string) ([]byte, error) {
	var card abeeDailyCard
	if json.Unmarshal(base, &card) != nil || len(card.Elements) < 2 || len(card.Elements) > 3 {
		return nil, fmt.Errorf("invalid facts card draft")
	}
	if len(card.Elements) == 3 && (card.Elements[1].Tag != "div" || card.Elements[1].Text.Tag != "lark_md" || card.Elements[1].Text.Content != abeeDailyInputScopeNotice) {
		return nil, fmt.Errorf("invalid facts card scope notice")
	}
	type row struct {
		category, text string
		strong         bool
	}
	rows := []row{}
	var names map[string]string
	if len(mentionNames) > 0 {
		names = mentionNames[0]
	}
	taskUses := map[string]int{}
	objectUses := map[string]int{}
	selectedSources := map[string]bool{}
	for _, f := range facts {
		for _, id := range f.SourceMessageIDs {
			selectedSources[id] = true
		}
		for _, v := range tasks {
			if (f.Category == "todo" || f.Category == "plan") && containsAbeeDailySource(f.SourceMessageIDs, v.SourceMessageID) {
				taskUses[v.ItemID]++
			}
		}
		for _, v := range objects {
			if dailyFactMatchesCheckedObject(f, v) {
				objectUses[repo.DailyObjectKey(v.AbeeDailyObjectReference)]++
			}
		}
	}
	usedTasks, usedObjects := map[string]bool{}, map[string]bool{}
	for _, f := range facts {
		title := abeeDailyFactText(strings.TrimSpace(f.Title))
		if f.ObjectURL != "" {
			title = "[" + title + "](" + f.ObjectURL + ")"
		}
		if f.ObjectURL == "" {
			title = renderAbeeDailyEvidenceLinks(title, f.EvidenceLinks, f.SourceMessageIDs)
		}
		prose := renderAbeeDailyEvidenceLinks(abeeDailyFactText(f.Conclusion), f.EvidenceLinks, f.SourceMessageIDs)
		heading := "· **" + title + "**："
		line := heading + strings.ReplaceAll(prose, "\n", "\n  ") + " " + dailyFactsSourceTime(f.SyncedAt, f.SourceURL, f.SourceRootMessageID)
		matched := []AbeeTodoStatusFact{}
		for _, v := range tasks {
			if (f.Category == "todo" || f.Category == "plan") && containsAbeeDailySource(f.SourceMessageIDs, v.SourceMessageID) {
				matched = append(matched, v)
			}
		}
		// A merged discussion can cover separate assignments. Summarize their
		// checked state once only when each source belongs to this fact alone
		// and every task has the same fresh, nonterminal state and check minute.
		// Mixed states and same-message ambiguity retain independent rows.
		if len(matched) > 1 {
			mergeable := true
			sources := map[string]bool{}
			checked := dailyFactsCheckTime(matched[0].CheckedAt)
			for _, v := range matched {
				if v.Status != "todo" || v.CheckedAt.IsZero() || !v.CompletedAt.IsZero() || taskUses[v.ItemID] != 1 || sources[v.SourceMessageID] || dailyFactsCheckTime(v.CheckedAt) != checked {
					mergeable = false
				}
				sources[v.SourceMessageID] = true
			}
			if mergeable {
				line += fmt.Sprintf("；%d 项任务均未完成（Lark 已核实，核实 %s）", len(matched), checked)
				for _, v := range matched {
					usedTasks[v.ItemID] = true
				}
			}
		}
		if len(matched) == 1 && taskUses[matched[0].ItemID] == 1 {
			v := matched[0]
			label, ok := abeeDailyTodoStatusLabel(v.Status)
			if !ok || v.CheckedAt.IsZero() {
				return nil, fmt.Errorf("invalid fresh task fact")
			}
			// A verified completion after this assignment supersedes its old
			// pending prose. A later source can instead report an unresolved
			// conflict; an unknown completion time cannot establish that order.
			if v.Status == "done" && !f.SyncedAt.IsZero() && v.CompletedAt.After(f.SyncedAt) && !v.CompletedAt.After(v.CheckedAt) {
				usedTasks[v.ItemID] = true
				for _, object := range objects {
					key := repo.DailyObjectKey(object.AbeeDailyObjectReference)
					if dailyFactMatchesCheckedObject(f, object) && objectUses[key] == 1 {
						usedObjects[key] = true
					}
				}
				continue
			}
			line += "；当前任务：" + label + "（核实 " + dailyFactsCheckTime(v.CheckedAt) + "）"
			if !v.CompletedAt.IsZero() {
				line += "，实际完成 " + dailyFactsCheckTime(v.CompletedAt)
			}
			usedTasks[v.ItemID] = true
		}
		matchedObjects := []repo.AbeeDailyObjectFact{}
		for _, v := range objects {
			if dailyFactMatchesCheckedObject(f, v) {
				matchedObjects = append(matchedObjects, v)
			}
		}
		objectEvidence := matchedObjects
		matchedObjects, conflictingObjectChecks := coalesceDailyObjectChecks(matchedObjects)
		if len(matchedObjects) == 1 {
			v := matchedObjects[0]
			if !usedObjects[repo.DailyObjectKey(v.AbeeDailyObjectReference)] {
				line += "；当前平台：" + dailyFactsObjectLabel(v) + "（核实 " + dailyFactsCheckTime(v.CheckedAt) + "）"
			}
			for _, check := range objectEvidence {
				usedObjects[repo.DailyObjectKey(check.AbeeDailyObjectReference)] = true
			}
		}
		if conflictingObjectChecks {
			line += "；当前平台：核实结果不一致，状态未核实"
			for _, check := range objectEvidence {
				usedObjects[repo.DailyObjectKey(check.AbeeDailyObjectReference)] = true
			}
		} else if len(matchedObjects) > 1 {
			line += "；当前平台：对象不唯一，状态未核实"
		}
		if f.Category == "todo" {
			for _, task := range matched {
				line = heading + withAbeeDailyTodoAssignees(strings.TrimPrefix(line, heading), task, names)
			}
		}
		rows = append(rows, row{f.Category, line, f.StrongBlocker})
	}
	for _, v := range changed {
		if usedTasks[v.ItemID] {
			continue
		}
		// Local queue bookkeeping adds no business change to an action already
		// covered by this discussion. Keep its snapshot without repeating it.
		if v.Status == "queued" && selectedSources[v.SourceMessageID] {
			continue
		}
		// A fresh inventory establishes a baseline for all known tasks. It
		// must not turn unselected historical assignments into new daily work.
		// Genuine transitions from a published snapshot remain independent
		// status changes, including reopening a previously completed task.
		if v.InitialObservation && !selectedSources[v.SourceMessageID] {
			continue
		}
		label, ok := abeeDailyTodoStatusLabel(v.Status)
		if !ok || v.CheckedAt.IsZero() {
			return nil, fmt.Errorf("invalid fresh task fact")
		}
		// A terminal status alone has no remaining action. Keep its snapshot,
		// but never reintroduce it after the editor filtered it out. Explicit
		// contradictory discussion facts above retain their checked status.
		if v.Status == "done" || v.Status == "fulfilled" || v.Status == "cancelled" {
			continue
		}
		heading := "· **" + safeAbeeDailyTodoStatusTitle(v.Summary) + "**："
		line := heading + withAbeeDailyTodoAssignees(label+"（核实 "+dailyFactsCheckTime(v.CheckedAt)+"）", v, names)
		if !v.CompletedAt.IsZero() {
			line += "，实际完成 " + dailyFactsCheckTime(v.CompletedAt)
		}
		if link := safeAbeeDailyTodoSourceLink(v.SourceURL); link != "" {
			line += " · [原消息](" + link + ")"
		}
		rows = append(rows, row{"todo", line, false})
	}
	for _, v := range objects {
		if usedObjects[repo.DailyObjectKey(v.AbeeDailyObjectReference)] {
			continue
		}
		if !v.BusinessStateChanged || v.Outcome != "verified" {
			continue
		}
		if v.CheckedAt.IsZero() {
			return nil, fmt.Errorf("object check time missing")
		}
		if dailyFactsObjectTerminal(v) {
			continue
		}
		line := "· **" + dailyFactsReferenceTitle(v) + "**：" + dailyFactsObjectLabel(v) + "（核实 " + dailyFactsCheckTime(v.CheckedAt) + "）"
		if link := safeAbeeDailyTodoSourceLink(v.SourceURL); link != "" {
			line += " · [原消息](" + link + ")"
		}
		rows = append(rows, row{"important_change", line, false})
	}
	if len(rows) == 0 && len(facts) > 0 {
		return nil, nil
	}
	labels := map[string]string{"important_change": "重要变化", "plan": "计划", "todo": "待办", "blocker": "阻塞", "stage_result": "阶段结果"}
	order := []string{"important_change", "plan", "todo", "blocker", "stage_result"}
	for _, r := range rows {
		if r.strong {
			order = []string{"blocker", "important_change", "plan", "todo", "stage_result"}
			break
		}
	}
	blocks := []string{}
	original := card.Elements[0].Text.Content
	if len(facts) == 0 && original != "" {
		blocks = append(blocks, original)
	}
	if len(rows) >= 4 && strings.HasPrefix(original, "本需求：") {
		blocks = append(blocks, strings.SplitN(original, "\n", 2)[0])
	}
	for _, category := range order {
		lines := []string{}
		for _, r := range rows {
			if r.category == category {
				lines = append(lines, r.text)
			}
		}
		if len(lines) == 0 {
			continue
		}
		block := strings.Join(lines, "\n")
		if len(rows) >= 4 {
			block = "**【" + labels[category] + "】**\n" + block
		}
		blocks = append(blocks, block)
	}
	if len(blocks) == 0 {
		return nil, nil
	}
	body := strings.Join(blocks, "\n\n")
	if len(mentionNames) > 0 {
		body = renderAbeeDailyMentions(body, mentionNames[0])
	}
	card.Elements[0].Text.Content = body
	card.Elements[len(card.Elements)-1].Text.Content = "*讨论以窗口内有效来源为依据；任务与平台状态分别标注核实时刻，核实时刻不代表实际变更时间。*"
	return json.Marshal(card)
}
func dailyFactsCheckTime(t time.Time) string { return t.In(abeeDailyZone).Format("01-02 15:04") }

// Several independently checked source messages can name one exact object.
// Evidence multiplicity is not object ambiguity. Merge only identical typed
// identities and agreeing results; conflicting GETs never confer verified state.
func coalesceDailyObjectChecks(checks []repo.AbeeDailyObjectFact) ([]repo.AbeeDailyObjectFact, bool) {
	if len(checks) < 2 || checks[0].ObjectType == "" || checks[0].ObjectID == "" {
		return checks, false
	}
	first, newest := checks[0], checks[0]
	for _, check := range checks[1:] {
		if check.ObjectType != first.ObjectType || check.ObjectID != first.ObjectID {
			return checks, false
		}
	}
	for _, check := range checks[1:] {
		if check.Outcome != first.Outcome || check.Status != first.Status {
			return nil, true
		}
		if check.CheckedAt.After(newest.CheckedAt) {
			newest = check
		}
	}
	return []repo.AbeeDailyObjectFact{newest}, false
}

// The display anchor may be REQ-123 while discovery retained the original URL.
// Prefer Backend-verified typed identity. Older drafts may use only the exact
// typed ID in their already verified link; names never establish identity.
func dailyFactMatchesCheckedObject(f repo.AbeeDailyDisplayFact, v repo.AbeeDailyObjectFact) bool {
	if !containsAbeeDailySource(f.SourceMessageIDs, v.SourceMessageID) {
		return false
	}
	if f.ObjectID != "" || f.ObjectType != "" {
		return f.ObjectID != "" && f.ObjectID == v.ObjectID && f.ObjectType == v.ObjectType
	}
	if f.Reference != "" && f.Reference == v.Reference {
		return true
	}
	if !safeAbeeDailyEvidenceURL(f.ObjectURL) || !isAbeeDailyObjectURL(f.ObjectURL) || v.ObjectID == "" {
		return false
	}
	u, err := url.Parse(f.ObjectURL)
	if err != nil || u.Fragment != "" {
		return false
	}
	if original, e := url.Parse(v.Reference); e == nil && original.Host != "" && (original.Scheme != u.Scheme || original.Host != u.Host) {
		return false
	}
	path := strings.TrimSuffix(u.Path, "/")
	switch v.ObjectType {
	case "requirement":
		return path == "/project-space/requirements/"+v.ObjectID || path == "/project-space/requirements-v2" && (u.Query().Get("requirementId") == v.ObjectID || u.Query().Get("previewRequirementId") == v.ObjectID)
	case "work_item":
		return path == "/project-space/requirements-v2" && u.Query().Get("workItemId") == v.ObjectID || path == "/project-space/tasks" && u.Query().Get("independentTask") == v.ObjectID
	}
	return false
}
func dailyFactsObjectLabel(v repo.AbeeDailyObjectFact) string {
	if v.Outcome == "source_invalid" {
		return "来源失效，未核实当前状态"
	}
	if v.Outcome != "verified" {
		return "未核实（不可推断当前状态）"
	}
	label := agentRequirementStatusLabel(v.Status)
	if v.ObjectType == "work_item" {
		label = agentWorkItemStatusLabel(v.Status)
	}
	if label == "" {
		label = v.Status
	}
	return safeAbeeDailyTodoStatusTitle(label) + "（Codrive 已核实）"
}

func newAbeeDailyFactsCard(job repo.AbeeDailySummaryJob) ([]byte, error) {
	var card abeeDailyCard
	card.Config.WideScreenMode = true
	card.Header.Title.Tag = "plain_text"
	card.Header.Title.Content = "讨论总结 · " + job.LocalDate.In(abeeDailyZone).Format("01-02")
	card.Header.Template = "blue"
	var e abeeDailyCardElement
	e.Tag, e.Text.Tag = "div", "lark_md"
	card.Elements = []abeeDailyCardElement{e, e}
	raw, err := json.Marshal(card)
	if err != nil {
		return nil, err
	}
	return labelAbeeDailyWindowCard(raw, job.WindowStart, job.WindowEnd)
}

func dailyFactsReferenceTitle(v repo.AbeeDailyObjectFact) string {
	if strings.HasPrefix(v.Reference, "https://") || strings.HasPrefix(v.Reference, "http://") {
		label := "该需求"
		if v.ObjectTitle != "" {
			label = abeeDailyFactText(v.ObjectTitle)
		}
		if v.ObjectType == "work_item" && v.ObjectTitle == "" {
			label = "该工作项"
		}
		// This is the original, version-checked source reference, not a URL
		// invented by the model. Keep it only when it points at this exact ID.
		if v.Outcome == "verified" && safeAbeeDailyEvidenceURL(v.Reference) && isAbeeDailyObjectURL(v.Reference) {
			u, err := url.Parse(v.Reference)
			if err == nil && u.Fragment == "" && v.ObjectID != "" {
				path := strings.TrimSuffix(u.Path, "/")
				key := "workItemId"
				if v.ObjectType == "requirement" {
					key = "requirementId"
				}
				matches := strings.HasSuffix(path, "/"+v.ObjectID) || u.Query().Get(key) == v.ObjectID
				if v.ObjectType == "requirement" {
					matches = matches || u.Query().Get("previewRequirementId") == v.ObjectID
				}
				if matches {
					return "[" + label + "](" + v.Reference + ")"
				}
			}
		}
		return label
	}
	return safeAbeeDailyTodoStatusTitle(v.Reference)
}

// Only a verified, recognized terminal state can suppress a standalone status
// row. A failed read or an explicit discussion claim must remain visible.
func dailyFactsObjectTerminal(v repo.AbeeDailyObjectFact) bool {
	if v.Outcome != "verified" {
		return false
	}
	status := strings.ToLower(strings.TrimSpace(v.Status))
	if v.ObjectType == "requirement" {
		return status == "completed" || status == "terminated"
	}
	if v.ObjectType == "work_item" {
		switch status {
		case "completed", "done", "success", "skipped", "cancelled", "stopped", "terminated":
			return true
		}
	}
	return false
}
