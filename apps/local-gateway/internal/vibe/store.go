package vibe

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	approvalTimeout = 60 * time.Second
	maxRecent       = 50
	subBuffer       = 64
)

type pendingApproval struct {
	req   ApprovalRequest
	ch    chan Decision
	timer *time.Timer
}

// Store holds all Vibe Live state. Safe for concurrent use.
type Store struct {
	mu sync.Mutex

	active         map[string]*Session
	pending        map[string]*pendingApproval
	quotas         map[Tool]*QuotaSnapshot
	recent         []Session
	alwaysAllow    map[string]map[string]bool // sessionID -> ruleKey set
	autoApproveAll bool

	subs      map[chan Event]struct{}
	statePath string
}

// persisted is the on-disk shape (recent + quotas + autoApprove only).
type persisted struct {
	Recent         []Session       `json:"recent"`
	Quotas         []QuotaSnapshot `json:"quotas"`
	AutoApproveAll bool            `json:"autoApproveAll"`
}

// NewStore creates a store and loads persisted state from statePath (if any).
func NewStore(statePath string) *Store {
	s := &Store{
		active:      make(map[string]*Session),
		pending:     make(map[string]*pendingApproval),
		quotas:      make(map[Tool]*QuotaSnapshot),
		alwaysAllow: make(map[string]map[string]bool),
		subs:        make(map[chan Event]struct{}),
		statePath:   statePath,
	}
	s.load()
	return s
}

// Subscribe registers a WS client. Returns the event channel and an unsubscribe func.
func (s *Store) Subscribe() (chan Event, func()) {
	ch := make(chan Event, subBuffer)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		if _, ok := s.subs[ch]; ok {
			delete(s.subs, ch)
			close(ch)
		}
		s.mu.Unlock()
	}
}

