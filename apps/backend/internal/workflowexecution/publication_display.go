package workflowexecution

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Display-only translation. Never use these descriptions to execute a graph.
var publicationFieldLabels = map[string]string{
	"id": "标识", "name": "名称", "description": "说明", "type": "类型", "instruction": "节点指令", "instructions": "产物规则",
	"conversationPolicy": "会话策略", "allowMultiple": "允许多个会话", "enabled": "启用", "outputs": "产物配置", "outputSchema": "表单配置", "stepGate": "确认与重新处理规则", "capabilities": "Agent / Skill 配置",
	"agentId": "Agent 标识", "skillIds": "Skill 标识", "skills": "Skills", "agents": "Agents", "skillId": "Skill 标识", "sourceAgentId": "来源 Agent 标识", "sourceAgentVersion": "来源 Agent 版本",
	"agentVersion": "Agent 版本", "agentScopeType": "Agent 可见范围", "agentReadOnly": "Agent 只读", "nodeCategory": "节点用途", "inputMapping": "输入映射",
	"outputName": "产物名称", "outputType": "产物类型", "outputTypes": "产物类型", "scenarioStep": "业务场景", "conditionSource": "条件来源", "conditionInstruction": "判断指令", "conditionExpression": "条件表达式", "missingBehavior": "信息缺失时的处理",
	"reviewer": "检查人", "reviewerUserId": "检查人标识", "reviewerUserName": "检查人姓名", "checkInstruction": "检查说明", "timeout": "超时时间", "timeoutAction": "超时处理",
	"usage": "产物用途", "required": "必须交付", "delivery": "交付方式", "presentation": "展示方式", "fileConfig": "文件要求", "format": "文件格式", "fileNameRule": "命名要求", "linkConfig": "链接要求", "purpose": "用途", "addressRule": "地址要求",
	"contextConfig": "检索配置", "categories": "检索分类", "requireReason": "需要关联说明", "allowExclude": "允许排除", "requireVerifiedForCitation": "引用前需核验", "reviewConfig": "评审配置", "sources": "材料来源", "finalSelection": "最终材料选择", "allowEmptyFinalSelection": "允许不选择材料",
	"classifyDocuments": "是否分类", "allowEmptyDocuments": "无文档时允许跳过", "affectDownstream": "重新处理时影响后续节点", "mode": "模式", "action": "提交后动作", "actionLabel": "按钮文案",
	"profile": "表单场景", "profileVersion": "场景版本", "targetType": "关联对象", "submitMode": "提交方式", "title": "标题", "fields": "字段", "key": "字段标识", "label": "显示名称", "targetField": "关联字段", "aiReview": "AI 检查", "aiSuggestions": "AI 建议", "optionsSource": "选项来源", "exclusiveOption": "互斥选项", "placeholder": "输入提示", "options": "选项", "optionLabels": "选项名称", "jsonSchema": "结构要求",
}

func publicationFieldLabel(key string) string {
	if label := publicationFieldLabels[key]; label != "" {
		return label
	}
	return "其他兼容配置"
}

