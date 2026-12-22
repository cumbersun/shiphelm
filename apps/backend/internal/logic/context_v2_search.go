package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
	contextsearch "gateai_aicp/packages/context-search"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

type contextV2SearchLane interface {
	Name() string
	Search(context.Context, *contextV2SearchPlan, string, int) ([]contextV2Candidate, error)
}

func (l *ContextV2Logic) Search(req *types.ContextV2SearchRequest) (*types.ContextV2SearchResponse, error) {
	if err := l.ensureEnabled(); err != nil {
		return nil, err
	}
	normalized, err := normalizeContextV2SearchRequest(req)
	if err != nil {
		return nil, err
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	lanes := l.contextV2SearchLanes()
	if len(lanes) == 0 {
		return nil, ErrContextV2SearchNotReady
	}
	laneNames := make([]string, 0, len(lanes))
	for _, lane := range lanes {
		laneNames = append(laneNames, lane.Name())
	}
	exactEnabled := l.svcCtx.Conf().ContextMCP.ExactStrategyEnabled
	queryHash, err := contextV2SearchQueryHash(normalized, laneNames, exactEnabled)
	if err != nil {
		return nil, err
	}
	plan := &contextV2SearchPlan{Request: normalized, UserID: userID, QueryHash: queryHash, ExactEnabled: exactEnabled}
	if normalized.Cursor != "" {
		if err := l.applyContextV2SearchCursor(plan); err != nil {
			return nil, err
		}
	}
	timeout := time.Duration(l.svcCtx.ConfPtr().ContextV2QueryTimeoutSeconds()) * time.Second
	queryCtx, cancel := context.WithTimeout(l.ctx, timeout)
	defer cancel()
	if l.svcCtx.Conf().ContextMCP.PostgresLaneEnabled && normalized.Assignee != "" {
		if err := l.contextV2ResolvePostgresAssignee(queryCtx, plan); err != nil {
			if errors.Is(err, ErrAgentValidation) {
				return nil, err
			}
			return nil, fmt.Errorf("%w: assignee resolver (%T)", ErrContextSourceUnavailable, err)
		}
	}
	requirementIDs, requirementSet, err := l.contextV2ScopeRequirements(queryCtx, normalized.Scope)
	if err != nil {
		if errors.Is(err, ErrContextObjectNotFoundOrForbidden) || errors.Is(err, ErrAgentResponseTooLarge) || errors.Is(err, ErrAgentValidation) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: scope resolver (%T)", ErrContextSourceUnavailable, err)
	}
	plan.RequirementIDs, plan.RequirementSet = requirementIDs, requirementSet

	fetch := l.svcCtx.ConfPtr().ContextV2PerLaneOverfetch()
	if wanted := normalized.Limit * 5; fetch < wanted {
		fetch = wanted
	}
	if fetch > 100 {
		fetch = 100
	}
	queries := append([]string{normalized.Query}, normalized.QueryVariants...)
	merged := make(map[string]*contextV2Candidate)
	for _, query := range queries {
		for _, lane := range lanes {
			candidates, laneErr := lane.Search(queryCtx, plan, query, fetch)
			if laneErr != nil {
				return nil, fmt.Errorf("%w: %s lane (%T)", ErrContextSourceUnavailable, lane.Name(), laneErr)
			}
			seenInLane := make(map[string]struct{}, len(candidates))
			for index := range candidates {
				candidate := candidates[index]
				if candidate.LocalRank <= 0 {
					candidate.LocalRank = index + 1
				}
				if !contextV2CandidateMatchesPlan(candidate, plan) || strings.TrimSpace(candidate.Content) == "" {
					continue
				}
				// query_variants may improve recall, but they must never bypass the
				// primary query's structured-identifier truth check.
				if plan.ExactEnabled && !contextV2CandidateMatchesHardExact(candidate, normalized.Query) {
					continue
				}
				if plan.ExactEnabled {
					candidate.MatchTier = contextV2CandidateMatchTier(candidate, normalized.Query)
				}
				key := candidate.PublicObjectType + "\x00" + candidate.PublicObjectID
				// A lane may return many body chunks for one public object. Only the
				// best-ranked chunk is one RRF vote for this query/lane pair.
				if _, duplicate := seenInLane[key]; duplicate {
					continue
				}
				seenInLane[key] = struct{}{}
				candidate.RRFScore = 1.0 / (contextV2RRFK + float64(candidate.LocalRank))
				if current, ok := merged[key]; ok {
					score := current.RRFScore + candidate.RRFScore
					if candidate.MatchTier > current.MatchTier ||
						(candidate.MatchTier == current.MatchTier && candidate.LocalRank < current.LocalRank) {
						*current = candidate
					}
					current.RRFScore = score
					continue
				}
				copy := candidate
				merged[key] = &copy
			}
		}
	}
	ordered := make([]contextV2Candidate, 0, len(merged))
	for _, candidate := range merged {
		ordered = append(ordered, *candidate)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		return contextV2CandidateRanksBefore(ordered[i], ordered[j])
	})
	start := 0
	if plan.LastRankKey != "" {
		for start < len(ordered) && !contextV2RankAfter(ordered[start], plan.LastMatchTier, plan.LastRankScore, plan.LastRankKey) {
			start++
		}
	}
	end := start + normalized.Limit
	if end > len(ordered) {
		end = len(ordered)
	}
	hits := make([]types.ContextV2SearchHit, 0, end-start)
	for index := start; index < end; index++ {
		candidate := ordered[index]
		hit, buildErr := l.contextV2SearchHit(candidate, queries, normalized.Scope)
		if buildErr != nil {
			return nil, buildErr
		}
		hits = append(hits, hit)
	}
	l.fillContextV2HitNos(hits)
	result := &types.ContextV2SearchResponse{Hits: hits}
	if end < len(ordered) {
		next, cursorErr := l.newContextV2SearchCursor(plan, ordered[end-1])
		if cursorErr != nil {
			return nil, cursorErr
		}
		result.NextCursor = &next
	}
	logx.WithContext(l.ctx).Infof(
		"[context_v2] search completed lanes=%q object_types=%q source_count=%d hit_count=%d",
		strings.Join(laneNames, ","), strings.Join(normalized.ObjectTypes, ","), len(normalized.Sources), len(hits),
	)
	return result, nil
}

