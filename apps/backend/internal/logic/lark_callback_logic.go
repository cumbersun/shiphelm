package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkcallback"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

type larkCallbackEnvelope struct {
	Encrypt   string `json:"encrypt"`
	Challenge string `json:"challenge"`
	Token     string `json:"token"`
	Type      string `json:"type"`
	Schema    string `json:"schema"`
	Header    struct {
		EventType string `json:"event_type"`
		Token     string `json:"token"`
	} `json:"header"`
	Event struct {
		Context struct {
			URL string `json:"url"`
		} `json:"context"`
	} `json:"event"`
}

type larkPreviewResp struct {
	Inline larkPreviewInline `json:"inline"`
}

type larkPreviewInline struct {
	I18nTitle map[string]string `json:"i18n_title"`
	ImageKey  string            `json:"image_key,omitempty"`
}

type requirementPreviewStore interface {
	FindOne(ctx context.Context, id string) (*model.Requirements, error)
	FindOneByRequirementNo(ctx context.Context, requirementNo string) (*model.Requirements, error)
}

type feedbackPreviewStore interface {
	FindOne(ctx context.Context, id string) (*repo.FeedbackTicketRecord, error)
}

type titledPreviewStore interface {
	FindOne(ctx context.Context, id string) (title string, deleted bool, err error)
}

type topicPreviewStore interface {
	Get(ctx context.Context, topicID string) (title string, err error)
}

type queryViewPreviewStore interface {
	FindOne(ctx context.Context, id string) (*model.QueryView, error)
}

// LarkCallbackLogic 处理飞书 url_verification 与 url.preview.get。
type LarkCallbackLogic struct {
	logx.Logger
	ctx      context.Context
	cfg      config.LarkCallbackConf
	req      requirementPreviewStore
	bug      titledPreviewStore
	feedback feedbackPreviewStore
	mission  titledPreviewStore
	proj     titledPreviewStore
	iter     titledPreviewStore
	view     queryViewPreviewStore
	topic    topicPreviewStore
}

func NewLarkCallbackLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LarkCallbackLogic {
	l := &LarkCallbackLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
	}
	if svcCtx != nil {
		l.cfg = svcCtx.Conf().LarkCallback
		l.req = svcCtx.RequirementsModel
		l.view = svcCtx.QueryViewModel
		l.feedback = svcCtx.FeedbackRepo
		if svcCtx.DefaultDB != nil {
			l.bug = gormTitledStore{db: svcCtx.DefaultDB, table: "bugs", column: "title"}
			l.mission = gormTitledStore{db: svcCtx.DefaultDB, table: "missions", column: "title"}
			l.proj = gormTitledStore{db: svcCtx.DefaultDB, table: "projects", column: "name"}
			l.iter = gormTitledStore{db: svcCtx.DefaultDB, table: "iterations", column: "name"}
		}
		if svcCtx.ThreadRepo != nil {
			l.topic = topicPreviewAdapter{repo: svcCtx.ThreadRepo}
		}
	}
	return l
}

type CallbackOutcome struct {
	Status int
	Body   any
}

func (l *LarkCallbackLogic) Handle(rawBody []byte, timestamp, nonce, signature string) CallbackOutcome {
	if !l.cfg.Enabled {
		return CallbackOutcome{Status: http.StatusNotFound, Body: map[string]string{"msg": "disabled"}}
	}
	encryptKey := strings.TrimSpace(l.cfg.EncryptKey)
	if encryptKey != "" && signature != "" && !larkcallback.VerifySignature(encryptKey, timestamp, nonce, rawBody, signature) {
		l.Infof("[larkcallback] signature mismatch")
		return CallbackOutcome{Status: http.StatusUnauthorized, Body: map[string]string{"msg": "invalid signature"}}
	}

	env, err := decodeCallbackEnvelope(encryptKey, rawBody)
	if err != nil {
		l.Infof("[larkcallback] decode failed: %v", err)
		return CallbackOutcome{Status: http.StatusBadRequest, Body: map[string]string{"msg": "invalid payload"}}
	}
	token := strings.TrimSpace(env.Token)
	if token == "" {
		token = strings.TrimSpace(env.Header.Token)
	}
	wantToken := strings.TrimSpace(l.cfg.VerificationToken)
	if wantToken != "" && token != wantToken {
		l.Infof("[larkcallback] verification token mismatch")
		return CallbackOutcome{Status: http.StatusUnauthorized, Body: map[string]string{"msg": "invalid token"}}
	}

	if env.Type == "url_verification" {
		return CallbackOutcome{Status: http.StatusOK, Body: map[string]string{"challenge": env.Challenge}}
	}
	if env.Header.EventType != "url.preview.get" {
		l.Infof("[larkcallback] skip type=%s event_type=%s", env.Type, env.Header.EventType)
		return CallbackOutcome{Status: http.StatusOK, Body: map[string]any{}}
	}
	resp := l.buildPreview(env.Event.Context.URL)
	l.Infof("[larkcallback] preview url=%s title=%q", env.Event.Context.URL, resp.Inline.I18nTitle["zh_cn"])
	return CallbackOutcome{Status: http.StatusOK, Body: resp}
}

