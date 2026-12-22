package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/templaterules"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/ctxkey"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

const lifecycleExtraKey = "lifecycle"
const lifecycleRequirementStatusPendingStart = "pending_start"

type lifecycleRequirementExtra struct {
	DevelopmentFlow        *lifecycleDevelopmentFlow                     `json:"developmentFlow,omitempty"`
	RegionalInfo           *types.RegionalRequirementFields              `json:"regionalInfo,omitempty"`
	RegionalSkipPreRelease bool                                          `json:"regionalSkipPreRelease,omitempty"`
	ProjectID              string                                        `json:"projectId,omitempty"`
	BusinessIDs            []string                                      `json:"businessIds,omitempty"`
	ParentBusinessID       *int64                                        `json:"parentBusinessId,omitempty"`
	ParentBusinessName     string                                        `json:"parentBusinessName,omitempty"`
	CreatorID              string                                        `json:"creatorId,omitempty"`
	CreatorName            string                                        `json:"creatorName,omitempty"`
	ActualProposer         *string                                       `json:"actualProposer"`
	FunctionalModule       string                                        `json:"functionalModule,omitempty"`
	ExpectedGoLive         *string                                       `json:"expectedGoLive"`
	Members                []types.CreateLifecycleProjectMemberRoleGroup `json:"members"`
	EnabledRoleKeys        []string                                      `json:"enabledRoleKeys,omitempty"`
	Cards                  map[string]types.LifecycleCardState           `json:"cards"`
	TraceID                string                                        `json:"traceId,omitempty"`
	TraceDocPath           string                                        `json:"traceDocPath,omitempty"`
	TraceDocsBranch        string                                        `json:"traceDocsBranch,omitempty"`
	TraceStatus            string                                        `json:"traceStatus,omitempty"`
	TraceStatusText        string                                        `json:"traceStatusText,omitempty"`
	SecurityAcceptanceInfo string                                        `json:"securityAcceptanceInfo,omitempty"`
}

type lifecycleNodeExtra struct {
	CardID            string                  `json:"cardId,omitempty"`
	Series            string                  `json:"series,omitempty"`
	SelectedSkillID   *string                 `json:"selectedSkillId"`
	SkillIDs          []string                `json:"skillIds,omitempty"`
	SkillKeys         []string                `json:"skillKeys,omitempty"`
	AvailableSkillIDs []string                `json:"availableSkillIds,omitempty"`
	RunCompleted      bool                    `json:"runCompleted"`
	Schedules         []lifecycleNodeSchedule `json:"schedules,omitempty"`
}

type lifecycleNodeSchedule struct {
	AssigneeUserID string   `json:"assigneeUserId,omitempty"`
	PlannedStartAt *string  `json:"plannedStartAt,omitempty"`
	PlannedEndAt   *string  `json:"plannedEndAt,omitempty"`
	EstimateDays   *float64 `json:"estimateDays,omitempty"`
}

type lifecycleTaskExtra struct {
	CardID          string                   `json:"cardId,omitempty"`
	AssigneeUserID  string                   `json:"assigneeUserId,omitempty"`
	SkillIDs        []string                 `json:"skillIds,omitempty"`
	AgentIDs        []string                 `json:"agentIds,omitempty"`
	SelectedSkillID string                   `json:"selectedSkillId,omitempty"`
	LaunchPlatform  string                   `json:"launchPlatform,omitempty"`
	TraceID         string                   `json:"traceId,omitempty"`
	TraceDocPath    string                   `json:"traceDocPath,omitempty"`
	TraceDocsBranch string                   `json:"traceDocsBranch,omitempty"`
	TraceStatus     string                   `json:"traceStatus,omitempty"`
	TraceStatusText string                   `json:"traceStatusText,omitempty"`
	NexusContext    *types.TaskNexusContext  `json:"nexusContext,omitempty"`
	NexusKnowledge  *lifecycleNexusKnowledge `json:"nexusKnowledge,omitempty"`
}

type lifecycleNexusKnowledge struct {
	WikiID           string `json:"wikiId,omitempty"`
	WikiName         string `json:"wikiName,omitempty"`
	Enabled          bool   `json:"enabled"`
	DocumentEndpoint string `json:"documentEndpoint,omitempty"`
}

type lifecyclePhaseDefinition struct {
	Code  string
	Name  string
	Order int
}

type lifecycleCardDefinition struct {
	ID        string
	Series    string
	Title     string
	PhaseCode string
	SortOrder int
}

var lifecyclePhaseDefinitions = []lifecyclePhaseDefinition{
	{Code: "START", Name: "阶段一：需求启动", Order: 1},
	{Code: "RESEARCH", Name: "阶段二：需求预研", Order: 2},
	{Code: "DESIGN", Name: "阶段三：深化设计", Order: 3},
	{Code: "IMPLEMENT", Name: "阶段四：需求实施", Order: 4},
	{Code: "RELEASE", Name: "阶段五：需求发布", Order: 5},
}

var lifecycleCardDefinitions = []lifecycleCardDefinition{
	{ID: "P1", Series: "P", Title: "需求调研", PhaseCode: "START", SortOrder: 1},
	{ID: "P2", Series: "P", Title: "竞品分析", PhaseCode: "START", SortOrder: 2},
	{ID: "P3", Series: "P", Title: "需求文档生成", PhaseCode: "START", SortOrder: 3},
	{ID: "P5", Series: "P", Title: "PRD 持续精化", PhaseCode: "RESEARCH", SortOrder: 1},
	{ID: "D1", Series: "D", Title: "UI 框架预研", PhaseCode: "RESEARCH", SortOrder: 2},
	{ID: "V1", Series: "V", Title: "技术架构预研", PhaseCode: "RESEARCH", SortOrder: 3},
	{ID: "T1", Series: "T", Title: "测试策略预研", PhaseCode: "RESEARCH", SortOrder: 4},
	{ID: "M1", Series: "M", Title: "需求排期", PhaseCode: "DESIGN", SortOrder: 1},
	{ID: "D2", Series: "D", Title: "高保真 UI 设计", PhaseCode: "DESIGN", SortOrder: 2},
	{ID: "V2", Series: "V", Title: "技术方案确认", PhaseCode: "DESIGN", SortOrder: 3},
	{ID: "T2", Series: "T", Title: "测试用例详化", PhaseCode: "DESIGN", SortOrder: 4},
	{ID: "V3", Series: "V", Title: "代码实现与审查", PhaseCode: "IMPLEMENT", SortOrder: 1},
	{ID: "T3", Series: "T", Title: "逐模块测试", PhaseCode: "IMPLEMENT", SortOrder: 2},
	{ID: "P7", Series: "P", Title: "PD 验收", PhaseCode: "IMPLEMENT", SortOrder: 3},
	{ID: "D3", Series: "D", Title: "UI 验收", PhaseCode: "IMPLEMENT", SortOrder: 4},
	{ID: "T4", Series: "T", Title: "最终回归测试", PhaseCode: "RELEASE", SortOrder: 1},
	{ID: "V4", Series: "V", Title: "安全合规扫描", PhaseCode: "RELEASE", SortOrder: 2},
}

var defaultLifecycleNodeCardIDs = map[string]struct{}{
	"P2": {},
	"P3": {},
	"P5": {},
	"V1": {},
	"T1": {},
	"V2": {},
	"V3": {},
	"T3": {},
	"V4": {},
}

var defaultLifecycleCardSkillKeys = map[string][]string{
	"P2": {"competitive-research"},
	"P3": {"ai-capability-spec"},
	"P5": {"figma-make-design-spec", "test-cases"},
	"V1": {"trace"},
	"T1": {"ai-test-orchestrator", "requirement-analyzer", "test-case-design", "test-case-writer", "test-case-generation", "incremental-coverage-test-generator"},
	"V2": {"technical-doc"},
	"V3": {"audit", "coder", "guard", "qa", "ship"},
	"T3": {"ai-test-orchestrator", "requirement-analyzer", "test-point-analyzer", "test-report-analyzer", "locust-load-tester", "lark-report-publisher"},
	"V4": {"security-compliance-review"},
}

type LifecycleAPILogic struct {
	logx.Logger
	ctx                         context.Context
	svcCtx                      *svc.ServiceContext
	afterCommit                 *[]func(*LifecycleAPILogic)
	afterRollback               *[]func(*LifecycleAPILogic)
	lifecyclePushSenderOverride func(*LifecycleAPILogic, larknotify.LifecyclePush)
}

func (l *LifecycleAPILogic) sendLifecyclePushAsync(push larknotify.LifecyclePush) {
	if l != nil && l.lifecyclePushSenderOverride != nil {
		l.lifecyclePushSenderOverride(l, push)
		return
	}
	larknotify.SendLifecyclePushAsync(l.ctx, l.svcCtx.ConfPtr(), push, l.svcCtx.UsersModel)
}

func NewLifecycleAPILogic(ctx context.Context, svcCtx *svc.ServiceContext) *LifecycleAPILogic {
	ctx = bindActivityOperation(ctx)
	return &LifecycleAPILogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *LifecycleAPILogic) afterCommitOrRun(fn func(*LifecycleAPILogic)) {
	if fn == nil {
		return
	}
	if l != nil && l.afterCommit != nil {
		*l.afterCommit = append(*l.afterCommit, fn)
		return
	}
	fn(l)
}

func (l *LifecycleAPILogic) afterRollbackOnly(fn func(*LifecycleAPILogic)) {
	if fn == nil || l == nil || l.afterRollback == nil {
		return
	}
	*l.afterRollback = append(*l.afterRollback, fn)
}

// resolveActorUserID：鉴权写入的 userId 优先；否则在 AllowDemoUserIDFallback 下使用 X-Demo-User-Id；再否则沿用默认占位。
func (l *LifecycleAPILogic) resolveActorUserID(demoHeader string) string {
	if v, ok := l.ctx.Value(ctxkey.UserIDKey).(string); ok {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	if s := strings.TrimSpace(larknotify.LifecycleDemoUserIDFromContext(l.ctx)); s != "" {
		return s
	}
	if l.svcCtx != nil && l.svcCtx.Conf().Auth.AllowDemoUserIDFallback {
		if s := strings.TrimSpace(demoHeader); s != "" {
			return s
		}
	}
	return currentUserID("")
}

// requirementNotifySnapshot 用于飞书推送：拉需求标题与 REQ 编号（失败时返回空串）。
func (l *LifecycleAPILogic) requirementNotifySnapshot(requirementID string) (title, reqNo string) {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return "", ""
	}
	id := strings.TrimSpace(requirementID)
	if id == "" {
		return "", ""
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, id)
	if err != nil {
		return "", ""
	}
	return strings.TrimSpace(row.Title), strings.TrimSpace(row.RequirementNo)
}

func cardNotifyLabel(cardID string, nodes ...*model.RequirementNodes) string {
	// 模板节点的实际名称优先；旧固定卡片表仅兼容没有节点名称的历史数据。
	for _, node := range nodes {
		if node != nil {
			if title := strings.TrimSpace(node.Title); title != "" {
				return title
			}
		}
	}
	if def := findCardDefinition(cardID); def != nil {
		return def.Title + "（" + cardID + "）"
	}
	return cardID
}

func formatSkillForNotify(s *model.Skills) string {
	if s == nil {
		return ""
	}
	dn := ""
	if s.DisplayName.Valid {
		dn = strings.TrimSpace(s.DisplayName.String)
	}
	nm := strings.TrimSpace(s.Name)
	key := strings.TrimSpace(s.SkillKey)
	switch {
	case dn != "" && key != "" && dn != key:
		return fmt.Sprintf("%s（%s）", dn, key)
	case dn != "":
		return dn
	case nm != "" && key != "" && nm != key:
		return fmt.Sprintf("%s（%s）", nm, key)
	case nm != "":
		return nm
	case key != "":
		return key
	default:
		return ""
	}
}

// skillNotifyTextOptional 解析技能后返回可读名；解析失败返回空串（飞书文案里不展示裸 ID）。
func (l *LifecycleAPILogic) skillNotifyTextOptional(skillRef *string) string {
	if l == nil || skillRef == nil {
		return ""
	}
	ref := strings.TrimSpace(*skillRef)
	if ref == "" {
		return ""
	}
	s, err := l.resolveSkillRef(ref)
	if err != nil || s == nil {
		return ""
	}
	return formatSkillForNotify(s)
}

func defaultLifecycleMembers() []types.CreateLifecycleProjectMemberRoleGroup {
	return []types.CreateLifecycleProjectMemberRoleGroup{}
}

func defaultLifecycleCards() map[string]types.LifecycleCardState {
	cards := make(map[string]types.LifecycleCardState, len(lifecycleCardDefinitions))
	for _, def := range lifecycleCardDefinitions {
		cards[def.ID] = types.LifecycleCardState{Status: types.LifecycleCardStatusPending}
	}
	return cards
}

func normalizeLifecycleRequirementExtra(extra lifecycleRequirementExtra, legacyRegional bool) lifecycleRequirementExtra {
	if extra.Members == nil {
		extra.Members = defaultLifecycleMembers()
	}
	if legacyRegional && extra.RegionalInfo != nil {
		// Regional flow controls own node visibility; task assignments use template roles.
		extra.EnabledRoleKeys = nil
		return extra
	}
	base := defaultLifecycleCards()
	for key, value := range extra.Cards {
		base[key] = value
	}
	extra.Cards = base
	return extra
}

func parseExtraBucket(raw string, out any) (map[string]json.RawMessage, error) {
	root := map[string]json.RawMessage{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &root); err != nil {
			return nil, err
		}
	}
	if payload, ok := root[lifecycleExtraKey]; ok && len(payload) > 0 {
		if err := json.Unmarshal(payload, out); err != nil {
			return nil, err
		}
	} else if _, isTask := out.(*lifecycleTaskExtra); isTask && len(root) > 0 {
		// Legacy generic tasks stored capability selections at the top level.
		if err := json.Unmarshal([]byte(raw), out); err != nil {
			return nil, err
		}
	}
	return root, nil
}

func writeExtraBucket(root map[string]json.RawMessage, value any) (string, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	if root == nil {
		root = map[string]json.RawMessage{}
	}
	root[lifecycleExtraKey] = payload
	full, err := json.Marshal(root)
	if err != nil {
		return "", err
	}
	return string(full), nil
}

func requirementStatusToLifecycle(status string) types.LifecycleRequirementStatus {
	switch status {
	case "DONE":
		return types.LifecycleRequirementStatusCompleted
	case "TERMINATED":
		return types.LifecycleRequirementStatusTerminated
	case "SUSPENDED":
		return types.LifecycleRequirementStatusSuspended
	default:
		return types.LifecycleRequirementStatusInProgress
	}
}

func lifecycleRequirementIsPendingStart(item types.LifecycleRequirement, now time.Time) bool {
	if item.Status != types.LifecycleRequirementStatusInProgress || item.ProposedAt == nil || *item.ProposedAt == 0 {
		return false
	}
	proposedAt := time.Unix(*item.ProposedAt, 0).In(now.Location())
	proposedDayStart := time.Date(proposedAt.Year(), proposedAt.Month(), proposedAt.Day(), 0, 0, 0, 0, now.Location())
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return todayStart.Before(proposedDayStart)
}

func lifecycleRequirementMatchesStatus(item types.LifecycleRequirement, status string, now time.Time) bool {
	status = strings.TrimSpace(status)
	if status == "" {
		return true
	}
	if status == lifecycleRequirementStatusPendingStart {
		return lifecycleRequirementIsPendingStart(item, now)
	}
	if string(item.Status) != status {
		return false
	}
	if status == string(types.LifecycleRequirementStatusInProgress) {
		return !lifecycleRequirementIsPendingStart(item, now)
	}
	return true
}

func lifecycleStatusToRequirement(status types.LifecycleRequirementStatus) string {
	switch status {
	case types.LifecycleRequirementStatusCompleted:
		return "DONE"
	case types.LifecycleRequirementStatusTerminated:
		return "TERMINATED"
	default:
		return "ACTIVE"
	}
}

func terminalRequirementNodeStatus(requirementStatus string) (types.LifecycleCardStatus, bool, bool) {
	switch strings.ToUpper(strings.TrimSpace(requirementStatus)) {
	case "DONE":
		return types.LifecycleCardStatusDone, true, true
	case "TERMINATED":
		return types.LifecycleCardStatusTerminated, false, false
	default:
		return "", false, false
	}
}

func shouldSyncTerminalRequirementNode(requirementStatus string, nodeStatus string) bool {
	normalized := strings.ToLower(strings.TrimSpace(nodeStatus))
	switch strings.ToUpper(strings.TrimSpace(requirementStatus)) {
	case "DONE":
		return normalized != string(types.LifecycleCardStatusDone) &&
			normalized != string(types.LifecycleCardStatusSkipped)
	case "TERMINATED":
		return normalized != string(types.LifecycleCardStatusDone) &&
			normalized != string(types.LifecycleCardStatusSkipped) &&
			normalized != string(types.LifecycleCardStatusTerminated)
	default:
		return false
	}
}

func (l *LifecycleAPILogic) syncRequirementTerminalNodes(row *model.Requirements, extra *lifecycleRequirementExtra, now time.Time) ([]*model.RequirementNodes, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil || row == nil || strings.TrimSpace(row.Id) == "" {
		return nil, nil
	}
	targetStatus, markCompleted, runCompleted := terminalRequirementNodeStatus(row.Status)
	if targetStatus == "" {
		return nil, nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	nodes, err := l.svcCtx.RequirementNodesModel.FindByRequirement(l.ctx, row.Id)
	if err != nil {
		return nil, err
	}
	localExtra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if extra != nil {
		localExtra = *extra
	} else {
		if _, err := parseExtraBucket(row.Extra, &localExtra); err != nil {
			return nil, err
		}
		localExtra = normalizeLifecycleRequirementExtra(localExtra, isRegionalRequirement(row))
	}
	if localExtra.Cards == nil {
		localExtra.Cards = map[string]types.LifecycleCardState{}
	}
	actorID := ""
	if l != nil {
		actorID = l.currentLifecycleMemberUserID()
	}
	changed := make([]*model.RequirementNodes, 0)
	extraChanged := false
	for _, node := range nodes {
		if node == nil || !shouldSyncTerminalRequirementNode(row.Status, node.Status) {
			continue
		}
		nodeExtra := lifecycleNodeExtra{}
		root, err := parseExtraBucket(node.Extra, &nodeExtra)
		if err != nil {
			return nil, err
		}
		cardID := firstNonEmpty(strings.TrimSpace(nodeExtra.CardID), strings.TrimSpace(node.NodeCode))
		if cardID != "" {
			state := localExtra.Cards[cardID]
			state.Status = targetStatus
			state.RunCompleted = runCompleted
			localExtra.Cards[cardID] = state
			extraChanged = true
		}
		nodeExtra.RunCompleted = runCompleted
		nodeText, err := writeExtraBucket(root, nodeExtra)
		if err != nil {
			return nil, err
		}
		node.Extra = nodeText
		node.Status = string(targetStatus)
		node.UpdatedAt = now
		if markCompleted {
			node.CompletedAt = sql.NullTime{Time: now, Valid: true}
		} else {
			node.CompletedAt = sql.NullTime{}
		}
		ensureRequirementNodeLifecycleTimes(node, node.Status, now)
		if actorID != "" {
			node.UpdatedBy = nullableStringFromRaw(actorID)
		}
		if err := l.svcCtx.RequirementNodesModel.UpdateRuntimeFields(l.ctx, node); err != nil {
			return nil, err
		}
		changed = append(changed, node)
	}
	if extraChanged {
		if extra != nil {
			*extra = localExtra
		}
		if err := l.saveRequirementExtra(row, localExtra); err != nil {
			return nil, err
		}
	}
	return changed, nil
}

func isValidPriority(priority string) bool {
	return priority == "P0" || priority == "P1" || priority == "P2" || priority == "P3"
}

func isValidCardStatus(status types.LifecycleCardStatus) bool {
	return status == types.LifecycleCardStatusPending ||
		status == types.LifecycleCardStatusActive ||
		status == types.LifecycleCardStatusDone ||
		status == types.LifecycleCardStatusSkipped
}

func currentUserID(userID string) string {
	if strings.TrimSpace(userID) == "" {
		return "u-pm"
	}
	return userID
}

func (l *LifecycleAPILogic) resolveLifecycleUserDisplayName(userID string) string {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return ""
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return userID
	}
	row, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID)
	if err != nil || row == nil {
		return userID
	}
	if username := strings.TrimSpace(row.Username); username != "" {
		return username
	}
	if userKey := strings.TrimSpace(row.UserKey); userKey != "" {
		return userKey
	}
	return userID
}

func (l *LifecycleAPILogic) resolveLifecycleUserAvatar(userID string) string {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return ""
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return ""
	}
	row, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID)
	if err != nil || row == nil {
		return ""
	}
	if row.AvatarURL.Valid {
		return strings.TrimSpace(row.AvatarURL.String)
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func findCardDefinition(cardID string) *lifecycleCardDefinition {
	for i := range lifecycleCardDefinitions {
		if lifecycleCardDefinitions[i].ID == cardID {
			return &lifecycleCardDefinitions[i]
		}
	}
	return nil
}

func findPhaseName(phaseCode string) string {
	for _, def := range lifecyclePhaseDefinitions {
		if def.Code == phaseCode {
			return def.Name
		}
	}

	return ""
}

func lifecycleCardStatusText(status types.LifecycleCardStatus) string {
	switch status {
	case types.LifecycleCardStatusDone:
		return "已完成"
	case types.LifecycleCardStatusActive:
		return "进行中"
	case types.LifecycleCardStatusSkipped:
		return "已跳过"
	case types.LifecycleCardStatusTerminated:
		return "已终止"
	default:
		return "待开始"
	}
}

func buildLifecycleResponseCards(cards map[string]types.LifecycleCardState) map[string]types.LifecycleCardState {
	result := make(map[string]types.LifecycleCardState, len(cards))
	for cardID, state := range cards {
		enriched := state
		enriched.StatusText = lifecycleCardStatusText(state.Status)
		if def := findCardDefinition(cardID); def != nil {
			enriched.Title = def.Title
			enriched.Series = def.Series
			enriched.PhaseCode = def.PhaseCode
			enriched.PhaseName = findPhaseName(def.PhaseCode)
			enriched.SortOrder = def.SortOrder
		}
		result[cardID] = enriched
	}

	return result
}

func currentPhaseCode(cards map[string]types.LifecycleCardState) string {
	phaseOrder := []string{"START", "RESEARCH", "DESIGN", "IMPLEMENT", "RELEASE"}
	for _, code := range phaseOrder {
		resolved := true
		for _, def := range lifecycleCardDefinitions {
			if def.PhaseCode != code {
				continue
			}
			state, ok := cards[def.ID]
			if !ok {
				resolved = false
				break
			}
			if state.Status != types.LifecycleCardStatusDone && state.Status != types.LifecycleCardStatusSkipped {
				resolved = false
				break
			}
		}
		if !resolved {
			return code
		}
	}
	return "RELEASE"
}

func requirementToLifecycle(row *model.Requirements) (*types.LifecycleRequirement, error) {
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return nil, err
	}
	extra = normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row))
	projectID := extra.ProjectID
	if projectID == "" && row.ProjectId.Valid {
		projectID = row.ProjectId.String
	}
	resp := &types.LifecycleRequirement{
		ID:                        row.Id,
		Title:                     row.Title,
		Description:               row.Description,
		ProjectID:                 projectID,
		LeadBusinessID:            nullableStringOrEmpty(row.LeadBusinessId),
		Priority:                  row.Priority,
		CreatorID:                 extra.CreatorID,
		CreatorName:               extra.CreatorName,
		ProposerUserID:            nullableStringOrEmpty(row.ProposerUserId),
		ActualProposer:            extra.ActualProposer,
		FunctionalModule:          extra.FunctionalModule,
		ClientTypes:               append([]string{}, row.InfoReviewClientTypes...),
		Complexity:                nullableStringOrEmpty(row.InfoReviewComplexity),
		RequirementType:           nullableStringOrEmpty(row.InfoReviewRequirementType),
		ProposedAt:                nullableTimeToUnixTimestamp(row.ProposedAt.Time, row.ProposedAt.Valid),
		ExpectedGoLive:            optionalTimeStringToDateString(extra.ExpectedGoLive),
		ReleasedDate:              nullableTimeToDateString(row.ReleasedDate.Time, row.ReleasedDate.Valid),
		ReleasedAt:                nullableTimeToUnixTimestamp(row.ReleasedAt.Time, row.ReleasedAt.Valid),
		FeExpectedReleaseDate:     nullableTimeToDateString(row.FeExpectedReleaseDate.Time, row.FeExpectedReleaseDate.Valid),
		AppExpectedReleaseDate:    nullableTimeToDateString(row.AppExpectedReleaseDate.Time, row.AppExpectedReleaseDate.Valid),
		ServerExpectedReleaseDate: nullableTimeToDateString(row.ServerExpectedReleaseDate.Time, row.ServerExpectedReleaseDate.Valid),
		CompletedAt:               nullableTimeToUnixTimestamp(row.CompletedAt.Time, row.CompletedAt.Valid),
		TemplateID:                nullableStringOrEmpty(row.TemplateId),
		TemplateName:              nullableStringOrEmpty(row.TemplateNameSnapshot),
		Members:                   []types.LifecycleProjectRoleGroup{},
		Status:                    requirementStatusToLifecycle(row.Status),
		Summary:                   row.Summary.String,
		Cards:                     buildLifecycleResponseCards(extra.Cards),
		UpdatedAt:                 toUnixTimestamp(row.UpdatedAt),
		CreatedAt:                 toUnixTimestamp(row.CreatedAt),
		RequirementNo:             row.RequirementNo,
		RequiresTranslation:       row.RequiresTranslation,
		SecurityAcceptanceInfo:    extra.SecurityAcceptanceInfo,
	}
	return resp, nil
}

