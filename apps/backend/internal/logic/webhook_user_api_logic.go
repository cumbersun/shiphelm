package logic

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

// 个人推送的对外操作。
//
// 这一层做的全是"把页面语言翻译成底座语言"。
//
// 2026-09-15 产品收窄（D21–D26）：面向开发者，对标 GitLab webhook——
// 平台只管把事件推过去，过滤由消费者用代码做。于是这里去掉了 Lark 变换与
// "用途"分组，新建只要名字和地址，事件在编辑里逐条勾。
// 地址**不再脱敏**（明文返回）：地址不是秘密，签名密钥才是；
// 脱敏过的地址让编辑没法回填原值，这正是那个"点编辑地址就空了"的 bug 的根因。
//
// 范围永远是当前登录用户自己：所有方法都不接受调用方传 scope，
// 一律取 ctx 里的 user id。少一个入参，就少一条越权路径。

// ErrWebhookFeatureDisabled 个人推送总开关没打开。
var ErrWebhookFeatureDisabled = fmt.Errorf("FEATURE_DISABLED: 个人推送尚未开启")

func (l *WebhookLogic) userSubscriptionsEnabled() bool {
	return l.svcCtx.Conf().Webhook.UserSubscriptions.ResolvedEnabled()
}

func (l *WebhookLogic) requireUserSubscriptionsEnabled() error {
	if !l.userSubscriptionsEnabled() {
		return ErrWebhookFeatureDisabled
	}
	return nil
}

// ListMyWebhooks 我的推送 + 配额。
func (l *WebhookLogic) ListMyWebhooks() (*types.UserWebhookListResp, error) {
	if err := l.requireUserSubscriptionsEnabled(); err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(l.currentWebhookUserID())
	if userID == "" {
		return nil, fmt.Errorf("permission_denied: 未登录")
	}
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	items, err := repository.ListAllSubscriptions(l.ctx, repo.WebhookSubscriptionFilter{
		ScopeType: repo.WebhookScopeTypeUser,
		ScopeID:   userID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]types.UserWebhookDTO, 0, len(items))
	for _, item := range items {
		// 二次确认所有权：过滤条件已经限定了，但列表是外发数据，
		// 多这一行比"相信上游过滤对了"便宜得多。
		if strings.TrimSpace(item.ScopeID) != userID {
			continue
		}
		out = append(out, l.mapUserWebhook(item))
	}
	return &types.UserWebhookListResp{
		Items: out,
		Used:  len(out),
		Limit: l.svcCtx.Conf().Webhook.UserSubscriptions.ResolvedMaxPerUser(),
	}, nil
}

// CreateMyWebhook 新建一条 Webhook：只要名字和地址。
//
// 建出来是"0 个事件"的状态——存在但不推任何东西，用户接着去编辑里勾。
// 这么定是因为面向开发者时"推什么"是一次认真的选择，不该塞进创建流程里草草带过；
// 列表上会显示 "0 / 36" 提醒他还没勾（D22/Q6）。
func (l *WebhookLogic) CreateMyWebhook(req types.CreateUserWebhookReq) (*types.CreateUserWebhookResp, error) {
	if err := l.requireUserSubscriptionsEnabled(); err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(l.currentWebhookUserID())
	if userID == "" {
		return nil, fmt.Errorf("permission_denied: 未登录")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("请给这条 Webhook 起个名字")
	}
	target := strings.TrimSpace(req.URL)
	if err := l.validateWebhookTarget(target, "create_user", ""); err != nil {
		return nil, err
	}
	if err := validateUserWebhookURL(target); err != nil {
		return nil, err
	}

	// 签名密钥由平台生成、**一次性展示**（D8/Q2）。
	// 与 GitLab 的 Secret token 摆在同一个位置，但强一档：
	// GitLab 把口令原样放 X-Gitlab-Token 头里，只能证明"知道口令"；
	// 我们拿它对请求体做 HMAC-SHA256，连消息体没被改过也一起证明了。
	secret, err := generateWebhookSecret()
	if err != nil {
		return nil, err
	}

	rec := repo.WebhookSubscriptionRecord{
		Name:      name,
		ScopeType: repo.WebhookScopeTypeUser,
		ScopeID:   userID,
		// 输出格式按地址自动认（C′）：粘的是 Lark 群机器人地址就发 Lark 消息，
		// 否则发原始 JSON。不让用户先弄懂"什么叫输出格式"再做选择题（D22）。
		// 认出来之后界面会明说，并且可以改——不偷偷替用户做决定。
		Preset:          presetForURL(target),
		URL:             target,
		Method:          "POST",
		TimeoutSeconds:  10,
		Events:          mustJSONBytes([]string{}),
		Filters:         mustJSONBytes(map[string]any{"audience": "participant"}),
		Headers:         mustJSONBytes(map[string]string{}),
		PayloadMode:     repo.WebhookPayloadModeStandard,
		PayloadTemplate: mustJSONBytes(map[string]any{}),
		SignatureAlgo:   repo.WebhookSignatureAlgoHMACSHA256,
		SignatureHeader: "X-Codrive-Signature",
		Enabled:         true,
		CreatedBy:       userID,
		UpdatedBy:       userID,
	}
	if err := applyWebhookSecret(&rec, secret, l.svcCtx.Conf().Webhook.SecretEncryptionKey); err != nil {
		return nil, err
	}
	if err := validateWebhookRecord(rec); err != nil {
		return nil, err
	}

	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	created, err := repository.CreateUserSubscription(l.ctx, rec, l.svcCtx.Conf().Webhook.UserSubscriptions.ResolvedMaxPerUser())
	if err != nil {
		if strings.Contains(err.Error(), "limit reached") {
			return nil, fmt.Errorf("LIMIT_REACHED: 每人最多可创建 %d 个 Webhook，请删除后再创建",
				l.svcCtx.Conf().Webhook.UserSubscriptions.ResolvedMaxPerUser())
		}
		return nil, err
	}
	return &types.CreateUserWebhookResp{Webhook: l.mapUserWebhook(created), Secret: secret}, nil
}