func decodeCallbackEnvelope(encryptKey string, rawBody []byte) (larkCallbackEnvelope, error) {
	var env larkCallbackEnvelope
	if err := json.Unmarshal(rawBody, &env); err != nil {
		return env, err
	}
	if strings.TrimSpace(env.Encrypt) == "" {
		if encryptKey != "" {
			return env, errors.New("larkcallback: encrypted payload required")
		}
		return env, nil
	}
	plain, err := larkcallback.Decrypt(encryptKey, env.Encrypt)
	if err != nil {
		return env, err
	}
	var inner larkCallbackEnvelope
	if err := json.Unmarshal(plain, &inner); err != nil {
		return env, err
	}
	return inner, nil
}

func (l *LarkCallbackLogic) buildPreview(rawURL string) larkPreviewResp {
	title := "[Codrive]"
	if target, ok := larkcallback.ParseShareURL(rawURL); ok {
		if target.ListLabel != "" {
			title = larkcallback.FormatListTitle(target.ListLabel)
		} else if target.Kind == larkcallback.KindDrawerPreview {
			kind, name := l.lookupDrawerPreviewTitle(target.ID)
			title = larkcallback.FormatTitle(kind, name)
		} else {
			title = larkcallback.FormatTitle(target.Kind, l.lookupTitle(target))
		}
	}
	inline := larkPreviewInline{I18nTitle: map[string]string{"zh_cn": title}}
	if key := strings.TrimSpace(l.cfg.ImageKey); key != "" {
		inline.ImageKey = key
	}
	return larkPreviewResp{Inline: inline}
}

func (l *LarkCallbackLogic) lookupTitle(target larkcallback.Target) string {
	switch target.Kind {
	case larkcallback.KindRequirement:
		return lookupRequirementTitle(l.ctx, l.req, target.ID)
	case larkcallback.KindFeedback:
		if l.feedback == nil {
			return ""
		}
		row, err := l.feedback.FindOne(l.ctx, target.ID)
		if err != nil || row == nil {
			return ""
		}
		return strings.TrimSpace(row.Title)
	case larkcallback.KindBug:
		return lookupTitled(l.ctx, l.bug, target.ID)
	case larkcallback.KindMission:
		return lookupTitled(l.ctx, l.mission, target.ID)
	case larkcallback.KindProject:
		return lookupTitled(l.ctx, l.proj, target.ID)
	case larkcallback.KindView:
		return lookupQueryViewTitle(l.ctx, l.view, target.ID, false)
	case larkcallback.KindResourceCalendar:
		return lookupQueryViewTitle(l.ctx, l.view, target.ID, true)
	case larkcallback.KindTopic:
		if l.topic == nil {
			return ""
		}
		title, err := l.topic.Get(l.ctx, target.ID)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(title)
	case larkcallback.KindIteration:
		return lookupTitled(l.ctx, l.iter, target.ID)
	default:
		return ""
	}
}

func (l *LarkCallbackLogic) lookupDrawerPreviewTitle(id string) (larkcallback.Kind, string) {
	if title := lookupRequirementTitle(l.ctx, l.req, id); title != "" {
		return larkcallback.KindRequirement, title
	}
	if title := lookupTitled(l.ctx, l.bug, id); title != "" {
		return larkcallback.KindBug, title
	}
	if title := lookupTitled(l.ctx, l.proj, id); title != "" {
		return larkcallback.KindProject, title
	}
	return larkcallback.KindRequirement, ""
}

func lookupQueryViewTitle(ctx context.Context, store queryViewPreviewStore, id string, wantSchedule bool) string {
	if store == nil || id == "" {
		return ""
	}
	row, err := store.FindOne(ctx, id)
	if err != nil || row == nil || row.DeletedAt.Valid {
		return ""
	}
	isSchedule := strings.EqualFold(strings.TrimSpace(row.Entity), "schedule")
	if wantSchedule != isSchedule {
		return ""
	}
	return strings.TrimSpace(row.Name)
}

func lookupRequirementTitle(ctx context.Context, store requirementPreviewStore, id string) string {
	if store == nil || id == "" {
		return ""
	}
	row, err := store.FindOne(ctx, id)
	if err != nil || row == nil || row.DeletedAt.Valid {
		row, err = store.FindOneByRequirementNo(ctx, id)
	}
	if err != nil || row == nil || row.DeletedAt.Valid {
		return ""
	}
	return strings.TrimSpace(row.Title)
}

func lookupTitled(ctx context.Context, store titledPreviewStore, id string) string {
	if store == nil || id == "" {
		return ""
	}
	title, deleted, err := store.FindOne(ctx, id)
	if err != nil || deleted {
		return ""
	}
	return strings.TrimSpace(title)
}

type gormTitledStore struct {
	db     *gorm.DB
	table  string
	column string
}

func (s gormTitledStore) FindOne(ctx context.Context, id string) (string, bool, error) {
	var row struct {
		Title     string       `gorm:"column:title"`
		DeletedAt sql.NullTime `gorm:"column:deleted_at"`
	}
	err := s.db.WithContext(ctx).Table(s.table).
		Select(s.column+" AS title, deleted_at").
		Where("id = ?", id).
		Take(&row).Error
	if err != nil {
		return "", false, err
	}
	return row.Title, row.DeletedAt.Valid, nil
}

type topicPreviewAdapter struct{ repo repo.TopicThreadRepository }

func (a topicPreviewAdapter) Get(ctx context.Context, topicID string) (string, error) {
	t, err := a.repo.Get(ctx, topicID)
	if err != nil {
		return "", err
	}
	return t.Title, nil
}
