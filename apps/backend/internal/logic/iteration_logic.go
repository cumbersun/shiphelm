package logic

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/iteration"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

type IterationLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewIterationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *IterationLogic {
	return &IterationLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// List GET /api/iterations?year=&iterationType=
// 供需求/Bug 选迭代、Query ValueProvider 使用；只返回未删除记录。
func (l *IterationLogic) List(yearStr, iterationType string) (*types.ListIterationsResponse, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	q := l.svcCtx.DefaultDB.WithContext(l.ctx).Model(&model.Iteration{}).
		Where("deleted_at IS NULL")

	year := time.Now().Year()
	if s := strings.TrimSpace(yearStr); s != "" {
		parsed, err := strconv.Atoi(s)
		if err != nil || parsed <= 0 {
			return nil, fmt.Errorf("year 无效")
		}
		year = parsed
	}
	q = q.Where("year = ?", year)
	// 未指定类型时 iteration_type ASC：biweek 在前、week 在后；组内按 sequence。
	orderBy := "iteration_type ASC, sequence ASC"
	if s := strings.TrimSpace(iterationType); s != "" {
		iterType, err := iteration.NormalizeType(s)
		if err != nil {
			return nil, fmt.Errorf("迭代类型无效，仅支持 week / biweek")
		}
		q = q.Where("iteration_type = ?", iterType)
		orderBy = "sequence ASC"
	}

	var rows []model.Iteration
	if err := q.Order(orderBy).Find(&rows).Error; err != nil {
		return nil, err
	}

	list := make([]types.IterationDTO, 0, len(rows))
	creatorCache := map[string]*types.LifecycleProjectOwner{}
	for _, row := range rows {
		list = append(list, toIterationDTO(row, l.resolveCreatorCached(derefString(row.CreatedBy), creatorCache)))
	}
	return &types.ListIterationsResponse{List: list}, nil
}

// Create POST /api/iterations
// 人工创建单个迭代：事务内写 Iteration + 按 Template 推断的 Calendar；source=manual。
// sequence 可由客户端指定（补洞）；year/name 由服务端写入。
// 撞唯一键 (year, type, sequence) → 403。
func (l *IterationLogic) Create(req *types.CreateIterationRequest) (*types.IterationDTO, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if err := requireIterationAdmin(l.ctx); err != nil {
		return nil, err
	}
	createdBy := optionalUserIDPtr(l.ctx)
	if req == nil {
		return nil, fmt.Errorf("request is required")
	}

	iterType, err := iteration.NormalizeType(req.IterationType)
	if err != nil {
		return nil, fmt.Errorf("迭代类型无效，仅支持 week / biweek")
	}
	if req.Sequence <= 0 {
		return nil, fmt.Errorf("sequence 必须大于 0")
	}
	start, err := iteration.ParseDate(req.StartDate)
	if err != nil {
		return nil, fmt.Errorf("startDate 无效")
	}

	// 灵活型手动创建：可指定 endDate；未传则由 BuildSprintPlan 按模板工作日推断。
	var optionalEnd *time.Time
	if strings.TrimSpace(req.EndDate) != "" {
		parsedEnd, err := iteration.ParseDate(req.EndDate)
		if err != nil {
			return nil, fmt.Errorf("endDate 无效")
		}
		if parsedEnd.Before(start) {
			return nil, fmt.Errorf("endDate 不能早于 startDate")
		}
		optionalEnd = &parsedEnd
	}

	// 按模板推断日历阶段（与 auto preview/batch 同源）；startDate 须为工作日。
	// 传入 optionalEnd 后，RelativeSprintEnd 阶段（如回顾）会锚到真实执行期末。
	tpl, err := iteration.GetTypeTemplate(iterType)
	if err != nil {
		return nil, err
	}
	plan, err := iteration.BuildSprintPlan(tpl, start, optionalEnd)
	if err != nil {
		return nil, err
	}
	end := plan.EndDate
	phases := buildManualCalendarPhases(plan, start, end, createdBy)

	year := start.Year()
	name := iteration.DisplayName(iterType, req.Sequence)

	exists, err := l.existsActive(year, iterType, req.Sequence, "")
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, newIterationDuplicate("%s（%d/%s/%d）已存在，请更换序号后再试",
			name, year, iterType, req.Sequence)
	}

	row := model.Iteration{
		ID:            uuid.NewString(),
		Year:          year,
		Sequence:      req.Sequence,
		IterationType: iterType,
		Name:          name,
		StartDate:     start,
		EndDate:       end,
		Source:        iteration.SourceManual,
		CreatedBy:     createdBy,
	}
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		for i := range phases {
			phases[i].IterationID = row.ID
		}
		return tx.Create(&phases).Error
	})
	if err != nil {
		return nil, err
	}
	dto := toIterationDTO(row, resolveIterationCreator(l.ctx, l.svcCtx, derefString(row.CreatedBy)))
	return &dto, nil
}

