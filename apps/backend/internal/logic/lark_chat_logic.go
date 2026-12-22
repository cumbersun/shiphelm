package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

// LarkChatLogic 建群与绑定群（REQ-3933）。
// 关联规则：一个需求 / 项目最多绑 1 个群；一个群可以绑多个对象。
type LarkChatLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLarkChatLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LarkChatLogic {
	return &LarkChatLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

var (
	ErrLarkChatObjectType    = errors.New("objectType must be requirement or project")
	ErrLarkChatObjectMissing = errors.New("object not found")
	ErrLarkChatNoMembers     = errors.New("no member with a lark account")
	ErrLarkChatDisabled      = errors.New("lark chat is not configured")
	ErrLarkChatNotBound      = errors.New("object is not bound to any chat")
	ErrLarkChatRepairStep    = errors.New("step must be abee or tab")
)

type larkChatObject struct {
	Title string
	Route string
	// Code 只用于群内绑定、解绑提醒的第二行
	Code string
}

// larkChatBinding 库里的绑定行。
type larkChatBinding struct {
	ChatID      string
	ChatName    string
	OwnerUserID sql.NullString
	AbeeJoined  bool
	TabCreated  bool
	// BindSource auto=自动拉群，manual=绑定现有群/换绑
	BindSource string
}

// ── 对外方法 ────────────────────────────────────────────────────────────────

// Create 自动拉群：解析成员 → 定群主 → 建群 → 落绑定 → 挂标签页。
func (l *LarkChatLogic) Create(req types.CreateLarkChatReq) (*types.LarkChatResp, error) {
	objectType, objectID, err := l.normalizeObject(req.ObjectType, req.ObjectID)
	if err != nil {
		return nil, err
	}
	if err := l.ensureReady(); err != nil {
		return nil, err
	}
	existing, err := l.findBinding(objectType, objectID)
	if err != nil {
		return nil, err
	}
	// 已绑定时默认幂等返回既有群（唯一索引再兜一层）；
	// 只有显式 recreate 才解除旧关联、另建新群。
	if existing != nil && !req.Recreate {
		resp := bindingToResp(existing)
		resp.AlreadyExists = true
		return resp, nil
	}

	actorID, err := l.actorID()
	if err != nil {
		return nil, err
	}
	object, err := l.loadObject(objectType, objectID)
	if err != nil {
		return nil, err
	}
	initiator, err := l.loadCandidate(actorID)
	if err != nil {
		return nil, err
	}
	rows, err := l.loadCandidates(objectType, objectID)
	if err != nil {
		return nil, err
	}

	members, skipped := collectLarkChatMembers(rows, initiator)
	if len(members) == 0 {
		return nil, ErrLarkChatNoMembers
	}
	name := buildLarkChatName(objectType, object.Title, objectID, object.Code, req.Name)
	botIDs := resolveLarkChatBotIDs(l.svcCtx.Conf().LarkChat.AbeeAppID, l.svcCtx.Conf().LarkOpenAPI.AppID)

	created, members, owner, botIDs, err := l.createChatWithVisibilityRetry(name, botIDs, members, initiator)
	if err != nil {
		return nil, err
	}

	kept, rejected := splitLarkChatInvalidMembers(members, created.InvalidUserIDList)
	members = kept
	skipped = append(skipped, rejected...)

	// Abee 随群创建即入群；未配置 AbeeAppID 时视为未入群，前端可走 /repair 补
	abeeJoined := len(botIDs) > 0 && len(created.InvalidBotIDList) == 0

	// 群已经建出来了，绑定必须落库；失败要带 chat_id 记日志，否则群成孤儿。
	// 重建时软删旧绑定与插新绑定在同一事务里，失败整体回滚，旧关联保持不变。
	bindErr := error(nil)
	if existing != nil {
		bindErr = l.switchBinding(objectType, objectID, created.ChatID, name, actorID, larkChatBindSourceAuto, true)
	} else {
		bindErr = l.insertBinding(objectType, objectID, created.ChatID, name, ownerUserIDOf(members, owner), actorID, abeeJoined)
	}
	if bindErr != nil {
		logx.WithContext(l.ctx).Errorf("[lark-chat] binding write failed, orphan chat chat_id=%s object=%s/%s err=%v",
			created.ChatID, objectType, objectID, bindErr)
		return nil, bindErr
	}
	// 指纹口径与对账 worker 保持一致：只算对象成员，不含发起人，
	// 否则 worker 第一轮必然算出不同的指纹，白白多打一次飞书
	l.markMemberDigest(objectType, objectID, larkChatMemberDigest(userIDsOfCandidates(rows)))

	tabCreated := l.ensureTab(created.ChatID, object)
	l.setStepFlags(objectType, objectID, abeeJoined, tabCreated)
	if existing != nil && existing.ChatID != created.ChatID {
		// 重建：旧群也要知道这条关联断了；旧群本身不解散、不踢人
		l.notifyChat(existing.ChatID, objectType, object, false)
	}
	l.notifyChat(created.ChatID, objectType, object, true)

	return &types.LarkChatResp{
		ChatID:      created.ChatID,
		Name:        name,
		ChatURL:     larkChatApplink(created.ChatID),
		OwnerUserID: ownerUserIDOf(members, owner),
		MemberCount: len(members),
		BotIDs:      botIDs,
		AbeeJoined:  abeeJoined,
		TabCreated:  tabCreated,
		BindSource:  larkChatBindSourceAuto,
		Skipped:     toLarkChatSkippedTypes(skipped),
	}, nil
}

// Bind 绑定现有群：校验群存在 → 落绑定 → 补 Abee、标签页、成员。
func (l *LarkChatLogic) Bind(req types.BindLarkChatReq) (*types.LarkChatResp, error) {
	return l.bindOrRebind(req, false)
}

// Rebind 换绑：软删旧绑定 + 插新绑定放同一事务，失败整体回滚，不留双绑定。
func (l *LarkChatLogic) Rebind(req types.BindLarkChatReq) (*types.LarkChatResp, error) {
	return l.bindOrRebind(req, true)
}

func (l *LarkChatLogic) bindOrRebind(req types.BindLarkChatReq, rebind bool) (*types.LarkChatResp, error) {
	objectType, objectID, err := l.normalizeObject(req.ObjectType, req.ObjectID)
	if err != nil {
		return nil, err
	}
	chatID := strings.TrimSpace(req.ChatID)
	if chatID == "" {
		return nil, fmt.Errorf("chatId is required")
	}
	if err := l.ensureReady(); err != nil {
		return nil, err
	}
	actorID, err := l.actorID()
	if err != nil {
		return nil, err
	}

	existing, err := l.findBinding(objectType, objectID)
	if err != nil {
		return nil, err
	}
	if !rebind && existing != nil {
		// 已绑定时走幂等：同群返回既有绑定，不同群要求走换绑
		if existing.ChatID == chatID {
			resp := bindingToResp(existing)
			resp.AlreadyExists = true
			return resp, nil
		}
		return nil, fmt.Errorf("object is already bound to another chat, use rebind")
	}
	if rebind && existing == nil {
		return nil, ErrLarkChatNotBound
	}
	if rebind && existing.ChatID == chatID {
		resp := bindingToResp(existing)
		resp.AlreadyExists = true
		return resp, nil
	}

	object, err := l.loadObject(objectType, objectID)
	if err != nil {
		return nil, err
	}
	chat, err := l.svcCtx.LarkOpenAPIClient.GetChat(l.ctx, chatID)
	if err != nil {
		return nil, err
	}
	chatName := strings.TrimSpace(chat.Name)

	// 换绑也算手工绑定：原来是自动拉群的，换绑后按绑定现有群展示
	if err := l.switchBinding(objectType, objectID, chatID, chatName, actorID, larkChatBindSourceManual, rebind); err != nil {
		return nil, err
	}
	// 关联已经成立，后面几步失败都不回滚，只标记状态供单步重试
	abeeJoined := l.ensureAbee(chatID)
	tabCreated := l.ensureTab(chatID, object)
	l.setStepFlags(objectType, objectID, abeeJoined, tabCreated)

	// 通知放在补机器人之后：先让机器人进群，再往群里发消息
	if rebind && existing != nil && existing.ChatID != chatID {
		// 换绑：旧群也要知道这条关联断了
		l.notifyChat(existing.ChatID, objectType, object, false)
	}
	l.notifyChat(chatID, objectType, object, true)

	added, skipped, err := l.syncMembers(objectType, objectID, chatID, nil)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[lark-chat] member sync after bind failed chat_id=%s err=%v", chatID, err)
	}

	return &types.LarkChatResp{
		ChatID:      chatID,
		Name:        chatName,
		ChatURL:     larkChatApplink(chatID),
		MemberCount: added,
		AbeeJoined:  abeeJoined,
		TabCreated:  tabCreated,
		BindSource:  larkChatBindSourceManual,
		Skipped:     toLarkChatSkippedTypes(skipped),
	}, nil
}

