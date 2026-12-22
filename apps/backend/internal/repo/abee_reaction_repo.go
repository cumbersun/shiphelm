package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gorm.io/gorm"
)

type AbeeReactionReceipt struct {
	EventID      string
	ChatID       string
	MessageID    string
	OperatorID   string
	OperatorType string
	EmojiType    string
	ActionTime   time.Time
	Removed      bool
}
type AbeeReactionClaim struct {
	Environment string
	AppID       string
	ChatID      string
	MessageID   string
	Generation  int64
	LeaseID     string
}
type AbeeReactionRepository struct {
	allChats           bool
	db                 *gorm.DB
	environment, appID string
	chatIDs            []string
}

func NewAbeeReactionRepository(db *gorm.DB, environment, appID string, chatIDs []string) *AbeeReactionRepository {
	return &AbeeReactionRepository{db: db, environment: environment, appID: appID, chatIDs: append([]string(nil), chatIDs...)}
}

// NewAbeeAllChatReactionRepository requires explicit opt-in for test; app and environment remain exact.
func NewAbeeAllChatReactionRepository(db *gorm.DB, environment, appID string) *AbeeReactionRepository {
	return &AbeeReactionRepository{db: db, environment: environment, appID: appID, allChats: true}
}
func (r *AbeeReactionRepository) valid() bool {
	if r == nil || r.db == nil || r.environment == "" || r.appID == "" || len(r.chatIDs) > 16 || (r.environment != "prod" && !(r.environment == "test" && r.allChats) && len(r.chatIDs) == 0) {
		return false
	}
	if r.allChats && ((r.environment != "prod" && r.environment != "test") || len(r.chatIDs) != 0) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range r.chatIDs {
		if !strings.HasPrefix(id, "oc_") || len(id) <= 3 || id != strings.TrimSpace(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
func (r *AbeeReactionRepository) allows(chatID string) bool {
	if !strings.HasPrefix(chatID, "oc_") || len(chatID) <= 3 || chatID != strings.TrimSpace(chatID) {
		return false
	}
	if len(r.chatIDs) == 0 {
		return r.environment == "prod" || (r.environment == "test" && r.allChats)
	}
	for _, id := range r.chatIDs {
		if id == chatID {
			return true
		}
	}
	return false
}

// Observe accepts metadata after the caller has resolved and authorized the
// original message. The receipt and dirty generation commit atomically.
func (r *AbeeReactionRepository) Observe(ctx context.Context, e AbeeReactionReceipt) (bool, error) {
	if !r.valid() || !r.allows(e.ChatID) || e.EventID == "" || e.MessageID == "" || e.OperatorID == "" || e.EmojiType == "" || e.ActionTime.IsZero() || (e.OperatorType != "user" && e.OperatorType != "app") {
		return false, fmt.Errorf("invalid reaction receipt scope or evidence")
	}
	added := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Exec(`INSERT INTO lark_abee_message_reaction_events(environment,app_id,event_id,chat_id,message_id,operator_id,operator_type,emoji_type,action_time,removed)VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(environment,app_id,event_id)DO NOTHING`, r.environment, r.appID, e.EventID, e.ChatID, e.MessageID, e.OperatorID, e.OperatorType, e.EmojiType, e.ActionTime.UTC(), e.Removed)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			var same bool
			if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM lark_abee_message_reaction_events WHERE environment=? AND app_id=? AND event_id=? AND chat_id=? AND message_id=? AND operator_id=? AND operator_type=? AND emoji_type=? AND action_time=? AND removed=?)`, r.environment, r.appID, e.EventID, e.ChatID, e.MessageID, e.OperatorID, e.OperatorType, e.EmojiType, e.ActionTime.UTC(), e.Removed).Scan(&same).Error; err != nil {
				return err
			}
			if !same {
				return fmt.Errorf("reaction event identity conflicts with receipt")
			}
			return nil
		}
		added = true
		return tx.Exec(`INSERT INTO lark_abee_message_reaction_sources(environment,app_id,chat_id,message_id)VALUES(?,?,?,?) ON CONFLICT(environment,app_id,chat_id,message_id)DO UPDATE SET generation=lark_abee_message_reaction_sources.generation+1,available_at=now(),updated_at=now()`, r.environment, r.appID, e.ChatID, e.MessageID).Error
	})
	return added && err == nil, err
}

// Claim coalesces notifications. It never interprets add/delete arrival order.
func (r *AbeeReactionRepository) Claim(ctx context.Context, limit, leaseSeconds int) ([]AbeeReactionClaim, error) {
	if !r.valid() || limit < 1 || limit > 16 || leaseSeconds < 30 || leaseSeconds > 300 {
		return nil, fmt.Errorf("reaction claim requires scoped bounded batch and lease")
	}
	filter := ""
	args := []any{r.environment, r.appID}
	if len(r.chatIDs) > 0 {
		filter = " AND chat_id IN ?"
		args = append(args, r.chatIDs)
	}
	args = append(args, limit, leaseSeconds)
	var out []AbeeReactionClaim
	err := r.db.WithContext(ctx).Raw(`WITH candidates AS(SELECT environment,app_id,chat_id,message_id FROM lark_abee_message_reaction_sources WHERE environment=? AND app_id=?`+filter+` AND generation>applied_generation AND available_at<=now() AND (locked_until IS NULL OR locked_until<=now()) ORDER BY available_at,message_id LIMIT ? FOR UPDATE SKIP LOCKED) UPDATE lark_abee_message_reaction_sources s SET lease_id=gen_random_uuid(),locked_until=now()+make_interval(secs=>?),updated_at=now() FROM candidates c WHERE (s.environment,s.app_id,s.chat_id,s.message_id)=(c.environment,c.app_id,c.chat_id,c.message_id) RETURNING s.environment,s.app_id,s.chat_id,s.message_id,s.generation,s.lease_id::text`, args...).Scan(&out).Error
	return out, err
}
func (r *AbeeReactionRepository) validClaim(c AbeeReactionClaim) bool {
	return r.valid() && c.Environment == r.environment && c.AppID == r.appID && r.allows(c.ChatID) && c.MessageID != "" && c.Generation > 0 && c.LeaseID != ""
}

// Complete persists only a complete current-set read. A newer notification
// releases this lease for re-read but cannot commit the old snapshot.
func (r *AbeeReactionRepository) Complete(ctx context.Context, c AbeeReactionClaim, snapshot []byte) (bool, error) {
	var items []larkopenapi.MessageReaction
	if !r.validClaim(c) || len(snapshot) > 256*1024 || !strings.HasPrefix(strings.TrimSpace(string(snapshot)), "[") || json.Unmarshal(snapshot, &items) != nil {
		return false, fmt.Errorf("invalid reaction claim or complete snapshot")
	}
	normalized, err := larkopenapi.CanonicalMessageReactions(items)
	if err != nil {
		return false, err
	}
	hash := sha256.Sum256(normalized)
	var result struct{ Applied bool }
	tx := r.db.WithContext(ctx).Raw(`UPDATE lark_abee_message_reaction_sources SET snapshot=CASE WHEN generation=? THEN ?::jsonb ELSE snapshot END,snapshot_version=CASE WHEN generation=? THEN ? ELSE snapshot_version END,checked_at=CASE WHEN generation=? THEN clock_timestamp() ELSE checked_at END,applied_generation=CASE WHEN generation=? THEN generation ELSE applied_generation END,lease_id=NULL,locked_until=NULL,available_at=now(),last_error_code='',updated_at=now() WHERE environment=? AND app_id=? AND chat_id=? AND message_id=? AND lease_id=?::uuid AND locked_until>now() RETURNING generation=? AS applied`, c.Generation, string(normalized), c.Generation, hex.EncodeToString(hash[:]), c.Generation, c.Generation, c.Environment, c.AppID, c.ChatID, c.MessageID, c.LeaseID, c.Generation).Scan(&result)
	return tx.RowsAffected == 1 && result.Applied, tx.Error
}
func (r *AbeeReactionRepository) Retry(ctx context.Context, c AbeeReactionClaim, delay time.Duration, code string) (bool, error) {
	if !r.validClaim(c) || delay < time.Second || delay > 10*time.Minute || code == "" || !validAbeeDailySummaryErrorCode(code) {
		return false, fmt.Errorf("invalid reaction retry")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_message_reaction_sources SET lease_id=NULL,locked_until=NULL,available_at=now()+make_interval(secs=>?),last_error_code=?,updated_at=now() WHERE environment=? AND app_id=? AND chat_id=? AND message_id=? AND lease_id=?::uuid AND locked_until>now()`, delay.Seconds(), code, c.Environment, c.AppID, c.ChatID, c.MessageID, c.LeaseID)
	return result.RowsAffected == 1, result.Error
}

// CompleteRecalled records explicit original-message deletion, not an empty
// reaction set. Keep the last successful snapshot and its check time as history.
func (r *AbeeReactionRepository) CompleteRecalled(ctx context.Context, c AbeeReactionClaim) (bool, error) {
	if !r.validClaim(c) {
		return false, fmt.Errorf("invalid recalled reaction source claim")
	}
	var result struct{ Applied bool }
	tx := r.db.WithContext(ctx).Raw(`UPDATE lark_abee_message_reaction_sources SET applied_generation=CASE WHEN generation=? THEN generation ELSE applied_generation END,last_error_code=CASE WHEN generation=? THEN 'SOURCE_RECALLED' ELSE last_error_code END,lease_id=NULL,locked_until=NULL,available_at=now(),updated_at=now() WHERE environment=? AND app_id=? AND chat_id=? AND message_id=? AND lease_id=?::uuid AND locked_until>now() RETURNING generation=? AS applied`, c.Generation, c.Generation, c.Environment, c.AppID, c.ChatID, c.MessageID, c.LeaseID, c.Generation).Scan(&result)
	return tx.RowsAffected == 1 && result.Applied, tx.Error
}

// ObserveSourceRecall consumes the app's explicit recall notification for an
// already-known reaction source. It invalidates in-flight reads atomically and
// never invents an empty successful reaction snapshot or an unknown source row.
func (r *AbeeReactionRepository) ObserveSourceRecall(ctx context.Context, chatID, messageID string) (bool, error) {
	if !r.valid() || !r.allows(chatID) || messageID == "" {
		return false, fmt.Errorf("invalid reaction source recall scope")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_message_reaction_sources SET generation=generation+1,applied_generation=generation+1,lease_id=NULL,locked_until=NULL,last_error_code='SOURCE_RECALLED',updated_at=now() WHERE environment=? AND app_id=? AND chat_id=? AND message_id=? AND last_error_code<>'SOURCE_RECALLED'`, r.environment, r.appID, chatID, messageID)
	return result.RowsAffected == 1, result.Error
}