func taskToLifecycle(row *model.RequirementTasks) (types.LifecycleTask, error) {
	extra := lifecycleTaskExtra{}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return types.LifecycleTask{}, err
	}
	resp := types.LifecycleTask{
		ID:                row.Id,
		TaskNo:            row.TaskNo,
		RequirementID:     row.RequirementId.String,
		CardID:            extra.CardID,
		RequirementNodeID: row.RequirementNodeId.String,
		WorkItemID:        row.WorkItemId.String,
		AssigneeUserID:    strings.TrimSpace(extra.AssigneeUserID),
		SkillIDs:          append([]string(nil), extra.SkillIDs...),
		AgentIDs:          append([]string(nil), extra.AgentIDs...),
		LaunchPlatform:    strings.TrimSpace(extra.LaunchPlatform),
		TaskType:          row.TaskType,
		Prompt:            row.Prompt,
		InputPayload:      row.InputPayload,
		ResultSummary:     row.ResultSummary,
		GeneratedMaterial: row.GeneratedMaterial,
		Status:            lifecycleTaskStatus(row.Status),
		TriggerSource:     row.TriggerSource,
		NexusContext:      extra.NexusContext,
		NexusKnowledge:    lifecycleNexusKnowledgeToTask(extra.NexusKnowledge),
		CreatedAt:         toUnixTimestamp(row.CreatedAt),
		UpdatedAt:         toUnixTimestamp(row.UpdatedAt),
	}
	if len(resp.SkillIDs) == 0 && row.SkillId.Valid {
		resp.SkillIDs = []string{row.SkillId.String}
	} else if len(resp.SkillIDs) == 0 && extra.SelectedSkillID != "" {
		resp.SkillIDs = []string{extra.SelectedSkillID}
	}
	if row.ErrorMessage.Valid {
		resp.ErrorMessage = row.ErrorMessage.String
	}
	if row.StartedAt.Valid {
		resp.StartedAt = nullableTimeToUnixTimestamp(row.StartedAt.Time, row.StartedAt.Valid)
	}
	if row.FinishedAt.Valid {
		resp.FinishedAt = nullableTimeToUnixTimestamp(row.FinishedAt.Time, row.FinishedAt.Valid)
	}
	return resp, nil
}

func lifecycleNexusKnowledgeToTask(value *lifecycleNexusKnowledge) *types.TaskNexusKnowledge {
	if value == nil {
		return nil
	}
	wikiID := strings.TrimSpace(value.WikiID)
	if wikiID == "" || !value.Enabled {
		return nil
	}
	return &types.TaskNexusKnowledge{
		WikiID:           wikiID,
		WikiName:         strings.TrimSpace(value.WikiName),
		Enabled:          true,
		DocumentEndpoint: strings.TrimSpace(value.DocumentEndpoint),
	}
}

func (l *LifecycleAPILogic) ensureRole(roleKey string) (string, error) {
	if l.svcCtx.RolesModel == nil {
		return "", nil
	}
	row, err := l.svcCtx.RolesModel.FindOneByRoleKey(l.ctx, roleKey)
	if err == nil {
		return row.Id, nil
	}
	if err != model.ErrNotFound {
		return "", err
	}
	nameMap := map[string]string{
		"PM": "项目经理", "PD": "产品经理", "UI": "UI 设计", "QC": "测试", "OPS": "运维",
		"FE": "前端开发", "BE": "后端开发", "WBE": "Web 后端开发", "APP": "客户端开发", "ENGINE": "引擎开发",
	}
	data := &model.Roles{
		Id:          uuid.New().String(),
		RoleKey:     roleKey,
		Name:        nameMap[roleKey],
		Status:      "ACTIVE",
		SortOrder:   0,
		Extra:       "{}",
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
		Description: sql.NullString{String: "auto bootstrap for lifecycle demo", Valid: true},
	}
	if _, err := l.svcCtx.RolesModel.Insert(l.ctx, data); err != nil {
		if existing, findErr := l.svcCtx.RolesModel.FindOneByRoleKey(l.ctx, roleKey); findErr == nil {
			return existing.Id, nil
		}
		return "", err
	}
	return data.Id, nil
}

func lifecycleTaskStatus(status string) string {
	status = strings.TrimSpace(status)
	if status == "cancelled" {
		return "stopped"
	}
	return status
}

func roleKeyFromSeries(series string) string {
	switch series {
	case "P":
		return "PD"
	case "D", "U":
		return "UI"
	case "V":
		return "BE"
	case "T":
		return "QC"
	case "O":
		return "OPS"
	default:
		return "PM"
	}
}

func (l *LifecycleAPILogic) resolveDefaultCardSkills(cardID string) ([]*model.Skills, error) {
	skillKeys := defaultLifecycleCardSkillKeys[cardID]
	if len(skillKeys) == 0 {
		return nil, nil
	}
	result := make([]*model.Skills, 0, len(skillKeys))
	seen := make(map[string]struct{}, len(skillKeys))
	for _, skillKey := range skillKeys {
		skillKey = strings.TrimSpace(skillKey)
		if skillKey == "" {
			continue
		}
		if _, ok := seen[skillKey]; ok {
			continue
		}
		seen[skillKey] = struct{}{}
		skill, err := l.resolveSkillRef(skillKey)
		if err != nil {
			return nil, err
		}
		if skill == nil {
			return nil, fmt.Errorf("default skill not found for card %s: %s", cardID, skillKey)
		}
		result = append(result, skill)
	}
	return result, nil
}

func (l *LifecycleAPILogic) ensureRequirementWorkflowStructure(requirementID string, cards map[string]types.LifecycleCardState) error {
	if l.svcCtx.RequirementPhasesModel == nil || l.svcCtx.RequirementNodesModel == nil {
		return nil
	}
	phaseRows, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return err
	}
	phaseByCode := make(map[string]*model.RequirementPhases, len(phaseRows))
	phaseByOrder := make(map[int64]*model.RequirementPhases, len(phaseRows))
	for _, phase := range phaseRows {
		phaseByCode[phase.PhaseCode] = phase
		phaseByOrder[phase.PhaseOrder] = phase
	}
	for _, def := range lifecyclePhaseDefinitions {
		if phase, ok := phaseByCode[def.Code]; ok {
			if err := l.syncRequirementPhaseDefinition(phase, def.Code, def.Name, int64(def.Order), sql.NullString{}); err != nil {
				return err
			}
			phaseByOrder[phase.PhaseOrder] = phase
			continue
		}
		if phase, ok := phaseByOrder[int64(def.Order)]; ok {
			if err := l.syncRequirementPhaseDefinition(phase, def.Code, def.Name, int64(def.Order), sql.NullString{}); err != nil {
				return err
			}
			phaseByCode[def.Code] = phase
			continue
		}
		phase := &model.RequirementPhases{
			Id:            uuid.New().String(),
			RequirementId: requirementID,
			PhaseCode:     def.Code,
			PhaseName:     def.Name,
			PhaseOrder:    int64(def.Order),
			Status:        "PENDING",
			CreatedAt:     time.Now(),
			UpdatedAt:     time.Now(),
			Extra:         "{}",
		}
		if def.Order == 1 {
			phase.Status = "ACTIVE"
		}
		if _, err := l.svcCtx.RequirementPhasesModel.Insert(l.ctx, phase); err != nil {
			return err
		}
		phaseByCode[def.Code] = phase
		phaseByOrder[phase.PhaseOrder] = phase
	}
	for _, def := range lifecycleCardDefinitions {
		if _, ok := defaultLifecycleNodeCardIDs[def.ID]; !ok {
			continue
		}
		phase := phaseByCode[def.PhaseCode]
		if phase == nil {
			continue
		}
		nodes, err := l.svcCtx.RequirementNodesModel.FindByPhase(l.ctx, phase.Id)
		if err != nil {
			return err
		}
		existingByOrder := make(map[int64]*model.RequirementNodes, len(nodes))
		var existingByCode *model.RequirementNodes
		for _, node := range nodes {
			existingByOrder[node.SortOrder] = node
			if node.NodeCode == def.ID {
				existingByCode = node
			}
		}
		roleID, err := l.ensureRole(roleKeyFromSeries(def.Series))
		if err != nil {
			return err
		}
		defaultSkills, err := l.resolveDefaultCardSkills(def.ID)
		if err != nil {
			return err
		}
		var selectedSkillID *string
		skillIDs := make([]string, 0, len(defaultSkills))
		skillKeys := make([]string, 0, len(defaultSkills))
		if len(defaultSkills) > 0 {
			skillID := defaultSkills[0].Id
			selectedSkillID = &skillID
		}
		for _, skill := range defaultSkills {
			if skill == nil {
				continue
			}
			skillIDs = append(skillIDs, skill.Id)
			skillKeys = append(skillKeys, skill.SkillKey)
		}
		nodeExtraText, err := writeExtraBucket(nil, lifecycleNodeExtra{CardID: def.ID, Series: def.Series, SelectedSkillID: selectedSkillID, SkillIDs: skillIDs, SkillKeys: skillKeys})
		if err != nil {
			return err
		}
		status := string(cards[def.ID].Status)
		if status == "" {
			status = string(types.LifecycleCardStatusPending)
		}
		if state, ok := cards[def.ID]; ok {
			if state.SelectedSkillID == nil && selectedSkillID != nil {
				state.SelectedSkillID = selectedSkillID
				cards[def.ID] = state
			}
		}
		if existingByCode != nil {
			if err := l.syncRequirementNodeDefinition(existingByCode, phase.Id, roleID, def.ID, def.Title, "WORKFLOW_CARD", status, int64(def.SortOrder), true, sql.NullString{}, selectedSkillID, "{}", "{}", nodeExtraText); err != nil {
				return err
			}
			continue
		}
		if existingBySort := existingByOrder[int64(def.SortOrder)]; existingBySort != nil {
			if err := l.syncRequirementNodeDefinition(existingBySort, phase.Id, roleID, def.ID, def.Title, "WORKFLOW_CARD", status, int64(def.SortOrder), true, sql.NullString{}, selectedSkillID, "{}", "{}", nodeExtraText); err != nil {
				return err
			}
			continue
		}
		data := &model.RequirementNodes{
			Id:                 uuid.New().String(),
			RequirementId:      requirementID,
			RequirementPhaseId: phase.Id,
			RoleId:             roleID,
			NodeCode:           def.ID,
			Title:              def.Title,
			NodeType:           "WORKFLOW_CARD",
			Status:             status,
			SortOrder:          int64(def.SortOrder),
			CanSkip:            true,
			InputContext:       "{}",
			OutputSummary:      "{}",
			CreatedAt:          time.Now(),
			UpdatedAt:          time.Now(),
			Extra:              nodeExtraText,
		}
		ensureRequirementNodeLifecycleTimes(data, data.Status, data.UpdatedAt)
		if len(defaultSkills) > 0 && defaultSkills[0] != nil {
			data.SkillId = sql.NullString{String: defaultSkills[0].Id, Valid: true}
		}
		if _, err := l.svcCtx.RequirementNodesModel.Insert(l.ctx, data); err != nil {
			return err
		}
	}
	return nil
}

func (l *LifecycleAPILogic) syncRequirementNodeDefinition(
	node *model.RequirementNodes,
	requirementPhaseID, roleID, nodeCode, title, nodeType, status string,
	sortOrder int64,
	canSkip bool,
	description sql.NullString,
	selectedSkillID *string,
	inputContext, outputSummary, extra string,
) error {
	if node == nil {
		return nil
	}
	changed := false
	if node.RequirementPhaseId != requirementPhaseID {
		node.RequirementPhaseId = requirementPhaseID
		changed = true
	}
	if node.RoleId != roleID {
		node.RoleId = roleID
		changed = true
	}
	if node.NodeCode != nodeCode {
		node.NodeCode = nodeCode
		changed = true
	}
	if node.Title != title {
		node.Title = title
		changed = true
	}
	if node.Description != description {
		node.Description = description
		changed = true
	}
	if node.NodeType != nodeType {
		node.NodeType = nodeType
		changed = true
	}
	if strings.TrimSpace(status) != "" && node.Status != status {
		node.Status = status
		changed = true
	}
	if node.SortOrder != sortOrder {
		node.SortOrder = sortOrder
		changed = true
	}
	if node.CanSkip != canSkip {
		node.CanSkip = canSkip
		changed = true
	}
	if node.InputContext != inputContext {
		node.InputContext = inputContext
		changed = true
	}
	if node.OutputSummary != outputSummary {
		node.OutputSummary = outputSummary
		changed = true
	}
	if node.Extra != extra {
		node.Extra = extra
		changed = true
	}
	if selectedSkillID != nil {
		nextSkill := sql.NullString{String: *selectedSkillID, Valid: true}
		if node.SkillId != nextSkill {
			node.SkillId = nextSkill
			changed = true
		}
	}
	if !changed {
		return nil
	}
	node.UpdatedAt = time.Now()
	ensureRequirementNodeLifecycleTimes(node, node.Status, node.UpdatedAt)
	return l.svcCtx.RequirementNodesModel.UpdateDefinitionFields(l.ctx, node)
}

func (l *LifecycleAPILogic) syncRequirementPhaseDefinition(phase *model.RequirementPhases, phaseCode, phaseName string, phaseOrder int64, ownerRoleID sql.NullString) error {
	if phase == nil {
		return nil
	}
	changed := false
	if phase.PhaseCode != phaseCode {
		phase.PhaseCode = phaseCode
		changed = true
	}
	if phase.PhaseName != phaseName {
		phase.PhaseName = phaseName
		changed = true
	}
	if phase.PhaseOrder != phaseOrder {
		phase.PhaseOrder = phaseOrder
		changed = true
	}
	if phase.OwnerRoleId != ownerRoleID {
		phase.OwnerRoleId = ownerRoleID
		changed = true
	}
	if !changed {
		return nil
	}
	phase.UpdatedAt = time.Now()
	return l.svcCtx.RequirementPhasesModel.Update(l.ctx, phase)
}

func (l *LifecycleAPILogic) findRequirementNode(requirementID, cardID string) (*model.RequirementNodes, error) {
	if l.svcCtx.RequirementPhasesModel == nil || l.svcCtx.RequirementNodesModel == nil {
		return nil, nil
	}
	phases, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}
	for _, phase := range phases {
		nodes, err := l.svcCtx.RequirementNodesModel.FindByPhase(l.ctx, phase.Id)
		if err != nil {
			return nil, err
		}
		for _, node := range nodes {
			if node.NodeCode == cardID {
				return node, nil
			}
		}
	}
	return nil, nil
}

func (l *LifecycleAPILogic) resolveSkillRef(skillRef string) (*model.Skills, error) {
	skillRef = strings.TrimSpace(skillRef)
	if l.svcCtx.SkillsModel == nil || skillRef == "" {
		return nil, nil
	}
	var (
		row *model.Skills
		err error
	)
	if _, parseErr := uuid.Parse(skillRef); parseErr == nil {
		row, err = l.svcCtx.SkillsModel.FindOne(l.ctx, skillRef)
		if err == nil {
			return row, nil
		}
		if err != model.ErrNotFound {
			return nil, err
		}
	}

	row, err = l.svcCtx.SkillsModel.FindOneBySkillKey(l.ctx, skillRef)
	if err == model.ErrNotFound {
		return nil, nil
	}
	return row, err
}

func (l *LifecycleAPILogic) loadRequirementRow(requirementID string) (*model.Requirements, lifecycleRequirementExtra, error) {
	return l.loadRequirementRowWithLock(requirementID, false)
}

func (l *LifecycleAPILogic) loadRequirementRowWithLock(requirementID string, lock bool) (*model.Requirements, lifecycleRequirementExtra, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, lifecycleRequirementExtra{}, fmt.Errorf("database not configured")
	}
	var row *model.Requirements
	var err error
	if lock {
		row, err = findRequirementForUpdate(l.ctx, l.svcCtx, requirementID)
	} else {
		row, err = l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	}
	if err != nil {
		if err == model.ErrNotFound {
			return nil, lifecycleRequirementExtra{}, ErrRequirementNotFound
		}
		return nil, lifecycleRequirementExtra{}, err
	}
	if row == nil || row.DeletedAt.Valid {
		return nil, lifecycleRequirementExtra{}, ErrRequirementNotFound
	}
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return nil, lifecycleRequirementExtra{}, err
	}
	extra = normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row))
	return row, extra, nil
}

func (l *LifecycleAPILogic) saveRequirementExtra(row *model.Requirements, extra lifecycleRequirementExtra) error {
	root, err := parseExtraBucket(row.Extra, &lifecycleRequirementExtra{})
	if err != nil {
		return err
	}
	text, err := writeExtraBucket(root, normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row)))
	if err != nil {
		return err
	}
	row.Extra = text
	return nil
}
func (l *LifecycleAPILogic) GetRecentRequirementLeadBusiness(spaceID string) (*types.RecentRequirementLeadBusinessResponse, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	creatorID := strings.TrimSpace(l.resolveActorUserID(""))
	if creatorID == "" {
		return &types.RecentRequirementLeadBusinessResponse{}, nil
	}
	selection, err := l.svcCtx.RequirementsModel.FindRecentRequirementSelectionByCreatorAndSpace(l.ctx, creatorID, spaceID)
	if err != nil {
		return nil, err
	}
	return &types.RecentRequirementLeadBusinessResponse{
		LeadBusinessID: strings.TrimSpace(selection.LeadBusinessID),
		ProjectID:      strings.TrimSpace(selection.ProjectID),
		ProjectName:    strings.TrimSpace(selection.ProjectName),
	}, nil
}

func (l *LifecycleAPILogic) GetRequirementSummary(spaceID string) (*types.LifecycleRequirementsSummary, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	requirementFilter := model.RequirementsFilter{
		SpaceID: strings.TrimSpace(spaceID),
	}

	scope, hasScope := ctxkey.GetListScope(l.ctx)
	if hasScope {
		requirementFilter.BusinessIDs = scope.BusinessIDs
		// 注入当前登录用户相关可见条件（我创建 / 我参与 / 我关注），与业务线范围取并集。
		// 否则用户不在某业务线权限内、但已创建或作为参与人/关注人关联该需求时会被漏掉。
		if uid := strings.TrimSpace(l.resolveActorUserID("")); uid != "" {
			requirementFilter.CurrentUserID = uid
		} else if len(scope.BusinessIDs) == 0 {
			return &types.LifecycleRequirementsSummary{}, nil
		}
	}

	totalRows, err := l.svcCtx.RequirementsModel.Count(l.ctx, requirementFilter)
	if err != nil {
		return nil, err
	}
	if totalRows == 0 {
		return &types.LifecycleRequirementsSummary{}, nil
	}

	rows, err := l.svcCtx.RequirementsModel.FindList(l.ctx, requirementFilter, 0, int(totalRows))
	if err != nil {
		return nil, err
	}

	summary := &types.LifecycleRequirementsSummary{Total: len(rows)}
	for _, row := range rows {
		switch requirementStatusToLifecycle(strings.TrimSpace(row.Status)) {
		case types.LifecycleRequirementStatusCompleted:
			summary.Completed++
		case types.LifecycleRequirementStatusTerminated:
			summary.Terminated++
		default:
			summary.InProgress++
		}
	}
	return summary, nil
}

func (l *LifecycleAPILogic) ListRequirements(query *types.LifecycleRequirementsQuery) (*types.LifecycleRequirementsPageResponse, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	page := query.Page
	if page <= 0 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 10
	}
	if pageSize > 100 {
		pageSize = 100
	}
	// 从 context 读取权限范围
	scope, hasScope := ctxkey.GetListScope(l.ctx)

	requirementFilter := model.RequirementsFilter{}
	if strings.TrimSpace(query.AvailableForProject) != "" {
		requirementFilter.AvailableForProject = strings.TrimSpace(query.AvailableForProject)
	}
	if query.ProjectID != "" {
		requirementFilter.ProjectID = query.ProjectID
	}
	if strings.TrimSpace(query.SpaceID) != "" {
		requirementFilter.SpaceID = strings.TrimSpace(query.SpaceID)
	}
	if strings.TrimSpace(query.Title) != "" {
		requirementFilter.ResolveQuery = strings.TrimSpace(query.Title)
	}

	// 关联需求选择器场景：未注入权限范围时跳过过滤。已注入范围时 scope=all 不再放行全平台。
	isGlobalSearch := strings.TrimSpace(query.Scope) == "all"

	// 若范围存在，优先用范围过滤
	if hasScope {
		requirementFilter.BusinessIDs = scope.BusinessIDs
		// 注入当前登录用户相关可见条件（我创建 / 我参与 / 我关注），与业务线范围取并集。
		// 否则用户不在某业务线权限内、但已创建或作为参与人/关注人关联该需求时会被漏掉。
		// 「关注」落在 requirement_participants（含 WATCHER），口径对齐 query/search 与 summary。
		if uid := strings.TrimSpace(l.resolveActorUserID("")); uid != "" {
			requirementFilter.CurrentUserID = uid
		} else if len(scope.BusinessIDs) == 0 {
			return &types.LifecycleRequirementsPageResponse{
				List:     []types.LifecycleRequirement{},
				Page:     page,
				PageSize: pageSize,
				Total:    0,
				HasMore:  false,
				Summary:  types.LifecycleRequirementsSummary{},
			}, nil
		}
	} else if query.BusinessID != "" && !isGlobalSearch {
		// 降级：用单值（兼容旧逻辑）
		requirementFilter.BusinessID = query.BusinessID
	}
	totalRows, err := l.svcCtx.RequirementsModel.Count(l.ctx, requirementFilter)
	if err != nil {
		return nil, err
	}
	if totalRows == 0 {
		return &types.LifecycleRequirementsPageResponse{
			List:     []types.LifecycleRequirement{},
			Page:     page,
			PageSize: pageSize,
			Total:    0,
			HasMore:  false,
			Summary:  types.LifecycleRequirementsSummary{},
		}, nil
	}
	// 限制 FindList 最大加载条数，避免全量加载导致关联数据爆炸
	const maxFindList = 50
	findLimit := int(totalRows)
	if findLimit > maxFindList {
		findLimit = maxFindList
	}
	rows, err := l.svcCtx.RequirementsModel.FindList(l.ctx, requirementFilter, 0, findLimit)
	if err != nil {
		return nil, err
	}

	// 连通分量权限扩展：从已获取的需求出发，通过关联表递归查找连通需求，纳入可见范围。
	// 关联选择器场景已查全量，无需扩展。
	if !isGlobalSearch {
		rows = l.expandRequirementsWithConnectedComponents(rows)
	}

	batch, err := l.loadRequirementBatchData(rows)
	if err != nil {
		return nil, err
	}
	mineUserID, err := l.resolveLifecycleMineUserID(query.UserID)
	if err != nil {
		return nil, err
	}
	scoped := make([]types.LifecycleRequirement, 0, len(rows))
	titleFilter := strings.ToLower(query.Title)
	projectNameFilter := strings.ToLower(query.ProjectName)
	projectDescriptionFilter := strings.ToLower(query.ProjectDescription)
	requirementTypeFilter := strings.TrimSpace(query.RequirementType)
	for _, row := range rows {
		if row == nil {
			continue
		}
		item, err := l.buildRequirementListItem(row, batch)
		if err != nil {
			return nil, err
		}
		if item == nil {
			continue
		}
		if query.Mine && !requirementMatchesMine(row, batch, mineUserID) {
			continue
		}
		if titleFilter != "" && !strings.Contains(strings.ToLower(item.Title), titleFilter) && !strings.Contains(strings.ToLower(item.RequirementNo), titleFilter) && !strings.Contains(strings.ToLower(item.ID), titleFilter) {
			continue
		}
		if projectNameFilter != "" {
			project := batch.projectsByID[item.ProjectID]
			if strings.TrimSpace(project.ProjectName) == "" || !strings.Contains(strings.ToLower(project.ProjectName), projectNameFilter) {
				continue
			}
		}
		if query.SpaceID != "" && !strings.EqualFold(strings.TrimSpace(item.SpaceID), strings.TrimSpace(query.SpaceID)) {
			continue
		}
		if projectDescriptionFilter != "" {
			project := batch.projectsByID[item.ProjectID]
			if strings.TrimSpace(project.ProjectDescription) == "" || !strings.Contains(strings.ToLower(project.ProjectDescription), projectDescriptionFilter) {
				continue
			}
		}
		if requirementTypeFilter != "" && !strings.EqualFold(strings.TrimSpace(nullableStringOrEmpty(row.TemplateNameSnapshot)), requirementTypeFilter) {
			continue
		}
		// 新增过滤：优先级多选 + 更新时间范围
		// Spec: .ray/docs/contracts/FEAT-r001-requirement-list-sorting.spec.md
		if len(query.Priorities) > 0 {
			match := false
			for _, p := range query.Priorities {
				if p == item.Priority {
					match = true
					break
				}
			}
			if !match {
				continue
			}
		}
		if query.UpdatedAtFrom != 0 && item.UpdatedAt < query.UpdatedAtFrom {
			continue
		}
		if query.UpdatedAtTo != 0 && item.UpdatedAt > query.UpdatedAtTo {
			continue
		}
		scoped = append(scoped, *item)
	}
	summary := types.LifecycleRequirementsSummary{Total: len(scoped)}
	for _, item := range scoped {
		switch item.Status {
		case types.LifecycleRequirementStatusCompleted:
			summary.Completed++
		case types.LifecycleRequirementStatusTerminated:
			summary.Terminated++
		default:
			summary.InProgress++
		}
	}
	filtered := scoped
	if query.Status != "" {
		filtered = make([]types.LifecycleRequirement, 0, len(scoped))
		now := time.Now()
		for _, item := range scoped {
			if lifecycleRequirementMatchesStatus(item, query.Status, now) {
				filtered = append(filtered, item)
			}
		}
	}
	// 排序：在分页截取前执行。非法 sortField 静默回退 updatedAt。
	sortField := normalizeSortField(query.SortField, []string{"priority", "status", "updatedAt"}, "updatedAt")
	desc := ListSortParams{Field: sortField, Order: query.SortOrder}.IsDesc()
	if len(filtered) > 1 {
		sort.SliceStable(filtered, func(i, j int) bool {
			var less bool
			switch sortField {
			case "priority":
				wi := weightOr(PriorityWeight, filtered[i].Priority, 99)
				wj := weightOr(PriorityWeight, filtered[j].Priority, 99)
				less = wi < wj
			case "status":
				if filtered[i].CurrentNodePhaseOrder != filtered[j].CurrentNodePhaseOrder {
					less = filtered[i].CurrentNodePhaseOrder < filtered[j].CurrentNodePhaseOrder
				} else {
					less = filtered[i].CurrentNodeSortOrder < filtered[j].CurrentNodeSortOrder
				}
			default: // updatedAt
				less = filtered[i].UpdatedAt < filtered[j].UpdatedAt
			}
			if desc {
				return !less
			}
			return less
		})
	}
	start := (page - 1) * pageSize
	if start >= len(filtered) {
		return &types.LifecycleRequirementsPageResponse{
			List:     []types.LifecycleRequirement{},
			Page:     page,
			PageSize: pageSize,
			Total:    len(filtered),
			HasMore:  false,
			Summary:  summary,
		}, nil
	}
	end := start + pageSize
	if end > len(filtered) {
		end = len(filtered)
	}
	return &types.LifecycleRequirementsPageResponse{
		List:     filtered[start:end],
		Page:     page,
		PageSize: pageSize,
		Total:    len(filtered),
		HasMore:  end < len(filtered),
		Summary:  summary,
	}, nil
}

