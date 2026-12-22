package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

type Center interface {
	Login(ctx context.Context, ssoUserName string, department string) (string, error)
	// LoginDelegated 为**已存在且 ACTIVE** 的用户签发一条短期委托会话（不经 SSO），供 Lark 这类
	// 已由可信渠道验明身份的服务端入口以本人身份调用平台。绝不自动建户；ttl 上限为正常会话 TTL；
	// 会话记录带 source，RefreshSession 对它不续期。只应由服务端内部代码路径调用，不得暴露成 HTTP 接口。
	LoginDelegated(ctx context.Context, ssoUserName string, source string, ttl time.Duration) (string, error)
	Logout(ctx context.Context, ssoUserName string, sessionID string) error
	LogoutAll(ctx context.Context, ssoUserName string) error
	VerifyToken(ctx context.Context, token string) (ssoUserName string, sessionID string, userID string, err error)
	RefreshSession(ctx context.Context, ssoUserName string, sessionID string) (token string, refreshed bool, err error)
}

type authCenter struct {
	rds            *redis.Redis
	redisKeyPrefix string
	jwt            *JwtManager
	ttl            time.Duration
	store          AuthUserStore
	CoreConfig
}

var _ Center = (*authCenter)(nil)

const defaultSessionRefreshInterval = 5 * time.Minute

// DefaultDelegatedSessionTTL 委托会话默认有效期：够跑完一次 Abee run（含工具调用），又短到泄露影响可控。
const DefaultDelegatedSessionTTL = 15 * time.Minute

func NewAuthCenter(rds *redis.Redis, redisKeyPrefix string, cfg CoreConfig, store AuthUserStore) Center {
	if rds == nil {
		panic("redis is nil")
	}
	if redisKeyPrefix == "" {
		panic("redis_key_prefix is empty")
	}
	if store == nil {
		panic("auth user store is nil")
	}
	if cfg.MaxSessionCntPerUser <= 0 {
		cfg.MaxSessionCntPerUser = 10
	}
	ttl := time.Duration(cfg.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	jm := NewJwtManager(cfg.JWT)
	return &authCenter{
		rds:            rds,
		redisKeyPrefix: redisKeyPrefix,
		jwt:            jm,
		ttl:            ttl,
		store:          store,
		CoreConfig:     cfg,
	}
}

func (a *authCenter) getKeyPrefix() string {
	return fmt.Sprintf("%s:system:auth", a.redisKeyPrefix)
}

func (a *authCenter) getUserSessionsKey(ssoUserName string) string {
	return fmt.Sprintf("%s:user:%s:sessions", a.getKeyPrefix(), ssoUserName)
}

func (a *authCenter) getSessionKey(ssoUserName string, sessionID string) string {
	return fmt.Sprintf("%s:user:%s:sessions:%s", a.getKeyPrefix(), ssoUserName, sessionID)
}

func (a *authCenter) refreshInterval() time.Duration {
	if a.ttl <= defaultSessionRefreshInterval {
		interval := a.ttl / 4
		if interval < time.Second {
			return time.Second
		}
		return interval
	}
	return defaultSessionRefreshInterval
}

func (a *authCenter) Login(ctx context.Context, ssoUserName string, department string) (string, error) {
	return a.login(ctx, ssoUserName, department, a.ttl)
}

func (a *authCenter) login(ctx context.Context, ssoUserName string, department string, ttl time.Duration) (string, error) {
	sessionCnt, err := a.rds.HlenCtx(ctx, a.getUserSessionsKey(ssoUserName))
	if err != nil {
		return "", err
	}

	if int64(sessionCnt) >= int64(a.MaxSessionCntPerUser) {
		sessions, err := a.rds.HgetallCtx(ctx, a.getUserSessionsKey(ssoUserName))
		if err != nil {
			return "", err
		}
		var sessionList []*Session
		for _, session := range sessions {
			sessionInfo := &Session{}
			if err = json.Unmarshal([]byte(session), sessionInfo); err != nil {
				return "", err
			}
			sessionList = append(sessionList, sessionInfo)
		}
		sort.Slice(sessionList, func(i, j int) bool {
			return sessionList[i].CreatedAt > sessionList[j].CreatedAt
		})
		for i := a.MaxSessionCntPerUser - 1; i < len(sessionList); i++ {
			if err = a.Logout(ctx, ssoUserName, sessionList[i].SessionID); err != nil {
				return "", err
			}
		}
	}

	user, err := a.store.FindBySSOUsername(ctx, ssoUserName)
	if errors.Is(err, ErrUserNotFound) {
		user, err = a.store.Create(ctx, ssoUserName)
		if err != nil {
			return "", fmt.Errorf("create user: %w", err)
		}
	} else if err != nil {
		return "", fmt.Errorf("find user: %w", err)
	}
	_ = department // SSO 返回的部门不落库、不更新
	if user == nil {
		return "", errors.New("user is nil")
	}
	if user.Status != "" && user.Status != "ACTIVE" {
		return "", errors.New("用户已停用")
	}

	sessionID := uuid.New().String()
	token, err := a.jwt.GenerateJWT(ssoUserName, sessionID, ttl)
	if err != nil {
		return "", err
	}

	sessionInfo := &Session{
		SsoUserName: ssoUserName,
		UserID:      user.ID,
		SessionID:   sessionID,
		CreatedAt:   time.Now().Unix(),
		ExpiredAt:   time.Now().Add(ttl).Unix(),
	}
	sessionInfoJSON, err := json.Marshal(sessionInfo)
	if err != nil {
		return "", err
	}

	ok, err := a.rds.HsetnxCtx(ctx, a.getUserSessionsKey(ssoUserName), sessionID, string(sessionInfoJSON))
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("sessionID already exists")
	}

	if err = a.rds.ExpireCtx(ctx, a.getUserSessionsKey(ssoUserName), int(ttl.Seconds())); err != nil {
		return "", err
	}
	if err = a.rds.SetexCtx(ctx, a.getSessionKey(ssoUserName, sessionID), token, int(ttl.Seconds())); err != nil {
		return "", err
	}
	return token, nil
}

