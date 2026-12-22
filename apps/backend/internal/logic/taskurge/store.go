package taskurge

import (
	"context"
	"time"

	"gorm.io/gorm"
)

type GormStore struct {
	DB *gorm.DB
}

func (s GormStore) Insert(ctx context.Context, record *Record) error {
	return s.DB.WithContext(ctx).Exec(`
		INSERT INTO task_urges (id, work_item_id, requirement_id, operator_user_id, recipient_user_id, created_at, delivery_status)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		record.ID, record.WorkItemID, record.RequirementID, record.OperatorUserID, record.RecipientUserID, record.CreatedAt, record.DeliveryStatus,
	).Error
}

func (s GormStore) MarkDelivery(ctx context.Context, id, status, messageID, deliveryError string, at time.Time) error {
	return s.DB.WithContext(ctx).Exec(`
		UPDATE task_urges SET delivery_status = ?, lark_message_id = NULLIF(?, ''), delivery_error = NULLIF(?, ''), delivered_at = ? WHERE id = ?`,
		status, messageID, deliveryError, at, id,
	).Error
}

func (s GormStore) ListForRecipient(ctx context.Context, userID string, since time.Time) ([]InboxItem, error) {
	var rows []InboxItem
	err := s.DB.WithContext(ctx).Raw(`
		SELECT u.id AS id, u.work_item_id::text AS work_item_id, u.requirement_id::text AS requirement_id,
			COALESCE(r.requirement_no, '') AS requirement_no, COALESCE(r.title, '') AS requirement_title,
			COALESCE(p.space_id::text, '') AS space_id, COALESCE(wi.title, '') AS task_title, COALESCE(wi.status, '') AS task_status,
			COALESCE(n.node_code, '') AS node_code,
			COALESCE(u.operator_user_id::text, '') AS operator_id, COALESCE(op.username, '') AS operator_name,
			COALESCE(op.avatar_url, '') AS operator_avatar, u.created_at AS created_at, u.read_at IS NOT NULL AS is_read
		FROM task_urges u
		JOIN work_items wi ON wi.id = u.work_item_id
		LEFT JOIN requirement_nodes n ON n.id::text = wi.requirement_node_id::text
		JOIN requirements r ON r.id = u.requirement_id
		LEFT JOIN projects p ON p.id = r.project_id
		LEFT JOIN users op ON op.id = u.operator_user_id
		WHERE u.recipient_user_id = ? AND u.created_at >= ?
		ORDER BY u.created_at DESC`, userID, since).Scan(&rows).Error
	return rows, err
}

func (s GormStore) MarkRead(ctx context.Context, id, userID string, at time.Time) (bool, error) {
	result := s.DB.WithContext(ctx).Exec(`UPDATE task_urges SET read_at = ? WHERE id = ? AND recipient_user_id = ? AND read_at IS NULL`, at, id, userID)
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected > 0 {
		return true, nil
	}
	var count int64
	err := s.DB.WithContext(ctx).Raw(`SELECT COUNT(*) FROM task_urges WHERE id = ? AND recipient_user_id = ?`, id, userID).Scan(&count).Error
	return count > 0, err
}

func (s GormStore) UrgedWorkItemIDs(ctx context.Context, requirementID string) ([]string, error) {
	var ids []string
	err := s.DB.WithContext(ctx).Raw(`SELECT DISTINCT work_item_id::text FROM task_urges WHERE requirement_id = ?`, requirementID).Scan(&ids).Error
	return ids, err
}
