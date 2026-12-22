package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/tool"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type VibeShareLogic struct {
	ctx context.Context
	svc *svc.ServiceContext
}

func NewVibeShareLogic(ctx context.Context, svcCtx *svc.ServiceContext) *VibeShareLogic {
	return &VibeShareLogic{ctx: ctx, svc: svcCtx}
}

var (
	ErrVibeShareForbidden = errors.New("vibe share permission denied")
	ErrVibeShareConflict  = errors.New("vibe share version conflict")
)

func VibeShareHTTPStatus(err error) int {
	if errors.Is(err, ErrVibeShareForbidden) {
		return 403
	}
	if errors.Is(err, ErrVibeShareConflict) {
		return 409
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 404
	}
	if err == nil {
		return 500
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "space_id") || strings.Contains(message, "doc_name") || strings.Contains(message, "meeting_video") {
		return 500
	}
	return 400
}

type vibeShareTopicRow struct {
	ID                  string         `gorm:"column:id"`
	SpaceID             sql.NullString `gorm:"column:space_id"`
	Title               string         `gorm:"column:title"`
	FunctionKey         string         `gorm:"column:function_key"`
	ShareCategory       string         `gorm:"column:share_category"`
	DurationMinutes     int            `gorm:"column:duration_minutes"`
	ShareDate           *time.Time     `gorm:"column:share_date"`
	Status              string         `gorm:"column:status"`
	IsCodriveIntegrated bool           `gorm:"column:is_codrive_integrated"`
	IsDelivered         bool           `gorm:"column:is_delivered"`
	NeedsFollowUp       bool           `gorm:"column:needs_follow_up"`
	IsVisible           bool           `gorm:"column:is_visible"`
	CreatedBy           string         `gorm:"column:created_by"`
	Version             int64          `gorm:"column:version"`
	MaterialURL         string         `gorm:"column:material_url"`
	MaterialDescription string         `gorm:"column:material_description"`
	LegacyPayload       []byte         `gorm:"column:legacy_payload"`
}

type vibeShareSpeaker struct {
	TopicID     string `gorm:"column:topic_id"`
	UserID      string `gorm:"column:user_id"`
	DisplayName string `gorm:"column:display_name"`
	AvatarURL   string `gorm:"column:avatar_url"`
	SortOrder   int    `gorm:"column:sort_order"`
}

type vibeShareAttachment struct {
	TopicID      string `gorm:"column:topic_id"`
	ID           string `gorm:"column:id"`
	FileName     string `gorm:"column:file_name"`
	ContentType  string `gorm:"column:content_type"`
	SizeBytes    int64  `gorm:"column:size_bytes"`
	UploadStatus string `gorm:"column:upload_status"`
}

func (l *VibeShareLogic) db() (*gorm.DB, error) {
	if l.svc == nil || l.svc.DefaultDB == nil {
		return nil, errors.New("database unavailable")
	}
	return l.svc.DefaultDB.WithContext(l.ctx), nil
}
func (l *VibeShareLogic) userID() string {
	v, _ := l.ctx.Value(ctxkey.UserIDKey).(string)
	return strings.TrimSpace(v)
}
func (l *VibeShareLogic) spaceAllowed(space string) bool {
	if strings.TrimSpace(space) == "" || l.userID() == "" {
		return false
	}
	if IsSystemAdminFromCtx(l.ctx) {
		return true
	}
	p, _ := l.ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	for _, key := range []string{"authorized_space_ids", "managed_space_ids"} {
		if ids, ok := p[key].([]string); ok {
			for _, id := range ids {
				if id == space {
					return true
				}
			}
		}
	}
	return IsManagedSpaceFromCtx(l.ctx, space)
}

const vibeShareWildcardSpaceID = "*"

func isVibeShareWildcardSpaceID(spaceID string) bool {
	return strings.TrimSpace(spaceID) == vibeShareWildcardSpaceID
}

func vibeShareQuerySpaceID(spaceID string) string {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return vibeShareWildcardSpaceID
	}
	return spaceID
}

func vibeShareSpaceIDFromNull(spaceID sql.NullString) string {
	if !spaceID.Valid || strings.TrimSpace(spaceID.String) == "" {
		return vibeShareWildcardSpaceID
	}
	return strings.TrimSpace(spaceID.String)
}

func vibeShareSpaceIDValue(spaceID string) interface{} {
	if isVibeShareWildcardSpaceID(spaceID) {
		return nil
	}
	return strings.TrimSpace(spaceID)
}

func vibeShareSpaceFilter(column, spaceID string) (string, []interface{}) {
	if isVibeShareWildcardSpaceID(spaceID) {
		return column + " IS NULL", nil
	}
	return column + " = ?", []interface{}{spaceID}
}

func vibeShareWhereSpace(db *gorm.DB, column, spaceID string) *gorm.DB {
	filter, args := vibeShareSpaceFilter(column, spaceID)
	return db.Where(filter, args...)
}

func (l *VibeShareLogic) spaceAllowedOrWildcard(spaceID string) bool {
	if isVibeShareWildcardSpaceID(spaceID) {
		return l.userID() != ""
	}
	return l.spaceAllowed(spaceID)
}

func (l *VibeShareLogic) spaceManager(space string) bool {
	if strings.TrimSpace(space) == "" || l.userID() == "" {
		return false
	}
	return IsSystemAdminFromCtx(l.ctx) || IsManagedSpaceFromCtx(l.ctx, space)
}
func validateID(id string) error {
	if _, e := uuid.Parse(strings.TrimSpace(id)); e != nil {
		return errors.New("invalid id")
	}
	return nil
}

