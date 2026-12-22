package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// A draft is never a send intent or a published baseline. Empty discussion
// drafts must survive until the task facts are read at publication time.
type AbeeDailyBodySource struct {
	// Deleted records negative evidence already known before generation.
	Deleted            bool   `json:"deleted,omitempty"`
	ContainerMessageID string `json:"container_message_id,omitempty"`
	MessageID          string `json:"message_id"`
	ChatID             string `json:"chat_id"`
	Version            string `json:"version"`
}
type AbeeDailyBodySourceCheck struct {
	Outcome   string    `json:"outcome"`
	CheckedAt time.Time `json:"checked_at"`
	Expected  int       `json:"expected"`
	Checked   int       `json:"checked"`
	// Sources that could not be read again, and sources that were edited or recalled.
	UnreadMessageIDs  []string `json:"unread_message_ids,omitempty"`
	ChangedMessageIDs []string `json:"changed_message_ids,omitempty"`
}

// AbeeDailyEvidenceLink preserves an original named business link without
// claiming the destination was read or its business state was verified.
type AbeeDailyEvidenceLink struct {
	Label           string `json:"label"`
	URL             string `json:"url"`
	SourceMessageID string `json:"source_message_id"`
}

// Display facts are produced only after source and object-link validation in
// Backend. They retain enough provenance to compose the final card after GETs.
type AbeeDailyDisplayFact struct {
	EvidenceLinks       []AbeeDailyEvidenceLink `json:"evidence_links,omitempty"`
	Key                 string                  `json:"key"`
	Category            string                  `json:"category"`
	Title               string                  `json:"title"`
	Conclusion          string                  `json:"conclusion"`
	SourceMessageIDs    []string                `json:"source_message_ids"`
	Reference           string                  `json:"reference,omitempty"`
	ObjectURL           string                  `json:"object_url,omitempty"`
	ObjectType          string                  `json:"object_type,omitempty"`
	ObjectID            string                  `json:"object_id,omitempty"`
	SyncedMessageID     string                  `json:"synced_message_id,omitempty"`
	SourceURL           string                  `json:"source_url,omitempty"`
	SourceRootMessageID string                  `json:"source_root_message_id,omitempty"`
	SyncedAt            time.Time               `json:"synced_at"`
	StrongBlocker       bool                    `json:"strong_blocker,omitempty"`
}
type AbeeDailyRegenerationRecord struct {
	BaseCard      json.RawMessage           `json:"base_card"`
	StateSnapshot json.RawMessage           `json:"state_snapshot"`
	BodySources   []AbeeDailyBodySource     `json:"body_sources"`
	Check         *AbeeDailyBodySourceCheck `json:"check"`
}

type AbeeDailyDeliveryDraft struct {
	GenerationEvidence  json.RawMessage               `json:"generation_evidence,omitempty"`
	RegenerationCount   int                           `json:"regeneration_count,omitempty"`
	RegenerationHistory []AbeeDailyRegenerationRecord `json:"regeneration_history,omitempty"`
	// Backend-resolved identities; never taken from model-produced markup.
	MentionNames          map[string]string          `json:"mention_names,omitempty"`
	FactsLayout           bool                       `json:"facts_layout,omitempty"`
	DisplayFacts          []AbeeDailyDisplayFact     `json:"display_facts,omitempty"`
	BodySources           []AbeeDailyBodySource      `json:"body_sources,omitempty"`
	BodySourcesComplete   bool                       `json:"body_sources_complete,omitempty"`
	PreviousStateSnapshot json.RawMessage            `json:"previous_state_snapshot,omitempty"`
	SourceCheck           *AbeeDailyBodySourceCheck  `json:"source_check,omitempty"`
	Version               int                        `json:"version"`
	BaseCard              json.RawMessage            `json:"base_card"`
	StateSnapshot         json.RawMessage            `json:"state_snapshot"`
	NoPublishReason       string                     `json:"no_publish_reason"`
	BindingVersion        string                     `json:"binding_version"`
	ObjectReferences      []AbeeDailyObjectReference `json:"object_references,omitempty"`
	ObjectCampaignID      string                     `json:"object_campaign_id,omitempty"`
}

type AbeeDailyDraftClaim struct {
	Job                    AbeeDailySummaryJob
	Draft                  AbeeDailyDeliveryDraft
	LeaseID                string
	Attempt                int
	ObjectSnapshot         []byte
	DiscardDiscussionState bool
	BodySourceCheck        *AbeeDailyBodySourceCheck
}

