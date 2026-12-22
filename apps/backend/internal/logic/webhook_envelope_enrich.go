package logic

import (
	"encoding/json"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/repo"
)

// 个人推送信封的增强（2026-09-15，对标 GitLab webhook payload 之后补的）。
//
// nexus_outbox 给我们的信封是对象快照的原样透传：编号在 bugNo / requirementNo / taskNo，
// 标题在 title 或 name，状态是枚举原值，没有 URL，没有"变更前"，actor.name 有时是空的。
// 消费者要按对象类型逐个特判，写 Lark 消息要自己翻中文，看到 status_changed 却不知道从哪变来。
//
// GitLab 的做法是每条 payload 都带规范化的 object_attributes（含 url、state）和 changes 块
// （每个字段 previous/current）。我们在**扇出组信封时**补齐同样的东西——信封是我们自己组的，
// 这一处改对，发给消费者的 JSON、Lark 群消息、投递记录三处就都对了：
//
//	object:  { type, id, no, title, status, status_label, url }        —— 规范化，不用按类型特判
//	changes: { status: { from, to, from_label, to_label } }            —— 只在 *.status_changed 且能查到上一条时出现
//	actor:   { ..., name }                                             —— 空的就按 id 回填
//	links:   { requirement: { id, type, url }, ... }                   —— 补 url
//
// 增强失败一律回落到原信封：宁可少一块，不能因为锦上添花把推送弄丢。

// webhookStatusLabel 用平台自己的状态定义翻中文，不再手抄样本。
//
// 之前 Lark 变换里那张表是照最近 7 天 outbox 里出现过的值抄的，`reopened` / `suspended`
// 没出现过就没进表，于是群里一会儿"进行中"一会儿"reopened"。真源是 queryengine/enums
// 的静态枚举（与页面筛选、/api/query/options 同源），工作项/节点/任务用已有的标签函数。
// 认不出的返回空串，调用方原样透出原值——不编。
func webhookStatusLabel(objectType, value string) string {
	return WebhookStatusLabel(objectType, value)
}

// WebhookStatusLabel 导出给 pkg/webhook 在启动时注入（那个包不能反向依赖 logic）。
func WebhookStatusLabel(objectType, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	// *.deleted 事件的快照统一写 status=deleted，不属于任何对象的枚举
	if strings.EqualFold(value, "deleted") {
		return "已删除"
	}
	switch strings.TrimSpace(objectType) {
	case "requirement", "bug", "project":
		if fields, ok := enums.StaticFieldOptions[strings.TrimSpace(objectType)]; ok {
			if options, ok := fields["status"]; ok {
				for _, option := range options {
					if strings.EqualFold(option.Value, value) {
						return option.DisplayName
					}
				}
			}
		}
		return ""
	case "work_item", "task":
		return agentWorkItemStatusLabel(value)
	case "node":
		return agentNodeStatusLabel(value)
	default:
		return ""
	}
}

// webhookEventCarriesChanges 哪些事件值得算"改了什么"。created/deleted/comment 没有"前后"可比。
func webhookEventCarriesChanges(eventType string) bool {
	t := strings.TrimSpace(eventType)
	return strings.HasSuffix(t, ".updated") || strings.HasSuffix(t, ".status_changed") || strings.HasSuffix(t, ".members_changed") || strings.HasSuffix(t, ".completed")
}

// enrichedObject 从快照里抠出来的"这是哪一条"，键名是实测各对象类型真有的。
type enrichedObject struct {
	No, Title, Status, SpaceID, RequirementID string
}

func extractEnrichedObject(payload, scope map[string]any) enrichedObject {
	str := func(m map[string]any, key string) string {
		if m == nil {
			return ""
		}
		v, _ := m[key].(string)
		return strings.TrimSpace(v)
	}
	var out enrichedObject
	for _, key := range []string{"bugNo", "requirementNo", "taskNo", "projectNo", "workItemNo"} {
		if out.No = str(payload, key); out.No != "" {
			break
		}
	}
	for _, key := range []string{"title", "name"} {
		if out.Title = str(payload, key); out.Title != "" {
			break
		}
	}
	out.Status = str(payload, "status")
	out.SpaceID = str(scope, "spaceId")
	out.RequirementID = str(scope, "requirementId")
	return out
}

// enrichUserFanoutEnvelope 返回增强后的信封；任何一步失败都返回原信封。
func (l *WebhookLogic) enrichUserFanoutEnvelope(row repo.NexusOutboxRow) json.RawMessage {
	payload, _ := l.enrichUserFanoutEnvelopeWithChanges(row)
	return payload
}

