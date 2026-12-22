package model

import "time"

// Iteration 平台级迭代（不绑 space/project）
type Iteration struct {
	ID            string     `gorm:"column:id;type:uuid;primaryKey" json:"id"`
	Year          int        `gorm:"column:year;not null" json:"year"`
	Sequence      int        `gorm:"column:sequence;not null" json:"sequence"`
	IterationType string     `gorm:"column:iteration_type;type:varchar(16);not null" json:"iteration_type"`
	Name          string     `gorm:"column:name;type:varchar(64);not null" json:"name"`
	StartDate     time.Time  `gorm:"column:start_date;type:date;not null" json:"start_date"`
	EndDate       time.Time  `gorm:"column:end_date;type:date;not null" json:"end_date"`
	Source        string     `gorm:"column:source;type:varchar(16);not null" json:"source"`
	CreatedBy     *string    `gorm:"column:created_by;type:uuid" json:"created_by,omitempty"`
	CreatedAt     time.Time  `gorm:"column:created_at;not null" json:"created_at"`
	UpdatedAt     time.Time  `gorm:"column:updated_at;not null" json:"updated_at"`
	DeletedAt     *time.Time `gorm:"column:deleted_at" json:"deleted_at,omitempty"`
}

func (Iteration) TableName() string {
	return "iterations"
}

// IterationCalendar 迭代日历阶段（一个 iteration 多条 phase）
type IterationCalendar struct {
	ID          string     `gorm:"column:id;type:uuid;primaryKey" json:"id"`
	IterationID string     `gorm:"column:iteration_id;type:uuid;not null" json:"iteration_id"`
	PhaseKey    string     `gorm:"column:phase_key;type:varchar(64);not null" json:"phase_key"`
	ActualStart time.Time  `gorm:"column:actual_start;type:date;not null" json:"actual_start"`
	ActualEnd   time.Time  `gorm:"column:actual_end;type:date;not null" json:"actual_end"`
	IsManual    bool       `gorm:"column:is_manual;not null;default:false" json:"is_manual"`
	CreatedBy   *string    `gorm:"column:created_by;type:uuid" json:"created_by,omitempty"`
	CreatedAt   time.Time  `gorm:"column:created_at;not null" json:"created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;not null" json:"updated_at"`
	DeletedAt   *time.Time `gorm:"column:deleted_at" json:"deleted_at,omitempty"`
}

func (IterationCalendar) TableName() string {
	return "iteration_calendars"
}