// Only translate declared enum fields; prose such as a prompt containing FILE
// or a document title must remain exactly as authored.
func publicationEnum(key, value string) string {
	values := map[string]map[string]string{
		"type":           {"agent": "执行节点", "human-check": "人工检查", "condition": "条件节点", "start": "开始节点", "end": "结束节点", "TEXT": "文本", "MARKDOWN": "Markdown 文档", "HTML": "HTML 文档", "FILE": "文件", "LINK": "链接", "FORM": "表单", "JSON": "结构化数据", "TEXTAREA": "多行文本", "SINGLE_SELECT": "单选", "MULTI_SELECT": "多选", "NUMBER": "数字", "DATE": "日期", "BOOLEAN": "是否"},
		"nodeCategory":   {"REVIEW": "审查节点", "EXECUTION": "执行节点"},
		"mode":           {"USER_CONFIRM": "用户确认", "ENTITY_FIELDS": "业务字段表单", "SCENARIO_FIELDS": "场景字段表单"},
		"submitMode":     {"USER_CONFIRM": "用户确认"},
		"action":         {"CONFIRM_OUTPUTS": "确认产物", "SAVE_BASIC_INFO": "保存基本信息", "CONFIRM_CONTEXT": "确认上下文", "CONFIRM_PLAN": "确认方案", "SUBMIT_REVIEW_MATERIALS": "提交评审材料", "COMPLETE_TASK": "完成任务"},
		"usage":          {"REFERENCE": "参考资料", "DELIVERABLE": "交付文档"},
		"delivery":       {"INLINE": "直接展示", "MATERIALS": "登记文档产物"},
		"presentation":   {"DOCUMENT": "文档", "STRUCTURED": "结构化内容", "FILE": "文件", "LINK": "链接", "FORM": "表单", "CONTEXT_LIST": "上下文列表", "REVIEW_MATERIALS": "评审材料"},
		"reviewer":       {"CURRENT_OWNER": "当前经办人"},
		"agentScopeType": {"PERSONAL": "个人", "ORGANIZATION": "组织", "BUSINESS_LINE": "业务线"},
		"targetType":     {"REQUIREMENT": "需求", "BUG": "缺陷", "WORK_ITEM": "任务", "MISSION": "任务单"},
		"profile":        {"ABEE_BASIC_INFO": "基本信息", "ABEE_COLLABORATION": "角色协同"},
		"categories":     {"BUSINESS_RULE": "业务规则", "HISTORICAL_REQUIREMENT": "历史需求", "PRODUCT_DOCUMENT": "产品文档"},
		"sources":        {"GENERATED": "生成产物", "CONTEXT": "上下文材料"},
		"finalSelection": {"USER_SELECT": "用户手动选择"},
		"scenarioStep":   {"BASIC_INFO": "基本信息", "CONTEXT": "上下文检索", "PLAN": "方案设计", "COLLABORATION": "角色协同", "REVIEW": "评审"},
		"optionsSource":  {"USERS": "用户", "PROJECTS": "项目", "BUSINESS_LINES": "业务线", "FUNCTIONAL_MODULES": "功能模块", "ITERATIONS": "迭代"},
		"format":         {"ANY": "不限", "IMAGE": "图片", "AUDIO": "音频", "VIDEO": "视频"},
	}
	if key == "outputType" || key == "outputTypes" {
		key = "type"
	}
	if label := values[key][value]; label != "" {
		return label
	}
	return value
}

func publicationDescription(key string, raw json.RawMessage) string {
	var value any
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return "未配置"
	}
	return describePublicationValue(key, value)
}

func describePublicationValue(key string, value any) string {
	switch v := value.(type) {
	case nil:
		return "未配置"
	case string:
		if v == "" {
			return "未配置"
		}
		return publicationEnum(key, v)
	case bool:
		if v {
			return "是"
		}
		return "否"
	case []any:
		if len(v) == 0 {
			return "无"
		}
		rows := make([]string, 0, len(v))
		for i, item := range v {
			rows = append(rows, fmt.Sprintf("%d. %s", i+1, describePublicationValue(key, item)))
		}
		return strings.Join(rows, "\n")
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			if k != "position" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		rows := make([]string, 0, len(keys))
		for _, k := range keys {
			label := publicationFieldLabel(k)
			if label == "其他兼容配置" {
				label = fmt.Sprintf("兼容配置项 %d", len(rows)+1)
			}
			content := describePublicationValue(k, v[k])
			rows = append(rows, label+"："+strings.ReplaceAll(content, "\n", "\n  "))
		}
		if len(rows) == 0 {
			return "无"
		}
		return strings.Join(rows, "\n")
	default:
		return fmt.Sprint(v)
	}
}

func publicationEdges(raw json.RawMessage, nodes []map[string]json.RawMessage) string {
	names := map[string]string{}
	for _, node := range nodes {
		var id, name string
		_ = json.Unmarshal(node["id"], &id)
		_ = json.Unmarshal(node["name"], &name)
		names[id] = name
	}
	var edges []struct {
		Source    string `json:"source"`
		Target    string `json:"target"`
		Condition string `json:"condition"`
	}
	_ = json.Unmarshal(raw, &edges)
	rows := []string{}
	name := func(id string) string {
		if names[id] != "" {
			return names[id]
		}
		return "未命名节点"
	}
	for _, edge := range edges {
		line := name(edge.Source) + " → " + name(edge.Target)
		if edge.Condition != "" {
			line += "（条件：" + edge.Condition + "）"
		}
		rows = append(rows, line)
	}
	if len(rows) == 0 {
		return "无连接"
	}
	return strings.Join(rows, "\n")
}
