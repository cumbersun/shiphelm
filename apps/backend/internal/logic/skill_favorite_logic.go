package logic

import (
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	errSkillNotFound = errors.New("skill not found")
	ErrSkillNotFound = errSkillNotFound
)

func ensureSkillVisibleForFavorite(skillID string, visible map[string]bool, allowAll bool) error {
	if strings.TrimSpace(skillID) == "" {
		return errSkillNotFound
	}
	if allowAll {
		return nil
	}
	if visible == nil || !visible[skillID] {
		return errSkillNotFound
	}
	return nil
}

func normalizeSkillFavoriteID(skillID string) (string, error) {
	skillID = strings.TrimSpace(skillID)
	if _, err := uuid.Parse(skillID); err != nil {
		return "", errSkillNotFound
	}
	return skillID, nil
}

func setSkillFavoriteRow(db *gorm.DB, userID, skillID string, favorite bool) (int64, error) {
	if db == nil {
		return 0, fmt.Errorf("database not configured")
	}
	query := db
	if favorite {
		query = query.Exec(
			"INSERT INTO public.skill_favorites (skill_id, user_id) VALUES (?, ?) ON CONFLICT (user_id, skill_id) DO NOTHING",
			skillID,
			userID,
		)
	} else {
		query = query.Exec("DELETE FROM public.skill_favorites WHERE user_id = ? AND skill_id = ?", userID, skillID)
	}
	if query.Error != nil {
		return 0, query.Error
	}

	var count int64
	if err := db.Table("skill_favorites").Where("skill_id = ?", skillID).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (l *LifecycleAPILogic) favoriteVisibleSkillIDs(skillID, userID, workItemID string) (map[string]bool, bool, error) {
	if strings.TrimSpace(workItemID) == "" {
		if l.isSpaceOrSystemAdmin() {
			return nil, true, nil
		}
		visible, err := l.authorizedSkillIDsGlobal(userID)
		return visible, false, err
	}

	spaceID, businessID, err := l.resolveFavoriteWorkItemScope(workItemID, userID)
	if err != nil {
		return nil, false, err
	}
	visible, err := l.authorizedSkillIDsForWorkItem(spaceID, businessID, userID, skillID)
	return visible, false, err
}

func (l *LifecycleAPILogic) SetSkillFavorite(skillID string, favorite bool, workItemID string) (*types.SkillFavoriteResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	skillID, err := normalizeSkillFavoriteID(skillID)
	if err != nil {
		return nil, err
	}
	userID := l.currentLifecycleMemberUserID()
	if userID == "" {
		return nil, errSkillNotFound
	}

	var activeCount int64
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("skills").
		Where("id = ? AND deleted_at IS NULL AND status = 'ACTIVE'", skillID).
		Count(&activeCount).Error; err != nil {
		return nil, err
	}
	if activeCount == 0 {
		return nil, errSkillNotFound
	}

	visible, allowAll, err := l.favoriteVisibleSkillIDs(skillID, userID, workItemID)
	if err != nil {
		return nil, err
	}
	if err := ensureSkillVisibleForFavorite(skillID, visible, allowAll); err != nil {
		return nil, err
	}

	count, err := setSkillFavoriteRow(l.svcCtx.DefaultDB.WithContext(l.ctx), userID, skillID, favorite)
	if err != nil {
		return nil, err
	}
	return &types.SkillFavoriteResponse{
		SkillID:       skillID,
		IsFavorited:   favorite,
		FavoriteCount: count,
	}, nil
}

type skillEngagementStats struct {
	CallCount     int64 `gorm:"column:call_count"`
	FavoriteCount int64 `gorm:"column:favorite_count"`
	IsFavorited   bool  `gorm:"column:is_favorited"`
}

func (l *LifecycleAPILogic) loadSkillEngagementStats(skillID, userID string) skillEngagementStats {
	stats := skillEngagementStats{}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return stats
	}
	_ = l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(`SELECT COALESCE(s.call_count, 0) AS call_count,
		             COUNT(sf.id) AS favorite_count,
		             COALESCE(BOOL_OR(sf.user_id = NULLIF(?, '')::uuid), false) AS is_favorited
		      FROM public.skills s
		      LEFT JOIN public.skill_favorites sf ON sf.skill_id = s.id
		      WHERE s.id = ?
		      GROUP BY s.call_count`, userID, skillID).
		Scan(&stats).Error
	return stats
}
