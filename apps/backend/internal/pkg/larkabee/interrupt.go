package larkabee

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Lark 没有卡片交互，澄清与写前确认都投影成纯文本，用户再次 @ 机器人续行。
// 协议与网页悬浮窗完全一致（apps/frontend/src/utils/limenInterrupt.ts）：
// 澄清用 "Q: …/A: …" 回填，写前确认把原始 confirm_token 原样带回并要求同参数重调。
// 这里只做投影，不新增任何后端确认接口，也不绕过 agent-mcp 的 CONFIRM_REQUIRED 门禁。

const (
	askUserInputTool = "ask_user_input"
	// userDismissMessage 与 limenInterrupt.ts 的 USER_DISMISS_CARD_MESSAGE 逐字一致。
	userDismissMessage = "[User dismissed — do not proceed, wait for next instruction]"
	// confirmRequiredCode 是 agent-mcp 拦下未确认写操作时的错误码。
	confirmRequiredCode = "CONFIRM_REQUIRED"
	maxQuestions        = 4
	maxOptions          = 6
)

// PendingInterruptKind 区分两种待用户处理状态。
type PendingInterruptKind string

const (
	PendingClarification PendingInterruptKind = "clarification"
	PendingConfirmation  PendingInterruptKind = "confirmation"
)

// ClarificationQuestion 是澄清卡里的一问。
type ClarificationQuestion struct {
	Question string
	Options  []string
}

// ConfirmationTicket 是一笔被写前确认门禁拦下的写操作。
type ConfirmationTicket struct {
	Tool         string
	ConfirmToken string
	Summary      string
	ExpiresAt    string
}

// PendingInterrupt 是一轮 run 结束后仍在等用户回应的状态。
// 一轮里可能同时拦下多笔写操作（如「两个子任务都改派」），每笔一张票，确认时要一并带回。
type PendingInterrupt struct {
	Kind          PendingInterruptKind
	Questions     []ClarificationQuestion
	Confirmations []ConfirmationTicket
}

// detectPendingInterrupt 扫描消息尾部，找出「已发出、尚未被后续 human 闭合」的待处理状态。
// 扫描思路移植自 limenInterrupt.ts 的 getPendingClarificationCard / getPendingWriteConfirmation。
func detectPendingInterrupt(messages []map[string]any) *PendingInterrupt {
	if confirmation := pendingConfirmation(messages); confirmation != nil {
		return confirmation
	}
	return pendingClarification(messages)
}

// pendingConfirmation 收集本轮（最后一条 human 之后）全部尚未用掉的确认票。
// 一次只回传一张会让另一笔写操作悄悄丢掉——2026-09-18 实测「两个子任务一起改派」就是两张票。
func pendingConfirmation(messages []map[string]any) *PendingInterrupt {
	var tickets []ConfirmationTicket
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if messageType(m) == "human" {
			break
		}
		if messageType(m) != "tool" {
			continue
		}
		ticket := parseConfirmationEnvelope(m["content"])
		if ticket == nil {
			continue
		}
		// 这张票可能已经被模型在同一轮里用掉了（用户一句话批准一批写操作时会这样）。
		// 用过还当成待确认，下一句「确认」就会再注入一次批准，让模型去重复执行。
		// 2026-09-18 群里实测撞到过：Abee 认出工作项已存在才没建重。
		if confirmTokenConsumed(messages[i+1:], ticket.ConfirmToken) {
			continue
		}
		tickets = append(tickets, *ticket)
	}
	if len(tickets) == 0 {
		return nil
	}
	// 倒着扫出来的，翻正成模型发起时的顺序，摘要读起来才和它刚才说的一致。
	for l, r := 0, len(tickets)-1; l < r; l, r = l+1, r-1 {
		tickets[l], tickets[r] = tickets[r], tickets[l]
	}
	return &PendingInterrupt{Kind: PendingConfirmation, Confirmations: tickets}
}

// confirmTokenConsumed 判断这张确认票之后是否已被带着重新调用过。
func confirmTokenConsumed(later []map[string]any, token string) bool {
	if strings.TrimSpace(token) == "" {
		return false
	}
	for _, m := range later {
		calls, _ := m["tool_calls"].([]any)
		for _, raw := range calls {
			call, _ := raw.(map[string]any)
			if call == nil {
				continue
			}
			args, _ := call["args"].(map[string]any)
			if used, _ := args["confirm_token"].(string); used == token {
				return true
			}
		}
	}
	return false
}

