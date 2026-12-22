package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AbeeGroupMembershipState string

const (
	AbeeGroupUnknown AbeeGroupMembershipState = "unknown"
	AbeeGroupJoined  AbeeGroupMembershipState = "joined"
	AbeeGroupLeft    AbeeGroupMembershipState = "left"
)

type AbeeGroupMembershipStatus struct {
	State          AbeeGroupMembershipState
	Generation     int
	FirstSeenAt    time.Time
	JoinedAt       time.Time
	LastLeftAt     time.Time
	LastObservedAt time.Time
}

// AbeeDailyChatCandidate is an inventory row, not permission to enqueue or
// send. The consumer must retain the generation and recheck membership at
// every later side-effect boundary.
type AbeeDailyChatCandidate struct {
	ChatID     string    `json:"chat_id"`
	Scope      string    `json:"scope"`
	Generation int       `json:"generation"`
	JoinedAt   time.Time `json:"joined_at"`
}

type AbeeGroupMembershipRepository struct{ db *gorm.DB }

func NewAbeeGroupMembershipRepository(db *gorm.DB) *AbeeGroupMembershipRepository {
	return &AbeeGroupMembershipRepository{db: db}
}

// DailyChatCandidates classifies one complete, fresh app-scoped membership
// snapshot. It includes ordinary joined groups without guessing a default
// requirement from their name. The budget fails closed instead of truncating.
func (r *AbeeGroupMembershipRepository) DailyChatCandidates(ctx context.Context, environment, appID string,
	now time.Time, maxAge time.Duration, maxChats int,
) ([]AbeeDailyChatCandidate, bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" ||
		now.IsZero() || maxAge <= 0 || maxChats < 1 || maxChats > 100000 {
		return nil, false, fmt.Errorf("Abee daily chat inventory requires scope, freshness and bounded budget")
	}
	var row struct {
		Fresh      bool   `gorm:"column:fresh"`
		Candidates string `gorm:"column:candidates"`
	}
	if err := r.db.WithContext(ctx).Raw(`
WITH fresh AS (
  SELECT refreshed_at FROM lark_abee_group_membership_refreshes
  WHERE environment = ? AND app_id = ? AND refreshed_at BETWEEN ? AND ?
), candidates AS (
  SELECT m.chat_id, m.generation, m.joined_at,
    CASE WHEN EXISTS (SELECT 1 FROM lark_chat_bindings b WHERE b.chat_id = m.chat_id
                            AND b.object_type = 'requirement' AND b.bind_source = 'auto' AND b.deleted_at IS NULL)
         THEN 'auto_requirement'
         WHEN EXISTS (SELECT 1 FROM lark_chat_bindings b WHERE b.chat_id = m.chat_id AND b.deleted_at IS NULL)
         THEN 'other_binding' ELSE 'unbound' END AS scope
  FROM lark_abee_group_memberships m JOIN fresh f ON TRUE
  WHERE m.environment = ? AND m.app_id = ? AND m.state = 'joined'
  ORDER BY m.chat_id LIMIT ?
)
SELECT EXISTS(SELECT 1 FROM fresh) AS fresh,
  coalesce(jsonb_agg(to_jsonb(candidates) ORDER BY candidates.chat_id), '[]'::jsonb)::text AS candidates
FROM candidates`, environment, appID, now.UTC().Add(-maxAge), now.UTC(), environment, appID, maxChats+1).Scan(&row).Error; err != nil {
		return nil, false, fmt.Errorf("list Abee daily chat candidates: %w", err)
	}
	if !row.Fresh {
		return nil, false, nil
	}
	var candidates []AbeeDailyChatCandidate
	if err := json.Unmarshal([]byte(row.Candidates), &candidates); err != nil || len(candidates) > maxChats {
		return nil, false, fmt.Errorf("Abee daily chat inventory is invalid or exceeds budget")
	}
	for _, candidate := range candidates {
		if candidate.ChatID == "" || candidate.Generation < 1 || candidate.JoinedAt.IsZero() {
			return nil, false, fmt.Errorf("Abee daily chat inventory contains invalid membership")
		}
	}
	return candidates, true, nil
}

