package larknotify

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"

	"github.com/zeromicro/go-zero/core/logx"
)

// extractFeishuOpenID 从 Users.Extra JSON 中提取飞书标识符。
// 优先级：feishu_open_id → feishu_union_id；均无时返回空字符串。
// 仅解析 Extra JSON，不含 UserKey / DB ID 兜底；完整兜底请使用 ExtractUserLarkOpenID。
func extractFeishuOpenID(extra string) string {
	id, _ := extractFeishuReceiveIdentity(extra)
	return id
}

func extractFeishuReceiveIdentity(extra string) (string, string) {
	if extra == "" {
		return "", ""
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(extra), &m); err != nil {
		return "", ""
	}
	if oid, ok := m["feishu_open_id"].(string); ok && strings.TrimSpace(oid) != "" {
		return strings.TrimSpace(oid), "open_id"
	}
	if uid, ok := m["feishu_union_id"].(string); ok && strings.TrimSpace(uid) != "" {
		return strings.TrimSpace(uid), "union_id"
	}
	return "", ""
}

// ExtractUserLarkReceiveIdentity 返回飞书标识及消息 API 所需的 receive_id_type。
// 与旧方法不同，该方法不会把内部数据库 ID 当作可投递的飞书 ID。
func ExtractUserLarkReceiveIdentity(u *model.Users) (string, string) {
	if u == nil {
		return "", ""
	}
	if id, idType := extractFeishuReceiveIdentity(u.Extra); id != "" {
		return id, idType
	}
	if userID := strings.TrimSpace(u.UserKey); userID != "" {
		return userID, "user_id"
	}
	return "", ""
}

// ExtractUserLarkOpenID 提取用户的飞书标识符，用于 DM 私信发送。
// 三级兜底：Extra JSON (feishu_open_id → feishu_union_id) → UserKey → DB ID。
// 统一了原 logic.extractLarkOpenID 和 larknotify.extractFeishuOpenID 的行为差异。
func ExtractUserLarkOpenID(u *model.Users) string {
	if u == nil {
		return ""
	}
	// ① Extra JSON 中查找
	if oid := extractFeishuOpenID(u.Extra); oid != "" {
		return oid
	}
	// ② UserKey 兜底（部分系统中 UserKey 即飞书 open_id 或 user_id）
	if uk := strings.TrimSpace(u.UserKey); uk != "" {
		return uk
	}
	// ③ 最终兜底：数据库 ID（大概率会被飞书 API 拒绝，但至少有日志可查）
	return strings.TrimSpace(u.Id)
}

// SceneRequirementLifecycle 与 Nacos / aicp-local.yaml 中 LarkNotify.WebHooks 的 key 一致。
const SceneRequirementLifecycle = "RequirementLifecycle"

// 协同确认上线通知场景键，必须独立于 RequirementLifecycle。
const sendLifecycleAsyncTimeout = 25 * time.Second

// lifecyclePostSeparator 正文区块分隔线（经典模板使用）。
const lifecyclePostSeparator = "-----------------------------------------------"

func lifecyclePostSeparatorRow() []postItemJSON {
	return []postItemJSON{{Tag: "text", Text: lifecyclePostSeparator}}
}

