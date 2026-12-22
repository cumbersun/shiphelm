package repo

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

// References contain coordinates and the exact verified object title only; no source bodies, credentials or search payloads.
type AbeeDailyObjectReference struct {
	SourceMessageID string    `json:"source_message_id"`
	AuthorOpenID    string    `json:"author_open_id"`
	SourceVersion   string    `json:"source_version"`
	Reference       string    `json:"reference"`
	ObjectType      string    `json:"object_type"`
	ObjectID        string    `json:"object_id"`
	ObjectTitle     string    `json:"object_title,omitempty"`
	SeenAt          time.Time `json:"seen_at"`
}
type AbeeDailyObjectFact struct {
	AbeeDailyObjectReference
	Outcome   string    `json:"outcome"`
	Status    string    `json:"status,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
	SourceURL string    `json:"source_url,omitempty"`
	// Derived only from two verified snapshots during publication. It is not
	// accepted from, or persisted in, model output or stored snapshots.
	BusinessStateChanged bool `json:"-"`
}

func DailyObjectKey(r AbeeDailyObjectReference) string {
	return r.SourceMessageID + "/" + r.ObjectType + "/" + r.ObjectID
}
func ValidateDailyObjectReferences(refs []AbeeDailyObjectReference) error {
	if len(refs) > 20 {
		return fmt.Errorf("daily object reference capacity exceeded")
	}
	seen := map[string]bool{}
	for _, r := range refs {
		_, err := uuid.Parse(r.ObjectID)
		_, hashErr := hex.DecodeString(r.SourceVersion)
		if err != nil || hashErr != nil || (r.ObjectType != "requirement" && r.ObjectType != "work_item") || !strings.HasPrefix(r.SourceMessageID, "om_") || !strings.HasPrefix(r.AuthorOpenID, "ou_") || len(r.SourceVersion) != 64 || r.SeenAt.IsZero() || r.SeenAt.After(time.Now().Add(time.Minute)) || strings.TrimSpace(r.Reference) == "" || len([]rune(r.Reference)) > 160 || seen[DailyObjectKey(r)] {
			return fmt.Errorf("invalid daily object source reference")
		}
		seen[DailyObjectKey(r)] = true
	}
	return nil
}
func ValidateDailyObjectFacts(raw []byte) error {
	var facts []AbeeDailyObjectFact
	if json.Unmarshal(raw, &facts) != nil || facts == nil || len(facts) > 20 {
		return fmt.Errorf("invalid daily object snapshot")
	}
	refs := make([]AbeeDailyObjectReference, 0, len(facts))
	for _, f := range facts {
		if f.CheckedAt.IsZero() || f.CheckedAt.After(time.Now().Add(time.Minute)) || (f.Outcome != "verified" && f.Outcome != "unverified" && f.Outcome != "source_invalid") || (f.Outcome == "verified") != (f.Status != "") || len(f.Status) > 80 || strings.ContainsAny(f.Status, "\n\r\t<>{}[]") {
			return fmt.Errorf("invalid daily object fact")
		}
		refs = append(refs, f.AbeeDailyObjectReference)
	}
	return ValidateDailyObjectReferences(refs)
}

type AbeeDailyObjectHistory struct {
	References []AbeeDailyObjectReference
	Facts      []AbeeDailyObjectFact
}
type AbeeDailyObjectHistoryReader interface {
	LoadPublishedObjects(context.Context, AbeeDailySummaryJob, int) (AbeeDailyObjectHistory, error)
}
type AbeeDailyObjectStateRepository struct {
	requirementScope *abeeDailyRequirementDebugScope
	db               *gorm.DB
	campaign         string
}

func NewAbeeDailyObjectStateRepository(db *gorm.DB, campaign ...string) *AbeeDailyObjectStateRepository {
	r := &AbeeDailyObjectStateRepository{db: db}
	if len(campaign) > 0 {
		r.campaign = campaign[0]
	}
	return r
}

// Only confirmed SENT facts are a baseline. Drafts, NO_CHANGE and SEND_UNKNOWN
// cannot consume a change. Membership and binding epochs isolate re-entry.
func (r *AbeeDailyObjectStateRepository) LoadPublishedObjects(ctx context.Context, j AbeeDailySummaryJob, days int) (AbeeDailyObjectHistory, error) {
	out := AbeeDailyObjectHistory{References: []AbeeDailyObjectReference{}, Facts: []AbeeDailyObjectFact{}}
	if r == nil || r.db == nil || days < 1 || days > 90 || j.Environment == "" || j.AppID == "" || j.ChatID == "" || (j.GroupScope != "auto_requirement" && j.GroupScope != "unbound") {
		return out, fmt.Errorf("scoped object history required")
	}
	binding := "ordinary"
	if j.GroupScope != "unbound" {
		var err error
		binding, err = dailyBindingVersion(r.db.WithContext(ctx), j.ChatID, r.requirementScope.forJob(j))
		if err != nil {
			return out, err
		}
	}
	var rows []struct {
		Draft []byte `gorm:"column:delivery_draft"`
		Facts []byte `gorm:"column:object_status_snapshot"`
	}
	debugRun := j.DebugRunID
	campaign := ""
	if j.RunKind == "debug" && r.campaign != "" {
		if j.Environment != "test" {
			return out, fmt.Errorf("debug object history is test only")
		}
		debugRun = ""
		campaign = r.campaign
	}
	err := r.db.WithContext(ctx).Raw(`SELECT p.delivery_draft,p.object_status_snapshot FROM lark_abee_daily_summary_jobs p JOIN lark_abee_daily_summary_send_intents i ON i.job_id=p.id AND i.status='SENT' JOIN lark_abee_group_memberships m ON m.environment=p.environment AND m.app_id=p.app_id AND m.chat_id=p.chat_id AND m.state='joined' WHERE p.environment=? AND p.app_id=? AND p.chat_id=? AND p.group_scope=? AND p.run_kind=? AND (p.debug_run_id=? OR (?<>'' AND p.delivery_draft->>'object_campaign_id'=?)) AND p.status='SENT' AND i.sent_at>=m.joined_at AND p.window_start<? AND i.sent_at>=now()-(? * interval '1 day') AND p.delivery_draft->>'binding_version'=? AND (p.group_scope<>'unbound' OR (p.membership_generation=? AND p.membership_joined_at IS NOT DISTINCT FROM ?)) ORDER BY i.sent_at DESC,p.id DESC LIMIT 180`, j.Environment, j.AppID, j.ChatID, j.GroupScope, j.RunKind, debugRun, campaign, campaign, j.WindowStart, days, binding, j.MembershipGeneration, j.MembershipJoinedAt).Scan(&rows).Error
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	seenFacts := map[string]bool{}
	for _, row := range rows {
		var d AbeeDailyDeliveryDraft
		if json.Unmarshal(row.Draft, &d) != nil || ValidateDailyObjectReferences(d.ObjectReferences) != nil || ValidateDailyObjectFacts(row.Facts) != nil {
			return out, fmt.Errorf("invalid published object evidence")
		}
		for _, ref := range d.ObjectReferences {
			k := DailyObjectKey(ref)
			if !seen[k] && ref.SeenAt.After(time.Now().Add(-time.Duration(days)*24*time.Hour)) {
				seen[k] = true
				out.References = append(out.References, ref)
			}
		}
		var facts []AbeeDailyObjectFact
		_ = json.Unmarshal(row.Facts, &facts)
		for _, f := range facts {
			k := DailyObjectKey(f.AbeeDailyObjectReference)
			if !seenFacts[k] {
				seenFacts[k] = true
				out.Facts = append(out.Facts, f)
			}
		}
	}
	return out, nil
}

func validateDailyObjectFactScope(refs []AbeeDailyObjectReference, raw []byte, checked time.Time) error {
	if err := ValidateDailyObjectFacts(raw); err != nil {
		return err
	}
	var facts []AbeeDailyObjectFact
	_ = json.Unmarshal(raw, &facts)
	if len(refs) != len(facts) {
		return fmt.Errorf("daily object facts differ from frozen reference scope")
	}
	expected := map[string]AbeeDailyObjectReference{}
	for _, r := range refs {
		expected[DailyObjectKey(r)] = r
	}
	for _, f := range facts {
		r, ok := expected[DailyObjectKey(f.AbeeDailyObjectReference)]
		if !ok || r != f.AbeeDailyObjectReference || f.CheckedAt.After(checked.Add(time.Second)) || checked.Sub(f.CheckedAt) > 30*time.Second {
			return fmt.Errorf("daily object facts lack exact fresh source scope")
		}
	}
	return nil
}