func contextV2CandidateRanksBefore(left, right contextV2Candidate) bool {
	if left.MatchTier != right.MatchTier {
		return left.MatchTier > right.MatchTier
	}
	if left.RRFScore != right.RRFScore {
		return left.RRFScore > right.RRFScore
	}
	leftKey := left.PublicObjectType + "\x00" + left.PublicObjectID
	rightKey := right.PublicObjectType + "\x00" + right.PublicObjectID
	return leftKey < rightKey
}

func contextV2RankAfter(candidate contextV2Candidate, matchTier int, score float64, key string) bool {
	if candidate.MatchTier != matchTier {
		return candidate.MatchTier < matchTier
	}
	if candidate.RRFScore != score {
		return candidate.RRFScore < score
	}
	candidateKey := candidate.PublicObjectType + "\x00" + candidate.PublicObjectID
	return candidateKey > key
}

func contextV2RankLocalCandidates(candidates []contextV2Candidate) []contextV2Candidate {
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].LocalScore != candidates[j].LocalScore {
			return candidates[i].LocalScore > candidates[j].LocalScore
		}
		left := candidates[i].PublicObjectType + "\x00" + candidates[i].PublicObjectID
		right := candidates[j].PublicObjectType + "\x00" + candidates[j].PublicObjectID
		if left != right {
			return left < right
		}
		return candidates[i].ChunkNo < candidates[j].ChunkNo
	})
	seen := make(map[string]struct{}, len(candidates))
	result := make([]contextV2Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		key := candidate.PublicObjectType + "\x00" + candidate.PublicObjectID
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		candidate.LocalRank = len(result) + 1
		result = append(result, candidate)
	}
	return result
}

func contextV2LocalRelevance(base float64, title, pathText, content, query string) float64 {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return base
	}
	title = strings.ToLower(title)
	pathText = strings.ToLower(pathText)
	content = strings.ToLower(content)
	score := base
	if strings.Contains(title, query) {
		score += 4
	}
	if strings.Contains(pathText, query) {
		score += 2
	}
	if strings.Contains(content, query) {
		score += 1
	}
	terms := strings.Fields(contextsearch.Tokenizer{}.Terms(query))
	if len(terms) == 0 {
		return score
	}
	matched := 0
	allInTitle := true
	lastPosition := -1
	ordered := true
	for _, term := range terms {
		inTitle := strings.Contains(title, term)
		if !inTitle {
			allInTitle = false
		}
		if inTitle || strings.Contains(pathText, term) || strings.Contains(content, term) {
			matched++
		}
		position := strings.Index(content, term)
		if position < lastPosition || position < 0 {
			ordered = false
		} else {
			lastPosition = position
		}
	}
	score += 2 * float64(matched) / float64(len(terms))
	if allInTitle {
		score++
	}
	if ordered {
		score += 0.5
	}
	return score
}