// presetForURL 按接收地址推断输出格式。
//
// 只认官方 Lark/飞书群机器人地址；认不出一律当原始 JSON。
// 猜错格式的代价是消息发不出去，所以宁可不认——
// 用户仍然可以在编辑里手动改成 Lark 格式。
func presetForURL(rawURL string) string {
	if webhook.IsLarkBotURL(rawURL) {
		return repo.WebhookPresetLarkBot
	}
	return repo.WebhookPresetCustom
}

// userWebhookFormatOf 把内部 preset 翻成页面上的输出格式取值。
// 个人推送只有两种；将来多了别的，这里是唯一要改的地方。
func userWebhookFormatOf(preset string) string {
	if strings.TrimSpace(preset) == repo.WebhookPresetLarkBot {
		return "lark"
	}
	return "raw"
}

// presetForUserFormat 是上面那个的反向：页面选了什么，落成哪个 preset。
// 传空表示"不改"，由调用方处理。
func presetForUserFormat(format string) (string, bool) {
	switch strings.TrimSpace(strings.ToLower(format)) {
	case "":
		return "", false
	case "lark":
		return repo.WebhookPresetLarkBot, true
	case "raw":
		return repo.WebhookPresetCustom, true
	default:
		return "", false
	}
}

// validateUserWebhookURL 收件地址的基本校验。
//
// 只拦明显错的（不是 http/https、没有主机名），不做可达性探测——
// 开发者的接收端可能还没上线，建完再部署是正常顺序。
func validateUserWebhookURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("请填写接收地址")
	}
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("接收地址要是完整的 http(s) 地址，例如 https://your-system.example.com/codrive-hook")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("接收地址仅支持 http 与 https，当前为 %q", parsed.Scheme)
	}
	return nil
}

// GetMyWebhook 取我的某一条。
func (l *WebhookLogic) GetMyWebhook(id string) (*types.UserWebhookDTO, error) {
	rec, err := l.findOwnedUserSubscription(id)
	if err != nil {
		return nil, err
	}
	dto := l.mapUserWebhook(rec)
	return &dto, nil
}

