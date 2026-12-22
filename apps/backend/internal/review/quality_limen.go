package review

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/limensandbox"
	"github.com/zeromicro/go-zero/core/logx"
)

var qualityIDPattern = regexp.MustCompile(`^Q-([0-9]{2,})$`)

type QualityLimenExecution struct {
	Result   QualityAIResult
	ThreadID string
}

type QualityExecutionInput struct {
	TaskID          string
	RoundNo         int
	Owner           string
	RequirementType string
	Complexity      string
	ClientTypes     []string
	Source          QualityReviewSourceMeta
	Document        QualityDocumentSnapshot
	Previous        *QualityAIResult
	Resolutions     []QualityResolution
	TraceID         string
	MessageID       string
	GateUserID      string
	CodriveToken    string // captured at Start/Retry; async runAI has no cookie
}

type qualityPreviousRoundSummary struct {
	RoundNo      int                             `json:"roundNo"`
	MaxFindingNo int                             `json:"maxFindingNo"`
	Findings     []qualityPreviousFindingSummary `json:"findings"`
}

type qualityPreviousFindingSummary struct {
	ID                string                     `json:"id"`
	Title             string                     `json:"title"`
	Severity          string                     `json:"severity"`
	Role              string                     `json:"role"`
	Standards         []QualityStandardReference `json:"standards"`
	Status            string                     `json:"status"`
	StatusNote        *string                    `json:"statusNote"`
	Rationale         string                     `json:"rationale"`
	PreviousWriteMode string                     `json:"previousWriteMode"`
	Resolution        *qualityResolutionSummary  `json:"resolution"`
}

type qualityResolutionSummary struct {
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

// ExecuteQuality creates a fresh thread for every scoring attempt. JSON repair
// calls continue in that new thread so they can see only this attempt's invalid
// result file, without inheriting prior scoring rounds.
func (c *LimenClient) ExecuteQuality(ctx context.Context, input QualityExecutionInput) (*QualityLimenExecution, error) {
	return c.ExecuteQualityWithThreadObserver(ctx, input, nil)
}

func (c *LimenClient) ExecuteQualityWithThreadObserver(ctx context.Context, input QualityExecutionInput, observer LimenThreadCreatedObserver) (*QualityLimenExecution, error) {
	if err := c.config.Validate(); err != nil {
		return nil, &LimenExecutionError{Code: "AI_CONFIG_ERROR", Message: err.Error()}
	}
	if strings.TrimSpace(input.GateUserID) == "" {
		return nil, &LimenExecutionError{Code: "AI_TRIGGER_USER_MISSING", Message: "triggering user id is required"}
	}
	ctx = ContextWithLimenCodriveToken(ctx, input.CodriveToken)
	threadID, err := c.createThread(ctx, input.TraceID, input.GateUserID)
	if err != nil {
		return nil, enrichLimenError(err, "", "", 0, 0)
	}
	// 与需求信息审查共用 codrive_req_check；包括修复轮次和文件下载全部结束后才回收。
	defer limensandbox.ReleaseAndLog(ctx, c.config.SandboxBaseURL, ExpertModeReqCheck, limensandbox.Session{UserID: input.GateUserID, ThreadID: threadID})
	if observer != nil {
		if err := observer(threadID); err != nil {
			return nil, &LimenExecutionError{Code: "REVIEW_STORAGE_UNAVAILABLE", Message: err.Error(), ThreadID: threadID}
		}
	}
	outputPath := qualityOutputPath(input.MessageID, input.TaskID)
	blocks := qualityReviewBlocks(input, outputPath)
	content, timeoutRecovery, err := c.runWaitBlocks(ctx, threadID, input.TraceID, input.MessageID, input.GateUserID, outputPath, blocks, "PRD 质量审查")
	if err != nil {
		return nil, enrichLimenError(err, threadID, "", 1, 0)
	}
	result, warnings, validationErr := parseQualityResultWithWarnings(content, input)
	if validationErr == nil {
		c.logQualityAcceptanceWarnings("PRD 质量审查", input.GateUserID, warnings)
		return &QualityLimenExecution{Result: result, ThreadID: threadID}, nil
	}
	c.logValidationFailure("PRD 质量审查", input.GateUserID, validationErr, content)
	if timeoutRecovery {
		logx.Errorf("[review-limen] timeout recovery artifact invalid; skipping JSON repair stage=%q user_id=%q thread=%q output_path=%q error=%q",
			"PRD 质量审查", input.GateUserID, threadID, outputPath, validationErr)
		return nil, enrichLimenError(platformExecutionTimeout(), threadID, "", 1, 0)
	}

	repairMessageID, idErr := NewMessageID()
	if idErr != nil {
		return nil, enrichLimenError(idErr, threadID, "", 1, 0)
	}
	repairOutputPath := qualityOutputPath(repairMessageID, input.TaskID)
	repair := qualityRepairPrompt(input, content, validationErr, repairOutputPath)
	repaired, repairTimeoutRecovery, repairErr := c.runWait(ctx, threadID, input.TraceID, repairMessageID, input.GateUserID, repairOutputPath, repair, "PRD 质量审查 JSON 修复")
	if repairErr != nil {
		return nil, enrichLimenError(repairErr, threadID, repairMessageID, 2, 1)
	}
	result, warnings, parseErr := parseQualityResultWithWarnings(repaired, input)
	if parseErr != nil {
		c.logValidationFailure("PRD 质量审查 JSON 修复", input.GateUserID, parseErr, repaired)
		if repairTimeoutRecovery {
			return nil, enrichLimenError(platformExecutionTimeout(), threadID, repairMessageID, 2, 1)
		}
		return nil, &LimenExecutionError{Code: "AI_RESULT_PARSE_FAILED", Message: "response remained invalid after one format repair", ThreadID: threadID, FormatRepairMessageID: repairMessageID, RunCount: 2, FormatRepairCount: 1}
	}
	c.logQualityAcceptanceWarnings("PRD 质量审查 JSON 修复", input.GateUserID, warnings)
	return &QualityLimenExecution{Result: result, ThreadID: threadID}, nil
}

func (c *LimenClient) RecoverQuality(ctx context.Context, input QualityExecutionInput, threadID, messageID, gateUserID string) (*QualityLimenExecution, error) {
	ctx = ContextWithLimenCodriveToken(ctx, input.CodriveToken)
	outputPath := qualityOutputPath(messageID, input.TaskID)
	content, err := c.downloadThreadFile(ctx, threadID, gateUserID, outputPath, "PRD 质量审查历史结果恢复")
	if err != nil {
		return nil, enrichLimenError(err, threadID, "", 0, 0)
	}
	result, warnings, parseErr := parseQualityResultWithWarnings(content, input)
	if parseErr == nil {
		c.logQualityAcceptanceWarnings("PRD 质量审查历史结果恢复", gateUserID, warnings)
		return &QualityLimenExecution{Result: result, ThreadID: threadID}, nil
	}
	c.logValidationFailure("PRD 质量审查历史结果恢复", gateUserID, parseErr, content)
	repairMessageID, idErr := NewMessageID()
	if idErr != nil {
		return nil, &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: idErr.Error(), ThreadID: threadID}
	}
	repairOutputPath := qualityOutputPath(repairMessageID, input.TaskID)
	repairPrompt := qualityRepairPrompt(input, content, parseErr, repairOutputPath)
	repaired, _, repairErr := c.runWait(ctx, threadID, input.TraceID, repairMessageID, gateUserID, repairOutputPath, repairPrompt, "PRD 质量审查历史结果 JSON 修复")
	if repairErr != nil {
		return nil, enrichLimenError(repairErr, threadID, repairMessageID, 1, 1)
	}
	result, warnings, parseErr = parseQualityResultWithWarnings(repaired, input)
	if parseErr != nil {
		c.logValidationFailure("PRD 质量审查历史结果 JSON 修复", gateUserID, parseErr, repaired)
		return nil, &LimenExecutionError{
			Code: "AI_RESULT_PARSE_FAILED", Message: "recovered quality review result remained invalid after one format repair",
			ThreadID: threadID, FormatRepairMessageID: repairMessageID, RunCount: 1, FormatRepairCount: 1,
		}
	}
	c.logQualityAcceptanceWarnings("PRD 质量审查历史结果 JSON 修复", gateUserID, warnings)
	return &QualityLimenExecution{Result: result, ThreadID: threadID}, nil
}

func qualityReviewBlocks(input QualityExecutionInput, outputPath string) []any {
	blocks := []any{map[string]any{"type": "text", "text": qualityReviewPrompt(input, outputPath)}}
	for _, image := range input.Document.Images {
		if image.Skipped != "" || len(image.Data) == 0 {
			continue
		}
		blocks = append(blocks,
			map[string]any{"type": "text", "text": "\n" + image.ID + "：以下图片位于 PRD 中同名占位符处。"},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + image.MIMEType + ";base64," + base64.StdEncoding.EncodeToString(image.Data)}},
		)
	}
	return blocks
}

