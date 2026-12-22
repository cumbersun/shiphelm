// Package userprofile 提供与 HTTP 解耦的用户档案能力：
//
//	查询：
//	 - GetByUserKey — 先查 users.user_key；若不存在则同步 ensure + runSyncWithResolvedRoles 落库后再返回；返回体含 user_roles 联查得到的 RoleList（role_key、role_name 等）。
//	 - GetOrInitByUserKey — 查不到则插入占位用户，新建时可异步触发仅资料同步；返回体同样含 RoleList。
//	写入（异步）：
//	 - ScheduleSyncFromLark — 按显式 roleIds 写回 users 并重绑 user_roles。
//	 - ScheduleSyncFromLarkWithResolvedRoles — ensure 用户 → 拉飞书 → 按展示名解析 role id → 落库。
//
// 飞书网关配置见 Stores.Config.LarkUserDetail（Nacos / 本地 YAML）；Stores 由调用方从 ServiceContext 等组装。
// 角色解析规则见 RolesModel.FindActiveRoleIDsResolvedByDisplayName（整串 + 分段匹配 role_key/name，大小写不敏感）。
package userprofile

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/logx"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkuserdetail"
)

// 同步状态（写入 users.extra.lark_profile.sync_status）。
const (
	SyncPending  = "pending"
	SyncSyncing  = "syncing"
	SyncOK       = "ok"
	SyncError    = "error"
	SyncDisabled = "disabled"
)

// LarkProfileExtra JSON 片段结构（嵌于 users.extra）。
type LarkProfileExtra struct {
	SyncStatus string `json:"sync_status"`
	Message    string `json:"message,omitempty"`
}

// RoleListItem 平台 user_roles 联查 roles 的一条记录（供 API/调用方展示）。
type RoleListItem struct {
	RoleID   string `json:"roleId"`
	RoleKey  string `json:"roleKey"`
	RoleName string `json:"roleName"`
}

// UserProfileResult 查询类方法（GetByUserKey / GetOrInitByUserKey）的返回值。
type UserProfileResult struct {
	User       *model.Users
	SyncStatus string
	WasCreated bool
	RoleList   []RoleListItem `json:"roleList"`
}

// Provider 依赖 Stores 中的 Model 与 Config，可每请求或进程级复用同一实例。
type Provider struct {
	st   *Stores
	lark *larkuserdetail.Client
}

// NewProvider 构建 Provider；Lark 客户端由配置派生，未配置时 Ready() 为 false。
func NewProvider(st *Stores) *Provider {
	if st == nil {
		return &Provider{}
	}
	ld := st.Config.LarkUserDetail
	sec := ld.TimeoutSeconds
	if sec <= 0 {
		sec = 15
	}
	cli := larkuserdetail.NewClient(larkuserdetail.Config{
		BaseURL:         strings.TrimSpace(ld.BaseURL),
		Token:           strings.TrimSpace(ld.Token),
		SignatureSecret: strings.TrimSpace(ld.SignatureSecret),
		Timeout:         time.Duration(sec) * time.Second,
	})
	return &Provider{st: st, lark: cli}
}

func (p *Provider) roleListForUser(ctx context.Context, userID string) ([]RoleListItem, error) {
	if p.st == nil || p.st.UserRolesModel == nil || strings.TrimSpace(userID) == "" {
		return []RoleListItem{}, nil
	}
	rows, err := p.st.UserRolesModel.FindActiveRoleListByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("user_roles role list: %w", err)
	}
	out := make([]RoleListItem, 0, len(rows))
	for i := range rows {
		out = append(out, RoleListItem{
			RoleID:   rows[i].RoleID,
			RoleKey:  rows[i].RoleKey,
			RoleName: rows[i].RoleName,
		})
	}
	return out, nil
}

func (p *Provider) profileResult(ctx context.Context, u *model.Users, wasCreated bool) (*UserProfileResult, error) {
	if u == nil {
		return nil, fmt.Errorf("user is nil")
	}
	roles, err := p.roleListForUser(ctx, u.Id)
	if err != nil {
		return nil, err
	}
	return &UserProfileResult{
		User:       u,
		SyncStatus: readSyncStatus(u.Extra),
		WasCreated: wasCreated,
		RoleList:   roles,
	}, nil
}