// LifecyclePush 飞书生命周期推送模版（post 标题 + 结构化正文）。
// 新模板采用结构化展示，包含需求编号、标题、操作人、节点、状态变化、负责人、时间、关注人等信息。
type LifecyclePush struct {
	SystemDirectMessage bool     // System-authored DM to explicit recipients only.
	PostTitle           string   // 帖子基础标题（不含操作人）；发送前在协程内与操作人合并为「…，操作人：xxx」
	RequirementTitle    string   // 需求标题
	RequirementNo       string   // 需求编号
	OperatorUserID      string   // 操作人用户 ID（用于@提及）
	OperatorUsername    string   // 操作人 username（用于@提及）
	OperatorDisplayName string   // 操作人展示名（如 users.username）
	NodeName            string   // 节点名称（如"需求设计与内审"）
	PrevStatus          string   // 变更前状态（中文，如"进行中"）
	NewStatus           string   // 变更后状态（中文，如"已完成"）
	AssigneeUserID      string   // 负责人用户 ID（用于@提及）
	AssigneeDisplay     string   // 当前负责人展示名
	UpdateTime          string   // 更新时间（格式：2026-04-21 10:24:13 (GMT+8)）
	FollowerUserIDs     []string // 关注人用户 ID 列表（用于@提及）
	FollowersDisplay    string   // 关注人列表（多个用顿号分隔，为空时显示"无"）
	ActionLine          string   // 「⚡ 操作：…」；含换行时首行仅展示「⚡ 操作：」，后续每行一条
	RequirementID       string   // 用于拼看板 URL
	StatusRaw           string   // 原始状态，配合 StatusKind 映射
	StatusKind          LifecycleStatusKind
	ShowStatus          bool     // 为 false 时不展示「📍 状态」行（避免与操作行重复）
	ExtraLines          []string // 可选补充行（卡片号、任务号等），不加 emoji 前缀由调用方控制
	TemplateType        string   // 模板类型：requirement_status（新模板）或空（经典模板）
	CardTitle           string   // 卡片标题（可选，默认"🔄 需求当前状态更新通知"）
	// DMTargets 预计算的 DM 私信目标 open_id 列表（已去重）。
	// 非空时 SendLifecyclePushAsync 直接使用，不再在 goroutine 内查库；
	// 为空时回退到 goroutine 内调用 resolveDMTargets（兼容旧调用方）。
	// 推荐由 buildNotifyContext 预填充，避免 goroutine 内 DB 查询失败。
	DMTargets []string
	// DMClient 可选；非 nil 且 Ready() 时，除 Webhook 外还会通过 Lark Open API 向相关人员发私信。
	// 推荐传入 svcCtx.LarkOpenAPIClient（*larkopenapi.Client 自然满足 OpenAPIMessenger 接口）。
	DMClient OpenAPIMessenger
}

// SendLifecyclePushAsync 按统一模版异步发送 post（解析操作人、拼正文与发 HTTP 均在协程内）。
// reqCtx 仅在启动协程前读取 X-Demo-User-Id 对应的用户 id（O(1)）；usersModel 可为 nil（跳过查库）。
// Webhook 和 DM 通道独立判断开关：总开关 Enabled + 各自子开关 WebhookEnabled / DMEnabled。
func SendLifecyclePushAsync(reqCtx context.Context, cfg *config.Config, p LifecyclePush, usersModel model.UsersModel) {
	if cfg == nil {
		return
	}
	if p.SystemDirectMessage {
		if len(p.DMTargets) == 0 {
			return
		}
		local := *cfg
		disabled := false
		local.LarkNotify.WebhookEnabled = &disabled
		cfg = &local
	}
	cli := NewFromConfig(cfg)

	// 独立判断两个通道
	hasWebhook := cli.IsWebhookEnabled() && cli.WebhookForScene(SceneRequirementLifecycle) != ""
	hasDM := cli.IsDMEnabled() && p.DMClient != nil && p.DMClient.Ready()
	if !hasWebhook && !hasDM {
		return // 两个通道都不可用，跳过
	}

	postTitle := strings.TrimSpace(p.PostTitle)
	if postTitle == "" {
		return
	}
	rid := strings.TrimSpace(p.RequirementID)
	actorUID := operatorUserIDFromContext(reqCtx)
	snap := *cfg
	// 提取 DMClient 供 goroutine 使用（避免捕获外层 push 引用）
	dmClient := p.DMClient

	go func(push LifecyclePush, uid string) {
		defer func() {
			if r := recover(); r != nil {
				logx.Errorf("[larknotify] lifecycle push panic: %v", r)
			}
		}()
		workCtx, cancel := context.WithTimeout(context.Background(), sendLifecycleAsyncTimeout)
		defer cancel()

		local := push

		// ① 解析操作人展示名
		if !local.SystemDirectMessage {
			resolveOperator(&local, uid, usersModel, workCtx)
		}

		baseTitle := strings.TrimSpace(local.PostTitle)
		if op := strings.TrimSpace(local.OperatorDisplayName); op != "" {
			local.PostTitle = baseTitle + "，操作人：" + op
		} else {
			local.PostTitle = baseTitle
		}

		// ② DM 目标：优先使用调用方预计算的 DMTargets（避免 goroutine 内再查 DB）；
		//    为空时回退到 resolveDMTargets（兼容旧调用方）。
		var dmTargets []string
		if len(local.DMTargets) > 0 {
			dmTargets = local.DMTargets
		} else {
			dmTargets = resolveDMTargets(workCtx, local, usersModel)
		}

		// ③ 构建统一消息体
		prepared := buildPreparedMessage(&snap, local, rid)

		// ④ 通过 Dispatcher 并发投递 Webhook + DM
		c := NewFromConfig(&snap)
		dispatcher := &Dispatcher{cli: c, openAPICli: dmClient}
		dispatcher.Dispatch(workCtx, prepared, SceneRequirementLifecycle, dmTargets)
	}(p, actorUID)
}

