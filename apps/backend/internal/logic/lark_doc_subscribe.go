package logic

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"

	"github.com/zeromicro/go-zero/core/logx"
)

// larkDocSpaceStats 是一次全量扫描里单个知识空间的结果。订阅成功以前不打日志，扫到 0 篇和订上也分不出来。
type larkDocSpaceStats struct {
	SpaceID    string
	Name       string
	Nodes      int
	Docx       int
	Subscribed int
	Failed     int
	Skipped    map[string]int
}

type larkDocSubscribeSync struct {
	api             larkDocAPI
	qps             int
	lastWait        time.Time
	nodes           larkDocNodeStore
	cursors         larkDocCursorStore
	fullStepParents int
	wikiMinInterval time.Duration
	objRefreshAfter time.Duration
	lastWiki        time.Time
	mu              sync.Mutex
}

func (s *larkDocSubscribeSync) syncFull(ctx context.Context, spaceIDs []string) ([]larkDocSpaceStats, error) {
	spaces, err := s.resolveSpaces(ctx, spaceIDs)
	if err != nil {
		return nil, err
	}
	if len(spaces) == 0 {
		logx.Errorf("[larkdoc] full sync spaces=0")
		return nil, nil
	}
	if s.cursors != nil {
		return s.walkStep(ctx, spaces)
	}
	logx.Infof("[larkdoc] full sync begin spaces=%d", len(spaces))
	stats := make([]larkDocSpaceStats, 0, len(spaces))
	for _, space := range spaces {
		st := larkDocSpaceStats{SpaceID: space.SpaceID, Name: space.Name}
		if err := s.walkNodes(ctx, space.SpaceID, "", map[string]struct{}{}, &st); err != nil {
			logx.Errorf("[larkdoc] full walk space=%s err=%v", space.SpaceID, err)
		}
		logx.Infof("[larkdoc] full sync space=%s name=%s nodes=%d docx=%d subscribed=%d failed=%d skipped=%s",
			st.SpaceID, st.Name, st.Nodes, st.Docx, st.Subscribed, st.Failed, formatSkippedTypes(st.Skipped))
		stats = append(stats, st)
	}
	return stats, nil
}

func (s *larkDocSubscribeSync) walkStep(ctx context.Context, spaces []larkopenapi.WikiSpace) ([]larkDocSpaceStats, error) {
	ids := spaceIDsOf(spaces)
	cur, err := s.cursors.load(ctx)
	if err != nil {
		logx.Errorf("[larkdoc] load cursor err=%v", err)
		cur = larkDocWalkCursor{}
	}
	if !sameSpaceIDs(cur.SpaceIDs, ids) || cur.SpaceIdx >= len(spaces) {
		cur = larkDocWalkCursor{SpaceIDs: ids, Queue: []string{""}}
	}
	if len(cur.Queue) == 0 {
		cur.Queue = []string{""}
	}
	visited := visitedSet(cur.Visited)
	budget := s.fullStepParents
	if budget <= 0 {
		budget = 1 << 20
	}

	bySpace := map[string]*larkDocSpaceStats{}
	order := make([]string, 0, len(spaces))
	for budget > 0 && ctx.Err() == nil && cur.SpaceIdx < len(spaces) {
		if len(cur.Queue) == 0 {
			cur.SpaceIdx++
			if cur.SpaceIdx >= len(spaces) {
				break
			}
			cur.Queue = []string{""}
			continue
		}
		parent := cur.Queue[0]
		cur.Queue = cur.Queue[1:]
		space := spaces[cur.SpaceIdx]
		key := space.SpaceID + "\x00" + parent
		if _, ok := visited[key]; ok {
			continue
		}
		st := bySpace[space.SpaceID]
		if st == nil {
			st = &larkDocSpaceStats{SpaceID: space.SpaceID, Name: space.Name}
			bySpace[space.SpaceID] = st
			order = append(order, space.SpaceID)
		}
		s.waitWiki(ctx)
		nodes, err := s.api.ListWikiNodes(ctx, space.SpaceID, parent)
		if err != nil {
			logx.Errorf("[larkdoc] list nodes space=%s parent=%s err=%v", space.SpaceID, parent, err)
			cur.Queue = append([]string{parent}, cur.Queue...)
			break
		}
		visited[key] = struct{}{}
		budget--
		for _, node := range nodes {
			st.Nodes++
			listType := strings.ToLower(strings.TrimSpace(node.ObjType))
			nodeToken := strings.TrimSpace(node.NodeToken)
			if listType != "" && listType != "docx" {
				s.skipType(st, listType)
				s.markSkippedSafe(ctx, space.SpaceID, nodeToken, listType)
			} else if nodeToken == "" {
				s.skipType(st, listType)
			} else if err := s.subscribeNode(ctx, space.SpaceID, nodeToken, st); err != nil {
				logx.Errorf("[larkdoc] subscribe node=%s err=%v", nodeToken, err)
			}
			if node.HasChild && nodeToken != "" && nodeToken != parent {
				cur.Queue = append(cur.Queue, nodeToken)
			}
		}
	}
	cur.Visited = keysOf(visited)
	if err := s.cursors.save(ctx, cur); err != nil {
		logx.Errorf("[larkdoc] save cursor err=%v", err)
	}
	stats := make([]larkDocSpaceStats, 0, len(order))
	for _, id := range order {
		st := bySpace[id]
		logx.Infof("[larkdoc] full step space=%s name=%s nodes=%d docx=%d subscribed=%d failed=%d skipped=%s",
			st.SpaceID, st.Name, st.Nodes, st.Docx, st.Subscribed, st.Failed, formatSkippedTypes(st.Skipped))
		stats = append(stats, *st)
	}
	return stats, nil
}