type AbeeDailyTwoPhaseDeliveryRepository interface {
	StageDraft(context.Context, AbeeDailySummaryJob, AbeeDailyDeliveryDraft, time.Time) error
	ClaimDraft(context.Context) (*AbeeDailyDraftClaim, error)
	RetryDraft(context.Context, AbeeDailyDraftClaim, string) error
	FreezeDraft(context.Context, AbeeDailyDraftClaim, string, []byte, time.Time, string) (*AbeeDailyQueuedDelivery, error)
}

func (r *abeeDailyQueuedDeliveryRepository) draftScope(alias string) (string, []any) {
	q := alias + `.environment = ? AND ` + alias + `.app_id = ? AND ` + alias + `.group_scope = 'auto_requirement' AND ` + alias + `.run_kind = ?`
	if r.ordinary {
		q = strings.Replace(q, "group_scope = 'auto_requirement'", "group_scope = 'unbound'", 1)
	}
	a := []any{r.environment, r.appID, r.runKind()}
	if r.chatID != "" {
		q += " AND " + alias + ".chat_id = ?"
		a = append(a, r.chatID)
	}
	if r.debugMode {
		if r.debugRecurring {
			q += " AND " + alias + ".debug_run_id = ? || '-' || to_char(" + alias + ".window_start AT TIME ZONE 'Asia/Taipei', 'YYYYMMDD-HH24MI') AND now() < ?"
			a = append(a, r.debugRunID, r.debugUntil)
		} else {
			q += " AND " + alias + ".debug_run_id = ?"
			a = append(a, r.debugRunID)
		}
	} else {
		q += " AND " + alias + ".debug_run_id = ''"
	}
	if r.requirementScope != nil {
		qualifier, args := r.requirementScope.jobQualifier(alias)
		q += " AND " + qualifier
		a = append(a, args...)
	}
	return q, a
}

func (r *abeeDailyQueuedDeliveryRepository) validDraftRepo() bool {
	if r != nil && r.requirementScope != nil && !r.requirementScope.active() {
		return false
	}
	return r != nil && (!r.formalAllChats || !r.debugMode && (r.environment == "prod" || r.environment == "test")) && r.db != nil && r.environment != "" && r.appID != "" && (!r.ordinary || ordinarySafeChatID.MatchString(r.chatID) && r.membershipMaxAge >= time.Second && r.membershipMaxAge <= time.Hour && (r.debugRunID == "" || ordinarySafeRunID.MatchString(r.debugRunID))) && (!r.debugMode || r.environment == "test" && r.debugRunID != "") && (!r.debugRecurring || r.debugMode && (!r.ordinary || strings.HasSuffix(r.debugRunID, "-daily")) && ordinarySafeRunID.MatchString(r.debugRunID) && !r.debugUntil.IsZero())
}

// Binding IDs and source object identities fence unbind/rebind while reading
// external task state. This does not pretend to make Lark membership atomic.
func dailyBindingVersion(tx *gorm.DB, chat string, scopes ...*abeeDailyRequirementDebugScope) (string, error) {
	var scope *abeeDailyRequirementDebugScope
	if len(scopes) > 0 {
		scope = scopes[0]
	}
	if scope.active() {
		var raw string
		err := tx.Raw(`SELECT coalesce(string_agg(CASE WHEN b.bind_source='manual' THEN 'manual:'||coalesce(b.created_by::text,'')||':' ELSE '' END || b.id::text||':'||b.object_id::text||':'||extract(epoch FROM b.created_at)::text,',' ORDER BY b.id),'') FROM lark_chat_bindings b WHERE b.chat_id=? AND b.object_type='requirement' AND b.deleted_at IS NULL AND `+scope.bindingPredicate("b"), chat).Scan(&raw).Error
		if err != nil || raw == "" {
			return "", fmt.Errorf("active daily group binding unavailable")
		}
		return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))), nil
	}
	var raw string
	err := tx.Raw(`SELECT coalesce(string_agg(id::text || ':' || object_id::text || ':' || extract(epoch FROM created_at)::text, ',' ORDER BY id), '') FROM lark_chat_bindings WHERE chat_id = ? AND object_type = 'requirement' AND bind_source = 'auto' AND deleted_at IS NULL`, chat).Scan(&raw).Error
	if err != nil || raw == "" {
		return "", fmt.Errorf("active daily group binding unavailable")
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))), nil
}