// Unbind 解绑：只软删关联，不解散群、不踢人、不删标签页。
func (l *LarkChatLogic) Unbind(objectType, objectID string) error {
	normalizedType, normalizedID, err := l.normalizeObject(objectType, objectID)
	if err != nil {
		return err
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("database not configured")
	}
	binding, err := l.findBinding(normalizedType, normalizedID)
	if err != nil {
		return err
	}
	if binding == nil {
		return ErrLarkChatNotBound
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		UPDATE lark_chat_bindings SET deleted_at = now(), updated_at = now()
		WHERE object_type = ? AND object_id = ?::uuid AND deleted_at IS NULL`,
		normalizedType, normalizedID).Error; err != nil {
		return err
	}
	// 关联已断开，群还在，往群里补一条解绑提醒；Lark 未配置时跳过
	if l.svcCtx.Conf().LarkChat.Enabled && l.svcCtx.LarkOpenAPIClient != nil && l.svcCtx.LarkOpenAPIClient.Ready() {
		object, err := l.loadObject(normalizedType, normalizedID)
		if err != nil {
			logx.WithContext(l.ctx).Errorf("[lark-chat] load object for unbind notice failed object=%s/%s err=%v",
				normalizedType, normalizedID, err)
			return nil
		}
		l.notifyChat(binding.ChatID, normalizedType, object, false)
	}
	return nil
}

// Get 查询对象绑定状态。未绑定返回空结构，不报错。
func (l *LarkChatLogic) Get(objectType, objectID string) (*types.LarkChatResp, error) {
	normalizedType, normalizedID, err := l.normalizeObject(objectType, objectID)
	if err != nil {
		return nil, err
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	binding, err := l.findBinding(normalizedType, normalizedID)
	if err != nil {
		// 查询态降级成「未绑定」：还没跑迁移的环境不该让详情页每次打开都弹错误 toast。
		// 写接口不做这个降级——那边失败必须让用户看见。
		logx.WithContext(l.ctx).Errorf("[lark-chat] read binding failed, degraded to unbound object=%s/%s err=%v",
			normalizedType, normalizedID, err)
		return &types.LarkChatResp{}, nil
	}
	if binding == nil {
		return &types.LarkChatResp{}, nil
	}
	return bindingToResp(binding), nil
}

// ChatInfo 取群的实时名称与头像。失败原样抛出（机器人被踢、群解散、飞书不可用），
// 是否静默由调用方决定——前端已绑定态用它补头像，拿不到就退回默认头像。
func (l *LarkChatLogic) ChatInfo(chatID string) (*types.LarkChatInfoResp, error) {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return nil, fmt.Errorf("chatId is required")
	}
	if err := l.ensureReady(); err != nil {
		return nil, err
	}
	chat, err := l.svcCtx.LarkOpenAPIClient.GetChat(l.ctx, chatID)
	if err != nil {
		return nil, err
	}
	return &types.LarkChatInfoResp{
		ChatID: chatID,
		Name:   strings.TrimSpace(chat.Name),
		Avatar: strings.TrimSpace(chat.Avatar),
	}, nil
}

// Search 搜可绑定的群。tenant_access_token 只能搜到本应用已在的群，
// 搜不到时前端引导用户先把 Abee 拉进群。
func (l *LarkChatLogic) Search(keyword string, pageSize int) (*types.LarkChatSearchResp, error) {
	if err := l.ensureReady(); err != nil {
		return nil, err
	}
	items, err := l.svcCtx.LarkOpenAPIClient.SearchChats(l.ctx, keyword, pageSize)
	if err != nil {
		return nil, err
	}
	out := make([]types.LarkChatSearchItem, 0, len(items))
	for _, item := range items {
		out = append(out, types.LarkChatSearchItem{
			ChatID: item.ChatID, Name: item.Name, Description: item.Description, Avatar: item.Avatar,
		})
	}
	return &types.LarkChatSearchResp{Items: out}, nil
}

// Objects 反查一个群绑了哪些需求 / 项目，用于解绑、换绑前的提示。
func (l *LarkChatLogic) Objects(chatID string) (*types.LarkChatObjectsResp, error) {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return nil, fmt.Errorf("chatId is required")
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	var rows []struct {
		ObjectType string
		ObjectID   string
		Title      string
	}
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT b.object_type, b.object_id::text AS object_id,
		       COALESCE(r.title, p.name, '') AS title
		FROM lark_chat_bindings b
		LEFT JOIN requirements r ON b.object_type = 'requirement' AND r.id = b.object_id AND r.deleted_at IS NULL
		LEFT JOIN projects p     ON b.object_type = 'project'     AND p.id = b.object_id AND p.deleted_at IS NULL
		WHERE b.chat_id = ? AND b.deleted_at IS NULL
		ORDER BY b.created_at`, chatID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	items := make([]types.LarkChatObjectItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.LarkChatObjectItem{ObjectType: row.ObjectType, ObjectID: row.ObjectID, Title: row.Title})
	}
	return &types.LarkChatObjectsResp{ChatID: chatID, Items: items}, nil
}

