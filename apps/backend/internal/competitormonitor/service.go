package competitormonitor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ItemClaim struct {
	DedupeKey  string `gorm:"primaryKey"`
	DeliveryID string
	ItemID     string
}

func (ItemClaim) TableName() string { return "competitor_monitor_item_claims" }

type Service struct {
	DB        *gorm.DB
	Directory Directory
	Messenger Messenger
	Config    func() Config
}

func New(db *gorm.DB, config func() Config, m Messenger) *Service {
	return &Service{DB: db, Directory: SQLDirectory{DB: db}, Messenger: m, Config: config}
}

func (s *Service) monitor(id string) (Monitor, error) {
	if s == nil || s.DB == nil || s.Config == nil {
		return Monitor{}, ErrUnavailable
	}
	cfg := s.Config()
	if !cfg.Enabled || cfg.Validate() != nil {
		return Monitor{}, ErrUnavailable
	}
	for _, m := range cfg.configuredMonitors() {
		if m.ID != id {
			continue
		}
		m.AllowedHosts = cfg.monitorAllowedHosts(m)
		return m, nil
	}
	return Monitor{}, ErrForbidden
}
func digest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func (s *Service) Accept(ctx context.Context, raw []byte) (StoredReport, bool, error) {
	var result StoredReport
	var identity struct {
		MonitorID string `json:"monitor_id"`
	}
	if json.Unmarshal(raw, &identity) != nil {
		return result, false, ErrInvalid
	}
	if _, err := uuid.Parse(identity.MonitorID); err != nil {
		return result, false, ErrInvalid
	}
	m, e := s.monitor(identity.MonitorID)
	if e != nil {
		return result, false, e
	}
	report, e := decodeAuthorizedReport(raw, m)
	if e != nil {
		return result, false, e
	}
	var canonical map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if e := decoder.Decode(&canonical); e != nil {
		return result, false, ErrInvalid
	}
	// Freeze the server-authorized space before storing the report. Use the
	// same canonical snapshot for retries so a rebound monitor cannot adopt it.
	if report.RouteSnapshot != nil && report.RouteSnapshot.SpaceID == "" {
		canonical["route_snapshot"].(map[string]any)["space_id"] = m.SpaceID
	}
	body, e := json.Marshal(canonical)
	if e != nil {
		return result, false, ErrInvalid
	}
	// Idempotent retries use the saved snapshot even if current routes, Owners
	// or Lark APIs are unavailable. Conflicting content never replaces it.
	var prior StoredReport
	lookup := s.DB.WithContext(ctx).Where("monitor_id = ? AND run_id = ?", report.MonitorID, report.RunID).First(&prior).Error
	if lookup == nil {
		if prior.Digest != digest(body) {
			return prior, false, ErrConflict
		}
		return prior, true, nil
	}
	if !errors.Is(lookup, gorm.ErrRecordNotFound) {
		return result, false, lookup
	}
	if m.MappingVersion != "" && report.MappingVersion != m.MappingVersion {
		return result, false, errMappingVersion
	}
	if e := s.validateSnapshotTargets(ctx, m, report); e != nil {
		return result, false, e
	}
	result = StoredReport{ID: uuid.NewString(), MonitorID: report.MonitorID, RunID: report.RunID, Body: string(body), Digest: digest(body), CreatedAt: time.Now().UTC()}
	duplicate := false
	e = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		insert := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "monitor_id"}, {Name: "run_id"}}, DoNothing: true}).Create(&result)
		if insert.Error != nil {
			return insert.Error
		}
		if insert.RowsAffected > 0 {
			return nil
		}
		var saved StoredReport
		if e := tx.Where("monitor_id = ? AND run_id = ?", report.MonitorID, report.RunID).First(&saved).Error; e != nil {
			return e
		}
		if saved.Digest != result.Digest {
			return ErrConflict
		}
		result = saved
		duplicate = true
		return nil
	})
	return result, duplicate, e
}
func (s *Service) Prepare(ctx context.Context) error {
	if s == nil || s.DB == nil || s.Config == nil {
		return nil
	}
	cfg := s.Config()
	monitors := cfg.configuredMonitors()
	if !cfg.Enabled || len(monitors) == 0 {
		return nil
	}
	// Reports from a removed monitor stay pending so restoring its configuration
	// resumes delivery. Workers sharing a database claim only their own monitors.
	monitorIDs := make([]string, 0, len(monitors))
	for _, m := range monitors {
		monitorIDs = append(monitorIDs, m.ID)
	}
	var heldAt time.Time
	var heldID string
	for prepared := 0; prepared < 20; {
		found := false
		e := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var saved StoredReport
			query := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
				Where("prepared = ? AND monitor_id IN ?", false, monitorIDs)
			if heldID != "" {
				query = query.Where("(created_at, id) > (?, ?)", heldAt, heldID)
			}
			e := query.Order("created_at,id").First(&saved).Error
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return nil
			}
			if e != nil {
				return e
			}
			found = true
			m, e := s.monitor(saved.MonitorID)
			if e != nil && !errors.Is(e, ErrForbidden) {
				return e
			}
			var report Report
			if err := json.Unmarshal([]byte(saved.Body), &report); err != nil {
				return err
			}
			if e != nil || !m.acceptsCompetitor(report.CompetitorID) || (report.RouteSnapshot != nil && report.RouteSnapshot.SpaceID != m.SpaceID) {
				// A reconfigured monitor can also have newer reports in its new
				// scope. Advance this pass without consuming the old report.
				heldAt, heldID = saved.CreatedAt, saved.ID
				logx.WithContext(ctx).Infof("[competitor-monitor] report waiting for monitor authorization: monitor=%s report=%s", saved.MonitorID, saved.ID)
				return nil
			}
			m = reportMonitor(m, report)
			byBusiness := map[string][]Item{}
			order := []string{}
			if m.Enabled {
				for _, item := range report.Items {
					if !Eligible(report, item, m) {
						continue
					}
					business, chat := m.itemDestination(item)
					if business == "" || chat == "" {
						logx.WithContext(ctx).Infof("[competitor-monitor] item retained without a business/group binding: report=%s item=%s", saved.ID, item.ID)
						continue
					}
					if _, ok := byBusiness[business]; !ok {
						order = append(order, business)
					}
					byBusiness[business] = append(byBusiness[business], item)
				}
			}
			for _, business := range order {
				selected := byBusiness[business]
				_, chat := m.itemDestination(selected[0])
				for len(selected) > 0 {
					batch := selected
					if len(batch) > 10 {
						batch = batch[:10]
					}
					selected = selected[len(batch):]
					job := Delivery{ID: uuid.NewString(), ReportID: saved.ID, Kind: "summary", ChatID: chat, State: "pending", NextAttemptAt: time.Now().UTC(), CreatedAt: time.Now().UTC()}
					ids := []string{}
					for _, item := range batch {
						key, _ := json.Marshal([]string{report.MonitorID, report.MonitorTask, report.CompetitorID, item.ID, chat})
						claim := ItemClaim{DedupeKey: digest(key), DeliveryID: job.ID, ItemID: item.ID}
						q := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&claim)
						if q.Error != nil {
							return q.Error
						}
						if q.RowsAffected > 0 {
							ids = append(ids, item.ID)
						}
					}
					if len(ids) > 0 {
						b, _ := json.Marshal(ids)
						job.ItemIDs = string(b)
						if e := tx.Create(&job).Error; e != nil {
							return e
						}
					}
				}
			}
			prepared++
			return tx.Model(&StoredReport{}).Where("id = ?", saved.ID).Update("prepared", true).Error
		})
		if e != nil {
			return e
		}
		if !found {
			return nil
		}
	}
	return nil
}
func (s *Service) DispatchOnce(ctx context.Context) (bool, error) {
	if s == nil || s.DB == nil || !s.Config().Enabled {
		return false, nil
	}
	now := time.Now().UTC()
	var job Delivery
	found := false
	uncertain := false
	e := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("kind IN ?", []string{"summary", "detail"}).
			Where("((state = ? AND next_attempt_at <= ?) OR (state = ? AND lease_until < ?))", "pending", now, "sending", now).
			Order("created_at,id").First(&job).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		found = true
		if job.FirstAttemptAt != nil && now.Sub(*job.FirstAttemptAt) > 55*time.Minute {
			job.State = "unknown"
			return tx.Model(&Delivery{}).Where("id = ?", job.ID).Updates(map[string]any{"state": "unknown", "last_error": "delivery result requires reconciliation"}).Error
		}
		uncertain = job.LastError == "delivery_result_uncertain" || (job.State == "sending" && job.FirstAttemptAt != nil)
		job.ClaimID = uuid.NewString()
		job.State = "sending"
		job.Attempts++
		lease := now.Add(2 * time.Minute)
		job.LeaseUntil = &lease
		return tx.Model(&Delivery{}).Where("id = ?", job.ID).Updates(map[string]any{"state": job.State, "claim_id": job.ClaimID, "attempts": job.Attempts, "lease_until": lease}).Error
	})
	if e != nil || !found || job.State != "sending" {
		return found, e
	}
	attemptCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var reportRow StoredReport
	e = s.DB.WithContext(attemptCtx).Where("id = ?", job.ReportID).First(&reportRow).Error
	var report Report
	if e == nil {
		e = json.Unmarshal([]byte(reportRow.Body), &report)
	}
	var m Monitor
	if e == nil {
		m, e = s.monitor(report.MonitorID)
	}
	var business string
	var items []Item
	ids := job.itemIDs()
	if e == nil {
		m = reportMonitor(m, report)
		business, items = deliveryItems(m, report, job, ids)
		if len(items) == 0 {
			e = fmt.Errorf("notification business/group configuration changed")
		}
	}
	if e == nil && job.Kind == "summary" && strings.HasPrefix(business, "fallback:") {
		e = s.validateFallbackChat(attemptCtx, job.ChatID)
	}
	if e == nil && job.Payload == "" {
		if job.Kind == "summary" {
			routes := []Routing{}
			for _, item := range items {
				key := ""
				if item.Taxonomy != nil {
					key = *item.Taxonomy
				}
				route, err := s.resolveNotificationOwners(attemptCtx, m, key)
				if err != nil {
					e = err
					break
				}
				routes = append(routes, route)
			}
			if e == nil {
				job.Payload, e = RenderSummary(businessReport(m, report, business), job.ID, items, routes)
				if errors.Is(e, ErrCardTooLarge) && len(items) > 1 {
					return true, s.splitDelivery(attemptCtx, job, ids)
				}
			}
		} else {
			job.Payload, e = RenderDetailForDelivery(report, items[0], job.ParentID, s.Config().FrontendURL)
		}
		if e == nil {
			q := s.DB.WithContext(attemptCtx).Model(&Delivery{}).Where("id = ? AND claim_id = ? AND state = ?", job.ID, job.ClaimID, "sending").Update("payload", job.Payload)
			e = q.Error
			if q.RowsAffected != 1 && e == nil {
				e = ErrConflict
			}
		}
	}
	var message string
	remoteAttempt := false
	if e == nil && s.Messenger == nil {
		e = ErrUnavailable
	}
	if e == nil {
		if job.FirstAttemptAt == nil {
			job.FirstAttemptAt = &now
			q := s.DB.WithContext(attemptCtx).Model(&Delivery{}).Where("id = ? AND claim_id = ? AND state = ?", job.ID, job.ClaimID, "sending").Update("first_attempt_at", now)
			e = q.Error
			if q.RowsAffected != 1 && e == nil {
				e = ErrConflict
			}
		}
		if e == nil {
			if job.Kind == "summary" {
				remoteAttempt = true
				message, e = s.Messenger.SendMessageWithUUID(attemptCtx, job.ChatID, "chat_id", "interactive", job.Payload, job.ID)
			} else {
				var parent Delivery
				e = s.DB.WithContext(attemptCtx).Where("id = ? AND state = ?", job.ParentID, "sent").First(&parent).Error
				if e == nil {
					remoteAttempt = true
					message, e = s.Messenger.ReplyCardWithUUID(attemptCtx, parent.MessageID, job.Payload, job.ID)
				}
			}
		}
	}
	if e == nil && message == "" {
		e = ErrUnavailable
	}
	state, last := "sent", ""
	next := now
	if e != nil {
		state = "pending"
		last = "dependency or delivery failure"
		next = now.Add(time.Duration(job.Attempts*job.Attempts) * 30 * time.Second)
		var limited *larkopenapi.MessageRateLimitError
		rateLimited := errors.As(e, &limited)
		if remoteAttempt && !rateLimited {
			uncertain = true
		}
		if uncertain {
			last = "delivery_result_uncertain"
		}
		if rateLimited && limited.RetryAfterSeconds > 0 {
			next = now.Add(time.Duration(limited.RetryAfterSeconds) * time.Second)
		}
		if errors.Is(e, ErrCardTooLarge) {
			last = "card exceeds display limit"
		}
		if job.Attempts >= 5 || errors.Is(e, ErrCardTooLarge) {
			state = "failed"
			if uncertain {
				state = "unknown"
			}
		}
	}
	finish := s.DB.WithContext(ctx).Model(&Delivery{}).Where("id = ? AND claim_id = ? AND state = ?", job.ID, job.ClaimID, "sending").Updates(map[string]any{"state": state, "message_id": message, "last_error": last, "next_attempt_at": next, "lease_until": nil})
	if finish.Error != nil {
		return true, finish.Error
	}
	if finish.RowsAffected != 1 {
		return true, ErrConflict
	}
	return true, e
}
func selectItems(r Report, ids []string) []Item {
	out := []Item{}
	for _, id := range ids {
		for _, i := range r.Items {
			if i.ID == id {
				out = append(out, i)
				break
			}
		}
	}
	return out
}

