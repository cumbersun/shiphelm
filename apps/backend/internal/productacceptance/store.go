package productacceptance

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/model"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store is transaction-bindable. All dependent writes (including Activity
// outbox intents) must use DB() from the same transaction callback.
type Store struct {
	db            *gorm.DB
	inTx          bool
	now           func() time.Time
	onTaskCreated func(*model.Mission, []model.MissionMember)
	afterCommit   *[]func()
}

func NewStore(db *gorm.DB) *Store { return &Store{db: db, now: time.Now} }
func (s *Store) DB() *gorm.DB     { return s.db }
func (s *Store) Transaction(ctx context.Context, fn func(*Store) error) error {
	if s == nil || s.db == nil {
		return errors.New("product acceptance database not configured")
	}
	if s.inTx {
		return fn(s)
	}
	callbacks := []func(){}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&Store{db: tx, inTx: true, now: s.now, onTaskCreated: s.onTaskCreated, afterCommit: &callbacks})
	})
	if err == nil {
		for _, notify := range callbacks {
			notify()
		}
	}
	return err
}
func (s *Store) requireTransaction() error {
	if s == nil || s.db == nil || !s.inTx {
		return errors.New("product acceptance mutation requires transaction")
	}
	return nil
}

type Claim struct {
	RequirementID string  `gorm:"column:requirement_id;primaryKey"`
	Source        string  `gorm:"column:source"`
	RunID         *string `gorm:"column:run_id"`
	State         string  `gorm:"column:state"`
}

func (Claim) TableName() string { return "product_acceptance_claims" }

// Claim arbitrates both automatic participation and manual arrangement. A lost
// race returns the existing receipt without overwriting its sampling identity.
func (s *Store) Claim(ctx context.Context, input Claim) (Claim, bool, error) {
	if err := s.requireTransaction(); err != nil {
		return Claim{}, false, err
	}
	parsed, err := uuid.Parse(input.RequirementID)
	if err != nil || parsed == uuid.Nil {
		return Claim{}, false, fmt.Errorf("%w: invalid requirement ID", ErrInvalidInput)
	}
	input.RequirementID = parsed.String()
	if input.Source != "manual" && input.Source != "automatic" {
		return Claim{}, false, fmt.Errorf("invalid claim source")
	}
	if input.State != "reserved" && input.State != "committed" {
		return Claim{}, false, fmt.Errorf("invalid claim state")
	}
	if input.Source == "manual" && input.State != "committed" {
		return Claim{}, false, fmt.Errorf("manual claim must be committed")
	}
	if input.Source == "automatic" && input.RunID == nil {
		return Claim{}, false, fmt.Errorf("automatic claim requires run")
	}
	res := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&input)
	if res.Error != nil {
		return Claim{}, false, res.Error
	}
	if res.RowsAffected == 1 {
		return input, true, nil
	}
	var existing Claim
	err = s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("requirement_id=?", input.RequirementID).Take(&existing).Error
	return existing, false, err
}

// WithTaskCreated routes newly committed review tasks through the ordinary
// task notification service. It never runs for rollback or idempotent replay.
func (s *Store) WithTaskCreated(notify func(*model.Mission, []model.MissionMember)) *Store {
	copy := *s
	copy.onTaskCreated = notify
	return &copy
}
func (s *Store) taskCreated(mission *model.Mission, members []model.MissionMember) {
	if s.onTaskCreated == nil || s.afterCommit == nil {
		return
	}
	row := *mission
	people := append([]model.MissionMember(nil), members...)
	*s.afterCommit = append(*s.afterCommit, func() { s.onTaskCreated(&row, people) })
}