func (l *LifecycleAPILogic) ListWorkbenchRequirements(query *types.WorkbenchRequirementsQuery) (*types.LifecycleRequirementsPageResponse, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	page := query.Page
	if page <= 0 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 5
	}
	if pageSize > 100 {
		pageSize = 100
	}
	phaseFilterSet := splitWorkbenchCSVFilter(query.CurrentPhaseCode)
	priorityFilterSet := splitWorkbenchCSVFilter(query.Priority)

	scope, hasScope := ctxkey.GetListScope(l.ctx)
	requirementFilter := model.RequirementsFilter{}
	if query.ProjectID != "" {
		requirementFilter.ProjectID = query.ProjectID
	}
	if strings.TrimSpace(query.SpaceID) != "" {
		requirementFilter.SpaceID = strings.TrimSpace(query.SpaceID)
	}
	if len(phaseFilterSet) == 1 {
		requirementFilter.CurrentPhaseCode = strings.TrimSpace(query.CurrentPhaseCode)
	}
	if len(priorityFilterSet) == 1 {
		requirementFilter.Priority = strings.TrimSpace(query.Priority)
	}
	if hasScope {
		if len(scope.BusinessIDs) == 0 {
			return &types.LifecycleRequirementsPageResponse{
				List: []types.LifecycleRequirement{}, Page: page, PageSize: pageSize,
				Total: 0, HasMore: false, Summary: types.LifecycleRequirementsSummary{},
			}, nil
		}
		requirementFilter.BusinessIDs = scope.BusinessIDs
	} else if query.BusinessID != "" {
		requirementFilter.BusinessID = query.BusinessID
	}

	totalRows, err := l.svcCtx.RequirementsModel.Count(l.ctx, requirementFilter)
	if err != nil {
		return nil, err
	}
	if totalRows == 0 {
		return &types.LifecycleRequirementsPageResponse{
			List: []types.LifecycleRequirement{}, Page: page, PageSize: pageSize,
			Total: 0, HasMore: false, Summary: types.LifecycleRequirementsSummary{},
		}, nil
	}
	rows, err := l.svcCtx.RequirementsModel.FindList(l.ctx, requirementFilter, 0, int(totalRows))
	if err != nil {
		return nil, err
	}
	batch, err := l.loadRequirementBatchData(rows)
	if err != nil {
		return nil, err
	}
	mineUserID, err := l.resolveLifecycleMineUserID(query.UserID)
	if err != nil {
		return nil, err
	}

	titleFilter := strings.ToLower(query.Title)
	scoped := make([]types.LifecycleRequirement, 0, len(rows))
	now := time.Now()
	for _, row := range rows {
		if row == nil {
			continue
		}
		item, err := l.buildRequirementListItem(row, batch)
		if err != nil {
			return nil, err
		}
		if item == nil {
			continue
		}
		if query.Mine && !requirementMatchesMine(row, batch, mineUserID) {
			continue
		}
		if titleFilter != "" && !strings.Contains(strings.ToLower(item.Title), titleFilter) && !strings.Contains(strings.ToLower(item.RequirementNo), titleFilter) && !strings.Contains(strings.ToLower(item.ID), titleFilter) {
			continue
		}
		if !lifecycleRequirementMatchesStatus(*item, query.Status, now) {
			continue
		}
		if query.SpaceID != "" && !strings.EqualFold(strings.TrimSpace(item.SpaceID), strings.TrimSpace(query.SpaceID)) {
			continue
		}
		if len(phaseFilterSet) > 0 && !workbenchFilterContains(phaseFilterSet, currentPhaseCode(item.Cards)) {
			continue
		}
		if len(priorityFilterSet) > 0 && !workbenchFilterContains(priorityFilterSet, item.Priority) {
			continue
		}
		scoped = append(scoped, *item)
	}

	// 按优先级排序（P0 数字最小 → 数字升序即高优先级在前）
	priorityRank := map[string]int{"P0": 0, "P1": 1, "P2": 2, "P3": 3}
	switch strings.ToLower(strings.TrimSpace(query.PriorityOrder)) {
	case "asc":
		for i := 1; i < len(scoped); i++ {
			for j := i; j > 0 && priorityRank[scoped[j].Priority] < priorityRank[scoped[j-1].Priority]; j-- {
				scoped[j], scoped[j-1] = scoped[j-1], scoped[j]
			}
		}
	case "desc":
		for i := 1; i < len(scoped); i++ {
			for j := i; j > 0 && priorityRank[scoped[j].Priority] > priorityRank[scoped[j-1].Priority]; j-- {
				scoped[j], scoped[j-1] = scoped[j-1], scoped[j]
			}
		}
	}

	summary := types.LifecycleRequirementsSummary{Total: len(scoped)}
	for _, item := range scoped {
		switch item.Status {
		case types.LifecycleRequirementStatusCompleted:
			summary.Completed++
		case types.LifecycleRequirementStatusTerminated:
			summary.Terminated++
		default:
			summary.InProgress++
		}
	}

	start := (page - 1) * pageSize
	if start >= len(scoped) {
		return &types.LifecycleRequirementsPageResponse{
			List: []types.LifecycleRequirement{}, Page: page, PageSize: pageSize,
			Total: len(scoped), HasMore: false, Summary: summary,
		}, nil
	}
	end := start + pageSize
	if end > len(scoped) {
		end = len(scoped)
	}
	return &types.LifecycleRequirementsPageResponse{
		List:     scoped[start:end],
		Page:     page,
		PageSize: pageSize,
		Total:    len(scoped),
		HasMore:  end < len(scoped),
		Summary:  summary,
	}, nil
}

func splitWorkbenchCSVFilter(raw string) map[string]struct{} {
	result := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		value := strings.TrimSpace(part)
		if value == "" {
			continue
		}
		result[value] = struct{}{}
	}
	return result
}

func workbenchFilterContains(filter map[string]struct{}, value string) bool {
	_, ok := filter[strings.TrimSpace(value)]
	return ok
}

func (l *LifecycleAPILogic) ListProjects(status string) (*types.LifecycleProjectsResponse, error) {
	if l.svcCtx.ProjectsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	status = strings.TrimSpace(strings.ToUpper(status))
	filter := model.ProjectsFilter{}
	if status != "" {
		filter.Status = status
	}
	total, err := l.svcCtx.ProjectsModel.Count(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	if total == 0 {
		return &types.LifecycleProjectsResponse{List: []types.LifecycleProject{}}, nil
	}
	rows, err := l.svcCtx.ProjectsModel.FindList(l.ctx, filter, 0, int(total))
	if err != nil {
		return nil, err
	}
	resp := make([]types.LifecycleProject, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		resp = append(resp, types.LifecycleProject{
			ID:                  row.Id,
			ProjectKey:          row.ProjectKey,
			Name:                row.Name,
			Description:         nullableStringOrEmpty(row.Description),
			Status:              row.Status,
			ApprovalDate:        nullableTimeToUnixTimestamp(row.StartDate.Time, row.StartDate.Valid),
			PlannedDeliveryDate: nullableTimeToUnixTimestamp(row.EndDate.Time, row.EndDate.Valid),
			CreatedAt:           toUnixTimestamp(row.CreatedAt),
			UpdatedAt:           toUnixTimestamp(row.UpdatedAt),
		})
	}
	return &types.LifecycleProjectsResponse{List: resp}, nil
}

func (l *LifecycleAPILogic) resolveLifecycleMineUserID(raw string) (string, error) {
	// 优先使用 auth middleware 注入的登录用户 ID（不依赖前端 header 的竞态）
	if v, ok := l.ctx.Value(ctxkey.UserIDKey).(string); ok {
		if s := strings.TrimSpace(v); s != "" {
			return s, nil
		}
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if l.svcCtx.UsersModel == nil {
		return raw, nil
	}
	if _, err := uuid.Parse(raw); err == nil {
		user, err := l.svcCtx.UsersModel.FindOne(l.ctx, raw)
		if err == nil {
			return user.Id, nil
		}
		if err != model.ErrNotFound {
			return "", err
		}
	}
	if user, err := l.svcCtx.UsersModel.FindOneByUserKey(l.ctx, raw); err == nil {
		return user.Id, nil
	} else if err != model.ErrNotFound {
		return "", err
	}
	if user, err := l.svcCtx.UsersModel.FindOneByUsername(l.ctx, raw); err == nil {
		return user.Id, nil
	} else if err != model.ErrNotFound {
		return "", err
	}
	return "", nil
}

// ResolveLifecycleUserID resolves a user ref from auth/query into the users.id value
// used by lifecycle tables. Keep this aligned with the "my requirements" identity path.
func (l *LifecycleAPILogic) ResolveLifecycleUserID(raw string) (string, error) {
	return l.resolveLifecycleMineUserID(raw)
}

func requirementMatchesMine(row *model.Requirements, batch *lifecycleRequirementBatchData, userID string) bool {
	userID = strings.TrimSpace(userID)
	if row == nil || userID == "" {
		return false
	}
	if row.CreatedBy.Valid && row.CreatedBy.String == userID {
		return true
	}
	if row.PmUserId.Valid && row.PmUserId.String == userID {
		return true
	}
	if row.ProposerUserId.Valid && row.ProposerUserId.String == userID {
		return true
	}
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(row.Extra, &extra); err == nil {
		extra = normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row))
		if strings.TrimSpace(extra.CreatorID) == userID {
			return true
		}
		for _, roleGroup := range extra.Members {
			for _, memberUserID := range roleGroup.Users {
				if strings.TrimSpace(memberUserID) == userID {
					return true
				}
			}
		}
	}
	for _, participant := range batch.participantsByRequirement[row.Id] {
		if participant != nil && participant.UserId == userID {
			return true
		}
	}
	return false
}

func (l *LifecycleAPILogic) ListUsers(q *types.LifecycleUsersQuery) (*types.LifecycleUsersResponse, error) {
	if l.svcCtx.UsersModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if q == nil {
		q = &types.LifecycleUsersQuery{}
	}

	params := model.DirectoryUsersParams{
		Status:          strings.TrimSpace(strings.ToUpper(q.Status)),
		RoleID:          strings.TrimSpace(q.RoleID),
		RoleKey:         strings.TrimSpace(q.RoleKey),
		Keyword:         strings.TrimSpace(q.Keyword),
		KeywordExact:    q.KeywordExact,
		KeywordContains: q.KeywordContains,
	}
	if params.RoleID != "" {
		params.RoleKey = ""
	}

	total, err := l.svcCtx.UsersModel.CountDirectoryUsers(l.ctx, params)
	if err != nil {
		return nil, err
	}

	// 部门降级分支：keyword 非空且目录搜索 total==0 时，按部门名模糊匹配映射表 → Lark 拉人 → 回表。
	if total == 0 && strings.TrimSpace(q.Keyword) != "" && !q.KeywordExact {
		return l.listUsersByDepartmentFallback(q)
	}

	if total == 0 {
		out := &types.LifecycleUsersResponse{List: []types.LifecycleUser{}, Total: 0}
		if q.Paginate {
			page := q.Page
			if page <= 0 {
				page = 1
			}
			ps := q.PageSize
			if ps <= 0 {
				ps = 20
			}
			out.Page, out.PageSize = page, ps
		}
		return out, nil
	}

	findParams := params
	findParams.Offset = 0
	findParams.Limit = 0
	page := q.Page
	pageSize := q.PageSize
	if q.Paginate {
		if page <= 0 {
			page = 1
		}
		if pageSize <= 0 {
			pageSize = 20
		}
		findParams.Offset = (page - 1) * pageSize
		findParams.Limit = pageSize
	}

	rows, err := l.svcCtx.UsersModel.FindDirectoryUsers(l.ctx, findParams)
	if err != nil {
		return nil, err
	}

	resp := make([]types.LifecycleUser, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		var roles []types.LifecycleUserRole
		if strings.TrimSpace(row.RolesJSON) != "" && row.RolesJSON != "null" {
			if err := json.Unmarshal([]byte(row.RolesJSON), &roles); err != nil {
				logx.WithContext(l.ctx).Errorf("[lifecycle_api] ListUsers roles json unmarshal failed, userId=%s err=%v", row.Id, err)
				return nil, fmt.Errorf("list users: invalid roles payload")
			}
		}
		resp = append(resp, types.LifecycleUser{
			ID:         row.Id,
			UserKey:    row.UserKey,
			Username:   row.Username,
			AvatarURL:  nullableStringOrEmpty(row.AvatarURL),
			Department: nullableStringOrEmpty(row.Department),
			Status:     row.Status,
			Roles:      roles,
			CreatedAt:  toUnixTimestamp(row.CreatedAt),
			UpdatedAt:  toUnixTimestamp(row.UpdatedAt),
		})
	}

	out := &types.LifecycleUsersResponse{List: resp, Total: total}
	if q.Paginate {
		if page <= 0 {
			page = 1
		}
		if pageSize <= 0 {
			pageSize = 20
		}
		out.Page, out.PageSize = page, pageSize
	}
	return out, nil
}

// ListScheduledUsers 查询在 [startDate, endDate] 内有排期的用户。
func (l *LifecycleAPILogic) ListScheduledUsers(q *types.ScheduledUsersQuery) (*types.LifecycleUsersResponse, error) {
	if q == nil {
		q = &types.ScheduledUsersQuery{}
	}
	if l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("work_items").
		Select("DISTINCT assignee_user_id").
		Where("deleted_at IS NULL AND assignee_user_id IS NOT NULL AND assignee_user_id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' AND planned_start_at IS NOT NULL AND planned_end_at IS NOT NULL")

	if startDate := strings.TrimSpace(q.StartDate); startDate != "" {
		query = query.Where("planned_end_at >= ?", startDate)
	}
	if endDate := strings.TrimSpace(q.EndDate); endDate != "" {
		query = query.Where("planned_start_at <= ?", endDate)
	}

	var userIDs []string
	if err := query.Pluck("assignee_user_id", &userIDs).Error; err != nil {
		return nil, err
	}
	if len(userIDs) == 0 {
		return &types.LifecycleUsersResponse{List: []types.LifecycleUser{}, Total: 0}, nil
	}

	// 查询用户信息
	type userRow struct {
		ID         string `gorm:"column:id"`
		UserKey    string `gorm:"column:user_key"`
		Username   string `gorm:"column:username"`
		AvatarURL  string `gorm:"column:avatar_url"`
		Department string `gorm:"column:department"`
	}
	var rows []userRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("users").
		Where("id IN ? AND deleted_at IS NULL", userIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}

	list := make([]types.LifecycleUser, 0, len(rows))
	for _, r := range rows {
		list = append(list, types.LifecycleUser{
			ID:         r.ID,
			UserKey:    r.UserKey,
			Username:   r.Username,
			AvatarURL:  r.AvatarURL,
			Department: r.Department,
		})
	}

	return &types.LifecycleUsersResponse{List: list, Total: int64(len(list))}, nil
}

// listUsersByDepartmentFallback 部门降级：模糊匹配映射表 → 遍历命中部门通过 Lark Open API 拉成员 →
// user_key 精确回表 → 应用 status/role 过滤 → 分页返回。
func (l *LifecycleAPILogic) listUsersByDepartmentFallback(q *types.LifecycleUsersQuery) (*types.LifecycleUsersResponse, error) {
	emptyResp := func() *types.LifecycleUsersResponse {
		out := &types.LifecycleUsersResponse{List: []types.LifecycleUser{}, Total: 0}
		if q.Paginate {
			page := q.Page
			if page <= 0 {
				page = 1
			}
			ps := q.PageSize
			if ps <= 0 {
				ps = 20
			}
			out.Page, out.PageSize = page, ps
		}
		return out
	}

	// 1. 映射表模糊匹配
	if l.svcCtx.LarkDepartmentAliasesModel == nil {
		return emptyResp(), nil
	}
	aliases, err := l.svcCtx.LarkDepartmentAliasesModel.FindActiveByKeyword(l.ctx, q.Keyword)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[lifecycle_api] department fallback alias query err=%v", err)
		return emptyResp(), nil
	}
	if len(aliases) == 0 {
		return emptyResp(), nil
	}

	// 2. Lark Open API 并发拉取部门成员（多部门并行 + 去重）
	if l.svcCtx.LarkOpenAPIClient == nil || !l.svcCtx.LarkOpenAPIClient.Ready() {
		logx.WithContext(l.ctx).Infof("[lifecycle_api] department fallback: lark open api not ready, returning empty")
		return emptyResp(), nil
	}
	var mu sync.Mutex
	userKeySet := make(map[string]struct{})
	var wg sync.WaitGroup
	wg.Add(len(aliases))
	for _, alias := range aliases {
		go func(deptID string) {
			defer wg.Done()
			members, err := l.svcCtx.LarkOpenAPIClient.FindUsersByDepartment(l.ctx, deptID)
			if err != nil {
				logx.WithContext(l.ctx).Errorf("[lifecycle_api] department fallback lark err dept=%s err=%v", deptID, err)
				return
			}
			mu.Lock()
			for _, m := range members {
				key := strings.ToLower(strings.TrimSpace(m.Name))
				if key != "" {
					userKeySet[key] = struct{}{}
				}
			}
			mu.Unlock()
		}(alias.LarkDepartmentId)
	}
	wg.Wait()
	if len(userKeySet) == 0 {
		return emptyResp(), nil
	}

	// 3. 批量按 user_key 回表
	userKeys := make([]string, 0, len(userKeySet))
	for k := range userKeySet {
		userKeys = append(userKeys, k)
	}
	users, err := l.svcCtx.UsersModel.FindByUserKeys(l.ctx, userKeys)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[lifecycle_api] department fallback FindByUserKeys err=%v", err)
		return emptyResp(), nil
	}
	if len(users) == 0 {
		return emptyResp(), nil
	}

	// 4. 应用 status / roleId / roleKey 过滤
	statusFilter := strings.TrimSpace(strings.ToUpper(q.Status))
	roleIDFilter := strings.TrimSpace(q.RoleID)
	roleKeyFilter := strings.TrimSpace(q.RoleKey)

	filtered := make([]types.LifecycleUser, 0, len(users))
	for _, u := range users {
		if u == nil || u.DeletedAt.Valid {
			continue
		}
		if statusFilter != "" && u.Status != statusFilter {
			continue
		}
		// role 过滤需查 user_roles
		if roleIDFilter != "" || roleKeyFilter != "" {
			if !l.userMatchesRole(u.Id, roleIDFilter, roleKeyFilter) {
				continue
			}
		}
		filtered = append(filtered, types.LifecycleUser{
			ID:         u.Id,
			UserKey:    u.UserKey,
			Username:   u.Username,
			AvatarURL:  nullableStringOrEmpty(u.AvatarURL),
			Department: nullableStringOrEmpty(u.Department),
			Status:     u.Status,
			CreatedAt:  toUnixTimestamp(u.CreatedAt),
			UpdatedAt:  toUnixTimestamp(u.UpdatedAt),
		})
	}

	// 5. 分页
	totalCount := int64(len(filtered))
	page := q.Page
	pageSize := q.PageSize
	if q.Paginate {
		if page <= 0 {
			page = 1
		}
		if pageSize <= 0 {
			pageSize = 20
		}
		start := (page - 1) * pageSize
		if start >= int(totalCount) {
			out := emptyResp()
			out.Total = totalCount
			return out, nil
		}
		end := start + pageSize
		if end > int(totalCount) {
			end = int(totalCount)
		}
		filtered = filtered[start:end]
	}

	out := &types.LifecycleUsersResponse{List: filtered, Total: totalCount}
	if q.Paginate {
		out.Page, out.PageSize = page, pageSize
	}
	return out, nil
}

// userMatchesRole 判断用户是否拥有指定的 roleId 或 roleKey（简化查询，直连 DB）。
func (l *LifecycleAPILogic) userMatchesRole(userID, roleID, roleKey string) bool {
	if l.svcCtx.UserRolesModel == nil {
		return true
	}
	activeRoles, err := l.svcCtx.UserRolesModel.FindActiveRoleListByUserID(l.ctx, userID)
	if err != nil {
		return false
	}
	for _, r := range activeRoles {
		if roleID != "" && r.RoleID == roleID {
			return true
		}
		if roleKey != "" && strings.EqualFold(r.RoleKey, roleKey) {
			return true
		}
	}
	return false
}

func (l *LifecycleAPILogic) GetRequirement(requirementID string) (*types.LifecycleRequirement, error) {
	return l.getRequirementWithOptions(requirementID, lifecycleRequirementDetailOptions{includeMembers: true})
}

func (l *LifecycleAPILogic) getRequirementWithOptions(requirementID string, options lifecycleRequirementDetailOptions) (*types.LifecycleRequirement, error) {
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	if err := l.ensureScopedRequirementReadable(requirementID); err != nil {
		return nil, err
	}
	if item, err := l.buildRequirementDetailFromDBWithOptions(row, options); err != nil {
		return nil, err
	} else {
		return item, nil
	}
}

// ensureScopedRequirementReadable 只在权限范围已注入时校验需求可见性。
// 系统管理员和未注入范围的内部调用保持原查询。
func (l *LifecycleAPILogic) ensureScopedRequirementReadable(requirementID string) error {
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	if _, ok := ctxkey.GetListScope(l.ctx); !ok {
		return nil
	}
	return l.EnsureRequirementReadable(requirementID)
}