// parseConfirmationEnvelope 解析 agent-mcp 的 CONFIRM_REQUIRED 外壳。外壳可能再包一层
// MCP_TOOL_ERROR（见坑清单：那不是错误，是写前确认门禁），所以要往里剥一层。
// 任何格式异常一律当作「没有待确认」，不让一条畸形消息把对话卡死。
func parseConfirmationEnvelope(content any) *ConfirmationTicket {
	outer := coerceToolEnvelope(content)
	if outer == nil {
		return nil
	}
	envelope := outer
	// MCP_TOOL_ERROR 外壳：真正的 payload 是 message 字段里的 JSON 字符串。
	if inner, _ := outer["message"].(string); strings.Contains(inner, confirmRequiredCode) {
		var nested map[string]any
		if json.Unmarshal([]byte(inner), &nested) == nil {
			envelope = nested
		}
	}
	errObj, _ := envelope["error"].(map[string]any)
	if errObj == nil {
		return nil
	}
	if code, _ := errObj["code"].(string); code != confirmRequiredCode {
		return nil
	}
	details, _ := errObj["details"].(map[string]any)
	if details == nil {
		return nil
	}
	token, _ := details["confirm_token"].(string)
	if strings.TrimSpace(token) == "" {
		return nil
	}
	ticket := &ConfirmationTicket{ConfirmToken: token}
	ticket.Tool, _ = details["tool"].(string)
	ticket.ExpiresAt, _ = details["expires_at"].(string)
	ticket.Summary = summaryText(details["summary"])
	return ticket
}

// coerceToolEnvelope 把工具结果统一成对象：可能已是 object、JSON 字符串，或 content-block 数组。
func coerceToolEnvelope(content any) map[string]any {
	switch value := content.(type) {
	case map[string]any:
		return value
	case string:
		return unmarshalEnvelope(value)
	case []any:
		var b strings.Builder
		for _, part := range value {
			switch item := part.(type) {
			case string:
				b.WriteString(item)
			case map[string]any:
				if text, _ := item["text"].(string); text != "" {
					b.WriteString(text)
				}
			}
		}
		return unmarshalEnvelope(b.String())
	default:
		return nil
	}
}

func unmarshalEnvelope(text string) map[string]any {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "{") || !strings.Contains(text, confirmRequiredCode) {
		return nil
	}
	var out map[string]any
	if json.Unmarshal([]byte(text), &out) != nil {
		return nil
	}
	return out
}

func summaryText(raw any) string {
	summary, _ := raw.(map[string]any)
	if summary == nil {
		return ""
	}
	var lines []string
	if action, _ := summary["action"].(string); strings.TrimSpace(action) != "" {
		lines = append(lines, strings.TrimSpace(action))
	}
	fields, _ := summary["fields"].([]any)
	for _, f := range fields {
		field, _ := f.(map[string]any)
		if field == nil {
			continue
		}
		label, _ := field["label"].(string)
		value, _ := field["value"].(string)
		if strings.TrimSpace(label) == "" && strings.TrimSpace(value) == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("- %s：%s", strings.TrimSpace(label), strings.TrimSpace(value)))
	}
	return strings.Join(lines, "\n")
}

func pendingClarification(messages []map[string]any) *PendingInterrupt {
	toolIdx, toolCallID := -1, ""
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if messageType(m) != "tool" {
			continue
		}
		if name, _ := m["name"].(string); name != askUserInputTool {
			continue
		}
		id, _ := m["tool_call_id"].(string)
		if id == "" {
			continue
		}
		toolIdx, toolCallID = i, id
		break
	}
	if toolIdx < 0 {
		return nil
	}
	for j := toolIdx + 1; j < len(messages); j++ {
		if messageType(messages[j]) == "human" {
			return nil
		}
	}
	for i := toolIdx - 1; i >= 0; i-- {
		m := messages[i]
		if !isAssistantMessage(m) {
			continue
		}
		calls, _ := m["tool_calls"].([]any)
		for _, raw := range calls {
			call, _ := raw.(map[string]any)
			if call == nil {
				continue
			}
			if id, _ := call["id"].(string); id != toolCallID {
				continue
			}
			if name, _ := call["name"].(string); name != askUserInputTool {
				continue
			}
			args, _ := call["args"].(map[string]any)
			questions := normalizeClarificationQuestions(args["questions"])
			if len(questions) == 0 {
				return nil
			}
			return &PendingInterrupt{Kind: PendingClarification, Questions: questions}
		}
	}
	return nil
}

// normalizeClarificationQuestions 与前端同构：选项可能是字符串或 {label,value}，超限截断。
func normalizeClarificationQuestions(raw any) []ClarificationQuestion {
	list, _ := raw.([]any)
	var out []ClarificationQuestion
	for _, item := range list {
		if len(out) >= maxQuestions {
			break
		}
		record, _ := item.(map[string]any)
		if record == nil {
			continue
		}
		question, _ := record["question"].(string)
		question = strings.TrimSpace(question)
		if question == "" {
			continue
		}
		entry := ClarificationQuestion{Question: question}
		options, _ := record["options"].([]any)
		for _, opt := range options {
			if len(entry.Options) >= maxOptions {
				break
			}
			switch value := opt.(type) {
			case string:
				if v := strings.TrimSpace(value); v != "" {
					entry.Options = append(entry.Options, v)
				}
			case map[string]any:
				for _, key := range []string{"label", "value", "text"} {
					if v, _ := value[key].(string); strings.TrimSpace(v) != "" {
						entry.Options = append(entry.Options, strings.TrimSpace(v))
						break
					}
				}
			}
		}
		out = append(out, entry)
	}
	return out
}

