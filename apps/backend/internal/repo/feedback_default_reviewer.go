package repo

import (
	"context"
	"errors"
)

var ErrFeedbackDefaultTSCheckUnavailable = errors.New("default feedback reviewer Kina-TS-RDJ is unavailable")

// REQ-8929 产品临时要求：TS Check 默认固定为 Kina-TS-RDJ。
// 后续可能增加可维护的配置入口；本期不扩展配置能力。
// Resolve the PRD's temporary fixed account in this environment instead of
// embedding an environment-specific UUID or depending on resource-pool membership.
func (r *FeedbackResourcePoolPeopleReader) DefaultTSCheckUser(ctx context.Context) (string, error) {
	if r == nil || r.db == nil {
		return "", ErrResourcePoolRepositoryNotConfigured
	}
	var users []struct{ ID string }
	err := r.db.WithContext(ctx).Raw(`SELECT id::text AS id FROM users
		WHERE username = ? AND deleted_at IS NULL AND LOWER(status) = 'active'
		LIMIT 2`, "Kina-TS-RDJ").Scan(&users).Error
	if err != nil {
		return "", err
	}
	if len(users) != 1 {
		return "", ErrFeedbackDefaultTSCheckUnavailable
	}
	return users[0].ID, nil
}
