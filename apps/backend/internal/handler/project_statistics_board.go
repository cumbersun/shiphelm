package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
	"gorm.io/gorm"
)

type statisticsCard struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Scope string `json:"scope"`
	View  *int   `json:"view,omitempty"`
	X     int    `json:"x"`
	Y     int    `json:"y"`
	W     int    `json:"w"`
	H     int    `json:"h"`
}
type statisticsBoard struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Revision int              `json:"revision"`
	Cards    []statisticsCard `json:"cards"`
}

var statisticsID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

func (b statisticsBoard) valid() bool {
	if !statisticsID.MatchString(b.ID) || strings.TrimSpace(b.Name) == "" || utf8.RuneCountInString(b.Name) > 48 || b.Revision < 0 || b.Cards == nil || len(b.Cards) > 40 {
		return false
	}
	metricKinds := []string{"progress", "releasePlan", "assignment", "bugOwners", "bugRequirements", "backlog", "cycle", "discovery"}
	if b.ID == "overview" && b.Name != "概览" {
		return false
	}
	viewCounts := map[string]int{"weeklyFlow": 2, "composition": 2, "participation": 2, "progress": 3, "releasePlan": 2, "taskVolume": 3, "schedule": 2, "punctuality": 2, "estimate": 1, "bugStatus": 2, "bugFinders": 1, "bugTypes": 2, "bugDaily": 2, "taskEffort": 2, "bugCycle": 1, "discovery": 2}
	seenKinds := map[string]bool{}
	seen := map[string]bool{}
	for _, c := range b.Cards {
		live := slices.Contains(metricKinds, c.Kind)
		seenKinds[c.Kind] = true
		if c.View != nil && (*c.View < 0 || *c.View >= max(1, viewCounts[c.Kind])) {
			return false
		}
		if !live && viewCounts[c.Kind] == 0 && !slices.Contains([]string{"status", "trend", "priority", "heatmap"}, c.Kind) {
			return false
		}
		if !statisticsID.MatchString(c.ID) || seen[c.ID] || utf8.RuneCountInString(c.Title) > 80 ||
			(c.Scope != "" && c.Scope != "all" && c.Scope != "priority") || c.X < 0 || c.Y < 0 || c.Y > 10000 || c.W < 4 || c.W > 12 || c.X > 12-c.W || c.H < 6 || c.H > 24 {
			return false
		}
		seen[c.ID] = true
	}
	if b.ID == "overview" {
		for _, kind := range metricKinds {
			if !seenKinds[kind] {
				return false
			}
		}
	}
	return true
}
func mayEditStatisticsLayout(uid string, admin bool, roles []types.LifecycleProjectRoleGroup) bool {
	if uid == "" {
		return false
	}
	if admin {
		return true
	}
	for _, g := range roles {
		k := strings.ToUpper(strings.TrimSpace(g.RoleKey))
		if k != "PM" && k != "PMO" {
			continue
		}
		for _, u := range g.Users {
			mt := g.MemberType
			if mt == "" {
				mt = u.MemberType
			}
			if strings.EqualFold(mt, "OWNER") && u.UserID == uid {
				return true
			}
		}
	}
	return false
}

type statisticsBoardConfig struct {
	Boards  map[string]statisticsBoard `json:"boards"`
	Order   []string                   `json:"order"`
	CanEdit bool                       `json:"canEdit"`
}

const statisticsConfigFields = "coalesce(meta->>'statisticsBoards','{}'), coalesce(meta->>'statisticsBoardOrder','[]')"

func scanStatisticsConfig(row *sql.Row) (statisticsBoardConfig, error) {
	var config statisticsBoardConfig
	var rawBoards, rawOrder string
	if err := row.Scan(&rawBoards, &rawOrder); err != nil {
		return config, err
	}
	if err := json.Unmarshal([]byte(rawBoards), &config.Boards); err != nil {
		return config, err
	}
	var stored []string
	if err := json.Unmarshal([]byte(rawOrder), &stored); err != nil {
		return config, err
	}
	seen := map[string]bool{"overview": true, "demo": true}
	ordered := make([]string, 0, len(stored))
	for _, id := range stored {
		if _, exists := config.Boards[id]; exists && !seen[id] {
			ordered = append(ordered, id)
			seen[id] = true
		}
	}
	// Older projects had no order field. Keep their original ID order ahead of newly appended pages.
	config.Order = make([]string, 0, len(config.Boards))
	for id := range config.Boards {
		if !seen[id] {
			config.Order = append(config.Order, id)
		}
	}
	sort.Strings(config.Order)
	config.Order = append(config.Order, ordered...)
	return config, nil
}