// EnsureRequirementReadable enforces object-level visibility independently of route middleware.
func (l *LifecycleAPILogic) EnsureRequirementReadable(requirementID string) error {
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return err
	}
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if row.CreatedBy.Valid && row.CreatedBy.String == userID {
		return nil
	}
	isRelated, err := IsRequirementRelatedParty(l.ctx, l.svcCtx, requirementID, userID)
	if err != nil {
		return err
	}
	if isRelated {
		return nil
	}
	hasBusinessAccess, err := HasRequirementBusinessAccess(l.ctx, l.svcCtx, requirementID)
	if err != nil {
		return err
	}
	if !hasBusinessAccess {
		return ErrAgentRequirementPermissionDenied
	}
	return nil
}

// EnsureBugReadable enforces object-level visibility for a bug, independently of route middleware.
// A bug's visibility follows its parent requirement when it has one (delegates to
// EnsureRequirementReadable, reusing the same business/space-scope logic); standalone bugs
// (no requirement_id) fall back to discoverer/assignee/creator or business-line access.
func (l *LifecycleAPILogic) EnsureBugReadable(bugID string) error {
	if l.svcCtx.BugsModel == nil {
		return fmt.Errorf("database not configured")
	}
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, bugID)
	if err != nil {
		if err == model.ErrNotFound {
			return ErrBugNotFound
		}
		return err
	}
	if bug == nil || bug.DeletedAt.Valid {
		return ErrBugNotFound
	}
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if bug.CreatedBy.Valid && bug.CreatedBy.String == userID {
		return nil
	}
	if bug.DiscovererId.Valid && bug.DiscovererId.String == userID {
		return nil
	}
	if bug.AssigneeUserId.Valid && bug.AssigneeUserId.String == userID {
		return nil
	}
	// Multi-assignee Bugs use live linked work items as their executor set.
	// A completed work item still grants access to an unresolved/resolved Bug.
	if l.svcCtx.DefaultDB != nil {
		var count int64
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT COUNT(*) FROM bug_work_items bw
			JOIN work_items wi ON wi.id=bw.work_item_id AND wi.deleted_at IS NULL
			WHERE bw.bug_id::text=? AND wi.assignee_user_id::text=?`, bugID, userID).Scan(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
	}
	if bug.RequirementId.Valid && bug.RequirementId.String != "" {
		return l.EnsureRequirementReadable(bug.RequirementId.String)
	}
	scope, ok := ctxkey.GetListScope(l.ctx)
	if ok && bug.PrimaryBusinessId != "" {
		for _, bid := range scope.BusinessIDs {
			if bid == bug.PrimaryBusinessId {
				return nil
			}
		}
	}
	return ErrAgentBugPermissionDenied
}

// EnsureProjectReadable enforces object-level visibility for a project, independently of route middleware.
func (l *LifecycleAPILogic) EnsureProjectReadable(projectID string) error {
	if l.svcCtx.ProjectsModel == nil {
		return fmt.Errorf("database not configured")
	}
	project, err := l.svcCtx.ProjectsModel.FindOne(l.ctx, projectID)
	if err != nil {
		if err == model.ErrNotFound {
			return fmt.Errorf("project not found")
		}
		return err
	}
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if project.CreatedBy.Valid && project.CreatedBy.String == userID {
		return nil
	}
	isMember, err := IsProjectMember(l.ctx, l.svcCtx, projectID, userID)
	if err != nil {
		return err
	}
	if !isMember {
		return ErrAgentProjectPermissionDenied
	}
	return nil
}

// EnsureRequirementModifiable applies the same object-level rule used by requirement mutation.
func (l *LifecycleAPILogic) EnsureRequirementModifiable(requirementID string) error {
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return err
	}
	return l.ensureRequirementModifiableRow(requirementID, row)
}

func (l *LifecycleAPILogic) ensureRequirementModifiableRow(requirementID string, row *model.Requirements) error {
	if row != nil {
		if err := errIfRequirementNotMutable(row.Status); err != nil {
			return err
		}
	}
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if row != nil && row.CreatedBy.Valid && row.CreatedBy.String == userID {
		return nil
	}
	isRelated, err := IsRequirementRelatedParty(l.ctx, l.svcCtx, requirementID, userID)
	if err != nil {
		return err
	}
	if isRelated {
		return nil
	}
	hasBusinessAccess, err := HasRequirementBusinessAccess(l.ctx, l.svcCtx, requirementID)
	if err != nil || !hasBusinessAccess {
		return ErrPermRequirementModify
	}
	return nil
}

func (l *LifecycleAPILogic) CreateRequirement(req *types.LifecycleCreateRequirementRequest) (*types.LifecycleRequirement, error) {
	if req.CompetitorMonitorSource != nil {
		return l.createRequirementWithCompetitorMonitor(req)
	}
	if strings.TrimSpace(req.FeedbackID) != "" {
		return l.createRequirementWithFeedback(req)
	}
	var out *types.LifecycleRequirement
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.createRequirementInTx(req, false)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// suppressNotification=true 跳过单条飞书通知（webhook 广播频道 + DM 私信都在内，见
// sendRequirementStatusNotificationSimple → SendLifecyclePushAsync → Dispatch 同时投两个通道），
// 供批量创建场景使用——T22 批量建需求整批只发一条汇总通知，10 条各发一条会炸群（与 T17
// BugLogic.Create 的 suppressNotification 同一套口径）。注意这跟 publishRequirementWebhookEventAfterCommitAsync
// 那个通用出站 webhook（下游系统集成用）是两回事，批量场景不抑制它，逐条照常发。
func (l *LifecycleAPILogic) createRequirementInTx(req *types.LifecycleCreateRequirementRequest, suppressNotification bool) (*types.LifecycleRequirement, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	// 防伪造：强制使用当前登录用户信息，忽略前端传值
	if userID, err := GetUserIDFromCtx(l.ctx); err == nil && userID != "" {
		req.CreatorID = userID
		// 尝试从 users 表获取用户名
		if l.svcCtx.UsersModel != nil {
			if user, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID); err == nil {
				req.CreatorName = user.Username
			}
		}
	}

	template, err := l.resolvePublishedTemplate(strings.TrimSpace(req.TemplateID))
	if err != nil {
		return nil, err
	}
	legacyRegional := isLegacyRegionalTemplate(template)
	regionalForm := isRegionalTemplateKey(template.TemplateKey)
	var regionalInfo *types.RegionalRequirementFields
	if regionalForm {
		if len([]rune(strings.TrimSpace(req.Title))) > 100 {
			return nil, fmt.Errorf("需求标题不能超过 100 字")
		}
		if !regionalDescriptionPresent(req.Description) {
			return nil, fmt.Errorf("需求描述为必填")
		}
		info, _, err := patchRegionalFields(types.RegionalRequirementFields{}, req.RegionalInfo)
		if err != nil {
			return nil, regionalCreateFieldsError{err}
		}
		regionalInfo = &info
		if err := validateRegionalSites(req.InfoReviewSites, false); err != nil {
			return nil, regionalCreateFieldsError{err}
		}
	} else if req.RegionalInfo != nil || len(req.InfoReviewSites) != 0 {
		return nil, regionalCreateFieldsError{errors.New("only regional requirements can set these fields during creation")}
	}
	projectID := strings.TrimSpace(req.ProjectID)
	if regionalForm && projectID == "" {
		projectID, err = l.resolveRegionalPlaceholderProject(req)
		if err != nil {
			return nil, err
		}
	}
	if projectID == "" {
		return nil, fmt.Errorf("projectId is required")
	}
	_, parentBusinessID, parentBusinessName, err := l.resolveRequirementParentBusinessSnapshot(req.ParentBusinessID, req.ParentBusinessName)
	if err != nil {
		return nil, err
	}
	if err := l.validateRequirementProjectAssignment("", projectID); err != nil {
		return nil, err
	}
	project, err := l.resolveRequirementProjectContext(projectID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(project.ProjectID) == "" {
		return nil, fmt.Errorf("project not found")
	}
	if err := ensureCallerMayCreateInSpace(l.ctx, l.svcCtx, project.SpaceID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Title) == "" {
		return nil, fmt.Errorf("title is required")
	}
	// 描述留空时用标题兜底，而不是拒绝。
	//
	// 技能卡（requirement-batch-create/SKILL.md）一直写着「description 留空后端用标题兜底」，
	// 而这个兜底当时只做在旧的 codrive.requirement.batch_create 里
	// （agent_mcp_requirement_batch_logic.go 的 mergedAgentRequirementBatchRow）。
	// F25 把批量建需求改成 subagent 逐条调 codrive.requirement.save 之后，走的是单条路径，
	// 兜底没跟过来——模型照技能卡留空，落到这里被整条拒绝，只能补参数重来一轮。
	// 2026-09-02 预发实测：一次批量建 3 条需求被迫确认 4 次，这是其中一次。
	//
	// 与「前端列表不刷新」「回执编号点不动」「通知炸群」是同一个架构位移的受害者：
	// 能力长在旧批量工具里，改走 subagent 后没跟上。修在共同落库点，三条路径一次对齐。
	if strings.TrimSpace(req.Description) == "" {
		req.Description = strings.TrimSpace(req.Title)
	}
	req.Priority = strings.TrimSpace(req.Priority)
	if req.Priority == "" {
		req.Priority = requirementDefaultPriority
	}
	if !isValidPriority(req.Priority) {
		return nil, fmt.Errorf("priority must be one of P0, P1, P2, P3")
	}
	ownerUserID := strings.TrimSpace(req.OwnerUserID)
	if ownerUserID != "" && l.svcCtx.UsersModel != nil {
		if _, err := l.svcCtx.UsersModel.FindOne(l.ctx, ownerUserID); err != nil {
			if err == model.ErrNotFound {
				return nil, fmt.Errorf("owner_user_id user not found")
			}
			return nil, err
		}
	}
	// 主导业务线：F17 起**选填**（推翻 T131 的回归必填）。
	// createRequirementInTx 是三条建需求路径的共同落库点，这里必填 = 整个需求侧必填。
	// 留空后的归属保障：project_id 缺省补该空间「无归属」占位项目；
	// 补选业务线前不许推进流程，由 requirement_placeholder_guard 拦（F19）。
	resolvedLeadBusinessID := strings.TrimSpace(req.LeadBusinessID)

	// 协作业务线（feature/20260828_space_business）：**机制与入参原样保留**。
	// 这两个函数本身就对空主导业务线做了降级——validate 直接 return nil、normalize 不过滤——
	// 与"选填"天然兼容，所以只去掉必填那三行，协作业务线的行为一点没动。
	if err := validateRequirementCollaborationBusinessIDs(req.BusinessIDs, resolvedLeadBusinessID); err != nil {
		return nil, err
	}
	resolvedBusinessIDs := normalizeRequirementCollaborationBusinessIDs(req.BusinessIDs, resolvedLeadBusinessID)

	// 权限范围校验：业务线 ID 仅来自需求参数、关联表或显式父业务线快照，不从项目上下文继承。
	// 两道校验都只在有值时才做——校验一个空值会退化成必填（F17）。
	var leadBusinessSpaceID string
	if resolvedLeadBusinessID != "" {
		if err := l.ValidateBusinessSelectable(resolvedLeadBusinessID); err != nil {
			return nil, err
		}
		// 主导业务线权限校验：必须选择用户有权限的业务线
		// 跨空间创建需求不再验证业务线权限
		//if err := l.validateBusinessIDsAuthorized([]string{resolvedLeadBusinessID}); err != nil {
		//	return nil, err
		//}
		// 与 businesses-tree 同源：优先 BusinessRepo（space_business JOIN），再回退 SpaceIDQueryRepo。
		if l.svcCtx.BusinessRepo != nil {
			if biz, err := l.svcCtx.BusinessRepo.Get(l.ctx, resolvedLeadBusinessID); err == nil {
				leadBusinessSpaceID = strings.TrimSpace(biz.SpaceID)
			}
		}
		if leadBusinessSpaceID == "" && l.svcCtx.SpaceIDQueryRepo != nil {
			bizSpace, err := l.svcCtx.SpaceIDQueryRepo.GetSpaceIDByBusinessID(l.ctx, resolvedLeadBusinessID)
			if err != nil {
				return nil, err
			}
			leadBusinessSpaceID = strings.TrimSpace(bizSpace)
		}
	}
	// 归属空间以主导业务线为准；项目必须落在该空间，避免入口空间 / 错误 spaceId 把需求挂到别的空间。
	ownershipSpaceID := resolveRequirementCreateOwnershipSpaceID(leadBusinessSpaceID, req.SpaceID)
	if ownershipSpaceID != "" {
		if err := l.validateRequirementProjectScope(ownershipSpaceID, "", project); err != nil {
			if strings.TrimSpace(project.SpaceID) != "" && strings.TrimSpace(project.SpaceID) != ownershipSpaceID {
				return nil, fmt.Errorf("project does not belong to lead business space")
			}
			return nil, err
		}
	}
	if err := l.ensureNexusIntegrationForProject(project); err != nil {
		return nil, fmt.Errorf("initialize nexus integration: %w", err)
	}
	now := time.Now()
	enabledRoleKeys := extractRoleKeysFromMembers(req.Members)
	extra := normalizeLifecycleRequirementExtra(lifecycleRequirementExtra{
		DevelopmentFlow:    snapshotDevelopmentFlow(template),
		RegionalInfo:       regionalInfo,
		ProjectID:          projectID,
		ParentBusinessID:   parentBusinessID,
		ParentBusinessName: parentBusinessName,
		CreatorID:          req.CreatorID,
		CreatorName:        req.CreatorName,
		ActualProposer:     req.ActualProposer,
		ExpectedGoLive:     req.ExpectedGoLive,
		Members:            req.Members,
		EnabledRoleKeys:    enabledRoleKeys,
		Cards:              buildTemplateCards(template),
	}, legacyRegional)
	extraText, err := writeExtraBucket(nil, extra)
	if err != nil {
		return nil, err
	}
	row := &model.Requirements{
		Id:                      uuid.New().String(),
		ProjectId:               sql.NullString{String: projectID, Valid: true},
		TemplateId:              sql.NullString{String: template.ID, Valid: true},
		Title:                   req.Title,
		Description:             req.Description,
		Summary:                 sql.NullString{String: "", Valid: true},
		Priority:                req.Priority,
		Status:                  "ACTIVE",
		CurrentPhaseCode:        currentPhaseCodeForTemplate(extra.Cards, template),
		TemplateNameSnapshot:    sql.NullString{String: template.Name, Valid: true},
		TemplateVersionSnapshot: sql.NullInt64{Int64: int64(template.Version), Valid: true},
		CreatedAt:               now,
		UpdatedAt:               now,
		ProposedAt:              sql.NullTime{Time: now, Valid: true},
		CreatedBy:               nullableStringFromRaw(req.CreatorID),
		UpdatedBy:               nullableStringFromRaw(req.CreatorID),
		Extra:                   extraText,
		IsUrgent:                false,
		RequiresTranslation:     req.RequiresTranslation,
		RequirementType:         "PRODUCT",
		SourceType:              "PRODUCT",
	}
	if legacyRegional {
		row.RequirementType = regionalRequirementType
	}
	if regionalForm {
		row.InfoReviewSites = append([]string{}, req.InfoReviewSites...)
	}
	// 主导业务线（新字段）
	if resolvedLeadBusinessID != "" {
		row.LeadBusinessId = sql.NullString{String: resolvedLeadBusinessID, Valid: true}
	}
	if iterationID := strings.TrimSpace(req.IterationID); iterationID != "" {
		row.IterationId = sql.NullString{String: iterationID, Valid: true}
	}
	// 需求绑定迭代时，按需求主导业务线（lead_business_id）校验 iterationMode 与迭代类型一致
	if row.IterationId.Valid {
		if err := validateIterationAgainstBusiness(l.ctx, l.svcCtx, nullableStringOrEmpty(row.LeadBusinessId), row.IterationId.String); err != nil {
			return nil, err
		}
	}
	if req.ExpectedGoLive != nil && strings.TrimSpace(*req.ExpectedGoLive) != "" {
		expectedReleaseAt, err := parseExpectedGoLive(*req.ExpectedGoLive)
		if err != nil {
			return nil, err
		}
		row.ExpectedReleaseAt = sql.NullTime{Time: expectedReleaseAt, Valid: true}
	}
	if _, err := l.svcCtx.RequirementsModel.Insert(l.ctx, row); err != nil {
		return nil, err
	}
	// 写关联表：多业务线。创建不写 business_id，新表只镜像这次真正落下去的主导和协作。
	writtenCollaborations := []string{}
	if l.svcCtx.BusinessLinkRepo != nil {
		if err := l.svcCtx.BusinessLinkRepo.ReplaceRequirementBusinesses(l.ctx, row.Id, resolvedBusinessIDs); err != nil {
			return nil, fmt.Errorf("write requirement_business link: %w", err)
		}
		writtenCollaborations = resolvedBusinessIDs
	}
	if err := l.replaceRequirementBusinessLines(row.Id, nullableStringOrEmpty(row.BusinessId), nullableStringOrEmpty(row.LeadBusinessId), writtenCollaborations); err != nil {
		return nil, err
	}
	pmUserID, err := l.syncRequirementParticipants(row.Id, extra.Members, req.CreatorID)
	if err != nil {
		return nil, err
	}
	if ownerUserID != "" {
		row.PmUserId = sql.NullString{String: ownerUserID, Valid: true}
		if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
			return nil, err
		}
	} else if pmUserID != "" {
		row.PmUserId = sql.NullString{String: pmUserID, Valid: true}
		if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
			return nil, err
		}
	}
	defaultAssignees, err := l.loadRequirementDefaultAssigneesByRoleCategory(row.Id)
	if err != nil {
		return nil, err
	}
	if err := l.ensureRequirementWorkflowStructureFromTemplate(row.Id, template, extra.Cards, defaultAssignees, true); err != nil {
		return nil, err
	}
	// T38：未启用角色的节点建成即置 skipped，并按结果重算阶段指针。
	// 此前只有"改成员"路径会触发 role→节点 status 联动，创建（含批量导入）从来没跑过，
	// 导致只启用部分角色的需求带着一堆永远不会有人处理的 pending 节点持有流转指针——
	// 界面按可见节点高亮"需求验收"、current_phase_code 却停在 DESIGN，Abee 据此把
	// 用户根本看不见的节点当卡点汇报（REQ-1866 实测）。这里把联动提前到创建时执行一次，
	// 复用与改成员完全相同的规则，两条入口共享一份语义。
	if !legacyRegional {
		l.alignNodesWithEnabledRolesOnCreate(row, enabledRoleKeys)
	}
	// 刷新当前可见节点
	refreshCurrentVisibleNode(l.ctx, l.svcCtx, row.Id)
	// 写入关联需求关系
	if len(req.RelatedRequirementIDs) > 0 {
		if l.svcCtx.RequirementRelationsModel == nil {
			return nil, fmt.Errorf("requirement relations store is not configured")
		}
		createdBy := nullableStringOrEmpty(row.CreatedBy)
		for _, targetID := range req.RelatedRequirementIDs {
			targetID = strings.TrimSpace(targetID)
			if targetID == "" || targetID == row.Id {
				continue
			}
			if err := l.svcCtx.RequirementRelationsModel.InsertRelation(l.ctx, row.Id, targetID, createdBy); err != nil {
				return nil, fmt.Errorf("create requirement relation: %w", err)
			}
		}
	}
	// 自动创建工作项：根据成员角色匹配节点，为每个人员创建对应 work_item
	if _, err := l.autoCreateWorkItems(row.Id, extra.Members, legacyRegional); err != nil {
		return nil, fmt.Errorf("autoCreateWorkItems failed: %w", err)
	}
	if err := l.ensureRequirementReviewWorkItemsInTx(row.Id, req.CreatorID, template); err != nil {
		return nil, err
	}
	if extra.DevelopmentFlow != nil && template.DevelopmentFlow.DefaultSkipped {
		fresh, state, err := l.loadRequirementRowWithLock(row.Id, true)
		if err != nil {
			return nil, err
		}
		if err := l.applyDevelopmentFlow(fresh, state, true, true); err != nil {
			return nil, err
		}
	}
	if err := l.triggerInitialRequirementReviewInTx(row.Id, req.CreatorID); err != nil {
		return nil, err
	}
	// Review tasks are created after the initial workflow projection. Refresh it
	// once more so a pre-completed start_1 is immediately shown as the blocking
	// information-review step in the create response as well.
	refreshCurrentVisibleNode(l.ctx, l.svcCtx, row.Id)
	createdNodes, _ := l.loadRequirementNodesForWebhook(row.Id)
	out, err := l.buildRequirementFromID(row.Id)
	if err != nil {
		return nil, err
	}
	l.publishRequirementWebhookEventAfterCommitAsync(*out, "requirement.created")
	if err := enqueueRequirementCreatedActivityEvent(l.ctx, l.svcCtx, row); err != nil {
		return nil, err
	}
	if projectID := nullableStringOrEmpty(row.ProjectId); projectID != "" {
		if err := enqueueProjectRequirementAddedSummary(l.ctx, l.svcCtx, projectID, row.Id, row.Title); err != nil {
			return nil, err
		}
	}
	l.publishRequirementNodesWebhookEventsAfterCommitAsync(row, createdNodes, "node.created")
	// 发送新模板通知
	if !suppressNotification {
		snapshot := *out
		l.afterCommitOrRun(func(run *LifecycleAPILogic) {
			run.sendRequirementCreatedNotification(snapshot)
		})
	}
	return out, nil
}

func (l *LifecycleAPILogic) PatchRequirement(requirementID string, req *types.LifecyclePatchRequirementRequest) (*types.LifecycleRequirement, error) {
	var out *types.LifecycleRequirement
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.patchRequirementInTx(requirementID, req)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

var ErrObjectVersionConflict = errors.New("requirement version changed")

// PatchRequirementWithExpectedVersion locks the requirement, checks the confirmed version,
// and applies the existing lifecycle mutation in one shared transaction.
func (l *LifecycleAPILogic) PatchRequirementWithExpectedVersion(
	requirementID string,
	expectedVersion string,
	req *types.LifecyclePatchRequirementRequest,
) (*types.LifecycleRequirement, map[string]any, map[string]any, error) {
	var out *types.LifecycleRequirement
	var before map[string]any
	var after map[string]any
	err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		if tx == nil || tx.svcCtx == nil || tx.svcCtx.RequirementsModel == nil {
			return fmt.Errorf("database not configured")
		}
		row, err := findRequirementForUpdate(tx.ctx, tx.svcCtx, requirementID)
		if err != nil {
			return err
		}
		actualVersion := row.UpdatedAt.UTC().Format(time.RFC3339Nano)
		if actualVersion != strings.TrimSpace(expectedVersion) {
			return ErrObjectVersionConflict
		}
		before = requirementPatchSnapshotFromRow(row, req)
		out, err = tx.patchRequirementInTx(requirementID, req)
		if err != nil {
			return err
		}
		after = requirementPatchSnapshotFromLifecycle(out, req)
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return out, before, after, nil
}

func requirementPatchSnapshotFromRow(row *model.Requirements, req *types.LifecyclePatchRequirementRequest) map[string]any {
	snapshot := make(map[string]any)
	if row == nil || req == nil {
		return snapshot
	}
	if req.Title != nil {
		snapshot["title"] = row.Title
	}
	if req.Description != nil {
		snapshot["description"] = row.Description
	}
	if req.Summary != nil {
		if row.Summary.Valid {
			snapshot["summary"] = row.Summary.String
		} else {
			snapshot["summary"] = ""
		}
	}
	if req.Priority != nil {
		snapshot["priority"] = row.Priority
	}
	if req.OwnerUserID != nil {
		if row.PmUserId.Valid {
			snapshot["owner_user_id"] = row.PmUserId.String
		} else {
			snapshot["owner_user_id"] = ""
		}
	}
	if req.ExpectedGoLive.Set {
		if row.ExpectedReleaseAt.Valid {
			snapshot["expected_go_live"] = row.ExpectedReleaseAt.Time.UTC().Format("2006-01-02")
		} else {
			snapshot["expected_go_live"] = ""
		}
	}
	if req.Members != nil {
		var extra lifecycleRequirementExtra
		if _, err := parseExtraBucket(row.Extra, &extra); err == nil {
			snapshot["members"] = extra.Members
		}
	}
	return snapshot
}

func requirementPatchSnapshotFromLifecycle(row *types.LifecycleRequirement, req *types.LifecyclePatchRequirementRequest) map[string]any {
	snapshot := make(map[string]any)
	if row == nil || req == nil {
		return snapshot
	}
	if req.Title != nil {
		snapshot["title"] = row.Title
	}
	if req.Description != nil {
		snapshot["description"] = row.Description
	}
	if req.Summary != nil {
		snapshot["summary"] = strings.TrimSpace(row.Summary)
	}
	if req.Priority != nil {
		snapshot["priority"] = row.Priority
	}
	if req.OwnerUserID != nil {
		snapshot["owner_user_id"] = row.OwnerUserID
	}
	if req.ExpectedGoLive.Set {
		if row.ExpectedGoLive != nil {
			snapshot["expected_go_live"] = strings.TrimSpace(*row.ExpectedGoLive)
		} else {
			snapshot["expected_go_live"] = ""
		}
	}
	if req.Members != nil {
		snapshot["members"] = row.Members
	}
	return snapshot
}

func (l *LifecycleAPILogic) PatchRequirementsBulk(req *types.LifecyclePatchRequirementsBulkRequest) (*types.LifecyclePatchRequirementsBulkResponse, error) {
	if req == nil || len(req.Items) == 0 {
		return nil, fmt.Errorf("items is required")
	}

	items := make([]types.LifecycleRequirement, 0, len(req.Items))
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		for i, item := range req.Items {
			requirementID := strings.TrimSpace(item.RequirementID)
			if requirementID == "" {
				return fmt.Errorf("items[%d].requirementId is required", i)
			}
			if item.Patch == nil {
				return fmt.Errorf("items[%d].patch is required", i)
			}

			patchReq := &types.LifecyclePatchRequirementRequest{}
			hasUpdatableField := false
			if item.Patch.ProjectID != nil {
				projectID := strings.TrimSpace(*item.Patch.ProjectID)
				patchReq.ProjectID = &projectID
				hasUpdatableField = true
			}

			if !hasUpdatableField {
				return fmt.Errorf("items[%d] has no updatable fields", i)
			}

			updated, err := tx.patchRequirementInTx(requirementID, patchReq)
			if err != nil {
				return fmt.Errorf("items[%d]: %w", i, err)
			}
			items = append(items, *updated)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return &types.LifecyclePatchRequirementsBulkResponse{Items: items}, nil
}

func enqueueRequirementPatchActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, before, after *model.Requirements) error {
	if before == nil || after == nil {
		return nil
	}
	operationID := activityOperationID(ctx)
	commands := make([]CreateActivityEventCommand, 0, 5)
	appendChange := func(eventType, field, label, oldValue, newValue string) {
		if oldValue == newValue {
			return
		}
		commands = append(commands, CreateActivityEventCommand{
			ObjectType: "requirement", ObjectID: after.Id, EventType: eventType, ActionType: "update",
			Actor: activityActorFromContext(ctx), OccurredAt: after.UpdatedAt, Source: activitySourceFromContext(ctx),
			Detail: &ActivityEventDetailInput{
				Changes:      []ActivityFieldChange{{Field: field, Label: label, OldValue: emptyActivityStringAsNil(oldValue), NewValue: emptyActivityStringAsNil(newValue)}},
				DetailTarget: map[string]any{"targetType": "field", "fieldKey": field},
			},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", after.Id, eventType, ""),
		})
	}
	if strings.EqualFold(strings.TrimSpace(after.Status), "TERMINATED") && !strings.EqualFold(strings.TrimSpace(before.Status), "TERMINATED") {
		commands = append(commands, CreateActivityEventCommand{
			ObjectType: "requirement", ObjectID: after.Id, EventType: "requirement_terminated", ActionType: "terminate",
			Actor: activityActorFromContext(ctx), OccurredAt: after.UpdatedAt, Source: activitySourceFromContext(ctx),
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", after.Id, "requirement_terminated", ""),
		})
	} else {
		appendChange("requirement_status_changed", "status", "状态", larknotify.FormatRequirementDBStatusPlain(before.Status), larknotify.FormatRequirementDBStatusPlain(after.Status))
	}
	appendChange("requirement_owner_changed", "owner", "创建人", nullableStringOrEmpty(before.PmUserId), nullableStringOrEmpty(after.PmUserId))
	appendChange("requirement_creator_changed", "creator", "创建人", nullableStringOrEmpty(before.CreatedBy), nullableStringOrEmpty(after.CreatedBy))
	appendChange("requirement_priority_changed", "priority", "优先级", before.Priority, after.Priority)
	oldIterationID := nullableStringOrEmpty(before.IterationId)
	newIterationID := nullableStringOrEmpty(after.IterationId)
	appendChange("requirement_iteration_changed", "iteration", "所属迭代", oldIterationID, newIterationID)
	if oldIterationID != newIterationID && len(commands) > 0 {
		change := &commands[len(commands)-1].Detail.Changes[0]
		snapshots := loadActivityIterationDisplaySnapshots(ctx, svcCtx.DefaultDB, oldIterationID, newIterationID)
		change.OldDisplay = activityIterationDisplaySnapshotForValue(snapshots, oldIterationID)
		change.NewDisplay = activityIterationDisplaySnapshotForValue(snapshots, newIterationID)
	}
	commands = append(commands, BuildScheduleActivityEvents(ActivityScheduleChangeInput{
		ObjectType: "requirement", ObjectID: after.Id,
		OldEndAt: before.ExpectedReleaseAt, NewEndAt: after.ExpectedReleaseAt,
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(after.UpdatedAt), OperationID: operationID, Source: activitySourceFromContext(ctx),
	})...)
	if err := enqueueActivityEvents(ctx, svcCtx, commands); err != nil {
		return err
	}
	beforeProject := nullableStringOrEmpty(before.ProjectId)
	afterProject := nullableStringOrEmpty(after.ProjectId)
	if afterProject != "" && afterProject != beforeProject {
		return enqueueProjectRequirementAddedSummary(ctx, svcCtx, afterProject, after.Id, after.Title)
	}
	return nil
}

func (l *LifecycleAPILogic) patchRequirementInTx(requirementID string, req *types.LifecyclePatchRequirementRequest) (*types.LifecycleRequirement, error) {
	if req.SkipDevelopmentFlow != nil {
		return l.patchDevelopmentFlow(requirementID, req)
	}
	if req.RegionalFlowChange != nil || req.RegionalSuspended != nil {
		return l.patchRegionalLifecycle(requirementID, req)
	}
	sitesOnly := isOnlyRequirementSitesPatch(req)
	infoFieldsOnly := isOnlyRequirementInfoFieldsPatch(req)
	locked := sitesOnly || infoFieldsOnly || req.RegionalInfo != nil || req.ProjectID != nil
	row, extra, err := l.loadRequirementRowWithLock(requirementID, locked)
	if err != nil {
		return nil, err
	}
	if !locked && (extra.developmentFlowFor(row) != nil || isRegionalRequirement(row) || (extra.RegionalInfo != nil && req.InfoReviewSites != nil)) {
		row, extra, err = l.loadRequirementRowWithLock(requirementID, true)
		if err != nil {
			return nil, err
		}
	}
	// 已完成/已终止不允许改需求字段（标题、成员、排期等）。
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}

	// 权限校验：管理员、创建人、需求相关方、业务线相关人员可修改。
	if err := l.ensureRequirementModifiableRow(requirementID, row); err != nil {
		return nil, err
	}

	regionalSites := isRegionalRequirement(row) || extra.RegionalInfo != nil
	if req.InfoReviewSites != nil {
		validate := func() error { return review.ValidateSites(*req.InfoReviewSites, false) }
		if regionalSites {
			validate = func() error { return validateRegionalSites(*req.InfoReviewSites, len(row.InfoReviewSites) > 0) }
		}
		if err := validate(); err != nil {
			return nil, err
		}
	}
	if isRegionalRequirement(row) && req.Status != nil {
		return nil, fmt.Errorf("分站需求状态随流程推进，请使用生命周期操作")
	}
	var regionalChanges []ActivityFieldChange
	if req.RegionalInfo != nil {
		if extra.RegionalInfo == nil {
			return nil, fmt.Errorf("只有分站需求可以编辑分站信息")
		}
		info, changes, err := patchRegionalFields(*extra.RegionalInfo, req.RegionalInfo)
		if err != nil {
			return nil, err
		}
		extra.RegionalInfo, regionalChanges = &info, changes
	}
	if err := review.ValidateInfoFieldsPatch(req.InfoReviewRequirementType, req.InfoReviewComplexity, req.InfoReviewClientTypes); err != nil {
		return nil, err
	}
	if infoFieldsOnly {
		if err := l.svcCtx.RequirementsModel.UpdateInfoReviewFields(l.ctx, requirementID, req.InfoReviewRequirementType, req.InfoReviewComplexity, req.InfoReviewClientTypes); err != nil {
			return nil, err
		}
		// 需求类型首次命中通知分类时，提交后按配置群发飞书通知。
		l.queueRequirementTypeNotice(row, nullableStringOrEmpty(row.InfoReviewRequirementType), req.InfoReviewRequirementType)
		out, err := l.buildRequirementFromID(requirementID)
		if err != nil {
			return nil, err
		}
		l.publishRequirementWebhookEventAfterCommitAsync(*out, "requirement.updated")
		return out, nil
	}
	if sitesOnly {
		if err := l.svcCtx.RequirementsModel.UpdateInfoReviewSites(l.ctx, requirementID, *req.InfoReviewSites); err != nil {
			return nil, err
		}
		if regionalSites {
			if err := l.enqueueRegionalActivity(row.Id, "requirement_regional_field_changed", "", []ActivityFieldChange{{Field: "infoReviewSites", Label: "所属站点", OldValue: []string(row.InfoReviewSites), NewValue: *req.InfoReviewSites}}); err != nil {
				return nil, err
			}
		}
		out, err := l.buildRequirementFromID(requirementID)
		if err != nil {
			return nil, err
		}
		l.publishRequirementWebhookEventAfterCommitAsync(*out, "requirement.updated")
		return out, nil
	}

	oldRowStatus := row.Status
	beforeRow := *row
	oldMembersSnapshot := append([]types.CreateLifecycleProjectMemberRoleGroup(nil), extra.Members...)
	oldLeadBusinessID := nullableStringOrEmpty(row.LeadBusinessId)
	leadBusinessChanged := false
	var patchBusinessIDs []string // 非 nil 表示需要更新关联表
	if err := applyRequirementBasicFormPatch(row, &extra, req); err != nil {
		return nil, err
	}
	if req.Title != nil {
		if strings.TrimSpace(*req.Title) == "" {
			return nil, fmt.Errorf("title cannot be empty")
		}
		row.Title = strings.TrimSpace(*req.Title)
	}
	if req.Description != nil {
		if strings.TrimSpace(*req.Description) == "" {
			return nil, fmt.Errorf("description cannot be empty")
		}
		row.Description = strings.TrimSpace(*req.Description)
	}
	if req.Summary != nil {
		summary := strings.TrimSpace(*req.Summary)
		if utf8.RuneCountInString(summary) > 100 {
			return nil, fmt.Errorf("summary must be 100 characters or less")
		}
		row.Summary = sql.NullString{String: summary, Valid: true}
	}
	if req.SecurityAcceptanceInfo != nil {
		extra.SecurityAcceptanceInfo = strings.TrimSpace(*req.SecurityAcceptanceInfo)
	}
	if req.ProjectID != nil {
		projectID := strings.TrimSpace(*req.ProjectID)
		if projectID == "" {
			return nil, fmt.Errorf("projectId is required")
		}
		if err := l.validateRequirementProjectAssignment(row.ProjectId.String, projectID); err != nil {
			return nil, err
		}
		project, err := l.resolveRequirementProjectContext(projectID)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(project.ProjectID) == "" && projectID != strings.TrimSpace(row.ProjectId.String) {
			return nil, fmt.Errorf("project not found")
		}
		if err := l.validateRequirementProjectScope(pointerStringValue(req.SpaceID), "", project); err != nil {
			return nil, err
		}
		extra.ProjectID = projectID
		row.ProjectId = sql.NullString{String: projectID, Valid: true}
	} else if req.SpaceID != nil {
		currentProjectID := ""
		if row.ProjectId.Valid {
			currentProjectID = strings.TrimSpace(row.ProjectId.String)
		}
		project, err := l.resolveRequirementProjectContext(currentProjectID)
		if err != nil {
			return nil, err
		}
		if err := l.validateRequirementProjectScope(pointerStringValue(req.SpaceID), "", project); err != nil {
			return nil, err
		}
	}
	// 主导业务线（新字段）
	if req.LeadBusinessID != nil {
		leadBusinessID := strings.TrimSpace(*req.LeadBusinessID)
		if leadBusinessID == "" {
			return nil, fmt.Errorf("leadBusinessId is required")
		}
		if !row.LeadBusinessId.Valid || strings.TrimSpace(row.LeadBusinessId.String) != leadBusinessID {
			if err := l.ValidateBusinessSelectable(leadBusinessID); err != nil {
				return nil, err
			}
		}
		row.LeadBusinessId = sql.NullString{String: leadBusinessID, Valid: true}
		leadBusinessChanged = strings.TrimSpace(oldLeadBusinessID) != leadBusinessID
	}
	if req.IterationID != nil {
		if id := strings.TrimSpace(*req.IterationID); id != "" {
			row.IterationId = sql.NullString{String: id, Valid: true}
		} else {
			row.IterationId = sql.NullString{}
		}
	}
	if req.RequiresTranslation != nil {
		row.RequiresTranslation = *req.RequiresTranslation
	}
	if req.ReviewResult.Set {
		if err := l.applyRequirementReviewResultPatch(requirementID, req.ReviewResult); err != nil {
			return nil, err
		}
	}
	if req.BusinessIDs != nil {
		collaborationBusinessIDs := normalizeRequirementCollaborationBusinessIDs(
			*req.BusinessIDs,
			nullableStringOrEmpty(row.LeadBusinessId),
		)
		// 用户显式传入 businessIds 时只校验协作业务线，不改主导字段。
		if err := l.validateBusinessIDsSelectable(collaborationBusinessIDs); err != nil {
			return nil, err
		}
	}
	if req.LeadBusinessID != nil || req.BusinessIDs != nil {
		if l.svcCtx.BusinessLinkRepo != nil {
			existingBusinessIDs, err := l.svcCtx.BusinessLinkRepo.GetRequirementBusinessIDs(l.ctx, row.Id)
			if err != nil {
				return nil, fmt.Errorf("load requirement_business link: %w", err)
			}
			patchBusinessIDs = mergeRequirementBusinessLinePatchLinks(
				existingBusinessIDs,
				"",
				oldLeadBusinessID,
				"",
				nullableStringOrEmpty(row.LeadBusinessId),
				req.BusinessIDs,
			)
		}
	}
	if req.ParentBusinessID != nil {
		parentBusinessName := ""
		if req.ParentBusinessName != nil {
			parentBusinessName = strings.TrimSpace(*req.ParentBusinessName)
		}
		_, parentBusinessID, parentBusinessSnapshotName, err := l.resolveRequirementParentBusinessSnapshot(*req.ParentBusinessID, parentBusinessName)
		if err != nil {
			return nil, err
		}
		extra.ParentBusinessID = parentBusinessID
		extra.ParentBusinessName = parentBusinessSnapshotName
	} else if req.ParentBusinessName != nil {
		parentBusinessName := strings.TrimSpace(*req.ParentBusinessName)
		if parentBusinessName == "" {
			return nil, fmt.Errorf("parentBusinessName is required")
		}
		extra.ParentBusinessName = parentBusinessName
	}
	if req.Priority != nil {
		if !isValidPriority(*req.Priority) {
			return nil, fmt.Errorf("priority must be one of P0, P1, P2, P3")
		}
		row.Priority = *req.Priority
	}
	if req.OwnerUserID != nil {
		ownerUserID := strings.TrimSpace(*req.OwnerUserID)
		if ownerUserID != "" && l.svcCtx.UsersModel != nil {
			if _, err := l.svcCtx.UsersModel.FindOne(l.ctx, ownerUserID); err != nil {
				if err == model.ErrNotFound {
					return nil, fmt.Errorf("owner_user_id user not found")
				}
				return nil, err
			}
		}
		if ownerUserID == "" {
			row.PmUserId = sql.NullString{}
		} else {
			row.PmUserId = sql.NullString{String: ownerUserID, Valid: true}
		}
	}
	if req.CreatorID != nil {
		extra.CreatorID = *req.CreatorID
		if *req.CreatorID == "" {
			row.CreatedBy = sql.NullString{}
		} else {
			row.CreatedBy = sql.NullString{String: *req.CreatorID, Valid: true}
		}
	}
	if req.CreatorName != nil {
		extra.CreatorName = *req.CreatorName
	}
	if req.ProposerUserID != nil {
		if *req.ProposerUserID == "" {
			row.ProposerUserId = sql.NullString{}
		} else {
			row.ProposerUserId = sql.NullString{String: *req.ProposerUserID, Valid: true}
		}
	}
	if req.ActualProposer.Set {
		if req.ActualProposer.Null {
			extra.ActualProposer = nil
		} else {
			v := req.ActualProposer.Value
			extra.ActualProposer = &v
		}
	}
	if req.ProposedAt.Set {
		if req.ProposedAt.Null || req.ProposedAt.Value == 0 {
			row.ProposedAt = sql.NullTime{}
		} else {
			row.ProposedAt = sql.NullTime{Time: time.Unix(req.ProposedAt.Value, 0).UTC(), Valid: true}
		}
	}
	if req.ExpectedGoLive.Set {
		if req.ExpectedGoLive.Null || strings.TrimSpace(req.ExpectedGoLive.Value) == "" {
			extra.ExpectedGoLive = nil
			row.ExpectedReleaseAt = sql.NullTime{}
		} else {
			extra.ExpectedGoLive = &req.ExpectedGoLive.Value
			expectedReleaseAt, err := parseExpectedGoLive(req.ExpectedGoLive.Value)
			if err != nil {
				return nil, err
			}
			row.ExpectedReleaseAt = sql.NullTime{Time: expectedReleaseAt, Valid: true}
		}
	}
	if req.Members != nil && isRegionalRequirement(row) {
		extra.Members = *req.Members
		extra.EnabledRoleKeys = nil
		if row.Status == "ACTIVE" {
			if err := l.syncRuleTasksFromMembersDelta(row.Id, oldMembersSnapshot, extra.Members, func(_, status string) bool {
				return !isNodeTerminal(status)
			}); err != nil {
				return nil, err
			}
		}
	} else if req.Members != nil {
		// 兜底：PATCH 需求详情时同步进来的 Members 也会写 requirement_participants，
		// 与独立 AddRequirementMember / PatchRequirementMembers 同款守卫，
		// 否则管理员/相关方能在 DONE/TERMINATED 需求上绕过"已完成不能再加成员"。
		if err := l.ensureRequirementAllowsMemberAddition(requirementID); err != nil {
			return nil, err
		}
		// 同步 enabledRoleKeys：对比旧/新 roleKey 集合
		oldRoleKeys := extractRoleKeysFromMembers(extra.Members)
		newRoleKeys := extractRoleKeysFromMembers(*req.Members)
		extra.EnabledRoleKeys = newRoleKeys

		// 线2：成员变更 → 任务联动（创建/删除 work_item，带保护检查）
		oldMembersSnapshot := make([]types.CreateLifecycleProjectMemberRoleGroup, len(extra.Members))
		copy(oldMembersSnapshot, extra.Members)
		if err := l.syncTasksFromMembersDelta(row.Id, oldMembersSnapshot, *req.Members); err != nil {
			return nil, err
		}

		extra.Members = *req.Members

		// 线1：联动节点 status：新增角色 → pending，删除角色 → skipped
		flow := extra.developmentFlowFor(row)
		if err := l.assignManualFollowup(row.Id, flow, extra.Members); err != nil {
			return nil, err
		}
		l.syncNodeStatusByEnabledRoles(row.Id, oldRoleKeys, newRoleKeys, flow)
		l.syncRuleNodeStatusByEnabledRoles(row.Id, newRoleKeys, flow)

		// T45：sync 内部的 updateCardStatusInExtra 是独立读改写库，内存里的 extra.Cards
		// 在它跑完后已经过期（T38 在创建路径修过同款，见 alignNodesWithEnabledRolesOnCreate
		// 的注释）；而下方 currentPhaseCodeForRequirement + saveRequirementExtra 会拿这份
		// 过期 extra 重算指针并整体写回（最终随 row Update 落库），把 sync 刚写的新账盖回
		// 旧值——REQ-1866 实证：节点表全对，current_phase_code 却永久停在 DESIGN 且自愈不了。
		// 这里以节点表为真相源校准 Cards 的状态字段（其余 card 字段保留），指针重算与写回
		// 都用新账；即使本轮角色无差（sync 早退）也照跑，存量脱节借此自愈（AC3）。
		l.reconcileRequirementCardStatusesFromNodes(row.Id, &extra)
	}
	if req.Status != nil {
		if *req.Status == types.LifecycleRequirementStatusSuspended {
			return nil, fmt.Errorf("only regional requirements can be suspended")
		}
		if *req.Status == types.LifecycleRequirementStatusCompleted {
			if blocked, err := hasIncompleteRequirementCompletionReview(l.ctx, l.svcCtx, row.Id); err != nil {
				return nil, err
			} else if blocked {
				return nil, fmt.Errorf("需求审查尚未完成，需求不能标记为已完成")
			}
		}
		row.Status = lifecycleStatusToRequirement(*req.Status)
		now := time.Now()
		switch *req.Status {
		case types.LifecycleRequirementStatusCompleted:
			row.CompletedAt = sql.NullTime{Time: now, Valid: true}
			row.TerminatedAt = sql.NullTime{}
		case types.LifecycleRequirementStatusTerminated:
			row.TerminatedAt = sql.NullTime{Time: now, Valid: true}
			row.CompletedAt = sql.NullTime{}
		default:
			row.CompletedAt = sql.NullTime{}
			row.TerminatedAt = sql.NullTime{}
		}
	}
	row.CurrentPhaseCode = l.currentPhaseCodeForRequirement(row, extra.Cards)
	row.UpdatedAt = time.Now()
	if err := l.saveRequirementExtra(row, extra); err != nil {
		return nil, err
	}
	// 成员变更后（extra 已写入 DB），刷新可见节点并同步到内存行
	if visibleNodeID := refreshCurrentVisibleNode(l.ctx, l.svcCtx, row.Id); visibleNodeID != "" {
		row.CurrentVisibleNodeId = sql.NullString{String: visibleNodeID, Valid: true}
	} else {
		row.CurrentVisibleNodeId = sql.NullString{}
	}
	pmUserID, err := l.syncRequirementParticipants(row.Id, extra.Members, extra.CreatorID)
	if err != nil {
		return nil, err
	}
	if req.OwnerUserID != nil {
		// 显式 owner_user_id 优先于 participants 推导出的 PM。
	} else if pmUserID != "" {
		row.PmUserId = sql.NullString{String: pmUserID, Valid: true}
	} else {
		row.PmUserId = sql.NullString{}
	}
	// 更新业务线关联表（仅当用户显式传入发起、主导或协作业务线时）。
	// 更新不改 business_id，新表发起仍取该列当前值。
	if patchBusinessIDs != nil && l.svcCtx.BusinessLinkRepo != nil {
		if err := l.svcCtx.BusinessLinkRepo.ReplaceRequirementBusinesses(l.ctx, row.Id, patchBusinessIDs); err != nil {
			return nil, fmt.Errorf("update requirement_business link: %w", err)
		}
		if err := l.replaceRequirementBusinessLines(row.Id, nullableStringOrEmpty(row.BusinessId), nullableStringOrEmpty(row.LeadBusinessId), patchBusinessIDs); err != nil {
			return nil, err
		}
	}
	// 更新关联需求关系（diff 增删）
	if l.svcCtx.RequirementRelationsModel != nil && req.RelatedRequirementIDs != nil {
		existingRelatedIDs, err := l.svcCtx.RequirementRelationsModel.FindRelatedIDs(l.ctx, row.Id)
		if err != nil {
			return nil, fmt.Errorf("load requirement_relations: %w", err)
		}
		existingSet := make(map[string]struct{})
		for _, id := range existingRelatedIDs {
			existingSet[id] = struct{}{}
		}
		newSet := make(map[string]struct{})
		for _, id := range *req.RelatedRequirementIDs {
			id = strings.TrimSpace(id)
			if id == "" || id == row.Id {
				continue
			}
			newSet[id] = struct{}{}
		}
		createdBy := nullableStringOrEmpty(row.UpdatedBy)
		// 新增：在新集合中但不在旧集合中
		for targetID := range newSet {
			if _, ok := existingSet[targetID]; !ok {
				if err := l.svcCtx.RequirementRelationsModel.InsertRelation(l.ctx, row.Id, targetID, createdBy); err != nil {
					return nil, fmt.Errorf("patch requirement insert relation: %w", err)
				}
			}
		}
		// 删除：在旧集合中但不在新集合中
		for targetID := range existingSet {
			if _, ok := newSet[targetID]; !ok {
				if err := l.svcCtx.RequirementRelationsModel.DeleteRelation(l.ctx, row.Id, targetID); err != nil {
					return nil, fmt.Errorf("patch requirement delete relation: %w", err)
				}
			}
		}
	}
	var terminalNodes []*model.RequirementNodes
	if req.Status != nil {
		terminalNodes, err = l.syncRequirementTerminalNodes(row, &extra, row.UpdatedAt)
		if err != nil {
			return nil, err
		}
	}
	// 需求状态变更（如完成/终止）后刷新可见节点，并同步到内存行
	if visibleNodeID := refreshCurrentVisibleNode(l.ctx, l.svcCtx, row.Id); visibleNodeID != "" {
		row.CurrentVisibleNodeId = sql.NullString{String: visibleNodeID, Valid: true}
	} else {
		row.CurrentVisibleNodeId = sql.NullString{}
	}

	// 仅在显式设置迭代或实际变更主导业务线时，校验最终绑定关系。
	// 业务线关闭迭代后，历史关联不应阻止标题、摘要等无关字段保存；清空迭代仍允许。
	if row.IterationId.Valid && (req.IterationID != nil || leadBusinessChanged) {
		if err := validateIterationAgainstBusiness(l.ctx, l.svcCtx, nullableStringOrEmpty(row.LeadBusinessId), row.IterationId.String); err != nil {
			return nil, err
		}
	}

	// Mixed edits keep the existing child-write order; independent fields need
	// this status check under the requirement lock. Ordinary PATCH is unchanged.
	if req.InfoReviewSites != nil || hasRequirementInfoFieldsPatch(req) {
		current, err := findRequirementForUpdate(l.ctx, l.svcCtx, requirementID)
		if err != nil {
			return nil, err
		}
		if err := errIfRequirementNotMutable(current.Status); err != nil {
			return nil, err
		}
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return nil, err
	}
	if req.InfoReviewSites != nil {
		if err := l.svcCtx.RequirementsModel.UpdateInfoReviewSites(l.ctx, requirementID, *req.InfoReviewSites); err != nil {
			return nil, err
		}
	}
	if hasRequirementInfoFieldsPatch(req) {
		if err := l.svcCtx.RequirementsModel.UpdateInfoReviewFields(l.ctx, requirementID, req.InfoReviewRequirementType, req.InfoReviewComplexity, req.InfoReviewClientTypes); err != nil {
			return nil, err
		}
		// 需求类型首次命中通知分类时，提交后按配置群发飞书通知。
		l.queueRequirementTypeNotice(row, nullableStringOrEmpty(beforeRow.InfoReviewRequirementType), req.InfoReviewRequirementType)
	}
	if leadBusinessChanged {
		tagLogic := NewTagLogic(l.ctx, l.svcCtx)
		if err := tagLogic.RemoveRestrictedRequirementTags(row.Id, nullableStringOrEmpty(row.LeadBusinessId)); err != nil {
			return nil, fmt.Errorf("remove restricted requirement tags: %w", err)
		}
	}
	// 去掉角色会把对应节点标 skipped，并重算 current_phase_code，但原先不会收口需求状态。
	// 例如其它节点都 done、只剩 UI，从参与人里删掉 UI 后阶段指针会走，status 却一直停在 ACTIVE。
	if req.Members != nil {
		l.autoCompleteRequirementWhenAllCardsDone(row.Id, row, extra)
	}
	if req.Status != nil && *req.Status == types.LifecycleRequirementStatusTerminated {
		if err := l.supersedeRequirementReviewsAfterCommit(requirementID); err != nil {
			return nil, err
		}
	}
	out, err := l.buildRequirementFromID(row.Id)
	if err != nil {
		return nil, err
	}
	if err := enqueueRequirementPatchActivityEvent(l.ctx, l.svcCtx, &beforeRow, row); err != nil {
		return nil, err
	}
	if len(regionalChanges) > 0 {
		if err := l.enqueueRegionalActivity(row.Id, "requirement_regional_field_changed", "", regionalChanges); err != nil {
			return nil, err
		}
	}
	if req.Status != nil {
		if err := createCollaborationCompletionEventInTx(l.ctx, l.svcCtx.DefaultDB, l.svcCtx, row, oldRowStatus); err != nil {
			return nil, err
		}
	}
	if req.Members != nil {
		if err := enqueueRequirementMembersActivityEvents(l.ctx, l.svcCtx, row.Id, oldMembersSnapshot, extra.Members, row.UpdatedAt); err != nil {
			return nil, err
		}
	}
	eventType := "requirement.updated"
	if req.Status != nil && strings.TrimSpace(oldRowStatus) != strings.TrimSpace(row.Status) {
		eventType = "requirement.status_changed"
	}
	if len(terminalNodes) > 0 {
		l.publishRequirementNodesWebhookEventsAfterCommitAsync(row, terminalNodes, "node.status_changed")
	}
	l.publishRequirementWebhookEventAfterCommitAsync(*out, eventType)
	if req.Status != nil {
		prevR := larknotify.FormatRequirementDBStatus(oldRowStatus)
		newR := larknotify.FormatRequirementDBStatus(row.Status)
		var extras []string
		if pl := l.projectNotifyLabel(extra.ProjectID); pl != "" {
			extras = append(extras, fmt.Sprintf("📎 归属：项目「%s」 › 本需求", pl))
		} else {
			extras = append(extras, "📎 归属：本需求")
		}
		// 发送新模板通知
		l.afterCommitOrRun(func(run *LifecycleAPILogic) {
			run.sendRequirementStatusNotificationSimple(row, extra, "需求状态变更", fmt.Sprintf("本次变更：需求整体流程状态 %s → %s", prevR, newR), "", prevR, newR)
		})
	}
	return out, nil
}

func (l *LifecycleAPILogic) StartRequirement(requirementID string) (*types.LifecycleRequirement, error) {
	var out *types.LifecycleRequirement
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.startRequirementInTx(requirementID)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *LifecycleAPILogic) startRequirementInTx(requirementID string) (*types.LifecycleRequirement, error) {
	row, extra, err := l.loadRequirementRowWithLock(requirementID, true)
	if err != nil {
		return nil, err
	}
	if err := l.ensureRequirementLifecyclePermission(row); err != nil {
		return nil, err
	}
	if row.Status == "ACTIVE" {
		// An earlier attempt may have committed Mongo before a PG failure.
		// The recovery operation is idempotent; do not manufacture a new round.
		if err := l.recoverInformationReviewsInTx(requirementID); err != nil {
			return nil, err
		}
		return l.buildRequirementFromID(row.Id)
	}
	if row.Status != "TERMINATED" {
		return nil, fmt.Errorf("only terminated requirement can be started")
	}
	if isRegionalRequirement(row) {
		return nil, fmt.Errorf("分站需求终止后不可恢复")
	}
	beforeStatus := row.Status
	row.Status = lifecycleStatusToRequirement(types.LifecycleRequirementStatusInProgress)
	row.CurrentPhaseCode = l.currentPhaseCodeForRequirement(row, extra.Cards)
	now := time.Now()
	row.TerminatedAt = sql.NullTime{}
	row.CompletedAt = sql.NullTime{}
	row.UpdatedAt = now
	if err := l.saveRequirementExtra(row, extra); err != nil {
		return nil, err
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return nil, err
	}
	if err := l.recoverInformationReviewsInTx(requirementID); err != nil {
		return nil, err
	}
	out, err := l.buildRequirementFromID(row.Id)
	if err != nil {
		return nil, err
	}
	if err := enqueueRequirementStatusActivityEvent(l.ctx, l.svcCtx, row, beforeStatus); err != nil {
		return nil, err
	}
	l.publishRequirementWebhookEventAfterCommitAsync(*out, "requirement.status_changed")
	// 发送新模板通知
	statusPlain := larknotify.FormatRequirementDBStatusPlain(row.Status)
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		run.sendRequirementStatusNotificationSimple(row, extra, "需求已重启", "从「已终止」恢复为可协作推进", "", "已终止", statusPlain)
	})
	return out, nil
}

func (l *LifecycleAPILogic) TerminateRequirement(requirementID string) (*types.LifecycleRequirement, error) {
	var out *types.LifecycleRequirement
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.terminateRequirementInTx(requirementID)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *LifecycleAPILogic) terminateRequirementInTx(requirementID string) (*types.LifecycleRequirement, error) {
	row, extra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}

	if err := l.ensureRequirementLifecyclePermission(row); err != nil {
		return nil, err
	}

	if isRegionalRequirement(row) || extra.developmentFlowFor(row) != nil {
		row, extra, err = l.loadRequirementRowWithLock(requirementID, true)
		if err != nil {
			return nil, err
		}
	}
	// 挂起中的分站需求也可终止；任务和开关仍保持锁定。
	if err := errIfRequirementNotMutable(row.Status); err != nil && !errors.Is(err, ErrRequirementSuspended) {
		return nil, err
	}
	row.Status = lifecycleStatusToRequirement(types.LifecycleRequirementStatusTerminated)
	row.CurrentPhaseCode = l.currentPhaseCodeForRequirement(row, extra.Cards)
	now := time.Now()
	row.TerminatedAt = sql.NullTime{Time: now, Valid: true}
	row.CompletedAt = sql.NullTime{}
	row.UpdatedAt = now
	if err := l.saveRequirementExtra(row, extra); err != nil {
		return nil, err
	}
	// terminalNodes, err := l.syncRequirementTerminalNodes(row, &extra, now)
	if err != nil {
		return nil, err
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return nil, err
	}
	if err := l.supersedeRequirementReviewsAfterCommit(requirementID); err != nil {
		return nil, err
	}
	out, err := l.buildRequirementFromID(row.Id)
	if err != nil {
		return nil, err
	}
	if err := enqueueRequirementTerminatedActivityEvent(l.ctx, l.svcCtx, row); err != nil {
		return nil, err
	}
	/*if len(terminalNodes) > 0 {
		l.publishRequirementNodesWebhookEventsAfterCommitAsync(row, terminalNodes, "node.status_changed")
	}*/
	l.publishRequirementWebhookEventAfterCommitAsync(*out, "requirement.status_changed")
	// 发送新模板通知
	statusPlain := larknotify.FormatRequirementDBStatusPlain(row.Status)
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		run.sendRequirementStatusNotificationSimple(row, extra, "需求已终止", "标记为终止，后续以看板为准", "", "进行中", statusPlain)
	})
	return out, nil
}

// ensureRequirementLifecyclePermission keeps terminate and restart aligned with
// the page rule: a system administrator, the requirement creator, or an
// administrator of the requirement's space may operate.
func (l *LifecycleAPILogic) ensureRequirementLifecyclePermission(row *model.Requirements) error {
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if row != nil && row.CreatedBy.Valid && row.CreatedBy.String == userID {
		return nil
	}
	if row != nil && IsSpaceAdminFromCtx(l.ctx) && l.svcCtx != nil && l.svcCtx.RequirementsModel != nil {
		spaceID, spaceErr := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, row.Id)
		if spaceErr == nil && IsManagedSpaceFromCtx(l.ctx, spaceID) {
			return nil
		}
	}
	return ErrPermRequirementTerminate
}

func (l *LifecycleAPILogic) DeleteRequirement(requirementID string) (*types.DeleteResponse, error) {
	var out *types.DeleteResponse
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.deleteRequirementInTx(requirementID)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *LifecycleAPILogic) deleteRequirementInTx(requirementID string) (*types.DeleteResponse, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	row, err := findRequirementForUpdate(l.ctx, l.svcCtx, requirementID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("requirement not found")
		}
		return nil, err
	}

	if row == nil || row.DeletedAt.Valid {
		return nil, fmt.Errorf("requirement not found")
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	if !IsSystemAdminFromCtx(l.ctx) {
		spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, row.Id)
		if err != nil {
			return nil, err
		}
		if spaceID == "" || !IsManagedSpaceFromCtx(l.ctx, spaceID) {
			return nil, ErrPermRequirementDelete
		}
	}
	// Execution attempts are distinct from manually maintained work-item status.
	if l.svcCtx.RequirementTasksModel != nil {
		count, err := l.svcCtx.RequirementTasksModel.Count(l.ctx, model.RequirementTasksFilter{RequirementID: row.Id, Status: "running"})
		if err != nil {
			return nil, err
		}
		if count > 0 {
			return nil, ErrRequirementDeleteRunning
		}
	}

	row.UpdatedAt = time.Now()
	row.DeletedAt = sql.NullTime{Time: row.UpdatedAt, Valid: true}
	row.UpdatedBy = nullableStringFromRaw(userID)
	deletedNodes, _ := l.loadRequirementNodesForWebhook(row.Id)
	deletedSnapshot, snapErr := l.buildRequirementDetailFromDB(row)
	if snapErr != nil {
		projectID := ""
		if row.ProjectId.Valid {
			projectID = strings.TrimSpace(row.ProjectId.String)
		}
		businessIDs := requirementBusinessIDsForWebhook(l.svcCtx, row)
		deletedSnapshot = &types.LifecycleRequirement{
			ID:                  row.Id,
			Title:               row.Title,
			Description:         row.Description,
			ProjectID:           projectID,
			BusinessID:          nullableStringOrEmpty(row.BusinessId),
			BusinessIDs:         businessIDs,
			Priority:            row.Priority,
			OwnerUserID:         nullableStringOrEmpty(row.PmUserId),
			UpdatedAt:           row.UpdatedAt.UTC().Unix(),
			CreatedAt:           row.CreatedAt.UTC().Unix(),
			RequirementNo:       row.RequirementNo,
			RequiresTranslation: row.RequiresTranslation,
		}
	}
	deletedSnapshot.Status = "deleted"
	deletedSnapshot.UpdatedAt = row.UpdatedAt.UTC().Unix()

	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return nil, err
	}
	// 已删除需求的期望行为空。把新表当前有效行一并软删，避免验收报多出来。
	if l.svcCtx.DefaultDB != nil {
		if err := l.replaceRequirementBusinessLines(row.Id, "", "", nil); err != nil {
			return nil, err
		}
	}
	if err := l.supersedeRequirementReviewsAfterCommit(requirementID); err != nil {
		return nil, err
	}
	operationID := activityOperationID(l.ctx)
	if err := enqueueActivityEvent(l.ctx, l.svcCtx, CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: row.Id, EventType: "object_deleted", ActionType: "delete",
		Actor: activityActorFromContext(l.ctx), OccurredAt: row.UpdatedAt, Source: activitySourceFromContext(l.ctx),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", row.Id, "object_deleted", ""),
	}); err != nil {
		return nil, err
	}
	l.publishRequirementWebhookEventAfterCommitAsync(*deletedSnapshot, "requirement.deleted")
	l.publishRequirementNodesWebhookEventsAtAfterCommitAsync(row, deletedNodes, "node.deleted", row.UpdatedAt.UTC().Unix())

	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		// 发送新模板通知（需求删除使用特殊处理，因为没有 extra 信息）
		larknotify.SendLifecyclePushAsync(run.ctx, run.svcCtx.ConfPtr(), larknotify.LifecyclePush{
			TemplateType:     "requirement_status",
			PostTitle:        "🗑️ 需求已删除",
			RequirementTitle: row.Title,
			RequirementNo:    row.RequirementNo,
			NodeName:         "需求整体",
			PrevStatus:       "已删除",
			NewStatus:        "已删除",
			AssigneeDisplay:  "未设置",
			UpdateTime:       larknotify.FormatUpdateTime(row.UpdatedAt),
			FollowersDisplay: "未设置",
			RequirementID:    row.Id,
			ActionLine:       "\n1) 更新对象：本需求\n2) 本次操作：从列表软删除，请及时同步相关方",
			DMClient:         run.svcCtx.LarkOpenAPIClient,
		}, run.svcCtx.UsersModel)
	})

	return &types.DeleteResponse{
		ID:      row.Id,
		Message: "deleted successfully",
	}, nil
}

func (l *LifecycleAPILogic) loadRequirementNodesForWebhook(requirementID string) ([]*model.RequirementNodes, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementPhasesModel == nil || l.svcCtx.RequirementNodesModel == nil {
		return []*model.RequirementNodes{}, nil
	}
	phases, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, strings.TrimSpace(requirementID))
	if err != nil {
		return nil, err
	}
	phaseIDs := make([]string, 0, len(phases))
	for _, phase := range phases {
		if phase != nil && strings.TrimSpace(phase.Id) != "" {
			phaseIDs = append(phaseIDs, phase.Id)
		}
	}
	if len(phaseIDs) == 0 {
		return []*model.RequirementNodes{}, nil
	}
	return l.svcCtx.RequirementNodesModel.FindByPhases(l.ctx, phaseIDs)
}

func (l *LifecycleAPILogic) PatchRequirementCard(requirementID, cardID string, req *types.LifecyclePatchRequirementCardRequest) (*types.LifecycleRequirement, error) {
	var out *types.LifecycleRequirement
	apply := func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.patchRequirementCardInTx(requirementID, cardID, req)
		return err
	}
	var err error
	if l.afterCommit != nil {
		err = apply(l)
	} else {
		err = l.withSharedWebhookTransaction(apply)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (l *LifecycleAPILogic) patchRequirementCardInTx(requirementID, cardID string, req *types.LifecyclePatchRequirementCardRequest) (*types.LifecycleRequirement, error) {
	row, extra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}

	// 权限校验：只有管理员或需求相关方可以修改卡片
	if !IsAdminFromCtx(l.ctx) {
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, err
		}
		isRelated, err := IsRequirementRelatedParty(l.ctx, l.svcCtx, requirementID, userID)
		if err != nil {
			return nil, err
		}
		if !isRelated {
			hasBizAccess, err := HasRequirementBusinessAccess(l.ctx, l.svcCtx, requirementID)
			if err != nil || !hasBizAccess {
				return nil, ErrPermCardModify
			}
		}
	}

	if isRegionalRequirement(row) || extra.developmentFlowFor(row) != nil {
		row, extra, err = l.loadRequirementRowWithLock(requirementID, true)
		if err != nil {
			return nil, err
		}
	}
	// 已完成/已终止不允许改卡片（含排期）。
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}
	schedulesProvided := false
	normalizedSchedules := []lifecycleNodeSchedule(nil)
	if req.Schedules != nil {
		schedulesProvided = true
		normalizedSchedules, err = l.normalizeCardSchedulesWriteRequests(req.Schedules)
		if err != nil {
			return nil, err
		}
	} else if hasLegacyCardSchedulePatch(req) {
		schedulesProvided = true
		normalizedSchedules, err = l.normalizeLegacyCardSchedulePatch(req)
		if err != nil {
			return nil, err
		}
	}
	node, err := l.findRequirementNode(row.Id, cardID)
	if err != nil {
		return nil, err
	} else if node == nil {
		return nil, fmt.Errorf("card not found")
	}
	if req.Status != nil && *req.Status == types.LifecycleCardStatusDone && isTaskManagedNodeCompletion(row, extra, node.NodeCode) {
		return nil, errTaskManagedNodeCompletion
	}
	if isRegionalRequirement(row) && req.Status != nil {
		return nil, fmt.Errorf("分站节点由任务完成或流程开关推进")
	}
	if req.Status != nil && node.Status == string(types.LifecycleCardStatusSkipped) &&
		extra.developmentFlowFor(row).holdsCard(node.NodeCode) {
		return nil, fmt.Errorf("请先恢复研发流程，再调整该节点状态")
	}
	prevCard := extra.Cards[cardID]
	oldPlannedStartAt := node.PlannedStartAt
	oldPlannedEndAt := node.PlannedEndAt
	state := extra.Cards[cardID]
	if req.Status != nil {
		if !isValidCardStatus(*req.Status) {
			return nil, fmt.Errorf("card status is invalid")
		}
		state.Status = *req.Status
	}
	if req.SelectedSkillID != nil {
		state.SelectedSkillID = req.SelectedSkillID
	}
	if req.RunCompleted != nil {
		state.RunCompleted = *req.RunCompleted
	}
	extra.Cards[cardID] = state

	// 线1：节点变为 skipped 时，检查该角色是否所有节点都 skipped，是则从 members 中移除该角色
	isSkipping := req.Status != nil && *req.Status == types.LifecycleCardStatusSkipped && prevCard.Status != types.LifecycleCardStatusSkipped
	logx.WithContext(l.ctx).Infof("patchRequirementCardInTx: cardID=%s isSkipping=%v nodeNil=%v reqStatus=%v", cardID, isSkipping, node == nil, req.Status)

	row.CurrentPhaseCode = l.currentPhaseCodeForRequirement(row, extra.Cards)
	row.UpdatedAt = time.Now()
	if err := l.saveRequirementExtra(row, extra); err != nil {
		return nil, err
	}
	if node != nil {
		nodeExtraState := lifecycleNodeExtra{}
		root, err := parseExtraBucket(node.Extra, &nodeExtraState)
		if err != nil {
			return nil, err
		}
		nodeExtra := lifecycleNodeExtra{CardID: cardID, Series: nodeExtraState.Series, SelectedSkillID: state.SelectedSkillID, SkillIDs: nodeExtraState.SkillIDs, SkillKeys: nodeExtraState.SkillKeys, RunCompleted: state.RunCompleted, Schedules: nodeExtraState.Schedules}
		if schedulesProvided {
			nodeExtra.Schedules = normalizedSchedules
		}
		text, err := writeExtraBucket(root, nodeExtra)
		if err != nil {
			return nil, err
		}
		node.Extra = text
		nodeStatusChanged := node.Status != string(state.Status)
		node.Status = string(state.Status)
		node.UpdatedAt = row.UpdatedAt
		if state.Status == types.LifecycleCardStatusActive && !node.StartedAt.Valid {
			node.StartedAt = sql.NullTime{Time: row.UpdatedAt, Valid: true}
		}
		if state.Status == types.LifecycleCardStatusDone || state.Status == types.LifecycleCardStatusSkipped {
			// 同步参与人/排期不是再次完成节点，保留时间以识别完成后新增的任务。
			if nodeStatusChanged {
				node.CompletedAt = sql.NullTime{Time: row.UpdatedAt, Valid: true}
			}
			ensureRequirementNodeLifecycleTimes(node, node.Status, row.UpdatedAt)
			if actorID := l.currentLifecycleMemberUserID(); actorID != "" {
				node.UpdatedBy = nullableStringFromRaw(actorID)
			}
		}
		if state.SelectedSkillID != nil {
			if skill, err := l.resolveSkillRef(*state.SelectedSkillID); err != nil {
				return nil, err
			} else if skill != nil {
				node.SkillId = sql.NullString{String: skill.Id, Valid: true}
			}
		}
		if schedulesProvided {
			applyPrimaryCardSchedule(node, normalizedSchedules)
			if err := l.syncNodeMembersFromSchedules(row.Id, node, normalizedSchedules); err != nil {
				return nil, err
			}
		}
		if err := l.svcCtx.RequirementNodesModel.UpdateRuntimeFields(l.ctx, node); err != nil {
			return nil, err
		}
		if state.Status == types.LifecycleCardStatusDone || state.Status == types.LifecycleCardStatusSkipped {
			if actorID := l.currentLifecycleMemberUserID(); actorID != "" && l.svcCtx.DefaultDB != nil {
				if err := l.svcCtx.DefaultDB.Table("requirement_nodes").Where("id = ?", node.Id).Updates(map[string]any{
					"closed_by_user_id": actorID,
					"closed_at":         row.UpdatedAt,
					"updated_at":        row.UpdatedAt,
					"updated_by":        actorID,
				}).Error; err != nil {
					return nil, err
				}
			}
		}

	}
	// 节点状态变更后刷新可见节点，并同步到内存行
	if visibleNodeID := refreshCurrentVisibleNode(l.ctx, l.svcCtx, row.Id); visibleNodeID != "" {
		row.CurrentVisibleNodeId = sql.NullString{String: visibleNodeID, Valid: true}
	} else {
		row.CurrentVisibleNodeId = sql.NullString{}
	}

	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return nil, err
	}
	// 流程图「不需要此节点」走 PATCH skipped，这里会更新节点和 current_phase_code，
	// 但自动完成原先只挂在「完成节点 / 完成工作项 / 审查收口」。最后一个未完成节点
	// （常见是 UI）被跳过后，需求应变成 DONE，否则 status 会一直 in_progress。
	reversibleSkip := state.Status == types.LifecycleCardStatusSkipped && extra.developmentFlowFor(row).holdsCard(cardID)
	if cardStatusClosesRequirementNode(state.Status) && !reversibleSkip {
		l.autoCompleteRequirementWhenAllCardsDone(row.Id, row, extra)
	}
	// Reconcile members before building the response. Pool qualification is
	// evaluated from committed sources when a weekly batch starts.
	if req.Status != nil && node != nil && *req.Status != prevCard.Status {
		if err := syncMembersFromTasksDirect(l.svcCtx, l.ctx, row.Id, node.NodeCode, string(*req.Status)); err != nil {
			return nil, err
		}
	}
	out, err := l.buildRequirementFromID(row.Id)
	if err != nil {
		return nil, err
	}
	nodeEventType := "node.updated"
	if strings.TrimSpace(string(prevCard.Status)) != strings.TrimSpace(string(state.Status)) {
		nodeEventType = "node.status_changed"
	}
	if node != nil {
		if err := enqueueRequirementNodeStatusActivityEvent(l.ctx, l.svcCtx, row.Id, node.Id, node.Title, string(prevCard.Status), node.Status, row.UpdatedAt, ""); err != nil {
			return nil, err
		}
		if schedulesProvided {
			if err := enqueueActivityEvents(l.ctx, l.svcCtx, BuildScheduleActivityEvents(ActivityScheduleChangeInput{
				ObjectType: "requirement", ObjectID: row.Id,
				OldStartAt: oldPlannedStartAt, NewStartAt: node.PlannedStartAt,
				OldEndAt: oldPlannedEndAt, NewEndAt: node.PlannedEndAt,
				Actor: activityActorFromContext(l.ctx), OccurredAt: nonZeroActivityTime(row.UpdatedAt),
				OperationID: activityOperationID(l.ctx), Source: activitySourceFromContext(l.ctx),
			})); err != nil {
				return nil, err
			}
		}
	}
	l.publishRequirementNodeWebhookEventAfterCommitAsync(row, node, nodeEventType)
	l.publishRequirementWebhookEventAfterCommitAsync(*out, "requirement.updated")

	// 发送新模板通知
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		if err := run.sendRequirementStatusNotification(row, extra, cardID, prevCard, state); err != nil {
			logx.WithContext(run.ctx).Errorf("[lifecycle_api] send requirement status notification failed, err=%v", err)
		}
	})

	return out, nil
}

// sendRequirementStatusNotification 发送新模板的需求状态变更通知（interactive 卡片）
func (l *LifecycleAPILogic) sendRequirementStatusNotification(
	row *model.Requirements,
	extra lifecycleRequirementExtra,
	cardID string,
	prevCard, newCard types.LifecycleCardState,
) error {
	// 获取操作人信息
	actorUID := ""
	if v, ok := l.ctx.Value(ctxkey.UserIDKey).(string); ok {
		actorUID = strings.TrimSpace(v)
	}

	// 获取节点名称
	nodeName := cardNotifyLabel(cardID)

	// 获取负责人 ID（从节点）
	var assigneeID string
	if node, err := l.findRequirementNode(row.Id, cardID); err == nil && node != nil {
		nodeName = cardNotifyLabel(cardID, node)
		if node.AssigneeUserId.Valid {
			assigneeID = node.AssigneeUserId.String
		}
	}

	// 批量查询通知所需的全部用户，避免 N+1
	nc := l.buildNotifyContext(actorUID, assigneeID, extra.Members)

	// 格式化状态（纯文本，无 emoji）
	prevStatusPlain := larknotify.FormatCardStatusPlain(string(prevCard.Status))
	newStatusPlain := larknotify.FormatCardStatusPlain(string(newCard.Status))

	// 发送 post 消息（新模板）
	larknotify.SendLifecyclePushAsync(l.ctx, l.svcCtx.ConfPtr(), larknotify.LifecyclePush{
		TemplateType:     "requirement_status",
		PostTitle:        "🗂️ 协作卡片已更新",
		RequirementTitle: row.Title,
		RequirementNo:    row.RequirementNo,
		OperatorUserID:   nc.OperatorUserID,
		OperatorUsername: nc.OperatorUsername,
		NodeName:         nodeName,
		PrevStatus:       prevStatusPlain,
		NewStatus:        newStatusPlain,
		AssigneeUserID:   nc.AssigneeUserID,
		AssigneeDisplay:  nc.AssigneeUsername,
		UpdateTime:       larknotify.FormatUpdateTime(row.UpdatedAt),
		FollowerUserIDs:  nc.FollowerUserIDs,
		RequirementID:    row.Id,
		DMTargets:        nc.DMTargets,
		DMClient:         l.svcCtx.LarkOpenAPIClient,
	}, l.svcCtx.UsersModel)

	return nil
}

// buildFollowersDisplay 构建关注人展示文本
func (l *LifecycleAPILogic) buildFollowersDisplay(members []types.CreateLifecycleProjectMemberRoleGroup) string {
	if len(members) == 0 {
		return "未设置"
	}

	var allUserIDs []string
	for _, roleGroup := range members {
		allUserIDs = append(allUserIDs, roleGroup.Users...)
	}

	if len(allUserIDs) == 0 {
		return "未设置"
	}

	// 查询用户信息
	if l.svcCtx.UsersModel == nil {
		return "未设置"
	}

	users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, allUserIDs)
	if err != nil || len(users) == 0 {
		return "未设置"
	}

	// 拼接用户名
	var names []string
	for _, user := range users {
		if user != nil && strings.TrimSpace(user.Username) != "" {
			names = append(names, user.Username)
		}
	}

	if len(names) == 0 {
		return "未设置"
	}

	return strings.Join(names, "、")
}

// sendRequirementStatusNotificationSimple 发送简化版的新模板需求状态变更通知（用于需求创建、状态变更等场景）
func (l *LifecycleAPILogic) sendRequirementStatusNotificationSimple(
	row *model.Requirements,
	extra lifecycleRequirementExtra,
	titlePrefix, eventName, actionDesc string,
	prevStatus, newStatus string,
) error {
	// 获取操作人信息
	actorUID := ""
	if v, ok := l.ctx.Value(ctxkey.UserIDKey).(string); ok {
		actorUID = strings.TrimSpace(v)
	}

	// 获取负责人 ID（从 PM 用户）
	var assigneeID string
	if row.PmUserId.Valid {
		assigneeID = row.PmUserId.String
	}

	// 批量查询通知所需的全部用户，避免 N+1
	// 提交后的通知回调可能晚于 HTTP 响应，收件人查询需要独立的超时。
	lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 5*time.Second)
	defer cancel()
	lookup := *l
	lookup.ctx = lookupCtx
	nc := lookup.buildNotifyContext(actorUID, assigneeID, extra.Members)

	// 发送 post 消息（新模板）
	larknotify.SendLifecyclePushAsync(l.ctx, l.svcCtx.ConfPtr(), larknotify.LifecyclePush{
		TemplateType:     "requirement_status",
		PostTitle:        fmt.Sprintf("📋 %s", titlePrefix),
		RequirementTitle: row.Title,
		RequirementNo:    row.RequirementNo,
		OperatorUserID:   nc.OperatorUserID,
		OperatorUsername: nc.OperatorUsername,
		NodeName:         "需求整体",
		PrevStatus:       prevStatus,
		NewStatus:        newStatus,
		AssigneeUserID:   nc.AssigneeUserID,
		AssigneeDisplay:  nc.AssigneeUsername,
		UpdateTime:       larknotify.FormatUpdateTime(row.UpdatedAt),
		FollowerUserIDs:  nc.FollowerUserIDs,
		RequirementID:    row.Id,
		DMTargets:        nc.DMTargets,
		DMClient:         l.svcCtx.LarkOpenAPIClient,
	}, l.svcCtx.UsersModel)

	return nil
}

func hasLegacyCardSchedulePatch(req *types.LifecyclePatchRequirementCardRequest) bool {
	if req == nil {
		return false
	}
	return req.AssigneeUserID != nil || req.PlannedStartAt != nil || req.PlannedEndAt != nil || req.EstimateDays != nil
}

func (l *LifecycleAPILogic) normalizeCardSchedulesWriteRequests(items []types.LifecycleCardScheduleWriteRequest) ([]lifecycleNodeSchedule, error) {
	if items == nil {
		return nil, nil
	}
	resp := make([]lifecycleNodeSchedule, 0, len(items))
	for index, item := range items {
		assigneeUserID := strings.TrimSpace(item.AssigneeUserID)
		if assigneeUserID == "" {
			return nil, fmt.Errorf("schedules[%d].assigneeUserId is required", index)
		}
		normalized := lifecycleNodeSchedule{AssigneeUserID: assigneeUserID}
		if item.PlannedStartAt != nil {
			value := item.PlannedStartAt.String()
			if value != "" {
				if _, err := parseScheduleDateTime(fmt.Sprintf("schedules[%d].plannedStartAt", index), value); err != nil {
					return nil, err
				}
				normalized.PlannedStartAt = &value
			}
		}
		if item.PlannedEndAt != nil {
			value := item.PlannedEndAt.String()
			if value != "" {
				if _, err := parseScheduleDateTime(fmt.Sprintf("schedules[%d].plannedEndAt", index), value); err != nil {
					return nil, err
				}
				normalized.PlannedEndAt = &value
			}
		}
		if normalized.PlannedStartAt != nil && normalized.PlannedEndAt != nil {
			startAt, _ := parseScheduleDateTime("", *normalized.PlannedStartAt)
			endAt, _ := parseScheduleDateTime("", *normalized.PlannedEndAt)
			if endAt.Before(startAt) {
				return nil, fmt.Errorf("schedules[%d].plannedEndAt must be greater than or equal to plannedStartAt", index)
			}
		}
		if item.EstimateDays != nil {
			if *item.EstimateDays < 0 {
				return nil, fmt.Errorf("schedules[%d].estimateDays must be greater than or equal to 0", index)
			}
			value := *item.EstimateDays
			normalized.EstimateDays = &value
		}
		resp = append(resp, normalized)
	}
	return resp, nil
}

func (l *LifecycleAPILogic) normalizeLegacyCardSchedulePatch(req *types.LifecyclePatchRequirementCardRequest) ([]lifecycleNodeSchedule, error) {
	if req == nil {
		return nil, nil
	}
	assigneeUserID := ""
	if req.AssigneeUserID != nil {
		assigneeUserID = strings.TrimSpace(*req.AssigneeUserID)
	}
	var plannedStartAt *string
	if req.PlannedStartAt != nil {
		value := req.PlannedStartAt.String()
		if value != "" {
			if _, err := parseScheduleDateTime("plannedStartAt", value); err != nil {
				return nil, err
			}
			plannedStartAt = &value
		}
	}
	var plannedEndAt *string
	if req.PlannedEndAt != nil {
		value := req.PlannedEndAt.String()
		if value != "" {
			if _, err := parseScheduleDateTime("plannedEndAt", value); err != nil {
				return nil, err
			}
			plannedEndAt = &value
		}
	}
	if plannedStartAt != nil && plannedEndAt != nil {
		startAt, _ := parseScheduleDateTime("", *plannedStartAt)
		endAt, _ := parseScheduleDateTime("", *plannedEndAt)
		if endAt.Before(startAt) {
			return nil, fmt.Errorf("plannedEndAt must be greater than or equal to plannedStartAt")
		}
	}
	if assigneeUserID == "" && plannedStartAt == nil && plannedEndAt == nil && req.EstimateDays == nil {
		return []lifecycleNodeSchedule{}, nil
	}
	if assigneeUserID == "" {
		return nil, fmt.Errorf("assigneeUserId is required when updating schedule")
	}
	items := []types.LifecycleCardScheduleWriteRequest{{
		AssigneeUserID: assigneeUserID,
		PlannedStartAt: dateTimeInputPtr(plannedStartAt),
		PlannedEndAt:   dateTimeInputPtr(plannedEndAt),
		EstimateDays:   req.EstimateDays,
	}}
	return l.normalizeCardSchedulesWriteRequests(items)
}

func applyPrimaryCardSchedule(node *model.RequirementNodes, schedules []lifecycleNodeSchedule) {
	if node == nil {
		return
	}
	if len(schedules) == 0 {
		node.AssigneeUserId = sql.NullString{}
		node.PlannedStartAt = sql.NullTime{}
		node.PlannedEndAt = sql.NullTime{}
		node.EstimateDays = sql.NullString{}
		return
	}
	primary := schedules[0]
	if assigneeUserID := strings.TrimSpace(primary.AssigneeUserID); assigneeUserID != "" {
		node.AssigneeUserId = sql.NullString{String: assigneeUserID, Valid: true}
	} else {
		node.AssigneeUserId = sql.NullString{}
	}
	if primary.PlannedStartAt != nil && strings.TrimSpace(*primary.PlannedStartAt) != "" {
		if plannedStartAt, err := parseScheduleDateTime("plannedStartAt", *primary.PlannedStartAt); err == nil {
			node.PlannedStartAt = sql.NullTime{Time: plannedStartAt, Valid: true}
		}
	} else {
		node.PlannedStartAt = sql.NullTime{}
	}
	if primary.PlannedEndAt != nil && strings.TrimSpace(*primary.PlannedEndAt) != "" {
		if plannedEndAt, err := parseScheduleDateTime("plannedEndAt", *primary.PlannedEndAt); err == nil {
			node.PlannedEndAt = sql.NullTime{Time: plannedEndAt, Valid: true}
		}
	} else {
		node.PlannedEndAt = sql.NullTime{}
	}
	if primary.EstimateDays != nil {
		node.EstimateDays = sql.NullString{String: fmt.Sprintf("%.1f", *primary.EstimateDays), Valid: true}
	} else {
		node.EstimateDays = sql.NullString{}
	}
}

func (l *LifecycleAPILogic) RunRequirementCardSkill(requirementID, cardID string, req *types.LifecycleRunRequirementSkillRequest) (*types.LifecycleRunRequirementSkillResponse, error) {
	var out *types.LifecycleRunRequirementSkillResponse
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.runRequirementCardSkillInTx(requirementID, cardID, req)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *LifecycleAPILogic) runRequirementCardSkillInTx(requirementID, cardID string, req *types.LifecycleRunRequirementSkillRequest) (*types.LifecycleRunRequirementSkillResponse, error) {
	if strings.TrimSpace(req.SkillID) == "" {
		return nil, fmt.Errorf("skillId is required")
	}
	row, extra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	// 已完成/已终止不允许跑卡片 skill。
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}
	node, err := l.findRequirementNode(row.Id, cardID)
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, fmt.Errorf("card not found")
	}
	nodeExtraForAssignee := lifecycleNodeExtra{}
	if _, err := parseExtraBucket(node.Extra, &nodeExtraForAssignee); err != nil {
		return nil, err
	}
	currentUserID := l.currentLifecycleMemberUserID()
	assigneeUserID := currentUserID
	if assigneeUserID == "" {
		return nil, fmt.Errorf("permission denied")
	}
	if !scheduleContainsAssignee(nodeExtraForAssignee.Schedules, node, assigneeUserID) {
		return nil, fmt.Errorf("permission denied")
	}
	prevRunCard := extra.Cards[cardID]
	state := extra.Cards[cardID]
	state.Status = types.LifecycleCardStatusActive
	state.RunCompleted = false
	state.SelectedSkillID = &req.SkillID
	extra.Cards[cardID] = state
	row.CurrentPhaseCode = l.currentPhaseCodeForRequirement(row, extra.Cards)
	row.UpdatedAt = time.Now()
	if err := l.saveRequirementExtra(row, extra); err != nil {
		return nil, err
	}
	skill, err := l.resolveSkillRef(req.SkillID)
	if err != nil {
		return nil, err
	}
	nodeExtraState := lifecycleNodeExtra{}
	root, err := parseExtraBucket(node.Extra, &nodeExtraState)
	if err != nil {
		return nil, err
	}
	nodeText, err := writeExtraBucket(root, lifecycleNodeExtra{CardID: cardID, Series: nodeExtraState.Series, SelectedSkillID: &req.SkillID, SkillIDs: nodeExtraState.SkillIDs, SkillKeys: nodeExtraState.SkillKeys, RunCompleted: false, Schedules: nodeExtraState.Schedules})
	if err != nil {
		return nil, err
	}
	node.Extra = nodeText
	node.Status = string(types.LifecycleCardStatusActive)
	node.UpdatedAt = row.UpdatedAt
	ensureRequirementNodeLifecycleTimes(node, node.Status, row.UpdatedAt)
	if skill != nil {
		node.SkillId = sql.NullString{String: skill.Id, Valid: true}
	}
	if err := l.svcCtx.RequirementNodesModel.UpdateRuntimeFields(l.ctx, node); err != nil {
		return nil, err
	}
	var taskResp *types.LifecycleTask
	if l.svcCtx.RequirementTasksModel != nil {
		cardTrace, err := l.lifecycleTraceForTaskCreation(row.Id, extra, cardID)
		if err != nil {
			return nil, err
		}
		taskExtraText, err := writeExtraBucket(nil, lifecycleTaskExtra{
			CardID:          cardID,
			AssigneeUserID:  assigneeUserID,
			SkillIDs:        []string{req.SkillID},
			TraceID:         cardTrace.TraceID,
			TraceDocPath:    cardTrace.TraceDocPath,
			TraceDocsBranch: cardTrace.TraceDocsBranch,
			TraceStatus:     cardTrace.TraceStatus,
			TraceStatusText: cardTrace.TraceStatusText,
		})
		if err != nil {
			return nil, err
		}
		task := &model.RequirementTasks{
			Id:                uuid.New().String(),
			TaskNo:            fmt.Sprintf("TASK-%s-%s", time.Now().Format("20060102"), uuid.New().String()[:6]),
			RequirementId:     sql.NullString{String: row.Id, Valid: true},
			RequirementNodeId: sql.NullString{String: node.Id, Valid: true},
			TaskType:          "EXECUTE_SKILL",
			Prompt:            fmt.Sprintf("run skill %s for card %s", req.SkillID, cardID),
			InputPayload:      "{}",
			ResultSummary:     "{}",
			GeneratedMaterial: "[]",
			Status:            "running",
			TriggerSource:     "USER",
			StartedAt:         sql.NullTime{Time: row.UpdatedAt, Valid: true},
			CreatedAt:         row.UpdatedAt,
			UpdatedAt:         row.UpdatedAt,
			Extra:             taskExtraText,
		}
		if _, err := l.svcCtx.RequirementTasksModel.Insert(l.ctx, task); err != nil {
			return nil, err
		}
		if err := l.setTaskAssignee(task.Id, assigneeUserID); err != nil {
			return nil, err
		}
		if err := l.markNodeMemberRunning(row.Id, node, assigneeUserID); err != nil {
			return nil, err
		}
		mapped, err := l.buildTaskFromID(task.Id)
		if err != nil {
			return nil, err
		}
		taskResp = mapped
	}
	// 节点激活后刷新可见节点，并同步到内存行
	if visibleNodeID := refreshCurrentVisibleNode(l.ctx, l.svcCtx, row.Id); visibleNodeID != "" {
		row.CurrentVisibleNodeId = sql.NullString{String: visibleNodeID, Valid: true}
	} else {
		row.CurrentVisibleNodeId = sql.NullString{}
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return nil, err
	}
	requirement, err := l.buildRequirementFromID(row.Id)
	if err != nil {
		return nil, err
	}
	nodeEventType := "node.status_changed"
	if strings.TrimSpace(string(prevRunCard.Status)) == strings.TrimSpace(string(state.Status)) {
		nodeEventType = "node.updated"
	}
	var taskSnapshot *types.LifecycleTask
	scopeType, scopeID := "global", ""
	if taskResp != nil {
		taskCopy := cloneLifecycleTask(*taskResp)
		taskSnapshot = &taskCopy
		if row.ProjectId.Valid && strings.TrimSpace(row.ProjectId.String) != "" {
			scopeType = "project"
			scopeID = strings.TrimSpace(row.ProjectId.String)
		}
	}
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshot := cloneRequirementNode(node)
	requirementSnapshot := cloneLifecycleRequirement(*requirement)
	l.publishWebhookAfterCommitAsync("run requirement card skill", func(ctxSvc *svc.ServiceContext) error {
		if taskSnapshot != nil {
			if err := publishLifecycleTaskWebhookEventWithScope(context.Background(), ctxSvc, *taskSnapshot, "task.created", scopeType, scopeID); err != nil {
				return err
			}
		}
		if err := publishRequirementNodeWebhookEvent(context.Background(), ctxSvc, rowSnapshot, nodeSnapshot, nodeEventType); err != nil {
			return err
		}
		return publishRequirementWebhookEvent(context.Background(), ctxSvc, requirementSnapshot, "requirement.updated")
	})
	// 发送新模板通知（技能执行也使用卡片更新模板）
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		if err := run.sendRequirementStatusNotification(row, extra, cardID, prevRunCard, state); err != nil {
			logx.WithContext(run.ctx).Errorf("[lifecycle_api] send skill execution notification failed, err=%v", err)
		}
	})
	return &types.LifecycleRunRequirementSkillResponse{OK: true, Requirement: *requirement, Task: taskResp}, nil
}

// GetMyNodesWeekly 返回当前用户过去 7 天（含今天）每天完成的节点数。
// 来源：requirement_nodes（单人节点，assignee_user_id）+
//
//	requirement_node_members（多人节点，part_status=completed）
func (l *LifecycleAPILogic) GetMyNodesWeekly() (*types.MyNodesWeeklyResp, error) {
	userID := l.resolveActorUserID("")
	if userID == "" || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		empty := make([]types.MyNodesDayCount, 7)
		now := time.Now().UTC()
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -6)
		for i := range empty {
			empty[i] = types.MyNodesDayCount{Date: start.AddDate(0, 0, i).Format("2006-01-02"), Count: 0}
		}
		return &types.MyNodesWeeklyResp{Days: empty, WeekTotal: 0}, nil
	}

	now := time.Now().UTC()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	weekStart := todayStart.AddDate(0, 0, -6)

	const rawSQL = `
		SELECT t.completed_at::date AS day, count(*) AS cnt
		FROM (
			SELECT completed_at FROM requirement_nodes
			WHERE assignee_user_id = ?
			  AND status = 'done'
			  AND completed_at IS NOT NULL
			  AND completed_at >= ?
			  AND deleted_at IS NULL
			UNION ALL
			SELECT completed_at FROM requirement_node_members
			WHERE user_id = ?
			  AND part_status = 'completed'
			  AND completed_at IS NOT NULL
			  AND completed_at >= ?
			  AND deleted_at IS NULL
		) t
		GROUP BY day
		ORDER BY day
	`

	var rows []struct {
		Day time.Time `gorm:"column:day"`
		Cnt int64     `gorm:"column:cnt"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(rawSQL, userID, weekStart, userID, weekStart).
		Scan(&rows).Error; err != nil {
		return nil, err
	}

	countMap := make(map[string]int, len(rows))
	for _, row := range rows {
		countMap[row.Day.Format("2006-01-02")] = int(row.Cnt)
	}

	days := make([]types.MyNodesDayCount, 7)
	weekTotal := 0
	for i := range days {
		d := weekStart.AddDate(0, 0, i)
		key := d.Format("2006-01-02")
		count := countMap[key]
		days[i] = types.MyNodesDayCount{Date: key, Count: count}
		weekTotal += count
	}
	return &types.MyNodesWeeklyResp{Days: days, WeekTotal: weekTotal}, nil
}