func (a *authCenter) LoginDelegated(ctx context.Context, ssoUserName string, source string, ttl time.Duration) (string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", errors.New("delegated session requires a source")
	}
	if ttl <= 0 {
		ttl = DefaultDelegatedSessionTTL
	}
	if ttl > a.ttl {
		ttl = a.ttl
	}
	user, err := a.store.FindBySSOUsername(ctx, ssoUserName)
	if err != nil {
		// 与 Login 不同：查不到就是查不到，委托入口绝不建户。
		return "", fmt.Errorf("find user: %w", err)
	}
	if user == nil {
		return "", errors.New("user is nil")
	}
	if user.Status != "" && user.Status != "ACTIVE" {
		return "", errors.New("用户已停用")
	}

	sessionID := uuid.New().String()
	token, err := a.jwt.GenerateJWT(ssoUserName, sessionID, ttl)
	if err != nil {
		return "", err
	}
	now := time.Now()
	sessionInfo := &Session{
		SsoUserName: ssoUserName,
		UserID:      user.ID,
		SessionID:   sessionID,
		CreatedAt:   now.Unix(),
		ExpiredAt:   now.Add(ttl).Unix(),
		Source:      source,
	}
	sessionInfoJSON, err := json.Marshal(sessionInfo)
	if err != nil {
		return "", err
	}
	sessionsKey := a.getUserSessionsKey(ssoUserName)
	ok, err := a.rds.HsetnxCtx(ctx, sessionsKey, sessionID, string(sessionInfoJSON))
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("sessionID already exists")
	}
	// 用户会话哈希的过期时间只许延长、不许缩短：这个哈希同时装着用户的浏览器会话，
	// 若照 Login 那样无条件 Expire(ttl)，15 分钟后会把用户的正常登录一起清掉。
	ttlSeconds := int(ttl.Seconds())
	current, err := a.rds.TtlCtx(ctx, sessionsKey)
	if err != nil {
		return "", err
	}
	// -1 表示无过期时间（比任何 ttl 都长）；只有已设过期且比本次短时才延长。
	if current >= 0 && current < ttlSeconds {
		if err = a.rds.ExpireCtx(ctx, sessionsKey, ttlSeconds); err != nil {
			return "", err
		}
	}
	if err = a.rds.SetexCtx(ctx, a.getSessionKey(ssoUserName, sessionID), token, ttlSeconds); err != nil {
		return "", err
	}
	return token, nil
}

func (a *authCenter) Logout(ctx context.Context, ssoUserName string, sessionID string) error {
	exists, err := a.rds.HexistsCtx(ctx, a.getUserSessionsKey(ssoUserName), sessionID)
	if err != nil {
		return err
	}
	if exists {
		if _, err = a.rds.HdelCtx(ctx, a.getUserSessionsKey(ssoUserName), sessionID); err != nil {
			return err
		}
	}
	tokenExists, err := a.rds.ExistsCtx(ctx, a.getSessionKey(ssoUserName, sessionID))
	if err != nil {
		return err
	}
	if tokenExists {
		if _, err = a.rds.DelCtx(ctx, a.getSessionKey(ssoUserName, sessionID)); err != nil {
			return err
		}
	}
	return nil
}