func validateDailyDeliveryDraft(d AbeeDailyDeliveryDraft) error {
	if d.RegenerationCount < 0 || d.RegenerationCount > maxAbeeDailySummaryAttempts || len(d.RegenerationHistory) != d.RegenerationCount || len(d.GenerationEvidence) > 8*1024*1024 || len(d.GenerationEvidence) > 0 && !json.Valid(d.GenerationEvidence) {
		return fmt.Errorf("invalid daily regeneration evidence")
	}
	if (d.Version != 1 && d.Version != 2) || validateAbeeDailySnapshot(d.StateSnapshot) != nil || ValidateDailyObjectReferences(d.ObjectReferences) != nil {
		return fmt.Errorf("invalid daily draft version or item state")
	}
	if d.Version == 2 && validateAbeeDailySnapshot(d.PreviousStateSnapshot) != nil {
		return fmt.Errorf("invalid previous daily state")
	}
	if len(d.BodySources) > 1000 || d.BodySourcesComplete && len(d.BodySources) == 0 {
		return fmt.Errorf("invalid daily body source scope")
	}
	seen := map[string]bool{}
	identities := map[string]bool{}
	roots := map[string]bool{}
	for _, source := range d.BodySources {
		if source.ContainerMessageID == "" {
			roots[source.MessageID] = true
		}
	}
	for _, s := range d.BodySources {
		identity := s.ContainerMessageID + "\x00" + s.MessageID
		if s.ContainerMessageID != "" && (!roots[s.ContainerMessageID] || s.ContainerMessageID == s.MessageID) {
			return fmt.Errorf("invalid daily forward container")
		}
		_, err := hex.DecodeString(s.Version)
		if !strings.HasPrefix(s.MessageID, "om_") || !strings.HasPrefix(s.ChatID, "oc_") || len(s.Version) != 64 || err != nil || identities[identity] {
			return fmt.Errorf("invalid daily body source version")
		}
		seen[s.MessageID] = true
		identities[identity] = true
	}
	if len(d.DisplayFacts) > 0 {
		if d.Version != 2 || !d.BodySourcesComplete || len(d.DisplayFacts) > 1000 || len(d.BaseCard) == 0 {
			return fmt.Errorf("invalid facts draft provenance")
		}
		keys := map[string]bool{}
		for _, f := range d.DisplayFacts {
			validCategory := f.Category == "important_change" || f.Category == "plan" || f.Category == "todo" || f.Category == "blocker" || f.Category == "stage_result"
			if strings.TrimSpace(f.Key) == "" || keys[f.Key] || !validCategory || strings.TrimSpace(f.Title) == "" || strings.TrimSpace(f.Conclusion) == "" || f.SyncedAt.IsZero() || len(f.SourceMessageIDs) == 0 || f.StrongBlocker && f.Category != "blocker" {
				return fmt.Errorf("invalid display fact")
			}
			keys[f.Key] = true
			ids := map[string]bool{}
			for _, id := range f.SourceMessageIDs {
				if !seen[id] || ids[id] {
					return fmt.Errorf("display fact source outside draft")
				}
				ids[id] = true
			}

			if f.SyncedMessageID != "" && !ids[f.SyncedMessageID] {
				return fmt.Errorf("display sync source outside fact")
			}
			if f.SourceRootMessageID != "" {
				syncChat, rootChat := "", ""
				for _, source := range d.BodySources {
					if source.ContainerMessageID != "" {
						continue
					}
					if source.MessageID == f.SyncedMessageID {
						syncChat = source.ChatID
					}
					if source.MessageID == f.SourceRootMessageID {
						rootChat = source.ChatID
					}
				}
				if f.SourceURL == "" || f.SourceRootMessageID == f.SyncedMessageID || syncChat == "" || rootChat != syncChat {
					return fmt.Errorf("topic navigation requires a same-chat frozen root source")
				}
			}
			if f.SourceURL != "" {
				u, err := url.Parse(f.SourceURL)
				sourceChat := ""
				for _, source := range d.BodySources {
					if source.MessageID == f.SyncedMessageID && source.ContainerMessageID == "" {
						sourceChat = source.ChatID
					}
				}
				if err != nil || u.Fragment != "" || !ids[f.SyncedMessageID] || sourceChat == "" {
					return fmt.Errorf("invalid display source URL")
				}
				if _, err = larkopenapi.TodoMessageSourceURL(larkopenapi.ChatMessage{MessageID: f.SyncedMessageID, ChatID: sourceChat, MessageAppLink: f.SourceURL}, sourceChat, u.Host); err != nil || strings.ContainsAny(f.SourceURL, "()<> \t\r\n") {
					return fmt.Errorf("invalid display source URL")
				}
			}
			if f.ObjectURL != "" {
				u, err := url.ParseRequestURI(f.ObjectURL)
				if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.ContainsAny(f.ObjectURL, "()<> \t\r\n") || f.Reference == "" {
					return fmt.Errorf("invalid display object URL")
				}
			}
		}
	}
	if len(d.BaseCard) == 0 || string(d.BaseCard) == "null" {
		if !validAbeeDailyNoPublishReason(d.NoPublishReason) {
			return fmt.Errorf("empty daily draft requires explicit no-change reason")
		}
	} else if !json.Valid(d.BaseCard) || d.NoPublishReason != "" {
		return fmt.Errorf("invalid daily draft card or decision")
	}
	return nil
}