func (s *larkDocSubscribeSync) syncIncremental(ctx context.Context, spaceIDs []string, createdAfter time.Time) error {
	spaces, err := s.resolveSpaces(ctx, spaceIDs)
	if err != nil {
		return err
	}
	ids := spaceIDsOf(spaces)
	if len(ids) == 0 {
		logx.Infof("[larkdoc] incremental spaces=0 hits=0")
		return nil
	}
	start := createdAfter
	if s.cursors != nil {
		if wm, err := s.cursors.loadIncWatermark(ctx); err != nil {
			logx.Errorf("[larkdoc] load inc watermark err=%v", err)
		} else if !wm.IsZero() {
			resume := wm.Add(-incrementalOverlap)
			if start.IsZero() || resume.Before(start) {
				start = resume
			}
		}
	}
	if start.IsZero() {
		start = time.Now().Add(-incrementalLookback)
	}
	hits, err := s.api.SearchWikiDocs(ctx, ids, start)
	if err != nil {
		return err
	}
	for _, hit := range hits {
		if err := s.subscribeHit(ctx, hit); err != nil {
			logx.Errorf("[larkdoc] incremental subscribe token=%s err=%v", hit.Token, err)
		}
	}
	if s.cursors != nil {
		if err := s.cursors.saveIncWatermark(ctx, time.Now()); err != nil {
			logx.Errorf("[larkdoc] save inc watermark err=%v", err)
		}
	}
	logx.Infof("[larkdoc] incremental spaces=%d hits=%d start=%s", len(ids), len(hits), start.UTC().Format(time.RFC3339))
	return nil
}

func (s *larkDocSubscribeSync) resolveSpaces(ctx context.Context, spaceIDs []string) ([]larkopenapi.WikiSpace, error) {
	allow := map[string]struct{}{}
	allowOrder := make([]string, 0, len(spaceIDs))
	for _, id := range spaceIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := allow[id]; ok {
			continue
		}
		allow[id] = struct{}{}
		allowOrder = append(allowOrder, id)
	}
	spaces, err := s.api.ListWikiSpaces(ctx)
	if err != nil {
		if len(allow) == 0 {
			return nil, err
		}
		out := make([]larkopenapi.WikiSpace, 0, len(allowOrder))
		for _, id := range allowOrder {
			out = append(out, larkopenapi.WikiSpace{SpaceID: id, SpaceType: "team"})
		}
		return out, nil
	}
	if len(allow) == 0 {
		return spaces, nil
	}
	seen := map[string]struct{}{}
	var out []larkopenapi.WikiSpace
	for _, space := range spaces {
		if _, ok := allow[space.SpaceID]; !ok {
			continue
		}
		out = append(out, space)
		seen[space.SpaceID] = struct{}{}
	}
	// 列表成功但被 space_type 滤掉、或应用暂时看不见时，配置里的 id 仍要扫。
	for _, id := range allowOrder {
		if _, ok := seen[id]; ok {
			continue
		}
		out = append(out, larkopenapi.WikiSpace{SpaceID: id, SpaceType: "team"})
	}
	return out, nil
}

