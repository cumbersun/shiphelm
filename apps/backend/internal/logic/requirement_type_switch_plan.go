package logic

import (
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/templaterules"
)

const (
	requirementTypeProduct = "PRODUCT"
	requirementTypeQuick   = "QUICK_OPT"

	typeSwitchActionKeep    = "keep"
	typeSwitchActionArchive = "archive"
	typeSwitchActionRestore = "restore"
	typeSwitchActionCreate  = "create"
)

type typeSwitchRule struct {
	WorkflowID            string `json:"workflowId,omitempty"`
	WorkflowPublicationID string `json:"workflowPublicationId,omitempty"`
	PublicationVersion    int    `json:"publicationVersion,omitempty"`
	RuleKey               string `json:"ruleKey"`
	Title                 string `json:"title"`
	RoleID                string `json:"roleId"`
	RoleKey               string `json:"-"`
	RoleCategory          string `json:"-"`
	TaskKind              string `json:"taskKind"`
	TaskSubType           string `json:"taskSubType,omitempty"`
}

type typeSwitchTemplateNode struct {
	PhaseCode          string
	PhaseName          string
	PhaseOrder         int
	NodeCode           string
	Title              string
	Description        string
	NodeType           string
	RoleID             string
	RoleKey            string
	RoleCategory       string
	SortOrder          int
	CanSkip            bool
	SkipTaskGeneration bool
	Rules              []typeSwitchRule
	RulesJSON          string
	PromptTemplate     string
	InputContext       string
	OutputSummary      string
	Extra              string
}

type typeSwitchTemplate struct {
	ID      string
	Name    string
	Type    string
	Version int
	Nodes   []typeSwitchTemplateNode
}

type typeSwitchNode struct {
	ID           string
	PhaseCode    string
	NodeCode     string
	Title        string
	Status       string
	RoleKey      string
	RoleCategory string
	Rules        []typeSwitchRule
	// History marks a node archived by an earlier type switch.
	History bool
}

type typeSwitchTask struct {
	ID               string
	NodeID           string
	Title            string
	Status           string
	WorkItemType     string
	ReviewType       string
	RuleKey          string
	TaskKind         string
	TaskSubType      string
	RoleKey          string
	RoleCategory     string
	AssigneeUserID   string
	SourceWorkItemID string
	// Archived marks a task moved out of the flow by an earlier type switch.
	Archived bool
}

type typeSwitchParticipant struct {
	ID           string
	UserID       string
	RoleKey      string
	RoleCategory string
	MemberType   string
	// RemovedBySwitch marks a participant removed by an earlier type switch.
	RemovedBySwitch bool
}

type typeSwitchState struct {
	CurrentType   string
	TargetType    string
	CurrentNodeID string
	Nodes         []typeSwitchNode
	Tasks         []typeSwitchTask
	Participants  []typeSwitchParticipant
}

type typeSwitchNodeChange struct {
	Action     string
	NodeID     string
	Key        string
	Title      string
	FromStatus string
	ToStatus   string
	Target     *typeSwitchTemplateNode
}

type typeSwitchTaskGeneration struct {
	NodeKey string
	Rule    typeSwitchRule
}

type typeSwitchPlan struct {
	CurrentType          string
	TargetType           string
	Noop                 bool
	Nodes                []typeSwitchNodeChange
	ArchiveTaskIDs       []string
	RestoreTaskIDs       []string
	RuleKeyChanges       map[string]string
	Generate             []typeSwitchTaskGeneration
	AutoCompleteNodeKeys []string
	// CreateInfoReview is set when the target is a product requirement and no
	// info-review work item will remain. Quick requirements never have one;
	// switching back restores an archived one instead of creating a second.
	CreateInfoReview     bool
	CurrentNodeKey       string
	TargetCurrentNodeKey string
	ReopenTargetCurrent  bool
}

func isSupportedRequirementType(value string) bool {
	return value == requirementTypeProduct || value == requirementTypeQuick
}