// renderPending 把待处理状态投影成 Lark 里的纯文本，告诉用户怎么继续。
func renderPending(p *PendingInterrupt) string {
	if p == nil {
		return ""
	}
	var b strings.Builder
	if p.Kind == PendingConfirmation {
		b.WriteString("**需要你确认后我才会执行**\n\n")
		for i, ticket := range p.Confirmations {
			if len(p.Confirmations) > 1 {
				b.WriteString(fmt.Sprintf("%d) ", i+1))
			}
			switch {
			case ticket.Summary != "":
				b.WriteString(ticket.Summary)
			case ticket.Tool != "":
				b.WriteString("待执行操作：" + ticket.Tool)
			}
			b.WriteString("\n")
			if ticket.ExpiresAt != "" {
				b.WriteString("有效期至：" + ticket.ExpiresAt + "\n")
			}
			b.WriteString("\n")
		}
		b.WriteString("回复「确认」我就执行；回复「取消」则不执行。")
		return b.String()
	}
	b.WriteString("**需要你补充一点信息**\n\n")
	for i, q := range p.Questions {
		if len(p.Questions) > 1 {
			b.WriteString(fmt.Sprintf("%d. %s\n", i+1, q.Question))
		} else {
			b.WriteString(q.Question + "\n")
		}
		if len(q.Options) > 0 {
			b.WriteString("   可选：" + strings.Join(q.Options, " / ") + "\n")
		}
	}
	b.WriteString("\n直接 @ 我回复即可")
	if len(p.Questions) > 1 {
		b.WriteString("，多个问题请按顺序每行一个答案")
	}
	b.WriteString("；不想回答就回复「取消」。")
	return b.String()
}

// continuationFor 把用户这一轮的自然语言，翻译成 limen 那边能续行的文本。
// 返回空串表示「这条不是对待处理状态的回应」，按普通消息处理。
func continuationFor(p *PendingInterrupt, text string) string {
	text = strings.TrimSpace(text)
	if p == nil || text == "" {
		return ""
	}
	if isDismissText(text) {
		return userDismissMessage
	}
	if p.Kind == PendingConfirmation {
		if !isApprovalText(text) {
			// 用户说了别的（改主意、补条件），按普通消息走，让模型自己处理。
			return ""
		}
		if len(p.Confirmations) == 1 {
			t := p.Confirmations[0]
			return fmt.Sprintf("[用户已确认执行] 请用与刚才**完全相同**的参数重新调用一次 %s，并把 confirm_token 原样填成：%s", t.Tool, t.ConfirmToken)
		}
		var b strings.Builder
		b.WriteString("[用户已确认执行] 下面每一笔都要执行：请用与刚才**完全相同**的参数分别重新调用，并把对应的 confirm_token 原样填上，一笔都不要漏：")
		for i, t := range p.Confirmations {
			b.WriteString(fmt.Sprintf("\n%d) %s，confirm_token：%s", i+1, t.Tool, t.ConfirmToken))
		}
		return b.String()
	}
	return formatClarificationAnswers(p.Questions, text)
}

// formatClarificationAnswers 与前端 formatClarificationAnswersToQA 同构：逐题 Q/A，
// 未作答的写 [No preference]。多题时按行切分用户的回复，顺序对应。
func formatClarificationAnswers(questions []ClarificationQuestion, text string) string {
	answers := []string{text}
	if len(questions) > 1 {
		answers = nil
		for _, line := range strings.Split(text, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				answers = append(answers, line)
			}
		}
	}
	var lines []string
	for i, q := range questions {
		answer := "[No preference]"
		if i < len(answers) && strings.TrimSpace(answers[i]) != "" {
			answer = strings.TrimSpace(answers[i])
		}
		lines = append(lines, "Q: "+q.Question, "A: "+answer, "")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func isDismissText(text string) bool {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "取消", "算了", "不用了", "跳过", "cancel", "skip":
		return true
	}
	return false
}

func isApprovalText(text string) bool {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "确认", "确定", "执行", "同意", "可以", "好的", "是", "yes", "y", "ok", "confirm":
		return true
	}
	return false
}

func messageType(m map[string]any) string {
	if t, _ := m["type"].(string); t != "" {
		return t
	}
	if role, _ := m["role"].(string); role == "user" {
		return "human"
	} else if role != "" {
		return role
	}
	return ""
}