// ListMyNodeCalendar 返回当前用户参与的需求节点（工作台日历专用，仅「我的」维度）。
func (l *LifecycleAPILogic) ListMyNodeCalendar() (*types.MyNodeCalendarResponse, error) {
	userID := l.currentLifecycleMemberUserID()
	if userID == "" || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return &types.MyNodeCalendarResponse{List: []types.MyNodeCalendarItem{}}, nil
	}

	// 仅拉取「用户在该需求下以某角色参与，且存在同 role_id 的节点」的需求；具体节点在 Go 层再按指派过滤。
	const requirementIDsSQL = `
		SELECT DISTINCT ph.requirement_id
		FROM requirement_nodes n
		INNER JOIN requirement_phases ph ON ph.id = n.requirement_phase_id AND ph.deleted_at IS NULL
		INNER JOIN requirements r ON r.id = ph.requirement_id AND r.deleted_at IS NULL
		INNER JOIN requirement_participants rp ON rp.requirement_id = r.id
			AND rp.user_id = ? AND rp.deleted_at IS NULL
		WHERE n.deleted_at IS NULL
		  AND r.status <> 'TERMINATED'
	`
	var requirementIDs []string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(requirementIDsSQL, userID).Scan(&requirementIDs).Error; err != nil {
		return nil, err
	}
	if len(requirementIDs) == 0 {
		return &types.MyNodeCalendarResponse{List: []types.MyNodeCalendarItem{}}, nil
	}

	rows := make([]*model.Requirements, 0, len(requirementIDs))
	for _, id := range requirementIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, id)
		if err != nil {
			if err == model.ErrNotFound {
				continue
			}
			return nil, err
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return &types.MyNodeCalendarResponse{List: []types.MyNodeCalendarItem{}}, nil
	}

	batch, err := l.loadRequirementBatchData(rows)
	if err != nil {
		return nil, err
	}

	items := make([]types.MyNodeCalendarItem, 0)
	for _, row := range rows {
		if row == nil {
			continue
		}
		items = append(items, collectMyNodeCalendarItemsForRequirement(userID, row, batch)...)
	}
	return &types.MyNodeCalendarResponse{List: items}, nil
}

