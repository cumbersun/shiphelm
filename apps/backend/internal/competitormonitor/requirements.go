package competitormonitor

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RequirementReference struct {
	DeliveryID string `json:"deliveryId"`
	ItemID     string `json:"itemId"`
}
type RequirementLink struct {
	DeliveryID    string `gorm:"primaryKey"`
	ItemID        string `gorm:"primaryKey"`
	RequirementID string
	CreatedBy     string
	CreatedAt     time.Time
}

func (RequirementLink) TableName() string { return "competitor_monitor_requirements" }

type RequirementPrefill struct {
	Title                 string `json:"title"`
	Description           string `json:"description"`
	SpaceID               string `json:"spaceId"`
	LeadBusinessID        string `json:"leadBusinessId,omitempty"`
	ExistingRequirementID string `json:"existingRequirementId,omitempty"`
}

func (s *Service) requirementSource(ctx context.Context, ref RequirementReference, lock bool) (Monitor, Report, Item, error) {
	var d Delivery
	if s == nil || s.DB == nil || s.Config == nil || !s.Config().Enabled {
		return Monitor{}, Report{}, Item{}, ErrUnavailable
	}
	var r Report
	var item Item
	q := s.DB.WithContext(ctx)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	e := q.Where("id=? AND kind='summary' AND state='sent'", ref.DeliveryID).First(&d).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		e = ErrForbidden
	}
	if e != nil {
		return Monitor{}, r, item, e
	}
	ids := d.itemIDs()
	if !slices.Contains(ids, ref.ItemID) {
		return Monitor{}, r, item, ErrForbidden
	}
	var saved StoredReport
	if e = s.DB.WithContext(ctx).First(&saved, "id=?", d.ReportID).Error; e != nil {
		return Monitor{}, r, item, e
	}
	m, e := s.monitor(saved.MonitorID)
	if e != nil {
		return m, r, item, e
	}
	if e = json.Unmarshal([]byte(saved.Body), &r); e != nil {
		return m, r, item, e
	}
	m = reportMonitor(m, r)
	_, items := deliveryItems(m, r, d, ids)
	for _, i := range items {
		if i.ID == ref.ItemID {
			return m, r, i, nil
		}
	}
	return m, r, item, ErrForbidden
}

// Callers must authorize the returned space before exposing this snapshot.
func (s *Service) RequirementPrefill(ctx context.Context, ref RequirementReference) (RequirementPrefill, error) {
	m, r, i, e := s.requirementSource(ctx, ref, false)
	if e != nil {
		return RequirementPrefill{}, e
	}
	p := RequirementPrefill{SpaceID: m.SpaceID}
	summary := i.Summary
	if i.Original != nil {
		summary = i.Original.Summary
	}
	title := summary
	var text strings.Builder
	add := func(label, value string) {
		text.WriteString("<p><strong>" + html.EscapeString(label) + "：</strong>" + html.EscapeString(value) + "</p>")
	}
	add("竞品 / 运行", r.CompetitorID+" / "+r.RunID)
	add("摘要", summary)
	add("置信度", i.displayConfidence())
	if r.MonitorTask == "release_monitor" {
		var f Feature
		_ = json.Unmarshal(i.Detail, &f)
		title = featureName(f, i)
		add("业务域 / 模块", f.Domain+" / "+f.Module)
		if f.FunctionID != nil {
			add("功能点 ID", *f.FunctionID)
		}
		add("变化 / 比较状态", i.Change+" / "+i.Comparison)
		add("变化前", f.Before)
		add("变化后", f.After)
		add("判断层级", f.Claim)
		add("用户侧表现 / 功能状态", f.Visibility+" / "+f.Activation)
		add("证据独立性", strings.Join(f.Independence, "；"))
	} else {
		var a Activity
		_ = json.Unmarshal(i.Detail, &a)
		if i.Original != nil {
			title = i.Original.Title
		}
		add("事实", strings.Join(a.Facts, "；"))
		add("策略判断", a.Signal)
		add("判断性质", a.Claim)
	}
	add("待确认", unknownText(r, i.Unknowns))
	links := append([]Link{}, i.Evidence...)
	links = append(links, Link{Title: "原始记录", URL: i.Source.URL})
	if r.ReportURL != "" {
		links = append(links, Link{Title: "完整报告", URL: r.ReportURL})
	}
	for _, link := range links {
		if !allowedURL(link.URL, m.AllowedHosts) {
			return p, ErrInvalid
		}
		text.WriteString("<p><a href=\"" + html.EscapeString(link.URL) + "\">" + html.EscapeString(link.Title) + "</a></p>")
	}
	p.Description = text.String()
	p.Title = short("【竞品监控】"+title, 100)
	if i.Taxonomy != nil {
		route, e := s.Directory.Resolve(ctx, m, *i.Taxonomy)
		if e != nil {
			return p, e
		}
		p.LeadBusinessID = route.BusinessID
	}
	var link RequirementLink
	e = s.DB.WithContext(ctx).Where("delivery_id=? AND item_id=?", ref.DeliveryID, ref.ItemID).First(&link).Error
	if e == nil {
		p.ExistingRequirementID = link.RequirementID
	} else if !errors.Is(e, gorm.ErrRecordNotFound) {
		return p, e
	}
	return p, nil
}

// CreateRequirementInTransaction runs only on the caller's transaction-bound
// service. The requirement and its source link commit together.
func (s *Service) CreateRequirementInTransaction(ctx context.Context, ref RequirementReference, actor string, authorize func(spaceID string) error, create func(spaceID string) (string, error)) (RequirementLink, error) {
	var result RequirementLink
	if actor == "" {
		return result, ErrForbidden
	}
	m, _, _, e := s.requirementSource(ctx, ref, true)
	if e != nil {
		return result, e
	}
	if e = authorize(m.SpaceID); e != nil {
		return result, e
	}
	e = s.DB.WithContext(ctx).Where("delivery_id=? AND item_id=?", ref.DeliveryID, ref.ItemID).First(&result).Error
	if !errors.Is(e, gorm.ErrRecordNotFound) {
		return result, e
	}
	requirementID, e := create(m.SpaceID)
	if e != nil {
		return result, e
	}
	if requirementID == "" {
		return result, ErrInvalid
	}
	result = RequirementLink{DeliveryID: ref.DeliveryID, ItemID: ref.ItemID, RequirementID: requirementID, CreatedBy: actor, CreatedAt: time.Now().UTC()}
	e = s.DB.WithContext(ctx).Create(&result).Error
	return result, e
}
func validFrontendURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")))
}
func (r Report) frontendURL(fallback string) string {
	if r.RouteSnapshot != nil && r.RouteSnapshot.FrontendURL != "" {
		return r.RouteSnapshot.FrontendURL
	}
	return fallback
}

func (r Report) detailResearchURL() string {
	if r.RouteSnapshot != nil {
		return r.RouteSnapshot.ResearchURL
	}
	return ""
}

func RenderDetailForDelivery(r Report, i Item, deliveryID, base string) (string, error) {
	base = r.frontendURL(base)
	researchURL := r.detailResearchURL()
	var requirementURL string
	if validFrontendURL(base) {
		base = strings.TrimRight(base, "/")
		q := url.Values{"competitorDeliveryId": {deliveryID}, "competitorItemId": {i.ID}}
		requirementURL = base + "/requirements/create?" + q.Encode()
		if researchURL == "" {
			researchURL = base + "/open/cosignal"
		}
	}
	return renderDetail(r, i, requirementURL, researchURL)
}
