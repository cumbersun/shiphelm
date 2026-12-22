package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/acceptanceschedule"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrLeaseLost = errors.New("product acceptance run lease lost")

type Run struct {
	CandidateSnapshotComplete           bool
	ID                                  string `gorm:"primaryKey"`
	Environment, PolicyKey              string
	WeekStart, InitialWeekStart         time.Time `gorm:"type:date"`
	ScheduledAt, CutoffAt               time.Time
	ConfigSnapshot                      json.RawMessage `gorm:"type:jsonb"`
	ReviewerRoster                      json.RawMessage `gorm:"type:jsonb"`
	ConfigFingerprint, AlgorithmVersion string
	RandomState                         json.RawMessage `gorm:"type:jsonb"`
	State                               string
	LeaseOwner                          *string
	LeaseUntil                          *time.Time
	FencingToken                        int64
	CreatedAt, UpdatedAt                time.Time
}

func (Run) TableName() string { return "product_acceptance_runs" }

type EstablishRunInput struct {
	ScheduleObservationID                    string // Deprecated: ignored; no persisted schedule observations.
	Environment, PolicyKey, InitialWeekStart string
	ScheduledAt                              time.Time
	ConfigSnapshot                           json.RawMessage
	Seed                                     int64
}

// EstablishRun persists identity/config/random recovery data together. Clock
// eligibility belongs to the scheduler, which must never call this to catch up
// a missed unestablished batch. Recovery reads this original row, not live config.
func (s *Store) EstablishRun(ctx context.Context, input EstablishRunInput) (Run, bool, error) {
	var out Run
	created := false
	initial, err := time.Parse("2006-01-02", input.InitialWeekStart)
	var config map[string]json.RawMessage
	if err != nil || initial.Weekday() != time.Monday || initial.Format("2006-01-02") != input.InitialWeekStart || strings.TrimSpace(input.Environment) == "" || strings.TrimSpace(input.PolicyKey) == "" || input.ScheduledAt.IsZero() || json.Unmarshal(input.ConfigSnapshot, &config) != nil || config == nil {
		return out, false, fmt.Errorf("%w: invalid run identity, first-week scope or configuration", ErrInvalidInput)
	}
	schedule := "17:00"
	if raw, ok := config["Schedule"]; ok {
		if err := json.Unmarshal(raw, &schedule); err != nil {
			return out, false, fmt.Errorf("%w: invalid schedule", ErrInvalidInput)
		}
	}
	parsed, parseErr := acceptanceschedule.Parse(schedule)
	if parseErr != nil || input.ScheduledAt.In(shanghai()).Weekday() != parsed.Weekday {
		return out, false, fmt.Errorf("%w: scheduled date does not match weekly schedule", ErrInvalidInput)
	}
	week := scheduleWeek(input.ScheduledAt)
	if initial.After(week) {
		return out, false, fmt.Errorf("%w: run predates initial week", ErrInvalidInput)
	}
	hash, err := fingerprint(input.ConfigSnapshot)
	if err != nil {
		return out, false, err
	}
	random, err := json.Marshal(struct {
		Seed int64 `json:"seed"`
	}{input.Seed})
	if err != nil {
		return out, false, err
	}
	err = s.Transaction(ctx, func(tx *Store) error {
		if input.Environment == "test" && strings.HasPrefix(input.PolicyKey, TestBenchPolicyPrefix) {
			if err := tx.lockScheduleScope(ctx, input.Environment, testBenchClearScope); err != nil {
				return err
			}
		}
		if err := tx.lockScheduleScope(ctx, input.Environment, input.PolicyKey); err != nil {
			return err
		}
		// The first committed run fixes the initial scope under the same batch
		// lock. No separate policy/configuration row is needed.
		var first Run
		found := tx.db.WithContext(ctx).Where("environment=? AND policy_key=?", input.Environment, input.PolicyKey).Order("created_at,id").Limit(1).Find(&first)
		if found.Error != nil {
			return found.Error
		}
		if found.RowsAffected > 0 && !first.InitialWeekStart.Equal(initial) {
			return ErrConflict
		}
		now := time.Now().UTC()
		row := Run{ID: uuid.NewString(), Environment: input.Environment, PolicyKey: input.PolicyKey, WeekStart: week, InitialWeekStart: initial, ScheduledAt: input.ScheduledAt.UTC(), CutoffAt: input.ScheduledAt.UTC(), ConfigSnapshot: append(json.RawMessage(nil), input.ConfigSnapshot...), ConfigFingerprint: hash, AlgorithmVersion: AlgorithmVersion, RandomState: random, State: "snapshotting", CreatedAt: now, UpdatedAt: now}
		result := tx.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "environment"}, {Name: "policy_key"}, {Name: "scheduled_at"}}, DoNothing: true}).Create(&row)
		if result.Error != nil {
			return result.Error
		}
		created = result.RowsAffected == 1
		return tx.db.WithContext(ctx).Where("environment=? AND policy_key=? AND scheduled_at=?", input.Environment, input.PolicyKey, row.ScheduledAt).Take(&out).Error
	})
	return out, created, err
}
func (s *Store) AcquireRunLease(ctx context.Context, id, owner string, ttl time.Duration) (Run, error) {
	var out Run
	if strings.TrimSpace(owner) == "" || ttl < time.Millisecond {
		return out, ErrInvalidInput
	}
	if s == nil || s.db == nil {
		return out, fmt.Errorf("run database not configured")
	}
	result := s.db.WithContext(ctx).Raw(`UPDATE product_acceptance_runs SET
   fencing_token=CASE WHEN lease_owner=? AND lease_until>clock_timestamp() THEN fencing_token ELSE fencing_token+1 END,
   lease_owner=?,lease_until=clock_timestamp()+(? * interval '1 millisecond'),updated_at=clock_timestamp()
   WHERE id=? AND state IN ('snapshotting','sampled','generating','completed_with_errors')
     AND (lease_owner=? OR lease_until IS NULL OR lease_until<=clock_timestamp()) RETURNING *`, owner, owner, ttl.Milliseconds(), id, owner).Scan(&out)
	if result.Error != nil {
		return out, result.Error
	}
	if result.RowsAffected != 1 {
		return out, ErrLeaseLost
	}
	return out, nil
}
func (s *Store) RenewRunLease(ctx context.Context, id, owner string, fence int64, ttl time.Duration) error {
	if ttl < time.Millisecond || owner == "" {
		return ErrInvalidInput
	}
	if s == nil || s.db == nil {
		return fmt.Errorf("run database not configured")
	}
	res := s.db.WithContext(ctx).Exec(`UPDATE product_acceptance_runs SET lease_until=clock_timestamp()+(? * interval '1 millisecond'),updated_at=clock_timestamp() WHERE id=? AND lease_owner=? AND fencing_token=? AND lease_until>clock_timestamp()`, ttl.Milliseconds(), id, owner, fence)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrLeaseLost
	}
	return nil
}
func (s *Store) RequireRunFence(ctx context.Context, id, owner string, fence int64) (Run, error) {
	var out Run
	if err := s.requireTransaction(); err != nil {
		return out, err
	}
	err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND lease_owner=? AND fencing_token=? AND lease_until>clock_timestamp()", id, owner, fence).Take(&out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return out, ErrLeaseLost
	}
	return out, err
}