func (l *ContextV2Logic) contextV2ScopeRequirements(ctx context.Context, scope types.ContextV2Ref) ([]string, map[string]struct{}, error) {
	v1 := NewContextV1Logic(ctx, l.svcCtx)
	tree, err := v1.loadContextV1ScopeTree(types.ContextV1InputRef{
		ObjectType: scope.ObjectType, ObjectID: scope.ObjectID,
	}, false)
	if err != nil {
		return nil, nil, err
	}
	requirementIDs := make([]string, 0, len(tree.Requirements)+1)
	requirementSet := make(map[string]struct{}, len(tree.Requirements)+1)
	for _, requirement := range tree.Requirements {
		if _, exists := requirementSet[requirement.ID]; exists {
			continue
		}
		requirementIDs = append(requirementIDs, requirement.ID)
		requirementSet[requirement.ID] = struct{}{}
	}
	if tree.BugRequirementID != "" {
		allowed, aclErr := v1.contextV1RequirementReadable(tree.BugRequirementID)
		if aclErr != nil {
			return nil, nil, aclErr
		}
		if allowed {
			requirementIDs = append(requirementIDs, tree.BugRequirementID)
			requirementSet[tree.BugRequirementID] = struct{}{}
		}
	}
	return requirementIDs, requirementSet, nil
}

func (l *ContextV2Logic) contextV2SearchLanes() []contextV2SearchLane {
	lanes := make([]contextV2SearchLane, 0, 4)
	if l.svcCtx.Conf().ContextMCP.PostgresLaneEnabled {
		lanes = append(lanes, &contextV2PostgresLane{logic: l})
	}
	if l.svcCtx.Conf().ContextMCP.MongoTopicLaneEnabled {
		lanes = append(lanes, &contextV2MongoTopicLane{logic: l})
	}
	if l.svcCtx.Conf().ContextMCP.MongoFileLaneEnabled {
		lanes = append(lanes, &contextV2MongoFileLane{logic: l})
	}
	if l.svcCtx.Conf().ContextMCP.MongoActivityLaneEnabled {
		lanes = append(lanes, &contextV2MongoActivityLane{logic: l})
	}
	return lanes
}

