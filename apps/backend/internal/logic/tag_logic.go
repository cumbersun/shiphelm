package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

var (
	ErrTagSpaceIDRequired = errors.New("spaceId is required")
	ErrTagNameRequired    = errors.New("name is required")
	ErrTagNameTooLong     = errors.New("tag name is too long")
	ErrTagInvalidKind     = errors.New("kind must be SYSTEM or CUSTOM")
)

type TagLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewTagLogic(ctx context.Context, svcCtx *svc.ServiceContext) *TagLogic {
	return &TagLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *TagLogic) List(query types.ListTagsQuery) (*types.ListTagsResponse, error) {
	if err := l.requireRepo(); err != nil {
		return nil, err
	}
	spaceID := strings.TrimSpace(query.SpaceID)
	if spaceID == "" {
		return nil, ErrTagSpaceIDRequired
	}
	kind := ""
	if strings.TrimSpace(query.Kind) != "" {
		normalized, err := normalizeTagKind(query.Kind)
		if err != nil {
			return nil, err
		}
		kind = normalized
	}
	page := query.Page
	if page < 1 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	rows, total, err := l.svcCtx.TagRepo.List(l.ctx, repo.TagListFilter{
		SpaceID: spaceID,
		Keyword: normalizeTagName(query.Keyword),
		Kind:    kind,
		Offset:  (page - 1) * pageSize,
		Limit:   pageSize,
	})
	if err != nil {
		return nil, err
	}
	list := make([]types.Tag, 0, len(rows))
	for _, row := range rows {
		list = append(list, tagToDTO(row))
	}
	return &types.ListTagsResponse{List: list, Page: page, PageSize: pageSize, Total: total}, nil
}

func (l *TagLogic) Get(id string) (*types.Tag, error) {
	if err := l.requireRepo(); err != nil {
		return nil, err
	}
	row, err := l.svcCtx.TagRepo.Get(l.ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	dto := tagToDTO(row)
	return &dto, nil
}

func (l *TagLogic) Create(req *types.CreateTagRequest) (*types.Tag, error) {
	if err := l.requireRepo(); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	name := normalizeTagName(req.Name)
	kind, err := normalizeTagKind(req.Kind)
	if err != nil {
		return nil, err
	}
	if kind == tagKindCustom {
		if spaceID == "" {
			return nil, ErrTagSpaceIDRequired
		}
		if err := validateTagName(name); err != nil {
			return nil, err
		}
	} else {
		spaceID = ""
		if name == "" {
			return nil, ErrTagNameRequired
		}
	}
	if _, err := l.svcCtx.TagRepo.FindVisibleByName(l.ctx, spaceID, name); err == nil {
		return nil, repo.ErrTagDuplicate
	} else if !errors.Is(err, repo.ErrTagNotFound) {
		return nil, err
	}
	row, err := l.svcCtx.TagRepo.Create(l.ctx, repo.CreateTagInput{
		SpaceID:   spaceID,
		Name:      name,
		Kind:      kind,
		CreatedBy: l.currentUserID(),
	})
	if err != nil {
		return nil, err
	}
	dto := tagToDTO(row)
	return &dto, nil
}

func (l *TagLogic) Patch(id string, req *types.PatchTagRequest) (*types.Tag, error) {
	if err := l.requireRepo(); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	current, err := l.svcCtx.TagRepo.Get(l.ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	name := current.Name
	if req.Name != nil {
		name = normalizeTagName(*req.Name)
	}
	kind := current.Kind
	if req.Kind != nil {
		kind, err = normalizeTagKind(*req.Kind)
		if err != nil {
			return nil, err
		}
	}
	if kind == tagKindCustom {
		if strings.TrimSpace(current.SpaceID) == "" {
			return nil, ErrTagSpaceIDRequired
		}
		if err := validateTagName(name); err != nil {
			return nil, err
		}
	} else if name == "" {
		return nil, ErrTagNameRequired
	}
	lookupSpace := current.SpaceID
	if kind == tagKindSystem {
		lookupSpace = ""
	}
	if name != current.Name || kind != current.Kind {
		existing, findErr := l.svcCtx.TagRepo.FindVisibleByName(l.ctx, lookupSpace, name)
		if findErr == nil && existing.ID != current.ID {
			return nil, repo.ErrTagDuplicate
		}
		if findErr != nil && !errors.Is(findErr, repo.ErrTagNotFound) {
			return nil, findErr
		}
	}
	row, err := l.svcCtx.TagRepo.Update(l.ctx, repo.UpdateTagInput{
		ID:        current.ID,
		Name:      name,
		Kind:      kind,
		UpdatedBy: l.currentUserID(),
	})
	if err != nil {
		return nil, err
	}
	dto := tagToDTO(row)
	return &dto, nil
}

func (l *TagLogic) Delete(id string) (*types.DeleteTagResponse, error) {
	if err := l.requireRepo(); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if err := l.svcCtx.TagRepo.SoftDelete(l.ctx, id); err != nil {
		return nil, err
	}
	return &types.DeleteTagResponse{ID: id}, nil
}

func (l *TagLogic) requireRepo() error {
	if l == nil || l.svcCtx == nil || l.svcCtx.TagRepo == nil {
		return fmt.Errorf("database not configured")
	}
	return nil
}

func (l *TagLogic) currentUserID() string {
	if l == nil || l.ctx == nil {
		return ""
	}
	v, _ := l.ctx.Value(ctxkey.UserIDKey).(string)
	return strings.TrimSpace(v)
}

func (l *TagLogic) PutProjectTags(projectID string, names []string) (*types.ProjectTagsResponse, error) {
	if err := l.requireRepo(); err != nil {
		return nil, err
	}
	if l.svcCtx.ProjectTagRepo == nil || l.svcCtx.ProjectRepo == nil {
		return nil, errors.New("database not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, errors.New("project not found")
	}
	current, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return nil, err
	}
	spaceID := strings.TrimSpace(current.SpaceID)
	if spaceID == "" {
		return nil, errors.New("project not found")
	}

	resolved, err := l.resolveNamesToTags(spaceID, names)
	if err != nil {
		return nil, err
	}
	tagIDs := make([]string, 0, len(resolved))
	for _, row := range resolved {
		tagIDs = append(tagIDs, row.ID)
	}
	if err := l.svcCtx.ProjectTagRepo.Replace(l.ctx, projectID, tagIDs, l.currentUserID()); err != nil {
		return nil, err
	}
	tags, err := l.svcCtx.ProjectTagRepo.ListByProjectID(l.ctx, projectID)
	if err != nil {
		return nil, err
	}
	return &types.ProjectTagsResponse{Tags: tagsOrEmpty(tags)}, nil
}

func tagToDTO(row repo.TagRecord) types.Tag {
	return types.Tag{
		ID:      row.ID,
		SpaceID: row.SpaceID,
		Name:    row.Name,
		Code:    row.Code,
		Kind:    row.Kind,
	}
}