func oppositeRequirementSwitchType(value string) string {
	if value == requirementTypeQuick {
		return requirementTypeProduct
	}
	return requirementTypeQuick
}

func canSwitchRequirementStatus(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "DONE", "TERMINATED", "COMPLETED", "CANCELLED", "ARCHIVED":
		return false
	default:
		return true
	}
}

func typeSwitchNodeKey(phaseCode, nodeCode string) string {
	return strings.ToUpper(strings.TrimSpace(phaseCode)) + ":" + strings.TrimSpace(nodeCode)
}

func typeSwitchTitleKey(title string) string {
	return strings.TrimSpace(title)
}

func isTypeSwitchDoneStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "done", "completed", "success":
		return true
	}
	return false
}

func isTypeSwitchExemptRole(key, category string) bool {
	switch strings.ToUpper(strings.TrimSpace(key)) {
	case "PM", "PMO", "PD":
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(category)) {
	case "PM", "PD":
		return true
	}
	return false
}

func isTypeSwitchAcceptanceRole(key, category string) bool {
	for _, v := range []string{key, category} {
		switch strings.ToUpper(strings.TrimSpace(v)) {
		case "PD", "UI":
			return true
		}
	}
	return false
}

// Acceptance work is identified by the role responsible for the acceptance,
// not by its title: manual tasks may have no rule key, while QC's online
// acceptance remains part of the quick flow.
func isTypeSwitchInfoReview(task typeSwitchTask) bool {
	return strings.EqualFold(strings.TrimSpace(task.WorkItemType), review.WorkItemTypeReview) &&
		strings.TrimSpace(task.ReviewType) == review.TypeRequirementInfo
}

func isTypeSwitchAcceptanceTask(task typeSwitchTask, nodeKey string) bool {
	if task.WorkItemType == "review" || !isTypeSwitchAcceptanceRole(task.RoleKey, task.RoleCategory) {
		return false
	}
	phase, _, _ := strings.Cut(nodeKey, ":")
	if strings.EqualFold(strings.TrimSpace(task.RoleKey), "UI") || strings.EqualFold(strings.TrimSpace(task.RoleCategory), "UI") {
		return phase == "TEST"
	}
	return phase == "TEST" || phase == "PRE_RELEASE" || phase == "RELEASE"
}

type typeSwitchRoleSet struct {
	keys       map[string]bool
	categories map[string]bool
}

func newTypeSwitchRoleSet() typeSwitchRoleSet {
	return typeSwitchRoleSet{keys: map[string]bool{}, categories: map[string]bool{}}
}

func (s typeSwitchRoleSet) add(key, category string) {
	if k := strings.ToUpper(strings.TrimSpace(key)); k != "" {
		s.keys[k] = true
	}
	if c := strings.ToUpper(strings.TrimSpace(category)); c != "" {
		s.categories[c] = true
	}
}

func (s typeSwitchRoleSet) has(key, category string) bool {
	if s.keys[strings.ToUpper(strings.TrimSpace(key))] {
		return true
	}
	c := strings.ToUpper(strings.TrimSpace(category))
	return c != "" && s.categories[c]
}

func sameTypeSwitchRole(aKey, aCategory, bKey, bCategory string) bool {
	if strings.EqualFold(strings.TrimSpace(aKey), strings.TrimSpace(bKey)) && strings.TrimSpace(aKey) != "" {
		return true
	}
	return strings.TrimSpace(aCategory) != "" && strings.EqualFold(strings.TrimSpace(aCategory), strings.TrimSpace(bCategory))
}