func myNodePlannedRange(userID string, node *model.RequirementNodes, nodeExtra lifecycleNodeExtra, memberUserIDs []string) (*int64, *int64) {
	userID = strings.TrimSpace(userID)
	nodeStart := nullableTimeToUnixTimestamp(node.PlannedStartAt.Time, node.PlannedStartAt.Valid)
	nodeEnd := nullableTimeToUnixTimestamp(node.PlannedEndAt.Time, node.PlannedEndAt.Valid)

	hasSchedules := len(nodeExtra.Schedules) > 0
	for _, schedule := range nodeExtra.Schedules {
		if strings.TrimSpace(schedule.AssigneeUserID) != userID {
			continue
		}
		var startMs, endMs *int64
		if schedule.PlannedStartAt != nil && strings.TrimSpace(*schedule.PlannedStartAt) != "" {
			if t, err := parseScheduleDateTime("", *schedule.PlannedStartAt); err == nil {
				ms := t.UnixMilli()
				startMs = &ms
			}
		}
		if schedule.PlannedEndAt != nil && strings.TrimSpace(*schedule.PlannedEndAt) != "" {
			if t, err := parseScheduleDateTime("", *schedule.PlannedEndAt); err == nil {
				ms := t.UnixMilli()
				endMs = &ms
			}
		}
		if startMs != nil && endMs != nil {
			return startMs, endMs
		}
	}
	if hasSchedules {
		return nil, nil
	}
	if node != nil && node.AssigneeUserId.Valid && strings.TrimSpace(node.AssigneeUserId.String) == userID {
		if nodeStart != nil && nodeEnd != nil {
			return nodeStart, nodeEnd
		}
	}
	for _, memberID := range memberUserIDs {
		if strings.TrimSpace(memberID) == userID && nodeStart != nil && nodeEnd != nil {
			return nodeStart, nodeEnd
		}
	}
	return nil, nil
}