// PatchMyWebhook 编辑。
func (l *WebhookLogic) PatchMyWebhook(id string, req types.PatchUserWebhookReq) (*types.UserWebhookDTO, error) {
	rec, err := l.findOwnedUserSubscription(id)
	if err != nil {
		return nil, err
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, fmt.Errorf("名字不能为空")
		}
		rec.Name = name
	}
	if req.URL != nil {
		target := strings.TrimSpace(*req.URL)
		if err := l.validateWebhookTarget(target, "update_user", id); err != nil {
			return nil, err
		}
		if err := validateUserWebhookURL(target); err != nil {
			return nil, err
		}
		// 地址换了，输出格式跟着重认一次：从自己的服务换成 Lark 群机器人时
		// 如果格式还停在原始 JSON，消息会被 Lark 拒收，而用户完全不知道为什么。
		// 下面若用户显式传了 format，以用户为准。
		if target != rec.URL {
			rec.Preset = presetForURL(target)
		}
		rec.URL = target
	}
	if req.Format != nil {
		preset, ok := presetForUserFormat(*req.Format)
		if !ok {
			return nil, fmt.Errorf("输出格式只能是 raw（原始 JSON）或 lark（Lark 群消息）")
		}
		rec.Preset = preset
	}
	if req.Events != nil {
		// 整体替换，允许传空数组——"我暂时不想收任何事件但先留着这条 Webhook" 是合法的。
		// 用 != nil 而不是 len()>0 判断，正是为了让空数组能真的清空。
		events, normErr := webhook.NormalizeEventTypes(req.Events)
		if normErr != nil {
			return nil, normErr
		}
		rec.Events = mustJSONBytes(events)
	}
	if req.Enabled != nil {
		rec.Enabled = *req.Enabled
		if *req.Enabled {
			// 用户手动启用时一并解除系统自动暂停并清零计数，
			// 否则他会看到"我明明点了启用还是不发"。
			rec.PausedBySystem = false
			rec.PausedReason = ""
			rec.ConsecutiveFailures = 0
		}
	}
	rec.UpdatedBy = strings.TrimSpace(l.currentWebhookUserID())
	if err := validateWebhookRecord(rec); err != nil {
		return nil, err
	}
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	updated, err := repository.UpdateSubscription(l.ctx, rec)
	if err != nil {
		return nil, err
	}
	dto := l.mapUserWebhook(updated)
	return &dto, nil
}

// DeleteMyWebhook 删除（硬删，连同投递记录）。
func (l *WebhookLogic) DeleteMyWebhook(id string) error {
	rec, err := l.findOwnedUserSubscription(id)
	if err != nil {
		return err
	}
	repository, err := l.repo()
	if err != nil {
		return err
	}
	return repository.DeleteUserSubscription(l.ctx, rec.ID)
}

// ResumeMyWebhook 解除自动暂停。
func (l *WebhookLogic) ResumeMyWebhook(id string) (*types.UserWebhookDTO, error) {
	rec, err := l.findOwnedUserSubscription(id)
	if err != nil {
		return nil, err
	}
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	resumed, err := repository.ResumeUserSubscription(l.ctx, rec.ID)
	if err != nil {
		return nil, err
	}
	dto := l.mapUserWebhook(resumed)
	return &dto, nil
}

// RotateMyWebhookSecret 重新生成自定义地址的签名密钥，一次性返回。
func (l *WebhookLogic) RotateMyWebhookSecret(id string) (string, error) {
	rec, err := l.findOwnedUserSubscription(id)
	if err != nil {
		return "", err
	}
	generated, err := generateWebhookSecret()
	if err != nil {
		return "", err
	}
	if err := applyWebhookSecret(&rec, generated, l.svcCtx.Conf().Webhook.SecretEncryptionKey); err != nil {
		return "", err
	}
	repository, err := l.repo()
	if err != nil {
		return "", err
	}
	if _, err := repository.UpdateSubscription(l.ctx, rec); err != nil {
		return "", err
	}
	return generated, nil
}

// UserWebhookCatalog 事件目录。前端据此渲染「事件目录」页签与编辑抽屉里的勾选项。
func (l *WebhookLogic) UserWebhookCatalog() *types.UserWebhookCatalogResp {
	catalog := webhook.EventCatalog()
	events := make([]types.UserWebhookEvent, 0, len(catalog))
	for _, event := range catalog {
		events = append(events, types.UserWebhookEvent{
			Type: event.Type, Label: event.Label, Hint: event.Hint,
			Domain: event.Domain, Action: event.Action,
		})
	}
	return &types.UserWebhookCatalogResp{Events: events}
}