// enrichUserFanoutEnvelopeWithChanges 除信封外把算出的 changes 也交出来——
// 扇出要用它判"谁被移出了"（见 removedPeopleIDs），不用再解一遍 JSON。
func (l *WebhookLogic) enrichUserFanoutEnvelopeWithChanges(row repo.NexusOutboxRow) (json.RawMessage, map[string]webhookChange) {
	if len(row.Payload) == 0 {
		return row.Payload, nil
	}
	var envelope map[string]any
	if err := json.Unmarshal(row.Payload, &envelope); err != nil || envelope == nil {
		return row.Payload, nil
	}
	var computed map[string]webhookChange
	asMap := func(key string) map[string]any {
		m, _ := envelope[key].(map[string]any)
		if m == nil {
			m = map[string]any{}
			envelope[key] = m
		}
		return m
	}
	payload, _ := envelope["payload"].(map[string]any)
	scope, _ := envelope["scope"].(map[string]any)
	object := asMap("object")
	objectType, objectID := fanoutObjectOf(row)
	if t, _ := object["type"].(string); strings.TrimSpace(t) != "" {
		objectType = strings.TrimSpace(t)
	}
	if id, _ := object["id"].(string); strings.TrimSpace(id) != "" {
		objectID = strings.TrimSpace(id)
	}

	// ① 规范化的 object 块
	summary := extractEnrichedObject(payload, scope)
	if object["type"] == nil || object["type"] == "" {
		object["type"] = objectType
	}
	if object["id"] == nil || object["id"] == "" {
		object["id"] = objectID
	}
	if summary.No != "" {
		object["no"] = summary.No
	}
	if summary.Title != "" {
		object["title"] = summary.Title
	}
	if summary.Status != "" {
		object["status"] = summary.Status
		if label := webhookStatusLabel(objectType, summary.Status); label != "" {
			object["status_label"] = label
		}
	}
	// ①b 附属对象（评论 / 关联关系 / 素材关联）本身没有编号和标题，没人认得出
	//     "comment cf13ffb2" 是哪条需求下的。补上所属主对象的编号/标题，链接也指向主对象——
	//     2026-09-15 实测 bug.comment_changed 的链接指到了需求页而不是 Bug 页。
	parentType, parentID := webhookParentOf(envelope["links"])
	if summary.No == "" && summary.Title == "" && parentType != "" {
		if no, title, ok := l.lookupWebhookHeadline(parentType, parentID); ok {
			if no != "" {
				object["no"] = no
			}
			if title != "" {
				object["title"] = title
			}
			object["parent"] = map[string]any{"type": parentType, "id": parentID, "no": no, "title": title}
		}
	}
	urlType, urlID := objectType, objectID
	if parentType != "" && objectType != "bug" && objectType != "requirement" {
		urlType, urlID = parentType, parentID
	}
	url := l.userWebhookObjectURL(urlType, urlID, summary.SpaceID, summary.RequirementID)
	if url == "" {
		// 工作项/任务/节点：scope 里没 requirementId 时沿归属链找（task.created 实测就没有）
		if ownerType, ownerID := l.webhookOwnerChain(objectType, objectID, envelope["links"]); ownerType != "" {
			url = l.userWebhookObjectURL(ownerType, ownerID, summary.SpaceID, "")
		}
	}
	if url != "" {
		object["url"] = url
	}
	if lines := webhookAuxiliaryChangeLines(row.EventType, payload); len(lines) > 0 {
		envelope["change_lines"] = lines
	}

	// ② changes：只对"改了什么"这类事件算（updated / status_changed / members_changed），
	//    拿上一条快照按字段性质分类比较；查不到上一条或没差异就不写——不编。
	if webhookEventCarriesChanges(row.EventType) && payload != nil {
		if repository, err := l.repo(); err == nil {
			if prevRaw, ok, err := repository.FindPreviousObjectSnapshot(l.ctx, objectType, objectID, row.ID); err == nil && ok {
				var before map[string]any
				if json.Unmarshal(prevRaw, &before) == nil {
					if changes := buildWebhookChanges(objectType, before, payload); len(changes) > 0 {
						computed = changes
						envelope["changes"] = changes
						envelope["change_lines"] = renderWebhookChangeLines(changes)
					}
				}
			}
		}
	}

	// ③ actor.name 空的按 id 回填——实测 MCP 触发的事件 actor.name 是空串。
	if actor, ok := envelope["actor"].(map[string]any); ok {
		name, _ := actor["name"].(string)
		id, _ := actor["id"].(string)
		if strings.TrimSpace(name) == "" && strings.TrimSpace(id) != "" && l.svcCtx != nil && l.svcCtx.UsersModel != nil {
			if user, err := l.svcCtx.UsersModel.FindOne(l.ctx, strings.TrimSpace(id)); err == nil && user != nil && strings.TrimSpace(user.Username) != "" {
				actor["name"] = user.Username
			}
		}
	}

	// ④ links 补 url：消费者拿到关联对象不用再自己拼地址。
	if links, ok := envelope["links"].(map[string]any); ok {
		for key, raw := range links {
			link, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			id, _ := link["id"].(string)
			linkType, _ := link["type"].(string)
			switch {
			case key == "requirement" || linkType == "ticket" || linkType == "requirement":
				if u := l.userWebhookObjectURL("requirement", id, summary.SpaceID, ""); u != "" {
					link["url"] = u
				}
			case key == "bug" || linkType == "bug":
				if u := l.userWebhookObjectURL("bug", id, summary.SpaceID, ""); u != "" {
					link["url"] = u
				}
			}
		}
	}

	out, err := json.Marshal(envelope)
	if err != nil {
		return row.Payload, computed
	}
	return out, computed
}