// autoCreateWorkItems 需求创建时自动为成员创建工作项
// 根据成员角色匹配节点，为每个人员创建对应的 work_item
func (l *LifecycleAPILogic) autoCreateWorkItems(requirementID string, members []types.CreateLifecycleProjectMemberRoleGroup, openNodesOnly ...bool) ([]*model.WorkItems, error) {
	if l.svcCtx.WorkItemsModel == nil {
		return nil, nil
	}

	// 1. 查询需求的所有节点
	nodes, err := l.svcCtx.RequirementNodesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, fmt.Errorf("failed to query requirement nodes: %w", err)
	}
	if len(nodes) == 0 {
		return nil, nil
	}

	// 2. 构建 roleID -> roleKey 映射（用于后续匹配）
	roleKeyToID := make(map[string]string)
	hasRuleNodes := false
	for _, n := range nodes {
		if n != nil && n.DefaultTaskRules.Valid && strings.TrimSpace(n.DefaultTaskRules.String) != "null" {
			hasRuleNodes = true
			break
		}
	}
	for _, memberGroup := range members {
		if memberGroup.RoleKey == "" || len(memberGroup.Users) == 0 {
			continue
		}
		// 如果还没解析过这个 roleKey，查询一次
		if _, exists := roleKeyToID[memberGroup.RoleKey]; !exists {
			role, err := l.svcCtx.RolesModel.FindOneByRoleKey(l.ctx, memberGroup.RoleKey)
			if err != nil {
				if hasRuleNodes {
					return nil, fmt.Errorf("resolve default task role %s: %w", memberGroup.RoleKey, err)
				}
				logx.WithContext(l.ctx).Infof("autoCreateWorkItems: role %s not found, skipping", memberGroup.RoleKey)
				continue
			}
			roleKeyToID[memberGroup.RoleKey] = role.Id
		}
	}

	// 3. 遍历节点，为匹配的成员创建 work_item
	createdWorkItems := make([]*model.WorkItems, 0)
	for _, node := range nodes {
		if node == nil || node.RoleId == "" {
			continue
		}
		// 跳过不需生成子任务的节点
		if node.SkipTaskGeneration {
			continue
		}
		if len(openNodesOnly) > 0 && openNodesOnly[0] && isNodeTerminal(node.Status) {
			continue
		}

		rules, err := templaterules.Parse(json.RawMessage(node.DefaultTaskRules.String))
		if err != nil {
			return nil, err
		}
		ruleMode := rules != nil
		if !ruleMode {
			rules = []templaterules.Rule{{RoleID: node.RoleId, Title: node.Title}}
		}
		for _, rule := range rules {
			reviewAssigneeChosen := false
			// 找到匹配的成员组
			for _, memberGroup := range members {
				roleID, exists := roleKeyToID[memberGroup.RoleKey]
				if !exists || roleID != rule.RoleID {
					continue
				}

				// 为该角色组的每个用户创建 work_item；外审（task_sub_type=review）只给第一个成员建一条
				for _, userID := range memberGroup.Users {
					userID = strings.TrimSpace(userID)
					if userID == "" {
						continue
					}
					if isReviewTaskSubType(rule.TaskSubType) {
						if reviewAssigneeChosen {
							break
						}
						reviewAssigneeChosen = true
					}

					wiID := generateDeterministicUUID(node.Id, userID)
					if ruleMode {
						wiID = templaterules.TaskID(node.Id, rule.RuleKey, userID)
						existing, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
						if err != nil && !errors.Is(err, model.ErrNotFound) {
							return nil, err
						}
						if existing != nil {
							continue
						}
					} else {
						existing, _ := l.svcCtx.WorkItemsModel.FindByNodeAndAssignee(l.ctx, node.Id, userID)
						if existing != nil {
							continue
						}
					}
					now := time.Now()

					// 创建 work_item
					wi := &model.WorkItems{
						Id:                wiID,
						RequirementId:     requirementID,
						RequirementNodeId: node.Id,
						WorkItemType:      "requirement",
						Title:             rule.Title,
						TaskKind:          sql.NullString{String: rule.TaskKind, Valid: ruleMode},
						TaskSubType:       sql.NullString{String: rule.TaskSubType, Valid: ruleMode && rule.TaskSubType != ""},
						SourceTaskRuleKey: sql.NullString{String: rule.RuleKey, Valid: ruleMode},
						AssigneeUserId:    sql.NullString{String: userID, Valid: true},
						Status:            "pending",
						ReleaseTag:        resolveWorkItemReleaseTagForAssignee(l.ctx, l.svcCtx, node.Title, userID),
						Extra:             "{}",
						CreatedAt:         now,
						UpdatedAt:         now,
					}

					result, err := l.svcCtx.WorkItemsModel.Insert(l.ctx, wi)
					if err != nil {
						if ruleMode {
							return nil, fmt.Errorf("create default task: %w", err)
						}
						logx.WithContext(l.ctx).Errorf("autoCreateWorkItems: failed to create work_item for node %s user %s: %v", node.Id, userID, err)
						continue
					}
					if ruleMode {
						count, err := result.RowsAffected()
						if err != nil {
							return nil, err
						}
						if count == 0 {
							continue
						}
					}
					if err := l.associateTaskWorkflow(wi.Id, rule); err != nil {
						return nil, err
					}
					workItemService := NewWorkItemService(l.ctx, l.svcCtx)
					workItemService.afterCommit = l.afterCommit
					workItemService.webhookInTransaction = true
					if _, err := workItemService.ensureQualityReviewWorkItemForSourceInTx(wi); err != nil {
						return nil, err
					}
					// The requirement creation transaction is still open here. Insert
					// the WorkItem created event into the same outbox transaction instead
					// of scheduling an after-commit goroutine.
					if err := publishWorkItemWebhookEvent(l.ctx, l.svcCtx, wi, workItemWebhookContext{
						EventType: "work_item.created",
					}); err != nil {
						return nil, fmt.Errorf("failed to queue work_item.created for %s: %w", wi.Id, err)
					}
					if err := workItemService.enqueueTaskProgressPatch(wi, []string{"STATUS"}); err != nil {
						return nil, fmt.Errorf("failed to queue initial TaskProgress calculation for %s: %w", wi.Id, err)
					}
					createdWorkItems = append(createdWorkItems, wi)
				}
				if isReviewTaskSubType(rule.TaskSubType) && reviewAssigneeChosen {
					break
				}
			}
		}

	}
	return createdWorkItems, nil
}