// buildManualCalendarPhases 将模板推算的阶段转为落库行。
// execution 起止与最终 Iteration 窗口（start/end）对齐；其余阶段沿用 plan
// （plan 的 EndDate 在手动路径已可能来自入参 endDate，见 BuildSprintPlan）。
func buildManualCalendarPhases(plan iteration.SprintPlan, start, end time.Time, createdBy *string) []model.IterationCalendar {
	phases := make([]model.IterationCalendar, 0, len(plan.Phases))
	for _, p := range plan.Phases {
		ps, pe := p.StartDate, p.EndDate
		if p.Key == "execution" || strings.EqualFold(p.Category, iteration.CategoryExecution) {
			ps, pe = start, end
		}
		phases = append(phases, model.IterationCalendar{
			ID:          uuid.NewString(),
			PhaseKey:    p.Key,
			ActualStart: ps,
			ActualEnd:   pe,
			IsManual:    false,
			CreatedBy:   createdBy,
		})
	}
	return phases
}

// Patch PATCH /api/iterations/:id
// 可改 sequence / startDate / endDate；year、name 由服务端重算；不对起止做工作日校验。
func (l *IterationLogic) Patch(id string, req *types.PatchIterationRequest) (*types.IterationDTO, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if err := requireIterationAdmin(l.ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("id is required")
	}
	if req == nil {
		return nil, fmt.Errorf("request is required")
	}

	var row model.Iteration
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Where("id = ? AND deleted_at IS NULL", id).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrIterationNotFound
	}
	if err != nil {
		return nil, err
	}

	start := row.StartDate
	end := row.EndDate
	seq := row.Sequence

	if req.StartDate != nil {
		start, err = iteration.ParseDate(*req.StartDate)
		if err != nil {
			return nil, fmt.Errorf("startDate 无效")
		}
	}
	if req.EndDate != nil {
		end, err = iteration.ParseDate(*req.EndDate)
		if err != nil {
			return nil, fmt.Errorf("endDate 无效")
		}
	}
	if req.Sequence != nil {
		if *req.Sequence <= 0 {
			return nil, fmt.Errorf("sequence 必须大于 0")
		}
		seq = *req.Sequence
	}
	if end.Before(start) {
		return nil, fmt.Errorf("endDate 不能早于 startDate")
	}

	year := start.Year()
	name := iteration.DisplayName(row.IterationType, seq)

	if year != row.Year || seq != row.Sequence {
		exists, err := l.existsActive(year, row.IterationType, seq, id)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, newIterationDuplicate("%s（%d/%s/%d）已存在，请更换序号后再试",
				name, year, row.IterationType, seq)
		}
	}

	now := time.Now().UTC()
	updates := map[string]any{
		"year":       year,
		"sequence":   seq,
		"name":       name,
		"start_date": start,
		"end_date":   end,
		"updated_at": now,
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Model(&model.Iteration{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(updates).Error; err != nil {
		return nil, err
	}

	row.Year = year
	row.Sequence = seq
	row.Name = name
	row.StartDate = start
	row.EndDate = end
	row.UpdatedAt = now
	dto := toIterationDTO(row, resolveIterationCreator(l.ctx, l.svcCtx, derefString(row.CreatedBy)))
	return &dto, nil
}

// Delete DELETE /api/iterations/:id
// 软删除 Iteration，同步软删 Calendar，并清空关联需求/Bug 的 iteration_id。
func (l *IterationLogic) Delete(id string) error {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("database not configured")
	}
	if err := requireIterationAdmin(l.ctx); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("id is required")
	}

	now := time.Now().UTC()
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.Iteration{}).
			Where("id = ? AND deleted_at IS NULL", id).
			Updates(map[string]any{
				"deleted_at": now,
				"updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrIterationNotFound
		}
		if err := tx.Model(&model.IterationCalendar{}).
			Where("iteration_id = ? AND deleted_at IS NULL", id).
			Updates(map[string]any{
				"deleted_at": now,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}
		// 软删不会触发 FK ON DELETE；应用层清空关联单据上的 iteration_id。
		if err := tx.Table("requirements").
			Where("iteration_id = ?", id).
			Updates(map[string]any{
				"iteration_id": nil,
				"updated_at":   now,
			}).Error; err != nil {
			return err
		}
		if err := tx.Table("bugs").
			Where("iteration_id = ?", id).
			Updates(map[string]any{
				"iteration_id": nil,
				"updated_at":   now,
			}).Error; err != nil {
			return err
		}
		return nil
	})
}