// buildTypeSwitchPlan is the single source of truth for both preview and
// execution. It has no side effects; the executor applies the returned plan.
func buildTypeSwitchPlan(state typeSwitchState, target typeSwitchTemplate) (typeSwitchPlan, error) {
	plan := typeSwitchPlan{CurrentType: state.CurrentType, TargetType: state.TargetType, RuleKeyChanges: map[string]string{}}
	if !isSupportedRequirementType(state.CurrentType) || !isSupportedRequirementType(state.TargetType) {
		return typeSwitchPlan{}, fmt.Errorf("仅支持常规需求与快速优化之间切换")
	}
	if state.CurrentType == state.TargetType {
		plan.Noop = true
		return plan, nil
	}
	active := map[string]typeSwitchNode{}
	history := map[string]typeSwitchNode{}
	nodeByID := map[string]typeSwitchNode{}
	for _, n := range state.Nodes {
		nodeByID[n.ID] = n
		title := typeSwitchTitleKey(n.Title)
		if title == "" {
			return typeSwitchPlan{}, fmt.Errorf("当前流程节点 %s 缺少标题", n.NodeCode)
		}
		if n.History {
			if _, ok := history[title]; !ok {
				history[title] = n
			}
			continue
		}
		if _, ok := active[title]; ok {
			return typeSwitchPlan{}, fmt.Errorf("当前流程节点标题重复：%s", title)
		}
		active[title] = n
	}

	targetNodes := append([]typeSwitchTemplateNode(nil), target.Nodes...)
	sort.SliceStable(targetNodes, func(i, j int) bool {
		if targetNodes[i].PhaseOrder != targetNodes[j].PhaseOrder {
			return targetNodes[i].PhaseOrder < targetNodes[j].PhaseOrder
		}
		return targetNodes[i].SortOrder < targetNodes[j].SortOrder
	})
	targetByKey := map[string]*typeSwitchTemplateNode{}
	targetByTitle := map[string]*typeSwitchTemplateNode{}
	targetRoles := newTypeSwitchRoleSet()
	for i := range targetNodes {
		n := &targetNodes[i]
		title := typeSwitchTitleKey(n.Title)
		if title == "" {
			return typeSwitchPlan{}, fmt.Errorf("目标流程节点 %s 缺少标题", n.NodeCode)
		}
		if _, ok := targetByTitle[title]; ok {
			return typeSwitchPlan{}, fmt.Errorf("目标流程节点标题重复：%s", title)
		}
		key := typeSwitchNodeKey(n.PhaseCode, n.NodeCode)
		if _, ok := targetByKey[key]; ok {
			return typeSwitchPlan{}, fmt.Errorf("目标流程节点编码重复：%s", key)
		}
		targetByTitle[title] = n
		targetByKey[key] = n
		targetRoles.add(n.RoleKey, n.RoleCategory)
		for _, r := range n.Rules {
			targetRoles.add(r.RoleKey, r.RoleCategory)
		}
	}
	roleKept := func(key, category string) bool {
		return isTypeSwitchExemptRole(key, category) || targetRoles.has(key, category)
	}

	// Only a same-title node stays current. Missing titles leave the pointer
	// empty; the page selects the fallback node from its own title table.
	if cur, ok := nodeByID[state.CurrentNodeID]; ok && !cur.History {
		plan.CurrentNodeKey = typeSwitchNodeKey(cur.PhaseCode, cur.NodeCode)
		if matched, ok := targetByTitle[typeSwitchTitleKey(cur.Title)]; ok {
			plan.TargetCurrentNodeKey = typeSwitchNodeKey(matched.PhaseCode, matched.NodeCode)
		}
	}

	nodeActionByID := map[string]string{}
	targetKeyByNodeID := map[string]string{}
	matchedActive := map[string]bool{}
	for i := range targetNodes {
		t := &targetNodes[i]
		key := typeSwitchNodeKey(t.PhaseCode, t.NodeCode)
		title := typeSwitchTitleKey(t.Title)
		change := typeSwitchNodeChange{Key: key, Title: t.Title, Target: t}
		if src, ok := active[title]; ok {
			change.Action, change.NodeID, change.FromStatus, change.ToStatus = typeSwitchActionKeep, src.ID, src.Status, src.Status
			matchedActive[title] = true
			if change.ToStatus != "done" && change.ToStatus != "skipped" && !t.SkipTaskGeneration {
				// Shared nodes normally skip acceptance. Switching back to a
				// regular requirement still fills a missing PD/UI acceptance
				// when that role has a participant.
				appendTypeSwitchGenerations(&plan, key, t, plan.TargetType != requirementTypeQuick)
			}
		} else if hist, ok := history[title]; ok {
			change.Action, change.NodeID, change.FromStatus = typeSwitchActionRestore, hist.ID, hist.Status
			if isTypeSwitchDoneStatus(hist.Status) {
				change.ToStatus = "done"
			} else {
				change.ToStatus = "pending"
			}
			if change.ToStatus == "pending" && !t.SkipTaskGeneration {
				appendTypeSwitchGenerations(&plan, key, t, plan.TargetType != requirementTypeQuick)
			}
		} else {
			change.Action = typeSwitchActionCreate
			if t.SkipTaskGeneration {
				change.ToStatus = "done"
			} else {
				change.ToStatus = "pending"
				appendTypeSwitchGenerations(&plan, key, t, plan.TargetType != requirementTypeQuick)
			}
		}
		if change.NodeID != "" {
			nodeActionByID[change.NodeID] = change.Action
			targetKeyByNodeID[change.NodeID] = key
		}
		plan.Nodes = append(plan.Nodes, change)
	}
	archivedNodes := make([]typeSwitchNodeChange, 0)
	for title, src := range active {
		if matchedActive[title] {
			continue
		}
		key := typeSwitchNodeKey(src.PhaseCode, src.NodeCode)
		archivedNodes = append(archivedNodes, typeSwitchNodeChange{Action: typeSwitchActionArchive, NodeID: src.ID, Key: key, Title: src.Title, FromStatus: src.Status, ToStatus: src.Status})
		nodeActionByID[src.ID] = typeSwitchActionArchive
	}
	sort.SliceStable(archivedNodes, func(i, j int) bool {
		a, b := nodeByID[archivedNodes[i].NodeID], nodeByID[archivedNodes[j].NodeID]
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.ID < b.ID
	})
	plan.Nodes = append(plan.Nodes, archivedNodes...)

	for _, task := range state.Tasks {
		action := nodeActionByID[task.NodeID]
		nodeKey := targetKeyByNodeID[task.NodeID]
		targetNode := targetByKey[nodeKey]
		nodeReturns := action == typeSwitchActionKeep || action == typeSwitchActionRestore
		if task.Archived {
			if nodeReturns && !typeSwitchTaskStaysHidden(task, plan.TargetType, nodeKey, roleKept) {
				plan.RestoreTaskIDs = append(plan.RestoreTaskIDs, task.ID)
			}
			continue
		}
		switch action {
		case typeSwitchActionArchive:
			plan.ArchiveTaskIDs = append(plan.ArchiveTaskIDs, task.ID)
			continue
		case typeSwitchActionKeep:
		default:
			continue
		}
		if typeSwitchTaskStaysHidden(task, plan.TargetType, nodeKey, roleKept) {
			plan.ArchiveTaskIDs = append(plan.ArchiveTaskIDs, task.ID)
			continue
		}
		if task.WorkItemType == "review" || task.RuleKey == "" {
			continue
		}
		if next := matchTypeSwitchRuleKey(targetNode, task); next != task.RuleKey {
			plan.RuleKeyChanges[task.ID] = next
		}
	}
	plan.Generate = filterTypeSwitchGenerations(plan.Generate, state, plan, targetKeyByNodeID, targetByKey)
	plan.CreateInfoReview = plan.TargetType == requirementTypeProduct && !typeSwitchPlanKeepsInfoReview(state, plan)
	applyTypeSwitchWorkflowReviewPolicy(&plan, state, target, targetKeyByNodeID, targetByKey)
	plan.AutoCompleteNodeKeys = typeSwitchCompletionCandidates(state, plan)
	return plan, nil
}