func qualityOutputPath(messageID, workItemID string) string {
	return "/mnt/user-data/outputs/prd-quality-review-" + strings.ToLower(strings.TrimSpace(messageID)) + "-" + strings.ToLower(strings.TrimSpace(workItemID)) + ".json"
}

func qualityReviewPrompt(input QualityExecutionInput, outputPath string) string {
	previousJSON := qualityPreviousRoundSummaryJSON(input)
	sourceJSON, _ := json.Marshal(input.Source)
	warningsJSON, _ := json.Marshal(input.Document.Warnings)
	informationContext := qualityInformationContextPrompt(input)
	documentSection := qualityReviewDocumentSection(input)
	return fmt.Sprintf(`请独占执行 prd-quality-review Skill，对本消息中的完整 PRD 进行第 %d 轮质量评分。结果文件中禁止包含分析、推理、确认语、Markdown 围栏或前后说明；文件首字符必须是 { 且末字符必须是 }，内容只能是 Schema v1.2 JSON。

平台固定元数据（必须逐值复制，禁止推算或改写）：
- meta.taskId=%q
- meta.roundNo=%d
- meta.skillVersion=%q
- meta.standardVersion=%q
- meta.environment="platform"
- meta.owner=%q
- source=%s%s

%s

续轮规则：
1. 旧问题沿用原 Q 编号；新问题只允许从历史最大编号后继续追加，禁止整体重排。
2. 上轮已写入但仍不合格的问题可恢复 pending，必须在 statusNote 说明“上次处理后仍不通过”的具体原因。
3. 所有历史 Q 都必须继续返回；初轮 finding 必须为 pending，后续状态只能与平台处理记录一致。
4. 平台已标记 not_applicable 的问题必须保持 not_applicable，statusNote 必须逐字复制平台原因，不得恢复 pending。
5. suggestion 是只读的总体建议；可执行草稿只能放在 writePlan.changes[].newContent。
6. manual_decision 与 no_write 的 changes 必须为空；structured_patch 必须满足 Skill 的低风险门禁。
7. score.total、percentage、perspectives、counts、conclusion、reviewable 必须严格按当前 pending findings 的严重度和岗位重新计算，不得沿用旧分数。
8. 图片占位符 [PRD_IMAGE_NNN] 对应本消息后续的多模态图片块。图片读取失败清单只表示未读取，禁止声称已审查其视觉内容。
9. 所有 finding（包括历史问题）都必须重新基于本轮当前 PRD 正文定位。locations[].quote 必须逐字复制当前 PRD 中存在的连续原文；headingPath、lineStart、lineEnd 和 excerpt 也必须按当前正文重建，禁止复用上一轮已经失效的定位。structured_patch 的 expectedTargetText 必须与所选 location 对应，并且在当前正文中唯一出现。
10. 一个 finding 只表示一个可独立解决、独立关闭的质量缺口。两部分需要不同答案、处理一部分后另一部分仍存在，或写入模式不同时必须拆分；AI 草稿仅是同一人工决策的辅助时不拆分。
11. 同一缺口的多处证据放在同一 finding.locations；真正修改的位置由 writePlan.changes[].locationIndex 指定。完全缺失的内容必须使用 insert_after 指向最近章节，不得绑定无关原文。
12. 页面/模块范围、Web/APP/H5/服务端（机器值 BE）等涉及端范围、站点/业务线范围是不同维度，不得因为属于同一标准条目就合并。带“适用时”或依赖业务场景的项目必须先找到 PRD、平台确认字段或附件中的适用证据；无证据时跳过，不生成 finding。
13. “需要用户确认”不是选择 manual_decision 的理由；当完整内容能由当前 PRD 或平台确认字段推导且满足安全门禁时，使用 structured_patch。只有真实业务事实或最终决策缺失时才使用 manual_decision。
14. writePlan.manualItems 必须始终存在。manual_decision 至少返回一项，按用户实际需要补充的位置拆成 1、2、3、4；每项包含稳定 itemId、明确 instruction 和对应 locationIndex。同一根因仍保留为一个 finding、一次编辑，不得按补充位置机械拆成多个 finding。structured_patch 与 no_write 的 manualItems 必须为空数组。
15. manualItems 的每一项应尽量指向对应的小标题或正文块，禁止在已有精确小标题时只定位整个父级大章节；内容完全缺失时定位最近父标题。同一 locationIndex 可被多项复用。

上一轮紧凑状态（仅用于延续 Q 编号和核对处理结果；不含旧分数、旧定位和旧补丁）：%s
图片处理警告：%s

%s%s`, input.RoundNo, input.TaskID, input.RoundNo, QualitySkillVersion, QualityStandardVersion, input.Owner, string(sourceJSON), informationContext, qualitySchemaContractPrompt(), previousJSON, string(warningsJSON), documentSection, reviewArtifactInstructions(outputPath))
}

func qualityReviewDocumentSection(input QualityExecutionInput) string {
	if input.Source.SourceType == QualitySourceLark {
		objType := ""
		if input.Source.ObjType != nil {
			objType = strings.TrimSpace(*input.Source.ObjType)
		}
		sourceURL := ""
		if input.Source.SourceURL != nil {
			sourceURL = strings.TrimSpace(*input.Source.SourceURL)
		}
		wikiStep := ""
		if objType == QualityLarkObjWiki {
			wikiStep = `
当 source.objType=wiki 时，必须先调用 wiki_v2_space_getNode（只读）解析 source.sourceId（wiki node token），得到真实 obj_type 与 obj_token 后再按真实类型拉取正文；输出 JSON 的 source 字段仍必须逐值复制平台输入（保持 objType=wiki、sourceUrl 不变）。`
		}
		return fmt.Sprintf(`PRD 正文未内嵌在本消息中。
请独占使用只读 Lark MCP，按 source.sourceType=lark、source.objType=%q、source.sourceUrl=%q、source.sourceId=%q 拉取当前云文档后再评分。
禁止调用任何写文档、写单元格、改记录或改权限工具。%s
定位优先使用类型专属锚点（docx.blockId / sheet.sheetId+range / bitable.tableId+recordId+fieldId）；不得假装已读取未拉取成功的正文。`, objType, sourceURL, input.Source.SourceID, wikiStep)
	}
	return fmt.Sprintf(`PRD 正文开始：
---
%s
---
PRD 正文结束。`, input.Document.Text)
}

func qualitySchemaContractPrompt() string {
	return `Schema v1.2 精简字段契约（仅约束输出字段与层级，不得将本契约当作审查依据）：
- root 只能包含: schemaVersion, reviewState, meta, source, classification, score, findings, messages
- meta: taskId, roundNo, reviewedAt, skillVersion, standardVersion, environment, owner
- source: sourceId, title, sourceType, objType, sourceUrl, sourceVersion, snapshotId, contentHash
- source.sourceType: markdown | lark | rich_text_html | plain_text | unknown
- source.objType: 当 sourceType=lark 时为 docx | wiki | sheet | bitable | minutes；非 lark 时必须为 null
- classification: documentShape, complexity, requirementTypes, scopeSummary
- score: total, percentage, passThreshold, perspectives, conclusion, reviewable, counts, failureReasons
- score.perspectives: PD, RD, QC, COMPLIANCE
- score.counts: confirmed, notApplicable, pending, withdrawnFalsePositive, total
- findings[]: id, title, severity, deduction, role, standards, tags, status, statusNote, locationLabel, locations, excerpt, suggestion, rationale, writePlan；可选 documentRef
- findings[].standards[]: section, label
- findings[].locations[]: kind, headingPath, blockId, lineStart, lineEnd, quote, occurrence, confidence；按需可选 sheetId/range、tableId/recordId/fieldId、segmentId、documentRef
- findings[].documentRef / locations[].documentRef: documentId, title, sourceUrl, objType, role(primary|reference)
- findings[].writePlan: planId, mode, riskLevel, reason, sourceGuard, manualItems, changes
- sourceGuard: snapshotId, contentHash, sourceVersion
- manualItems[]: itemId, instruction, locationIndex
- changes[]: changeId, action, locationIndex, expectedTargetText, newContent, contentFormat, changeSummary
- contentFormat: markdown | rich_text_html | plain_text | lark_docx_blocks | lark_sheet_values | lark_bitable_record（必须与 sourceType/objType 匹配；minutes 禁止 structured_patch）
- findings 和 messages 始终为数组；completed 时 score 为对象，非 completed 时 score 为 null。
- 禁止输出旧字段 scores、root.counts、root.conclusion 或 changes[].operation；必须分别使用 score、score.counts、score.conclusion 和 changes[].action。
- previousWriteMode 和 resolution 仅属于“上一轮紧凑状态”输入，禁止复制到本轮 findings。`
}

