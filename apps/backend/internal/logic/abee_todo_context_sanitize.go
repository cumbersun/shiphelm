package logic

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"github.com/zeromicro/go-zero/core/logx"
)

type abeeTodoContextCheck struct {
	appContext, forwarded, readOnly, opaque bool
	created, updated                        time.Time
}

// checkAbeeTodoContextMessage 是单条话题背景的判定条件，BuildAbeeTodoEvidence（严格，不合格即报错）
// 与 sanitizeAbeeTodoContext（剔除不合格条目）共用，保证两边规则一致。
func checkAbeeTodoContextMessage(input AbeeTodoEvidenceInput, message larkopenapi.ChatMessage, duplicate bool,
	forwardNodes map[string]larkopenapi.ChatMessage, hasResources bool,
) (abeeTodoContextCheck, error) {
	var c abeeTodoContextCheck
	id := strings.TrimSpace(message.MessageID)
	c.appContext = message.Sender.SenderType == "app" && message.MsgType == "interactive" && message.ChatID == input.ChatID
	if c.appContext {
		referenced := false
		for _, source := range input.Messages {
			if source.Sender.SenderType == "user" && (source.RootID == id || source.ParentID == id) {
				referenced = true
				break
			}
		}
		c.appContext = referenced
	}
	if id == "" || message.Deleted || (message.Sender.SenderType != "user" && !c.appContext) || strings.TrimSpace(message.Sender.ID) == "" || duplicate {
		return c, fmt.Errorf("Abee TODO context has invalid source identity")
	}
	c.forwarded = message.UpperMessageID != ""
	if c.forwarded {
		seen := map[string]bool{id: true}
		upper := message.UpperMessageID
		for {
			parent, exists := forwardNodes[upper]
			if !exists || seen[upper] || parent.MsgType != "merge_forward" {
				return c, fmt.Errorf("Abee TODO forwarded context has no trusted envelope")
			}
			seen[upper] = true
			if parent.UpperMessageID == "" {
				if parent.ChatID != input.ChatID {
					return c, fmt.Errorf("Abee TODO forwarded context has foreign envelope")
				}
				break
			}
			upper = parent.UpperMessageID
		}
	} else if message.ChatID != input.ChatID {
		return c, fmt.Errorf("Abee TODO context belongs to another chat")
	}
	created, err := parseAbeeMessageTime(message.CreateTime)
	c.created = created
	c.readOnly = input.ReadOnlySourceIDs[id] && !c.forwarded && !c.appContext
	if err != nil || (!c.forwarded && !c.appContext && !c.readOnly && !created.Before(input.WindowStart)) || ((c.forwarded || c.appContext || c.readOnly) && !created.Before(input.WindowEnd)) {
		return c, fmt.Errorf("Abee TODO context must predate recognition window")
	}
	if message.UpdateTime != "" {
		c.updated, err = parseAbeeMessageTime(message.UpdateTime)
		limit := input.WindowStart
		if c.forwarded || c.appContext || c.readOnly {
			limit = input.WindowEnd
		}
		if err != nil || c.updated.Before(created) || !c.updated.Before(limit) {
			return c, fmt.Errorf("Abee TODO context changed within or after recognition window")
		}
	}
	var body any
	if err := json.Unmarshal([]byte(message.Body.Content), &body); err != nil {
		return c, fmt.Errorf("Abee TODO context has unreadable content")
	}
	c.opaque = input.UnavailableContextIDs[id] != ""
	if c.opaque && (!abeeTodoOpaqueMaterial(message, input.UnavailableContextIDs[id]) || c.appContext || c.forwarded) {
		return c, fmt.Errorf("Abee TODO unavailable context has invalid material identity")
	}
	if !c.appContext && !c.opaque && abeeTodoNeedsResourceRead(message.MsgType, body) && !hasResources {
		return c, fmt.Errorf("Abee TODO context %s has an unread resource", id)
	}
	return c, nil
}

// sanitizeAbeeTodoContext 剔除不合格的话题背景（被编辑、已删除、普通机器人消息、来路不明的转发等），
// 连同它们的附件与标记一起去掉。背景只帮助理解，不能因为一条背景让整个群的待办窗口永久卡住。
// 可执行的消息（input.Messages）不在此处理，仍由严格检查把关。不修改调用方的切片与映射。
func sanitizeAbeeTodoContext(input AbeeTodoEvidenceInput) (AbeeTodoEvidenceInput, []string) {
	if len(input.ContextMessages) == 0 {
		return input, nil
	}
	var dropped []string
	sourceIDs := map[string]bool{}
	for _, m := range input.Messages {
		sourceIDs[strings.TrimSpace(m.MessageID)] = true
	}
	hasResources := map[string]bool{}
	for _, r := range input.Resources {
		hasResources[r.SourceMessageID] = true
	}
	context := append([]larkopenapi.ChatMessage(nil), input.ContextMessages...)
	// 转发链依赖其他背景条目作外层信封：剔除一条后要重新判定，直到稳定。
	for {
		forwardNodes := map[string]larkopenapi.ChatMessage{}
		for _, m := range input.Messages {
			forwardNodes[m.MessageID] = m
		}
		for _, m := range context {
			if m.MessageID != "" && !sourceIDs[m.MessageID] {
				forwardNodes[m.MessageID] = m
			}
		}
		seen := map[string]bool{}
		kept := make([]larkopenapi.ChatMessage, 0, len(context))
		var round []string
		for _, m := range context {
			id := strings.TrimSpace(m.MessageID)
			if _, err := checkAbeeTodoContextMessage(input, m, sourceIDs[id] || seen[id], forwardNodes, hasResources[id]); err != nil {
				round = append(round, id+":"+err.Error())
				continue
			}
			seen[id] = true
			kept = append(kept, m)
		}
		if len(round) == 0 {
			break
		}
		dropped = append(dropped, round...)
		context = kept
	}
	if len(dropped) == 0 {
		return input, nil
	}
	keptIDs := map[string]bool{}
	for id := range sourceIDs {
		keptIDs[id] = true
	}
	for _, m := range context {
		keptIDs[m.MessageID] = true
	}
	input.ContextMessages = context
	resources := make([]AbeeTodoResource, 0, len(input.Resources))
	for _, r := range input.Resources {
		if keptIDs[r.SourceMessageID] {
			resources = append(resources, r)
		}
	}
	input.Resources = resources
	if input.UnavailableContextIDs != nil {
		unavailable := map[string]string{}
		for id, code := range input.UnavailableContextIDs {
			if keptIDs[id] {
				unavailable[id] = code
			}
		}
		input.UnavailableContextIDs = unavailable
	}
	if input.ReadOnlySourceIDs != nil {
		readOnly := map[string]bool{}
		for id, v := range input.ReadOnlySourceIDs {
			if keptIDs[id] {
				readOnly[id] = v
			}
		}
		input.ReadOnlySourceIDs = readOnly
	}
	return input, dropped
}

func logAbeeTodoDroppedContext(chatID string, dropped []string) {
	if len(dropped) > 0 {
		logx.Infof("[abee-todo] context dropped instead of failing the window: chat=%s count=%d items=%s", chatID, len(dropped), strings.Join(dropped, " | "))
	}
}
