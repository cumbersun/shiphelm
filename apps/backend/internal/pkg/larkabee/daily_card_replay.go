package larkabee

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const dailyCardReplayInstruction = `
[已发送总结回查协议]
每个新用户提问都重新调用 codrive.abee.daily_summaries 核实当前群已发总结，不拿前轮结果或历史回答当本轮核实。结果须是完整JSON；has_more=true时保持范围并原样用next_cursor分页，不解析截断片段。最近N张使用record_type=published，按实际sent_at倒序取够N张，不用窗口时间代替发送时刻；processing不是卡片，total不是本页条数。
查看单张原卡时最终只输出 {"published_daily_card_message_id":"所选message_id"}；明确要多张全文时只输出 {"published_daily_card_message_ids":["id1","id2"]}，按所需顺序选择最多20张。正文由Backend回放完整冻结原文，标题、正文、链接都不重写。选择来自本轮完整工具结果；必要时Backend另做本轮同身份同群的只读核实，核实失败不采用旧缓存或模型正文。
目录、概括、跨窗分析或未发原因依据完整工具结果正常回答，明确范围及未读部分，不把多卡请求压成单卡。text_omitted=true的preview只是标题，不冒充全文；需要全文须继续取得完整记录。没有匹配卡就如实说明，不编ID，不擅加未要求的历史窗口。回查不执行任何建单、修改或发送业务操作。
`

var errDailyCardReplayInvalid = errors.New("已发总结原文尚未核实，请稍后重试。")
var errDailyCardNeedsFreshRead = errors.New("已发总结原文需要本轮重新核实。")

func dailyCardSelection(reply string) ([]string, bool, error) {
	raw := strings.TrimSpace(reply)
	reply = AgentJSONPayload(reply)
	if (!strings.HasPrefix(reply, "{") && !strings.HasPrefix(raw, "```")) || !strings.Contains(reply, `"published_daily_card_message_id`) {
		return nil, false, nil
	}
	invalid := errDailyCardReplayInvalid
	var selection struct {
		MessageID  string   `json:"published_daily_card_message_id"`
		MessageIDs []string `json:"published_daily_card_message_ids"`
	}
	decoder := json.NewDecoder(strings.NewReader(reply))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&selection) != nil {
		return nil, true, invalid
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, true, invalid
	}
	ids := selection.MessageIDs
	if selection.MessageID != "" {
		if len(ids) != 0 {
			return nil, true, invalid
		}
		ids = []string{selection.MessageID}
	}
	if len(ids) == 0 || len(ids) > 20 {
		return nil, true, invalid
	}
	selected := map[string]bool{}
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || selected[id] {
			return nil, true, invalid
		}
		selected[id] = true
	}
	return ids, true, nil
}

// Only fresh, scoped evidence supplies the selected text, never model prose.
func replayPublishedDailyCard(reply string, snapshot []map[string]any) (string, bool, error) {
	ids, matched, err := dailyCardSelection(reply)
	if !matched || err != nil {
		return reply, matched, err
	}
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	invalid := errDailyCardReplayInvalid
	start := 0
	hasHuman := false
	for i, m := range snapshot {
		if messageType(m) == "human" {
			start = i + 1
			hasHuman = true
		}
	}
	if !hasHuman {
		return "", true, invalid
	}
	calls := map[string]bool{}
	found := map[string]string{}
	for _, m := range snapshot[start:] {
		if isAssistantMessage(m) {
			items, _ := m["tool_calls"].([]any)
			for _, item := range items {
				call, _ := item.(map[string]any)
				name, _ := call["name"].(string)
				id, _ := call["id"].(string)
				if CanonicalCodriveMCPToolName(name) == "mcp_codrive_abee_daily_summaries" {
					calls[id] = id != ""
				}
			}
		}
		if messageType(m) != "tool" {
			continue
		}
		callID, _ := m["tool_call_id"].(string)
		if !calls[callID] {
			continue
		}
		var envelope struct {
			OK     bool            `json:"ok"`
			Status string          `json:"status"`
			Error  json.RawMessage `json:"error"`
			Result struct {
				Items []struct {
					RecordType  string `json:"record_type"`
					MessageID   string `json:"message_id"`
					Text        string `json:"text"`
					TextOmitted bool   `json:"text_omitted"`
				} `json:"items"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(streamContent(m["content"])), &envelope) != nil || !envelope.OK || envelope.Status != "succeeded" || (len(envelope.Error) > 0 && string(envelope.Error) != "null") {
			continue
		}
		for _, item := range envelope.Result.Items {
			if item.RecordType == "published" && selected[item.MessageID] && !item.TextOmitted && strings.TrimSpace(item.Text) != "" {
				if prior, ok := found[item.MessageID]; ok && prior != item.Text {
					return "", true, invalid
				}
				found[item.MessageID] = item.Text
			}
		}
	}
	text, err := dailyCardSelectedTexts(ids, found)
	return text, true, err
}

func dailyCardSelectedTexts(ids []string, found map[string]string) (string, error) {
	texts := make([]string, 0, len(ids))
	for _, id := range ids {
		text, ok := found[id]
		if !ok || strings.TrimSpace(text) == "" {
			return "", errDailyCardNeedsFreshRead
		}
		texts = append(texts, text)
	}
	return strings.Join(texts, "\n\n"), nil
}