// SyncMembers 拉人进群。UserIDs 为空表示补齐该对象当前全部成员与关注人。
func (l *LarkChatLogic) SyncMembers(req types.SyncLarkChatMembersReq) (*types.LarkChatMembersResp, error) {
	objectType, objectID, err := l.normalizeObject(req.ObjectType, req.ObjectID)
	if err != nil {
		return nil, err
	}
	if err := l.ensureReady(); err != nil {
		return nil, err
	}
	binding, err := l.findBinding(objectType, objectID)
	if err != nil {
		return nil, err
	}
	if binding == nil {
		return nil, ErrLarkChatNotBound
	}
	added, skipped, err := l.syncMembers(objectType, objectID, binding.ChatID, req.UserIDs)
	if err != nil {
		return nil, err
	}
	return &types.LarkChatMembersResp{ChatID: binding.ChatID, Added: added, Skipped: toLarkChatSkippedTypes(skipped)}, nil
}

// Repair 单步重试：abee | tab。两步本身幂等，直接重调即可。
func (l *LarkChatLogic) Repair(req types.RepairLarkChatReq) (*types.LarkChatResp, error) {
	objectType, objectID, err := l.normalizeObject(req.ObjectType, req.ObjectID)
	if err != nil {
		return nil, err
	}
	step := strings.ToLower(strings.TrimSpace(req.Step))
	if step != "abee" && step != "tab" {
		return nil, ErrLarkChatRepairStep
	}
	if err := l.ensureReady(); err != nil {
		return nil, err
	}
	binding, err := l.findBinding(objectType, objectID)
	if err != nil {
		return nil, err
	}
	if binding == nil {
		return nil, ErrLarkChatNotBound
	}

	switch step {
	case "abee":
		binding.AbeeJoined = l.ensureAbee(binding.ChatID)
	case "tab":
		object, err := l.loadObject(objectType, objectID)
		if err != nil {
			return nil, err
		}
		binding.TabCreated = l.ensureTab(binding.ChatID, object)
	}
	l.setStepFlags(objectType, objectID, binding.AbeeJoined, binding.TabCreated)
	return bindingToResp(binding), nil
}

