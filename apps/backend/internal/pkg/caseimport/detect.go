package caseimport

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Detect 识别输入所属方言。hint 可为文件名/URL（含 -ui-/-api-/docKey），
// 仅在 MD 规则打平时参与判定；识别失败时返回 ok=false。
func Detect(input []byte, hint string) (Kind, bool) {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		if k, ok := detectJSON(trimmed); ok {
			return k, true
		}
	}

	text := string(input)
	isCaseDesign := strings.Contains(text, "**测试步骤**") && strings.Contains(text, "#### TC_")
	isAacw := strings.Contains(text, "**值验证等级**") || strings.Contains(text, "**造数备注**")
	isSevenLevel := strings.Contains(text, "####### ")
	// Multica 导出用例集：`### 编号 标题` + `#### 测试步骤与预期结果`（不含 `#### TC_`、加粗字段与七级标题，不与前三者打平）
	multica := isMultica(text)
	// ai-test-kit 原生产物：`### 编号 标题` + 「**测试步骤**」字段下的步骤表格（没有 `#### TC_`，不与 case_design 打平）
	atk := isAtk(text)

	switch {
	case isCaseDesign && isAacw:
		// 两个 tradeui 方言打平时才使用 hint。
		if strings.Contains(hint, "-api-") {
			return KindAacw, true
		}
		return KindCaseDesign, true
	case isCaseDesign:
		return KindCaseDesign, true
	case isAacw:
		return KindAacw, true
	case isSevenLevel:
		return KindSevenLevel, true
	case multica:
		return KindMultica, true
	case atk:
		return KindAtk, true
	}
	return "", false
}

// detectJSON 按结构特征识别 JSON 方言：
// data.content 且首元素含 children → meegle 脑图；data.cases → qc-infra。
func detectJSON(b []byte) (Kind, bool) {
	var probe struct {
		Data struct {
			Content []map[string]json.RawMessage `json:"content"`
			Cases   json.RawMessage              `json:"cases"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &probe) != nil {
		return "", false
	}
	if len(probe.Data.Content) > 0 {
		if _, ok := probe.Data.Content[0]["children"]; ok {
			return KindMeegleTree, true
		}
	}
	if probe.Data.Cases != nil {
		return KindQcInfra, true
	}
	return "", false
}