func (l *VibeShareLogic) ListTopics(q types.VibeShareTopicQuery) (*types.VibeShareTopicListResponse, error) {
	db, e := l.db()
	if e != nil {
		return nil, e
	}
	q.SpaceID = vibeShareQuerySpaceID(q.SpaceID)
	if isVibeShareWildcardSpaceID(q.SpaceID) && l.userID() == "" {
		return nil, ErrVibeShareForbidden
	}
	var rows []vibeShareTopicRow
	x := db.Table("vibe_share_topics t").Select("t.*, m.material_url, m.description AS material_description").Joins("LEFT JOIN vibe_share_materials m ON m.topic_id=t.id").Joins("LEFT JOIN vibe_share_session_items i ON i.topic_id=t.id").Where("t.status = 'submitted'")
	if !isVibeShareWildcardSpaceID(q.SpaceID) {
		x = x.Where("t.space_id = ?", q.SpaceID)
	}
	keyword := strings.TrimSpace(q.Keyword)
	if keyword == "" {
		x = x.Where("t.is_visible = TRUE")
	} else {
		pattern := "%" + strings.ToLower(keyword) + "%"
		x = x.Where("lower(t.title) LIKE ? OR EXISTS (SELECT 1 FROM vibe_share_topic_users tu WHERE tu.topic_id = t.id AND lower(tu.display_name) LIKE ?) OR lower(t.legacy_payload->>'speaker') LIKE ?", pattern, pattern, pattern)
	}
	if q.FunctionKey != "" {
		x = x.Where("t.function_key = ?", q.FunctionKey)
	}
	if q.ShareCategory != "" {
		x = x.Where("t.share_category = ?", q.ShareCategory)
	}
	if e = x.Order("t.share_date DESC NULLS LAST,i.sort_order ASC NULLS LAST,t.created_at DESC,t.id").Find(&rows).Error; e != nil {
		return nil, e
	}
	return l.mapTopics(db, rows)
}
func (l *VibeShareLogic) Statistics(q types.VibeShareStatisticsQuery) (*types.VibeShareStatisticsResponse, error) {
	db, err := l.db()
	if err != nil {
		return nil, err
	}
	q.SpaceID = vibeShareQuerySpaceID(q.SpaceID)
	if !l.spaceAllowedOrWildcard(q.SpaceID) {
		return nil, ErrVibeShareForbidden
	}
	var rows []vibeShareTopicRow
	x := db.Table("vibe_share_topics t").
		Select("t.id, t.title, t.function_key, t.share_date, t.status, t.is_codrive_integrated, t.is_delivered").
		Where("t.status = 'submitted' AND t.is_visible = TRUE")
	if !isVibeShareWildcardSpaceID(q.SpaceID) {
		x = x.Where("t.space_id = ?", q.SpaceID)
	}
	if strings.TrimSpace(q.FunctionKey) != "" {
		x = x.Where("t.function_key = ?", strings.TrimSpace(q.FunctionKey))
	}
	if err = x.Order("t.function_key, t.title, t.id").Find(&rows).Error; err != nil {
		return nil, err
	}
	speakerIDsByTopic := make(map[string][]string, len(rows))
	topicIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		topicIDs = append(topicIDs, r.ID)
		speakerIDsByTopic[r.ID] = make([]string, 0)
	}
	if len(topicIDs) > 0 {
		var speakers []vibeShareSpeaker
		if err = db.Table("vibe_share_topic_users").
			Select("topic_id, user_id, sort_order").
			Where("topic_id IN ?", topicIDs).
			Order("topic_id, sort_order").
			Find(&speakers).Error; err != nil {
			return nil, err
		}
		for _, s := range speakers {
			speakerIDsByTopic[s.TopicID] = append(speakerIDsByTopic[s.TopicID], s.UserID)
		}
	}
	resp := &types.VibeShareStatisticsResponse{Funnel: []string{"submitted", "delivered", "codrive"}, Details: make([]types.VibeShareStatisticsDetail, 0, len(rows))}
	groups := map[string]*types.VibeShareStatisticsFunction{}
	for _, r := range rows {
		resp.Metrics.Submitted++
		if r.IsDelivered {
			resp.Metrics.Delivered++
		}
		if r.IsCodriveIntegrated {
			resp.Metrics.Codrive++
		}
		g := groups[r.FunctionKey]
		if g == nil {
			g = &types.VibeShareStatisticsFunction{FunctionKey: r.FunctionKey}
			groups[r.FunctionKey] = g
		}
		g.Metrics.Submitted++
		if r.IsDelivered {
			g.Metrics.Delivered++
		}
		if r.IsCodriveIntegrated {
			g.Metrics.Codrive++
		}
		ids := speakerIDsByTopic[r.ID]
		resp.Details = append(resp.Details, types.VibeShareStatisticsDetail{Topic: r.Title, Speakers: ids, ShareDate: dateString(r.ShareDate), Status: types.VibeShareTopicStatus(r.Status)})
	}
	setRates := func(m *types.VibeShareStatisticsMetrics, rates *types.VibeShareStatisticsRates) {
		rates.Delivered = vibeShareRate(m.Delivered, m.Submitted)
		rates.Codrive = vibeShareRate(m.Codrive, m.Submitted)
		rates.Conversion = vibeShareRate(m.Codrive, m.Delivered)
	}
	setRates(&resp.Metrics, &resp.Rates)
	for _, g := range groups {
		setRates(&g.Metrics, &g.Rates)
		resp.Functions = append(resp.Functions, *g)
	}
	sort.SliceStable(resp.Functions, func(i, j int) bool {
		if resp.Functions[i].Metrics.Submitted != resp.Functions[j].Metrics.Submitted {
			return resp.Functions[i].Metrics.Submitted > resp.Functions[j].Metrics.Submitted
		}
		return resp.Functions[i].FunctionKey < resp.Functions[j].FunctionKey
	})
	return resp, nil
}
func vibeShareRate(numerator, denominator int64) float64 {
	if denominator == 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}
func (l *VibeShareLogic) ListDrafts(spaceID string) (*types.VibeShareTopicListResponse, error) {
	uid := l.userID()
	if uid == "" {

		return nil, errors.New("authentication is required")
	}
	db, e := l.db()
	if e != nil {
		return nil, e
	}
	spaceID = strings.TrimSpace(spaceID)
	x := db.Table("vibe_share_topics t").Select("t.*,m.material_url,m.description AS material_description").Joins("LEFT JOIN vibe_share_materials m ON m.topic_id=t.id").Where("t.created_by=? AND t.status='draft'", uid)
	if spaceID != "" && !isVibeShareWildcardSpaceID(spaceID) {
		if !l.spaceAllowed(spaceID) {
			return nil, ErrVibeShareForbidden
		}
		x = x.Where("t.space_id=?", spaceID)
	}
	var rows []vibeShareTopicRow
	if e = x.Find(&rows).Error; e != nil {
		return nil, e
	}
	return l.mapTopics(db, rows)
}
func (l *VibeShareLogic) GetTopic(id string) (*types.VibeShareTopic, error) {
	if e := validateID(id); e != nil {
		return nil, e
	}
	db, e := l.db()
	if e != nil {
		return nil, e
	}
	var r vibeShareTopicRow
	if e = db.Table("vibe_share_topics t").Select("t.*,m.material_url,m.description AS material_description").Joins("LEFT JOIN vibe_share_materials m ON m.topic_id=t.id").Where("t.id=?", id).First(&r).Error; e != nil {
		return nil, e
	}
	space := vibeShareSpaceIDFromNull(r.SpaceID)
	if r.Status == "draft" && r.CreatedBy != l.userID() && !l.spaceAllowedOrWildcard(space) {
		return nil, ErrVibeShareForbidden
	}
	if r.Status == "submitted" && !r.IsVisible && !l.spaceAllowedOrWildcard(space) {
		return nil, ErrVibeShareForbidden
	}
	xs, err := l.mapTopics(db, []vibeShareTopicRow{r})
	if err != nil {
		return nil, err
	}
	return &xs.Items[0], nil
}