// ── 内部实现 ────────────────────────────────────────────────────────────────

// larkChatUserIDType 固定用 user_id：线上 users.extra 的 feishu_open_id 全为空，
// 实际生效的一直是 user_key（= 飞书自定义 user_id），与现有私信通知同源。
const larkChatUserIDType = "user_id"

func (l *LarkChatLogic) normalizeObject(objectType, objectID string) (string, string, error) {
	normalizedType := strings.ToLower(strings.TrimSpace(objectType))
	normalizedID := strings.TrimSpace(objectID)
	if normalizedType != larkChatObjectRequirement && normalizedType != larkChatObjectProject {
		return "", "", ErrLarkChatObjectType
	}
	if normalizedID == "" {
		return "", "", fmt.Errorf("objectId is required")
	}
	return normalizedType, normalizedID, nil
}

func (l *LarkChatLogic) ensureReady() error {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("database not configured")
	}
	if !l.svcCtx.Conf().LarkChat.Enabled || l.svcCtx.LarkOpenAPIClient == nil || !l.svcCtx.LarkOpenAPIClient.Ready() {
		return ErrLarkChatDisabled
	}
	return nil
}

func (l *LarkChatLogic) actorID() (string, error) {
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil || strings.TrimSpace(actorID) == "" {
		return "", fmt.Errorf("current user is required")
	}
	return strings.TrimSpace(actorID), nil
}