// Keep migration statuses intact: completion must run after every restored and
// generated work item exists, through the normal lifecycle completion path.
func typeSwitchCompletionCandidates(state typeSwitchState, plan typeSwitchPlan) []string {
	archived, restored := map[string]bool{}, map[string]bool{}
	for _, id := range plan.ArchiveTaskIDs {
		archived[id] = true
	}
	for _, id := range plan.RestoreTaskIDs {
		restored[id] = true
	}
	generated := map[string]bool{}
	for _, g := range plan.Generate {
		generated[g.NodeKey] = true
	}
	var keys []string
	for _, n := range plan.Nodes {
		if n.Target == nil || typeSwitchNodeClosed(n.ToStatus) || generated[n.Key] {
			continue
		}
		total, incomplete := 0, 0
		for _, task := range state.Tasks {
			if task.NodeID != n.NodeID || task.WorkItemType == "review" || archived[task.ID] || (task.Archived && !restored[task.ID]) {
				continue
			}
			total++
			if task.Status != "completed" {
				incomplete++
			}
		}
		if total > 0 && incomplete == 0 {
			keys = append(keys, n.Key)
		}
	}
	return keys
}

func typeSwitchNodeClosed(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "done", "completed", "skipped", "terminated":
		return true
	}
	return false
}