func readStatisticsBoardConfig(ctx context.Context, db *gorm.DB, id string, lock bool) (statisticsBoardConfig, error) {
	query := "select " + statisticsConfigFields + " from projects where id=? and deleted_at is null"
	if lock {
		query += " for update"
	}
	return scanStatisticsConfig(db.WithContext(ctx).Raw(query, id).Row())
}

var errInvalidBoardOrder = errors.New("只能调整自定义专题页的顺序")
var errBoardOrderConflict = errors.New("专题页列表已更新，请按最新顺序重试")

func reorderStatisticsBoards(ctx context.Context, db *gorm.DB, project string, previous, order []string) (statisticsBoardConfig, error) {
	var cfg statisticsBoardConfig
	if len(previous) < 2 || len(order) != len(previous) || len(order) > 32 {
		return cfg, errInvalidBoardOrder
	}
	ids := make(map[string]bool, len(previous))
	for _, id := range previous {
		if !statisticsID.MatchString(id) || id == "demo" || id == "overview" || ids[id] {
			return cfg, errInvalidBoardOrder
		}
		ids[id] = true
	}
	for _, id := range order {
		if !ids[id] {
			return cfg, errInvalidBoardOrder
		}
		delete(ids, id)
	}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		cfg, err = readStatisticsBoardConfig(ctx, tx, project, true)
		if err != nil || slices.Equal(cfg.Order, order) {
			return err
		}
		if !slices.Equal(cfg.Order, previous) {
			return errBoardOrderConflict
		}
		raw, err := json.Marshal(order)
		if err != nil {
			return err
		}
		cfg.Order = order
		return tx.Exec("update projects set meta=jsonb_set(meta,'{statisticsBoardOrder}',?::jsonb) where id=?", string(raw), project).Error
	})
	return cfg, err
}

func saveStatisticsBoard(ctx context.Context, db *gorm.DB, id string, b statisticsBoard) (bool, error) {
	expected := b.Revision
	b.Revision++
	raw, err := json.Marshal(b)
	if err != nil {
		return false, err
	}
	// Merge under the project row lock. Only the edited board participates in the revision check.
	result := db.WithContext(ctx).Exec(`update projects set meta=jsonb_set(coalesce(meta,'{}'::jsonb),'{statisticsBoards}',
      coalesce(meta->'statisticsBoards','{}'::jsonb) || jsonb_build_object(?::text,?::jsonb))
      || case when ? and ?::text not in ('overview','demo') then jsonb_build_object('statisticsBoardOrder',
          coalesce(meta->'statisticsBoardOrder','[]'::jsonb) || jsonb_build_array(?::text)) else '{}'::jsonb end
      where id=? and deleted_at is null and coalesce((meta->'statisticsBoards'->(?::text)->>'revision')::int,0)=?
      and ((meta->'statisticsBoards'->(?::text)) is not null or
           ?::text = 'overview' or (select count(*) from jsonb_object_keys(coalesce(meta->'statisticsBoards','{}'::jsonb) - 'overview')) < 32)`, b.ID, string(raw), expected == 0, b.ID, b.ID, id, b.ID, expected, b.ID, b.ID)
	return result.RowsAffected == 1, result.Error
}

var errInvalidBoardDelete = errors.New("只能删除已保存的自定义专题页")
var errBoardRevisionConflict = errors.New("专题页已更新，请查看最新内容后再删除")

func deleteStatisticsBoard(ctx context.Context, db *gorm.DB, project, id string, revision int) (statisticsBoardConfig, error) {
	if !statisticsID.MatchString(id) || id == "overview" || id == "demo" || revision < 1 {
		return statisticsBoardConfig{}, errInvalidBoardDelete
	}
	// A missing page already satisfies the delete. A different revision must survive.
	cfg, err := scanStatisticsConfig(db.WithContext(ctx).Raw(`update projects set meta = jsonb_set(coalesce(meta,'{}'::jsonb),
        '{statisticsBoardOrder}', coalesce(meta->'statisticsBoardOrder','[]'::jsonb) - (?::text)) #- ARRAY['statisticsBoards', ?::text]
        where id = ? and deleted_at is null and ((meta->'statisticsBoards'->(?::text)) is null
            or (meta->'statisticsBoards'->(?::text)->>'revision')::int = ?)
        returning `+statisticsConfigFields, id, id, project, id, id, revision).Row())
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, errBoardRevisionConflict
	}
	return cfg, err
}

func ProjectStatisticsBoardsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return projectStatisticsHandler(s, false)
}
func ProjectStatisticsMetricsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return projectStatisticsHandler(s, true)
}
func projectStatisticsHandler(s *svc.ServiceContext, metrics bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleError(r, w, 400, "invalid project")
			return
		}
		if _, err := uuid.Parse(path.ID); err != nil {
			writeLifecycleError(r, w, 400, "invalid project")
			return
		}
		ctx := lifecycleAPIContext(r)
		project, err := logic.NewLifecycleAPILogic(ctx, s).GetProject(path.ID)
		if err != nil {
			status := 500
			if errors.Is(err, logic.ErrPermSpaceRead) {
				status = 403
			} else if err.Error() == "project not found" {
				status = 404
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		if metrics {
			data, err := logic.NewSearchQueryLogic(ctx, s).ProjectStatisticsSnapshot(project.ID, project.SpaceID)
			if err != nil {
				status := http.StatusInternalServerError
				if errors.Is(err, logic.ErrPermSpaceRead) {
					status = http.StatusForbidden
				}
				writeLifecycleCause(r, w, status, err)
				return
			}
			writeLifecycleSuccess(r, w, http.StatusOK, data)
			return
		}
		uid, _ := ctx.Value(ctxkey.UserIDKey).(string)
		edit := mayEditStatisticsLayout(uid, logic.IsSystemAdminFromCtx(ctx), project.Members)

		if r.Method == http.MethodGet {
			cfg, err := readStatisticsBoardConfig(ctx, s.DefaultDB, path.ID, false)
			if err != nil {
				writeLifecycleCause(r, w, 500, err)
				return
			}
			cfg.CanEdit = edit
			writeLifecycleSuccess(r, w, 200, cfg)
			return
		}
		if !edit {
			writeLifecycleError(r, w, 403, "无权编辑项目统计布局")
			return
		}
		if r.Method == http.MethodPatch {
			var move struct {
				Previous []string `json:"previousOrder"`
				Order    []string `json:"order"`
			}
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
			if err := decodeJSONBody(r, &move); err != nil {
				writeLifecycleError(r, w, 400, "无效的专题页顺序")
				return
			}
			cfg, err := reorderStatisticsBoards(ctx, s.DefaultDB, path.ID, move.Previous, move.Order)
			switch {
			case errors.Is(err, errInvalidBoardOrder):
				writeLifecycleError(r, w, 400, err.Error())
			case errors.Is(err, errBoardOrderConflict):
				writeLifecycleError(r, w, 409, err.Error())
			case err != nil:
				writeLifecycleCause(r, w, 500, err)
			default:
				cfg.CanEdit = edit
				writeLifecycleSuccess(r, w, 200, cfg)
			}
			return
		}
		if r.Method == http.MethodDelete {
			var target struct {
				BoardID string `path:"boardId"`
			}
			revision, err := strconv.Atoi(r.URL.Query().Get("revision"))
			if err != nil || httpx.ParsePath(r, &target) != nil {
				writeLifecycleError(r, w, 400, "无效的专题页或版本")
				return
			}
			cfg, err := deleteStatisticsBoard(ctx, s.DefaultDB, path.ID, target.BoardID, revision)
			switch {
			case errors.Is(err, errInvalidBoardDelete):
				writeLifecycleError(r, w, 400, err.Error())
			case errors.Is(err, errBoardRevisionConflict):
				writeLifecycleError(r, w, 409, err.Error())
			case err != nil:
				writeLifecycleCause(r, w, 500, err)
			default:
				cfg.CanEdit = edit
				writeLifecycleSuccess(r, w, 200, cfg)
			}
			return
		}
		var b statisticsBoard
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		if err := decodeJSONBody(r, &b); err != nil || !b.valid() {
			writeLifecycleError(r, w, 400, "无效的看板布局")
			return
		}
		b.Name = strings.TrimSpace(b.Name)
		ok, err := saveStatisticsBoard(ctx, s.DefaultDB, path.ID, b)
		if err != nil {
			writeLifecycleCause(r, w, 500, err)
			return
		}
		if !ok {
			writeLifecycleError(r, w, 409, "布局已更新或专题页已达上限，请重新加载")
			return
		}
		b.Revision++
		writeLifecycleSuccess(r, w, 200, b)
	}
}