func (r *abeeDailyQueuedDeliveryRepository) StageDraft(ctx context.Context, job AbeeDailySummaryJob, draft AbeeDailyDeliveryDraft, due time.Time) error {
	if !r.validDraftRepo() || validateClaimedAbeeDailySummaryJob(job) != nil || job.Environment != r.environment || job.AppID != r.appID || job.RunKind != r.runKind() || (r.chatID != "" && job.ChatID != r.chatID) || !r.matchesDebugJob(job) || due.IsZero() || validateDailyDeliveryDraft(draft) != nil {
		return fmt.Errorf("valid scoped daily generation claim and draft required")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		v := "ordinary"
		var err error
		if r.ordinary {
			qualified, e := r.ordinaryJobs(tx).OrdinaryDailyJobQualified(ctx, job, r.membershipMaxAge)
			if e != nil {
				return e
			}
			if !qualified {
				return fmt.Errorf("ordinary generation scope changed")
			}
		} else {
			v, err = dailyBindingVersion(tx, job.ChatID, r.requirementScope.forJob(job))
			if err != nil {
				return err
			}
		}
		draft.BindingVersion = v
		raw, err := json.Marshal(draft)
		if err != nil {
			return err
		}
		scopeName := "auto_requirement"
		if r.ordinary {
			scopeName = "unbound"
		}
		res := tx.Exec(`UPDATE lark_abee_daily_summary_jobs AS j SET delivery_draft = ?::jsonb, draft_ready_at = now(), status = 'READY_TO_SEND', phase = 'SENDING', available_at = ?, locked_until = NULL, updated_at = now()
WHERE j.id = ?::uuid AND j.environment = ? AND j.app_id = ? AND j.chat_id = ? AND j.run_kind = ? AND j.debug_run_id = ? AND j.group_scope = ?
 AND j.status = 'CLAIMED' AND j.attempt_count = ? AND j.locked_until > now()
 AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id=j.id AND NOT (i.status='PREPARED'))`, string(raw), due.UTC(), job.ID, job.Environment, job.AppID, job.ChatID, job.RunKind, job.DebugRunID, scopeName, job.AttemptCount)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("daily generation claim expired or intent already exists")
		}
		return nil
	})
}

const dailyDraftLeaseSeconds = 90
const dailyDraftMaxAttempts = 4