// A pinned publication selects the workflow path for the whole requirement.
// Legacy info review is then absent, and a quality review stays only when its
// source rule has no publication.
func applyTypeSwitchWorkflowReviewPolicy(plan *typeSwitchPlan, state typeSwitchState, target typeSwitchTemplate, targetKeyByNodeID map[string]string, targetByKey map[string]*typeSwitchTemplateNode) {
	if !typeSwitchTemplateUsesWorkflow(target) {
		return
	}
	plan.CreateInfoReview = false
	taskByID := map[string]typeSwitchTask{}
	for _, task := range state.Tasks {
		taskByID[task.ID] = task
	}
	restore := map[string]bool{}
	for _, id := range plan.RestoreTaskIDs {
		restore[id] = true
	}
	archive := map[string]bool{}
	for _, id := range plan.ArchiveTaskIDs {
		archive[id] = true
	}
	for _, task := range state.Tasks {
		hide := isTypeSwitchInfoReview(task) || (isTypeSwitchQualityReview(task) && typeSwitchQualitySourceUsesWorkflow(task, taskByID, targetKeyByNodeID, targetByKey))
		if !hide {
			continue
		}
		if task.Archived {
			delete(restore, task.ID)
			continue
		}
		archive[task.ID] = true
	}
	plan.RestoreTaskIDs = sortedTypeSwitchIDs(restore)
	plan.ArchiveTaskIDs = sortedTypeSwitchIDs(archive)
}

func typeSwitchTemplateRule(rule typeSwitchRule) templaterules.Rule {
	return templaterules.Rule{
		WorkflowID: rule.WorkflowID, WorkflowPublicationID: rule.WorkflowPublicationID, PublicationVersion: rule.PublicationVersion,
		RuleKey: rule.RuleKey, Title: rule.Title, RoleID: rule.RoleID, TaskKind: rule.TaskKind, TaskSubType: rule.TaskSubType,
	}
}

func typeSwitchTemplateUsesWorkflow(target typeSwitchTemplate) bool {
	for _, node := range target.Nodes {
		for _, rule := range node.Rules {
			if strings.TrimSpace(rule.WorkflowPublicationID) != "" {
				return true
			}
		}
	}
	return false
}

func isTypeSwitchQualityReview(task typeSwitchTask) bool {
	return strings.EqualFold(strings.TrimSpace(task.WorkItemType), review.WorkItemTypeReview) &&
		strings.TrimSpace(task.ReviewType) == review.TypeRequirementQuality
}

func typeSwitchQualitySourceUsesWorkflow(task typeSwitchTask, taskByID map[string]typeSwitchTask, targetKeyByNodeID map[string]string, targetByKey map[string]*typeSwitchTemplateNode) bool {
	source, ok := taskByID[strings.TrimSpace(task.SourceWorkItemID)]
	if !ok || strings.TrimSpace(source.RuleKey) == "" {
		return false
	}
	node := targetByKey[targetKeyByNodeID[source.NodeID]]
	if node == nil {
		node = targetByKey[targetKeyByNodeID[task.NodeID]]
	}
	if node == nil {
		return false
	}
	for _, rule := range node.Rules {
		if rule.RuleKey == source.RuleKey && strings.TrimSpace(rule.WorkflowPublicationID) != "" {
			return true
		}
	}
	return false
}

