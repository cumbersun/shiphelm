package logic

import (
	"context"
	"errors"
	"fmt"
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

var (
	ErrIterationForbidden     = errors.New("仅管理员可操作")
	ErrIterationConflict      = errors.New("iteration calendar conflict") // sentinel，勿直接作为对外文案
	ErrIterationDuplicate     = errors.New("iteration duplicate")         // sentinel，勿直接作为对外文案
	ErrIterationNotFound      = errors.New("iteration not found")
	ErrIterationCalendarEmpty = errors.New("phases is required")
)

func requireIterationAdmin(ctx context.Context) error {
	if !IsAdminFromCtx(ctx) {
		return ErrIterationForbidden
	}
	return nil
}

// iterationConflictError 对外只暴露中文 message，供 PM 直接阅读；仍可用 errors.Is(..., ErrIterationConflict)。
type iterationConflictError struct {
	message string
}

func (e *iterationConflictError) Error() string { return e.message }

func (e *iterationConflictError) Is(target error) bool {
	return target == ErrIterationConflict
}

func newIterationConflict(format string, args ...any) error {
	return &iterationConflictError{message: fmt.Sprintf(format, args...)}
}

// iterationDuplicateError 序号重复时对外中文提示；errors.Is(..., ErrIterationDuplicate) → 403。
type iterationDuplicateError struct {
	message string
}

func (e *iterationDuplicateError) Error() string { return e.message }

func (e *iterationDuplicateError) Is(target error) bool {
	return target == ErrIterationDuplicate
}

func newIterationDuplicate(format string, args ...any) error {
	return &iterationDuplicateError{message: fmt.Sprintf(format, args...)}
}

type IterationCalendarLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewIterationCalendarLogic(ctx context.Context, svcCtx *svc.ServiceContext) *IterationCalendarLogic {
	return &IterationCalendarLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// Preview 按模板推算连续迭代日历草案，只读不落库。
//
// 输入：iterationType（week/biweek）+ startDate（执行期首个工作日）+ count。
// 核心规则（与 batch 落库一致，Preview 必须先算准）：
//  1. 用 template.yaml 以工作日推算每个 Sprint/Week 的执行期与各 phase；
//  2. year / sequence / name 一律服务端计算，不接受客户端指定；name = Week{n}/Sprint{n}。
//     取号：该 (year, type) 库中已有未删除记录 → 最大 sequence+1；
//     尚无记录（年中上线）→ InferSequence 按全年自然日位（含周末）兜底；
//  3. 下一档 startDate 由模板 next_overlap_working_days 决定：
//     0 → 上一档执行期末的下一个工作日；1 → 仍落在上一档结束日（允许闭区间重叠一天）；
//  4. 与已有未删除 Iteration 的执行期做重叠检测：超出模板允许的重叠工作日数则 error 提示 PM，不静默覆盖。
// count 上限：week≤52，biweek≤26（约一年）。
func (l *IterationCalendarLogic) Preview(req *types.IterationCalendarPreviewRequest) (*types.IterationCalendarPreviewResponse, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request is required")
	}
	iterType, err := iteration.NormalizeType(req.Type)
	if err != nil {
		return nil, err
	}
	// 模板是 Preview 唯一推算来源；落库后日历以 DB 为准，不再回读 YAML。
	tpl, err := iteration.GetTypeTemplate(iterType)
	if err != nil {
		return nil, err
	}
	start, err := iteration.ParseDate(req.StartDate)
	if err != nil {
		return nil, err
	}
	count := req.Count
	if count <= 0 {
		count = 1
	}
	// 单次预览约一年：单周 52、双周 26。
	maxCount := 52
	if iterType == iteration.TypeBiweek {
		maxCount = 26
	}
	if count > maxCount {
		return nil, fmt.Errorf("count must be <= %d for type %s", maxCount, iterType)
	}

	// 按本批 iterationType 加载未删除迭代：① 取号用最大 sequence；② 同类型执行期冲突提示。
	activeIterations, err := l.listActiveIterationsByType(iterType)
	if err != nil {
		return nil, err
	}

	// 各年已用最大序号；仅当该年在 map 中存在时视为「库中有数据」。
	seqByYear := map[int]int{}
	for _, row := range activeIterations {
		if cur, ok := seqByYear[row.Year]; !ok || row.Sequence > cur {
			seqByYear[row.Year] = row.Sequence
		}
	}

	items := make([]types.IterationCalendarItem, 0, count)
	cursor := start
	for i := 0; i < count; i++ {
		// cursor 为本档执行期起点；BuildSprintPlan 会校验必须是工作日。
		// auto 路径不传 optionalEnd，执行期末由模板 ExecutionDuration 推断。
		plan, err := iteration.BuildSprintPlan(tpl, cursor, nil)
		if err != nil {
			return nil, err
		}
		year := plan.StartDate.Year()
		maxSeq, hasExisting := seqByYear[year]
		nextSeq := iteration.NextAutoSequence(iterType, plan.StartDate, maxSeq, hasExisting)
		seqByYear[year] = nextSeq

		item := types.IterationCalendarItem{
			Iteration: types.IterationDTO{
				Year:          year,
				Sequence:      nextSeq,
				Name:          iteration.DisplayName(iterType, nextSeq),
				IterationType: iterType,
				StartDate:     iteration.FormatDate(plan.StartDate),
				EndDate:       iteration.FormatDate(plan.EndDate),
				Source:        iteration.SourceAuto,
			},
			Phases: make([]types.IterationPhaseDTO, 0, len(plan.Phases)),
		}
		for _, p := range plan.Phases {
			item.Phases = append(item.Phases, types.IterationPhaseDTO{
				Key:       p.Key,
				Name:      p.Name,
				Category:  p.Category,
				StartDate: iteration.FormatDate(p.StartDate),
				EndDate:   iteration.FormatDate(p.EndDate),
				IsManual:  false, // Preview 初始均为模板值；前端改日期后提交 batch 时再标 isManual
			})
		}

		// 仅与库中同类型已有迭代比执行期；超出模板允许重叠则 error，提示 PM（会议结论：必须提示，不静默覆盖）。
		if hit, name := findDateConflict(activeIterations, iterType, plan.StartDate, plan.EndDate, tpl.NextOverlapWorkingDays); hit {
			return nil, newIterationConflict("%s（%s~%s）与已有迭代 %s 执行期冲突，请调整后再试",
				item.Iteration.Name, item.Iteration.StartDate, item.Iteration.EndDate, name)
		}

		items = append(items, item)
		// 下一起点：按模板 next_overlap_working_days 连续铺排（week 可配置为与上档结束日重叠一天）。
		cursor = iteration.NextSprintStart(plan.EndDate, tpl.NextOverlapWorkingDays)
	}

	return &types.IterationCalendarPreviewResponse{Items: items}, nil
}

func (l *IterationCalendarLogic) BatchCreate(req *types.IterationCalendarBatchRequest) (*types.IterationCalendarBatchResponse, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if err := requireIterationAdmin(l.ctx); err != nil {
		return nil, err
	}
	createdBy := optionalUserIDPtr(l.ctx)
	if req == nil || len(req.Items) == 0 {
		return nil, fmt.Errorf("items is required")
	}

	// 先收集本批出现的类型，再按类型过滤查询（week / biweek 序号与冲突互不影响）。
	batchTypes := make([]string, 0, 2)
	seenType := map[string]struct{}{}
	for idx, raw := range req.Items {
		iterType, err := iteration.NormalizeType(raw.Iteration.IterationType)
		if err != nil {
			return nil, fmt.Errorf("items[%d]: %w", idx, err)
		}
		if _, ok := seenType[iterType]; ok {
			continue
		}
		seenType[iterType] = struct{}{}
		batchTypes = append(batchTypes, iterType)
	}

	activeIterations, err := l.listActiveIterationsByTypes(batchTypes...)
	if err != nil {
		return nil, err
	}

	prepared := make([]preparedBatchItem, 0, len(req.Items))
	// 各 (year, type) 已用最大序号；仅当 key 存在时视为「库中/本批已有数据」。
	seqByYearType := map[string]int{}
	for _, row := range activeIterations {
		key := fmt.Sprintf("%d:%s", row.Year, row.IterationType)
		if cur, ok := seqByYearType[key]; !ok || row.Sequence > cur {
			seqByYearType[key] = row.Sequence
		}
	}

	pendingRanges := make([]model.Iteration, 0, len(req.Items))
	for idx, raw := range req.Items {
		iterType, err := iteration.NormalizeType(raw.Iteration.IterationType)
		if err != nil {
			return nil, fmt.Errorf("items[%d]: %w", idx, err)
		}
		if len(raw.Phases) == 0 {
			return nil, fmt.Errorf("items[%d]: phases is required", idx)
		}

		execStart, execEnd, err := executionRangeFromPhases(raw.Phases)
		if err != nil {
			return nil, fmt.Errorf("items[%d]: %w", idx, err)
		}
		// Prefer execution phase dates when present; fallback to iteration body.
		if execStart.IsZero() {
			execStart, err = iteration.ParseDate(raw.Iteration.StartDate)
			if err != nil {
				return nil, fmt.Errorf("items[%d].iteration.startDate: %w", idx, err)
			}
			execEnd, err = iteration.ParseDate(raw.Iteration.EndDate)
			if err != nil {
				return nil, fmt.Errorf("items[%d].iteration.endDate: %w", idx, err)
			}
		}

		year := execStart.Year()
		seqKey := fmt.Sprintf("%d:%s", year, iterType)
		maxSeq, hasExisting := seqByYearType[seqKey]
		nextSeq := iteration.NextAutoSequence(iterType, execStart, maxSeq, hasExisting)
		seqByYearType[seqKey] = nextSeq
		name := iteration.DisplayName(iterType, nextSeq)

		maxOverlap := 0
		if tpl, err := iteration.GetTypeTemplate(iterType); err == nil {
			maxOverlap = tpl.NextOverlapWorkingDays
		}

		// 有冲突直接 error，提示 PM（会议结论：必须提示，不静默覆盖）。
		if hit, conflictWith := findDateConflict(append(activeIterations, pendingRanges...), iterType, execStart, execEnd, maxOverlap); hit {
			return nil, newIterationConflict("%s（%s~%s）与已有迭代 %s 执行期冲突，请调整后再试",
				name, iteration.FormatDate(execStart), iteration.FormatDate(execEnd), conflictWith)
		}

		phases := make([]model.IterationCalendar, 0, len(raw.Phases))
		for _, p := range raw.Phases {
			ps, err := iteration.ParseDate(p.StartDate)
			if err != nil {
				return nil, fmt.Errorf("items[%d].phases[%s].startDate: %w", idx, p.Key, err)
			}
			pe, err := iteration.ParseDate(p.EndDate)
			if err != nil {
				return nil, fmt.Errorf("items[%d].phases[%s].endDate: %w", idx, p.Key, err)
			}
			if pe.Before(ps) {
				return nil, fmt.Errorf("items[%d].phases[%s]: endDate before startDate", idx, p.Key)
			}
			phases = append(phases, model.IterationCalendar{
				ID:          uuid.NewString(),
				PhaseKey:    strings.TrimSpace(p.Key),
				ActualStart: ps,
				ActualEnd:   pe,
				IsManual:    p.IsManual,
				CreatedBy:   createdBy,
			})
		}

		row := model.Iteration{
			ID:            uuid.NewString(),
			Year:          year,
			Sequence:      nextSeq,
			IterationType: iterType,
			Name:          name,
			StartDate:     execStart,
			EndDate:       execEnd,
			Source:        iteration.SourceAuto,
			CreatedBy:     createdBy,
		}
		pendingRanges = append(pendingRanges, row)
		prepared = append(prepared, preparedBatchItem{Iteration: row, Phases: phases, PhaseMeta: raw.Phases})
	}

	out := make([]types.IterationCalendarItem, 0, len(prepared))
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range prepared {
			if err := tx.Create(&item.Iteration).Error; err != nil {
				return err
			}
			for i := range item.Phases {
				item.Phases[i].IterationID = item.Iteration.ID
			}
			if err := tx.Create(&item.Phases).Error; err != nil {
				return err
			}
			out = append(out, toCalendarItem(item.Iteration, item.Phases, item.PhaseMeta,
				resolveIterationCreator(l.ctx, l.svcCtx, derefString(item.Iteration.CreatedBy))))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &types.IterationCalendarBatchResponse{Items: out}, nil
}

type preparedBatchItem struct {
	Iteration model.Iteration
	Phases    []model.IterationCalendar
	PhaseMeta []types.IterationPhaseDTO
}

func (l *IterationCalendarLogic) List(fromStr, toStr string) (*types.IterationCalendarListResponse, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	now := time.Now().UTC()
	var from time.Time
	var to *time.Time
	var err error
	if strings.TrimSpace(fromStr) == "" {
		// 会议结论：未传时间时，从上一个月开始往后
		from = time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	} else {
		from, err = iteration.ParseDate(fromStr)
		if err != nil {
			return nil, fmt.Errorf("from: %w", err)
		}
	}
	if strings.TrimSpace(toStr) != "" {
		t, err := iteration.ParseDate(toStr)
		if err != nil {
			return nil, fmt.Errorf("to: %w", err)
		}
		to = &t
	}

	q := l.svcCtx.DefaultDB.WithContext(l.ctx).Model(&model.Iteration{}).
		Where("deleted_at IS NULL").
		Where("end_date >= ?", from)
	if to != nil {
		q = q.Where("start_date <= ?", *to)
	}
	var rows []model.Iteration
	if err := q.Order("start_date ASC, sequence ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		resp := &types.IterationCalendarListResponse{List: []types.IterationCalendarItem{}, From: iteration.FormatDate(from)}
		if to != nil {
			resp.To = iteration.FormatDate(*to)
		}
		return resp, nil
	}

	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	var phases []model.IterationCalendar
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Model(&model.IterationCalendar{}).
		Where("deleted_at IS NULL").
		Where("iteration_id IN ?", ids).
		Order("actual_start ASC").
		Find(&phases).Error; err != nil {
		return nil, err
	}
	byIter := map[string][]model.IterationCalendar{}
	for _, p := range phases {
		byIter[p.IterationID] = append(byIter[p.IterationID], p)
	}

	list := make([]types.IterationCalendarItem, 0, len(rows))
	creatorCache := map[string]*types.LifecycleProjectOwner{}
	for _, r := range rows {
		creator := resolveIterationCreatorCached(l.ctx, l.svcCtx, derefString(r.CreatedBy), creatorCache)
		list = append(list, toCalendarItem(r, byIter[r.ID], nil, creator))
	}
	resp := &types.IterationCalendarListResponse{List: list, From: iteration.FormatDate(from)}
	if to != nil {
		resp.To = iteration.FormatDate(*to)
	}
	return resp, nil
}

func (l *IterationCalendarLogic) Patch(iterationID string, req *types.IterationCalendarPatchRequest) (*types.IterationCalendarItem, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if err := requireIterationAdmin(l.ctx); err != nil {
		return nil, err
	}
	iterationID = strings.TrimSpace(iterationID)
	if iterationID == "" {
		return nil, fmt.Errorf("iterationId is required")
	}
	if req == nil || len(req.Phases) == 0 {
		return nil, ErrIterationCalendarEmpty
	}

	var row model.Iteration
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Where("id = ? AND deleted_at IS NULL", iterationID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrIterationNotFound
	}
	if err != nil {
		return nil, err
	}

	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		for _, p := range req.Phases {
			key := strings.TrimSpace(p.Key)
			if key == "" {
				return fmt.Errorf("phase key is required")
			}
			ps, err := iteration.ParseDate(p.StartDate)
			if err != nil {
				return fmt.Errorf("phase %s startDate: %w", key, err)
			}
			pe, err := iteration.ParseDate(p.EndDate)
			if err != nil {
				return fmt.Errorf("phase %s endDate: %w", key, err)
			}
			if pe.Before(ps) {
				return fmt.Errorf("phase %s endDate before startDate", key)
			}
			isManual := true
			if p.IsManual != nil {
				isManual = *p.IsManual
			}
			res := tx.Model(&model.IterationCalendar{}).
				Where("iteration_id = ? AND phase_key = ? AND deleted_at IS NULL", iterationID, key).
				Updates(map[string]any{
					"actual_start": ps,
					"actual_end":   pe,
					"is_manual":    isManual,
					"updated_at":   time.Now().UTC(),
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return fmt.Errorf("phase %s not found", key)
			}
			if key == "execution" || strings.EqualFold(key, iteration.CategoryExecution) {
				if err := tx.Model(&model.Iteration{}).
					Where("id = ?", iterationID).
					Updates(map[string]any{
						"start_date": ps,
						"end_date":   pe,
						"updated_at": time.Now().UTC(),
					}).Error; err != nil {
					return err
				}
				row.StartDate = ps
				row.EndDate = pe
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var phases []model.IterationCalendar
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Model(&model.IterationCalendar{}).
		Where("iteration_id = ? AND deleted_at IS NULL", iterationID).
		Order("actual_start ASC").
		Find(&phases).Error; err != nil {
		return nil, err
	}
	item := toCalendarItem(row, phases, nil, resolveIterationCreator(l.ctx, l.svcCtx, derefString(row.CreatedBy)))
	return &item, nil
}

func (l *IterationCalendarLogic) listActiveIterationsByType(iterationType string) ([]model.Iteration, error) {
	return l.listActiveIterationsByTypes(iterationType)
}

func (l *IterationCalendarLogic) listActiveIterationsByTypes(iterationTypes ...string) ([]model.Iteration, error) {
	if len(iterationTypes) == 0 {
		return nil, nil
	}
	var rows []model.Iteration
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Model(&model.Iteration{}).
		Where("deleted_at IS NULL").
		Where("iteration_type IN ?", iterationTypes).
		Order("start_date ASC").
		Find(&rows).Error
	return rows, err
}

func findDateConflict(rows []model.Iteration, iterationType string, start, end time.Time, maxOverlapWorkingDays int) (bool, string) {
	if maxOverlapWorkingDays < 0 {
		maxOverlapWorkingDays = 0
	}
	for _, r := range rows {
		if r.IterationType != iterationType {
			continue
		}
		overlapDays := iteration.CountOverlapWorkingDays(start, end, r.StartDate, r.EndDate)
		if overlapDays > maxOverlapWorkingDays {
			return true, r.Name
		}
	}
	return false, ""
}

func executionRangeFromPhases(phases []types.IterationPhaseDTO) (time.Time, time.Time, error) {
	for _, p := range phases {
		if p.Category == iteration.CategoryExecution || p.Key == "execution" {
			ps, err := iteration.ParseDate(p.StartDate)
			if err != nil {
				return time.Time{}, time.Time{}, err
			}
			pe, err := iteration.ParseDate(p.EndDate)
			if err != nil {
				return time.Time{}, time.Time{}, err
			}
			return ps, pe, nil
		}
	}
	return time.Time{}, time.Time{}, nil
}

func toCalendarItem(row model.Iteration, phases []model.IterationCalendar, meta []types.IterationPhaseDTO, creator *types.LifecycleProjectOwner) types.IterationCalendarItem {
	metaByKey := map[string]types.IterationPhaseDTO{}
	for _, m := range meta {
		metaByKey[m.Key] = m
	}
	if len(metaByKey) == 0 {
		if tpl, err := iteration.GetTypeTemplate(row.IterationType); err == nil {
			for _, p := range tpl.Phases {
				metaByKey[p.Key] = types.IterationPhaseDTO{Key: p.Key, Name: p.Name, Category: p.Category}
			}
		}
	}
	outPhases := make([]types.IterationPhaseDTO, 0, len(phases))
	for _, p := range phases {
		name := p.PhaseKey
		category := ""
		if m, ok := metaByKey[p.PhaseKey]; ok {
			if m.Name != "" {
				name = m.Name
			}
			category = m.Category
		}
		outPhases = append(outPhases, types.IterationPhaseDTO{
			Key:       p.PhaseKey,
			Name:      name,
			Category:  category,
			StartDate: iteration.FormatDate(p.ActualStart),
			EndDate:   iteration.FormatDate(p.ActualEnd),
			IsManual:  p.IsManual,
		})
	}
	return types.IterationCalendarItem{
		Iteration: toIterationDTO(row, creator),
		Phases:    outPhases,
	}
}

func resolveIterationCreatorCached(ctx context.Context, svcCtx *svc.ServiceContext, userID string, cache map[string]*types.LifecycleProjectOwner) *types.LifecycleProjectOwner {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	if cache != nil {
		if c, ok := cache[userID]; ok {
			return c
		}
	}
	creator := resolveIterationCreator(ctx, svcCtx, userID)
	if cache != nil {
		cache[userID] = creator
	}
	return creator
}