func (l *VibeShareLogic) SaveTopic(id string, req *types.VibeShareTopicWriteRequest) (*types.VibeShareTopic, error) {
	if req == nil {
		return nil, errors.New("request is required")
	}
	db, e := l.db()
	if e != nil {
		return nil, e
	}
	uid := l.userID()
	if uid == "" {
		return nil, errors.New("authentication is required")
	}
	id = strings.TrimSpace(id)
	space := strings.TrimSpace(req.SpaceID)
	if id == "" && space == "" {
		return nil, errors.New("spaceId is required")
	}
	if id == "" && !l.spaceAllowedOrWildcard(space) {
		return nil, ErrVibeShareForbidden
	}
	tx := db.Begin()
	if tx.Error != nil {
		return nil, tx.Error
	}
	defer func() {
		if recover() != nil {
			tx.Rollback()
		}
	}()
	var old vibeShareTopicRow
	if id != "" {
		if e = tx.Table("vibe_share_topics").Where("id=?", id).First(&old).Error; e != nil {
			tx.Rollback()
			return nil, e
		}
		oldSpace := vibeShareSpaceIDFromNull(old.SpaceID)
		space = oldSpace
		if !isVibeShareWildcardSpaceID(oldSpace) && old.CreatedBy != uid && !l.spaceManager(oldSpace) {
			tx.Rollback()
			return nil, ErrVibeShareForbidden
		}
		if old.Status == "submitted" && !isVibeShareWildcardSpaceID(oldSpace) && !l.spaceManager(oldSpace) {
			tx.Rollback()
			return nil, ErrVibeShareForbidden
		}
		if req.Version == nil || *req.Version != old.Version {
			tx.Rollback()
			return nil, ErrVibeShareConflict
		}
	}
	t := types.NewVibeShareDraft()
	t.Title = strings.TrimSpace(req.Title)
	t.Function = types.VibeShareFunction(req.FunctionKey)
	t.Category = types.VibeShareCategory(req.ShareCategory)
	t.DurationMinutes = req.DurationMinutes
	if t.DurationMinutes == 0 {
		t.DurationMinutes = 20
	}
	t.SpeakerIDs = req.SpeakerIDs
	t.MaterialURL = strings.TrimSpace(req.MaterialURL)
	t.MaterialDescription = strings.TrimSpace(req.MaterialDescription)
	t.ShareDate = req.ShareDate
	t.IntegratesCodrive = req.IsCodriveIntegrated
	t.Implemented = req.IsDelivered
	t.NeedsFollowUp = req.NeedsFollowUp
	if req.IsVisible != nil {
		t.Displayed = *req.IsVisible
	}
	t.Status = types.VibeShareTopicStatusDraft
	if req.Submit {
		t.Status = types.VibeShareTopicStatusSubmitted
	}
	if t.ShareDate == "" {
		t.ShareDate = nextFriday()
	}
	if e = t.Validate(req.Submit); e != nil {
		tx.Rollback()
		return nil, e
	}
	if t.MaterialURL != "" {
		if u, e := url.ParseRequestURI(t.MaterialURL); e != nil || u.Scheme == "" {
			tx.Rollback()
			return nil, errors.New("materialUrl is invalid")
		}
	}
	vals := map[string]interface{}{"space_id": vibeShareSpaceIDValue(space), "title": t.Title, "function_key": nilIfBlank(req.FunctionKey), "share_category": nilIfBlank(req.ShareCategory), "duration_minutes": t.DurationMinutes, "share_date": t.ShareDate, "status": string(t.Status), "is_codrive_integrated": t.IntegratesCodrive, "is_delivered": t.Implemented, "needs_follow_up": t.NeedsFollowUp, "is_visible": t.Displayed, "updated_by": uid, "updated_at": time.Now()}
	if t.Status == types.VibeShareTopicStatusSubmitted && (id == "" || old.Status != string(types.VibeShareTopicStatusSubmitted)) {
		vals["submitted_at"] = time.Now()
	}
	if id == "" {
		id = uuid.NewString()
		vals["id"] = id
		vals["created_by"] = uid
		vals["version"] = int64(1)
		if e = tx.Table("vibe_share_topics").Create(vals).Error; e != nil {
			tx.Rollback()
			return nil, e
		}
	} else {
		vals["version"] = gorm.Expr("version+1")
		if e = tx.Table("vibe_share_topics").Where("id=? AND version=?", id, old.Version).Updates(vals).Error; e != nil {
			tx.Rollback()
			return nil, e
		}
	}
	if e = tx.Table("vibe_share_topic_users").Where("topic_id=?", id).Delete(nil).Error; e != nil {
		tx.Rollback()
		return nil, e
	}
	for i, speakerID := range t.SpeakerIDs {
		displayName := l.speakerName(tx, speakerID)
		if e = tx.Table("vibe_share_topic_users").Create(map[string]interface{}{"topic_id": id, "user_id": speakerID, "display_name": displayName, "sort_order": i + 1}).Error; e != nil {
			tx.Rollback()
			return nil, e
		}
	}
	if e = tx.Table("vibe_share_materials").Where("topic_id=?", id).Delete(nil).Error; e != nil {
		tx.Rollback()
		return nil, e
	}
	if t.MaterialURL != "" || t.MaterialDescription != "" {
		if e = tx.Table("vibe_share_materials").Create(map[string]interface{}{"topic_id": id, "material_url": nilIfBlank(t.MaterialURL), "description": nilIfBlank(t.MaterialDescription), "provider": "unknown", "title_status": "pending"}).Error; e != nil {
			tx.Rollback()
			return nil, e
		}
	}
	if t.Status == types.VibeShareTopicStatusSubmitted {
		if e = l.ensureSessionItem(tx, id, t.ShareDate); e != nil {
			tx.Rollback()
			return nil, e
		}
	}
	if len(req.AttachmentIDs) > 0 {
		if !req.Submit {
			tx.Rollback()
			return nil, errors.New("attachments require submission")
		}
		if e = l.bindAttachmentDrafts(tx, id, space, req.DraftKey, req.AttachmentIDs); e != nil {
			tx.Rollback()
			return nil, e
		}
	}

	if e = tx.Commit().Error; e != nil {
		return nil, e
	}
	return l.GetTopic(id)
}

func (l *VibeShareLogic) speakerName(tx *gorm.DB, userID string) string {
	var user struct {
		Username string `gorm:"column:username"`
	}
	if err := tx.Table("users").Select("username").Where("id=?", userID).First(&user).Error; err == nil {
		return strings.TrimSpace(user.Username)
	}
	return strings.TrimSpace(userID)
}

func (l *VibeShareLogic) ensureSessionItem(tx *gorm.DB, topicID, shareDate string) error {
	var session struct{ ID string }
	err := tx.Table("vibe_share_sessions").Where("space_id IS NULL AND share_date=? AND archive_status='active'", shareDate).Select("id").First(&session).Error
	sessionID := session.ID
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var sessionNo int
		err = tx.Table("vibe_share_sessions").Where("space_id IS NULL").Select("COALESCE(MAX(session_no),0)+1").Scan(&sessionNo).Error
		if err != nil {
			return err
		}
		sessionID = uuid.NewString()
		if err = tx.Table("vibe_share_sessions").Create(map[string]interface{}{"id": sessionID, "space_id": nil, "session_no": sessionNo, "share_date": shareDate}).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	var item struct {
		SessionID string `gorm:"column:session_id"`
	}
	err = tx.Table("vibe_share_session_items").Select("session_id").Where("topic_id=?", topicID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		item.SessionID = ""
	} else if err != nil {
		return err
	}
	if item.SessionID == sessionID {
		return nil
	}

	var maxOrder int
	if err = tx.Table("vibe_share_session_items").Where("session_id=?", sessionID).Select("COALESCE(MAX(sort_order),0)").Scan(&maxOrder).Error; err != nil {
		return err
	}
	if item.SessionID != "" {
		return tx.Table("vibe_share_session_items").Where("topic_id=?", topicID).Updates(map[string]interface{}{"session_id": sessionID, "sort_order": maxOrder + 1}).Error
	}
	return tx.Table("vibe_share_session_items").Create(map[string]interface{}{"session_id": sessionID, "topic_id": topicID, "sort_order": maxOrder + 1}).Error
}
func (l *VibeShareLogic) SubmitTopic(id string, version int64) (*types.VibeShareTopic, error) {
	if version <= 0 {
		return nil, ErrVibeShareConflict
	}
	db, e := l.db()
	if e != nil {
		return nil, e
	}
	var r vibeShareTopicRow
	if e = db.Table("vibe_share_topics").Where("id=?", id).First(&r).Error; e != nil {
		return nil, e
	}
	if r.Version != version {
		return nil, ErrVibeShareConflict
	}
	var speakers []vibeShareSpeaker
	db.Table("vibe_share_topic_users").Where("topic_id=?", id).Order("sort_order").Find(&speakers)
	speakerIDs := make([]string, 0, len(speakers))
	for _, speaker := range speakers {
		speakerIDs = append(speakerIDs, speaker.UserID)
	}
	var attachments []vibeShareAttachment
	db.Table("vibe_share_attachments").Where("topic_id=? AND upload_status='ready' AND deleted_at IS NULL", id).Find(&attachments)
	if len(speakerIDs) == 0 || (strings.TrimSpace(r.MaterialURL) == "" && len(attachments) == 0) {
		return nil, errors.New("speakers and material are required")
	}
	req := &types.VibeShareTopicWriteRequest{SpaceID: vibeShareSpaceIDFromNull(r.SpaceID), Title: r.Title, FunctionKey: r.FunctionKey, ShareCategory: r.ShareCategory, DurationMinutes: r.DurationMinutes, ShareDate: dateString(r.ShareDate), SpeakerIDs: speakerIDs, MaterialURL: r.MaterialURL, MaterialDescription: r.MaterialDescription, Submit: true, Version: &version}
	return l.SaveTopic(id, req)
}