func buildPushPostRows(cfg *config.Config, p LifecyclePush, requirementID string) [][]postItemJSON {
	var rows [][]postItemJSON
	boardInlinedIntoDemand := false
	if cfg != nil {
		if env := strings.TrimSpace(ResolveEnvDisplay(cfg.LarkNotify.EnvLabel, strings.TrimSpace(cfg.Mode))); env != "" {
			rows = append(rows, []postItemJSON{{Tag: "text", Text: "🌍 环境：" + env}})
		}
	}
	if t := strings.TrimSpace(p.RequirementTitle); t != "" {
		var link string
		if cfg != nil {
			link = strings.TrimSpace(RequirementBoardURL(cfg, requirementID))
		}
		if link != "" {
			low := strings.ToLower(link)
			if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") {
				rows = append(rows, []postItemJSON{
					{Tag: "text", Text: "📌 需求："},
					{Tag: "a", Text: t, Href: link},
				})
				boardInlinedIntoDemand = true
			} else {
				rows = append(rows, []postItemJSON{{Tag: "text", Text: "📌 需求：" + t}})
			}
		} else {
			rows = append(rows, []postItemJSON{{Tag: "text", Text: "📌 需求：" + t}})
		}
	}
	var nonEmptyExtras []string
	for _, ex := range p.ExtraLines {
		if s := strings.TrimSpace(ex); s != "" {
			nonEmptyExtras = append(nonEmptyExtras, s)
		}
	}
	hasAction := strings.TrimSpace(p.ActionLine) != ""
	if len(nonEmptyExtras) > 0 || hasAction {
		rows = append(rows, lifecyclePostSeparatorRow())
	}
	for _, s := range nonEmptyExtras {
		rows = append(rows, []postItemJSON{{Tag: "text", Text: s}})
	}
	if hasAction && len(nonEmptyExtras) > 0 {
		rows = append(rows, lifecyclePostSeparatorRow())
	}
	rows = appendActionPostRows(rows, p.ActionLine)
	if p.ShowStatus && strings.TrimSpace(p.StatusRaw) != "" {
		rows = append(rows, []postItemJSON{{Tag: "text", Text: "📍 状态：" + formatStatusByKind(p.StatusKind, p.StatusRaw)}})
	}
	if cfg != nil && !boardInlinedIntoDemand {
		if link := RequirementBoardURL(cfg, requirementID); link != "" {
			low := strings.ToLower(link)
			if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") {
				rows = append(rows, []postItemJSON{
					{Tag: "text", Text: "🔗 看板: "},
					{Tag: "a", Text: "点击打开 AICP 看板", Href: link},
				})
			} else {
				rows = append(rows, []postItemJSON{{Tag: "text", Text: "🔗 看板链接: " + link}})
			}
		}
	}
	return rows
}

// appendActionPostRows 渲染「⚡ 操作」。若 ActionLine 含换行，则「⚡ 操作：」单独一行，后续每行一条（如 1）2））。
func appendActionPostRows(rows [][]postItemJSON, actionLine string) [][]postItemJSON {
	a := strings.TrimSpace(actionLine)
	if a == "" {
		return rows
	}
	parts := strings.Split(a, "\n")
	norm := make([]string, 0, len(parts))
	for _, part := range parts {
		if s := strings.TrimSpace(part); s != "" {
			norm = append(norm, s)
		}
	}
	if len(norm) == 0 {
		return rows
	}
	if len(norm) == 1 {
		return append(rows, []postItemJSON{{Tag: "text", Text: "⚡ 操作：" + norm[0]}})
	}
	rows = append(rows, []postItemJSON{{Tag: "text", Text: "⚡ 操作："}})
	for _, s := range norm {
		rows = append(rows, []postItemJSON{{Tag: "text", Text: s}})
	}
	return rows
}

