package logic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"go.mongodb.org/mongo-driver/bson"
	"golang.org/x/net/html"
)

// JSONBytes is a SQL storage type. Decode it before putting values into an
// activity command; encoding a byte slice inside any otherwise produces Base64.
func normalizeFeedbackActivityJSONChanges(changes []ActivityFieldChange) []ActivityFieldChange {
	result := append([]ActivityFieldChange(nil), changes...)
	for i := range result {
		if !feedbackActivityJSONField(result[i].Field) {
			continue
		}
		if value, ok := feedbackActivityJSONObject(result[i].OldValue); ok {
			result[i].OldValue = value
		}
		if value, ok := feedbackActivityJSONObject(result[i].NewValue); ok {
			result[i].NewValue = value
		}
	}
	return result
}

func feedbackActivityJSONField(field string) bool {
	return field == "attributes" || field == "userInfo" || field == "nodeData"
}

func feedbackActivityJSONObject(raw any) (map[string]any, bool) {
	var encoded []byte
	switch value := raw.(type) {
	case repo.JSONBytes:
		encoded = []byte(value)
	case json.RawMessage:
		encoded = []byte(value)
	case []byte:
		encoded = value
	case string:
		encoded = []byte(value)
		if !json.Valid(encoded) {
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err != nil {
				return nil, false
			}
			encoded = decoded
		}
	default:
		// Mongo's documents inside any are primitive.D. Extended JSON retains
		// their object shape instead of rendering an array of key/value pairs.
		wrapper, err := bson.MarshalExtJSON(bson.M{"value": raw}, false, false)
		if err != nil {
			return nil, false
		}
		var decoded struct {
			Value map[string]any `json:"value"`
		}
		if json.Unmarshal(wrapper, &decoded) != nil || decoded.Value == nil {
			return nil, false
		}
		return decoded.Value, true
	}
	var value map[string]any
	if json.Unmarshal(encoded, &value) != nil || value == nil {
		return nil, false
	}
	return value, true
}

var feedbackActivityFieldLabels = map[string]string{
	"site": "所属站点", "businessModule": "业务模块", "collaborationBusinessIds": "协作业务线", "clientTypes": "所属端", "tagIds": "反馈单打标",
	"uid": "用户 UID", "timeZone": "时区", "timezone": "时区", "datetime": "日期时间", "occurredAt": "日期时间", "version": "用户版本", "userVersion": "用户版本", "market": "市场", "walletAddress": "钱包地址", "transactionHash": "交易哈希", "contractAddress": "合约地址", "chain": "链",
	"suggestionEvaluation": "评估", "issueEvaluation": "QC 评估", "issueProcessing": "问题处理", "confirmation": "确认", "review": "审核",
	"conclusion": "处理结论", "engineeringConclusion": "产研评估结论", "suggestionType": "建议类型", "issueType": "问题类型", "priority": "优先级", "complexity": "复杂度", "reply": "回复内容", "comment": "补充意见",
	"hasFinancialLoss": "是否资损", "financialLossAmount": "资损金额", "financialLossDescription": "资损说明", "rootCause": "根因", "retrospective": "复盘", "timeliness": "时效性", "completeness": "完整性", "effectiveness": "有效性",
	"needsRetrospective": "是否复盘", "retrospectiveUrl": "复盘链接", "passed": "确认通过", "accuracy": "准确性", "resolutionRate": "解决率", "analysis": "分析完整性", "reasonableness": "合理性", "result": "审核结果", "problemDescription": "问题描述", "productSuggestion": "产品建议", "qcConclusion": "QC 结论",
}

func feedbackActivityJSONDisplay(raw any, current *ActivityDisplaySnapshot) *ActivityDisplaySnapshot {
	if raw == nil {
		return nil
	}
	value, ok := feedbackActivityJSONObject(raw)
	if !ok {
		return current
	}
	display := feedbackActivityValueText(value)
	if display == "" {
		display = "未填写"
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeText, Raw: raw, Display: display}
}

func feedbackActivityJSONChangeDisplays(change ActivityFieldChange) ActivityFieldChange {
	oldValue, oldOK := feedbackActivityJSONObject(change.OldValue)
	newValue, newOK := feedbackActivityJSONObject(change.NewValue)
	if !oldOK && change.OldValue != nil || !newOK && change.NewValue != nil {
		change.OldDisplay = feedbackActivityJSONDisplay(change.OldValue, change.OldDisplay)
		change.NewDisplay = feedbackActivityJSONDisplay(change.NewValue, change.NewDisplay)
		return change
	}
	oldChanged, newChanged := feedbackActivityChangedJSONFields(oldValue, newValue)
	snapshot := func(raw any, changed map[string]any) *ActivityDisplaySnapshot {
		if raw == nil {
			return nil
		}
		text := feedbackActivityValueText(changed)
		if text == "" {
			text = "未填写"
		}
		return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeText, Raw: raw, Display: text}
	}
	change.OldDisplay, change.NewDisplay = snapshot(change.OldValue, oldChanged), snapshot(change.NewValue, newChanged)
	return change
}

func feedbackActivityChangedJSONFields(old, next map[string]any) (map[string]any, map[string]any) {
	oldChanged, newChanged := make(map[string]any), make(map[string]any)
	keys := make(map[string]bool)
	for key := range old {
		keys[key] = true
	}
	for key := range next {
		keys[key] = true
	}
	for key := range keys {
		before, after := old[key], next[key]
		if reflect.DeepEqual(before, after) {
			continue
		}
		oldNested, oldOK := before.(map[string]any)
		newNested, newOK := after.(map[string]any)
		if (oldOK || before == nil) && (newOK || after == nil) {
			oldNested, newNested = feedbackActivityChangedJSONFields(oldNested, newNested)
			oldChanged[key], newChanged[key] = oldNested, newNested
		} else {
			oldChanged[key], newChanged[key] = before, after
		}
	}
	return oldChanged, newChanged
}