func (l *VibeShareLogic) PatchTopic(id string, patch *types.VibeShareTopicPatchRequest) (*types.VibeShareTopic, error) {
	if patch == nil {
		return nil, errors.New("request is required")
	}
	current, err := l.GetTopic(id)
	if err != nil {
		return nil, err
	}
	req := types.VibeShareTopicWriteRequest{SpaceID: current.SpaceID, Title: current.Title, FunctionKey: string(current.Function), ShareCategory: string(current.Category), DurationMinutes: current.DurationMinutes, ShareDate: current.ShareDate, SpeakerIDs: current.SpeakerIDs, MaterialURL: current.MaterialURL, MaterialDescription: current.MaterialDescription, IsCodriveIntegrated: current.IntegratesCodrive, IsDelivered: current.Implemented, NeedsFollowUp: current.NeedsFollowUp, IsVisible: &current.Displayed, Version: patch.Version}
	if patch.SpaceID != nil {
		req.SpaceID = *patch.SpaceID
	}
	if patch.Title != nil {
		req.Title = *patch.Title
	}
	if patch.FunctionKey != nil {
		req.FunctionKey = *patch.FunctionKey
	}
	if patch.ShareCategory != nil {
		req.ShareCategory = *patch.ShareCategory
	}
	if patch.DurationMinutes != nil {
		req.DurationMinutes = *patch.DurationMinutes
	}
	if patch.ShareDate != nil {
		req.ShareDate = *patch.ShareDate
	}
	if patch.SpeakerIDs != nil {
		req.SpeakerIDs = *patch.SpeakerIDs
	}
	if patch.MaterialURL != nil {
		req.MaterialURL = *patch.MaterialURL
	}
	if patch.MaterialDescription != nil {
		req.MaterialDescription = *patch.MaterialDescription
	}
	if patch.IsCodriveIntegrated != nil {
		req.IsCodriveIntegrated = *patch.IsCodriveIntegrated
	}
	if patch.IsDelivered != nil {
		req.IsDelivered = *patch.IsDelivered
	}
	if patch.NeedsFollowUp != nil {
		req.NeedsFollowUp = *patch.NeedsFollowUp
	}
	if patch.IsVisible != nil {
		req.IsVisible = patch.IsVisible
	}
	if patch.Submit != nil {
		req.Submit = *patch.Submit
	}
	return l.SaveTopic(id, &req)
}
func nextFriday() string {
	now := time.Now()
	d := (int(time.Friday) - int(now.Weekday()) + 7) % 7
	if d == 0 {
		d = 7
	}
	return now.AddDate(0, 0, d).Format("2006-01-02")
}
func dateString(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02")
}
func nilIfBlank(v string) interface{} {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return strings.TrimSpace(v)
}

func legacySpeakerDisplayNames(item types.VibeShareLegacyTopic) []string {
	sources := item.SpeakerIDs
	if len(sources) == 0 && strings.TrimSpace(item.Speaker) != "" {
		sources = []string{item.Speaker}
	}
	names := make([]string, len(sources))
	parts := strings.FieldsFunc(item.Speaker, func(r rune) bool { return r == '、' || r == ',' || r == '，' })
	if len(parts) > 0 && len(parts) != len(sources) {
		return []string{strings.TrimSpace(item.Speaker)}
	}
	if len(parts) == len(sources) {
		for i, part := range parts {
			names[i] = strings.TrimSpace(part)
		}
	}
	for i, source := range sources {
		if names[i] == "" {
			names[i] = strings.TrimSpace(source)
		}
	}
	return names
}