func (l *IterationLogic) existsActive(year int, iterationType string, sequence int, excludeID string) (bool, error) {
	q := l.svcCtx.DefaultDB.WithContext(l.ctx).Model(&model.Iteration{}).
		Where("deleted_at IS NULL").
		Where("year = ? AND iteration_type = ? AND sequence = ?", year, iterationType, sequence)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func toIterationDTO(row model.Iteration, creator *types.LifecycleProjectOwner) types.IterationDTO {
	return types.IterationDTO{
		ID:            row.ID,
		Year:          row.Year,
		Sequence:      row.Sequence,
		Name:          row.Name,
		DisplayName:   iteration.FormatListDisplayName(row.Year, row.Name),
		IterationType: row.IterationType,
		StartDate:     iteration.FormatDate(row.StartDate),
		EndDate:       iteration.FormatDate(row.EndDate),
		Source:        row.Source,
		CreatedBy:     derefString(row.CreatedBy),
		Creator:       creator,
	}
}

func (l *IterationLogic) resolveCreatorCached(userID string, cache map[string]*types.LifecycleProjectOwner) *types.LifecycleProjectOwner {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	if cache != nil {
		if c, ok := cache[userID]; ok {
			return c
		}
	}
	creator := resolveIterationCreator(l.ctx, l.svcCtx, userID)
	if cache != nil {
		cache[userID] = creator
	}
	return creator
}

func resolveIterationCreator(ctx context.Context, svcCtx *svc.ServiceContext, userID string) *types.LifecycleProjectOwner {
	userID = strings.TrimSpace(userID)
	if userID == "" || svcCtx == nil || svcCtx.UsersModel == nil {
		return nil
	}
	user, err := svcCtx.UsersModel.FindOne(ctx, userID)
	if err != nil || user == nil {
		return nil
	}
	avatarURL := ""
	if user.AvatarURL.Valid {
		avatarURL = strings.TrimSpace(user.AvatarURL.String)
	}
	return &types.LifecycleProjectOwner{
		ID:         user.Id,
		UserKey:    user.UserKey,
		Username:   user.Username,
		AvatarURL:  avatarURL,
		Department: nullableStringOrEmpty(user.Department),
	}
}

func optionalUserIDPtr(ctx context.Context) *string {
	uid, err := GetUserIDFromCtx(ctx)
	uid = strings.TrimSpace(uid)
	if err != nil || uid == "" {
		return nil
	}
	return &uid
}