func buildPushFallbackPlain(cfg *config.Config, p LifecyclePush, requirementID string) string {
	var b strings.Builder
	boardInlinedIntoDemand := false
	if cfg != nil {
		if env := strings.TrimSpace(ResolveEnvDisplay(cfg.LarkNotify.EnvLabel, strings.TrimSpace(cfg.Mode))); env != "" {
			b.WriteString("【环境：")
			b.WriteString(env)
			b.WriteString("】\n\n")
		}
	}
	if t := strings.TrimSpace(p.PostTitle); t != "" {
		b.WriteString(t)
	}
	if x := strings.TrimSpace(p.RequirementTitle); x != "" {
		b.WriteString("\n\n📌 需求：")
		b.WriteString(x)
		if cfg != nil {
			if link := strings.TrimSpace(RequirementBoardURL(cfg, requirementID)); link != "" {
				b.WriteString("\n🔗 ")
				b.WriteString(link)
				boardInlinedIntoDemand = true
			}
		}
	}
	var nonEmptyExtras []string
	for _, ex := range p.ExtraLines {
		if s := strings.TrimSpace(ex); s != "" {
			nonEmptyExtras = append(nonEmptyExtras, s)
		}
	}
	hasAction := strings.TrimSpace(p.ActionLine) != ""
	if len(nonEmptyExtras) > 0 || hasAction {
		b.WriteString("\n\n")
		b.WriteString(lifecyclePostSeparator)
	}
	for _, s := range nonEmptyExtras {
		b.WriteString("\n\n")
		b.WriteString(s)
	}
	if hasAction && len(nonEmptyExtras) > 0 {
		b.WriteString("\n\n")
		b.WriteString(lifecyclePostSeparator)
	}
	if hasAction {
		b.WriteString("\n\n⚡ 操作：")
		b.WriteString(strings.TrimSpace(p.ActionLine))
	}
	if p.ShowStatus && strings.TrimSpace(p.StatusRaw) != "" {
		b.WriteString("\n\n📍 状态：")
		b.WriteString(formatStatusByKind(p.StatusKind, p.StatusRaw))
	}
	if cfg != nil && !boardInlinedIntoDemand {
		if link := RequirementBoardURL(cfg, requirementID); link != "" {
			b.WriteString("\n\n🔗 看板: ")
			b.WriteString(link)
		}
	}
	return strings.TrimSpace(b.String())
}

// resolveOperator 解析操作人展示名，写入 local.OperatorDisplayName。
// 从原 goroutine 内联逻辑提取；usersModel 或 uid 为空时静默跳过。
func resolveOperator(local *LifecyclePush, uid string, usersModel model.UsersModel, ctx context.Context) {
	if uid == "" || usersModel == nil {
		return
	}
	row, err := usersModel.FindOne(ctx, uid)
	if err != nil {
		if err == model.ErrNotFound {
			logx.Infof("[larknotify] operator user not found userId=%s", uid)
		} else {
			logx.Errorf("[larknotify] UsersModel.FindOne failed userId=%s err=%v", uid, err)
		}
		return
	}
	if row != nil {
		if u := strings.TrimSpace(row.Username); u != "" {
			local.OperatorDisplayName = u
		}
	}
}