func (l *VibeShareLogic) mapTopics(db *gorm.DB, rows []vibeShareTopicRow) (*types.VibeShareTopicListResponse, error) {
	topicIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		topicIDs = append(topicIDs, r.ID)
	}

	speakersByTopic := make(map[string][]vibeShareSpeaker, len(topicIDs))
	attachmentsByTopic := make(map[string][]vibeShareAttachment, len(topicIDs))
	if len(topicIDs) > 0 {
		var speakers []vibeShareSpeaker
		if err := db.Table("vibe_share_topic_users").
			Select("vibe_share_topic_users.topic_id, vibe_share_topic_users.user_id, vibe_share_topic_users.display_name, vibe_share_topic_users.sort_order, COALESCE(u.avatar_url, '') AS avatar_url").
			Joins("LEFT JOIN users u ON u.id = vibe_share_topic_users.user_id").
			Where("vibe_share_topic_users.topic_id IN ?", topicIDs).
			Order("topic_id, sort_order").
			Find(&speakers).Error; err != nil {
			return nil, err
		}
		for _, speaker := range speakers {
			speakersByTopic[speaker.TopicID] = append(speakersByTopic[speaker.TopicID], speaker)
		}

		var attachments []vibeShareAttachment
		if err := db.Table("vibe_share_attachments").
			Select("topic_id,id,file_name,content_type,size_bytes,upload_status").
			Where("topic_id IN ? AND upload_status='ready' AND deleted_at IS NULL", topicIDs).
			Find(&attachments).Error; err != nil {
			return nil, err
		}
		for _, attachment := range attachments {
			attachmentsByTopic[attachment.TopicID] = append(attachmentsByTopic[attachment.TopicID], attachment)
		}
	}

	out := make([]types.VibeShareTopic, 0, len(rows))
	for _, r := range rows {
		t := types.VibeShareTopic{ID: r.ID, SpaceID: vibeShareSpaceIDFromNull(r.SpaceID), Title: r.Title, Function: types.VibeShareFunction(r.FunctionKey), Category: types.VibeShareCategory(r.ShareCategory), DurationMinutes: r.DurationMinutes, ShareDate: dateString(r.ShareDate), MaterialURL: r.MaterialURL, MaterialDescription: r.MaterialDescription, IntegratesCodrive: r.IsCodriveIntegrated, Implemented: r.IsDelivered, NeedsFollowUp: r.NeedsFollowUp, Displayed: r.IsVisible, Status: types.VibeShareTopicStatus(r.Status), Version: r.Version}
		linked := speakersByTopic[r.ID]
		for _, s := range linked {
			t.SpeakerIDs = append(t.SpeakerIDs, s.UserID)
		}
		var legacy types.VibeShareLegacyTopic
		if len(r.LegacyPayload) > 0 && json.Unmarshal(r.LegacyPayload, &legacy) == nil {
			names := legacySpeakerDisplayNames(legacy)
			if len(legacy.SpeakerIDs) > 0 && len(names) != len(legacy.SpeakerIDs) {
				if len(names) > 0 && names[0] != "" {
					t.Speakers = append(t.Speakers, types.VibeShareSpeakerInfo{Name: names[0], SortOrder: 1})
				}
				for _, s := range linked {
					t.Speakers = append(t.Speakers, types.VibeShareSpeakerInfo{ID: s.UserID, Name: s.DisplayName, AvatarURL: s.AvatarURL, SortOrder: s.SortOrder})
				}
			} else {
				byOrder := make(map[int]vibeShareSpeaker, len(linked))
				for _, s := range linked {
					byOrder[s.SortOrder] = s
				}
				for i, name := range names {
					order := i + 1
					if s, ok := byOrder[order]; ok {
						t.Speakers = append(t.Speakers, types.VibeShareSpeakerInfo{ID: s.UserID, Name: s.DisplayName, AvatarURL: s.AvatarURL, SortOrder: order})
						delete(byOrder, order)
					} else if name != "" {
						t.Speakers = append(t.Speakers, types.VibeShareSpeakerInfo{Name: name, SortOrder: order})
					}
				}
				for _, s := range linked {
					if _, ok := byOrder[s.SortOrder]; ok {
						t.Speakers = append(t.Speakers, types.VibeShareSpeakerInfo{ID: s.UserID, Name: s.DisplayName, AvatarURL: s.AvatarURL, SortOrder: s.SortOrder})
					}
				}
			}
		} else {
			for _, s := range linked {
				t.Speakers = append(t.Speakers, types.VibeShareSpeakerInfo{ID: s.UserID, Name: s.DisplayName, AvatarURL: s.AvatarURL, SortOrder: s.SortOrder})
			}
		}
		for _, a := range attachmentsByTopic[r.ID] {
			t.AttachmentIDs = append(t.AttachmentIDs, a.ID)
			t.Attachments = append(t.Attachments, types.VibeShareAttachmentResponse{ID: a.ID, FileName: a.FileName, ContentType: a.ContentType, SizeBytes: a.SizeBytes, UploadStatus: a.UploadStatus})
		}
		out = append(out, t)
	}
	return &types.VibeShareTopicListResponse{Items: out, Total: int64(len(out))}, nil
}
func (l *VibeShareLogic) ListSessions(spaceID string) ([]types.VibeShareSession, error) {
	spaceID = vibeShareQuerySpaceID(spaceID)
	if !l.spaceAllowedOrWildcard(spaceID) {
		return nil, ErrVibeShareForbidden
	}
	db, err := l.db()
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID               string         `gorm:"column:id"`
		SpaceID          sql.NullString `gorm:"column:space_id"`
		ShareDate        string         `gorm:"column:share_date"`
		Status           string         `gorm:"column:status"`
		ArchiveStatus    string         `gorm:"column:archive_status"`
		MeetingVideoName string         `gorm:"column:meeting_video_name"`
		MeetingVideoURL  string         `gorm:"column:meeting_video_url"`
		SessionNo        int            `gorm:"column:session_no"`
		TopicCount       int            `gorm:"column:topic_count"`
		SpeakerCount     int            `gorm:"column:speaker_count"`
		TotalMinutes     int            `gorm:"column:total_minutes"`
	}
	sessionSummaryQuery := `
WITH session_topics AS (
	SELECT DISTINCT si.session_id, t.id AS topic_id, t.duration_minutes
	FROM vibe_share_session_items si
	JOIN vibe_share_topics t ON t.id = si.topic_id
	WHERE t.status = 'submitted' AND t.is_visible = TRUE
), topic_metrics AS (
	SELECT session_id, COUNT(*)::int AS topic_count, COALESCE(SUM(duration_minutes), 0)::int AS total_minutes
	FROM session_topics
	GROUP BY session_id
), speaker_metrics AS (
	SELECT st.session_id, COUNT(DISTINCT tu.user_id)::int AS speaker_count
	FROM session_topics st
	JOIN vibe_share_topic_users tu ON tu.topic_id = st.topic_id
	GROUP BY st.session_id
)
SELECT s.id,
       s.space_id,
       s.session_no,
       s.share_date,
       CASE
           WHEN s.share_date < (CURRENT_TIMESTAMP AT TIME ZONE 'Asia/Shanghai')::date THEN 'shared'
           ELSE 'unshared'
       END AS status,
       s.archive_status,
       COALESCE((SELECT doc_name FROM vibe_share_session_docs d WHERE d.session_id = s.id AND d.doc_type = 'meeting_video'), '本期会议视频') AS meeting_video_name,
       COALESCE((SELECT doc_url FROM vibe_share_session_docs d WHERE d.session_id = s.id AND d.doc_type = 'meeting_video'), '') AS meeting_video_url,
       COALESCE(tm.topic_count, 0) AS topic_count,
       COALESCE(sm.speaker_count, 0) AS speaker_count,
       COALESCE(tm.total_minutes, 0) AS total_minutes
FROM vibe_share_sessions s
LEFT JOIN topic_metrics tm ON tm.session_id = s.id
LEFT JOIN speaker_metrics sm ON sm.session_id = s.id
 ORDER BY s.share_date DESC, s.session_no DESC
`
	if err = db.Raw(sessionSummaryQuery).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]types.VibeShareSession, 0, len(rows))
	visibleSessions := 0
	for _, row := range rows {
		if row.TopicCount > 0 {
			visibleSessions++
		}
	}
	today := time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02")
	for _, r := range rows {
		if r.TopicCount == 0 {
			continue
		}
		shareDate := strings.TrimSpace(r.ShareDate)
		if len(shareDate) > 10 {
			shareDate = shareDate[:10]
		}
		status := "unshared"
		if shareDate < today {
			status = "shared"
		}
		out = append(out, types.VibeShareSession{ID: r.ID, SpaceID: vibeShareWildcardSpaceID, SessionNo: visibleSessions - len(out), ShareDate: r.ShareDate, Status: status, ArchiveStatus: r.ArchiveStatus, MeetingVideoName: r.MeetingVideoName, MeetingVideoURL: r.MeetingVideoURL, TopicCount: r.TopicCount, SpeakerCount: r.SpeakerCount, TotalMinutes: r.TotalMinutes})
	}
	return out, nil
}

func visibleSessionNumber(db *gorm.DB, shareDate string, storedNo int) (int, error) {
	var number int
	err := db.Raw(`
SELECT COUNT(*)
FROM vibe_share_sessions s
WHERE (s.share_date < ? OR (s.share_date = ? AND s.session_no <= ?))
  AND EXISTS (
      SELECT 1
      FROM vibe_share_session_items si
      JOIN vibe_share_topics t ON t.id = si.topic_id
      WHERE si.session_id = s.id AND t.status = 'submitted' AND t.is_visible = TRUE
  )`, shareDate, shareDate, storedNo).Scan(&number).Error
	return number, err
}

var vibeShareTemplates = map[string]string{
	"pre_notice": "本期分享会（{share_date}）议程：{agenda}",
	"post_todo":  "本期分享会待办（{share_date}）：{agenda}",
}
var vibeShareTemplateFields = map[string]bool{"share_date": true, "agenda": true}