func qualityPreviousRoundSummaryJSON(input QualityExecutionInput) string {
	if input.Previous == nil {
		return "null"
	}
	resolutions := make(map[string]qualityResolutionSummary, len(input.Resolutions))
	for _, resolution := range input.Resolutions {
		resolutions[resolution.FindingID] = qualityResolutionSummary{Action: resolution.Action, Reason: resolution.Reason}
	}
	summary := qualityPreviousRoundSummary{
		RoundNo:  input.Previous.Meta.RoundNo,
		Findings: make([]qualityPreviousFindingSummary, 0, len(input.Previous.Findings)),
	}
	for _, finding := range input.Previous.Findings {
		item := qualityPreviousFindingSummary{
			ID: finding.ID, Title: finding.Title, Severity: finding.Severity, Role: finding.Role,
			Standards: finding.Standards, Status: finding.Status, StatusNote: finding.StatusNote,
			Rationale: finding.Rationale, PreviousWriteMode: finding.WritePlan.Mode,
		}
		if resolution, exists := resolutions[finding.ID]; exists {
			item.Resolution = &resolution
		}
		summary.MaxFindingNo = max(summary.MaxFindingNo, qualityNumericID(finding.ID))
		summary.Findings = append(summary.Findings, item)
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return "null"
	}
	return string(data)
}

func qualityInformationContextPrompt(input QualityExecutionInput) string {
	lines := make([]string, 0, 3)
	if requirementType := strings.TrimSpace(input.RequirementType); requirementType != "" {
		lines = append(lines, fmt.Sprintf(`- 平台信息审查确认的需求类型=%q（只用于分类路由，不得视为 PRD 正文已经包含该信息，禁止自行改写）`, requirementType))
	}
	if complexity := strings.TrimSpace(input.Complexity); complexity != "" {
		lines = append(lines, fmt.Sprintf(`- 平台信息审查确认的复杂度=%q（只用于复杂度基线，不得视为 PRD 正文已经包含该信息，禁止自行改写）`, complexity))
	}
	if len(input.ClientTypes) > 0 {
		clientTypesJSON, _ := json.Marshal(input.ClientTypes)
		lines = append(lines, fmt.Sprintf(`- 平台信息审查确认的涉及端=%s（这是可信的平台上下文；不代表 PRD 正文已写明。若 PRD 未写，应作为独立缺口，使用该确认值生成 structured_patch。BE 表示“服务端”；finding 的 title、tags、suggestion、rationale、statusNote 及 PRD 写入内容必须使用“服务端”，不得直接展示 BE）`, string(clientTypesJSON)))
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n" + strings.Join(lines, "\n")
}

func qualityRepairPrompt(input QualityExecutionInput, invalidResponse string, validationErr error, outputPath string) string {
	reason := "未知校验错误"
	if validationErr != nil {
		reason = validationErr.Error()
	}
	invalidResponse = strings.TrimSpace(invalidResponse)
	if invalidResponse == "" {
		invalidResponse = "（上一条响应未能提取，请直接修复同一线程中的上一条 AI 响应。）"
	}
	encodedInvalidResponse, _ := json.Marshal(invalidResponse)
	return fmt.Sprintf(`上一条结果文件没有通过 PRD 质量审查校验。请执行唯一一次 JSON 自动修复，不重新审查、复述 PRD、枚举正文或计算行号。

具体失败原因：%s

%s

修复要求：
1. 只修复 JSON 格式和校验错误；除解决具体失败原因所必需的字段外，保持上一条响应的审查结论、finding 内容及评分依据不变。
2. 结果文件只能包含一个完整、可解析且符合 Schema v1.2 的 JSON 对象；不要 Markdown 围栏、分析过程或任何前后说明。
3. 固定 schemaVersion=%s、skillVersion=%s、standardVersion=%s、taskId=%s、roundNo=%d。
4. 分数、counts、Q 编号、writePlan/sourceGuard 及所有必填字段必须自洽。
5. JSON 字符串值内部出现的双引号必须转义为 \"；若只是自然语言说明，优先改写为中文引号或“涉及端为 web”等不含内部双引号的表达。
6. 旧结构缺少契约必填字段时，只能从同一 Thread 的原始审查请求与响应补齐；不得借机新增、删除或改写 finding 结论。

待修复的上一条 AI 响应开始（以下内容使用 JSON string literal 编码；读取其字符串值后，输出修复后的 JSON object）：
---
%s
---
待修复的上一条 AI 响应结束。%s`, reason, qualitySchemaContractPrompt(), QualitySchemaVersion, QualitySkillVersion, QualityStandardVersion, input.TaskID, input.RoundNo, string(encodedInvalidResponse), reviewArtifactInstructions(outputPath))
}

func parseQualityResult(content string, input QualityExecutionInput) (QualityAIResult, error) {
	result, _, err := parseQualityResultWithWarnings(content, input)
	return result, err
}

func parseQualityResultWithWarnings(content string, input QualityExecutionInput) (QualityAIResult, []string, error) {
	var result QualityAIResult
	payload, err := extractQualityJSONObject(content)
	if err != nil {
		return result, nil, fmt.Errorf("quality response is not valid Schema v1.2 JSON: %w", err)
	}
	if err := validateQualityJSONShape(payload); err != nil {
		return result, nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, nil, fmt.Errorf("quality response is not valid Schema v1.2 JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return result, nil, fmt.Errorf("quality response must contain exactly one JSON object")
	}
	warnings, err := acceptQualityResult(&result, input)
	if err != nil {
		return result, warnings, err
	}
	return result, warnings, nil
}

func extractQualityJSONObject(content string) ([]byte, error) {
	payload, err := extractSingleJSONObject(content)
	if err != nil {
		return nil, err
	}
	return payload, nil
}

func validateQualityJSONShape(payload []byte) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(payload, &root); err != nil {
		return fmt.Errorf("quality response is not valid Schema v1.2 JSON: %w", err)
	}
	if err := requireQualityFields(root, "root", "schemaVersion", "reviewState", "meta", "source", "classification", "score", "findings", "messages"); err != nil {
		return err
	}
	for key, fields := range map[string][]string{
		"meta":           {"taskId", "roundNo", "reviewedAt", "skillVersion", "standardVersion", "environment", "owner"},
		"source":         {"sourceId", "title", "sourceType", "sourceUrl", "sourceVersion", "snapshotId", "contentHash"},
		"classification": {"documentShape", "complexity", "requirementTypes", "scopeSummary"},
	} {
		object, err := qualityJSONObject(root[key], key)
		if err != nil {
			return err
		}
		if err := requireQualityFields(object, key, fields...); err != nil {
			return err
		}
	}
	if !bytes.Equal(bytes.TrimSpace(root["score"]), []byte("null")) {
		score, err := qualityJSONObject(root["score"], "score")
		if err != nil {
			return err
		}
		if err := requireQualityFields(score, "score", "total", "percentage", "passThreshold", "perspectives", "conclusion", "reviewable", "counts", "failureReasons"); err != nil {
			return err
		}
		perspectives, err := qualityJSONObject(score["perspectives"], "score.perspectives")
		if err != nil {
			return err
		}
		if err := requireQualityFields(perspectives, "score.perspectives", "PD", "RD", "QC", "COMPLIANCE"); err != nil {
			return err
		}
		counts, err := qualityJSONObject(score["counts"], "score.counts")
		if err != nil {
			return err
		}
		if err := requireQualityFields(counts, "score.counts", "confirmed", "notApplicable", "pending", "withdrawnFalsePositive", "total"); err != nil {
			return err
		}
	}
	var findings []map[string]json.RawMessage
	if err := json.Unmarshal(root["findings"], &findings); err != nil {
		return fmt.Errorf("quality findings must be an array")
	}
	for index, finding := range findings {
		prefix := fmt.Sprintf("findings[%d]", index)
		if err := requireQualityFields(finding, prefix, "id", "title", "severity", "deduction", "role", "standards", "tags", "status", "statusNote", "locationLabel", "locations", "excerpt", "suggestion", "rationale", "writePlan"); err != nil {
			return err
		}
		var locations []map[string]json.RawMessage
		if err := json.Unmarshal(finding["locations"], &locations); err != nil {
			return fmt.Errorf("%s.locations must be an array", prefix)
		}
		for locationIndex, location := range locations {
			if err := requireQualityFields(location, fmt.Sprintf("%s.locations[%d]", prefix, locationIndex), "kind", "headingPath", "blockId", "lineStart", "lineEnd", "quote", "occurrence", "confidence"); err != nil {
				return err
			}
		}
		plan, err := qualityJSONObject(finding["writePlan"], prefix+".writePlan")
		if err != nil {
			return err
		}
		if err := requireQualityFields(plan, prefix+".writePlan", "planId", "mode", "riskLevel", "reason", "sourceGuard", "manualItems", "changes"); err != nil {
			return err
		}
		guard, err := qualityJSONObject(plan["sourceGuard"], prefix+".writePlan.sourceGuard")
		if err != nil {
			return err
		}
		if err := requireQualityFields(guard, prefix+".writePlan.sourceGuard", "snapshotId", "contentHash", "sourceVersion"); err != nil {
			return err
		}
		var manualItems []map[string]json.RawMessage
		if err := json.Unmarshal(plan["manualItems"], &manualItems); err != nil {
			return fmt.Errorf("%s.writePlan.manualItems must be an array", prefix)
		}
		for itemIndex, item := range manualItems {
			if err := requireQualityFields(item, fmt.Sprintf("%s.writePlan.manualItems[%d]", prefix, itemIndex), "itemId", "instruction", "locationIndex"); err != nil {
				return err
			}
		}
		var changes []map[string]json.RawMessage
		if err := json.Unmarshal(plan["changes"], &changes); err != nil {
			return fmt.Errorf("%s.writePlan.changes must be an array", prefix)
		}
		for changeIndex, change := range changes {
			if err := requireQualityFields(change, fmt.Sprintf("%s.writePlan.changes[%d]", prefix, changeIndex), "changeId", "action", "locationIndex", "expectedTargetText", "newContent", "contentFormat", "changeSummary"); err != nil {
				return err
			}
		}
	}
	return nil
}

func qualityJSONObject(raw json.RawMessage, name string) (map[string]json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, fmt.Errorf("quality %s must be an object", name)
	}
	return object, nil
}