func (s *larkDocSubscribeSync) walkNodes(ctx context.Context, spaceID, parent string, seen map[string]struct{}, st *larkDocSpaceStats) error {
	key := spaceID + "\x00" + parent
	if _, ok := seen[key]; ok {
		return nil
	}
	seen[key] = struct{}{}
	s.waitWiki(ctx)
	nodes, err := s.api.ListWikiNodes(ctx, spaceID, parent)
	if err != nil {
		return err
	}
	for _, node := range nodes {
		if st != nil {
			st.Nodes++
		}
		listType := strings.ToLower(strings.TrimSpace(node.ObjType))
		nodeToken := strings.TrimSpace(node.NodeToken)
		if listType != "" && listType != "docx" {
			s.skipType(st, listType)
			s.markSkippedSafe(ctx, spaceID, nodeToken, listType)
		} else if nodeToken == "" {
			s.skipType(st, listType)
		} else if err := s.subscribeNode(ctx, spaceID, nodeToken, st); err != nil {
			logx.Errorf("[larkdoc] subscribe node=%s err=%v", nodeToken, err)
		}
		if node.HasChild && nodeToken != "" && nodeToken != parent {
			if err := s.walkNodes(ctx, spaceID, nodeToken, seen, st); err != nil {
				logx.Errorf("[larkdoc] walk child parent=%s err=%v", nodeToken, err)
			}
		}
	}
	return nil
}

func formatSkippedTypes(skipped map[string]int) string {
	if len(skipped) == 0 {
		return "-"
	}
	keys := make([]string, 0, len(skipped))
	for key := range skipped {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s:%d", key, skipped[key]))
	}
	return strings.Join(parts, ",")
}

func (s *larkDocSubscribeSync) skipType(st *larkDocSpaceStats, objType string) {
	if st == nil {
		return
	}
	if objType == "" {
		objType = "-"
	}
	if st.Skipped == nil {
		st.Skipped = map[string]int{}
	}
	st.Skipped[objType]++
}

func (s *larkDocSubscribeSync) subscribeHit(ctx context.Context, hit larkopenapi.WikiSearchHit) error {
	lookup := strings.TrimSpace(hit.Token)
	if lookup == "" {
		lookup = strings.TrimSpace(hit.URL)
	}
	if lookup == "" {
		return nil
	}
	return s.subscribeNode(ctx, "", lookup, nil)
}

func (s *larkDocSubscribeSync) subscribeNode(ctx context.Context, spaceID, nodeToken string, st *larkDocSpaceStats) error {
	nodeToken = strings.TrimSpace(nodeToken)
	if nodeToken == "" {
		return nil
	}
	storedObj, subscribedAt, ok := "", time.Time{}, false
	if s.nodes != nil {
		storedObj, subscribedAt, ok = s.nodes.lookupOK(ctx, nodeToken)
		if ok && !s.refreshDue(subscribedAt) {
			return nil
		}
	}
	s.waitWiki(ctx)
	node, err := s.api.GetLarkWikiNode(ctx, nodeToken)
	if err != nil {
		if st != nil {
			st.Failed++
		}
		s.markFailedSafe(ctx, firstNonEmpty(spaceID, "unknown"), nodeToken, "", err.Error())
		return err
	}
	spaceID = firstNonEmpty(spaceID, node.SpaceID, "unknown")
	if !strings.EqualFold(node.ObjType, "docx") || strings.TrimSpace(node.ObjToken) == "" {
		s.skipType(st, strings.ToLower(strings.TrimSpace(node.ObjType)))
		s.markSkippedSafe(ctx, spaceID, nodeToken, node.ObjType)
		return nil
	}
	objToken := strings.TrimSpace(node.ObjToken)
	if ok && storedObj == objToken && !s.refreshDue(subscribedAt) {
		return nil
	}
	if st != nil {
		st.Docx++
	}
	if err := s.subscribe(ctx, objToken); err != nil {
		if st != nil {
			st.Failed++
		}
		s.markFailedSafe(ctx, spaceID, nodeToken, objToken, err.Error())
		return err
	}
	if st != nil {
		st.Subscribed++
	}
	s.markOKSafe(ctx, spaceID, nodeToken, objToken, node.ObjType)
	return nil
}