func (r *abeeDailyQueuedDeliveryRepository) ClaimDraft(ctx context.Context) (*AbeeDailyDraftClaim, error) {
	if !r.validDraftRepo() {
		return nil, fmt.Errorf("daily draft repository requires exact scope")
	}
	scope, args := r.draftScope("j")
	var claim *AbeeDailyDraftClaim
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE lark_abee_daily_summary_jobs AS j SET status='FAILED_FINAL', phase='DONE', last_error_code='DELIVERY_PREPARE_EXHAUSTED', delivery_lease_id=NULL, locked_until=NULL, updated_at=now() WHERE `+scope+` AND j.status='READY_TO_SEND' AND j.delivery_draft IS NOT NULL AND j.delivery_attempt_count>=4 AND NOT (`+dailyReplayAllowanceSQL("j", "j.delivery_attempt_count", dailyReplayPrepare, dailyDraftMaxAttempts)+`) AND j.last_error_code<>'LARK_RATE_LIMITED' AND (j.locked_until IS NULL OR j.locked_until<=now())`, args...).Error; err != nil {
			return err
		}
		var row struct {
			AbeeDailySummaryJob
			DeliveryAttempts int `gorm:"column:delivery_attempt_count"`
		}
		q := `SELECT j.* FROM lark_abee_daily_summary_jobs j WHERE ` + scope + ` AND j.status='READY_TO_SEND' AND j.delivery_draft IS NOT NULL AND j.available_at<=now() AND (j.delivery_attempt_count<4 OR ` + dailyReplayAllowanceSQL("j", "j.delivery_attempt_count", dailyReplayPrepare, dailyDraftMaxAttempts) + ` OR j.last_error_code='LARK_RATE_LIMITED') AND (j.locked_until IS NULL OR j.locked_until<=now()) AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id=j.id AND NOT (i.status='PREPARED'))
 AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_summary_jobs older WHERE older.environment=j.environment AND older.app_id=j.app_id AND older.chat_id=j.chat_id AND older.run_kind=j.run_kind AND older.debug_run_id=j.debug_run_id AND older.group_scope=j.group_scope AND older.membership_generation=j.membership_generation AND older.membership_joined_at IS NOT DISTINCT FROM j.membership_joined_at AND older.id<>j.id AND older.window_start<j.window_start AND ((older.status='CLAIMED' AND older.locked_until>now()) OR (older.status IN ('PENDING','RETRYABLE','INCOMPLETE','READY_TO_SEND') AND (older.available_at<=now() OR older.locked_until>now())))) ORDER BY j.available_at,j.created_at,j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED`
		if r.ordinary {
			predicate, values := r.ordinaryEligibilitySQL("j")
			q = strings.Replace(q, " ORDER BY j.available_at", " AND "+predicate+" ORDER BY j.available_at", 1)
			args = append(args, values...)
		}
		res := tx.Raw(q, args...).Scan(&row)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		var draft AbeeDailyDeliveryDraft
		if json.Unmarshal(row.DeliveryDraft, &draft) != nil || validateDailyDeliveryDraft(draft) != nil || draft.BindingVersion == "" {
			return fmt.Errorf("stored daily draft is invalid")
		}
		lease := uuid.NewString()
		if err := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET delivery_lease_id=?::uuid, delivery_attempt_count=delivery_attempt_count+1, locked_until=now()+make_interval(secs=>?), updated_at=now() WHERE id=?::uuid`, lease, dailyDraftLeaseSeconds, row.ID).Error; err != nil {
			return err
		}
		claim = &AbeeDailyDraftClaim{Job: row.AbeeDailySummaryJob, Draft: draft, LeaseID: lease, Attempt: row.DeliveryAttempts + 1}
		return nil
	})
	return claim, err
}