func (a *authCenter) LogoutAll(ctx context.Context, ssoUserName string) error {
	sessions, err := a.rds.HgetallCtx(ctx, a.getUserSessionsKey(ssoUserName))
	if err != nil {
		return err
	}
	for sessionID := range sessions {
		if err = a.Logout(ctx, ssoUserName, sessionID); err != nil {
			return err
		}
	}
	return nil
}

func (a *authCenter) VerifyToken(ctx context.Context, token string) (ssoUserName string, sessionID string, userID string, err error) {
	ssoUserName, sessionID, err = a.jwt.ValidateJWT(token)
	if err != nil {
		return "", "", "", err
	}
	exists, err := a.rds.HexistsCtx(ctx, a.getUserSessionsKey(ssoUserName), sessionID)
	if err != nil {
		return "", "", "", fmt.Errorf("check sessionID: %w", err)
	}
	if !exists {
		return "", "", "", errors.New("session expired")
	}

	_, err = a.rds.GetCtx(ctx, a.getSessionKey(ssoUserName, sessionID))
	switch err {
	case nil:
	case redis.Nil:
		return "", "", "", errors.New("token not exists")
	default:
		return "", "", "", fmt.Errorf("get token: %w", err)
	}

	sessionInfoJSON, err := a.rds.HgetCtx(ctx, a.getUserSessionsKey(ssoUserName), sessionID)
	if err != nil {
		return "", "", "", fmt.Errorf("get session info: %w", err)
	}
	var sessionInfo Session
	if err = json.Unmarshal([]byte(sessionInfoJSON), &sessionInfo); err != nil {
		return "", "", "", fmt.Errorf("unmarshal session: %w", err)
	}
	uid := sessionInfo.UserID
	if uid == "" {
		// backward compat if old JSON used inner_user_id as number in string form — ignore
	}

	go func() {
		updateCtx := context.Background()
		_ = a.store.TouchLastAuthAt(updateCtx, uid)
	}()

	return ssoUserName, sessionID, uid, nil
}

func (a *authCenter) RefreshSession(ctx context.Context, ssoUserName string, sessionID string) (string, bool, error) {
	sessionInfoJSON, err := a.rds.HgetCtx(ctx, a.getUserSessionsKey(ssoUserName), sessionID)
	if err != nil {
		return "", false, fmt.Errorf("get session info: %w", err)
	}
	var sessionInfo Session
	if err = json.Unmarshal([]byte(sessionInfoJSON), &sessionInfo); err != nil {
		return "", false, fmt.Errorf("unmarshal session: %w", err)
	}
	if sessionInfo.Source != "" {
		// 委托会话（LoginDelegated）不续期：它的 TTL 远短于 a.ttl，按下面的公式会被立刻续成
		// 完整会话时长，短期委托就名存实亡。到期即失效，需要时由调用方重签。
		return "", false, nil
	}
	now := time.Now()
	if sessionInfo.ExpiredAt > 0 {
		refreshAfter := time.Unix(sessionInfo.ExpiredAt, 0).Add(-a.ttl).Add(a.refreshInterval())
		if now.Before(refreshAfter) {
			return "", false, nil
		}
	}
	sessionInfo.ExpiredAt = now.Add(a.ttl).Unix()
	updated, err := json.Marshal(&sessionInfo)
	if err != nil {
		return "", false, err
	}
	token, err := a.jwt.GenerateJWT(ssoUserName, sessionID, a.ttl)
	if err != nil {
		return "", false, err
	}
	ttlSeconds := int(a.ttl.Seconds())
	if err = a.rds.HsetCtx(ctx, a.getUserSessionsKey(ssoUserName), sessionID, string(updated)); err != nil {
		return "", false, err
	}
	if err = a.rds.ExpireCtx(ctx, a.getUserSessionsKey(ssoUserName), ttlSeconds); err != nil {
		return "", false, err
	}
	if err = a.rds.SetexCtx(ctx, a.getSessionKey(ssoUserName, sessionID), token, ttlSeconds); err != nil {
		return "", false, err
	}
	return token, true, nil
}

// ErrUserNotFound is returned by AuthUserStore.FindBySSOUsername when no row exists.
var ErrUserNotFound = errors.New("user not found")
