package workbench

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ViewStore 用户自定义分类（保存的筛选视图）MongoDB 持久化层。
//
// 设计要点（见 docs/workspace/二期/自定义分类/DESIGN.md）：
//   - 分类 = 一组筛选条件 + 名字，按规则现算，不是静态成员名单；
//   - 个人私有：所有读写按 userId 隔离；
//   - 系统分类（待办/已办）的条件以代码为权威（systemViews），不可隐藏、不可删除；
//   - 自定义分类整条写入 MongoDB 的 user_work_views collection（isSystem=false）。
type ViewStore struct {
	coll *mongo.Collection
}

const (
	defaultViewSurface     = "workbench"
	workViewsCollection    = "user_work_views"
	maxCustomViews         = 50 // 单用户单作用面自定义分类上限（见 DESIGN §10.2 代价）
	errSystemViewInvisible = "system view cannot be hidden"
)

// NewViewStore 基于 MongoDB database 构造。
func NewViewStore(db *mongo.Database) *ViewStore {
	if db == nil {
		return &ViewStore{}
	}
	return &ViewStore{coll: db.Collection(workViewsCollection)}
}

// Available 判断底层 MongoDB 是否就绪。
func (s *ViewStore) Available() bool { return s != nil && s.coll != nil }

// userWorkViewDoc 对应 MongoDB collection: user_work_views。
type userWorkViewDoc struct {
	Id             string            `bson:"id"`
	UserId         string            `bson:"userId"`
	Surface        string            `bson:"surface"`
	BuiltinKey     string            `bson:"builtinKey,omitempty"`
	Name           string            `bson:"name"`
	Conditions     []FilterCondition `bson:"conditions"`
	ConditionLogic string            `bson:"conditionLogic"`
	Visible        bool              `bson:"visible"`
	SortOrder      int               `bson:"sortOrder"`
	IsSystem       bool              `bson:"isSystem"`
	CreatedAt      time.Time         `bson:"createdAt"`
	UpdatedAt      time.Time         `bson:"updatedAt"`
	DeletedAt      *time.Time        `bson:"deletedAt,omitempty"`
}

// systemViewDef 系统分类默认定义（条件权威源）。
type systemViewDef struct {
	Key            string
	Name           string
	Hint           string
	Order          int
	Conditions     []FilterCondition
	ConditionLogic string
}

// systemViews 返回某作用面的系统分类默认定义。当前仅 workbench 有系统分类。
func systemViews(surface string) []systemViewDef {
	if normalizeSurface(surface) != defaultViewSurface {
		return nil
	}
	return []systemViewDef{
		{Key: "todo", Name: "我的待办", Hint: "待开始 / 进行中", Order: 0, Conditions: []FilterCondition{
			{Field: "assignee", Op: "in", Values: []string{"$me"}},
			{Field: "workbenchGroupStatus", Op: "in", Values: []string{"pending", "in_progress"}},
		}},
		{Key: "done", Name: "我的已办", Hint: "已完成工作项", Order: 1, Conditions: []FilterCondition{
			{Field: "assignee", Op: "in", Values: []string{"$me"}},
			{Field: "workbenchGroupStatus", Op: "in", Values: []string{"completed"}},
		}},
	}
}

// findSystemView 按 key 在所有作用面里查系统分类定义，返回其所属 surface。
func findSystemView(key string) (surface string, def systemViewDef, ok bool) {
	for _, sv := range systemViews(defaultViewSurface) {
		if sv.Key == key {
			return defaultViewSurface, sv, true
		}
	}
	return "", systemViewDef{}, false
}

// ViewDTO 返回给前端的分类。系统分类的 id 即 builtinKey（前端按此 id 调 PATCH 改排序）。
type ViewDTO struct {
	Id             string            `json:"id"`
	Surface        string            `json:"surface"`
	BuiltinKey     string            `json:"builtinKey,omitempty"`
	Name           string            `json:"name"`
	Hint           string            `json:"hint,omitempty"`
	Conditions     []FilterCondition `json:"conditions"`
	ConditionLogic string            `json:"conditionLogic"`
	Visible        bool              `json:"visible"`
	SortOrder      int               `json:"sortOrder"`
	IsSystem       bool              `json:"isSystem"`
}

// CreateViewInput 新建自定义分类入参。
type CreateViewInput struct {
	Surface        string
	Name           string
	Conditions     []FilterCondition
	ConditionLogic string
}

// UpdateViewInput 更新分类入参（指针表示"未传则不改"）。
type UpdateViewInput struct {
	Name           *string
	Conditions     *[]FilterCondition
	ConditionLogic *string
	Visible        *bool
	SortOrder      *int
}

