package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

var ErrMetricsForbidden = errors.New("forbidden: metrics require system admin")

type MeegleBaselineLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewMeegleBaselineLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MeegleBaselineLogic {
	return &MeegleBaselineLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

type MeegleBucketCount struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type MeegleTypeDist struct {
	Segment    string              `json:"segment"`
	Count      int                 `json:"count"`
	AvgDays    float64             `json:"avg_days"`
	MedianDays float64             `json:"median_days"`
	P90Days    float64             `json:"p90_days"`
	Buckets    []MeegleBucketCount `json:"buckets"`
}

type MeeglePeriodPoint struct {
	Period     string  `json:"period"`
	Segment    string  `json:"segment"`
	Count      int     `json:"count"`
	MedianDays float64 `json:"median_days"`
	AvgDays    float64 `json:"avg_days"`
}

type MeegleBaselineResponse struct {
	Configured bool                `json:"configured"`
	Period     string              `json:"period"`
	BucketKeys []string            `json:"bucket_keys"`
	Items      []MeegleTypeDist    `json:"items"`
	RoleItems  []MeegleTypeDist    `json:"role_items"`
	Trend      []MeeglePeriodPoint `json:"trend"`
	Total      int                 `json:"total"`
}

type MeegleBaselineDetailItem struct {
	StoryID      string  `json:"story_id"`
	StoryKey     string  `json:"story_key"`
	StoryName    string  `json:"story_name"`
	ProjectName  string  `json:"project_name"`
	BusinessName string  `json:"business_name"`
	Iteration    string  `json:"iteration"`
	AllWorkDays  float64 `json:"all_work_days"`
	Segment      string  `json:"segment"`
	DeliveryDays float64 `json:"delivery_days"`
	CreateAt     string  `json:"create_at"`
	FinishTime   string  `json:"finish_time"`
}

type MeegleBaselineDetailsResponse struct {
	Configured bool                       `json:"configured"`
	Segment    string                     `json:"segment"`
	Total      int                        `json:"total"`
	Items      []MeegleBaselineDetailItem `json:"items"`
}

func normalizeMeeglePeriod(period string) string {
	switch strings.TrimSpace(period) {
	case "quarter", "year":
		return strings.TrimSpace(period)
	default:
		return "month"
	}
}

func emptyMeegleBaseline(period string) *MeegleBaselineResponse {
	return &MeegleBaselineResponse{
		Configured: false,
		Period:     period,
		BucketKeys: []string{},
		Items:      []MeegleTypeDist{},
		RoleItems:  []MeegleTypeDist{},
		Trend:      []MeeglePeriodPoint{},
	}
}

func emptyMeegleBaselineDetails(segment string) *MeegleBaselineDetailsResponse {
	if strings.TrimSpace(segment) == "" {
		segment = "总体"
	}
	return &MeegleBaselineDetailsResponse{
		Configured: false,
		Segment:    segment,
		Items:      []MeegleBaselineDetailItem{},
	}
}

func (l *MeegleBaselineLogic) GetMeegleBaseline(period, from, to string, excludeDeliveryOutliers bool) (*MeegleBaselineResponse, error) {
	period = normalizeMeeglePeriod(period)
	if l == nil || l.svcCtx == nil {
		return emptyMeegleBaseline(period), nil
	}
	if !l.svcCtx.Conf().Auth.DisableMiddleware {
		userID, _ := l.ctx.Value(ctxkey.UserIDKey).(string)
		if l.svcCtx.RoleAssignmentsModel == nil {
			return nil, ErrMetricsForbidden
		}
		isAdmin, err := l.svcCtx.RoleAssignmentsModel.IsSystemAdmin(l.ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("check system admin failed: %w", err)
		}
		if !isAdmin {
			return nil, ErrMetricsForbidden
		}
	}

	base := strings.TrimRight(strings.TrimSpace(l.svcCtx.Conf().MeegleMetric.BaseURL), "/")
	if base == "" {
		return emptyMeegleBaseline(period), nil
	}

	timeout := time.Duration(l.svcCtx.Conf().MeegleMetric.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	query := url.Values{}
	query.Set("period", period)
	query.Set("excludeDeliveryOutliers", fmt.Sprintf("%t", excludeDeliveryOutliers))
	if strings.TrimSpace(from) != "" {
		query.Set("from", strings.TrimSpace(from))
	}
	if strings.TrimSpace(to) != "" {
		query.Set("to", strings.TrimSpace(to))
	}
	endpoint := fmt.Sprintf("%s/api/meegle/baseline?%s", base, query.Encode())
	req, err := http.NewRequestWithContext(l.ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build meegle request failed: %w", err)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("call meegle baseline failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("meegle baseline returned %d: %s", resp.StatusCode, string(body))
	}
	var out MeegleBaselineResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode meegle baseline failed: %w", err)
	}
	out.Configured = true
	if out.Period == "" {
		out.Period = period
	}
	if out.BucketKeys == nil {
		out.BucketKeys = []string{}
	}
	if out.Items == nil {
		out.Items = []MeegleTypeDist{}
	}
	if out.RoleItems == nil {
		out.RoleItems = []MeegleTypeDist{}
	}
	if out.Trend == nil {
		out.Trend = []MeeglePeriodPoint{}
	}
	return &out, nil
}

func (l *MeegleBaselineLogic) GetMeegleBaselineDetails(segment, from, to, limit string, excludeDeliveryOutliers bool) (*MeegleBaselineDetailsResponse, error) {
	if l == nil || l.svcCtx == nil {
		return emptyMeegleBaselineDetails(segment), nil
	}
	if !l.svcCtx.Conf().Auth.DisableMiddleware {
		userID, _ := l.ctx.Value(ctxkey.UserIDKey).(string)
		if l.svcCtx.RoleAssignmentsModel == nil {
			return nil, ErrMetricsForbidden
		}
		isAdmin, err := l.svcCtx.RoleAssignmentsModel.IsSystemAdmin(l.ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("check system admin failed: %w", err)
		}
		if !isAdmin {
			return nil, ErrMetricsForbidden
		}
	}

	base := strings.TrimRight(strings.TrimSpace(l.svcCtx.Conf().MeegleMetric.BaseURL), "/")
	if base == "" {
		return emptyMeegleBaselineDetails(segment), nil
	}

	timeout := time.Duration(l.svcCtx.Conf().MeegleMetric.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	query := url.Values{}
	query.Set("excludeDeliveryOutliers", fmt.Sprintf("%t", excludeDeliveryOutliers))
	if strings.TrimSpace(segment) != "" {
		query.Set("segment", strings.TrimSpace(segment))
	}
	if strings.TrimSpace(from) != "" {
		query.Set("from", strings.TrimSpace(from))
	}
	if strings.TrimSpace(to) != "" {
		query.Set("to", strings.TrimSpace(to))
	}
	if strings.TrimSpace(limit) != "" {
		query.Set("limit", strings.TrimSpace(limit))
	}
	endpoint := fmt.Sprintf("%s/api/meegle/baseline/details?%s", base, query.Encode())
	req, err := http.NewRequestWithContext(l.ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build meegle details request failed: %w", err)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("call meegle baseline details failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("meegle baseline details returned %d: %s", resp.StatusCode, string(body))
	}
	var out MeegleBaselineDetailsResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode meegle baseline details failed: %w", err)
	}
	out.Configured = true
	if out.Segment == "" {
		out.Segment = strings.TrimSpace(segment)
	}
	if out.Items == nil {
		out.Items = []MeegleBaselineDetailItem{}
	}
	return &out, nil
}