// extractRoleKeysFromMembers 从 members 数组中提取所有 roleKey（包括 users 为空的）
func extractRoleKeysFromMembers(members []types.CreateLifecycleProjectMemberRoleGroup) []string {
	keys := make([]string, 0, len(members))
	for _, m := range members {
		rk := strings.TrimSpace(m.RoleKey)
		if rk != "" {
			keys = append(keys, rk)
		}
	}
	return keys
}

// computeRoleKeyDiff 对比旧/新 roleKey 集合，返回新增和删除的
func computeRoleKeyDiff(oldKeys, newKeys []string) (added, removed []string) {
	oldSet := make(map[string]bool, len(oldKeys))
	for _, k := range oldKeys {
		k = strings.TrimSpace(k)
		if k != "" {
			oldSet[strings.ToUpper(k)] = true
		}
	}
	newSet := make(map[string]bool, len(newKeys))
	for _, k := range newKeys {
		k = strings.TrimSpace(k)
		if k != "" {
			newSet[strings.ToUpper(k)] = true
		}
	}
	for k := range newSet {
		if !oldSet[k] {
			added = append(added, k)
		}
	}
	for k := range oldSet {
		if !newSet[k] {
			removed = append(removed, k)
		}
	}
	return
}

// alignNodesWithEnabledRolesOnCreate 创建需求（含批量导入）收尾时，把未启用角色的节点
// 对齐为 skipped，并重算 current_phase_code。
//
// 做法刻意不另写一套规则：把"该需求节点表里出现过的全部角色"当作旧集合、enabledRoleKeys
// 当作新集合，调用改成员路径同一个 syncNodeStatusByEnabledRoles——未启用角色走 removed
// 分支置 skipped（含保护检查与 extra cards 同步），规则只有一份，不会再出现两条入口口径分裂。
//
// 指针重算必须重读库：sync 内部的 updateCardStatusInExtra 是独立读改写，内存里的 row/extra
// 在它跑完后已经过期，拿旧值算指针会把刚对齐的结果又算错。
func (l *LifecycleAPILogic) alignNodesWithEnabledRolesOnCreate(row *model.Requirements, enabledRoleKeys []string) {
	if row == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.RequirementsModel == nil {
		return
	}
	var allRoleKeys []string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT DISTINCT r.role_key
		FROM requirement_nodes rn
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE rn.requirement_id = ? AND rn.deleted_at IS NULL
	`, row.Id).Scan(&allRoleKeys).Error; err != nil {
		logx.WithContext(l.ctx).Errorf("alignNodesWithEnabledRolesOnCreate: query role keys failed: %v", err)
		return
	}
	if len(allRoleKeys) > 0 {
		l.syncNodeStatusByEnabledRoles(row.Id, allRoleKeys, enabledRoleKeys, nil)
	}
	l.syncRuleNodeStatusByEnabledRoles(row.Id, enabledRoleKeys, nil)

	fresh, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, row.Id)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("alignNodesWithEnabledRolesOnCreate: reload requirement failed: %v", err)
		return
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(fresh.Extra, &extra); err != nil {
		return
	}
	newCode := l.currentPhaseCodeForRequirement(fresh, extra.Cards)
	if newCode != "" && newCode != fresh.CurrentPhaseCode {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(
			"UPDATE requirements SET current_phase_code = ?, updated_at = ? WHERE id = ?",
			newCode, time.Now().UTC(), row.Id,
		).Error; err != nil {
			logx.WithContext(l.ctx).Errorf("alignNodesWithEnabledRolesOnCreate: update phase code failed: %v", err)
			return
		}
	}
	// 调用方后续还会用内存里的 row 组装返回值，把对齐结果带回去。
	row.CurrentPhaseCode = newCode
	row.Extra = fresh.Extra
}

// syncNodeStatusByEnabledRoles 根据 enabledRoleKeys 的变化联动节点 status
// - 新增角色：对应节点从 skipped → pending
// - 删除角色：对应节点从 pending/active → skipped（受产物+状态保护）
func (l *LifecycleAPILogic) syncNodeStatusByEnabledRoles(requirementID string, oldKeys, newKeys []string, flow *lifecycleDevelopmentFlow) {
	added, removed := computeRoleKeyDiff(oldKeys, newKeys)
	if len(added) == 0 && len(removed) == 0 {
		return
	}
	if l.svcCtx.DefaultDB == nil || l.svcCtx.RequirementNodesModel == nil {
		return
	}

	now := time.Now().UTC()

	// 先查该需求下所有节点，构建 roleKey → node 映射
	type nodeRow struct {
		NodeID   string `db:"node_id"`
		RoleKey  string `db:"role_key"`
		Status   string `db:"status"`
		NodeCode string `db:"node_code"`
	}
	var allNodes []nodeRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT rn.id as node_id, r.role_key, rn.status, rn.node_code
		FROM requirement_nodes rn
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE rn.requirement_id = ? AND rn.deleted_at IS NULL
          AND (rn.default_task_rules IS NULL OR rn.default_task_rules = 'null'::jsonb)
	`, requirementID).Scan(&allNodes).Error
	if err != nil {
		logx.WithContext(l.ctx).Errorf("syncNodeStatusByEnabledRoles: query nodes failed: %v", err)
		return
	}

	// 构建 roleKey → nodes 映射
	nodesByRole := make(map[string][]nodeRow)
	for _, n := range allNodes {
		rk := strings.ToUpper(strings.TrimSpace(n.RoleKey))
		nodesByRole[rk] = append(nodesByRole[rk], n)
	}

	// 处理新增角色：节点从 skipped → pending
	for _, roleKey := range added {
		for _, node := range nodesByRole[roleKey] {
			if strings.ToLower(node.Status) == "skipped" && !flow.holdsCard(node.NodeCode) {
				_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(
					"UPDATE requirement_nodes SET status = 'pending', updated_at = ? WHERE id = ?",
					now, node.NodeID,
				)
				// 同步更新 cards extra 中的 status
				l.updateCardStatusInExtra(requirementID, node.NodeCode, "pending")
				logx.WithContext(l.ctx).Infof("syncNodeStatusByEnabledRoles: req=%s role=%s node=%s skipped→pending",
					requirementID, roleKey, node.NodeCode)
			}
		}
	}

	// 处理删除角色：节点从 pending/active → skipped（受保护检查）
	for _, roleKey := range removed {
		for _, node := range nodesByRole[roleKey] {
			status := strings.ToLower(node.Status)
			if status == "pending" || status == "active" {
				// 检查是否有产物或任务进行中
				protected, err := l.isNodeProtectedForSkip(requirementID, node.NodeID)
				if err != nil {
					logx.WithContext(l.ctx).Errorf("syncNodeStatusByEnabledRoles: check protect failed: %v", err)
					continue
				}
				if protected {
					logx.WithContext(l.ctx).Infof("syncNodeStatusByEnabledRoles: req=%s role=%s node=%s protected, skip",
						requirementID, roleKey, node.NodeCode)
					continue
				}
				_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(
					"UPDATE requirement_nodes SET status = 'skipped', updated_at = ? WHERE id = ?",
					now, node.NodeID,
				)
				l.updateCardStatusInExtra(requirementID, node.NodeCode, "skipped")
				logx.WithContext(l.ctx).Infof("syncNodeStatusByEnabledRoles: req=%s role=%s node=%s %s→skipped",
					requirementID, roleKey, node.NodeCode, status)
			}
		}
	}
}

// syncRuleNodeStatusByEnabledRoles keeps a template node active while any of
// its owner or default-task roles is enabled.
func (l *LifecycleAPILogic) syncRuleNodeStatusByEnabledRoles(requirementID string, enabledRoleKeys []string, flow *lifecycleDevelopmentFlow) {
	if l.svcCtx.DefaultDB == nil {
		return
	}
	var nodes []model.RequirementNodes
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id,node_code,status,role_id,default_task_rules,skip_task_generation
		FROM requirement_nodes
		WHERE requirement_id = ? AND deleted_at IS NULL AND jsonb_typeof(default_task_rules) = 'array'
	`, requirementID).Scan(&nodes).Error; err != nil {
		logx.WithContext(l.ctx).Errorf("syncRuleNodeStatusByEnabledRoles: query nodes failed: %v", err)
		return
	}
	rows := make([]*model.RequirementNodes, 0, len(nodes))
	for i := range nodes {
		rows = append(rows, &nodes[i])
	}
	roleIDs := requirementNodeRoleIDs(rows)
	roleKeys := loadRoleKeysByID(l.ctx, l.svcCtx.DefaultDB, roleIDs)
	if len(roleIDs) > 0 && len(roleKeys) == 0 {
		return
	}
	active := make(map[string]bool, len(enabledRoleKeys))
	for _, key := range enabledRoleKeys {
		active[normalizeRoleKey(key)] = true
	}
	for i := range nodes {
		node := &nodes[i]
		if node.SkipTaskGeneration {
			continue
		}
		visible := ShouldShowFlowCardByRoleKeys(false, requirementNodeRoleKeys(node, roleKeys), active)
		status := strings.ToLower(strings.TrimSpace(node.Status))
		next := ""
		if visible && status == "skipped" && !flow.holdsCard(node.NodeCode) {
			next = "pending"
		} else if !visible && (status == "pending" || status == "active") {
			protected, err := l.isNodeProtectedForSkip(requirementID, node.Id)
			if err != nil {
				logx.WithContext(l.ctx).Errorf("syncRuleNodeStatusByEnabledRoles: check protection failed: %v", err)
				continue
			}
			if !protected {
				next = "skipped"
			}
		}
		if next == "" {
			continue
		}
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(
			"UPDATE requirement_nodes SET status = ?, updated_at = ? WHERE id = ?", next, time.Now().UTC(), node.Id,
		).Error; err != nil {
			logx.WithContext(l.ctx).Errorf("syncRuleNodeStatusByEnabledRoles: update node failed: %v", err)
			continue
		}
		l.updateCardStatusInExtra(requirementID, node.NodeCode, next)
	}
}

// isNodeProtectedForSkip 检查节点是否受保护（有产物或任务进行中/已完成）
func (l *LifecycleAPILogic) isNodeProtectedForSkip(requirementID, nodeID string) (bool, error) {
	if l.svcCtx.DefaultDB == nil {
		return false, nil
	}
	// 查 task_artifacts 是否有未删除的产物
	var artifactCount int64
	err := l.svcCtx.DefaultDB.Table("task_artifacts").
		Where("requirement_node_id = ? AND deleted_at IS NULL AND status = 'ACTIVE'", nodeID).
		Count(&artifactCount).Error
	if err != nil {
		return false, err
	}
	if artifactCount > 0 {
		return true, nil
	}
	// 查 requirement_assets 是否有未删除的产物
	var assetCount int64
	err = l.svcCtx.DefaultDB.Table("requirement_assets").
		Where("requirement_node_id = ? AND deleted_at IS NULL", nodeID).
		Count(&assetCount).Error
	if err != nil {
		return false, err
	}
	if assetCount > 0 {
		return true, nil
	}
	// 查 work_items 是否有进行中或已完成的任务
	var activeWorkItems int64
	err = l.svcCtx.DefaultDB.Table("work_items").
		Where("requirement_node_id = ? AND deleted_at IS NULL AND status IN ('active','success','completed')", nodeID).
		Count(&activeWorkItems).Error
	if err != nil {
		return false, err
	}
	if activeWorkItems > 0 {
		return true, nil
	}
	return false, nil
}

// updateCardStatusInExtra 更新 extra 中对应 card 的 status
func (l *LifecycleAPILogic) updateCardStatusInExtra(requirementID, nodeCode, status string) {
	if l.svcCtx.RequirementsModel == nil || l.svcCtx.DefaultDB == nil {
		return
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil {
		return
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return
	}
	if extra.Cards == nil {
		return
	}
	card, ok := extra.Cards[nodeCode]
	if !ok {
		return
	}
	card.Status = types.LifecycleCardStatus(status)
	card.StatusText = lifecycleCardStatusText(card.Status)
	extra.Cards[nodeCode] = card
	full, err := writeExtraBucket(nil, extra)
	if err != nil {
		return
	}
	// 直接 raw SQL 更新 extra 列
	_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(
		"UPDATE requirements SET extra = ? WHERE id = ?", full, requirementID,
	)
}

// reconcileRequirementCardStatusesFromNodes 以节点表（真相源）校准内存 extra.Cards 的
// 状态字段（T45）。只动 Status/StatusText，Title/SortOrder/RunCompleted 等其余 card 字段
// 一律保留——Cards 是节点状态的缓存快照，状态以节点表为准，元数据以 extra 为准。
// 失败只记日志不中断：校准是自愈手段，不能反过来拖垮改成员主流程。
func (l *LifecycleAPILogic) reconcileRequirementCardStatusesFromNodes(requirementID string, extra *lifecycleRequirementExtra) {
	if l.svcCtx.DefaultDB == nil || extra == nil || extra.Cards == nil {
		return
	}
	type nodeStatusRow struct {
		NodeCode string `db:"node_code"`
		Status   string `db:"status"`
	}
	var rows []nodeStatusRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(
		"SELECT node_code, status FROM requirement_nodes WHERE requirement_id = ? AND deleted_at IS NULL",
		requirementID,
	).Scan(&rows).Error; err != nil {
		logx.WithContext(l.ctx).Errorf("reconcileRequirementCardStatusesFromNodes: query nodes failed: %v", err)
		return
	}
	nodeStatuses := make(map[string]string, len(rows))
	for _, n := range rows {
		nodeStatuses[n.NodeCode] = n.Status
	}
	mergeLifecycleNodeStatusesIntoCards(extra.Cards, nodeStatuses)
}

// mergeLifecycleNodeStatusesIntoCards 用节点状态校准 cards 的状态字段（纯函数，便于单测）。
// 词表对齐沿用 updateCardStatusInExtra 的直接小写强转口径（lifecycle_detail.go 同口径）。
func mergeLifecycleNodeStatusesIntoCards(cards map[string]types.LifecycleCardState, nodeStatuses map[string]string) {
	for nodeCode, status := range nodeStatuses {
		card, ok := cards[nodeCode]
		if !ok {
			continue
		}
		next := types.LifecycleCardStatus(strings.ToLower(strings.TrimSpace(status)))
		if next == "" || card.Status == next {
			continue
		}
		card.Status = next
		card.StatusText = lifecycleCardStatusText(next)
		cards[nodeCode] = card
	}
}

// getRemovedRoleKeyIfAllNodesSkipped 检查该角色是否所有节点都 skipped，是则返回 roleKey
func (l *LifecycleAPILogic) getRemovedRoleKeyIfAllNodesSkipped(requirementID string, extra lifecycleRequirementExtra, skippedNode *model.RequirementNodes) string {
	if l.svcCtx.DefaultDB == nil {
		return ""
	}
	roleID := skippedNode.RoleId
	if roleID == "" {
		return ""
	}

	type nodeStatusRow struct {
		NodeCode string `db:"node_code"`
		Status   string `db:"status"`
	}
	var nodes []nodeStatusRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT rn.node_code, rn.status
		FROM requirement_nodes rn
		WHERE rn.requirement_id = ? AND rn.role_id = ? AND rn.deleted_at IS NULL
	`, requirementID, roleID).Scan(&nodes).Error
	if err != nil || len(nodes) == 0 {
		return ""
	}

	for _, n := range nodes {
		if strings.ToLower(strings.TrimSpace(n.Status)) != "skipped" {
			return ""
		}
	}

	if l.svcCtx.RolesModel != nil {
		role, err := l.svcCtx.RolesModel.FindOne(l.ctx, roleID)
		if err == nil && role != nil {
			return role.RoleKey
		}
	}
	return ""
}

// removeRoleFromExtra 从 extra 中移除指定角色
func (l *LifecycleAPILogic) removeRoleFromExtra(extra lifecycleRequirementExtra, roleKey string) lifecycleRequirementExtra {
	rkUpper := strings.ToUpper(strings.TrimSpace(roleKey))
	newMembers := make([]types.CreateLifecycleProjectMemberRoleGroup, 0)
	for _, m := range extra.Members {
		if strings.ToUpper(strings.TrimSpace(m.RoleKey)) != rkUpper {
			newMembers = append(newMembers, m)
		}
	}
	extra.Members = newMembers

	newEnabledKeys := make([]string, 0)
	for _, k := range extra.EnabledRoleKeys {
		if strings.ToUpper(strings.TrimSpace(k)) != rkUpper {
			newEnabledKeys = append(newEnabledKeys, k)
		}
	}
	extra.EnabledRoleKeys = newEnabledKeys
	return extra
}

func isOnlyRequirementSitesPatch(req *types.LifecyclePatchRequirementRequest) bool {
	if req == nil || req.InfoReviewSites == nil {
		return false
	}
	remaining := *req
	remaining.InfoReviewSites = nil
	return reflect.DeepEqual(remaining, types.LifecyclePatchRequirementRequest{})
}

func hasRequirementInfoFieldsPatch(req *types.LifecyclePatchRequirementRequest) bool {
	return req != nil && (req.InfoReviewRequirementType != nil || req.InfoReviewComplexity != nil || req.InfoReviewClientTypes != nil)
}

func isOnlyRequirementInfoFieldsPatch(req *types.LifecyclePatchRequirementRequest) bool {
	if !hasRequirementInfoFieldsPatch(req) {
		return false
	}
	remaining := *req
	remaining.InfoReviewRequirementType = nil
	remaining.InfoReviewComplexity = nil
	remaining.InfoReviewClientTypes = nil
	return reflect.DeepEqual(remaining, types.LifecyclePatchRequirementRequest{})
}
