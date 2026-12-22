package repo

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// AbeeGroupScopeForChat reports what Codrive knows about this group. No binding
// proves only that the group is unbound; it does not prove who invited Abee.
func AbeeGroupScopeForChat(ctx context.Context, db *gorm.DB, chatID string) (string, error) {
	if db == nil || strings.TrimSpace(chatID) == "" {
		return "", fmt.Errorf("Abee group scope requires database and chat id")
	}
	var row struct {
		AutoRequirement bool `gorm:"column:auto_requirement"`
		HasBinding      bool `gorm:"column:has_binding"`
	}
	err := db.WithContext(ctx).Raw(`
SELECT COALESCE(BOOL_OR(object_type = 'requirement' AND bind_source = 'auto'), false) AS auto_requirement,
       COUNT(*) > 0 AS has_binding
FROM lark_chat_bindings
WHERE chat_id = ? AND deleted_at IS NULL`, strings.TrimSpace(chatID)).Scan(&row).Error
	if err != nil {
		return "", fmt.Errorf("lookup Abee group scope: %w", err)
	}
	if row.AutoRequirement {
		return "auto_requirement", nil
	}
	if row.HasBinding {
		return "other_binding", nil
	}
	return "unbound", nil
}

type AbeeAutoRequirement struct {
	ID      string `gorm:"column:id"`
	No      string `gorm:"column:requirement_no"`
	Title   string `gorm:"column:title"`
	SpaceID string `gorm:"column:space_id"`
}

// Return at most two distinct active requirements: two already means there is
// no unambiguous default referent for "this requirement" in the group.
func AbeeAutoRequirementsForChat(ctx context.Context, db *gorm.DB, chatID string) ([]AbeeAutoRequirement, error) {
	if db == nil || strings.TrimSpace(chatID) == "" {
		return nil, fmt.Errorf("Abee group requirement requires database and chat id")
	}
	var rows []AbeeAutoRequirement
	err := db.WithContext(ctx).Raw(`
SELECT DISTINCT r.id::text AS id, r.requirement_no, r.title, p.space_id::text AS space_id
FROM lark_chat_bindings b
JOIN requirements r ON b.object_type = 'requirement' AND r.id = b.object_id AND r.deleted_at IS NULL
JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
WHERE b.chat_id = ? AND b.bind_source = 'auto' AND b.deleted_at IS NULL
ORDER BY id
LIMIT 2`, strings.TrimSpace(chatID)).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("lookup Abee group requirement: %w", err)
	}
	return rows, nil
}