// abeeMembershipZone 与日报自然日（UTC+8）一致。
var abeeMembershipZone = time.FixedZone("UTC+08:00", 8*60*60)

func abeeMembershipDayStart(at time.Time) time.Time {
	local := at.In(abeeMembershipZone)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, abeeMembershipZone)
}

// ApplyCompleteSnapshot replaces membership only after a successful complete
// ListChats result. A serialized refresh watermark rejects late older results;
// failed pagination must never call this method.
func (r *AbeeGroupMembershipRepository) ApplyCompleteSnapshot(ctx context.Context, environment, appID string, chatIDs []string, observedAt time.Time) (bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || observedAt.IsZero() {
		return false, fmt.Errorf("Abee membership snapshot requires database, scope and time")
	}
	seen := make(map[string]bool, len(chatIDs))
	for _, id := range chatIDs {
		if strings.TrimSpace(id) == "" || id != strings.TrimSpace(id) || seen[id] {
			return false, fmt.Errorf("Abee membership snapshot has invalid chat identity")
		}
		seen[id] = true
	}
	if chatIDs == nil {
		chatIDs = []string{}
	}
	encoded, err := json.Marshal(chatIDs)
	if err != nil {
		return false, err
	}
	applied := false
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lockKey := "abee-membership:" + environment + ":" + appID
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext(?)::bigint)`, lockKey).Error; err != nil {
			return err
		}
		claimed := tx.Exec(`
INSERT INTO lark_abee_group_membership_refreshes (environment, app_id, refreshed_at)
VALUES (?, ?, ?)
ON CONFLICT (environment, app_id) DO UPDATE SET refreshed_at = EXCLUDED.refreshed_at
WHERE lark_abee_group_membership_refreshes.refreshed_at < EXCLUDED.refreshed_at`, environment, appID, observedAt.UTC())
		if claimed.Error != nil {
			return claimed.Error
		}
		if claimed.RowsAffected == 0 {
			return nil
		}
		// joined_at 是日报和待办读取群消息的起点，不是轮询看到群的时刻（那个记在 first_seen_at）。
		// 只要 Abee 在群里，进群当天的消息（含进群前的）都要处理，所以新入群从观察当天零点起算；
		// 同一天退群后重进时不早于上次退群时刻，避免重复处理上一代已经覆盖的消息。
		// 表约束要求 first_seen_at <= joined_at，新行的 first_seen_at 同取当天零点（无其他读取方）。
		dayStart := abeeMembershipDayStart(observedAt).UTC()
		if err := tx.Exec(`
INSERT INTO lark_abee_group_memberships
  (environment, app_id, chat_id, state, first_seen_at, joined_at, last_observed_at, generation)
SELECT ?, ?, ids.chat_id, 'joined', ?, ?, ?, 1
FROM jsonb_array_elements_text(?::jsonb) AS ids(chat_id)
ON CONFLICT (environment, app_id, chat_id) DO UPDATE SET
  state = 'joined',
  joined_at = CASE WHEN lark_abee_group_memberships.state = 'left'
                   THEN GREATEST(EXCLUDED.joined_at, lark_abee_group_memberships.last_left_at)
                   ELSE lark_abee_group_memberships.joined_at END,
  generation = CASE WHEN lark_abee_group_memberships.state = 'left'
                    THEN lark_abee_group_memberships.generation + 1 ELSE lark_abee_group_memberships.generation END,
  last_observed_at = EXCLUDED.last_observed_at`, environment, appID, dayStart, dayStart, observedAt.UTC(), string(encoded)).Error; err != nil {
			return err
		}
		if err := tx.Exec(`