// List 返回当前用户在某作用面的全部分类（系统分类 + 自定义分类），按 sortOrder 升序。
func (s *ViewStore) List(ctx context.Context, userID, surface string) ([]ViewDTO, error) {
	surface = normalizeSurface(surface)
	out := make([]ViewDTO, 0, 8)

	// 兜底：MongoDB 不可用或未登录时，返回系统默认，保证前端始终有可用分类。
	if !s.Available() || strings.TrimSpace(userID) == "" {
		for _, sv := range systemViews(surface) {
			out = append(out, systemDefaultDTO(sv, surface))
		}
		return out, nil
	}

	filter := activeOwnerFilter(userID, surface)
	cur, err := s.coll.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "sortOrder", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)

	var docs []userWorkViewDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}

	overrides := make(map[string]userWorkViewDoc)
	customs := make([]userWorkViewDoc, 0, len(docs))
	for _, d := range docs {
		if d.IsSystem && d.BuiltinKey != "" {
			overrides[d.BuiltinKey] = d
		} else if !d.IsSystem {
			customs = append(customs, d)
		}
	}

	// 系统分类：代码默认 + 每人排序覆盖。系统分类不可隐藏，visible 永远为 true。
	for _, sv := range systemViews(surface) {
		dto := systemDefaultDTO(sv, surface)
		if ov, ok := overrides[sv.Key]; ok {
			dto.SortOrder = ov.SortOrder
		}
		out = append(out, dto)
	}

	for _, d := range customs {
		out = append(out, docToDTO(d))
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].SortOrder < out[j].SortOrder })
	return out, nil
}

// Create 新建自定义分类。
func (s *ViewStore) Create(ctx context.Context, userID string, in CreateViewInput) (*ViewDTO, error) {
	if !s.Available() {
		return nil, errors.New("mongodb not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, errors.New("user not resolved")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, errors.New("name is required")
	}
	surface := normalizeSurface(in.Surface)

	filter := activeOwnerFilter(userID, surface)
	filter["isSystem"] = false
	cnt, err := s.coll.CountDocuments(ctx, filter)
	if err != nil {
		return nil, err
	}
	if cnt >= maxCustomViews {
		return nil, fmt.Errorf("custom category limit reached (max %d)", maxCustomViews)
	}

	now := time.Now().UTC()
	doc := userWorkViewDoc{
		Id:             uuid.NewString(),
		UserId:         userID,
		Surface:        surface,
		Name:           name,
		Conditions:     normalizeConditions(in.Conditions),
		ConditionLogic: normalizeViewConditionLogic(in.ConditionLogic),
		Visible:        true,
		SortOrder:      s.nextSortOrder(ctx, userID, surface),
		IsSystem:       false,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if _, err := s.coll.InsertOne(ctx, doc); err != nil {
		return nil, err
	}
	dto := docToDTO(doc)
	return &dto, nil
}

// Update 更新分类。
//   - id 是系统分类 key（todo/done）：系统分类不可隐藏，仅允许更新 sortOrder 覆盖；
//   - id 是自定义分类 uuid：改 name/conditions/visible/sortOrder。
func (s *ViewStore) Update(ctx context.Context, userID, id string, in UpdateViewInput) (*ViewDTO, error) {
	if !s.Available() {
		return nil, errors.New("mongodb not configured")
	}
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	if userID == "" || id == "" {
		return nil, errors.New("invalid request")
	}
	now := time.Now().UTC()

	if surface, sv, ok := findSystemView(id); ok {
		if in.Visible != nil && !*in.Visible {
			return nil, errors.New(errSystemViewInvisible)
		}
		order := sv.Order
		if in.SortOrder != nil {
			order = *in.SortOrder
		} else {
			var existing userWorkViewDoc
			err := s.coll.FindOne(ctx, activeBuiltinFilter(userID, surface, sv.Key)).Decode(&existing)
			if err == nil {
				order = existing.SortOrder
			} else if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
				return nil, err
			}
		}
		update := bson.M{
			"$set": bson.M{
				"userId":         userID,
				"surface":        surface,
				"builtinKey":     sv.Key,
				"name":           sv.Name,
				"conditions":     []FilterCondition{},
				"conditionLogic": string(ConditionLogicAnd),
				"visible":        true,
				"sortOrder":      order,
				"isSystem":       true,
				"updatedAt":      now,
			},
			"$setOnInsert": bson.M{
				"id":        uuid.NewString(),
				"createdAt": now,
			},
		}
		if _, err := s.coll.UpdateOne(ctx, activeBuiltinFilter(userID, surface, sv.Key), update, options.Update().SetUpsert(true)); err != nil {
			return nil, err
		}
		dto := systemDefaultDTO(sv, surface)
		dto.SortOrder = order
		return &dto, nil
	}

	updates := bson.M{"updatedAt": now}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return nil, errors.New("name is required")
		}
		updates["name"] = name
	}
	if in.Conditions != nil {
		updates["conditions"] = normalizeConditions(*in.Conditions)
	}
	if in.ConditionLogic != nil {
		updates["conditionLogic"] = normalizeViewConditionLogic(*in.ConditionLogic)
	}
	if in.Visible != nil {
		updates["visible"] = *in.Visible
	}
	if in.SortOrder != nil {
		updates["sortOrder"] = *in.SortOrder
	}

	var doc userWorkViewDoc
	filter := activeIDFilter(userID, id)
	filter["isSystem"] = false
	err := s.coll.FindOneAndUpdate(ctx, filter, bson.M{"$set": updates}, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, errors.New("view not found")
	}
	if err != nil {
		return nil, err
	}
	dto := docToDTO(doc)
	return &dto, nil
}