// ensureAbee 把 Abee 补进已有群。未配置 AbeeAppID 时视为未入群。
// 已在群内的飞书直接忽略，天然幂等。
func (l *LarkChatLogic) ensureAbee(chatID string) bool {
	botIDs := resolveLarkChatBotIDs(l.svcCtx.Conf().LarkChat.AbeeAppID, l.svcCtx.Conf().LarkOpenAPI.AppID)
	if len(botIDs) == 0 {
		return false
	}
	failed, err := l.svcCtx.LarkOpenAPIClient.AddChatMembers(l.ctx, chatID, "app_id", botIDs)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[lark-chat] add abee failed chat_id=%s err=%v", chatID, err)
		return false
	}
	return len(failed) == 0
}

// notifyChat 往群里发绑定 / 解绑提醒（对齐 Meegle）。失败只记日志，不影响绑定本身。
func (l *LarkChatLogic) notifyChat(chatID, objectType string, object larkChatObject, bound bool) {
	if strings.TrimSpace(chatID) == "" {
		return
	}
	content := larkChatNoticeCard(objectType, object, l.objectURL(object.Route), bound)
	if err := l.svcCtx.LarkOpenAPIClient.SendMessage(l.ctx, chatID, "chat_id", "interactive", content); err != nil {
		logx.WithContext(l.ctx).Errorf("[lark-chat] notice failed chat_id=%s bound=%v err=%v", chatID, bound, err)
	}
}

// ensureTab 把对象链接挂到群标签页；同 URL 已存在则跳过，同样算成功。
func (l *LarkChatLogic) ensureTab(chatID string, object larkChatObject) bool {
	targetURL := l.objectURL(object.Route)
	if targetURL == "" {
		return false
	}
	if _, err := l.svcCtx.LarkOpenAPIClient.EnsureChatURLTab(l.ctx, chatID, object.Title, targetURL); err != nil {
		logx.WithContext(l.ctx).Errorf("[lark-chat] chat tab failed chat_id=%s err=%v", chatID, err)
		return false
	}
	return true
}

