package logic

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

const (
	larkDocNodeStatusOK      = "ok"
	larkDocNodeStatusFailed  = "failed"
	larkDocNodeStatusSkipped = "skipped"
	larkDocCursorName        = "lark-doc-unfurl-full"
	larkDocIncCursorName     = "lark-doc-unfurl-inc"
	larkDocLeaseNamePrefix   = "lark-doc-unfurl"
)

type larkDocWalkCursor struct {
	SpaceIDs []string `json:"space_ids"`
	SpaceIdx int      `json:"space_idx"`
	Queue    []string `json:"queue"`
	Visited  []string `json:"visited"`
}

type larkDocNodeStore interface {
	storedOK(ctx context.Context, token string) bool
	lookupOK(ctx context.Context, token string) (objToken string, subscribedAt time.Time, ok bool)
	markOK(ctx context.Context, spaceID, nodeToken, objToken, objType string) error
	markFailed(ctx context.Context, spaceID, nodeToken, objToken, errMsg string) error
	markSkipped(ctx context.Context, spaceID, nodeToken, objType string) error
}

type larkDocCursorStore interface {
	load(ctx context.Context) (larkDocWalkCursor, error)
	save(ctx context.Context, cur larkDocWalkCursor) error
	loadIncWatermark(ctx context.Context) (time.Time, error)
	saveIncWatermark(ctx context.Context, t time.Time) error
}

type memNodeRec struct {
	status       string
	objToken     string
	subscribedAt time.Time
}

type memLarkDocStore struct {
	mu     sync.Mutex
	byNode map[string]memNodeRec
	byObj  map[string]memNodeRec
	cur    larkDocWalkCursor
	incWM  time.Time
}

func newMemLarkDocStore() *memLarkDocStore {
	return &memLarkDocStore{byNode: map[string]memNodeRec{}, byObj: map[string]memNodeRec{}}
}

func (m *memLarkDocStore) storedOK(ctx context.Context, token string) bool {
	_, _, ok := m.lookupOK(ctx, token)
	return ok
}

func (m *memLarkDocStore) lookupOK(_ context.Context, token string) (string, time.Time, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", time.Time{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec, ok := m.byNode[token]; ok && rec.status == larkDocNodeStatusOK {
		return rec.objToken, rec.subscribedAt, true
	}
	if rec, ok := m.byObj[token]; ok && rec.status == larkDocNodeStatusOK {
		return rec.objToken, rec.subscribedAt, true
	}
	return "", time.Time{}, false
}

func (m *memLarkDocStore) markOK(_ context.Context, _, nodeToken, objToken, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := memNodeRec{status: larkDocNodeStatusOK, objToken: strings.TrimSpace(objToken), subscribedAt: time.Now()}
	if nodeToken = strings.TrimSpace(nodeToken); nodeToken != "" {
		m.byNode[nodeToken] = rec
	}
	if rec.objToken != "" {
		m.byObj[rec.objToken] = rec
	}
	return nil
}

func (m *memLarkDocStore) markFailed(_ context.Context, _, nodeToken, objToken, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if nodeToken = strings.TrimSpace(nodeToken); nodeToken != "" {
		m.byNode[nodeToken] = memNodeRec{status: larkDocNodeStatusFailed, objToken: strings.TrimSpace(objToken)}
	}
	if objToken = strings.TrimSpace(objToken); objToken != "" {
		m.byObj[objToken] = memNodeRec{status: larkDocNodeStatusFailed, objToken: objToken}
	}
	return nil
}

func (m *memLarkDocStore) markSkipped(_ context.Context, _, nodeToken, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if nodeToken = strings.TrimSpace(nodeToken); nodeToken != "" {
		m.byNode[nodeToken] = memNodeRec{status: larkDocNodeStatusSkipped}
	}
	return nil
}

func (m *memLarkDocStore) load(context.Context) (larkDocWalkCursor, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur, nil
}

func (m *memLarkDocStore) save(_ context.Context, cur larkDocWalkCursor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cur = cur
	return nil
}

func (m *memLarkDocStore) loadIncWatermark(context.Context) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.incWM, nil
}

func (m *memLarkDocStore) saveIncWatermark(_ context.Context, t time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.incWM = t
	return nil
}

type larkDocDBStore struct {
	db *gorm.DB
}

func (s larkDocDBStore) storedOK(ctx context.Context, token string) bool {
	_, _, ok := s.lookupOK(ctx, token)
	return ok
}

func (s larkDocDBStore) lookupOK(ctx context.Context, token string) (string, time.Time, bool) {
	token = strings.TrimSpace(token)
	if s.db == nil || token == "" {
		return "", time.Time{}, false
	}
	var objToken string
	var at sql.NullTime
	err := s.db.WithContext(ctx).Raw(
		`SELECT obj_token, subscribed_at FROM lark_doc_wiki_nodes WHERE (node_token = ? OR obj_token = ?) AND status = ? LIMIT 1`,
		token, token, larkDocNodeStatusOK,
	).Row().Scan(&objToken, &at)
	if err != nil {
		return "", time.Time{}, false
	}
	subscribedAt := time.Time{}
	if at.Valid {
		subscribedAt = at.Time
	}
	return strings.TrimSpace(objToken), subscribedAt, true
}