func (l *VibeShareLogic) GetCopywriting(sessionID string, req *types.VibeShareCopywritingRequest) (*types.VibeShareCopywriting, error) {
	if req == nil || (req.CopyType != "pre_notice" && req.CopyType != "post_todo") {
		return nil, errors.New("copyType is invalid")
	}
	db, err := l.db()
	if err != nil {
		return nil, err
	}
	var s struct {
		ID        string
		SpaceID   sql.NullString
		ShareDate string
	}
	if err = db.Table("vibe_share_sessions").Where("id=?", sessionID).First(&s).Error; err != nil {
		return nil, err
	}
	vars := req.Variables
	if vars == nil {
		vars = map[string]string{}
	}
	for k := range vars {
		if !vibeShareTemplateFields[k] {
			return nil, errors.New("unknown template variable")
		}
	}
	var agenda []string
	var topics []vibeShareTopicRow
	db.Table("vibe_share_topics t").Joins("JOIN vibe_share_session_items i ON i.topic_id=t.id").Where("i.session_id=?", sessionID).Order("i.sort_order").Find(&topics)
	for i, t := range topics {
		agenda = append(agenda, fmt.Sprintf("%d. %s", i+1, t.Title))
	}
	if vars["share_date"] == "" {
		vars["share_date"] = s.ShareDate
	}
	if vars["agenda"] == "" {
		vars["agenda"] = strings.Join(agenda, "；")
	}
	text := vibeShareTemplates[req.CopyType]
	for k, v := range vars {
		text = strings.ReplaceAll(text, "{"+k+"}", strings.TrimSpace(v))
	}
	var row struct {
		ID, GeneratedText string
		EditedText        *string
	}
	db.Table("vibe_share_copywriting").Where("session_id=? AND copy_type=?", sessionID, req.CopyType).First(&row)
	if req.EditedText != nil {
		db.Table("vibe_share_copywriting").Where("session_id=? AND copy_type=?", sessionID, req.CopyType).Updates(map[string]interface{}{"generated_text": text, "edited_text": *req.EditedText, "updated_by": l.userID()})
	} else if row.ID == "" {
		db.Table("vibe_share_copywriting").Create(map[string]interface{}{"session_id": sessionID, "copy_type": req.CopyType, "generated_text": text, "updated_by": l.userID()})
	}
	result := &types.VibeShareCopywriting{ID: row.ID, SessionID: sessionID, CopyType: req.CopyType, GeneratedText: text, EditedText: req.EditedText, Text: text}
	if req.EditedText != nil {
		result.Text = *req.EditedText
	}
	return result, nil
}
func (l *VibeShareLogic) ResolveMaterial(topicID, rawURL string) (*types.VibeShareMaterialResolveResponse, error) {
	if err := validateID(topicID); err != nil {
		return nil, err
	}
	u := strings.TrimSpace(rawURL)
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" || p.Host == "" {
		return nil, errors.New("invalid material URL")
	}
	if _, err = l.topicSpace(topicID); err != nil {
		return nil, err
	}
	provider, status, title := "unknown", "unsupported", ""
	host := strings.ToLower(p.Hostname())
	if strings.HasSuffix(host, "larksuite.com") || strings.HasSuffix(host, "feishu.cn") || strings.HasSuffix(host, "feishu.com") {
		provider, status = "lark", "unavailable"
		documentID := larkDocumentID(p)
		if documentID != "" && l.svc != nil && l.svc.LarkOpenAPIClient != nil && l.svc.LarkOpenAPIClient.Ready() {
			resolvedTitle, readErr := l.svc.LarkOpenAPIClient.GetDocumentTitle(l.ctx, documentID)
			if readErr == nil {
				title = resolvedTitle
				if title != "" {
					status = "resolved"
				}
			}
		}
	}
	db, err := l.db()
	if err != nil {
		return nil, err
	}
	row := map[string]interface{}{"topic_id": topicID, "material_url": u, "parsed_title": nilIfBlank(title), "provider": provider, "title_status": status, "updated_at": time.Now()}
	var existing struct{ ID string }
	q := db.Table("vibe_share_materials").Select("id").Where("topic_id=?", topicID).First(&existing)
	if errors.Is(q.Error, gorm.ErrRecordNotFound) {
		err = db.Table("vibe_share_materials").Create(row).Error
	} else if q.Error != nil {
		err = q.Error
	} else {
		err = db.Table("vibe_share_materials").Where("id=?", existing.ID).Updates(row).Error
	}
	if err != nil {
		return nil, err
	}
	return &types.VibeShareMaterialResolveResponse{TopicID: topicID, URL: u, Title: title, TitleStatus: status, Provider: provider}, nil
}

func larkDocumentID(u *url.URL) string {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i, part := range parts {
		if part == "docx" || part == "docs" || part == "document" || part == "wiki" {
			if i+1 < len(parts) {
				return strings.TrimSpace(parts[i+1])
			}
		}
	}
	return ""
}
func (l *VibeShareLogic) GetAttachment(id string) (*types.VibeShareAttachmentResponse, error) {
	db, err := l.db()
	if err != nil {
		return nil, err
	}
	var row struct {
		ID, TopicID, FileName, ContentType, UploadStatus, ObjectKey, StorageObjectID string
		SpaceID                                                                      sql.NullString
		SizeBytes                                                                    int64
	}
	if err = db.Table("vibe_share_attachments a").Select("a.id,a.topic_id,a.file_name,a.content_type,a.upload_status,a.object_key,a.storage_object_id,a.size_bytes,t.space_id").Joins("JOIN vibe_share_topics t ON t.id=a.topic_id").Where("a.id=? AND a.deleted_at IS NULL", id).First(&row).Error; err != nil {
		return nil, err
	}
	if !l.spaceAllowedOrWildcard(vibeShareSpaceIDFromNull(row.SpaceID)) {
		return nil, ErrVibeShareForbidden
	}
	return &types.VibeShareAttachmentResponse{ID: row.ID, FileName: row.FileName, ContentType: row.ContentType, SizeBytes: row.SizeBytes, UploadStatus: row.UploadStatus}, nil
}
func (l *VibeShareLogic) DownloadAttachment(id string) (string, error) {
	db, err := l.db()
	if err != nil {
		return "", err
	}
	var row struct {
		ObjectKey, FileName, ContentType, UploadStatus, StorageObjectID string
		SpaceID                                                         sql.NullString
	}
	if err = db.Table("vibe_share_attachments a").Select("a.object_key,a.file_name,a.content_type,a.upload_status,a.storage_object_id,t.space_id").Joins("JOIN vibe_share_topics t ON t.id=a.topic_id").Where("a.id=? AND a.deleted_at IS NULL", id).First(&row).Error; err != nil {
		return "", err
	}
	if row.UploadStatus != "ready" || row.StorageObjectID == "" || row.ObjectKey == "" || !l.spaceAllowedOrWildcard(vibeShareSpaceIDFromNull(row.SpaceID)) {
		return "", ErrVibeShareForbidden
	}
	return l.svc.StorageClient.SignDownloadURL(l.ctx, row.ObjectKey, l.svc.Config.ObjectStorage.SignURLTTLSeconds, tool.BuildAttachmentContentDisposition(row.FileName, "attachment"), row.ContentType)
}
func (l *VibeShareLogic) topicSpace(id string) (string, error) {
	db, e := l.db()
	if e != nil {
		return "", e
	}
	var row struct{ SpaceID sql.NullString }
	if e = db.Table("vibe_share_topics").Select("space_id").Where("id=?", id).First(&row).Error; e != nil {
		return "", e
	}
	spaceID := vibeShareSpaceIDFromNull(row.SpaceID)
	if !l.spaceAllowedOrWildcard(spaceID) {
		return "", ErrVibeShareForbidden
	}
	return spaceID, nil
}
func (l *VibeShareLogic) UploadAttachmentPreUpload(spaceID, draftKey, name, contentType string, body []byte) (*types.VibeShareAttachmentResponse, error) {
	if len(body) == 0 || len(body) > 50*1024*1024 {
		return nil, errors.New("attachment size is invalid")
	}
	spaceID = strings.TrimSpace(spaceID)
	draftKey = strings.TrimSpace(draftKey)
	if spaceID == "" || draftKey == "" {
		return nil, errors.New("spaceId and draftKey are required")
	}
	if !l.spaceAllowedOrWildcard(spaceID) {
		return nil, ErrVibeShareForbidden
	}
	if l.svc.StorageClient == nil || l.svc.StorageObjectsModel == nil {
		return nil, errors.New("storage unavailable")
	}
	db, err := l.db()
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	name = strings.TrimSpace(name)
	if name == "" {
		name = "attachment"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	key := fmt.Sprintf("vibe-share-preupload/%s-%s-%s", id, uuid.NewString(), filepath.Base(name))
	if err = db.Table("vibe_share_attachments").Create(map[string]interface{}{
		"id": id, "topic_id": nil, "space_id": vibeShareSpaceIDValue(spaceID), "draft_key": draftKey,
		"file_name": name, "content_type": contentType, "size_bytes": len(body),
		"object_key": key, "upload_status": "pending", "created_by": l.userID(),
	}).Error; err != nil {
		return nil, err
	}
	info, err := l.svc.StorageClient.Put(l.ctx, storage.PutObjectInput{Key: key, ContentType: contentType, Body: body})
	if err != nil {
		_ = db.Table("vibe_share_attachments").Where("id=?", id).Updates(map[string]interface{}{"upload_status": "failed", "failure_code": "storage_put_failed"}).Error
		return nil, err
	}
	objectID := uuid.NewString()
	obj := &model.StorageObject{Id: objectID, Provider: info.Provider, Bucket: info.Bucket, ObjectKey: info.Key, ContentType: sql.NullString{String: contentType, Valid: true}, SizeBytes: sql.NullInt64{Int64: int64(len(body)), Valid: true}, Status: "ACTIVE", CreatedBy: sql.NullString{String: l.userID(), Valid: l.userID() != ""}, UpdatedBy: sql.NullString{String: l.userID(), Valid: l.userID() != ""}}
	if err = l.svc.StorageObjectsModel.Insert(l.ctx, obj); err != nil {
		_ = db.Table("vibe_share_attachments").Where("id=?", id).Updates(map[string]interface{}{"upload_status": "failed", "failure_code": "storage_metadata_failed"}).Error
		return nil, err
	}
	attachment := vibeShareWhereSpace(db.Table("vibe_share_attachments").Where("id=? AND topic_id IS NULL", id), "space_id", spaceID).Where("draft_key=? AND deleted_at IS NULL", draftKey)
	if err = attachment.Updates(map[string]interface{}{"object_key": info.Key, "storage_object_id": obj.Id, "upload_status": "ready", "failure_code": nil}).Error; err != nil {
		return nil, err
	}
	return &types.VibeShareAttachmentResponse{ID: id, FileName: name, ContentType: contentType, SizeBytes: int64(len(body)), UploadStatus: "ready"}, nil
}

func (l *VibeShareLogic) bindAttachmentDrafts(tx *gorm.DB, topicID, spaceID, draftKey string, ids []string) error {
	if err := validateID(topicID); err != nil {
		return err
	}
	spaceID = strings.TrimSpace(spaceID)
	draftKey = strings.TrimSpace(draftKey)
	if spaceID == "" || draftKey == "" {
		return errors.New("spaceId and draftKey are required")
	}
	seen := make(map[string]struct{}, len(ids))
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if err := validateID(id); err != nil {
			return err
		}
		if _, ok := seen[id]; ok {
			return errors.New("duplicate attachment id")
		}
		seen[id] = struct{}{}
		var row struct {
			ID, UploadStatus string
		}
		attachment := vibeShareWhereSpace(tx.Table("vibe_share_attachments").Where("id=? AND topic_id IS NULL", id), "space_id", spaceID).Where("draft_key=? AND created_by=? AND upload_status='ready' AND storage_object_id IS NOT NULL AND deleted_at IS NULL", draftKey, l.userID())
		err := attachment.Select("id,upload_status").First(&row).Error
		if err != nil {
			return err
		}
		result := vibeShareWhereSpace(tx.Table("vibe_share_attachments").Where("id=? AND topic_id IS NULL", row.ID), "space_id", spaceID).Where("draft_key=? AND created_by=? AND upload_status='ready' AND deleted_at IS NULL", draftKey, l.userID()).Updates(map[string]interface{}{"topic_id": topicID, "draft_key": nil})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
	}
	return nil
}