// syncMembers 把对象成员补进群。userIDs 为空表示全量补齐。
// 返回实际提交给飞书的人数与被跳过的人。
func (l *LarkChatLogic) syncMembers(objectType, objectID, chatID string, userIDs []string) (int, []larkChatSkipped, error) {
	rows, err := l.loadCandidates(objectType, objectID)
	if err != nil {
		return 0, nil, err
	}
	if len(userIDs) > 0 {
		wanted := make(map[string]struct{}, len(userIDs))
		for _, id := range userIDs {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				wanted[trimmed] = struct{}{}
			}
		}
		filtered := make([]larkChatCandidate, 0, len(wanted))
		for _, row := range rows {
			if _, ok := wanted[row.UserID]; ok {
				filtered = append(filtered, row)
			}
		}
		// 指定的人可能不在对象成员里（例如临时拉个人进来），单独查一次
		for id := range wanted {
			if containsCandidate(filtered, id) {
				continue
			}
			candidate, loadErr := l.loadCandidate(id)
			if loadErr != nil {
				continue
			}
			filtered = append(filtered, candidate)
		}
		rows = filtered
	}

	members, skipped := collectLarkChatMembersWithoutInitiator(rows)
	if len(members) == 0 {
		return 0, skipped, nil
	}
	result, err := l.svcCtx.LarkOpenAPIClient.AddChatMembersWithVisibilityRetry(l.ctx, chatID, larkChatUserIDType, receiveIDsOf(members))
	if err != nil {
		return 0, skipped, err
	}
	// 权限受限者只从本次邀请剔除，不向前端展示跳过提示。
	members, _ = splitLarkChatInvalidMembers(members, result.ExcludedIDs)
	kept, rejected := splitLarkChatInvalidMembers(members, result.RejectedIDs)
	skipped = append(skipped, rejected...)

	// 指纹记「尝试过的集合」：全量同步时才更新，按人拉不改指纹
	if len(userIDs) == 0 && len(result.RejectedIDs) == 0 {
		l.markMemberDigest(objectType, objectID, larkChatMemberDigest(userIDsOfCandidates(rows)))
	}
	return len(kept), skipped, nil
}

func containsCandidate(list []larkChatCandidate, userID string) bool {
	for _, item := range list {
		if item.UserID == userID {
			return true
		}
	}
	return false
}

// ── 存储 ────────────────────────────────────────────────────────────────────

func (l *LarkChatLogic) findBinding(objectType, objectID string) (*larkChatBinding, error) {
	var row larkChatBinding
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT chat_id, chat_name, owner_user_id, abee_joined, tab_created, bind_source
		FROM lark_chat_bindings
		WHERE object_type = ? AND object_id = ?::uuid AND deleted_at IS NULL
		LIMIT 1`, objectType, objectID).Scan(&row).Error
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(row.ChatID) == "" {
		return nil, nil
	}
	return &row, nil
}

func (l *LarkChatLogic) insertBinding(objectType, objectID, chatID, chatName, ownerUserID, actorID string, abeeJoined bool) error {
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		INSERT INTO lark_chat_bindings (object_type, object_id, chat_id, chat_name, owner_user_id, abee_joined, bind_source, created_by)
		VALUES (?, ?::uuid, ?, ?, ?::uuid, ?, ?, ?::uuid)`,
		objectType, objectID, chatID, chatName, nullableUUID(ownerUserID), abeeJoined, larkChatBindSourceAuto, actorID).Error
}

// switchBinding 绑定 / 换绑。换绑时软删旧绑定与插入新绑定在同一事务里，
// 失败整体回滚，既不会切断旧关联也不会留下双绑定。
func (l *LarkChatLogic) switchBinding(objectType, objectID, chatID, chatName, actorID, bindSource string, replace bool) error {
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		if replace {
			if err := tx.Exec(`
				UPDATE lark_chat_bindings SET deleted_at = now(), updated_at = now()
				WHERE object_type = ? AND object_id = ?::uuid AND deleted_at IS NULL`,
				objectType, objectID).Error; err != nil {
				return err
			}
		}
		return tx.Exec(`
			INSERT INTO lark_chat_bindings (object_type, object_id, chat_id, chat_name, bind_source, created_by)
			VALUES (?, ?::uuid, ?, ?, ?, ?::uuid)`,
			objectType, objectID, chatID, chatName, bindSource, actorID).Error
	})
}

