package workflowexecution

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"gateai_aicp/apps/backend/internal/workflowoutput"
)

type OutputIssue struct {
	OutputID   string `json:"outputId,omitempty"`
	OutputName string `json:"outputName,omitempty"`
	Message    string `json:"message"`
	Repairable bool   `json:"repairable"`
}
type DocumentResults struct {
	Outputs  []DocumentResult
	Issues   []OutputIssue
	NoOutput bool
}
type documentEnvelope struct {
	SchemaVersion int               `json:"schemaVersion"`
	InstanceID    string            `json:"instanceId"`
	StepID        string            `json:"stepId"`
	InputRevision int64             `json:"inputRevision"`
	Outputs       []json.RawMessage `json:"outputs"`
}

func strictResultJSON(raw []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("JSON 后存在多余内容")
	}
	return nil
}

// An invalid envelope cannot be attributed safely. Inside a trusted envelope,
// each output is validated independently using the same strict legacy contract.
func ParseDocumentResults(text, instance, step string, revision int64, declarations []OutputDeclaration) DocumentResults {
	result := DocumentResults{}
	fail := func(message string, repairable bool) DocumentResults {
		return DocumentResults{Issues: []OutputIssue{{Message: message, Repairable: repairable}}}
	}
	matches := resultFence.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 && !strings.Contains(text, "```workflow-result") {
		result.NoOutput = true
		return result
	}
	if len(matches) != 1 || strings.Count(text, "```workflow-result") != 1 {
		return fail("需要且只能提交一个完整的 workflow-result 代码块", true)
	}
	if len(matches[0][1]) > 256*1024 {
		return fail("workflow-result 超过 256 KiB，请缩减内容", false)
	}
	var env documentEnvelope
	if err := strictResultJSON([]byte(matches[0][1]), &env); err != nil {
		return fail("workflow-result JSON 格式错误："+err.Error(), true)
	}
	if env.InstanceID != instance || env.StepID != step || env.InputRevision != revision {
		return fail("instanceId、stepId 或 inputRevision 与当前任务版本不匹配，请刷新后重新提交", false)
	}
	if env.SchemaVersion != 1 {
		return fail("schemaVersion 必须为 1", true)
	}
	if len(env.Outputs) == 0 || len(env.Outputs) > 64 {
		return fail("outputs 必须包含 1–64 项产物", true)
	}
	allowed := map[string]OutputDeclaration{}
	counts := map[string]int{}
	for _, d := range declarations {
		allowed[d.ID] = d
	}
	for _, raw := range env.Outputs {
		var id struct {
			OutputID string `json:"outputId"`
		}
		_ = json.Unmarshal(raw, &id)
		counts[id.OutputID]++
	}
	for idx, raw := range env.Outputs {
		var id struct {
			OutputID string `json:"outputId"`
		}
		_ = json.Unmarshal(raw, &id)
		decl, exists := allowed[id.OutputID]
		issue := OutputIssue{OutputID: id.OutputID, OutputName: decl.Name, Repairable: true}
		switch {
		case !exists:
			issue.Message = fmt.Sprintf("outputs[%d].outputId 不在当前产物配置中", idx)
		case counts[id.OutputID] > 1:
			issue.Message = "outputId 重复；同一产物只能提交一项"
		default:
			var doc DocumentResult
			if err := strictResultJSON(raw, &doc); err != nil {
				issue.Message = "产物字段格式错误：" + err.Error()
			} else {
				single := env
				single.Outputs = []json.RawMessage{raw}
				encoded, _ := json.Marshal(single)
				accepted, status := ParseDocumentResult("```workflow-result\n"+string(encoded)+"\n```", instance, step, revision, []OutputDeclaration{decl})
				if status == "SUCCEEDED" {
					result.Outputs = append(result.Outputs, accepted[0])
					continue
				}
				issue.Message = documentValidationMessage(doc, decl)
			}
		}
		result.Issues = append(result.Issues, issue)
	}
	return result
}
func documentValidationMessage(doc DocumentResult, decl OutputDeclaration) string {
	if doc.Type != decl.Type && !(doc.Type == "FILE" && isLegacyFileType(decl.Type)) {
		return "type 与当前产物配置不匹配"
	}
	if len([]rune(doc.Title)) > 256 {
		return "title 不得超过 256 字"
	}
	if doc.Type == "JSON" {
		if doc.Content != "" || len(doc.Materials) > 0 {
			return "JSON 产物必须在 data 返回符合 JSON Schema 的对象，不能返回 content 或 materials"
		}
		schema, err := workflowoutput.ParseSchema(decl.JSONSchema)
		if err != nil {
			return "当前产物 JSON Schema 配置无效"
		}
		if len(doc.Data) > 128*1024 {
			return "data 超过 128 KiB"
		}
		var value any
		if json.Unmarshal(doc.Data, &value) != nil {
			return "data 必须是符合 JSON Schema 的 JSON 对象"
		}
		if err = workflowoutput.ValidateValue(schema, value, "data"); err != nil {
			return "JSON Schema 校验失败：" + err.Error()
		}
	}
	if len(doc.Data) > 0 {
		return "文件产物不能返回 data"
	}
	if decl.Delivery == "MATERIALS" || decl.Type == "FILE" || doc.Type == "FILE" {
		if doc.Content != "" || doc.Materials == nil || len(doc.Materials) > 64 {
			return "MATERIALS 必须返回 materials 数组（0–64 条文件或链接），不能返回 content 正文"
		}
		seen := map[string]bool{}
		for idx, m := range doc.Materials {
			prefix := fmt.Sprintf("materials[%d].", idx)
			if m.Operation != "" && m.Operation != "create" && m.Operation != "update" {
				return prefix + "operation 只能为 create 或 update"
			}
			if m.Operation == "update" && (m.MaterialID == "" || m.ExpectedContentVersion == "") {
				return prefix + "更新必须提供 materialId 和 expectedContentVersion"
			}
			if m.Operation != "update" && (m.MaterialID != "" || m.ExpectedContentVersion != "") {
				return prefix + "新建不能携带 materialId 或 expectedContentVersion"
			}
			if err := workflowoutput.ValidateMaterialDetails(m.MaterialDetails); err != nil {
				return prefix + err.Error()
			}
			if m.URL != "" {
				if !validMaterialURL(m.URL) {
					return prefix + "url 必须是有效的 HTTP/HTTPS 链接，不能包含用户名密码"
				}
				if m.LocalFileRef != nil {
					return prefix + "url 与 localFileRef 不能同时返回"
				}
				if strings.TrimSpace(m.Title) == "" || len([]rune(m.Title)) > 256 {
					return prefix + "title 必须为 1–256 字"
				}
				if seen["url:"+m.URL] {
					return prefix + "url 重复"
				}
				seen["url:"+m.URL] = true
				continue
			}
			if m.LocalFileRef == nil && m.Operation == "update" && (m.Metadata != nil || m.Display != nil) {
				continue
			}
			if strings.TrimSpace(m.Title) == "" || len([]rune(m.Title)) > 256 {
				return prefix + "title 必须为 1–256 字"
			}
			if m.LocalFileRef == nil {
				return prefix + "localFileRef 必须包含 relativePath 和 evidence.kind=reply_link"
			}
			if !validDocumentPath(m.LocalFileRef.RelativePath) {
				return prefix + "localFileRef.relativePath 必须为工作目录内的相对路径，不能使用绝对路径或上级目录"
			}
			if m.LocalFileRef.Evidence.Kind != "reply_link" {
				return prefix + "localFileRef.evidence.kind 必须为 reply_link"
			}
			if seen[m.LocalFileRef.RelativePath] {
				return prefix + "localFileRef.relativePath 重复"
			}
			seen[m.LocalFileRef.RelativePath] = true
		}
	}
	if len(doc.Materials) > 0 {
		return "当前产物要求 INLINE content 正文，不能返回 MATERIALS 文件引用"
	}
	return "content 正文为空、超过 128 KiB 或产物格式不符合当前配置"
}
func outputIssueMessage(issues []OutputIssue) string {
	lines := []string{}
	for _, issue := range issues {
		label := issue.OutputName
		if label == "" {
			label = issue.OutputID
		}
		if label == "" {
			label = "结果格式"
		}
		lines = append(lines, label+"："+issue.Message)
	}
	return strings.Join(lines, "\n")
}