// ensureUserByUserKey 保证 users 存在对应 user_key；返回用户行、是否本次新建（不触发异步飞书）。
func (p *Provider) ensureUserByUserKey(ctx context.Context, userKey string) (*model.Users, bool, error) {
	userKey = strings.TrimSpace(userKey)
	if userKey == "" {
		return nil, false, fmt.Errorf("user_key is required")
	}
	if p.st == nil || p.st.UsersModel == nil {
		return nil, false, fmt.Errorf("users model not configured")
	}

	row, err := p.st.UsersModel.FindOneByUserKey(ctx, userKey)
	if err == nil {
		return row, false, nil
	}
	if !model.IsNotFound(err) {
		return nil, false, err
	}

	stubName := truncateRunes(userKey, 64)
	extra, err := mergeLarkProfileExtra("{}", LarkProfileExtra{SyncStatus: SyncPending, Message: "placeholder created"})
	if err != nil {
		return nil, false, err
	}
	u := &model.Users{
		Id:          uuid.New().String(),
		UserKey:     userKey,
		Username:    stubName,
		Department:  sql.NullString{},
		Status:      "ACTIVE",
		LastLoginAt: sql.NullTime{},
		CreatedBy:   sql.NullString{},
		UpdatedBy:   sql.NullString{},
		DeletedAt:   sql.NullTime{},
		Extra:       extra,
	}
	if _, err := p.st.UsersModel.Insert(ctx, u); err != nil {
		if isUniqueViolation(err) {
			row2, err2 := p.st.UsersModel.FindOneByUserKey(ctx, userKey)
			if err2 != nil {
				return nil, false, err2
			}
			return row2, false, nil
		}
		return nil, false, err
	}
	return u, true, nil
}

// GetOrInitByUserKey 按 user_key 查询 users；不存在则创建 ACTIVE 占位行（username 优先用 user_key，超长截断），
// 并在新建后异步触发一次飞书同步（不写角色）。已存在则仅返回当前行与 extra 中的同步状态。
func (p *Provider) GetOrInitByUserKey(ctx context.Context, userKey string) (*UserProfileResult, error) {
	userKey = strings.TrimSpace(userKey)
	if userKey == "" {
		return nil, fmt.Errorf("user_key is required")
	}
	if p.st == nil || p.st.UsersModel == nil {
		return nil, fmt.Errorf("users model not configured")
	}

	u, created, err := p.ensureUserByUserKey(ctx, userKey)
	if err != nil {
		return nil, err
	}
	if created {
		p.runDetached(userKey, nil)
	}
	return p.profileResult(ctx, u, created)
}

// GetByUserKey 查询 users.user_key。已存在则立即返回；不存在时在本方法内同步完成：
// ensureUserByUserKey → runSyncWithResolvedRoles（与 ScheduleSyncFromLarkWithResolvedRoles 同一套落库逻辑，非 goroutine），
// 成功后再查库返回。runSync 失败时返回 error（不写成功路径的返回体）。
func (p *Provider) GetByUserKey(ctx context.Context, userKey string) (*UserProfileResult, error) {
	userKey = strings.TrimSpace(userKey)
	if userKey == "" {
		return nil, fmt.Errorf("user_key is required")
	}
	if p.st == nil || p.st.UsersModel == nil {
		return nil, fmt.Errorf("users model not configured")
	}
	row, err := p.st.UsersModel.FindOneByUserKey(ctx, userKey)
	if err == nil {
		go func() {
			bgCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			_, err := p.EnsureAndSyncResolved(bgCtx, userKey)
			if err != nil {
				logx.WithContext(bgCtx).Errorf("[userprofile] async sync failed: %v", err)
				return
			}
			if err != nil {
				return
			}
		}()
		return p.profileResult(ctx, row, false)
	}
	if !model.IsNotFound(err) {
		return nil, err
	}

	created, err := p.EnsureAndSyncResolved(ctx, userKey)
	if err != nil {
		return nil, err
	}
	row2, err := p.st.UsersModel.FindOneByUserKey(ctx, userKey)
	if err != nil {
		return nil, err
	}
	return p.profileResult(ctx, row2, created)
}

// ScheduleSyncFromLark 异步从飞书拉取姓名/部门写回 users，并在 roleIDs 非空时用 user_roles 全量替换当前用户的激活绑定。
// 仅校验入参后立即返回；落地错误只打日志。调用方应保证 user_key 对应用户已存在（可先 GetOrInitByUserKey）。
func (p *Provider) ScheduleSyncFromLark(ctx context.Context, userKey string, roleIDs []string) error {
	userKey = strings.TrimSpace(userKey)
	if userKey == "" {
		return fmt.Errorf("user_key is required")
	}
	if p.st == nil || p.st.UsersModel == nil {
		return fmt.Errorf("users model not configured")
	}
	roleIDs = dedupeNonEmptyStrings(roleIDs)
	for _, id := range roleIDs {
		if _, err := uuid.Parse(strings.TrimSpace(id)); err != nil {
			return fmt.Errorf("invalid role id: %s", id)
		}
	}
	p.runDetached(userKey, append([]string(nil), roleIDs...))
	return nil
}