func (l *LarkChatLogic) setStepFlags(objectType, objectID string, abeeJoined, tabCreated bool) {
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		UPDATE lark_chat_bindings SET abee_joined = ?, tab_created = ?, updated_at = now()
		WHERE object_type = ? AND object_id = ?::uuid AND deleted_at IS NULL`,
		abeeJoined, tabCreated, objectType, objectID).Error; err != nil {
		logx.WithContext(l.ctx).Errorf("[lark-chat] update step flags failed object=%s/%s err=%v", objectType, objectID, err)
	}
}

func (l *LarkChatLogic) markMemberDigest(objectType, objectID, digest string) {
	if digest == "" {
		return
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		UPDATE lark_chat_bindings SET member_sync_digest = ?, member_synced_at = now(), updated_at = now()
		WHERE object_type = ? AND object_id = ?::uuid AND deleted_at IS NULL`,
		digest, objectType, objectID).Error; err != nil {
		logx.WithContext(l.ctx).Errorf("[lark-chat] update member digest failed object=%s/%s err=%v", objectType, objectID, err)
	}
}

func (l *LarkChatLogic) loadObject(objectType, objectID string) (larkChatObject, error) {
	query := larkChatProjectObjectSQL
	route := "/project-space/projects/" + objectID
	if objectType == larkChatObjectRequirement {
		query = larkChatRequirementObjectSQL
		route = "/project-space/requirements/" + objectID
	}
	var row struct {
		Title string
		Code  string
	}
	tx := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(query, objectID).Scan(&row)
	if tx.Error != nil {
		return larkChatObject{}, tx.Error
	}
	// Scan 查不到行不会报错，这里必须自己拦：否则给一个不存在的 ID 也会建出
	// 名为「需求-{id}」的群
	if tx.RowsAffected == 0 {
		return larkChatObject{}, ErrLarkChatObjectMissing
	}
	return larkChatObject{
		Title: strings.TrimSpace(row.Title),
		Route: route,
		Code:  strings.TrimSpace(row.Code),
	}, nil
}

const larkChatRequirementObjectSQL = `
	SELECT r.title AS title, COALESCE(r.requirement_no, '') AS code
	FROM requirements r
	WHERE r.id = ?::uuid AND r.deleted_at IS NULL
	LIMIT 1`

// 编号取 project_no 拼成 PRJ-0846，与 formatProjectNo 及页面展示一致。
// 不能用 project_key —— 那是内部键（形如 001-9560BE，名字片段 + 随机哈希），
// 不是给人看的编号；project_code 线上普遍为空，也不能用。
const larkChatProjectObjectSQL = `
	SELECT p.name AS title,
	       COALESCE('PRJ-' || lpad(p.project_no::text, 4, '0'), '') AS code
	FROM projects p
	WHERE p.id = ?::uuid AND p.deleted_at IS NULL
	LIMIT 1`

type larkChatUserRow struct {
	UserID    string
	Username  string
	UserKey   string
	Extra     string
	RoleKey   sql.NullString
	IsPrimary bool
	SortOrder int64
}

func (l *LarkChatLogic) loadCandidates(objectType, objectID string) ([]larkChatCandidate, error) {
	query := larkChatProjectMembersSQL
	if objectType == larkChatObjectRequirement {
		query = larkChatRequirementMembersSQL
	}
	var rows []larkChatUserRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(query, objectID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]larkChatCandidate, 0, len(rows))
	for _, row := range rows {
		out = append(out, larkChatCandidateFromRow(row))
	}
	return out, nil
}

