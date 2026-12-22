package repo

import (
	"time"

	"github.com/google/uuid"
)

// ResourcePoolBusiness is the auditable user-to-business-line binding. The
// composite primary key is enforced by the migration.
type ResourcePoolBusiness struct {
	UserID     uuid.UUID  `gorm:"column:user_id"`
	SpaceID    uuid.UUID  `gorm:"column:space_id"`
	BusinessID uuid.UUID  `gorm:"column:business_id"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	UpdatedAt  time.Time  `gorm:"column:updated_at"`
	UpdatedBy  *uuid.UUID `gorm:"column:updated_by"`
}

func (ResourcePoolBusiness) TableName() string { return "resource_pool_businesses" }

// ResourcePoolBusinessOwner stores independent Owner flags for first- and second-level business lines.
type ResourcePoolBusinessOwner struct {
	UserID     uuid.UUID  `gorm:"column:user_id;primaryKey"`
	BusinessID uuid.UUID  `gorm:"column:business_id;primaryKey"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	UpdatedAt  time.Time  `gorm:"column:updated_at"`
	UpdatedBy  *uuid.UUID `gorm:"column:updated_by"`
}

func (ResourcePoolBusinessOwner) TableName() string { return "resource_pool_business_owners" }

type BusinessModuleStatus string

const (
	BusinessModuleStatusActive   BusinessModuleStatus = "ACTIVE"
	BusinessModuleStatusInactive BusinessModuleStatus = "INACTIVE"
)

// BusinessModule is a configurable module attached to a business line.
type BusinessModule struct {
	ID          uuid.UUID            `gorm:"column:id"`
	SpaceID     uuid.UUID            `gorm:"column:space_id"`
	BusinessID  uuid.UUID            `gorm:"column:business_id"`
	Name        string               `gorm:"column:name"`
	Description string               `gorm:"column:description"`
	Status      BusinessModuleStatus `gorm:"column:status"`
	Version     int64                `gorm:"column:version"`
	DeletedAt   *time.Time           `gorm:"column:deleted_at"`
	CreatedAt   time.Time            `gorm:"column:created_at"`
	UpdatedAt   time.Time            `gorm:"column:updated_at"`
	UpdatedBy   *uuid.UUID           `gorm:"column:updated_by"`
}

func (BusinessModule) TableName() string { return "business_modules" }