// findOwnedUserSubscription 取一条并确认是当前用户自己的。
// 不是自己的一律按"找不到"处理，不回 403——否则拿 id 试探就能问出"这条存在"。
func (l *WebhookLogic) findOwnedUserSubscription(id string) (repo.WebhookSubscriptionRecord, error) {
	if err := l.requireUserSubscriptionsEnabled(); err != nil {
		return repo.WebhookSubscriptionRecord{}, err
	}
	userID := strings.TrimSpace(l.currentWebhookUserID())
	if userID == "" {
		return repo.WebhookSubscriptionRecord{}, fmt.Errorf("permission_denied: 未登录")
	}
	repository, err := l.repo()
	if err != nil {
		return repo.WebhookSubscriptionRecord{}, err
	}
	rec, err := repository.FindSubscription(l.ctx, strings.TrimSpace(id))
	if err != nil {
		return repo.WebhookSubscriptionRecord{}, err
	}
	if strings.TrimSpace(rec.ScopeType) != repo.WebhookScopeTypeUser || strings.TrimSpace(rec.ScopeID) != userID {
		return repo.WebhookSubscriptionRecord{}, fmt.Errorf("not_found: 没有这条推送")
	}
	return rec, nil
}

// generateWebhookSecret 生成 32 字节随机密钥，base64url 编码。
func generateWebhookSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成密钥失败：%w", err)
	}
	return "whsec_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

func mustJSONBytes(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		return []byte("null")
	}
	return raw
}

// pausedReasonText 自动暂停原因的人话版。
func pausedReasonText(rec repo.WebhookSubscriptionRecord) string {
	if !rec.PausedBySystem {
		return ""
	}
	if rec.PausedReason == repo.WebhookPauseReasonConsecutiveFailures {
		return fmt.Sprintf("连续 %d 次未送达，已自动暂停。修复接收地址后，请在菜单中点击「恢复」继续接收。", rec.ConsecutiveFailures)
	}
	return "已被平台暂停，修复后请在菜单中点击「恢复」。"
}

// mapUserWebhook 底座记录 → 页面上的一行。
//
// 是方法而不是自由函数，因为要算密钥后 4 位——那需要解密，而密钥只在 logic 层能解。
// **只给后 4 位，永远不给全串**（PRD A9 是硬判据）。
func (l *WebhookLogic) mapUserWebhook(rec repo.WebhookSubscriptionRecord) types.UserWebhookDTO {
	events := jsonStringSlice(rec.Events)
	labels := make([]string, 0, len(events))
	for _, event := range events {
		labels = append(labels, webhook.LabelForEvent(event))
	}
	return types.UserWebhookDTO{
		ID:                  rec.ID,
		Name:                rec.Name,
		URL:                 strings.TrimSpace(rec.URL),
		SecretTail:          l.webhookSecretTail(rec),
		Events:              events,
		EventLabels:         labels,
		EventTotal:          webhook.SupportedEventCount(),
		Format:              userWebhookFormatOf(rec.Preset),
		Enabled:             rec.Enabled,
		PausedBySystem:      rec.PausedBySystem,
		PausedReasonText:    pausedReasonText(rec),
		ConsecutiveFailures: rec.ConsecutiveFailures,
		LastDeliveryStatus:  rec.LastDeliveryStatus,
		LastDeliveredAt:     formatTime(rec.LastDeliveredAt),
		CreatedAt:           formatTime(rec.CreatedAt),
		UpdatedAt:           formatTime(rec.UpdatedAt),
	}
}

// webhookSecretTail 密钥后 4 位，没配密钥返回空串。
// 解不出来也返回空串而不是报错：页面少显示 4 个字符，不该让整个列表挂掉。
func (l *WebhookLogic) webhookSecretTail(rec repo.WebhookSubscriptionRecord) string {
	if rec.SecretRef == "" && rec.SecretCiphertext == "" {
		return ""
	}
	secret := l.resolveWebhookSecret(rec)
	if len(secret) < 4 {
		return ""
	}
	return secret[len(secret)-4:]
}

// TestMyWebhook 「发一条试试」。复用底座的 TestSubscription 走真实投递链路，
// 不另做一条"假发送"——假发送测不出签名、限流、收端格式这些真问题。
func (l *WebhookLogic) TestMyWebhook(id string) (*types.UserWebhookDeliveryDTO, error) {
	rec, err := l.findOwnedUserSubscription(id)
	if err != nil {
		return nil, err
	}
	// eventType 留空让底座挑一个该订阅确实订了的事件，
	// 否则测试消息的事件类型可能与用户勾的对不上，看着很奇怪。
	events := jsonStringSlice(rec.Events)
	eventType := ""
	if len(events) > 0 {
		eventType = events[0]
	}
	delivery, err := l.TestSubscription(rec.ID, types.TestWebhookSubscriptionReq{EventType: eventType})
	if err != nil {
		return nil, err
	}
	// 返回面向用户的那一份：测试这个动作的意义就是**立刻告诉他送没送到、没送到是为什么**，
	// 内部 DTO 里没有人话字段（只有 errorMessage、responseStatus 这类协议细节），
	// 页面拿到了也只能含糊地说一句"没送到"。
	mapped := l.mapUserDelivery(*delivery, rec.Preset, nil)
	return &mapped, nil
}