// resolveDMTargets 收集去重后的 DM 目标 open_id 列表，覆盖所有相关人员：
// 操作人、负责人、关注人。
//
// 操作人 / 负责人：通过 DB ID 查 Users 表，从 Extra JSON 提取 feishu_open_id；
// 关注人：FollowerUserIDs 格式为 "open_id:username" 或 "open_id"，直接解析首段。
//
// usersModel 为 nil 时仍可返回关注人 open_id（无需查库）。
func resolveDMTargets(ctx context.Context, p LifecyclePush, usersModel model.UsersModel) []string {
	seen := make(map[string]bool)
	var targets []string

	addTarget := func(openID string) {
		openID = strings.TrimSpace(openID)
		if openID != "" && !seen[openID] {
			seen[openID] = true
			targets = append(targets, openID)
		}
	}

	// ① 操作人 + 负责人：区分飞书 open_id 与 DB UUID。
	//    buildNotifyContext 已将 open_id 存入 OperatorUserID/AssigneeUserID；
	//    旧调用方可能仍传 DB UUID，需查库提取 Extra.feishu_open_id。
	isLarkOpenID := func(id string) bool {
		return strings.HasPrefix(id, "ou_") || strings.HasPrefix(id, "on_")
	}
	if usersModel != nil {
		var dbIDs []string
		if id := strings.TrimSpace(p.OperatorUserID); id != "" {
			if isLarkOpenID(id) {
				addTarget(id)
			} else {
				dbIDs = append(dbIDs, id)
			}
		}
		if id := strings.TrimSpace(p.AssigneeUserID); id != "" {
			if isLarkOpenID(id) {
				addTarget(id)
			} else {
				dbIDs = append(dbIDs, id)
			}
		}
		if len(dbIDs) > 0 {
			rows, err := usersModel.FindByIDs(ctx, dbIDs)
			if err != nil {
				logx.Errorf("[larknotify] resolveDMTargets FindByIDs: %v", err)
			} else {
				for _, row := range rows {
					if row == nil {
						continue
					}
					addTarget(ExtractUserLarkOpenID(row))
				}
			}
		}
	} else {
		// usersModel 为 nil 时，若已是 open_id 格式则直接采纳
		if id := strings.TrimSpace(p.OperatorUserID); id != "" && isLarkOpenID(id) {
			addTarget(id)
		}
		if id := strings.TrimSpace(p.AssigneeUserID); id != "" && isLarkOpenID(id) {
			addTarget(id)
		}
	}

	// ② 关注人：FollowerUserIDs 格式为 "open_id:username" 或 "open_id"，解析首段即为 open_id
	for _, fid := range p.FollowerUserIDs {
		fid = strings.TrimSpace(fid)
		if fid == "" {
			continue
		}
		openID := fid
		if idx := strings.Index(fid, ":"); idx > 0 {
			openID = fid[:idx]
		}
		addTarget(openID)
	}

	if len(targets) == 0 {
		return nil
	}
	return targets
}

// buildPreparedMessage 从 LifecyclePush 构建统一消息体。
//   - requirement_status 模板：返回 interactive 卡片消息；Webhook 用 <at> 标签，DM 用纯文本 @username
//   - 其他模板：返回 post 富文本消息，Content 为 zh_cn 语言对象 JSON
func buildPreparedMessage(cfg *config.Config, p LifecyclePush, requirementID string) *PreparedMessage {
	if p.TemplateType == "requirement_created" {
		card := buildRequirementCreatedCard(cfg, p, requirementID)
		content, _ := json.Marshal(card)
		return &PreparedMessage{MsgType: "interactive", Content: string(content), DMContent: string(content)}
	}
	if p.TemplateType == "requirement_status" {
		// Webhook 卡片（含 <at> 标签）
		card := buildRequirementStatusCardFromPush(cfg, p, requirementID, false)
		cardJSON, err := json.Marshal(card)
		if err != nil {
			logx.Errorf("[larknotify] marshal card JSON failed: %v", err)
			return &PreparedMessage{
				MsgType: "text",
				Content: marshalTextContent(buildRequirementStatusFallbackPlain(cfg, p, requirementID)),
			}
		}
		// DM 卡片（纯文本 @username，避免 <at> 标签中的 DB UUID 导致 DM API 报错）
		dmCard := buildRequirementStatusCardFromPush(cfg, p, requirementID, true)
		dmCardJSON, err := json.Marshal(dmCard)
		if err != nil {
			logx.Errorf("[larknotify] marshal DM card JSON failed: %v", err)
			return &PreparedMessage{MsgType: "interactive", Content: string(cardJSON)}
		}
		return &PreparedMessage{MsgType: "interactive", Content: string(cardJSON), DMContent: string(dmCardJSON)}
	}

	// 经典模板：post 富文本
	rows := buildPushPostRows(cfg, p, requirementID)
	if len(rows) == 0 {
		rows = [][]postItemJSON{{{Tag: "text", Text: "—"}}}
	}

	zhCN := map[string]interface{}{
		"title":   p.PostTitle,
		"content": rows,
	}
	zhCNJSON, err := json.Marshal(zhCN)
	if err != nil {
		logx.Errorf("[larknotify] marshal post zh_cn JSON failed: %v", err)
		return &PreparedMessage{
			MsgType: "text",
			Content: marshalTextContent(buildPushFallbackPlain(cfg, p, requirementID)),
		}
	}
	return &PreparedMessage{MsgType: "post", Content: string(zhCNJSON), Title: p.PostTitle}
}

// marshalTextContent 将纯文本包装为 DM text 消息所需的 content JSON：{"text":"..."}
func marshalTextContent(text string) string {
	obj := map[string]string{"text": text}
	b, _ := json.Marshal(obj)
	return string(b)
}
