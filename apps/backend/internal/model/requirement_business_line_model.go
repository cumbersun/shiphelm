package model

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	RequirementBusinessTypeInitiator     = "INITIATOR"
	RequirementBusinessTypeLead          = "LEAD"
	RequirementBusinessTypeCollaboration = "COLLABORATION"
)

// RequirementBusinessLine 是需求业务线的类型化镜像。
// 主键含 business_type，同一个业务线 ID 可以同时是发起和主导。
type RequirementBusinessLine struct {
	RequirementID string       `gorm:"column:requirement_id;primaryKey"`
	BusinessID    string       `gorm:"column:business_id;primaryKey"`
	BusinessType  string       `gorm:"column:business_type;primaryKey"`
	CreatedAt     time.Time    `gorm:"column:created_at"`
	UpdatedAt     time.Time    `gorm:"column:updated_at"`
	DeletedAt     sql.NullTime `gorm:"column:deleted_at"`
}

func (RequirementBusinessLine) TableName() string {
	return "requirement_business_line"
}

// RequirementBusinessLines 是按角色拆开的三条业务线。
type RequirementBusinessLines struct {
	BusinessID     string
	LeadBusinessID string
	BusinessIDs    []string
}

// ReplaceRequirementBusinessLines 软删该需求当前未删除行，再按三个角色写入。
// 主键已存在时清掉 deleted_at 并更新 updated_at。空角色不插行。
// 协作只去掉与主导相同的 ID，允许发起方显式参与协作。db 已在事务中时，这次写入跟该事务一起提交或回滚。
func ReplaceRequirementBusinessLines(ctx context.Context, db *gorm.DB, requirementID, initiatorID, leadID string, collaborationIDs []string) error {
	if db == nil {
		return errors.New("requirement business line store is not configured")
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return errors.New("requirement id is required")
	}
	rows := buildRequirementBusinessLineRows(requirementID, initiatorID, leadID, collaborationIDs)
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		// 先软删该需求当前有效行，避免改角色后旧行仍被当成未删除。
		if err := tx.Model(&RequirementBusinessLine{}).
			Where("requirement_id = ? AND deleted_at IS NULL", requirementID).
			Updates(map[string]any{"deleted_at": now, "updated_at": now}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		for i := range rows {
			rows[i].CreatedAt = now
			rows[i].UpdatedAt = now
			rows[i].DeletedAt = sql.NullTime{}
		}
		// 主键含角色，同一业务线可同时有发起和主导两行。冲突时只复活，不另插一行。
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "requirement_id"}, {Name: "business_id"}, {Name: "business_type"}},
			DoUpdates: clause.Assignments(map[string]any{
				"deleted_at": nil,
				"updated_at": now,
			}),
		}).Create(&rows).Error
	})
}

// LoadRequirementBusinessLines 只读 deleted_at 为空的行，按类型拆成三个字段。
func LoadRequirementBusinessLines(ctx context.Context, db *gorm.DB, requirementID string) (RequirementBusinessLines, error) {
	out := RequirementBusinessLines{BusinessIDs: []string{}}
	if db == nil {
		return out, errors.New("requirement business line store is not configured")
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return out, nil
	}
	var rows []RequirementBusinessLine
	if err := db.WithContext(ctx).
		Where("requirement_id = ? AND deleted_at IS NULL", requirementID).
		Order("business_type ASC, business_id ASC").
		Find(&rows).Error; err != nil {
		return out, err
	}
	for _, row := range rows {
		switch row.BusinessType {
		case RequirementBusinessTypeInitiator:
			out.BusinessID = row.BusinessID
		case RequirementBusinessTypeLead:
			out.LeadBusinessID = row.BusinessID
		case RequirementBusinessTypeCollaboration:
			out.BusinessIDs = append(out.BusinessIDs, row.BusinessID)
		}
	}
	return out, nil
}

// LoadRequirementBusinessLinesByRequirementIDs 批量读取未删除行，供列表一次替换。
func LoadRequirementBusinessLinesByRequirementIDs(ctx context.Context, db *gorm.DB, requirementIDs []string) (map[string]RequirementBusinessLines, error) {
	result := make(map[string]RequirementBusinessLines, len(requirementIDs))
	if db == nil {
		return nil, errors.New("requirement business line store is not configured")
	}
	ids := make([]string, 0, len(requirementIDs))
	seen := make(map[string]struct{}, len(requirementIDs))
	for _, raw := range requirementIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		result[id] = RequirementBusinessLines{BusinessIDs: []string{}}
	}
	if len(ids) == 0 {
		return result, nil
	}
	var rows []RequirementBusinessLine
	if err := db.WithContext(ctx).
		Where("requirement_id IN ? AND deleted_at IS NULL", ids).
		Order("requirement_id ASC, business_type ASC, business_id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		item := result[row.RequirementID]
		switch row.BusinessType {
		case RequirementBusinessTypeInitiator:
			item.BusinessID = row.BusinessID
		case RequirementBusinessTypeLead:
			item.LeadBusinessID = row.BusinessID
		case RequirementBusinessTypeCollaboration:
			item.BusinessIDs = append(item.BusinessIDs, row.BusinessID)
		}
		result[row.RequirementID] = item
	}
	return result, nil
}

func buildRequirementBusinessLineRows(requirementID, initiatorID, leadID string, collaborationIDs []string) []RequirementBusinessLine {
	initiatorID = strings.TrimSpace(initiatorID)
	leadID = strings.TrimSpace(leadID)
	rows := make([]RequirementBusinessLine, 0, 2+len(collaborationIDs))
	if initiatorID != "" {
		rows = append(rows, RequirementBusinessLine{
			RequirementID: requirementID,
			BusinessID:    initiatorID,
			BusinessType:  RequirementBusinessTypeInitiator,
		})
	}
	if leadID != "" {
		rows = append(rows, RequirementBusinessLine{
			RequirementID: requirementID,
			BusinessID:    leadID,
			BusinessType:  RequirementBusinessTypeLead,
		})
	}
	// 只排除主导方；同一业务线可同时保留发起和显式配置的协作角色。
	excluded := map[string]struct{}{}
	if leadID != "" {
		excluded[leadID] = struct{}{}
	}
	seenCollaboration := map[string]struct{}{}
	for _, raw := range collaborationIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, skip := excluded[id]; skip {
			continue
		}
		if _, dup := seenCollaboration[id]; dup {
			continue
		}
		seenCollaboration[id] = struct{}{}
		rows = append(rows, RequirementBusinessLine{
			RequirementID: requirementID,
			BusinessID:    id,
			BusinessType:  RequirementBusinessTypeCollaboration,
		})
	}
	return rows
}