// Delete 软删除自定义分类（系统分类不可删）。
func (s *ViewStore) Delete(ctx context.Context, userID, id string) error {
	if !s.Available() {
		return errors.New("mongodb not configured")
	}
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	if userID == "" || id == "" {
		return errors.New("invalid request")
	}
	now := time.Now().UTC()
	filter := activeIDFilter(userID, id)
	filter["isSystem"] = false
	res, err := s.coll.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"deletedAt": now, "updatedAt": now}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return errors.New("view not found or not deletable")
	}
	return nil
}

// nextSortOrder 取该用户该作用面当前最大排序 + 1，确保新分类排在末尾。
func (s *ViewStore) nextSortOrder(ctx context.Context, userID, surface string) int {
	base := len(systemViews(surface)) - 1
	cur, err := s.coll.Find(ctx, activeOwnerFilter(userID, surface), options.Find().
		SetSort(bson.D{{Key: "sortOrder", Value: -1}}).
		SetLimit(1).
		SetProjection(bson.M{"sortOrder": 1}))
	if err != nil {
		return base + 1
	}
	defer cur.Close(ctx)
	var docs []userWorkViewDoc
	if err := cur.All(ctx, &docs); err != nil || len(docs) == 0 {
		return base + 1
	}
	if docs[0].SortOrder > base {
		base = docs[0].SortOrder
	}
	return base + 1
}

func systemDefaultDTO(sv systemViewDef, surface string) ViewDTO {
	return ViewDTO{
		Id:             sv.Key,
		Surface:        surface,
		BuiltinKey:     sv.Key,
		Name:           sv.Name,
		Hint:           sv.Hint,
		Conditions:     sv.Conditions,
		ConditionLogic: normalizeViewConditionLogic(sv.ConditionLogic),
		Visible:        true,
		SortOrder:      sv.Order,
		IsSystem:       true,
	}
}

func docToDTO(d userWorkViewDoc) ViewDTO {
	dto := ViewDTO{
		Id:             d.Id,
		Surface:        d.Surface,
		BuiltinKey:     d.BuiltinKey,
		Name:           d.Name,
		Conditions:     normalizeConditions(d.Conditions),
		ConditionLogic: normalizeViewConditionLogic(d.ConditionLogic),
		Visible:        d.Visible,
		SortOrder:      d.SortOrder,
		IsSystem:       d.IsSystem,
	}
	if d.IsSystem && d.BuiltinKey != "" {
		if _, sv, ok := findSystemView(d.BuiltinKey); ok {
			dto.Id = sv.Key
			dto.Name = sv.Name
			dto.Hint = sv.Hint
			dto.Conditions = sv.Conditions
			dto.ConditionLogic = normalizeViewConditionLogic(sv.ConditionLogic)
			dto.Visible = true
		}
	}
	return dto
}

func normalizeConditions(conds []FilterCondition) []FilterCondition {
	if conds == nil {
		return []FilterCondition{}
	}
	return append([]FilterCondition{}, conds...)
}

func normalizeViewConditionLogic(logic string) string {
	if strings.EqualFold(strings.TrimSpace(logic), string(ConditionLogicOr)) {
		return string(ConditionLogicOr)
	}
	return string(ConditionLogicAnd)
}

func activeOwnerFilter(userID, surface string) bson.M {
	return bson.M{
		"userId":  userID,
		"surface": surface,
		"$or": bson.A{
			bson.M{"deletedAt": bson.M{"$exists": false}},
			bson.M{"deletedAt": nil},
		},
	}
}

func activeBuiltinFilter(userID, surface, builtinKey string) bson.M {
	f := activeOwnerFilter(userID, surface)
	f["builtinKey"] = builtinKey
	return f
}

func activeIDFilter(userID, id string) bson.M {
	return bson.M{
		"id":     id,
		"userId": userID,
		"$or": bson.A{
			bson.M{"deletedAt": bson.M{"$exists": false}},
			bson.M{"deletedAt": nil},
		},
	}
}

func normalizeSurface(surface string) string {
	surface = strings.TrimSpace(surface)
	if surface == "" {
		return defaultViewSurface
	}
	return surface
}
