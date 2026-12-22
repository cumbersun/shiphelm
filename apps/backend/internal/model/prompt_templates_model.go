package model

import "time"

// PromptTemplate 提示词模板
type PromptTemplate struct {
	ID              string    `gorm:"column:id;type:varchar(36);primaryKey" json:"id"`
	Platform        string    `gorm:"column:platform;type:varchar(20);not null" json:"platform"`
	TemplateContent string    `gorm:"column:template_content;type:text;not null" json:"template_content"`
	Version         string    `gorm:"column:version;type:varchar(32);not null;default:'0.1.9'" json:"version"`
	IsActive        int16     `gorm:"column:is_active;not null;default:1" json:"is_active"`
	Description     *string   `gorm:"column:description;type:varchar(255)" json:"description"`
	CreatedAt       time.Time `gorm:"column:created_at;not null" json:"created_at"`
	UpdatedAt       time.Time `gorm:"column:updated_at;not null" json:"updated_at"`
}

func (PromptTemplate) TableName() string {
	return "prompt_templates"
}