func (l *VibeShareLogic) UploadAttachment(topicID, attachmentID, name, contentType string, body []byte) (*types.VibeShareAttachmentResponse, error) {
	if len(body) == 0 || len(body) > 50*1024*1024 {
		return nil, errors.New("attachment size is invalid")
	}
	spaceID, e := l.topicSpace(topicID)
	if e != nil {
		return nil, e
	}
	if l.svc.StorageClient == nil || l.svc.StorageObjectsModel == nil {
		return nil, errors.New("storage unavailable")
	}
	db, e := l.db()
	if e != nil {
		return nil, e
	}
	id := strings.TrimSpace(attachmentID)
	isNew := id == ""
	if isNew {
		id = uuid.New().String()
	}
	if name == "" {
		name = "attachment"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	var existing struct{ UploadStatus, ObjectKey, StorageObjectID string }
	if !isNew {
		if e = db.Table("vibe_share_attachments").Select("upload_status,object_key,storage_object_id").Where("id=? AND topic_id=? AND deleted_at IS NULL", id, topicID).First(&existing).Error; e != nil {
			return nil, e
		}
	}
	// Each attempt gets a distinct key. A failed replacement therefore cannot overwrite a ready object.
	key := fmt.Sprintf("vibe-share/%s/%s-%s-%s", topicID, id, uuid.NewString(), filepath.Base(name))
	if isNew {
		e = db.Table("vibe_share_attachments").Create(map[string]interface{}{"id": id, "topic_id": topicID, "space_id": vibeShareSpaceIDValue(spaceID), "file_name": name, "content_type": contentType, "size_bytes": len(body), "object_key": key, "upload_status": "pending", "created_by": l.userID()}).Error
	} else if existing.UploadStatus != "ready" {
		e = db.Table("vibe_share_attachments").Where("id=? AND topic_id=? AND deleted_at IS NULL", id, topicID).Updates(map[string]interface{}{"space_id": vibeShareSpaceIDValue(spaceID), "file_name": name, "content_type": contentType, "size_bytes": len(body), "object_key": key, "upload_status": "pending", "failure_code": nil}).Error
	}
	if e != nil {
		return nil, e
	}
	info, e := l.svc.StorageClient.Put(l.ctx, storage.PutObjectInput{Key: key, ContentType: contentType, Body: body})
	if e != nil {
		if existing.UploadStatus != "ready" {
			_ = db.Table("vibe_share_attachments").Where("id=?", id).Updates(map[string]interface{}{"upload_status": "failed", "failure_code": "storage_put_failed"})
		}
		return nil, e
	}
	objectID := uuid.NewString()
	obj := &model.StorageObject{Id: objectID, Provider: info.Provider, Bucket: info.Bucket, ObjectKey: info.Key, ContentType: sql.NullString{String: contentType, Valid: true}, SizeBytes: sql.NullInt64{Int64: int64(len(body)), Valid: true}, Status: "ACTIVE", CreatedBy: sql.NullString{String: l.userID(), Valid: l.userID() != ""}, UpdatedBy: sql.NullString{String: l.userID(), Valid: l.userID() != ""}}
	if e = l.svc.StorageObjectsModel.Insert(l.ctx, obj); e != nil {
		if existing.UploadStatus != "ready" {
			_ = db.Table("vibe_share_attachments").Where("id=?", id).Updates(map[string]interface{}{"upload_status": "failed", "failure_code": "storage_metadata_failed"})
		}
		return nil, e
	}
	updates := map[string]interface{}{"file_name": name, "content_type": contentType, "size_bytes": len(body), "object_key": info.Key, "storage_object_id": obj.Id, "upload_status": "ready", "failure_code": nil}
	if e = db.Table("vibe_share_attachments").Where("id=? AND topic_id=? AND deleted_at IS NULL", id, topicID).Updates(updates).Error; e != nil {
		return nil, e
	}
	return &types.VibeShareAttachmentResponse{ID: id, FileName: name, ContentType: contentType, SizeBytes: int64(len(body)), UploadStatus: "ready"}, nil
}
func (l *VibeShareLogic) DeleteAttachmentPreUpload(spaceID, draftKey, id string) error {
	spaceID = strings.TrimSpace(spaceID)
	draftKey = strings.TrimSpace(draftKey)
	if spaceID == "" || draftKey == "" {
		return errors.New("spaceId and draftKey are required")
	}
	if err := validateID(id); err != nil {
		return err
	}
	if !l.spaceAllowedOrWildcard(spaceID) {
		return ErrVibeShareForbidden
	}
	db, err := l.db()
	if err != nil {
		return err
	}
	result := vibeShareWhereSpace(db.Table("vibe_share_attachments").Where("id=? AND topic_id IS NULL", id), "space_id", spaceID).Where("draft_key=? AND created_by=? AND deleted_at IS NULL", draftKey, l.userID()).Updates(map[string]interface{}{"deleted_at": time.Now(), "upload_status": "deleted", "failure_code": nil})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (l *VibeShareLogic) DeleteAttachment(topicID, id string) error {
	if _, e := l.topicSpace(topicID); e != nil {
		return e
	}
	db, e := l.db()
	if e != nil {
		return e
	}
	return db.Table("vibe_share_attachments").Where("id=? AND topic_id=? AND deleted_at IS NULL", id, topicID).Updates(map[string]interface{}{"deleted_at": time.Now(), "upload_status": "deleted", "failure_code": nil}).Error
}
func (l *VibeShareLogic) GetSession(id string) (*types.VibeShareSession, error) {
	db, e := l.db()
	if e != nil {
		return nil, e
	}
	var s struct {
		ID, ShareDate, Status, ArchiveStatus, MeetingVideoName, MeetingVideoURL string
		SpaceID                                                                 sql.NullString
		SessionNo                                                               int
	}
	if e = db.Table("vibe_share_sessions s").Select("s.id, s.space_id, s.share_date, s.status, s.archive_status, s.session_no, COALESCE((SELECT doc_name FROM vibe_share_session_docs d WHERE d.session_id=s.id AND d.doc_type='meeting_video'), '本期会议视频') AS meeting_video_name, COALESCE((SELECT doc_url FROM vibe_share_session_docs d WHERE d.session_id=s.id AND d.doc_type='meeting_video'), '') AS meeting_video_url").Where("s.id=?", id).First(&s).Error; e != nil {
		return nil, e
	}
	if !l.spaceAllowedOrWildcard(vibeShareSpaceIDFromNull(s.SpaceID)) {
		return nil, ErrVibeShareForbidden
	}
	var rows []vibeShareTopicRow
	db.Table("vibe_share_topics t").Select("t.*").Joins("JOIN vibe_share_session_items i ON i.topic_id=t.id").Where("i.session_id=? AND t.status='submitted' AND t.is_visible=true", id).Order("i.sort_order").Find(&rows)
	m, _ := l.mapTopics(db, rows)
	items := make([]types.VibeShareSessionItem, 0, len(m.Items))
	groups := make([]types.VibeShareSessionGroup, 0, 3)
	groupIndex := map[types.VibeShareCategory]int{}
	for i, topic := range m.Items {
		item := types.VibeShareSessionItem{Sequence: fmt.Sprintf("%02d", i+1), Topic: topic}
		items = append(items, item)
		idx, ok := groupIndex[topic.Category]
		if !ok {
			groupIndex[topic.Category] = len(groups)
			groups = append(groups, types.VibeShareSessionGroup{Category: topic.Category, Items: []types.VibeShareSessionItem{item}})
		} else {
			groups[idx].Items = append(groups[idx].Items, item)
		}
	}
	for i := range groups {
		for _, item := range groups[i].Items {
			groups[i].TopicCount++
			groups[i].TotalMinutes += item.Topic.DurationMinutes
		}
	}
	categoryRank := map[types.VibeShareCategory]int{
		types.VibeShareCategoryEfficiency: 0,
		types.VibeShareCategoryAIProduct:  1,
		types.VibeShareCategoryCodrive:    2,
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return categoryRank[groups[i].Category] < categoryRank[groups[j].Category]
	})
	speakerSet := map[string]bool{}
	totalMinutes := 0
	for _, item := range items {
		totalMinutes += item.Topic.DurationMinutes
		for _, speaker := range item.Topic.SpeakerIDs {
			speakerSet[speaker] = true
		}
	}
	sessionNo := 0
	if len(items) > 0 {
		sessionNo, e = visibleSessionNumber(db, s.ShareDate, s.SessionNo)
		if e != nil {
			return nil, e
		}
	}
	return &types.VibeShareSession{ID: s.ID, SpaceID: vibeShareWildcardSpaceID, SessionNo: sessionNo, ShareDate: s.ShareDate, Status: s.Status, ArchiveStatus: s.ArchiveStatus, MeetingVideoName: s.MeetingVideoName, MeetingVideoURL: s.MeetingVideoURL, TopicCount: len(items), SpeakerCount: len(speakerSet), TotalMinutes: totalMinutes, Groups: groups, Items: items}, nil
}
func (l *VibeShareLogic) ReplaceSessionOrder(id string, ids []string) error {
	db, e := l.db()
	if e != nil {
		return e
	}
	tx := db.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	var s struct{ SpaceID sql.NullString }
	if e = tx.Table("vibe_share_sessions").Where("id=?", id).First(&s).Error; e != nil {
		tx.Rollback()
		return e
	}
	seen := map[string]bool{}
	for _, tid := range ids {
		if seen[tid] {
			tx.Rollback()
			return errors.New("duplicate topic order")
		}
		seen[tid] = true
		var n int64
		topicQuery := tx.Table("vibe_share_topics").Where("id=? AND status='submitted' AND is_visible=true", tid)
		topicQuery.Count(&n)
		if n != 1 {
			tx.Rollback()
			return errors.New("topic is not submitted or visible")
		}
	}
	tx.Table("vibe_share_session_items").Where("session_id=?", id).Delete(nil)
	if len(ids) > 0 {
		if e = tx.Table("vibe_share_session_items").Where("topic_id IN ?", ids).Delete(nil).Error; e != nil {
			tx.Rollback()
			return e
		}
	}
	for i, tid := range ids {
		if e = tx.Table("vibe_share_session_items").Create(map[string]interface{}{"session_id": id, "topic_id": tid, "sort_order": i + 1}).Error; e != nil {
			tx.Rollback()
			return e
		}
	}
	return tx.Commit().Error
}
func (l *VibeShareLogic) UpsertMeetingVideo(id, name, url string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("name is required")
	}
	if strings.TrimSpace(url) == "" {
		return errors.New("url is required")
	}
	db, e := l.db()
	if e != nil {
		return e
	}
	var session struct{ ID string }
	if e = db.Table("vibe_share_sessions").Select("id").Where("id=?", id).First(&session).Error; e != nil {
		return e
	}
	now := time.Now()
	return db.Exec("INSERT INTO vibe_share_session_docs (session_id,doc_type,doc_name,doc_url,created_by,updated_by,created_at,updated_at) VALUES (?, 'meeting_video', ?, ?, ?, ?, ?, ?) ON CONFLICT (session_id,doc_type) DO UPDATE SET doc_name=EXCLUDED.doc_name,doc_url=EXCLUDED.doc_url,updated_by=EXCLUDED.updated_by,updated_at=EXCLUDED.updated_at", id, strings.TrimSpace(name), strings.TrimSpace(url), l.userID(), l.userID(), now, now).Error
}