func (s *Store) RunInScope(ctx context.Context, id, environment, policy string) (Run, error) {
	var run Run
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil || environment == "" || policy == "" {
		return run, ErrInvalidInput
	}
	err = s.db.WithContext(ctx).Where("id=? AND environment=? AND policy_key=?", parsed.String(), environment, policy).Take(&run).Error
	return run, err
}

// ReleaseRunLease cannot release a different worker's lease or a newer fence.
func (s *Store) ReleaseRunLease(ctx context.Context, run Run, owner string) error {
	return s.db.WithContext(ctx).Model(&Run{}).Where("id=? AND lease_owner=? AND fencing_token=?", run.ID, owner, run.FencingToken).Updates(map[string]any{"lease_owner": nil, "lease_until": nil}).Error
}

// RecoverableRunPage keeps unresolved old batches from starving later ones.
// Live scheduling configuration is deliberately absent from this query.
func (s *Store) RecoverableRunPage(ctx context.Context, environment, policy string, after *Run, limit int) ([]Run, error) {
	if strings.TrimSpace(environment) == "" || strings.TrimSpace(policy) == "" || limit < 1 || limit > 100 {
		return nil, ErrInvalidInput
	}
	q := s.db.WithContext(ctx).Where("environment=? AND policy_key=? AND state IN ('snapshotting','sampled','generating','completed_with_errors')", environment, policy)
	if after != nil {
		q = q.Where("(scheduled_at,id)>(?,?::uuid)", after.ScheduledAt, after.ID)
	}
	var rows []Run
	err := q.Order("scheduled_at,id").Limit(limit).Find(&rows).Error
	return rows, err
}

// Serializes first-run scope checks and establishment across replicas. This
// batch lock is never taken by ordinary requirement/task writes.
func (s *Store) lockScheduleScope(ctx context.Context, environment, policy string) error {
	return s.db.WithContext(ctx).Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "product_acceptance/schedule/"+environment+"/"+policy).Error
}
func scheduleWeek(at time.Time) time.Time {
	local := at.In(shanghai())
	return time.Date(local.Year(), local.Month(), local.Day()-(int(local.Weekday())+6)%7, 0, 0, 0, 0, time.UTC)
}