// mapUserDelivery 把内部投递记录翻成页面要的那一份。
// 列表和「发一条测试」共用，免得两处各翻一遍、字段对不上。
func (l *WebhookLogic) mapUserDelivery(item types.WebhookDeliveryDTO, preset string, event *repo.WebhookEventRecord) types.UserWebhookDeliveryDTO {
	isTest := repo.IsTestDeliveryEventID(item.EventID)
	summary := webhookObjectSummary(event)
	// 只有我们替用户做了格式变换的订阅，才有判据知道对方真的收下了。
	// 原始 JSON 是发给用户自己服务的，它的响应体语义只有它自己知道，我们不猜。
	//
	// 还要求**真的留下了对方那句话**：确认是一个关于过去的断言，而 preset 是可以改的。
	// 把一条订阅从原始 JSON 改成 Lark 消息，不能让它此前那些没判过的历史记录
	// 追溯地变成「已送达」——那正是我们要根除的谎。没有证据就只说「对方已应答」。
	confirmed := item.Status == repo.WebhookDeliverySucceeded &&
		webhook.HasBodyVerdict(preset) &&
		strings.TrimSpace(item.ResponseBodyExcerpt) != ""
	return types.UserWebhookDeliveryDTO{
		ID:                item.ID,
		EventType:         item.EventType,
		EventLabel:        webhook.LabelForEvent(item.EventType),
		Status:            item.Status,
		StatusText:        deliveryStatusText(item.Status, confirmed),
		DeliveryConfirmed: confirmed,
		ResponseExcerpt:   item.ResponseBodyExcerpt,
		ReasonText:        deliveryReasonText(item.ResponseStatus, item.ErrorMessage),
		AttemptCount:      item.AttemptCount,
		IsTest:            isTest,
		// 能不能重发由服务端算好告诉页面，两边共用 repo 里的同一条判据，
		// 免得页面自己抄一份规则、抄漏一个状态就出现"点了必然报错"的按钮。
		Replayable:           !isTest && repo.ReplayableDeliveryStatus(item.Status),
		ObjectType:           item.ObjectType,
		ObjectID:             item.ObjectID,
		ObjectNo:             summary.no,
		ObjectTitle:          summary.title,
		ObjectStatus:         summary.status,
		ObjectStatusText:     summary.statusLabel,
		ObjectStatusFrom:     summary.statusFrom,
		ObjectStatusFromText: summary.statusFromLabel,
		ChangeLines:          summary.changeLines,
		ObjectURL:            l.userWebhookObjectURL(item.ObjectType, item.ObjectID, summary.spaceID, summary.requirementID),
		CreatedAt:            item.CreatedAt,
		UpdatedAt:            item.UpdatedAt,
	}
}

// webhookObjectSummaryResult 从事件快照里抠出来的"这是哪一条"。
type webhookObjectSummaryResult struct {
	no, title, status, statusLabel, statusFrom, statusFromLabel, objectType, spaceID, requirementID string
	changeLines                                                                                     []string
}