func feedbackActivityValueText(raw any) string {
	switch value := raw.(type) {
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			text := feedbackActivityValueText(value[key])
			if text == "" {
				continue
			}
			label := feedbackActivityFieldLabels[key]
			if label == "" {
				label = key
			}
			parts = append(parts, label+"："+text)
		}
		return strings.Join(parts, "；")
	case []any:
		parts := make([]string, 0, len(value))
		for _, item := range value {
			if text := feedbackActivityValueText(item); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "、")
	case string:
		if !strings.Contains(value, "<") {
			return strings.TrimSpace(value)
		}
		doc, err := html.Parse(strings.NewReader(value))
		if err != nil {
			return value
		}
		var text strings.Builder
		var walk func(*html.Node)
		walk = func(node *html.Node) {
			if node.Type == html.ElementNode && (node.Data == "script" || node.Data == "style") {
				return
			}
			if node.Type == html.TextNode {
				text.WriteString(node.Data)
			}
			if node.Type == html.ElementNode && node.Data == "img" {
				text.WriteString(" [图片] ")
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
			if node.Type == html.ElementNode && (node.Data == "p" || node.Data == "div" || node.Data == "br" || node.Data == "li") {
				text.WriteString(" ")
			}
		}
		walk(doc)
		return strings.Join(strings.Fields(text.String()), " ")
	case nil:
		return ""
	case bool:
		if value {
			return "是"
		}
		return "否"
	default:
		return fmt.Sprint(value)
	}
}

func enrichFeedbackActivityLink(ctx context.Context, service *svc.ServiceContext, ticket *repo.FeedbackTicketRecord, change ActivityFieldChange) ActivityFieldChange {
	if change.Field != "links" || ticket == nil {
		return change
	}
	kind := "requirement"
	change.Label = "关联需求"
	if ticket.FeedbackType == "issue" {
		kind, change.Label = "bug", "关联 Bug"
	}
	change.OldDisplay = feedbackActivityLinkSnapshot(ctx, service, ticket, kind, change.OldValue, change.OldDisplay)
	change.NewDisplay = feedbackActivityLinkSnapshot(ctx, service, ticket, kind, change.NewValue, change.NewDisplay)
	return change
}

func feedbackActivityLinkSnapshot(ctx context.Context, service *svc.ServiceContext, ticket *repo.FeedbackTicketRecord, kind string, raw any, current *ActivityDisplaySnapshot) *ActivityDisplaySnapshot {
	if raw == nil {
		return nil
	}
	id := activityDisplayValue(raw)
	if current != nil && current.Type == ActivityDisplayTypeRelation {
		if targetID, ok := current.Raw.(string); ok && targetID != "" {
			id = targetID
		}
	}
	find := func(targetID string) string {
		if service == nil {
			return ""
		}
		if kind == "requirement" && service.RequirementsModel != nil {
			if NewLifecycleAPILogic(ctx, service).EnsureRequirementReadable(targetID) != nil {
				return ""
			}
			space, err := service.RequirementsModel.GetSpaceIDByRequirementID(ctx, targetID)
			if err != nil || space != ticket.SpaceID {
				return ""
			}
			row, err := service.RequirementsModel.FindOne(ctx, targetID)
			if err == nil && row != nil && !row.DeletedAt.Valid {
				return strings.TrimSpace(row.RequirementNo + " " + row.Title)
			}
		}
		if kind == "bug" && service.BugsModel != nil {
			if NewLifecycleAPILogic(ctx, service).EnsureBugReadable(targetID) != nil {
				return ""
			}
			row, err := service.BugsModel.FindOne(ctx, targetID)
			if err != nil || row == nil || row.DeletedAt.Valid {
				return ""
			}
			space, err := feedbackBugSpace(ctx, service, row, ticket.SpaceID, feedbackLinkSaved)
			if err == nil && space == ticket.SpaceID {
				return strings.TrimSpace(row.BugNo + " " + row.Title)
			}
		}
		return ""
	}
	display := find(id)
	// Legacy unlink events recorded the link's ID rather than the target's ID.
	// Soft deleted SQL links retain both IDs, allowing read-time hydration.
	if display == "" && service != nil && service.DefaultDB != nil {
		var link repo.FeedbackLinkRecord
		if service.DefaultDB.WithContext(ctx).Where("id = ? AND feedback_id = ?", id, ticket.ID).Take(&link).Error == nil {
			if kind == "requirement" && link.RequirementID != nil {
				id = *link.RequirementID
				display = find(id)
			}
			if kind == "bug" && link.BugID != nil {
				id = *link.BugID
				display = find(id)
			}
		}
	}
	var target *ActivityDisplayRelationTarget
	if display != "" {
		target = &ActivityDisplayRelationTarget{ObjectType: kind, ObjectID: id, SpaceID: ticket.SpaceID}
	}
	if display != "" && current != nil && current.Type == ActivityDisplayTypeRelation && current.Display != "" && current.Display != activityDisplayValue(raw) && current.Display != activityDisplayValue(current.Raw) && !strings.Contains(current.Display, "已删除或不可访问") {
		copy := *current
		copy.Raw, copy.RelationTarget = id, target
		return &copy
	}
	if display == "" {
		display = "需求（已删除或不可访问）"
		if kind == "bug" {
			display = "Bug（已删除或不可访问）"
		}
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeRelation, Raw: id, Display: display, RelationTarget: target}
}