// broadcast sends ev to all subscribers (non-blocking; drops if a client lags).
// Caller must NOT hold s.mu.
func (s *Store) broadcast(ev Event) {
	s.mu.Lock()
	subs := make([]chan Event, 0, len(s.subs))
	for ch := range s.subs {
		subs = append(subs, ch)
	}
	s.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Snapshot returns the current full state.
func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

func (s *Store) snapshotLocked() Snapshot {
	active := make([]Session, 0, len(s.active))
	for _, sess := range s.active {
		active = append(active, *sess)
	}
	sort.Slice(active, func(i, j int) bool { return active[i].StartedAt > active[j].StartedAt })

	approvals := make([]ApprovalRequest, 0, len(s.pending))
	for _, p := range s.pending {
		approvals = append(approvals, p.req)
	}
	sort.Slice(approvals, func(i, j int) bool { return approvals[i].RequestedAt < approvals[j].RequestedAt })

	quotas := make([]QuotaSnapshot, 0, len(s.quotas))
	for _, q := range s.quotas {
		quotas = append(quotas, *q)
	}

	recent := make([]Session, len(s.recent))
	copy(recent, s.recent)

	return Snapshot{
		Active:         active,
		Approvals:      approvals,
		Quotas:         quotas,
		Recent:         recent,
		ConnectedAt:    nowMs(),
		AutoApproveAll: s.autoApproveAll,
	}
}

// HandleHook processes a hook event. For pre_tool_use it returns a non-nil
// ApprovalResponse (the synchronous decision); for all other events nil.
func (s *Store) HandleHook(p HookPayload) *ApprovalResponse {
	switch p.Event {
	case EventSessionStart, EventUserPrompt:
		s.upsertSession(p, "active", nil)
		return nil
	case EventPostToolUse:
		s.upsertSession(p, "active", func(sess *Session) {
			sess.ToolUseCount++
			if p.Usage != nil && p.Usage.Total > 0 {
				sess.TotalTokens = p.Usage.Total
			}
			sess.CurrentTool = nil
		})
		return nil
	case EventStop, EventSessionEnd:
		s.endSession(p, "done")
		return nil
	case EventError:
		s.endSession(p, "error")
		return nil
	case EventPreToolUse:
		return s.onPreToolUse(p)
	default:
		s.upsertSession(p, "active", nil)
		return nil
	}
}

func (s *Store) onPreToolUse(p HookPayload) *ApprovalResponse {
	toolName := ""
	var input any
	if p.ToolUse != nil {
		toolName = p.ToolUse.Name
		input = p.ToolUse.Input
	}
	summary := summarizeToolUse(toolName, input)

	// Reflect the running tool into the session.
	s.upsertSession(p, "active", func(sess *Session) {
		sess.CurrentTool = &CurrentTool{Name: toolName, Summary: summary, StartedAt: nowMs(), Input: input}
	})

	// Cursor is observe-only: never blocks.
	if p.Tool == ToolCursor {
		return &ApprovalResponse{Action: "allow"}
	}

	risk := classifyRisk(toolName, input)

	s.mu.Lock()
	if s.autoApproveAll {
		s.mu.Unlock()
		return &ApprovalResponse{Action: "allow", Reason: "auto-approve"}
	}
	if risk == "low" {
		s.mu.Unlock()
		return &ApprovalResponse{Action: "allow", Reason: "low-risk"}
	}
	ruleKey := toolName + ":" + summary
	if rules := s.alwaysAllow[p.SessionID]; rules != nil && rules[ruleKey] {
		s.mu.Unlock()
		return &ApprovalResponse{Action: "allow", Reason: "always-allowed"}
	}

	req := ApprovalRequest{
		ID:          newID("apv"),
		SessionID:   p.SessionID,
		Tool:        p.Tool,
		RequestedAt: nowMs(),
		ToolName:    toolName,
		Command:     summary,
		Cwd:         strPtr(p.Cwd),
		RiskLevel:   risk,
		RawInput:    input,
	}
	ch := make(chan Decision, 1)
	pa := &pendingApproval{req: req, ch: ch}
	pa.timer = time.AfterFunc(approvalTimeout, func() {
		s.Resolve(req.ID, DecisionTimeout, "timeout")
	})
	s.pending[req.ID] = pa
	s.mu.Unlock()

	s.broadcast(Event{Kind: "approval_added", Approval: &req})

	// Block until decided or timeout (fail-open).
	decision := <-ch
	action := "allow"
	if decision == DecisionDeny {
		action = "deny"
	}
	return &ApprovalResponse{Action: action, Reason: string(decision)}
}

// Resolve settles a pending approval. Returns false if unknown/already resolved.
func (s *Store) Resolve(id string, decision Decision, _by string) bool {
	s.mu.Lock()
	pa, ok := s.pending[id]
	if !ok {
		s.mu.Unlock()
		return false
	}
	delete(s.pending, id)
	if pa.timer != nil {
		pa.timer.Stop()
	}
	if decision == DecisionAlways {
		rules := s.alwaysAllow[pa.req.SessionID]
		if rules == nil {
			rules = make(map[string]bool)
			s.alwaysAllow[pa.req.SessionID] = rules
		}
		rules[pa.req.ToolName+":"+pa.req.Command] = true
	}
	s.mu.Unlock()

	pa.ch <- decision
	s.broadcast(Event{Kind: "approval_resolved", ApprovalID: id, Decision: string(decision)})
	return true
}

// SetAutoApprove toggles YOLO mode. When enabled, all pending approvals resolve to allow.
func (s *Store) SetAutoApprove(enabled bool) {
	s.mu.Lock()
	if s.autoApproveAll == enabled {
		s.mu.Unlock()
		return
	}
	s.autoApproveAll = enabled
	var ids []string
	if enabled {
		for id := range s.pending {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()

	for _, id := range ids {
		s.Resolve(id, DecisionAllow, "rule")
	}
	s.broadcast(Event{Kind: "auto_approve_changed", Enabled: &enabled})
	s.persist()
}

// SetQuota upserts a quota snapshot and broadcasts it.
func (s *Store) SetQuota(q QuotaSnapshot) {
	s.mu.Lock()
	cp := q
	s.quotas[q.Tool] = &cp
	s.mu.Unlock()
	s.broadcast(Event{Kind: "quota_updated", Quota: &q})
	s.persist()
}

func (s *Store) upsertSession(p HookPayload, status string, mut func(*Session)) {
	s.mu.Lock()
	sess, ok := s.active[p.SessionID]
	if !ok {
		sess = &Session{
			ID:        p.SessionID,
			Tool:      p.Tool,
			Status:    status,
			StartedAt: nowMs(),
		}
		s.active[p.SessionID] = sess
	}
	if p.Cwd != "" {
		sess.Cwd = strPtr(p.Cwd)
	}
	if p.ProjectPath != "" {
		sess.ProjectPath = strPtr(p.ProjectPath)
	}
	if p.Title != "" {
		sess.Title = strPtr(p.Title)
	}
	if p.Pid != 0 {
		pid := p.Pid
		sess.Pid = &pid
	}
	if p.ParentApp != "" {
		sess.ParentApp = strPtr(p.ParentApp)
	}
	sess.Status = status
	sess.LastActivityAt = nowMs()
	if mut != nil {
		mut(sess)
	}
	snap := *sess
	s.mu.Unlock()
	s.broadcast(Event{Kind: "session_upserted", Session: &snap})
}

func (s *Store) endSession(p HookPayload, status string) { s.endByID(p.SessionID, status) }

// ObserveActive upserts an observe-only session (Codex/Cursor file watchers).
// These never block (no approvals) — they just appear in the live panel.
func (s *Store) ObserveActive(id string, tool Tool, title, cwd string, lastActivity int64) {
	s.mu.Lock()
	sess, ok := s.active[id]
	if !ok {
		sess = &Session{ID: id, Tool: tool, Status: "active", StartedAt: lastActivity}
		s.active[id] = sess
	}
	if title != "" {
		sess.Title = &title
	}
	if cwd != "" {
		sess.Cwd = &cwd
	}
	sess.Status = "active"
	sess.LastActivityAt = lastActivity
	snap := *sess
	s.mu.Unlock()
	s.broadcast(Event{Kind: "session_upserted", Session: &snap})
}

// ObserveEnd ends an observe-only session.
func (s *Store) ObserveEnd(id string) { s.endByID(id, "done") }

// ActiveSnapshot returns a shallow copy of active sessions (for watcher reconciliation).
func (s *Store) ActiveSnapshot() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Session, 0, len(s.active))
	for _, sess := range s.active {
		out = append(out, *sess)
	}
	return out
}

func (s *Store) endByID(id, status string) {
	s.mu.Lock()
	sess, ok := s.active[id]
	if !ok {
		s.mu.Unlock()
		return
	}
	delete(s.active, id)
	delete(s.alwaysAllow, id)
	end := nowMs()
	sess.Status = status
	sess.EndedAt = &end
	sess.LastActivityAt = end
	sess.CurrentTool = nil
	// Prepend to recent, dedup by id, cap.
	recent := []Session{*sess}
	for _, r := range s.recent {
		if r.ID == sess.ID {
			continue
		}
		recent = append(recent, r)
	}
	if len(recent) > maxRecent {
		recent = recent[:maxRecent]
	}
	s.recent = recent
	snap := *sess
	recentCopy := make([]Session, len(recent))
	copy(recentCopy, recent)
	s.mu.Unlock()

	s.broadcast(Event{Kind: "session_upserted", Session: &snap})
	s.broadcast(Event{Kind: "recent_updated", Recent: recentCopy})
	s.persist()
}

// ---- persistence ----

func (s *Store) persist() {
	if s.statePath == "" {
		return
	}
	s.mu.Lock()
	quotas := make([]QuotaSnapshot, 0, len(s.quotas))
	for _, q := range s.quotas {
		quotas = append(quotas, *q)
	}
	data := persisted{Recent: append([]Session(nil), s.recent...), Quotas: quotas, AutoApproveAll: s.autoApproveAll}
	s.mu.Unlock()

	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.statePath), 0o755)
	tmp := s.statePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, s.statePath)
}

func (s *Store) load() {
	if s.statePath == "" {
		return
	}
	b, err := os.ReadFile(s.statePath)
	if err != nil {
		return
	}
	var data persisted
	if json.Unmarshal(b, &data) != nil {
		return
	}
	s.recent = data.Recent
	s.autoApproveAll = data.AutoApproveAll
	for i := range data.Quotas {
		q := data.Quotas[i]
		s.quotas[q.Tool] = &q
	}
}

// ---- helpers ----

func nowMs() int64 { return time.Now().UnixMilli() }

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