func (s larkDocDBStore) markOK(ctx context.Context, spaceID, nodeToken, objToken, objType string) error {
	return s.upsert(ctx, spaceID, nodeToken, objToken, objType, larkDocNodeStatusOK, "", true)
}

func (s larkDocDBStore) markFailed(ctx context.Context, spaceID, nodeToken, objToken, errMsg string) error {
	return s.upsert(ctx, spaceID, nodeToken, objToken, "", larkDocNodeStatusFailed, errMsg, false)
}

func (s larkDocDBStore) markSkipped(ctx context.Context, spaceID, nodeToken, objType string) error {
	return s.upsert(ctx, spaceID, nodeToken, "", objType, larkDocNodeStatusSkipped, "", false)
}

func (s larkDocDBStore) upsert(ctx context.Context, spaceID, nodeToken, objToken, objType, status, errMsg string, subscribed bool) error {
	if s.db == nil {
		return nil
	}
	spaceID = strings.TrimSpace(spaceID)
	nodeToken = strings.TrimSpace(nodeToken)
	if spaceID == "" || nodeToken == "" {
		return nil
	}
	subSQL := "NULL"
	if subscribed {
		subSQL = "now()"
	}
	return s.db.WithContext(ctx).Exec(`
INSERT INTO lark_doc_wiki_nodes
    (space_id, node_token, obj_token, obj_type, status, last_error, attempted_at, subscribed_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, now(), `+subSQL+`, now(), now())
ON CONFLICT (space_id, node_token) DO UPDATE SET
    obj_token = excluded.obj_token,
    obj_type = excluded.obj_type,
    status = excluded.status,
    last_error = excluded.last_error,
    attempted_at = now(),
    subscribed_at = excluded.subscribed_at,
    updated_at = now()`,
		spaceID, nodeToken, strings.TrimSpace(objToken), strings.TrimSpace(objType), status, errMsg,
	).Error
}

func (s larkDocDBStore) load(ctx context.Context) (larkDocWalkCursor, error) {
	var empty larkDocWalkCursor
	if s.db == nil {
		return empty, nil
	}
	var raw string
	if err := s.db.WithContext(ctx).Raw(
		`SELECT payload FROM lark_doc_sync_cursors WHERE name = ?`, larkDocCursorName,
	).Scan(&raw).Error; err != nil {
		return empty, err
	}
	if strings.TrimSpace(raw) == "" {
		return empty, nil
	}
	var cur larkDocWalkCursor
	if err := json.Unmarshal([]byte(raw), &cur); err != nil {
		return empty, err
	}
	return cur, nil
}

func (s larkDocDBStore) save(ctx context.Context, cur larkDocWalkCursor) error {
	raw, err := json.Marshal(cur)
	if err != nil {
		return err
	}
	return s.saveNamed(ctx, larkDocCursorName, string(raw))
}

func (s larkDocDBStore) loadIncWatermark(ctx context.Context) (time.Time, error) {
	var empty time.Time
	if s.db == nil {
		return empty, nil
	}
	var raw string
	if err := s.db.WithContext(ctx).Raw(
		`SELECT payload FROM lark_doc_sync_cursors WHERE name = ?`, larkDocIncCursorName,
	).Scan(&raw).Error; err != nil {
		return empty, err
	}
	if strings.TrimSpace(raw) == "" {
		return empty, nil
	}
	var cur struct {
		WatermarkUnix int64 `json:"watermark_unix"`
	}
	if err := json.Unmarshal([]byte(raw), &cur); err != nil {
		return empty, err
	}
	if cur.WatermarkUnix <= 0 {
		return empty, nil
	}
	return time.Unix(cur.WatermarkUnix, 0), nil
}

func (s larkDocDBStore) saveIncWatermark(ctx context.Context, t time.Time) error {
	if t.IsZero() {
		return nil
	}
	raw, err := json.Marshal(map[string]int64{"watermark_unix": t.Unix()})
	if err != nil {
		return err
	}
	return s.saveNamed(ctx, larkDocIncCursorName, string(raw))
}

func (s larkDocDBStore) saveNamed(ctx context.Context, name, payload string) error {
	if s.db == nil {
		return nil
	}
	return s.db.WithContext(ctx).Exec(`
INSERT INTO lark_doc_sync_cursors (name, payload, updated_at)
VALUES (?, ?, now())
ON CONFLICT (name) DO UPDATE SET payload = excluded.payload, updated_at = now()`,
		name, payload,
	).Error
}

func larkDocLeaseNameForApp(appID string) string {
	sum := sha256.Sum256([]byte(larkDocLeaseNamePrefix + "\x00" + strings.TrimSpace(appID)))
	return larkDocLeaseNamePrefix + "-" + hex.EncodeToString(sum[:12])
}
