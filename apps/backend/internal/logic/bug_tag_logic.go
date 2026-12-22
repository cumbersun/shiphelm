package logic

import (
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

var ErrBugNotFound = errors.New("bug not found")

func (l *TagLogic) PutBugTags(bugID string, req types.PutBugTagsRequest) (*types.RequirementTagsResponse, error) {
	if err := l.requireRepo(); err != nil {
		return nil, err
	}
	if l.svcCtx.BugTagRepo == nil || l.svcCtx.BugsModel == nil {
		return nil, errors.New("database not configured")
	}
	bugID = strings.TrimSpace(bugID)
	if bugID == "" {
		return nil, ErrBugNotFound
	}
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, bugID)
	if err != nil {
		if model.IsNotFound(err) {
			return nil, ErrBugNotFound
		}
		return nil, err
	}
	if bug == nil {
		return nil, ErrBugNotFound
	}
	spaceID := resolveBugTagSpaceID(bug, req.SpaceID)
	if spaceID == "" {
		return nil, ErrTagSpaceIDRequired
	}

	resolved, err := l.resolveNamesToTags(spaceID, req.Names)
	if err != nil {
		return nil, err
	}
	tagIDs := make([]string, 0, len(resolved))
	for _, row := range resolved {
		tagIDs = append(tagIDs, row.ID)
	}
	if err := l.svcCtx.BugTagRepo.Replace(l.ctx, bugID, tagIDs, l.currentUserID()); err != nil {
		return nil, err
	}
	current, err := l.svcCtx.BugTagRepo.ListByBugID(l.ctx, bugID)
	if err != nil {
		return nil, err
	}
	return &types.RequirementTagsResponse{Tags: tagsOrEmpty(current)}, nil
}

// resolveBugTagSpaceID 解析打标用的空间。
// bugs.space_id 是后加字段，存量行经常为空，不能再用空 space_id 当成 Bug 不存在。
// 有落库值时以库为准，避免绑到别的空间 CUSTOM；历史数据则用 payload.spaceId。
func resolveBugTagSpaceID(bug *model.Bugs, payloadSpaceID string) string {
	if bug != nil && bug.SpaceId.Valid {
		if spaceID := strings.TrimSpace(bug.SpaceId.String); spaceID != "" {
			return spaceID
		}
	}
	return strings.TrimSpace(payloadSpaceID)
}

func (l *BugLogic) loadBugTags(bugID string) []types.Tag {
	return tagsOrEmpty(l.loadBugTagsByIDs([]string{bugID})[bugID])
}

func (l *BugLogic) loadBugTagsByIDs(bugIDs []string) map[string][]repo.TagRecord {
	if l == nil || l.svcCtx == nil || l.svcCtx.BugTagRepo == nil {
		return map[string][]repo.TagRecord{}
	}
	rows, err := l.svcCtx.BugTagRepo.ListByBugIDs(l.ctx, bugIDs)
	if err != nil {
		return map[string][]repo.TagRecord{}
	}
	return rows
}

func (l *BugLogic) attachListTags(list []types.BugListItemData) {
	ids := make([]string, 0, len(list))
	for _, item := range list {
		ids = append(ids, item.Id)
	}
	byBug := l.loadBugTagsByIDs(ids)
	for i := range list {
		list[i].Tags = tagsOrEmpty(byBug[list[i].Id])
	}
}
