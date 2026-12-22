package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func GetReleaseDashboardHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filters, err := parseReleaseDashboardFilters(r)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		page, err := parseReleaseDashboardPage(r.URL.Query().Get("todayPage"), 1, 0)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		data, err := logic.NewReleaseDashboardLogic(r.Context(), svcCtx).GetDashboard(filters, page)
		writeReleaseDashboardResult(r, w, data, err)
	}
}

func GetReleaseDashboardDayHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filters, err := parseReleaseDashboardFilters(r)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		date := strings.TrimSpace(pathvar.Vars(r)["date"])
		if _, err = time.Parse("2006-01-02", date); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "日期格式必须为 YYYY-MM-DD")
			return
		}
		page, err := parseReleaseDashboardPage(r.URL.Query().Get("page"), 1, 0)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		pageSize, err := parseReleaseDashboardPage(r.URL.Query().Get("pageSize"), 20, 20)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		data, err := logic.NewReleaseDashboardLogic(r.Context(), svcCtx).GetDay(filters, date, page, pageSize)
		writeReleaseDashboardResult(r, w, data, err)
	}
}

func GetReleaseDashboardAnomaliesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filters, err := parseReleaseDashboardFilters(r)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		page, err := parseReleaseDashboardPage(r.URL.Query().Get("page"), 1, 0)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		pageSize, err := parseReleaseDashboardPage(r.URL.Query().Get("pageSize"), 20, 20)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		data, err := logic.NewReleaseDashboardLogic(r.Context(), svcCtx).GetAnomalies(filters, page, pageSize)
		writeReleaseDashboardResult(r, w, data, err)
	}
}

func parseReleaseDashboardFilters(r *http.Request) (types.ReleaseDashboardFilters, error) {
	clientType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("clientType")))
	if clientType != "" && clientType != "APP" && clientType != "WEB" && clientType != "H5" && clientType != "BE" {
		return types.ReleaseDashboardFilters{}, errors.New("所属端仅支持 APP、WEB、H5 或 BE")
	}
	spaceIDs, err := parseReleaseDashboardUUIDs(r.URL.Query()["spaceIds"], "spaceIds")
	if err != nil {
		return types.ReleaseDashboardFilters{}, err
	}
	businessIDs, err := parseReleaseDashboardUUIDs(r.URL.Query()["businessIds"], "businessIds")
	if err != nil {
		return types.ReleaseDashboardFilters{}, err
	}
	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
	if utf8.RuneCountInString(keyword) > 100 {
		return types.ReleaseDashboardFilters{}, errors.New("关键词不能超过 100 个字符")
	}
	return types.ReleaseDashboardFilters{ClientType: clientType, SpaceIDs: spaceIDs, BusinessIDs: businessIDs, Keyword: keyword}, nil
}

func parseReleaseDashboardUUIDs(values []string, field string) ([]string, error) {
	seen := make(map[string]struct{})
	result := make([]string, 0)
	for _, value := range values {
		for _, rawID := range strings.Split(value, ",") {
			id := strings.TrimSpace(rawID)
			if id == "" {
				continue
			}
			if _, err := uuid.Parse(id); err != nil {
				return nil, fmt.Errorf("%s 必须为有效 UUID", field)
			}
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
			result = append(result, id)
		}
	}
	return result, nil
}

func parseReleaseDashboardPage(raw string, defaultValue, maximum int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultValue, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || (maximum > 0 && value > maximum) {
		return 0, errors.New("分页参数不合法")
	}
	return value, nil
}

func writeReleaseDashboardResult(r *http.Request, w http.ResponseWriter, data any, err error) {
	if err == nil {
		writeLifecycleSuccess(r, w, http.StatusOK, data)
		return
	}
	if errors.Is(err, logic.ErrReleaseDashboardForbidden) {
		writeLifecycleCause(r, w, http.StatusForbidden, err)
		return
	}
	if strings.HasPrefix(err.Error(), "日期必须位于") {
		writeLifecycleCause(r, w, http.StatusBadRequest, err)
		return
	}
	writeLifecycleError(r, w, http.StatusInternalServerError, "发布看板加载失败")
}
