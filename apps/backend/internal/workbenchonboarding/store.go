// Package workbenchonboarding stores completion of the versioned workbench tour.
package workbenchonboarding

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

const Version = 1

var ErrUserRequired = errors.New("authenticated user required")

type State struct {
	Version   int  `json:"version"`
	Completed bool `json:"completed"`
}
type completion struct {
	UserID      string `gorm:"primaryKey"`
	Version     int    `gorm:"primaryKey"`
	CompletedAt time.Time
}

func (completion) TableName() string { return "user_workbench_onboarding" }

type Store struct{ DB *gorm.DB }

func (s Store) Get(ctx context.Context, userID string) (State, error) {
	state := State{Version: Version}
	if strings.TrimSpace(userID) == "" {
		return state, ErrUserRequired
	}
	var count int64
	err := s.DB.WithContext(ctx).Model(&completion{}).Where("user_id = ? AND version = ?", userID, Version).Count(&count).Error
	state.Completed = count > 0
	return state, err
}

// Complete is idempotent. Absence of a row means not completed; no step is stored.
func (s Store) Complete(ctx context.Context, userID string) error {
	if strings.TrimSpace(userID) == "" {
		return ErrUserRequired
	}
	return s.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&completion{UserID: userID, Version: Version, CompletedAt: time.Now().UTC()}).Error
}
