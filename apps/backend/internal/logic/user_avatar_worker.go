package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

func StartUserAvatarWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || svcCtx.UsersModel == nil || svcCtx.LarkAvatarClient == nil || !avatarWorkerEnabled(svcCtx.Conf().AvatarSync) {
		return
	}
	interval := avatarSyncInterval(svcCtx.Conf().AvatarSync.IntervalSeconds, 10*time.Minute)
	initialDelay := avatarSyncInterval(svcCtx.Conf().AvatarSync.InitialDelaySeconds, 0)
	batchSize := svcCtx.Conf().AvatarSync.BatchSize
	if batchSize <= 0 || batchSize > 200 {
		batchSize = 50
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		if initialDelay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(initialDelay):
			}
		}
		run := func() {
			if err := syncUserAvatarsOnce(ctx, svcCtx, batchSize); err != nil {
				logx.Errorf("[avatar-sync] run failed: %v", err)
			}
		}
		run()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}

func syncUserAvatarsOnce(ctx context.Context, svcCtx *svc.ServiceContext, batchSize int) error {
	rows, err := svcCtx.UsersModel.FindAvatarSyncCandidates(ctx, batchSize)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	emails := make([]string, 0, len(rows))
	userByEmail := make(map[string]*model.Users, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		email := userKeyToAvatarEmail(row.UserKey)
		if email == "" {
			continue
		}
		emails = append(emails, email)
		userByEmail[email] = row
	}
	if len(emails) == 0 {
		return nil
	}
	avatars, err := svcCtx.LarkAvatarClient.QueryAvatarByEmails(ctx, emails)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, email := range emails {
		user := userByEmail[email]
		if user == nil {
			continue
		}
		avatarURL := strings.TrimSpace(avatars[email])
		user.AvatarURL = sql.NullString{String: avatarURL, Valid: avatarURL != ""}
		extra, err := mergeAvatarSyncExtra(user.Extra, avatarSyncExtra{SyncStatus: "ok", LastSyncedAt: now, Message: ""})
		if err != nil {
			return err
		}
		user.Extra = extra
		if err := svcCtx.UsersModel.Update(ctx, user); err != nil {
			return err
		}
	}
	return nil
}

type avatarSyncExtra struct {
	SyncStatus   string `json:"sync_status,omitempty"`
	LastSyncedAt string `json:"last_synced_at,omitempty"`
	Message      string `json:"message,omitempty"`
}

func mergeAvatarSyncExtra(raw string, st avatarSyncExtra) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "{}"
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return "", fmt.Errorf("decode users.extra: %w", err)
	}
	root["lark_avatar"] = map[string]any{
		"sync_status":    strings.TrimSpace(st.SyncStatus),
		"last_synced_at": strings.TrimSpace(st.LastSyncedAt),
		"message":        strings.TrimSpace(st.Message),
	}
	b, err := json.Marshal(root)
	if err != nil {
		return "", fmt.Errorf("encode users.extra: %w", err)
	}
	return string(b), nil
}

func userKeyToAvatarEmail(userKey string) string {
	userKey = strings.ToLower(strings.TrimSpace(userKey))
	if userKey == "" {
		return ""
	}
	if strings.Contains(userKey, "@") {
		return userKey
	}
	return userKey + "@gate.me"
}

func ScheduleUserAvatarSync(ctx context.Context, svcCtx *svc.ServiceContext, userKey string) error {
	userKey = strings.TrimSpace(userKey)
	if userKey == "" {
		return fmt.Errorf("user_key is required")
	}
	if svcCtx == nil || svcCtx.UsersModel == nil {
		return fmt.Errorf("users model not configured")
	}
	if svcCtx.LarkAvatarClient == nil || !svcCtx.LarkAvatarClient.Ready() {
		return nil
	}
	go func() {
		bg, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if err := syncUserAvatarByUserKey(bg, svcCtx, userKey); err != nil {
			logx.Errorf("[avatar-sync] login-triggered sync failed user_key=%s err=%v", userKey, err)
		}
	}()
	return nil
}

func syncUserAvatarByUserKey(ctx context.Context, svcCtx *svc.ServiceContext, userKey string) error {
	if svcCtx == nil || svcCtx.UsersModel == nil || svcCtx.LarkAvatarClient == nil {
		return fmt.Errorf("avatar sync dependencies not configured")
	}
	user, err := svcCtx.UsersModel.FindOneByUserKey(ctx, userKey)
	if err != nil {
		return err
	}
	email := userKeyToAvatarEmail(user.UserKey)
	if email == "" {
		return nil
	}
	avatars, err := svcCtx.LarkAvatarClient.QueryAvatarByEmails(ctx, []string{email})
	if err != nil {
		return err
	}
	avatarURL := strings.TrimSpace(avatars[email])
	user.AvatarURL = sql.NullString{String: avatarURL, Valid: avatarURL != ""}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	extra, err := mergeAvatarSyncExtra(user.Extra, avatarSyncExtra{SyncStatus: "ok", LastSyncedAt: now, Message: ""})
	if err != nil {
		return err
	}
	user.Extra = extra
	return svcCtx.UsersModel.Update(ctx, user)
}

func avatarWorkerEnabled(conf config.AvatarSyncConf) bool {
	if conf.Enabled != nil && !*conf.Enabled {
		return false
	}
	if conf.WorkerEnabled == nil {
		return true
	}
	return *conf.WorkerEnabled
}

func avatarSyncInterval(seconds int, fallback time.Duration) time.Duration {
	if seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}