func (s *larkDocSubscribeSync) refreshDue(subscribedAt time.Time) bool {
	every := defaultObjRefreshAfter
	if s != nil && s.objRefreshAfter > 0 {
		every = s.objRefreshAfter
	}
	if subscribedAt.IsZero() {
		return false
	}
	return time.Since(subscribedAt) >= every
}

func (s *larkDocSubscribeSync) subscribe(ctx context.Context, fileToken string) error {
	fileToken = strings.TrimSpace(fileToken)
	if fileToken == "" {
		return nil
	}
	s.wait(ctx)
	if err := s.api.SubscribeFile(ctx, fileToken, "docx"); err != nil {
		return err
	}
	logx.Infof("[larkdoc] subscribed obj=%s", fileToken)
	return nil
}

func (s *larkDocSubscribeSync) wait(ctx context.Context) {
	s.waitAtLeast(ctx, s.subscribeInterval(), &s.lastWait)
}

func (s *larkDocSubscribeSync) waitWiki(ctx context.Context) {
	s.waitAtLeast(ctx, s.wikiMinInterval, &s.lastWiki)
}

func (s *larkDocSubscribeSync) subscribeInterval() time.Duration {
	if s == nil || s.qps <= 0 {
		return 0
	}
	interval := time.Second / time.Duration(s.qps)
	if interval < time.Millisecond {
		return time.Millisecond
	}
	return interval
}

func (s *larkDocSubscribeSync) waitAtLeast(ctx context.Context, interval time.Duration, last *time.Time) {
	if s == nil || interval <= 0 || last == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !last.IsZero() {
		if wait := interval - time.Since(*last); wait > 0 {
			s.mu.Unlock()
			select {
			case <-ctx.Done():
				s.mu.Lock()
				return
			case <-time.After(wait):
			}
			s.mu.Lock()
		}
	}
	*last = time.Now()
}

func (s *larkDocSubscribeSync) markOKSafe(ctx context.Context, spaceID, nodeToken, objToken, objType string) {
	if s == nil || s.nodes == nil {
		return
	}
	if err := s.nodes.markOK(ctx, spaceID, nodeToken, objToken, objType); err != nil {
		logx.Errorf("[larkdoc] mark ok node=%s err=%v", nodeToken, err)
	}
}

func (s *larkDocSubscribeSync) markFailedSafe(ctx context.Context, spaceID, nodeToken, objToken, errMsg string) {
	if s == nil || s.nodes == nil {
		return
	}
	if err := s.nodes.markFailed(ctx, spaceID, nodeToken, objToken, errMsg); err != nil {
		logx.Errorf("[larkdoc] mark failed node=%s err=%v", nodeToken, err)
	}
}

func (s *larkDocSubscribeSync) markSkippedSafe(ctx context.Context, spaceID, nodeToken, objType string) {
	if s == nil || s.nodes == nil || strings.TrimSpace(nodeToken) == "" {
		return
	}
	if err := s.nodes.markSkipped(ctx, spaceID, nodeToken, objType); err != nil {
		logx.Errorf("[larkdoc] mark skipped node=%s err=%v", nodeToken, err)
	}
}

func spaceIDsOf(spaces []larkopenapi.WikiSpace) []string {
	ids := make([]string, 0, len(spaces))
	for _, space := range spaces {
		ids = append(ids, space.SpaceID)
	}
	return ids
}

func sameSpaceIDs(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func visitedSet(keys []string) map[string]struct{} {
	out := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		out[key] = struct{}{}
	}
	return out
}

func keysOf(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