// ensureAndSyncResolved 与 ScheduleSyncFromLarkWithResolvedRoles / GetByUserKey（未命中分支）共用：ensure 用户行 → runSyncWithResolvedRoles。
func (p *Provider) EnsureAndSyncResolved(ctx context.Context, userKey string) (createdStub bool, err error) {
	_, createdStub, err = p.ensureUserByUserKey(ctx, userKey)
	if err != nil {
		return false, err
	}
	err = p.runSyncWithResolvedRoles(ctx, userKey)
	return createdStub, err
}

// ScheduleSyncFromLarkWithResolvedRoles 异步完成：ensure 用户行 → 拉飞书 → 用 zhCnName 等展示名在 roles 表解析 role id → 写 users 与 user_roles。
// 调用方只需传 user_key；无需再传 roleIDs。入参校验失败时同步返回 error，业务失败在后台打日志。
func (p *Provider) ScheduleSyncFromLarkWithResolvedRoles(ctx context.Context, userKey string) error {
	userKey = strings.TrimSpace(userKey)
	if userKey == "" {
		return fmt.Errorf("user_key is required")
	}
	if p.st == nil || p.st.UsersModel == nil {
		return fmt.Errorf("users model not configured")
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logx.Errorf("[userprofile] sync resolved panic user_key=%s: %v", userKey, r)
			}
		}()
		bg, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if _, err := p.EnsureAndSyncResolved(bg, userKey); err != nil {
			logx.Errorf("[userprofile] sync resolved failed user_key=%s err=%v", userKey, err)
		}
	}()
	return nil
}

func (p *Provider) runDetached(userKey string, roleIDs []string) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logx.Errorf("[userprofile] sync panic user_key=%s: %v", userKey, r)
			}
		}()
		bg, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if err := p.runSync(bg, userKey, roleIDs); err != nil {
			logx.Errorf("[userprofile] sync failed user_key=%s err=%v", userKey, err)
		}
	}()
}

func (p *Provider) runSync(ctx context.Context, userKey string, roleIDs []string) error {
	if p.st == nil || p.st.UsersModel == nil {
		return fmt.Errorf("users model not configured")
	}
	user, data, err := p.loadUserAndFetchLark(ctx, userKey)
	if err != nil {
		return err
	}
	if data == nil {
		return nil
	}
	return p.applyLarkUserProfile(ctx, user, userKey, data, roleIDs)
}

func (p *Provider) runSyncWithResolvedRoles(ctx context.Context, userKey string) error {
	if p.st == nil || p.st.UsersModel == nil {
		return fmt.Errorf("users model not configured")
	}
	user, data, err := p.loadUserAndFetchLark(ctx, userKey)
	if err != nil {
		return err
	}
	if data == nil {
		return nil
	}
	display := pickDisplayName(data, userKey)
	roleIDs, err := p.resolveRoleIDsFromDisplayName(ctx, display)
	if err != nil {
		return err
	}
	return p.applyLarkUserProfile(ctx, user, userKey, data, roleIDs)
}

func (p *Provider) loadUserAndFetchLark(ctx context.Context, userKey string) (*model.Users, *larkuserdetail.UserData, error) {
	user, err := p.st.UsersModel.FindOneByUserKey(ctx, userKey)
	if err != nil {
		return nil, nil, fmt.Errorf("find user: %w", err)
	}

	if p.lark == nil || !p.lark.Ready() {
		ex, mErr := mergeLarkProfileExtra(user.Extra, LarkProfileExtra{SyncStatus: SyncDisabled, Message: "lark user detail not configured"})
		if mErr != nil {
			return nil, nil, mErr
		}
		user.Extra = ex
		if err := p.st.UsersModel.Update(ctx, user); err != nil {
			return nil, nil, err
		}
		return user, nil, nil
	}

	ex, err := mergeLarkProfileExtra(user.Extra, LarkProfileExtra{SyncStatus: SyncSyncing, Message: ""})
	if err == nil {
		user.Extra = ex
		if err := p.st.UsersModel.Update(ctx, user); err != nil {
			logx.WithContext(ctx).Errorf("[userprofile] mark syncing failed user_key=%s err=%v", userKey, err)
		}
	}

	data, err := p.lark.GetUserDetail(ctx, userKey)
	if err != nil {
		return nil, nil, p.failUserExtra(ctx, user, fmt.Sprintf("lark request: %v", err))
	}
	if data == nil {
		return nil, nil, p.failUserExtra(ctx, user, "lark user not found (data null)")
	}
	return user, data, nil
}