func sortedTypeSwitchIDs(ids map[string]bool) []string {
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// typeSwitchTaskStaysHidden reports tasks the target flow does not show.
// Acceptance tasks are hidden only while the target is quick optimization;
// switching back to a regular requirement restores the existing ones.
func typeSwitchTaskStaysHidden(task typeSwitchTask, targetType, nodeKey string, roleKept func(string, string) bool) bool {
	if isTypeSwitchInfoReview(task) && targetType == requirementTypeQuick {
		return true
	}
	if task.WorkItemType == "review" {
		return false
	}
	if !roleKept(task.RoleKey, task.RoleCategory) {
		return true
	}
	return targetType == requirementTypeQuick && isTypeSwitchAcceptanceTask(task, nodeKey)
}

func typeSwitchAcceptanceCoverKey(nodeKey, roleKey, roleCategory string) string {
	role := strings.ToUpper(strings.TrimSpace(roleKey))
	if role != "PD" && role != "UI" {
		role = strings.ToUpper(strings.TrimSpace(roleCategory))
	}
	return nodeKey + "#accept#" + role
}

func appendTypeSwitchGenerations(plan *typeSwitchPlan, nodeKey string, node *typeSwitchTemplateNode, includeAcceptance bool) {
	for _, rule := range node.Rules {
		if !includeAcceptance && isTypeSwitchAcceptanceTask(typeSwitchTask{RoleKey: rule.RoleKey, RoleCategory: rule.RoleCategory}, nodeKey) {
			continue
		}
		plan.Generate = append(plan.Generate, typeSwitchTaskGeneration{NodeKey: nodeKey, Rule: rule})
	}
}

func typeSwitchPlanKeepsInfoReview(state typeSwitchState, plan typeSwitchPlan) bool {
	restoring := map[string]bool{}
	for _, id := range plan.RestoreTaskIDs {
		restoring[id] = true
	}
	archiving := map[string]bool{}
	for _, id := range plan.ArchiveTaskIDs {
		archiving[id] = true
	}
	for _, task := range state.Tasks {
		if !isTypeSwitchInfoReview(task) {
			continue
		}
		if task.Archived {
			if restoring[task.ID] {
				return true
			}
			continue
		}
		if !archiving[task.ID] {
			return true
		}
	}
	return false
}

// filterTypeSwitchGenerations mirrors the executor: tasks go only to members whose
// role key matches the rule, and a task retained on the target node already
// covers its rule only when key, subtype, kind and role all still match.
func filterTypeSwitchGenerations(gens []typeSwitchTaskGeneration, state typeSwitchState, plan typeSwitchPlan, targetKeyByNodeID map[string]string, targetByKey map[string]*typeSwitchTemplateNode) []typeSwitchTaskGeneration {
	memberRoles := map[string]bool{}
	for _, p := range state.Participants {
		if p.RemovedBySwitch || strings.EqualFold(p.MemberType, "WATCHER") {
			continue
		}
		memberRoles[strings.ToUpper(strings.TrimSpace(p.RoleKey))] = true
		memberRoles[strings.ToUpper(strings.TrimSpace(p.RoleCategory))] = true
	}
	restoring := map[string]bool{}
	for _, id := range plan.RestoreTaskIDs {
		restoring[id] = true
	}
	archiving := map[string]bool{}
	for _, id := range plan.ArchiveTaskIDs {
		archiving[id] = true
	}
	covered := map[string]bool{}
	for _, t := range state.Tasks {
		if (t.Archived && !restoring[t.ID]) || archiving[t.ID] {
			continue
		}
		key := targetKeyByNodeID[t.NodeID]
		if t.RuleKey != "" && targetNodeCoversTask(targetByKey[key], t) {
			covered[key+"/"+t.RuleKey+"/"+t.TaskSubType] = true
		}
		if node := targetByKey[key]; node != nil {
			for _, rule := range node.Rules {
				if typeSwitchExistingTaskCoversRule(t, rule) {
					covered[key+"/"+rule.RuleKey+"/"+rule.TaskSubType] = true
				}
			}
		}
		if isTypeSwitchAcceptanceTask(t, key) {
			covered[typeSwitchAcceptanceCoverKey(key, t.RoleKey, t.RoleCategory)] = true
		}
	}
	out := make([]typeSwitchTaskGeneration, 0, len(gens))
	for _, g := range gens {
		if !memberRoles[strings.ToUpper(strings.TrimSpace(g.Rule.RoleKey))] || covered[g.NodeKey+"/"+g.Rule.RuleKey+"/"+g.Rule.TaskSubType] {
			continue
		}
		if isTypeSwitchAcceptanceTask(typeSwitchTask{RoleKey: g.Rule.RoleKey, RoleCategory: g.Rule.RoleCategory}, g.NodeKey) &&
			covered[typeSwitchAcceptanceCoverKey(g.NodeKey, g.Rule.RoleKey, g.Rule.RoleCategory)] {
			continue
		}
		out = append(out, g)
	}
	return out
}

// typeSwitchExistingTaskCoversRule reports a task that is already the template
// rule, including one created with the node title and no rule key. A stored
// kind or subtype that differs is a different task and does not cover.
func typeSwitchExistingTaskCoversRule(task typeSwitchTask, rule typeSwitchRule) bool {
	if typeSwitchTitleKey(task.Title) == "" || typeSwitchTitleKey(task.Title) != typeSwitchTitleKey(rule.Title) {
		return false
	}
	if !sameTypeSwitchRole(rule.RoleKey, rule.RoleCategory, task.RoleKey, task.RoleCategory) {
		return false
	}
	if task.TaskKind != "" && task.TaskKind != rule.TaskKind {
		return false
	}
	if task.TaskSubType != "" && task.TaskSubType != rule.TaskSubType {
		return false
	}
	return true
}

// targetNodeCoversTask reports whether a retained or restored task still
// satisfies one of the target node's rules. Subtype and kind stay in the
// match because one rule key can be reused with a different subtype. The
// task's resolved role is not required: after a previous switch the node
// rules no longer contain the old key, so role lookup falls back to the
// node role and would hide a task that still carries the original rule key.
func targetNodeCoversTask(node *typeSwitchTemplateNode, task typeSwitchTask) bool {
	if node == nil || task.RuleKey == "" {
		return false
	}
	for _, r := range node.Rules {
		if r.RuleKey == task.RuleKey && r.TaskSubType == task.TaskSubType && r.TaskKind == task.TaskKind {
			return true
		}
	}
	return false
}

// matchTypeSwitchRuleKey keeps a task's role resolvable after the node adopts
// the target rules: same key and role first, then role + kind + subtype, then
// role + kind. An empty result clears the key so the node role applies.
func matchTypeSwitchRuleKey(node *typeSwitchTemplateNode, task typeSwitchTask) string {
	if node == nil {
		return ""
	}
	for _, r := range node.Rules {
		if r.RuleKey == task.RuleKey && sameTypeSwitchRole(r.RoleKey, r.RoleCategory, task.RoleKey, task.RoleCategory) {
			return r.RuleKey
		}
	}
	for _, r := range node.Rules {
		if sameTypeSwitchRole(r.RoleKey, r.RoleCategory, task.RoleKey, task.RoleCategory) && r.TaskKind == task.TaskKind && r.TaskSubType == task.TaskSubType {
			return r.RuleKey
		}
	}
	for _, r := range node.Rules {
		if sameTypeSwitchRole(r.RoleKey, r.RoleCategory, task.RoleKey, task.RoleCategory) && r.TaskKind == task.TaskKind {
			return r.RuleKey
		}
	}
	return ""
}