// QueueDetail accepts clicks authenticated by the card callback handlers.
func (s *Service) QueueDetail(ctx context.Context, id, itemID, chat, message string) error {
	var parent Delivery
	if e := s.DB.WithContext(ctx).Where("id = ? AND state = ? AND kind = ?", id, "sent", "summary").First(&parent).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrForbidden
		}
		return e
	}
	if time.Since(parent.CreatedAt) > 90*24*time.Hour || parent.ChatID != chat || parent.MessageID != message {
		return ErrForbidden
	}
	var ids []string
	if json.Unmarshal([]byte(parent.ItemIDs), &ids) != nil {
		return ErrForbidden
	}
	allowed := false
	for _, i := range ids {
		allowed = allowed || i == itemID
	}
	if !allowed {
		return ErrForbidden
	}
	var saved StoredReport
	if e := s.DB.WithContext(ctx).Where("id = ?", parent.ReportID).First(&saved).Error; e != nil {
		return e
	}
	if _, e := s.monitor(saved.MonitorID); e != nil {
		return e
	}
	// Details are already addressed to this chat. A valid click on the exact
	// sent message/item may read them without a Codrive account, space role or
	// resource-pool Owner profile. Callback authentication is handled upstream.
	b, _ := json.Marshal([]string{itemID})
	job := Delivery{ID: uuid.NewString(), ReportID: saved.ID, Kind: "detail", ParentID: id, ChatID: chat, ItemIDs: string(b), State: "pending", CreatedAt: time.Now().UTC(), NextAttemptAt: time.Now().UTC()}
	// Save the card with its authorized click. A sender on a different
	// release version then delivers the same payload instead of rendering it.
	var report Report
	if err := json.Unmarshal([]byte(saved.Body), &report); err != nil {
		return err
	}
	if base := s.Config().FrontendURL; validFrontendURL(report.frontendURL(base)) || report.detailResearchURL() != "" {
		items := selectItems(report, []string{itemID})
		if len(items) != 1 {
			return ErrForbidden
		}
		payload, err := RenderDetailForDelivery(report, items[0], parent.ID, base)
		if err != nil {
			return err
		}
		job.Payload = payload
	}
	return s.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&job).Error
}
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if s.Config().Enabled {
			if err := s.Prepare(ctx); err != nil {
				logx.WithContext(ctx).Error("[competitor-monitor] report preparation failed")
			}
			for n := 0; n < 20; n++ {
				ok, err := s.DispatchOnce(ctx)
				if err != nil {
					logx.WithContext(ctx).Error("[competitor-monitor] delivery failed; persisted for retry or reconciliation")
				}
				if !ok {
					break
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Split only before a remote attempt, preserving each item's dedup claim.
func (s *Service) splitDelivery(ctx context.Context, job Delivery, ids []string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current Delivery
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND claim_id = ? AND state = ?", job.ID, job.ClaimID, "sending").First(&current).Error; e != nil {
			return e
		}
		if current.FirstAttemptAt != nil {
			return ErrConflict
		}
		for _, part := range [][]string{ids[:len(ids)/2], ids[len(ids)/2:]} {
			body, _ := json.Marshal(part)
			child := Delivery{ID: uuid.NewString(), ReportID: job.ReportID, Kind: "summary", ChatID: job.ChatID, ItemIDs: string(body), State: "pending", CreatedAt: time.Now().UTC(), NextAttemptAt: time.Now().UTC()}
			if e := tx.Create(&child).Error; e != nil {
				return e
			}
			q := tx.Model(&ItemClaim{}).Where("delivery_id = ? AND item_id IN ?", job.ID, part).Update("delivery_id", child.ID)
			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected != int64(len(part)) {
				return ErrConflict
			}
		}
		return tx.Model(&Delivery{}).Where("id = ? AND claim_id = ?", job.ID, job.ClaimID).Updates(map[string]any{"state": "split", "lease_until": nil}).Error
	})
}