func requireQualityFields(object map[string]json.RawMessage, name string, fields ...string) error {
	for _, field := range fields {
		if _, exists := object[field]; !exists {
			return fmt.Errorf("quality %s is missing required field %s", name, field)
		}
	}
	return nil
}

// acceptQualityResult keeps transport/schema failures strict, but treats
// model-produced derived fields and display-only locations as recoverable.
// Automatic writeback remains protected by the document and artifact guards.
func acceptQualityResult(result *QualityAIResult, input QualityExecutionInput) ([]string, error) {
	warnings := make([]string, 0)
	warn := func(message string) {
		warnings = append(warnings, message)
	}

	if result.SchemaVersion != QualitySchemaVersion || result.Meta.SkillVersion != QualitySkillVersion || result.Meta.StandardVersion != QualityStandardVersion {
		warn("schema/skill/standard version was replaced with platform values")
	}
	result.SchemaVersion = QualitySchemaVersion
	result.Meta.TaskID = input.TaskID
	result.Meta.RoundNo = input.RoundNo
	result.Meta.SkillVersion = QualitySkillVersion
	result.Meta.StandardVersion = QualityStandardVersion
	result.Meta.Environment = "platform"
	owner := input.Owner
	result.Meta.Owner = &owner
	if _, err := time.Parse(time.RFC3339, result.Meta.ReviewedAt); err != nil {
		warn("invalid reviewedAt was replaced with platform time")
		result.Meta.ReviewedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if result.Source.SourceID != input.Source.SourceID || result.Source.Title != input.Source.Title || result.Source.SourceType != input.Source.SourceType ||
		!nullableEqual(result.Source.ObjType, input.Source.ObjType) ||
		!nullableEqual(result.Source.SourceURL, input.Source.SourceURL) || !nullableEqual(result.Source.SnapshotID, input.Source.SnapshotID) ||
		!nullableEqual(result.Source.ContentHash, input.Source.ContentHash) || !nullableEqual(result.Source.SourceVersion, input.Source.SourceVersion) {
		warn("source metadata was replaced with the current platform snapshot")
	}
	result.Source = input.Source

	if result.ReviewState != "completed" {
		if result.ReviewState != "insufficient_material" && result.ReviewState != "awaiting_classification" {
			return warnings, fmt.Errorf("invalid reviewState")
		}
		result.Score = nil
		result.Findings = []QualityFinding{}
		if len(result.Messages) == 0 {
			result.Messages = []string{"AI 未能完成本轮 PRD 质量评分"}
		}
		return warnings, nil
	}
	if result.Score == nil {
		return warnings, fmt.Errorf("completed review requires score")
	}
	if result.Score.Percentage < 0 || result.Score.Percentage > 100 {
		return warnings, fmt.Errorf("score percentage must be between 0 and 100")
	}
	normalizeQualityClassification(&result.Classification, input, warn)
	if err := normalizeQualityFindings(result, input, warn); err != nil {
		return warnings, err
	}
	normalizeQualityScore(result.Score, result.Findings, warn)
	if result.Messages == nil {
		result.Messages = []string{}
	}
	return warnings, nil
}

func normalizeQualityClassification(classification *QualityClassification, input QualityExecutionInput, warn func(string)) {
	if !oneOf(classification.DocumentShape, "prd", "change_request", "light_prd", "research_or_design_substitute", "empty_or_one_sentence", "link_only", "undetermined") {
		warn("invalid documentShape was normalized to undetermined")
		classification.DocumentShape = "undetermined"
	}
	if oneOf(input.Complexity, "L1", "L2", "L3", "L4") {
		if classification.Complexity == nil || *classification.Complexity != input.Complexity {
			warn("classification complexity was replaced with the information-review value")
		}
		complexity := input.Complexity
		classification.Complexity = &complexity
	} else if classification.Complexity == nil || !oneOf(*classification.Complexity, "L1", "L2", "L3", "L4") {
		warn("invalid classification complexity was normalized to L1")
		complexity := "L1"
		classification.Complexity = &complexity
	}
	allowed := make([]string, 0, len(classification.RequirementTypes))
	seen := map[string]struct{}{}
	for _, requirementType := range classification.RequirementTypes {
		if !oneOf(requirementType,
			"PAGE_UI_CONTENT_SEO_I18N", "PLATFORM_CONFIG_INFRA_UNIFICATION", "COMPLIANCE_RISK_USER_GOVERNANCE",
			"TRADING_ORDER_STRATEGY", "MARKET_DATA_ASSET_LISTING", "REGISTRATION_LOGIN_KYC_SECURITY",
			"ASSET_FUNDS_ACCOUNT_PAYMENT_FIAT", "GROWTH_MARKETING_OPERATION_CAMPAIGN", "ONCHAIN_WEB3_WALLET_CONTRACT",
			"AI_GATEWAY_COST_INTERNAL_TOOL", "SITE_BUILDING_CROSS_SITE_INTEGRATION", "OTHER") {
			warn("unknown classification requirement type was ignored")
			continue
		}
		if _, exists := seen[requirementType]; exists {
			continue
		}
		seen[requirementType] = struct{}{}
		allowed = append(allowed, requirementType)
	}
	if len(allowed) == 0 {
		warn("missing classification requirement type was normalized to OTHER")
		allowed = []string{"OTHER"}
	}
	classification.RequirementTypes = allowed
}

func normalizeQualityFindings(result *QualityAIResult, input QualityExecutionInput, warn func(string)) error {
	previous := map[string]QualityFinding{}
	previousMax := 0
	if input.Previous != nil {
		for _, finding := range input.Previous.Findings {
			previous[finding.ID] = finding
			previousMax = max(previousMax, qualityNumericID(finding.ID))
		}
	}
	resolutions := map[string]QualityResolution{}
	for _, resolution := range input.Resolutions {
		resolutions[resolution.FindingID] = resolution
	}
	seen := make(map[string]struct{}, len(result.Findings))
	for index := range result.Findings {
		finding := &result.Findings[index]
		number := qualityNumericID(finding.ID)
		if number <= 0 {
			return fmt.Errorf("finding %d has invalid id", index)
		}
		if _, exists := seen[finding.ID]; exists {
			return fmt.Errorf("duplicate finding id %s", finding.ID)
		}
		seen[finding.ID] = struct{}{}
		if strings.TrimSpace(finding.Title) == "" || strings.TrimSpace(finding.Suggestion) == "" {
			return fmt.Errorf("finding %s requires title and suggestion", finding.ID)
		}
		if strings.TrimSpace(finding.Rationale) == "" {
			finding.Rationale = "AI 未提供详细判断依据"
			warn("finding " + finding.ID + " missing rationale was normalized")
		}
		if strings.TrimSpace(finding.Excerpt) == "" {
			finding.Excerpt = "（未提供可定位原文）"
			warn("finding " + finding.ID + " missing excerpt was normalized")
		}
		if strings.TrimSpace(finding.LocationLabel) == "" {
			finding.LocationLabel = "PRD"
		}
		if finding.Standards == nil {
			finding.Standards = []QualityStandardReference{}
		}
		if finding.Tags == nil {
			finding.Tags = []string{}
		}
		if !oneOf(finding.Severity, "veto", "block_development", "improvement") {
			warn("finding " + finding.ID + " invalid severity was normalized to improvement")
			finding.Severity = "improvement"
		}
		expectedDeduction := map[string]float64{"veto": 3, "block_development": 2, "improvement": .5}[finding.Severity]
		if finding.Deduction != expectedDeduction {
			warn("finding " + finding.ID + " deduction was normalized from severity")
			finding.Deduction = expectedDeduction
		}
		if !oneOf(finding.Role, "PD", "RD", "QC", "DESIGN", "COMPLIANCE") {
			warn("finding " + finding.ID + " invalid role was normalized to PD")
			finding.Role = "PD"
		}

		previousFinding, existed := previous[finding.ID]
		resolution, resolved := resolutions[finding.ID]
		switch {
		case resolved && resolution.Action == QualityResolutionNotApplicable:
			finding.Status = QualityFindingNotApplicable
			note := resolution.Reason
			finding.StatusNote = &note
		case !existed:
			finding.Status = QualityFindingPending
			finding.StatusNote = nil
		case previousFinding.Status != QualityFindingPending && !resolved:
			finding.Status = previousFinding.Status
			finding.StatusNote = previousFinding.StatusNote
		case resolved && resolution.Action == QualityResolutionApplied:
			if finding.Status != QualityFindingPending && finding.Status != QualityFindingConfirmed {
				finding.Status = QualityFindingPending
				finding.StatusNote = nil
				warn("finding " + finding.ID + " status was normalized to pending after writeback")
			}
			if finding.Status == QualityFindingPending && (finding.StatusNote == nil || strings.TrimSpace(*finding.StatusNote) == "") {
				note := "上次处理后 AI 仍判定该问题未通过"
				finding.StatusNote = &note
				warn("finding " + finding.ID + " reopened without statusNote; a fallback note was added")
			}
		case previousFinding.Status == QualityFindingPending && !resolved:
			if finding.Status != QualityFindingPending {
				warn("finding " + finding.ID + " status change without a platform resolution was ignored")
			}
			finding.Status = QualityFindingPending
			finding.StatusNote = nil
		case !oneOf(finding.Status, QualityFindingPending, QualityFindingConfirmed, QualityFindingNotApplicable, QualityFindingWithdrawnFalsePositive):
			finding.Status = QualityFindingPending
			finding.StatusNote = nil
			warn("finding " + finding.ID + " invalid status was normalized to pending")
		}

		normalizeQualityWritePlan(finding, result, input, warn)
	}
	if input.Previous == nil {
		for i, finding := range result.Findings {
			if qualityNumericID(finding.ID) != i+1 {
				return fmt.Errorf("initial finding ids must start at Q-01 and be continuous")
			}
		}
	} else {
		for _, finding := range result.Findings {
			if _, existed := previous[finding.ID]; !existed && qualityNumericID(finding.ID) <= previousMax {
				return fmt.Errorf("new finding %s must be appended after historical max", finding.ID)
			}
		}
		for _, historical := range input.Previous.Findings {
			if _, exists := seen[historical.ID]; exists {
				continue
			}
			warn("historical finding " + historical.ID + " was restored from the previous round")
			historical.WritePlan.PlanID = fmt.Sprintf("WP-%s-R%d", historical.ID, input.RoundNo)
			historical.WritePlan.Mode = QualityWriteNone
			historical.WritePlan.RiskLevel = "high"
			historical.WritePlan.Reason = "AI 本轮遗漏历史问题，平台仅保留只读记录"
			historical.WritePlan.SourceGuard = qualitySourceGuardFromInput(input)
			historical.WritePlan.ManualItems = []QualityManualItem{}
			historical.WritePlan.Changes = []QualityPatchChange{}
			if resolution, exists := resolutions[historical.ID]; exists && resolution.Action == QualityResolutionNotApplicable {
				historical.Status = QualityFindingNotApplicable
				note := resolution.Reason
				historical.StatusNote = &note
			}
			result.Findings = append(result.Findings, historical)
		}
	}
	return nil
}

func normalizeQualityWritePlan(finding *QualityFinding, result *QualityAIResult, input QualityExecutionInput, warn func(string)) {
	plan := &finding.WritePlan
	plan.PlanID = fmt.Sprintf("WP-%s-R%d", finding.ID, input.RoundNo)
	plan.SourceGuard = qualitySourceGuardFromInput(input)
	if strings.TrimSpace(plan.Reason) == "" {
		plan.Reason = "AI 未提供写入方式说明"
	}
	if !oneOf(plan.RiskLevel, "low", "medium", "high") {
		plan.RiskLevel = "high"
	}
	if !oneOf(plan.Mode, QualityWriteStructured, QualityWriteManual, QualityWriteNone) {
		warn("finding " + finding.ID + " invalid write mode was downgraded to manual_decision")
		plan.Mode = QualityWriteManual
	}
	if finding.Status == QualityFindingNotApplicable || finding.Status == QualityFindingWithdrawnFalsePositive {
		plan.Mode = QualityWriteNone
		plan.ManualItems = []QualityManualItem{}
		plan.Changes = []QualityPatchChange{}
		return
	}
	if plan.Mode != QualityWriteStructured {
		if len(plan.Changes) > 0 {
			warn("finding " + finding.ID + " non-structured changes were discarded")
		}
		plan.Changes = []QualityPatchChange{}
		if plan.Mode == QualityWriteManual {
			normalizeQualityManualItems(finding, warn)
		} else {
			plan.ManualItems = []QualityManualItem{}
		}
		for _, location := range finding.Locations {
			if err := validateQualityLocationAgainstDocument(location, input.Document.Text); err != nil {
				warn("finding " + finding.ID + " display location was accepted: " + err.Error())
			}
		}
		return
	}
	if len(plan.ManualItems) > 0 {
		warn("finding " + finding.ID + " structured_patch manualItems were discarded")
	}
	plan.ManualItems = []QualityManualItem{}
	if err := validateQualityFinding(finding, result, input); err != nil {
		warn("finding " + finding.ID + " unsafe structured patch was downgraded: " + err.Error())
		plan.Mode = QualityWriteManual
		plan.RiskLevel = "high"
		plan.Reason = strings.TrimSpace(plan.Reason + "；自动写入定位未通过平台安全校验，请人工确认")
		plan.Changes = []QualityPatchChange{}
		normalizeQualityManualItems(finding, warn)
	}
}

func normalizeQualityManualItems(finding *QualityFinding, warn func(string)) {
	items := make([]QualityManualItem, 0, len(finding.WritePlan.ManualItems))
	for _, item := range finding.WritePlan.ManualItems {
		instruction := strings.TrimSpace(item.Instruction)
		if instruction == "" {
			warn("finding " + finding.ID + " empty manual item was discarded")
			continue
		}
		locationIndex := item.LocationIndex
		if locationIndex < 0 || locationIndex >= len(finding.Locations) {
			warn("finding " + finding.ID + " manual item location was normalized to the first location")
			locationIndex = 0
		}
		items = append(items, QualityManualItem{
			ItemID:        fmt.Sprintf("MI-%s-%02d", finding.ID, len(items)+1),
			Instruction:   instruction,
			LocationIndex: locationIndex,
		})
	}
	if len(items) == 0 {
		warn("finding " + finding.ID + " missing manualItems; suggestion was used as a fallback")
		instruction := strings.TrimSpace(finding.Suggestion)
		if instruction == "" {
			instruction = "请根据该问题补充或确认 PRD 内容"
		}
		items = []QualityManualItem{{
			ItemID:        fmt.Sprintf("MI-%s-01", finding.ID),
			Instruction:   instruction,
			LocationIndex: 0,
		}}
	}
	finding.WritePlan.ManualItems = items
}

func qualitySourceGuardFromInput(input QualityExecutionInput) QualitySourceGuard {
	return QualitySourceGuard{SnapshotID: input.Source.SnapshotID, ContentHash: input.Source.ContentHash, SourceVersion: input.Source.SourceVersion}
}

func normalizeQualityScore(score *QualityScore, findings []QualityFinding, warn func(string)) {
	if err := validateQualityScore(score, findings); err != nil {
		warn("score derived fields were normalized: " + err.Error())
	}
	derived := qualityScoreFromFindings(findings)
	*score = derived
}

func qualityScoreFromFindings(findings []QualityFinding) QualityScore {
	total := 10.0
	perspectives := map[string]float64{"PD": 10, "RD": 10, "QC": 10, "COMPLIANCE": 10}
	counts := QualityFindingCounts{Total: len(findings)}
	hasPendingCompliance := false
	hasPendingVeto := false
	for _, finding := range findings {
		switch finding.Status {
		case QualityFindingPending:
			counts.Pending++
			total -= finding.Deduction
			role := finding.Role
			if role == "DESIGN" {
				role = "PD"
			}
			if _, exists := perspectives[role]; exists {
				perspectives[role] -= finding.Deduction
			}
			hasPendingCompliance = hasPendingCompliance || finding.Role == "COMPLIANCE"
			hasPendingVeto = hasPendingVeto || finding.Severity == "veto"
		case QualityFindingConfirmed:
			counts.Confirmed++
		case QualityFindingNotApplicable:
			counts.NotApplicable++
		case QualityFindingWithdrawnFalsePositive:
			counts.WithdrawnFalsePositive++
		}
	}
	total = math.Max(0, math.Round(total*10)/10)
	percentage := int(math.Round(total * 10))
	conclusion := "incomplete"
	if percentage >= QualityPassScore {
		conclusion = "pass"
	} else if percentage >= 60 {
		conclusion = "needs_improvement"
	}
	reviewable := percentage >= QualityPassScore && !hasPendingVeto
	failureReasons := make([]string, 0, 2)
	if percentage < QualityPassScore {
		failureReasons = append(failureReasons, fmt.Sprintf("当前待处理问题扣分后总分为 %d，低于 %d 分", percentage, QualityPassScore))
	}
	if hasPendingVeto {
		failureReasons = append(failureReasons, "存在一票否决问题待处理")
	}
	result := QualityScore{
		Total: total, Percentage: percentage, PassThreshold: QualityPassScore,
		Perspectives: QualityPerspectives{
			PD: qualityClampScore(perspectives["PD"]), RD: qualityClampScore(perspectives["RD"]), QC: qualityClampScore(perspectives["QC"]),
		},
		Conclusion: conclusion, Reviewable: reviewable, Counts: counts, FailureReasons: failureReasons,
	}
	if hasPendingCompliance {
		value := qualityClampScore(perspectives["COMPLIANCE"])
		result.Perspectives.Compliance = &value
	}
	return result
}

func qualityClampScore(value float64) float64 {
	return math.Max(0, math.Min(10, math.Round(value*10)/10))
}

func validateQualityResult(result *QualityAIResult, input QualityExecutionInput) error {
	if result.SchemaVersion != QualitySchemaVersion || result.Meta.SkillVersion != QualitySkillVersion || result.Meta.StandardVersion != QualityStandardVersion {
		return fmt.Errorf("quality schema/skill/standard version mismatch")
	}
	if result.Meta.TaskID != input.TaskID || result.Meta.RoundNo != input.RoundNo || result.Meta.Environment != "platform" {
		return fmt.Errorf("quality meta does not match platform input")
	}
	if _, err := time.Parse(time.RFC3339, result.Meta.ReviewedAt); err != nil || result.Meta.Owner == nil || *result.Meta.Owner != input.Owner {
		return fmt.Errorf("quality reviewer metadata does not match platform input")
	}
	if result.Source.SourceID != input.Source.SourceID || result.Source.Title != input.Source.Title ||
		result.Source.SourceType != input.Source.SourceType ||
		!nullableEqual(result.Source.ObjType, input.Source.ObjType) ||
		!nullableEqual(result.Source.SourceURL, input.Source.SourceURL) ||
		!nullableEqual(result.Source.SnapshotID, input.Source.SnapshotID) || !nullableEqual(result.Source.ContentHash, input.Source.ContentHash) ||
		!nullableEqual(result.Source.SourceVersion, input.Source.SourceVersion) {
		return fmt.Errorf("quality source guard does not match platform snapshot")
	}
	if result.ReviewState != "completed" {
		if result.ReviewState != "insufficient_material" && result.ReviewState != "awaiting_classification" {
			return fmt.Errorf("invalid reviewState")
		}
		if result.Score != nil || len(result.Findings) != 0 || len(result.Messages) == 0 {
			return fmt.Errorf("non-completed review must have null score, no findings and messages")
		}
		return nil
	}
	if result.Score == nil {
		return fmt.Errorf("completed review requires score")
	}
	if result.Classification.Complexity == nil || len(result.Classification.RequirementTypes) == 0 {
		return fmt.Errorf("completed review requires classification")
	}
	if !oneOf(result.Classification.DocumentShape, "prd", "change_request", "light_prd", "research_or_design_substitute", "empty_or_one_sentence", "link_only", "undetermined") ||
		!oneOf(*result.Classification.Complexity, "L1", "L2", "L3", "L4") {
		return fmt.Errorf("completed review has invalid classification")
	}
	seenTypes := map[string]struct{}{}
	for _, requirementType := range result.Classification.RequirementTypes {
		if !oneOf(requirementType,
			"PAGE_UI_CONTENT_SEO_I18N", "PLATFORM_CONFIG_INFRA_UNIFICATION", "COMPLIANCE_RISK_USER_GOVERNANCE",
			"TRADING_ORDER_STRATEGY", "MARKET_DATA_ASSET_LISTING", "REGISTRATION_LOGIN_KYC_SECURITY",
			"ASSET_FUNDS_ACCOUNT_PAYMENT_FIAT", "GROWTH_MARKETING_OPERATION_CAMPAIGN", "ONCHAIN_WEB3_WALLET_CONTRACT",
			"AI_GATEWAY_COST_INTERNAL_TOOL", "SITE_BUILDING_CROSS_SITE_INTEGRATION", "OTHER") {
			return fmt.Errorf("completed review has invalid requirement type")
		}
		if _, exists := seenTypes[requirementType]; exists {
			return fmt.Errorf("completed review has duplicate requirement type")
		}
		seenTypes[requirementType] = struct{}{}
	}
	validationErrors := make([]error, 0, 3)
	if err := validateQualityScore(result.Score, result.Findings); err != nil {
		validationErrors = append(validationErrors, err)
	}
	if err := validateQualityFindings(result, input); err != nil {
		validationErrors = append(validationErrors, err)
	}
	if err := validateQualityStructuredPatchSequence(result, input); err != nil {
		validationErrors = append(validationErrors, err)
	}
	if len(validationErrors) > 0 {
		return errors.Join(validationErrors...)
	}
	return nil
}

func validateQualityScore(score *QualityScore, findings []QualityFinding) error {
	if score.PassThreshold != QualityPassScore || score.Total < 0 || score.Total > 10 || score.Percentage < 0 || score.Percentage > 100 {
		return fmt.Errorf("invalid score range or threshold")
	}
	if int(math.Round(score.Total*10)) != score.Percentage {
		return fmt.Errorf("percentage must equal total multiplied by 10")
	}
	if !oneOf(score.Conclusion, "pass", "needs_improvement", "incomplete") ||
		!validQualityPerspective(score.Perspectives.PD) || !validQualityPerspective(score.Perspectives.RD) || !validQualityPerspective(score.Perspectives.QC) ||
		(score.Perspectives.Compliance != nil && !validQualityPerspective(*score.Perspectives.Compliance)) {
		return fmt.Errorf("invalid score conclusion or perspectives")
	}
	counts := QualityFindingCounts{}
	expectedTotal := 10.0
	expectedPerspectives := map[string]float64{"PD": 10, "RD": 10, "QC": 10, "COMPLIANCE": 10}
	hasComplianceFinding := false
	hasPendingVeto := false
	for _, finding := range findings {
		switch finding.Status {
		case QualityFindingPending:
			counts.Pending++
			expectedTotal -= finding.Deduction
			role := finding.Role
			if role == "DESIGN" {
				role = "PD"
			}
			if _, exists := expectedPerspectives[role]; exists {
				expectedPerspectives[role] -= finding.Deduction
			}
			if finding.Role == "COMPLIANCE" {
				hasComplianceFinding = true
			}
			if finding.Severity == "veto" {
				hasPendingVeto = true
			}
		case QualityFindingConfirmed:
			counts.Confirmed++
		case QualityFindingNotApplicable:
			counts.NotApplicable++
		case QualityFindingWithdrawnFalsePositive:
			counts.WithdrawnFalsePositive++
		default:
			return fmt.Errorf("finding %s has invalid status", finding.ID)
		}
	}
	counts.Total = len(findings)
	if counts != score.Counts {
		return fmt.Errorf("score counts do not match findings")
	}
	expectedTotal = math.Max(0, expectedTotal)
	if score.Total != expectedTotal || score.Percentage != int(math.Round(expectedTotal*10)) {
		return fmt.Errorf("score total does not match pending finding deductions")
	}
	if score.Perspectives.PD != math.Max(0, expectedPerspectives["PD"]) ||
		score.Perspectives.RD != math.Max(0, expectedPerspectives["RD"]) ||
		score.Perspectives.QC != math.Max(0, expectedPerspectives["QC"]) {
		return fmt.Errorf("score perspectives do not match pending finding deductions")
	}
	if hasComplianceFinding {
		if score.Perspectives.Compliance == nil || *score.Perspectives.Compliance != math.Max(0, expectedPerspectives["COMPLIANCE"]) {
			return fmt.Errorf("compliance score does not match pending finding deductions")
		}
	} else if score.Perspectives.Compliance != nil && *score.Perspectives.Compliance != 10 {
		return fmt.Errorf("compliance score must be null or 10 when no compliance finding applies")
	}
	expectedConclusion := "incomplete"
	if expectedTotal >= 9 {
		expectedConclusion = "pass"
	} else if expectedTotal >= 6 {
		expectedConclusion = "needs_improvement"
	}
	if score.Conclusion != expectedConclusion {
		return fmt.Errorf("score conclusion does not match total")
	}
	expectedReviewable := expectedTotal >= 9 && !hasPendingVeto
	if score.Reviewable != expectedReviewable {
		return fmt.Errorf("score reviewable does not match total and veto findings")
	}
	if !score.Reviewable && len(score.FailureReasons) == 0 {
		return fmt.Errorf("non-reviewable score requires failureReasons")
	}
	return nil
}

func validateQualityFindings(result *QualityAIResult, input QualityExecutionInput) error {
	seen := make(map[string]struct{}, len(result.Findings))
	previousMax := 0
	previous := map[string]QualityFinding{}
	if input.Previous != nil {
		for _, finding := range input.Previous.Findings {
			previous[finding.ID] = finding
			previousMax = max(previousMax, qualityNumericID(finding.ID))
		}
	}
	newIDs := make([]int, 0)
	for index := range result.Findings {
		finding := &result.Findings[index]
		number := qualityNumericID(finding.ID)
		if number <= 0 || len(finding.Title) == 0 || len([]rune(finding.Title)) > 30 || len(finding.Locations) == 0 || len(finding.Standards) == 0 || len(finding.Tags) == 0 || strings.TrimSpace(finding.Suggestion) == "" || strings.TrimSpace(finding.Rationale) == "" || strings.TrimSpace(finding.Excerpt) == "" {
			return fmt.Errorf("finding %d is incomplete", index)
		}
		if _, exists := seen[finding.ID]; exists {
			return fmt.Errorf("duplicate finding id %s", finding.ID)
		}
		seen[finding.ID] = struct{}{}
		_, existed := previous[finding.ID]
		if !existed && finding.Status != QualityFindingPending {
			return fmt.Errorf("new finding %s must be pending", finding.ID)
		}
		if !existed && input.Previous != nil {
			if number <= previousMax {
				return fmt.Errorf("new finding %s must be appended after historical max", finding.ID)
			}
			newIDs = append(newIDs, number)
		}
		if err := validateQualityFinding(finding, result, input); err != nil {
			return err
		}
	}
	if input.Previous == nil {
		for i, finding := range result.Findings {
			if qualityNumericID(finding.ID) != i+1 {
				return fmt.Errorf("initial finding ids must start at Q-01 and be continuous")
			}
		}
	} else if len(newIDs) > 0 {
		sort.Ints(newIDs)
		for i, value := range newIDs {
			if value != previousMax+i+1 {
				return fmt.Errorf("new finding ids must be continuous after historical max")
			}
		}
	}
	if input.Previous != nil {
		for id := range previous {
			if _, exists := seen[id]; !exists {
				return fmt.Errorf("historical finding %s must remain in subsequent rounds", id)
			}
		}
	}
	for _, resolution := range input.Resolutions {
		if resolution.Action != QualityResolutionNotApplicable {
			continue
		}
		var finding QualityFinding
		exists := false
		for _, candidate := range result.Findings {
			if candidate.ID == resolution.FindingID {
				finding, exists = candidate, true
				break
			}
		}
		if !exists || finding.Status != QualityFindingNotApplicable || finding.StatusNote == nil || strings.TrimSpace(*finding.StatusNote) != strings.TrimSpace(resolution.Reason) || finding.WritePlan.Mode != QualityWriteNone {
			return fmt.Errorf("finding %s must preserve platform not_applicable resolution", resolution.FindingID)
		}
	}
	return nil
}

func validateQualityFinding(finding *QualityFinding, result *QualityAIResult, input QualityExecutionInput) error {
	resolutionByAction := map[string]bool{}
	for _, resolution := range input.Resolutions {
		if resolution.FindingID == finding.ID {
			resolutionByAction[resolution.Action] = true
		}
		if resolution.FindingID == finding.ID && resolution.Action == QualityResolutionApplied && finding.Status == QualityFindingPending && (finding.StatusNote == nil || strings.TrimSpace(*finding.StatusNote) == "") {
			return fmt.Errorf("finding %s reopened after writeback but has no statusNote", finding.ID)
		}
	}
	if previousFinding, existed := previousQualityFinding(input.Previous, finding.ID); existed {
		if previousFinding.Status != QualityFindingPending && finding.Status == QualityFindingPending &&
			(finding.StatusNote == nil || strings.TrimSpace(*finding.StatusNote) == "") {
			return fmt.Errorf("finding %s reopened after a resolved status but has no statusNote", finding.ID)
		}
		if finding.Status == QualityFindingConfirmed && previousFinding.Status != QualityFindingConfirmed && !resolutionByAction[QualityResolutionApplied] {
			return fmt.Errorf("finding %s cannot become confirmed without an applied resolution", finding.ID)
		}
		if finding.Status == QualityFindingNotApplicable && previousFinding.Status != QualityFindingNotApplicable && !resolutionByAction[QualityResolutionNotApplicable] {
			return fmt.Errorf("finding %s cannot become not_applicable without a platform resolution", finding.ID)
		}
		if finding.Status == QualityFindingWithdrawnFalsePositive && previousFinding.Status != QualityFindingWithdrawnFalsePositive {
			return fmt.Errorf("finding %s cannot be withdrawn without a platform resolution", finding.ID)
		}
	}
	expectedDeduction := map[string]float64{"veto": 3, "block_development": 2, "improvement": .5}[finding.Severity]
	if expectedDeduction == 0 || finding.Deduction != expectedDeduction {
		return fmt.Errorf("finding %s severity and deduction mismatch", finding.ID)
	}
	if finding.Status != QualityFindingPending && (finding.StatusNote == nil || strings.TrimSpace(*finding.StatusNote) == "") {
		return fmt.Errorf("finding %s resolved status requires statusNote", finding.ID)
	}
	if !oneOf(finding.Role, "PD", "RD", "QC", "DESIGN", "COMPLIANCE") || strings.TrimSpace(finding.LocationLabel) == "" {
		return fmt.Errorf("finding %s has invalid role or location label", finding.ID)
	}
	for _, standard := range finding.Standards {
		if strings.TrimSpace(standard.Section) == "" || strings.TrimSpace(standard.Label) == "" {
			return fmt.Errorf("finding %s has an invalid standard reference", finding.ID)
		}
	}
	for _, tag := range finding.Tags {
		if strings.TrimSpace(tag) == "" {
			return fmt.Errorf("finding %s has an empty tag", finding.ID)
		}
	}
	for _, location := range finding.Locations {
		if location.Kind != "exact" && location.Kind != "section" && location.Kind != "insert_after" {
			return fmt.Errorf("finding %s has invalid location kind", finding.ID)
		}
		if location.Confidence != "high" && location.Confidence != "medium" && location.Confidence != "low" {
			return fmt.Errorf("finding %s has invalid location confidence", finding.ID)
		}
		if location.Kind == "exact" && (location.Quote == nil || strings.TrimSpace(*location.Quote) == "") {
			return fmt.Errorf("finding %s exact location requires quote", finding.ID)
		}
		if location.LineStart != nil && *location.LineStart < 1 || location.LineEnd != nil && *location.LineEnd < 1 ||
			location.LineStart != nil && location.LineEnd != nil && *location.LineEnd < *location.LineStart {
			return fmt.Errorf("finding %s has invalid line range", finding.ID)
		}
		if (location.Kind == "section" || location.Kind == "insert_after") && len(location.HeadingPath) == 0 {
			return fmt.Errorf("finding %s section location requires headingPath", finding.ID)
		}
		if location.Kind == "insert_after" && location.Quote != nil {
			return fmt.Errorf("finding %s insert_after location must not have quote", finding.ID)
		}
		if input.Source.SourceType != QualitySourceLark {
			if err := validateQualityLocationAgainstDocument(location, input.Document.Text); err != nil {
				return fmt.Errorf("finding %s has invalid source location: %w", finding.ID, err)
			}
		}
	}
	plan := &finding.WritePlan
	if plan.PlanID != fmt.Sprintf("WP-%s-R%d", finding.ID, input.RoundNo) || strings.TrimSpace(plan.Reason) == "" {
		return fmt.Errorf("finding %s has invalid plan id/reason", finding.ID)
	}
	if !nullableEqual(plan.SourceGuard.SnapshotID, result.Source.SnapshotID) || !nullableEqual(plan.SourceGuard.ContentHash, result.Source.ContentHash) || !nullableEqual(plan.SourceGuard.SourceVersion, result.Source.SourceVersion) {
		return fmt.Errorf("finding %s sourceGuard mismatch", finding.ID)
	}
	if !oneOf(plan.RiskLevel, "low", "medium", "high") {
		return fmt.Errorf("finding %s has invalid write risk", finding.ID)
	}
	if plan.Mode != QualityWriteStructured {
		if plan.Mode != QualityWriteManual && plan.Mode != QualityWriteNone {
			return fmt.Errorf("finding %s has invalid write mode", finding.ID)
		}
		if len(plan.Changes) != 0 {
			return fmt.Errorf("finding %s non-structured plan must not contain changes", finding.ID)
		}
		if plan.Mode == QualityWriteNone && len(plan.ManualItems) != 0 {
			return fmt.Errorf("finding %s no_write plan must not contain manualItems", finding.ID)
		}
		if plan.Mode == QualityWriteManual {
			if len(plan.ManualItems) == 0 {
				return fmt.Errorf("finding %s manual_decision plan requires manualItems", finding.ID)
			}
			for i, item := range plan.ManualItems {
				if item.ItemID != fmt.Sprintf("MI-%s-%02d", finding.ID, i+1) || strings.TrimSpace(item.Instruction) == "" || item.LocationIndex < 0 || item.LocationIndex >= len(finding.Locations) {
					return fmt.Errorf("finding %s has an invalid manual item", finding.ID)
				}
			}
		}
		return nil
	}
	if len(plan.ManualItems) != 0 {
		return fmt.Errorf("finding %s structured plan must not contain manualItems", finding.ID)
	}
	if plan.RiskLevel != "low" || len(plan.Changes) == 0 || result.Source.ContentHash == nil {
		return fmt.Errorf("finding %s structured patch violates low-risk guard", finding.ID)
	}
	for i, change := range plan.Changes {
		if change.ChangeID != fmt.Sprintf("C-%02d", i+1) || change.LocationIndex < 0 || change.LocationIndex >= len(finding.Locations) || strings.TrimSpace(change.ExpectedTargetText) == "" || strings.TrimSpace(change.ChangeSummary) == "" {
			return fmt.Errorf("finding %s has invalid patch change", finding.ID)
		}
		if !oneOf(change.ContentFormat,
			QualityContentMarkdown, QualityContentRichTextHTML, QualityContentPlainText,
			QualityContentLarkDocxBlocks, QualityContentLarkSheetValues, QualityContentLarkBitableRecord) {
			return fmt.Errorf("finding %s has invalid patch content format", finding.ID)
		}
		expectedFormat := ExpectedPatchContentFormat(result.Source.SourceType, result.Source.ObjType)
		if expectedFormat == "" {
			return fmt.Errorf("finding %s structured patch is not supported for this source type", finding.ID)
		}
		formatOK := change.ContentFormat == expectedFormat
		// Accept legacy skill output that used rich_text_html for Lark docx.
		if !formatOK && expectedFormat == QualityContentLarkDocxBlocks && change.ContentFormat == QualityContentRichTextHTML {
			formatOK = true
		}
		if !formatOK {
			return fmt.Errorf("finding %s patch content format does not match source", finding.ID)
		}
		location := finding.Locations[change.LocationIndex]
		if location.Confidence != "high" {
			return fmt.Errorf("finding %s structured patch location is not high confidence", finding.ID)
		}
		if change.Action == QualityPatchDelete {
			if change.NewContent != nil {
				return fmt.Errorf("finding %s delete must have null newContent", finding.ID)
			}
		} else if change.Action == QualityPatchReplace || change.Action == QualityPatchInsertBefore || change.Action == QualityPatchInsertAfter {
			if change.NewContent == nil || strings.TrimSpace(*change.NewContent) == "" {
				return fmt.Errorf("finding %s write change requires newContent", finding.ID)
			}
		} else {
			return fmt.Errorf("finding %s has invalid patch action", finding.ID)
		}
		if (change.Action == QualityPatchReplace || change.Action == QualityPatchDelete) && (location.Quote == nil || change.ExpectedTargetText != *location.Quote) {
			return fmt.Errorf("finding %s target text does not match location quote", finding.ID)
		}
		locationTarget := ""
		if location.Quote != nil {
			locationTarget = *location.Quote
		} else if len(location.HeadingPath) > 0 {
			locationTarget = location.HeadingPath[len(location.HeadingPath)-1]
		}
		if change.ExpectedTargetText != locationTarget {
			return fmt.Errorf("finding %s target text does not match its selected location", finding.ID)
		}
		if result.Source.SourceType == "markdown" {
			if _, _, _, err := resolveMarkdownLocation(input.Document.Text, location, change.ExpectedTargetText); err != nil {
				return fmt.Errorf("finding %s patch target is not stable in source snapshot: %w", finding.ID, err)
			}
		} else if result.Source.SourceType != QualitySourceLark && strings.Count(input.Document.Text, change.ExpectedTargetText) != 1 {
			return fmt.Errorf("finding %s patch target is not unique in source snapshot", finding.ID)
		}
	}
	return nil
}

func validateQualityStructuredPatchSequence(result *QualityAIResult, input QualityExecutionInput) error {
	if result == nil || result.Source.SourceType != "markdown" {
		return nil
	}
	body := []byte(input.Document.Text)
	for _, finding := range result.Findings {
		if finding.Status != QualityFindingPending || finding.WritePlan.Mode != QualityWriteStructured {
			continue
		}
		updated, err := ApplyQualityChanges("md", body, finding, finding.WritePlan.Changes)
		if err != nil {
			return fmt.Errorf("finding %s conflicts with another structured patch: %w", finding.ID, err)
		}
		body = updated
	}
	return nil
}

func previousQualityFinding(previous *QualityAIResult, findingID string) (QualityFinding, bool) {
	if previous == nil {
		return QualityFinding{}, false
	}
	for _, finding := range previous.Findings {
		if finding.ID == findingID {
			return finding, true
		}
	}
	return QualityFinding{}, false
}

func validateQualityLocationAgainstDocument(location QualityLocation, document string) error {
	lineCount := 0
	if document != "" {
		lineCount = strings.Count(document, "\n") + 1
	}
	if location.LineStart != nil && (*location.LineStart > lineCount || location.LineEnd != nil && *location.LineEnd > lineCount) {
		return fmt.Errorf("line range is outside the source snapshot")
	}
	if location.Quote != nil && strings.TrimSpace(*location.Quote) != "" {
		count := strings.Count(document, *location.Quote)
		if count == 0 {
			return fmt.Errorf("quote does not exist in the source snapshot")
		}
		if location.Occurrence != nil {
			if *location.Occurrence < 1 || *location.Occurrence > count {
				return fmt.Errorf("quote occurrence is outside the source snapshot")
			}
		} else if count > 1 {
			return fmt.Errorf("repeated quote requires occurrence")
		}
	}
	if location.Kind == "section" || location.Kind == "insert_after" {
		if _, err := findMarkdownHeadingByPath(document, location.HeadingPath); err != nil {
			return fmt.Errorf("headingPath does not exist in the source snapshot")
		}
	}
	return nil
}

func qualityDocumentContainsHeading(document, heading string) bool {
	wanted := qualityNormalizeMarkdownHeading(heading)
	for _, line := range strings.Split(document, "\n") {
		if qualityNormalizeMarkdownHeading(line) == wanted {
			return true
		}
	}
	return false
}

func qualityNormalizeMarkdownHeading(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimSpace(strings.TrimLeft(value, "#"))
	value = strings.TrimSpace(strings.TrimRight(value, "#"))
	for {
		original := value
		for _, marker := range []string{"~~", "**", "__", "`"} {
			if strings.HasPrefix(value, marker) && strings.HasSuffix(value, marker) && len(value) >= len(marker)*2 {
				value = strings.TrimSpace(value[len(marker) : len(value)-len(marker)])
			}
		}
		if value == original {
			return value
		}
	}
}

func qualityNumericID(value string) int {
	match := qualityIDPattern.FindStringSubmatch(value)
	if len(match) != 2 {
		return 0
	}
	var number int
	_, _ = fmt.Sscanf(match[1], "%d", &number)
	return number
}

func nullableEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func validQualityPerspective(value float64) bool {
	return value >= 0 && value <= 10 && math.Abs(value*10-math.Round(value*10)) < 0.000001
}