UPDATE lark_abee_group_memberships
SET state = 'left', last_left_at = ?, last_observed_at = ?
WHERE environment = ? AND app_id = ? AND state = 'joined' AND last_observed_at < ?`,
			observedAt.UTC(), observedAt.UTC(), environment, appID, observedAt.UTC()).Error; err != nil {
			return err
		}
		applied = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("apply Abee membership snapshot: %w", err)
	}
	return applied, nil
}

// Status uses a caller-supplied freshness budget. A stale successful snapshot
// cannot authorize a new read, task creation or group delivery.
func (r *AbeeGroupMembershipRepository) Status(ctx context.Context, environment, appID, chatID string, now time.Time, maxAge time.Duration) (AbeeGroupMembershipStatus, error) {
	unknown := AbeeGroupMembershipStatus{State: AbeeGroupUnknown}
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || now.IsZero() || maxAge <= 0 {
		return unknown, fmt.Errorf("Abee membership status requires scope, time and freshness budget")
	}
	var row struct {
		Fresh          bool       `gorm:"column:fresh"`
		State          string     `gorm:"column:state"`
		Generation     int        `gorm:"column:generation"`
		FirstSeenAt    time.Time  `gorm:"column:first_seen_at"`
		JoinedAt       time.Time  `gorm:"column:joined_at"`
		LastLeftAt     *time.Time `gorm:"column:last_left_at"`
		LastObservedAt time.Time  `gorm:"column:last_observed_at"`
	}
	if err := r.db.WithContext(ctx).Raw(`
WITH fresh AS (
  SELECT refreshed_at FROM lark_abee_group_membership_refreshes
  WHERE environment = ? AND app_id = ? AND refreshed_at BETWEEN ? AND ?
)
SELECT TRUE AS fresh, coalesce(m.state, 'left') AS state,
  coalesce(m.generation, 0) AS generation, m.first_seen_at, m.joined_at,
  m.last_left_at, m.last_observed_at
FROM fresh AS f
LEFT JOIN lark_abee_group_memberships AS m
  ON m.environment = ? AND m.app_id = ? AND m.chat_id = ?`,
		environment, appID, now.UTC().Add(-maxAge), now.UTC(), environment, appID, chatID).Scan(&row).Error; err != nil {
		return unknown, fmt.Errorf("read Abee membership state: %w", err)
	}
	if !row.Fresh {
		return unknown, nil
	}
	status := AbeeGroupMembershipStatus{State: AbeeGroupLeft, Generation: row.Generation, FirstSeenAt: row.FirstSeenAt, JoinedAt: row.JoinedAt, LastObservedAt: row.LastObservedAt}
	if row.State == string(AbeeGroupJoined) {
		status.State = AbeeGroupJoined
	}
	if row.LastLeftAt != nil {
		status.LastLeftAt = *row.LastLeftAt
	}
	return status, nil
}

// JoinedChats exposes only one fresh, complete app-scoped snapshot. An empty
// fresh list differs from unknown membership after refresh failure or expiry.
func (r *AbeeGroupMembershipRepository) JoinedChats(ctx context.Context, environment, appID string, now time.Time, maxAge time.Duration) ([]string, bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || now.IsZero() || maxAge <= 0 {
		return nil, false, fmt.Errorf("Abee joined chats require database, scope, time and freshness budget")
	}
	var row struct {
		Fresh   bool   `gorm:"column:fresh"`
		ChatIDs string `gorm:"column:chat_ids"`
	}
	if err := r.db.WithContext(ctx).Raw(`
WITH fresh AS (
  SELECT refreshed_at FROM lark_abee_group_membership_refreshes
  WHERE environment = ? AND app_id = ? AND refreshed_at BETWEEN ? AND ?
)
SELECT EXISTS(SELECT 1 FROM fresh) AS fresh,
  coalesce(jsonb_agg(m.chat_id ORDER BY m.chat_id)
    FILTER (WHERE m.chat_id IS NOT NULL), '[]'::jsonb)::text AS chat_ids
FROM fresh AS f
LEFT JOIN lark_abee_group_memberships AS m
  ON m.environment = ? AND m.app_id = ? AND m.state = 'joined'`,
		environment, appID, now.UTC().Add(-maxAge), now.UTC(), environment, appID).Scan(&row).Error; err != nil {
		return nil, false, fmt.Errorf("list fresh Abee joined chats: %w", err)
	}
	if !row.Fresh {
		return nil, false, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(row.ChatIDs), &ids); err != nil {
		return nil, false, fmt.Errorf("decode fresh Abee joined chats: %w", err)
	}
	return ids, true, nil
}