// webhookObjectSummary 从事件快照里找编号、标题、状态。
//
// 键名是实测各对象类型的 payload 里真有的：编号 bugNo / requirementNo / taskNo / projectNo，
// 标题 title 或 name，状态 status。取不到就空着——行上少显示一项，好过显示一个编的。
// 快照里没有"变更前状态"，所以只给变更后的。
func webhookObjectSummary(event *repo.WebhookEventRecord) webhookObjectSummaryResult {
	var out webhookObjectSummaryResult
	if event == nil || len(event.Payload) == 0 {
		return out
	}
	var envelope struct {
		Scope       map[string]any `json:"scope"`
		Object      map[string]any `json:"object"`
		Payload     map[string]any `json:"payload"`
		Changes     map[string]any `json:"changes"`
		ChangeLines []string       `json:"change_lines"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		return out
	}
	str := func(m map[string]any, key string) string {
		if m == nil {
			return ""
		}
		v, _ := m[key].(string)
		return strings.TrimSpace(v)
	}
	out.objectType = str(envelope.Object, "type")
	// 增强后的信封有规范化的 object 块，优先用；老信封退回 payload 里按类型不同的键。
	out.no = str(envelope.Object, "no")
	out.title = str(envelope.Object, "title")
	out.status = str(envelope.Object, "status")
	out.statusLabel = str(envelope.Object, "status_label")
	if out.no == "" {
		for _, key := range []string{"bugNo", "requirementNo", "taskNo", "projectNo", "workItemNo"} {
			if out.no = str(envelope.Payload, key); out.no != "" {
				break
			}
		}
	}
	if out.title == "" {
		for _, key := range []string{"title", "name"} {
			if out.title = str(envelope.Payload, key); out.title != "" {
				break
			}
		}
	}
	if out.status == "" {
		out.status = str(envelope.Payload, "status")
	}
	if out.statusLabel == "" {
		out.statusLabel = webhookStatusLabel(out.objectType, out.status)
	}
	if change, ok := envelope.Changes["status"].(map[string]any); ok {
		out.statusFrom = str(change, "from")
		out.statusFromLabel = str(change, "from_label")
		if out.statusFromLabel == "" {
			out.statusFromLabel = webhookStatusLabel(out.objectType, out.statusFrom)
		}
	}
	out.spaceID = str(envelope.Scope, "spaceId")
	out.requirementID = str(envelope.Scope, "requirementId")
	out.changeLines = envelope.ChangeLines
	return out
}

// userWebhookObjectURL 拼一个点得开的详情页地址。
//
// 路径沿用平台既有约定：需求 /project-space/requirements/{id}、Bug /project-space/bugs/{id}，
// 都带 ?spaceId=。工作项/节点/任务/产物没有独立详情页，回落到它归属的需求。
// WebBaseURL 没配就返回空——相对路径贴在页面上点不开。
func (l *WebhookLogic) userWebhookObjectURL(objectType, objectID, spaceID, requirementID string) string {
	base := ""
	if l != nil && l.svcCtx != nil {
		base = strings.TrimRight(strings.TrimSpace(l.svcCtx.Conf().Webhook.UserSubscriptions.WebBaseURL), "/")
	}
	if base == "" {
		return ""
	}
	path := ""
	switch strings.TrimSpace(objectType) {
	case "bug":
		if id := strings.TrimSpace(objectID); id != "" {
			path = "/project-space/bugs/" + url.PathEscape(id)
		}
	case "requirement":
		if id := strings.TrimSpace(objectID); id != "" {
			path = "/project-space/requirements/" + url.PathEscape(id)
		}
	case "project":
		if id := strings.TrimSpace(objectID); id != "" {
			path = "/project-space/projects/" + url.PathEscape(id)
		}
	default:
		if id := strings.TrimSpace(requirementID); id != "" {
			path = "/project-space/requirements/" + url.PathEscape(id)
		}
	}
	if path == "" {
		return ""
	}
	if spaceID = strings.TrimSpace(spaceID); spaceID != "" {
		path += "?spaceId=" + url.QueryEscape(spaceID)
	}
	return base + path
}

// GetMyWebhookDelivery 单条投递的完整证据：我们发了什么、对方回了什么、每次尝试。
// 排查时要的全部材料在这一个接口里；列表不带大 payload。
func (l *WebhookLogic) GetMyWebhookDelivery(subscriptionID, deliveryID string) (*types.UserWebhookDeliveryDetailDTO, error) {
	rec, err := l.findOwnedUserSubscription(subscriptionID)
	if err != nil {
		return nil, err
	}
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	delivery, err := repository.FindDelivery(l.ctx, strings.TrimSpace(deliveryID))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(delivery.SubscriptionID) != rec.ID {
		return nil, fmt.Errorf("not_found: 这条投递记录不属于该推送")
	}
	var event *repo.WebhookEventRecord
	if !repo.IsTestDeliveryEventID(delivery.EventID) {
		if ev, findErr := repository.FindEventByEventID(l.ctx, delivery.EventID); findErr == nil && ev.EventID != "" {
			event = &ev
		}
	}
	attempts, err := repository.ListDeliveryAttempts(l.ctx, delivery.ID)
	if err != nil {
		return nil, err
	}
	base := l.mapUserDelivery(mapWebhookDelivery(delivery), rec.Preset, event)
	// X-Codrive-Timestamp 是发送那一刻取的秒级时间戳，没有单独落库；
	// 每次尝试的 started_at 就是紧挨着它的同一时刻（同一函数里先后两行），秒级下相等。
	// 用最后一次尝试推出来，而不是给收件方看一个占位符——占位符验不了签。
	timestampHeader := "<秒级时间戳>"
	if len(attempts) > 0 {
		last := attempts[len(attempts)-1]
		if !last.StartedAt.IsZero() {
			timestampHeader = strconv.FormatInt(last.StartedAt.Unix(), 10)
		}
	}
	detail := &types.UserWebhookDeliveryDetailDTO{
		UserWebhookDeliveryDTO: base,
		RequestBody:            delivery.RequestBodyExcerpt,
		// 只给能公开的头。签名值是用密钥算的，不给；给头名让接收端知道去哪个头验签。
		RequestHeaders: map[string]string{
			"Content-Type":          "application/json",
			"User-Agent":            "Codrive-Webhook/1",
			"X-Codrive-Delivery-Id": delivery.ID,
			"X-Codrive-Event":       delivery.EventType,
			"X-Codrive-Event-Id":    delivery.EventID,
			"X-Codrive-Timestamp":   timestampHeader,
			firstNonEmpty(strings.TrimSpace(rec.SignatureHeader), "X-Codrive-Signature"): "sha256=<对 时间戳.报文体 的 HMAC，不展示>",
		},
		ResponseStatus: delivery.ResponseStatus,
		ResponseBody:   delivery.ResponseBodyExcerpt,
		Attempts:       make([]types.UserWebhookDeliveryAttemptDTO, 0, len(attempts)),
	}
	for _, a := range attempts {
		detail.Attempts = append(detail.Attempts, types.UserWebhookDeliveryAttemptDTO{
			AttemptNo:      a.AttemptNo,
			StartedAt:      formatTime(a.StartedAt),
			FinishedAt:     formatTimePtr(a.FinishedAt),
			ResponseStatus: a.ResponseStatus,
			ReasonText:     deliveryReasonText(a.ResponseStatus, a.ErrorMessage),
		})
	}
	return detail, nil
}

func formatTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return formatTime(*t)
}

// ListMyWebhookDeliveries 投递记录：最近 N 条（D8/Q3，默认 50）。
func (l *WebhookLogic) ListMyWebhookDeliveries(id string) (*types.UserWebhookDeliveryListResp, error) {
	rec, err := l.findOwnedUserSubscription(id)
	if err != nil {
		return nil, err
	}
	resp, err := l.ListDeliveries(types.WebhookDeliveryListReq{
		SubscriptionID: rec.ID,
		Page:           1,
		PageSize:       l.svcCtx.Conf().Webhook.UserSubscriptions.ResolvedDeliveryHistoryLimit(),
	})
	if err != nil {
		return nil, err
	}
	// 一次把这批投递对应的事件取回来——行上要显示"推的是哪一条"（编号/标题/状态），
	// 这些只在事件快照里有。测试件没有真事件，查不到就空着。
	eventIDs := make([]string, 0, len(resp.Items))
	for _, item := range resp.Items {
		if !repo.IsTestDeliveryEventID(item.EventID) {
			eventIDs = append(eventIDs, item.EventID)
		}
	}
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	events, err := repository.FindEventsByEventIDs(l.ctx, eventIDs)
	if err != nil {
		return nil, err
	}
	items := make([]types.UserWebhookDeliveryDTO, 0, len(resp.Items))
	for _, item := range resp.Items {
		var event *repo.WebhookEventRecord
		if ev, ok := events[item.EventID]; ok {
			event = &ev
		}
		items = append(items, l.mapUserDelivery(item, rec.Preset, event))
	}
	return &types.UserWebhookDeliveryListResp{Items: items}, nil
}

// ReplayMyWebhookDelivery 重发某一条。先确认这条投递确实属于自己的推送。
func (l *WebhookLogic) ReplayMyWebhookDelivery(subscriptionID, deliveryID string) error {
	rec, err := l.findOwnedUserSubscription(subscriptionID)
	if err != nil {
		return err
	}
	repository, err := l.repo()
	if err != nil {
		return err
	}
	delivery, err := repository.FindDelivery(l.ctx, strings.TrimSpace(deliveryID))
	if err != nil {
		return err
	}
	if strings.TrimSpace(delivery.SubscriptionID) != rec.ID {
		return fmt.Errorf("not_found: 这条投递记录不属于该推送")
	}
	_, err = repository.ReplayDelivery(l.ctx, delivery.ID)
	return err
}

// deliveryReasonText 把投递失败的原因翻成人话。
//
// 底层给的是 Go 的传输层错误或对方的 HTTP 状态码，例如
//
//	Post "http://…": dial tcp 127.0.0.1:9: connect: connection refused
//
// 这种东西对写代码的人也未必一眼看懂，对别人更是天书，而**看懂原因正是投递记录
// 这一页存在的意义**——看不懂就只能来问我们。所以按最常见的几类翻成一句人话，
// 并在括号里保留原文，方便真要排查时对照。
//
// 翻不出来的原样返回：宁可显示一句技术原文，也不能编一个似是而非的说法。
func deliveryReasonText(responseStatus int, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	lowered := strings.ToLower(raw)
	humanized := ""
	switch {
	case strings.Contains(lowered, "connection refused"):
		humanized = "连接被拒绝：目标端口没有服务在监听，请确认服务已启动且地址、端口正确"
	case strings.Contains(lowered, "no such host"), strings.Contains(lowered, "dns"):
		humanized = "域名解析失败：请确认地址拼写正确，且该域名可从平台侧解析"
	case strings.Contains(lowered, "timeout"), strings.Contains(lowered, "deadline exceeded"):
		humanized = "响应超时：接收端须在 10 秒内返回，耗时逻辑请先响应再异步处理"
	case strings.Contains(lowered, "certificate"), strings.Contains(lowered, "tls"), strings.Contains(lowered, "x509"):
		humanized = "HTTPS 证书校验失败：请确认证书未过期且与域名匹配"
	case strings.Contains(lowered, "connection reset"), strings.Contains(lowered, "broken pipe"), strings.Contains(lowered, "eof"):
		humanized = "连接被对方中断：接收端可能异常退出或主动断开"
	case responseStatus == 401 || responseStatus == 403:
		humanized = "对方拒收（" + fmt.Sprint(responseStatus) + "）：接收端要求鉴权，请检查验签逻辑"
	case responseStatus == 404:
		humanized = "地址不存在（404）：请确认路径正确且路由已上线"
	case responseStatus == 429:
		humanized = "请求过于频繁（429）：平台将稍后自动重试"
	case responseStatus >= 500:
		humanized = "对方服务错误（" + fmt.Sprint(responseStatus) + "）：平台将稍后自动重试"
	case responseStatus >= 400:
		humanized = "对方拒收（" + fmt.Sprint(responseStatus) + "）"
	}
	if humanized == "" {
		return truncateDeliveryReason(raw)
	}
	return humanized + "（原始信息：" + truncateDeliveryReason(raw) + "）"
}

// truncateDeliveryReason 把原始信息截到能放进一行的长度。
//
// 对方返回非 2xx 时，底层存的是**对方响应体的原文**（见 sendWebhook），
// 那可能是一整页 HTML，最多 64KB。原样铺在投递记录里会把页面撑爆，
// 真正有用的线索基本都在开头，所以留头部、其余省略。
// 按 rune 截，避免把一个汉字劈成两半变乱码。
func truncateDeliveryReason(raw string) string {
	const maxRunes = 200
	runes := []rune(raw)
	if len(runes) <= maxRunes {
		return raw
	}
	return string(runes[:maxRunes]) + "…（后续省略）"
}

// deliveryStatusText 投递结果的人话说法。
// deliveryStatusText 投递结果的人话说法。
//
// confirmed 决定成功那一档怎么说：我们**确认**对方收下了才叫「已送达」；
// 只知道对方回了 2xx 的，如实说「对方已应答」。把 2xx 说成已送达，
// 正是 21 条"其实一条都没进群"的假成功的由来。
func deliveryStatusText(status string, confirmed bool) string {
	switch strings.TrimSpace(status) {
	case repo.WebhookDeliverySucceeded:
		if confirmed {
			return "已送达"
		}
		return "对方已应答（2xx）"
	case repo.WebhookDeliveryPending:
		return "排队中"
	case repo.WebhookDeliverySending:
		return "正在发送"
	case repo.WebhookDeliveryRetryWait:
		return "未送达，稍后自动重试"
	case repo.WebhookDeliveryFailedFinal:
		return "投递失败（已停止重试）"
	default:
		return status
	}
}