func (r *abeeDailyQueuedDeliveryRepository) RetryDraft(ctx context.Context, c AbeeDailyDraftClaim, code string) error {
	if !r.validDraftRepo() || c.LeaseID == "" || strings.TrimSpace(code) == "" {
		return fmt.Errorf("daily delivery claim and retry code required")
	}
	scope, args := r.draftScope("j")
	limit := dailyDraftMaxAttempts
	if dailyTestRepairJob(c.Job) {
		limit = dailyTestRepairMaxAttempts
	}
	a := []any{c.Attempt >= limit, dailyRepairErrorCode(c.Job, code), c.Job.ID, c.LeaseID}
	a = append(a, args...)
	res := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_daily_summary_jobs AS j SET status=CASE WHEN ? THEN 'FAILED_FINAL' ELSE 'READY_TO_SEND' END, last_error_code=?, delivery_lease_id=NULL, locked_until=NULL, available_at=now()+interval '15 seconds', updated_at=now() WHERE j.id=?::uuid AND j.delivery_lease_id=?::uuid AND `+scope+` AND j.status='READY_TO_SEND' AND j.locked_until>now() AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id=j.id AND NOT (i.status='PREPARED'))`, a...)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("daily delivery retry lease expired")
	}
	return nil
}

// FreezeDraft is the sole boundary after which a send may have happened. It
// atomically stores the final card and both snapshots; unknown sends cannot
// be reclaimed as a draft or regenerated with a different UUID/content.
func (r *abeeDailyQueuedDeliveryRepository) FreezeDraft(ctx context.Context, c AbeeDailyDraftClaim, content string, todo []byte, checked time.Time, reason string) (*AbeeDailyQueuedDelivery, error) {
	if !r.validDraftRepo() || c.LeaseID == "" || checked.IsZero() || time.Since(checked) > time.Minute || checked.After(time.Now().Add(time.Second)) || validateDailyDeliveryDraft(c.Draft) != nil {
		return nil, fmt.Errorf("fresh facts and scoped daily draft claim required")
	}

	if c.Draft.Version == 2 && len(c.Draft.BaseCard) > 0 && string(c.Draft.BaseCard) != "null" {
		a := c.BodySourceCheck
		if a == nil || a.CheckedAt.IsZero() || a.CheckedAt.After(checked) || a.Expected != len(c.Draft.BodySources) || a.Checked < 0 || a.Checked > a.Expected || (a.Outcome != "verified" && a.Outcome != "changed" && a.Outcome != "unverified") || (a.Outcome == "verified" && (!c.Draft.BodySourcesComplete || a.Checked != a.Expected)) || ((a.Outcome == "changed") != c.DiscardDiscussionState) {
			return nil, fmt.Errorf("daily body source audit required before freeze")
		}
	}
	if _, err := validateAbeeDailyTodoStatusSnapshot(todo); err != nil {
		return nil, err
	}
	if content == "" && !validAbeeDailyNoPublishReason(reason) || content != "" && (reason != "" || !json.Valid([]byte(content))) {
		return nil, fmt.Errorf("daily final decision is invalid")
	}
	if len(c.ObjectSnapshot) == 0 {
		c.ObjectSnapshot = []byte("[]")
	}
	if err := validateDailyObjectFactScope(c.Draft.ObjectReferences, c.ObjectSnapshot, checked); err != nil {
		return nil, err
	}
	var frozen *AbeeDailyQueuedDelivery
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if r.formalAllChats {
			if err := guardFormalDailyPublication(ctx, tx, c.Job); err != nil {
				return err
			}
		}
		scope, args := r.draftScope("j")
		a := []any{c.Job.ID, c.Job.ChatID, c.LeaseID}
		a = append(a, args...)
		var row struct {
			Raw []byte `gorm:"column:delivery_draft"`
		}
		res := tx.Raw(`SELECT j.delivery_draft FROM lark_abee_daily_summary_jobs j WHERE j.id=?::uuid AND j.chat_id=? AND j.delivery_lease_id=?::uuid AND `+scope+` AND j.status='READY_TO_SEND' AND j.locked_until>now() AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id=j.id AND NOT (i.status='PREPARED')) FOR UPDATE OF j`, a...).Scan(&row)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("daily delivery finalize lease expired")
		}
		var stored AbeeDailyDeliveryDraft
		if json.Unmarshal(row.Raw, &stored) != nil {
			return fmt.Errorf("invalid stored daily draft")
		}
		expected, _ := json.Marshal(c.Draft)
		actual, _ := json.Marshal(stored)
		if string(expected) != string(actual) {
			return fmt.Errorf("daily draft changed after claim")
		}
		if r.ordinary {
			qualified, err := r.ordinaryJobs(tx).OrdinaryDailyPublicationQualified(ctx, c.Job, r.membershipMaxAge)
			if err != nil {
				return err
			}
			if !qualified {
				return fmt.Errorf("ordinary publication scope changed")
			}
		} else {
			binding, err := dailyBindingVersion(tx, c.Job.ChatID, r.requirementScope.forJob(c.Job))
			if err != nil || binding != stored.BindingVersion {
				return fmt.Errorf("daily group binding changed before sending")
			}
			if r.maxAgeMonths > 0 {
				var eligible bool
				if err := tx.Raw(`SELECT min(created_at)+make_interval(months=>?)>=now() FROM lark_chat_bindings WHERE chat_id=? AND object_type='requirement' AND bind_source='auto'`, r.maxAgeMonths, c.Job.ChatID).Scan(&eligible).Error; err != nil || !eligible {
					return fmt.Errorf("daily group age is no longer eligible")
				}
			}
		}
		finalState := stored.StateSnapshot
		if c.DiscardDiscussionState {
			if stored.Version != 2 || validateAbeeDailySnapshot(stored.PreviousStateSnapshot) != nil {
				return fmt.Errorf("daily source fallback has no prior baseline")
			}
			finalState = stored.PreviousStateSnapshot
		}
		if c.BodySourceCheck != nil {
			stored.SourceCheck = c.BodySourceCheck
		}
		finalDraft, err := json.Marshal(stored)
		if err != nil {
			return err
		}
		status, phase := "NO_CHANGE", "DONE"
		if content != "" {
			hash := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
			res := tx.Exec(`INSERT INTO lark_abee_daily_summary_send_intents(job_id,chat_id,intent_id,content,content_hash,status) VALUES (?::uuid,?,?,?,?,'SEND_UNKNOWN') ON CONFLICT (job_id) DO UPDATE SET content=EXCLUDED.content, content_hash=EXCLUDED.content_hash, status='SEND_UNKNOWN', updated_at=now() WHERE lark_abee_daily_summary_send_intents.status='PREPARED' AND lark_abee_daily_summary_send_intents.intent_id=EXCLUDED.intent_id AND lark_abee_daily_summary_send_intents.chat_id=EXCLUDED.chat_id`, c.Job.ID, c.Job.ChatID, c.Job.ID, content, hash)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return fmt.Errorf("daily send intent already exists")
			}
			status, phase = "SEND_UNKNOWN", "SENDING"
			frozen = &AbeeDailyQueuedDelivery{JobID: c.Job.ID, ChatID: c.Job.ChatID, IntentID: c.Job.ID, Content: content, Attempt: c.Attempt}
		}
		// now() reports transaction start, before the intent was inserted.
		// Record the actual database freeze event without rewriting check times.
		res = tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET delivery_draft=?::jsonb, status=?, phase=?, state_snapshot=?::jsonb, todo_status_snapshot=?::jsonb, object_status_snapshot=?::jsonb, no_publish_reason=?, task_checked_at=?, delivery_frozen_at=clock_timestamp(), delivery_lease_id=NULL, locked_until=NULL, last_error_code='', updated_at=now() WHERE id=?::uuid`, string(finalDraft), status, phase, string(finalState), string(todo), string(c.ObjectSnapshot), reason, checked.UTC(), c.Job.ID)
		return res.Error
	})
	if err != nil {
		return nil, err
	}
	return frozen, nil
}