// removedPeopleIDs 从 changes 里挑出"被移出"的人：经办人/负责人/发现人被换掉的那个，
// 关注人/成员里被删掉的那些。
//
// 为什么要单独算：相关人员判定看的是**改完之后**的对象，被移出的人已经不在名单上，
// 按现状永远收不到"你被移出了"这一条——2026-09-15 实测 bug.updated 就是这样静默丢的。
// 对标 GitLab：成员被移除时本人会收到通知。移出前 TA 本来就是相关人员，
// 这一条不会把事件泄露给无关的人。
func removedPeopleIDs(changes map[string]webhookChange) []string {
	if len(changes) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	out := []string{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, change := range changes {
		switch change.Kind {
		case "person":
			if from, ok := change.From.(personRef); ok {
				add(from.ID)
			} else if from, ok := change.From.(string); ok {
				add(from)
			}
		case "people":
			for _, person := range change.Removed {
				add(person.ID)
			}
		}
	}
	return out
}

// webhookParentOf 从 links 里找"这条附属对象挂在谁下面"：先 Bug 后需求。
func webhookParentOf(rawLinks any) (string, string) {
	links, _ := rawLinks.(map[string]any)
	if links == nil {
		return "", ""
	}
	for _, key := range []string{"bug", "requirement"} {
		link, _ := links[key].(map[string]any)
		if link == nil {
			continue
		}
		if id, _ := link["id"].(string); strings.TrimSpace(id) != "" {
			return key, strings.TrimSpace(id)
		}
	}
	return "", ""
}

// lookupWebhookHeadline 查主对象的编号和标题（只查这两列，扇出一批里每个对象查一次）。
func (l *WebhookLogic) lookupWebhookHeadline(objectType, objectID string) (no, title string, ok bool) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || strings.TrimSpace(objectID) == "" {
		return "", "", false
	}
	var row struct {
		No    string `gorm:"column:no"`
		Title string `gorm:"column:title"`
	}
	var err error
	switch objectType {
	case "bug":
		err = l.svcCtx.DefaultDB.WithContext(l.ctx).Table("bugs").Select("bug_no AS no, title").Where("id = ?", objectID).Limit(1).Scan(&row).Error
	case "requirement":
		err = l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements").Select("requirement_no AS no, title").Where("id = ?", objectID).Limit(1).Scan(&row).Error
	default:
		return "", "", false
	}
	if err != nil || (row.No == "" && row.Title == "") {
		return "", "", false
	}
	return strings.TrimSpace(row.No), strings.TrimSpace(row.Title), true
}

// webhookOwnerChain 沿归属链找到工作项/任务/节点/产物最终挂在哪条需求或 Bug 下，
// 与相关人员判定用的是同一条链（resolveOwner）。任务直属工作项时先跳到工作项。
func (l *WebhookLogic) webhookOwnerChain(objectType, objectID string, rawLinks any) (string, string) {
	if l == nil || l.svcCtx == nil {
		return "", ""
	}
	resolver := NewWebhookAudienceResolver(l.ctx, l.svcCtx)
	currentType, currentID := strings.TrimSpace(objectType), strings.TrimSpace(objectID)
	for hop := 0; hop < 3 && currentType != "" && currentID != ""; hop++ {
		switch currentType {
		case "requirement", "bug":
			return currentType, currentID
		}
		owner := resolver.resolveOwner(l.ctx, currentType, currentID)
		if owner.objectID == "" {
			if links, _ := rawLinks.(map[string]any); links != nil && currentType == "task" {
				if link, _ := links["workItem"].(map[string]any); link != nil {
					if id, _ := link["id"].(string); strings.TrimSpace(id) != "" {
						currentType, currentID = "work_item", strings.TrimSpace(id)
						rawLinks = nil
						continue
					}
				}
			}
			return "", ""
		}
		currentType, currentID = owner.objectType, owner.objectID
	}
	return "", ""
}