// dedupeNonEmptyStrings 对 role id 等列表去重并保持首次出现顺序（避免同一同步里重复 role_id 触发无谓的唯一冲突重试）。
func dedupeNonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func (p *Provider) resolveRoleIDsFromDisplayName(ctx context.Context, displayName string) ([]string, error) {
	if p.st == nil || p.st.RolesModel == nil {
		return nil, nil
	}
	return p.st.RolesModel.FindActiveRoleIDsResolvedByDisplayName(ctx, displayName)
}

func (p *Provider) applyLarkUserProfile(ctx context.Context, user *model.Users, userKey string, data *larkuserdetail.UserData, roleIDs []string) error {
	display := pickDisplayName(data, userKey)
	display = truncateRunes(display, 64)
	dept := flattenPrimaryDeptPath(data)

	conflict, err := p.usernameTakenByOther(ctx, user.Id, display)
	if err != nil {
		return err
	}
	syncMsg := ""
	if conflict {
		syncMsg = "username unchanged due to unique conflict"
	} else {
		user.Username = display
	}

	if dept != "" {
		user.Department = sql.NullString{String: dept, Valid: true}
	}

	ex3, err := mergeLarkProfileExtra(user.Extra, LarkProfileExtra{SyncStatus: SyncOK, Message: syncMsg})
	if err != nil {
		return err
	}
	user.Extra = ex3

	if err := p.st.UsersModel.Update(ctx, user); err != nil {
		return err
	}

	if p.st.UserRolesModel == nil {
		return nil
	}
	if err := p.syncUserRolesFromDesiredList(ctx, user.Id, roleIDs); err != nil {
		return err
	}
	return nil
}

// syncUserRolesFromDesiredList replaces the user's active role bindings with the last resolved Lark role.
// An empty resolution clears active bindings.
func (p *Provider) syncUserRolesFromDesiredList(ctx context.Context, userID string, desiredRoleIDs []string) error {
	if p.st.UserRolesModel == nil {
		return nil
	}
	roleID := lastResolvedRoleID(desiredRoleIDs)
	if err := p.st.UserRolesModel.ReplaceActiveRoleByUserID(ctx, userID, roleID); err != nil {
		return fmt.Errorf("user_roles replace role=%s: %w", roleID, err)
	}
	return nil
}

func lastResolvedRoleID(roleIDs []string) string {
	roleIDs = dedupeNonEmptyStrings(roleIDs)
	if len(roleIDs) == 0 {
		return ""
	}
	return roleIDs[len(roleIDs)-1]
}

func (p *Provider) failUserExtra(ctx context.Context, user *model.Users, msg string) error {
	ex, err := mergeLarkProfileExtra(user.Extra, LarkProfileExtra{SyncStatus: SyncError, Message: msg})
	if err != nil {
		return err
	}
	user.Extra = ex
	if err := p.st.UsersModel.Update(ctx, user); err != nil {
		return err
	}
	return errors.New(msg)
}

func (p *Provider) usernameTakenByOther(ctx context.Context, selfID, candidate string) (bool, error) {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return false, nil
	}
	other, err := p.st.UsersModel.FindOneByUsername(ctx, candidate)
	if model.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return other.Id != selfID, nil
}

func pickDisplayName(data *larkuserdetail.UserData, fallback string) string {
	if data == nil {
		return fallback
	}
	if s := strings.TrimSpace(data.ZhCnName); s != "" {
		return s
	}
	if s := strings.TrimSpace(data.EnUsName); s != "" {
		return s
	}
	return fallback
}

func flattenPrimaryDeptPath(data *larkuserdetail.UserData) string {
	if data == nil || len(data.DeptPaths) == 0 || len(data.DeptPaths[0]) == 0 {
		return ""
	}
	path := data.DeptPaths[0]
	names := make([]string, 0, len(path))
	for i := range path {
		n := path[i]
		if t := strings.TrimSpace(n.Name); t != "" {
			names = append(names, t)
		}
	}
	return strings.Join(names, " / ")
}

func readSyncStatus(extraJSON string) string {
	extraJSON = strings.TrimSpace(extraJSON)
	if extraJSON == "" {
		return SyncOK
	}
	var root struct {
		Lark *LarkProfileExtra `json:"lark_profile"`
	}
	if err := json.Unmarshal([]byte(extraJSON), &root); err != nil || root.Lark == nil {
		return SyncOK
	}
	if root.Lark.SyncStatus == "" {
		return SyncOK
	}
	return root.Lark.SyncStatus
}

func mergeLarkProfileExtra(raw string, st LarkProfileExtra) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "{}"
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		root = map[string]json.RawMessage{}
	}
	lp, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	root["lark_profile"] = lp
	b, err := json.Marshal(root)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	rs := []rune(s)
	return string(rs[:max])
}

func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		return pqErr.Code == "23505"
	}
	return strings.Contains(err.Error(), "23505")
}