func (r *abeeDailyQueuedDeliveryRepository) ordinaryJobs(db *gorm.DB) *abeeDailySummaryJobRepository {
	if r.debugRecurring {
		return NewAbeeDailyOrdinaryRecurringJobRepository(db, r.appID, r.chatID, r.debugRunID, "", r.debugUntil)
	}
	if r.ordinaryAllChats {
		return NewAbeeDailyAllChatsOrdinaryJobRepository(db, r.environment, r.appID, r.chatID, "")
	}
	return NewAbeeDailyOrdinaryScopedJobRepository(db, r.environment, r.appID, r.chatID, r.debugRunID, "")
}
func (r *abeeDailyQueuedDeliveryRepository) ordinaryEligibilitySQL(a string) (string, []any) {
	return `EXISTS (SELECT 1 FROM lark_abee_group_memberships m JOIN lark_abee_group_membership_refreshes f ON f.environment=m.environment AND f.app_id=m.app_id JOIN lark_abee_daily_ordinary_thread_coverage c ON c.environment=m.environment AND c.app_id=m.app_id AND c.chat_id=m.chat_id AND c.membership_generation=m.generation WHERE m.environment=` + a + `.environment AND m.app_id=` + a + `.app_id AND m.chat_id=` + a + `.chat_id AND m.state='joined' AND m.generation=` + a + `.membership_generation AND m.joined_at=` + a + `.membership_joined_at AND c.covered_from<=m.joined_at AND c.covered_until>=` + a + `.window_end AND f.refreshed_at BETWEEN now()-(? * interval '1 second') AND now()) AND NOT EXISTS(SELECT 1 FROM lark_chat_bindings b WHERE b.chat_id=` + a + `.chat_id AND b.deleted_at IS NULL` + ordinaryBindingFilterSQL(r.ordinaryAllChats) + `)`, []any{r.membershipMaxAge.Seconds()}
}