func contextV2SearchQueryHash(req *normalizedContextV2SearchRequest, laneNames []string, exactEnabled bool) (string, error) {
	payload := struct {
		PlanVersion    int
		LaneNames      []string
		Tokenizer      int
		FileParsers    []int
		FileNormalizer int
		ExactExtractor int
		ExactEnabled   bool
		Query          string
		QueryVariants  []string
		Scope          types.ContextV2Ref
		Sources        []types.ContextV2Ref
		ObjectTypes    []string
		Statuses       []string
		Assignee       string
		CreatedAtFrom  *time.Time
		CreatedAtTo    *time.Time
		Limit          int
	}{
		PlanVersion: 3, LaneNames: laneNames, Tokenizer: contextsearch.TokenizerVersion,
		FileParsers: contextV2ReadableFileParserVersions(), FileNormalizer: contextV2FileNormalizerVersion,
		ExactExtractor: contextsearch.ExactExtractorVersion,
		ExactEnabled:   exactEnabled,
		Query:          req.Query, QueryVariants: req.QueryVariants, Scope: req.Scope, Sources: req.Sources,
		ObjectTypes: req.ObjectTypes, Statuses: req.Statuses, Assignee: req.Assignee,
		CreatedAtFrom: req.CreatedAtFrom, CreatedAtTo: req.CreatedAtTo, Limit: req.Limit,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return contextV2SHA256(string(body)), nil
}

func (l *ContextV2Logic) applyContextV2SearchCursor(plan *contextV2SearchPlan) error {
	key, err := contextV2TokenKey(l.svcCtx.ConfPtr().ContextV2CursorSecret(), "search")
	if err != nil {
		return fmt.Errorf("%w: search token key", ErrContextSourceUnavailable)
	}
	var cursor contextV2SearchCursor
	if err := decodeContextV2Token(plan.Request.Cursor, contextV2SearchCursorPrefix, key, &cursor, l.now(), ErrContextV2SearchCursorInvalid, ErrContextV2SearchCursorExpired); err != nil {
		return err
	}
	if cursor.Purpose != "context-v2-search" || cursor.Version != 3 || cursor.UserID != plan.UserID ||
		cursor.NamespaceID != l.namespace || cursor.QueryHash != plan.QueryHash || cursor.LastMatchTier < 0 || cursor.LastMatchTier > 1 ||
		cursor.LastRankScore <= 0 || cursor.LastRankKey == "" {
		return ErrContextV2SearchCursorInvalid
	}
	plan.LastMatchTier, plan.LastRankScore, plan.LastRankKey = cursor.LastMatchTier, cursor.LastRankScore, cursor.LastRankKey
	return nil
}

func (l *ContextV2Logic) newContextV2SearchCursor(plan *contextV2SearchPlan, last contextV2Candidate) (string, error) {
	key, err := contextV2TokenKey(l.svcCtx.ConfPtr().ContextV2CursorSecret(), "search")
	if err != nil {
		return "", fmt.Errorf("%w: search token key", ErrContextSourceUnavailable)
	}
	now := l.now()
	cursor := contextV2SearchCursor{
		Purpose: "context-v2-search", Version: 3, UserID: plan.UserID, NamespaceID: l.namespace,
		QueryHash: plan.QueryHash, LastMatchTier: last.MatchTier, LastRankScore: last.RRFScore,
		LastRankKey: last.PublicObjectType + "\x00" + last.PublicObjectID, IssuedAt: now.Unix(),
		ExpiresAt: now.Add(time.Duration(l.svcCtx.ConfPtr().ContextV2SearchCursorTTLSeconds()) * time.Second).Unix(),
	}
	return encodeContextV2Token(contextV2SearchCursorPrefix, cursor, key)
}

func (l *ContextV2Logic) contextV2SearchHit(candidate contextV2Candidate, queries []string, scope types.ContextV2Ref) (types.ContextV2SearchHit, error) {
	snippet, startLine, endLine := contextV2Snippet(candidate.Content, queries, candidate.StartLine, candidate.LineMap)
	if snippet == "" {
		return types.ContextV2SearchHit{}, ErrContextContentUnsupported
	}
	if candidate.AllowedStartLine <= 0 {
		candidate.AllowedStartLine = 1
	}
	if candidate.AllowedEndLine < candidate.AllowedStartLine {
		candidate.AllowedEndLine = endLine
	}
	handle, err := l.newContextV2EvidenceHandle(candidate, scope)
	if err != nil {
		return types.ContextV2SearchHit{}, err
	}
	return types.ContextV2SearchHit{
		ObjectType: candidate.PublicObjectType, ObjectID: candidate.PublicObjectID,
		Title: candidate.Title, PathText: candidate.PathText, Snippet: snippet,
		StartLine: startLine, EndLine: endLine, EvidenceHandle: handle,
	}, nil
}

func contextV2Snippet(content string, queries []string, baseLine int, lineMap []int) (string, int, int) {
	if strings.TrimSpace(content) == "" {
		return "", 0, 0
	}
	if baseLine <= 0 {
		baseLine = 1
	}
	lines := strings.Split(content, "\n")
	match := 0
	lowerLines := make([]string, len(lines))
	for index := range lines {
		lowerLines[index] = strings.ToLower(lines[index])
	}
	found := false
	for _, needle := range contextV2SnippetNeedles(queries) {
		if needle == "" {
			continue
		}
		for index, line := range lowerLines {
			if strings.Contains(line, needle) {
				match, found = index, true
				break
			}
		}
		if found {
			break
		}
	}
	start, end := match-3, match+4
	if start < 0 {
		start = 0
	}
	if end > len(lines) {
		end = len(lines)
	}
	parts := make([]string, 0, end-start)
	for _, line := range lines[start:end] {
		if value := strings.TrimSpace(line); value != "" {
			parts = append(parts, value)
		}
	}
	snippet := strings.Join(parts, "\n")
	if runes := []rune(snippet); len(runes) > 1200 {
		snippet = string(runes[:1200])
	}
	startLine, endLine := baseLine+start, baseLine+end-1
	if len(lineMap) == len(lines) {
		startLine, endLine = lineMap[start], lineMap[end-1]
	}
	return snippet, startLine, endLine
}

func contextV2SnippetNeedles(queries []string) []string {
	seen := make(map[string]struct{})
	result := make([]string, 0)
	add := func(value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" {
			return
		}
		if _, exists := seen[value]; exists {
			return
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	for _, query := range queries {
		add(query)
		terms := strings.Fields(contextsearch.Tokenizer{}.Terms(query))
		sort.SliceStable(terms, func(i, j int) bool {
			return len([]rune(terms[i])) > len([]rune(terms[j]))
		})
		for _, term := range terms {
			add(term)
		}
	}
	return result
}

func contextV2CandidateMatchesPlan(candidate contextV2Candidate, plan *contextV2SearchPlan) bool {
	if !contextV2Contains(plan.Request.ObjectTypes, candidate.PublicObjectType) {
		return false
	}
	// PostgreSQL candidates are already restricted by their object-specific
	// scope and ACL query. In particular, a directly readable Bug does not
	// require separate access to its parent Requirement. Mongo candidates still
	// need the shared requirement-scope guard here.
	if candidate.Lane != "postgres" && candidate.RequirementID != "" && !(candidate.RoomScoped && plan.Request.Scope.ObjectType == "workspace") {
		if _, ok := plan.RequirementSet[candidate.RequirementID]; !ok {
			return false
		}
	}
	if len(plan.Request.Sources) == 0 {
		return true
	}
	if candidate.SourcesMatched {
		return true
	}
	for _, source := range plan.Request.Sources {
		if source.ObjectType == candidate.PublicObjectType && source.ObjectID == candidate.PublicObjectID {
			return true
		}
		if source.ObjectType == "requirement" && source.ObjectID == candidate.RequirementID {
			return true
		}
	}
	return false
}

// contextV2NoColumns 把公开对象类型映射到它所在的表与编号列。
// 不在表里的类型（document / external_file / comment / phase）没有可读编号，留空即可。
var contextV2NoColumns = map[string][2]string{
	"artifact":         {"task_artifacts", "artifact_no"},
	"work_item":        {"work_items", "work_item_no"},
	"requirement":      {"requirements", "requirement_no"},
	"bug":              {"bugs", "bug_no"},
	"requirement_task": {"requirement_tasks", "task_no"},
}

// fillContextV2HitNos 给搜索命中补上各自的可读编号。
//
// 为什么必须补：模型搜到一份产物之后要读全文，手上只有 36 位 uuid 或上千字符的
// evidence_handle，而 artifact.get / work_item.get 本来就双接受编号。不给编号，
// "搜到 → 精准读"这条路上短标识一次都用不上——那正是加这套编号的初衷。
//
// 按类型分组批量查，一个类型一次查询，不做 N+1。任何一步失败都只是留空编号，
// 绝不让一次搜索因为补号失败而整体报错。
func (l *ContextV2Logic) fillContextV2HitNos(hits []types.ContextV2SearchHit) {
	if len(hits) == 0 || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return
	}
	idsByType := make(map[string][]string, len(contextV2NoColumns))
	for _, hit := range hits {
		if _, ok := contextV2NoColumns[hit.ObjectType]; !ok {
			continue
		}
		id := strings.TrimSpace(hit.ObjectID)
		if id == "" {
			continue
		}
		// 非 uuid 的 id 不往下送：拼进 uuid 列的 IN 条件会让查询报 22P02，
		// 把一次搜索变成 500（与 agentObjectNos 同一条教训）。
		if _, err := uuid.Parse(id); err != nil {
			continue
		}
		idsByType[hit.ObjectType] = append(idsByType[hit.ObjectType], id)
	}
	if len(idsByType) == 0 {
		return
	}
	nosByType := make(map[string]map[string]string, len(idsByType))
	for objectType, ids := range idsByType {
		table, column := contextV2NoColumns[objectType][0], contextV2NoColumns[objectType][1]
		var rows []struct {
			ID string `gorm:"column:id"`
			No string `gorm:"column:no"`
		}
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(table).
			Select("id::text AS id, COALESCE("+column+", '') AS no").
			Where("id::text IN ?", ids).Scan(&rows).Error; err != nil {
			continue
		}
		mapped := make(map[string]string, len(rows))
		for _, row := range rows {
			mapped[strings.TrimSpace(row.ID)] = strings.TrimSpace(row.No)
		}
		nosByType[objectType] = mapped
	}
	for i := range hits {
		if mapped, ok := nosByType[hits[i].ObjectType]; ok {
			hits[i].ObjectNo = mapped[strings.TrimSpace(hits[i].ObjectID)]
		}
	}
}