func (l *LarkChatLogic) loadCandidate(userID string) (larkChatCandidate, error) {
	var row larkChatUserRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id AS user_id, username, user_key, extra::text AS extra
		FROM users WHERE id = ?::uuid AND deleted_at IS NULL LIMIT 1`, userID).Scan(&row).Error
	if err != nil {
		return larkChatCandidate{}, err
	}
	if strings.TrimSpace(row.UserID) == "" {
		return larkChatCandidate{}, fmt.Errorf("user not found: %s", userID)
	}
	return larkChatCandidateFromRow(row), nil
}

// 成员与关注人（OWNER / PARTICIPANT / WATCHER）全都进群。
const larkChatRequirementMembersSQL = `
	SELECT rp.user_id AS user_id, u.username, u.user_key, u.extra::text AS extra,
	       r.role_key, rp.is_primary, rp.sort_order
	FROM requirement_participants rp
	JOIN users u ON u.id = rp.user_id AND u.deleted_at IS NULL
	LEFT JOIN roles r ON r.id = rp.role_id
	WHERE rp.requirement_id = ?::uuid AND rp.deleted_at IS NULL
	ORDER BY rp.sort_order, rp.created_at`

const larkChatProjectMembersSQL = `
	SELECT pm.user_id AS user_id, u.username, u.user_key, u.extra::text AS extra,
	       r.role_key, pm.is_primary, 0 AS sort_order
	FROM project_members pm
	JOIN users u ON u.id = pm.user_id AND u.deleted_at IS NULL
	LEFT JOIN roles r ON r.id = pm.role_id
	WHERE pm.project_id = ?::uuid AND pm.deleted_at IS NULL
	ORDER BY pm.is_primary DESC, pm.joined_at, pm.created_at`

// larkChatCandidateFromRow 取飞书成员标识。
//
// 这里只认 users.user_key，不走 larknotify.ExtractUserLarkReceiveIdentity：
// 那个函数按 extra.feishu_open_id → feishu_union_id → user_key 的优先级返回，
// 同时带出 id 类型。建群和加成员接口的 user_id_type 是整个请求级的，一次调用
// 只能用一种标识，混用会被飞书拒绝。如果照搬那个优先级又固定声明 user_id，
// 哪天有人给某个用户补上 feishu_open_id，他的 ou_xxx 就会被当成 user_id 发出去，
// 那个人从此静默入不了群（群主恰好是他时建群直接失败）。
//
// 飞书租户里的 user_id 就是 SSO 用户名（= user_key），线上通知一直这么发且有
// status=sent 的记录佐证，所以这里固定用 user_key，与 larkChatUserIDType 对齐。
// 将来要支持 open_id，得按 id 类型分组发请求，不是把这里换个取值就行。
func larkChatCandidateFromRow(row larkChatUserRow) larkChatCandidate {
	return larkChatCandidate{
		UserID:    row.UserID,
		UserName:  row.Username,
		ReceiveID: strings.TrimSpace(row.UserKey),
		RoleKey:   strings.TrimSpace(row.RoleKey.String),
		IsPrimary: row.IsPrimary,
		SortOrder: row.SortOrder,
	}
}

func (l *LarkChatLogic) objectURL(route string) string {
	base := strings.TrimRight(strings.TrimSpace(l.svcCtx.Conf().LarkNotify.BoardBaseURL), "/")
	if base == "" {
		return ""
	}
	return base + route
}

// ── 小工具 ──────────────────────────────────────────────────────────────────

func bindingToResp(b *larkChatBinding) *types.LarkChatResp {
	return &types.LarkChatResp{
		ChatID:      b.ChatID,
		Name:        b.ChatName,
		ChatURL:     larkChatApplink(b.ChatID),
		OwnerUserID: b.OwnerUserID.String,
		AbeeJoined:  b.AbeeJoined,
		TabCreated:  b.TabCreated,
		BindSource:  b.BindSource,
	}
}

func receiveIDsOf(members []larkChatCandidate) []string {
	out := make([]string, 0, len(members))
	for _, m := range members {
		out = append(out, m.ReceiveID)
	}
	return out
}

func userIDsOfCandidates(rows []larkChatCandidate) []string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.UserID)
	}
	return out
}

func ownerUserIDOf(members []larkChatCandidate, ownerReceiveID string) string {
	for _, m := range members {
		if m.ReceiveID == ownerReceiveID {
			return m.UserID
		}
	}
	return ""
}

func toLarkChatSkippedTypes(items []larkChatSkipped) []types.LarkChatSkippedUser {
	out := make([]types.LarkChatSkippedUser, 0, len(items))
	for _, item := range items {
		out = append(out, types.LarkChatSkippedUser{UserID: item.UserID, UserName: item.UserName, Reason: item.Reason})
	}
	return out
}
