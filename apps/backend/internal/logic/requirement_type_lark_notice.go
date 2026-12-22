package logic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/review"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

type requirementTypeNotice struct {
	RequirementID   string
	RequirementNo   string
	Title           string
	RequirementType string
	ProjectID       string
	LeadBusinessID  string
	CreatorUserID   string
}

type requirementTypeNoticeView struct {
	SpaceName       string
	RequirementNo   string
	Title           string
	DetailURL       string
	LeadBusiness    string
	CreatorName     string
	CreatorOpenID   string
	RequirementType string
}

// queueRequirementTypeNotice 需求类型首次命中通知分类时，提交后发飞书群通知。
func (l *LifecycleAPILogic) queueRequirementTypeNotice(row *model.Requirements, previous string, next *string) {
	if l == nil || row == nil || next == nil || strings.TrimSpace(*next) == "" || strings.TrimSpace(*next) == strings.TrimSpace(previous) {
		return
	}
	if !review.IsNoticeRequirementType(*next) {
		return
	}
	review.LarkNoticeRequirementType(next)
	notice := requirementTypeNotice{
		RequirementID: row.Id, RequirementNo: row.RequirementNo, Title: row.Title, RequirementType: strings.TrimSpace(*next),
		ProjectID: nullableStringOrEmpty(row.ProjectId), LeadBusinessID: nullableStringOrEmpty(row.LeadBusinessId), CreatorUserID: nullableStringOrEmpty(row.CreatedBy),
	}
	l.afterCommitOrRun(func(run *LifecycleAPILogic) { run.deliverRequirementTypeNotice(notice) })
}

func (l *LifecycleAPILogic) deliverRequirementTypeNotice(notice requirementTypeNotice) {
	if l == nil || l.svcCtx == nil {
		return
	}
	conf := l.svcCtx.Conf()
	// 不看 LarkNotify.WebhookEnabled。那是配置顶层的 webhook 通道开关，权限盖过具体群；
	// 需求分类通知只认 RequirementTypeGroups 自身的 Enabled 和 WebHook。
	if conf == nil || !conf.LarkNotify.Enabled {
		return
	}
	ctx, cancel := requirementTypeNoticeContext(l.ctx, conf.LarkNotify.TimeoutSeconds)
	defer cancel()
	var sent requirementTypeNoticeSentStore
	if l.svcCtx.Redis != nil {
		sent = requirementTypeNoticeRedisStore{redis: l.svcCtx.Redis}
	}
	sendRequirementTypeNotices(ctx, requirementTypeWebhookHTTP{}, sent, notice.RequirementID, conf.LarkNotify.RequirementTypeGroups, requirementTypeNoticeCard(l.requirementTypeNoticeView(ctx, notice)))
}

// requirementTypeNoticeContext 脱离已结束的请求上下文。超时用 LarkNotify.TimeoutSeconds，未配置时 15 秒。
func requirementTypeNoticeContext(parent context.Context, timeoutSeconds int) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	timeout := 15 * time.Second
	if timeoutSeconds > 0 {
		timeout = time.Duration(timeoutSeconds) * time.Second
	}
	return context.WithTimeout(context.WithoutCancel(parent), timeout)
}

func (l *LifecycleAPILogic) requirementTypeNoticeView(ctx context.Context, notice requirementTypeNotice) requirementTypeNoticeView {
	view := requirementTypeNoticeView{
		SpaceName: "未归属空间", RequirementNo: notice.RequirementNo, Title: notice.Title,
		LeadBusiness: "未填写", RequirementType: notice.RequirementType,
		DetailURL: larknotify.RequirementBoardURL(l.svcCtx.ConfPtr(), notice.RequirementID),
	}
	if l.svcCtx.DefaultDB != nil && notice.ProjectID != "" {
		var name string
		_ = l.svcCtx.DefaultDB.WithContext(ctx).Raw(`SELECT s.name FROM projects p JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL WHERE p.id = ? AND p.deleted_at IS NULL LIMIT 1`, notice.ProjectID).Scan(&name).Error
		if strings.TrimSpace(name) != "" {
			view.SpaceName = strings.TrimSpace(name)
		}
	}
	if l.svcCtx.DefaultDB != nil && notice.LeadBusinessID != "" {
		var name string
		_ = l.svcCtx.DefaultDB.WithContext(ctx).Raw(`SELECT name FROM business WHERE id = ? AND deleted_at IS NULL LIMIT 1`, notice.LeadBusinessID).Scan(&name).Error
		if strings.TrimSpace(name) != "" {
			view.LeadBusiness = strings.TrimSpace(name)
		}
	}
	if l.svcCtx.UsersModel != nil && notice.CreatorUserID != "" {
		user, err := l.svcCtx.UsersModel.FindOne(ctx, notice.CreatorUserID)
		if err == nil && user != nil {
			view.CreatorName = strings.TrimSpace(user.Username)
			view.CreatorOpenID = larknotify.ExtractUserLarkOpenID(user)
		}
	}
	return view
}

