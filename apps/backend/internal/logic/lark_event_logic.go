package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkcallback"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

const larkDocEditEventType = "drive.file.edit_v1"

// LarkDocEditJob 已通过范围校验、待改写的文档编辑。
type LarkDocEditJob struct {
	FileToken string
	FileType  string
	EventID   string
}

type larkDocEditQueue interface {
	EnqueueDocEdit(job LarkDocEditJob)
}

type larkEventEnvelope struct {
	Encrypt   string `json:"encrypt"`
	Challenge string `json:"challenge"`
	Token     string `json:"token"`
	Type      string `json:"type"`
	Schema    string `json:"schema"`
	Header    struct {
		EventType string `json:"event_type"`
		Token     string `json:"token"`
		EventID   string `json:"event_id"`
	} `json:"header"`
	Event struct {
		FileToken string `json:"file_token"`
		FileType  string `json:"file_type"`
	} `json:"event"`
}

// LarkEventLogic 处理飞书 url_verification 与 drive.file.edit_v1。
// 入参是飞书事件信封（file_token / file_type），不是 Codrive 分享 URL，不受链接预览 URL 规则影响。
// 能推到本入口的 docx 编辑默认入队改写，不查本地订阅表。
type larkDocEventAccept interface {
	Accept(fileToken, fileType, eventID string) error
}

type LarkEventLogic struct {
	logx.Logger
	ctx      context.Context
	callback config.LarkCallbackConf
	cfg      config.LarkDocUnfurlConf
	queue    larkDocEditQueue
	inbox    larkDocEventAccept
}

func NewLarkEventLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LarkEventLogic {
	l := &LarkEventLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
	}
	if svcCtx != nil {
		l.callback = svcCtx.Config.LarkCallback
		l.cfg = svcCtx.Config.LarkDocUnfurl
		if svcCtx.LarkDocEditQueue != nil {
			l.queue = svcDocEditQueue{q: svcCtx.LarkDocEditQueue}
		}
		if svcCtx.LarkDocEventInbox != nil {
			l.inbox = svcCtx.LarkDocEventInbox
		}
	}
	return l
}

type svcDocEditQueue struct {
	q interface {
		Enqueue(fileToken, fileType, eventID string)
	}
}

func (q svcDocEditQueue) EnqueueDocEdit(job LarkDocEditJob) {
	if q.q == nil {
		return
	}
	q.q.Enqueue(job.FileToken, job.FileType, job.EventID)
}

func (l *LarkEventLogic) Handle(rawBody []byte, timestamp, nonce, signature string) CallbackOutcome {
	if !l.cfg.Enabled {
		return CallbackOutcome{Status: http.StatusNotFound, Body: map[string]string{"msg": "disabled"}}
	}
	encryptKey := strings.TrimSpace(l.callback.EncryptKey)
	if encryptKey != "" && signature != "" && !larkcallback.VerifySignature(encryptKey, timestamp, nonce, rawBody, signature) {
		l.Infof("[larkevent] signature mismatch")
		return CallbackOutcome{Status: http.StatusUnauthorized, Body: map[string]string{"msg": "invalid signature"}}
	}

	env, err := decodeEventEnvelope(encryptKey, rawBody)
	if err != nil {
		l.Infof("[larkevent] decode failed: %v", err)
		return CallbackOutcome{Status: http.StatusBadRequest, Body: map[string]string{"msg": "invalid payload"}}
	}
	token := strings.TrimSpace(env.Token)
	if token == "" {
		token = strings.TrimSpace(env.Header.Token)
	}
	wantToken := strings.TrimSpace(l.callback.VerificationToken)
	if wantToken != "" && token != wantToken {
		l.Infof("[larkevent] verification token mismatch")
		return CallbackOutcome{Status: http.StatusUnauthorized, Body: map[string]string{"msg": "invalid token"}}
	}

	if env.Type == "url_verification" {
		return CallbackOutcome{Status: http.StatusOK, Body: map[string]string{"challenge": env.Challenge}}
	}
	if env.Header.EventType != larkDocEditEventType {
		l.Infof("[larkevent] skip event_type=%s", env.Header.EventType)
		return CallbackOutcome{Status: http.StatusOK, Body: map[string]any{}}
	}

	job := LarkDocEditJob{
		FileToken: strings.TrimSpace(env.Event.FileToken),
		FileType:  strings.ToLower(strings.TrimSpace(env.Event.FileType)),
		EventID:   strings.TrimSpace(env.Header.EventID),
	}
	if job.FileToken == "" || job.FileType != "docx" {
		l.Infof("[larkevent] drop file_token=%s file_type=%s", job.FileToken, job.FileType)
		return CallbackOutcome{Status: http.StatusOK, Body: map[string]any{}}
	}
	if l.inbox != nil {
		if err := l.inbox.Accept(job.FileToken, job.FileType, job.EventID); err != nil {
			l.Infof("[larkevent] inbox file_token=%s event_id=%s err=%v", job.FileToken, job.EventID, err)
			return CallbackOutcome{Status: http.StatusInternalServerError, Body: map[string]string{"msg": "inbox unavailable"}}
		}
	}
	if l.queue != nil {
		l.queue.EnqueueDocEdit(job)
	} else {
		l.Infof("[larkevent] drop file_token=%s: rewrite worker not ready", job.FileToken)
	}
	l.Infof("[larkevent] accept file_token=%s event_id=%s", job.FileToken, job.EventID)
	return CallbackOutcome{Status: http.StatusOK, Body: map[string]any{}}
}

func decodeEventEnvelope(encryptKey string, rawBody []byte) (larkEventEnvelope, error) {
	var env larkEventEnvelope
	if err := json.Unmarshal(rawBody, &env); err != nil {
		return env, err
	}
	if strings.TrimSpace(env.Encrypt) == "" {
		if encryptKey != "" {
			return env, errors.New("larkevent: encrypted payload required")
		}
		return env, nil
	}
	plain, err := larkcallback.Decrypt(encryptKey, env.Encrypt)
	if err != nil {
		return env, err
	}
	var inner larkEventEnvelope
	if err := json.Unmarshal(plain, &inner); err != nil {
		return env, err
	}
	return inner, nil
}
