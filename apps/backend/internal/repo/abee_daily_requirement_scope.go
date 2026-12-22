package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// The legacy auto_requirement queue stores requirement jobs; the actual binding
// origin remains in lark_chat_bindings and is resolved independently for prompts.
// This opt-in applies only to one bounded all-group debug campaign, never formal
// scheduling or TODO collection.
type AbeeDailyRequirementDebugStores struct {
	Jobs     AbeeDailySummaryJobRepository
	Threads  AbeeDailyThreadRepository
	Delivery AbeeDailyQueuedDeliveryRepository
	Messages AbeeDailyMessageIndex
	db       *gorm.DB
	scope    *abeeDailyRequirementDebugScope
}

type abeeDailyRequirementDebugScope struct {
	environment string
	appID       string
	prefix      string
	start       time.Time
	end         time.Time
	stop        time.Time
}

func NewAbeeDailyAllRequirementDebugStores(db *gorm.DB, environment, appID, prefix string, start, end, stop time.Time) (*AbeeDailyRequirementDebugStores, error) {
	if db == nil || environment != "test" || strings.TrimSpace(appID) == "" || appID != strings.TrimSpace(appID) ||
		!ordinarySafeRunID.MatchString(prefix) || !strings.HasSuffix(prefix, "-daily") || start.IsZero() ||
		!start.Before(end) || !end.Before(stop) || stop.Sub(start) > 120*time.Hour {
		return nil, fmt.Errorf("all-requirement debug stores require a bounded test campaign")
	}
	s := &abeeDailyRequirementDebugScope{environment: environment, appID: appID, prefix: prefix, start: start, end: end, stop: stop}
	jobs := NewAbeeDailySummaryJobRepositoryForChat(db, environment, appID, "").(*abeeDailySummaryJobRepository)
	threads := NewAbeeDailyThreadRepository(db).(*abeeDailyThreadRepository)
	delivery := NewAbeeDailyQueuedRecurringDebugDeliveryRepository(db, appID, prefix, stop).(*abeeDailyQueuedDeliveryRepository)
	messages := NewAbeeDailyMessageIndex(db).(*abeeDailyMessageIndex)
	jobs.requirementScope, threads.requirementScope, delivery.requirementScope, messages.requirementScope = s, s, s, s
	return &AbeeDailyRequirementDebugStores{
		Jobs: jobs, Threads: threads, Delivery: delivery, Messages: messages,
		db: db, scope: s,
	}, nil
}

func (s *abeeDailyRequirementDebugScope) active() bool {
	return s != nil && !time.Now().Before(s.start) && time.Now().Before(s.stop)
}

func (s *abeeDailyRequirementDebugScope) allowsJob(j AbeeDailySummaryJob) bool {
	return s.active() && j.Environment == s.environment && j.AppID == s.appID && j.RunKind == "debug" &&
		!j.WindowStart.Before(s.start) && !j.WindowEnd.After(s.end) && dailyRecurringDebugPrefix(j) == s.prefix
}

// Prefer the existing auto epoch. An older manual association must not move an
// auto group's historical cursor or binding fingerprint backwards.
func (s *abeeDailyRequirementDebugScope) bindingPredicate(alias string) string {
	if !s.active() {
		return alias + ".bind_source = 'auto'"
	}
	return "(" + alias + ".bind_source = 'auto' OR (" + alias + ".bind_source = 'manual' AND NOT EXISTS (SELECT 1 FROM lark_chat_bindings daily_auto WHERE daily_auto.chat_id=" + alias + ".chat_id AND daily_auto.object_type='requirement' AND daily_auto.bind_source='auto' AND daily_auto.deleted_at IS NULL)))"
}

func (s *abeeDailyRequirementDebugScope) forJob(j AbeeDailySummaryJob) *abeeDailyRequirementDebugScope {
	if s.allowsJob(j) {
		return s
	}
	return nil
}

func (s *abeeDailyRequirementDebugScope) jobQualifier(alias string) (string, []any) {
	q := alias + `.window_end<=? AND now()<? AND (EXISTS(SELECT 1 FROM lark_chat_bindings daily_auto WHERE daily_auto.chat_id=` + alias + `.chat_id AND daily_auto.object_type='requirement' AND daily_auto.bind_source='auto' AND daily_auto.deleted_at IS NULL) OR (` + alias + `.window_start>=? AND now()>=? AND EXISTS(SELECT 1 FROM lark_chat_bindings daily_manual WHERE daily_manual.chat_id=` + alias + `.chat_id AND daily_manual.object_type='requirement' AND daily_manual.bind_source='manual' AND daily_manual.deleted_at IS NULL)))`
	return q, []any{s.end, s.stop, s.start, s.start}
}

func (s *AbeeDailyRequirementDebugStores) ObjectState(campaign string) *AbeeDailyObjectStateRepository {
	r := NewAbeeDailyObjectStateRepository(s.db, campaign)
	r.requirementScope = s.scope
	return r
}

func (s *AbeeDailyRequirementDebugStores) RequirementsForChat(ctx context.Context, chat string) ([]AbeeAutoRequirement, string, error) {
	scope, err := AbeeGroupScopeForChat(ctx, s.db, chat)
	if err != nil {
		return nil, "", err
	}
	var rows []struct {
		AbeeAutoRequirement
		Source string `gorm:"column:source"`
	}
	err = s.db.WithContext(ctx).Raw(`SELECT DISTINCT r.id::text AS id,r.requirement_no,r.title,p.space_id::text AS space_id,b.bind_source AS source
FROM lark_chat_bindings b JOIN requirements r ON r.id=b.object_id AND r.deleted_at IS NULL
JOIN projects p ON p.id=r.project_id AND p.deleted_at IS NULL
WHERE b.chat_id=? AND b.object_type='requirement' AND b.deleted_at IS NULL AND `+s.scope.bindingPredicate("b")+` ORDER BY id LIMIT 2`, chat).Scan(&rows).Error
	if err != nil {
		return nil, "", err
	}
	out := make([]AbeeAutoRequirement, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.AbeeAutoRequirement)
		if scope == "other_binding" && r.Source == "manual" {
			scope = "manual_requirement"
		}
	}
	return out, scope, nil
}