func requirementTypeNoticeCard(view requirementTypeNoticeView) string {
	title := strings.TrimSpace(view.Title)
	headline := title + " 创建成功"
	if url := strings.TrimSpace(view.DetailURL); url != "" && title != "" {
		headline = fmt.Sprintf("[%s](%s) 创建成功", title, url)
	}
	creator := strings.TrimSpace(view.CreatorName)
	switch {
	case creator == "":
		creator = "未设置"
	case strings.TrimSpace(view.CreatorOpenID) != "":
		creator = fmt.Sprintf("<at id=\"%s\">%s</at>", view.CreatorOpenID, creator)
	default:
		creator = "@" + creator
	}
	business := strings.TrimSpace(view.LeadBusiness)
	if business == "" {
		business = "未填写"
	}
	space := strings.TrimSpace(view.SpaceName)
	if space == "" {
		space = "未归属空间"
	}
	elements := []any{
		map[string]any{"tag": "note", "elements": []any{map[string]any{"tag": "plain_text", "content": space + " · 需求 · #" + strings.TrimSpace(view.RequirementNo)}}},
		map[string]any{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": headline}},
		map[string]any{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": "**名称:** " + title}},
		map[string]any{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": "**主导业务线:** " + business}},
		map[string]any{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": "**创建者:** " + creator}},
		map[string]any{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": "**价值类型:** " + view.RequirementType}},
	}
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(map[string]any{"config": map[string]any{"wide_screen_mode": true}, "elements": elements})
	return strings.TrimSpace(body.String())
}

type requirementTypeWebhookPoster interface {
	PostWebhook(ctx context.Context, webhookURL string, body []byte) error
}

type requirementTypeNoticeSentStore interface {
	AlreadySent(ctx context.Context, key string) (bool, error)
	MarkSent(ctx context.Context, key string) error
}

const requirementTypeNoticeSentTTL = 31 * 24 * time.Hour

func requirementTypeNoticeSentKey(requirementID, webhook string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(webhook)))
	return "requirement-type-notice:" + strings.TrimSpace(requirementID) + ":" + hex.EncodeToString(sum[:8])
}

type requirementTypeNoticeRedisStore struct {
	redis *redis.Redis
}

func (s requirementTypeNoticeRedisStore) AlreadySent(ctx context.Context, key string) (bool, error) {
	if s.redis == nil {
		return false, errors.New("redis unavailable")
	}
	return s.redis.ExistsCtx(ctx, key)
}

func (s requirementTypeNoticeRedisStore) MarkSent(ctx context.Context, key string) error {
	if s.redis == nil {
		return errors.New("redis unavailable")
	}
	return s.redis.SetexCtx(ctx, key, "1", int(requirementTypeNoticeSentTTL/time.Second))
}

func sendRequirementTypeNotices(ctx context.Context, poster requirementTypeWebhookPoster, sent requirementTypeNoticeSentStore, requirementID string, groups []config.LarkNotifyRequirementTypeGroupConf, card string) {
	if poster == nil || strings.TrimSpace(card) == "" {
		return
	}
	body, err := requirementTypeWebhookBody(card)
	if err != nil {
		logx.WithContext(ctx).Errorf("[requirement-type] lark notice failed err=%v", err)
		return
	}
	requirementID = strings.TrimSpace(requirementID)
	seen := map[string]struct{}{}
	for _, group := range groups {
		if group.Enabled != nil && !*group.Enabled {
			continue
		}
		hook := strings.TrimSpace(group.WebHook)
		if hook == "" {
			continue
		}
		if _, ok := seen[hook]; ok {
			continue
		}
		seen[hook] = struct{}{}
		name := strings.TrimSpace(group.Name)
		key := ""
		if sent != nil && requirementID != "" {
			key = requirementTypeNoticeSentKey(requirementID, hook)
			already, err := sent.AlreadySent(ctx, key)
			if err != nil {
				logx.WithContext(ctx).Errorf("[requirement-type] lark notice skipped group=%s err=%v", name, err)
				continue
			}
			if already {
				continue
			}
		}
		if !sendRequirementTypeNotice(ctx, poster, hook, name, body) || key == "" {
			continue
		}
		if err := sent.MarkSent(ctx, key); err != nil {
			logx.WithContext(ctx).Errorf("[requirement-type] lark notice record failed group=%s err=%v", name, err)
		}
	}
}

func requirementTypeWebhookBody(card string) ([]byte, error) {
	body, err := json.Marshal(struct {
		MsgType string          `json:"msg_type"`
		Card    json.RawMessage `json:"card"`
	}{MsgType: "interactive", Card: json.RawMessage(card)})
	if err != nil {
		return nil, fmt.Errorf("marshal webhook card: %w", err)
	}
	return body, nil
}

// sendRequirementTypeNotice 单个群 webhook 失败或 panic 只记日志，不影响其余群。
func sendRequirementTypeNotice(ctx context.Context, poster requirementTypeWebhookPoster, webhookURL, name string, body []byte) (sent bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			sent = false
			logx.WithContext(ctx).Errorf("[requirement-type] lark notice failed group=%s err=%v", name, recovered)
		}
	}()
	if err := poster.PostWebhook(ctx, webhookURL, body); err != nil {
		logx.WithContext(ctx).Errorf("[requirement-type] lark notice failed group=%s err=%v", name, requirementTypeWebhookErr(err))
		return false
	}
	return true
}

type requirementTypeWebhookHTTP struct{}

func (requirementTypeWebhookHTTP) PostWebhook(ctx context.Context, webhookURL string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status=%d", resp.StatusCode)
	}
	var api struct {
		Code int `json:"code"`
	}
	if json.Unmarshal(respBody, &api) != nil {
		return nil
	}
	if api.Code != 0 {
		return fmt.Errorf("code=%d", api.Code)
	}
	return nil
}

func requirementTypeWebhookErr(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "context canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline exceeded"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return "webhook request failed"
	}
	return err.Error()
}
