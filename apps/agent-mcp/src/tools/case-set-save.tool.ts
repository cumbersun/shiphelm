import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { getToolCallContext } from '../mcp/tool-call-context';
import type { ConfirmationSummary } from './confirmation/write-confirmation.service';
import { WriteConfirmationService } from './confirmation/write-confirmation.service';
import { previewText } from './confirmation/confirm-summary';
import { withConfirmToken } from './input-schema';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { caseSetSaveResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

/**
 * 用例管理（§8）写入口。与 .save 家族不同，backend 这条端点收**原始载荷**、回业务 DTO
 * （幂等靠 request_id，不走 {arguments, mcp_context} 写信封），所以不经 AgentWriteExecutor：
 * 确认门禁走 WriteConfirmationService（与 codrive.bug.batch_grant 同款），结果校验走读契约。
 */

const caseStepInput = z.object({
    sid: z.string().optional().describe('步骤稳定 ID。更新既有用例时带上可精确定位原步骤；新建时省略。'),
    step: z.string().describe('操作步骤。'),
    expected: z.string().describe('预期结果。'),
}).strict();

const caseInput = z.object({
    external_id: z.string().optional().describe(
        '调用方自己的用例标识（如 ATK 用例 key）。返回的 summary.display_no 以它为键；'
            + '带 set_id 更新时按它定位既有用例。',
    ),
    group_path: z.array(z.string()).optional().describe(
        '分组路径，按层级给名称数组，如 ["支付","退款"]。不存在的分组会沿路径自动创建；省略表示挂在集合根层。',
    ),
    title: z.string().describe('用例标题（必填）。'),
    precondition: z.string().optional().describe('前置条件。'),
    steps: z.array(caseStepInput).optional().describe('步骤列表，每条给 step（操作）与 expected（预期）。'),
    level: z.string().optional().describe('用例等级（如 P0）。可选值以 codrive.case_field_rule.list 返回的 fields 为准。'),
    test_object: z.string().optional().describe('测试对象。可选值以 codrive.case_field_rule.list 为准。'),
    test_type: z.string().optional().describe('测试类型。可选值以 codrive.case_field_rule.list 为准。'),
    custom_fields: z.record(z.string()).optional().describe(
        '业务线自定义字段 {field_key: 值}。字段清单、必填项与可选值先用 codrive.case_field_rule.list 查。',
    ),
    tags: z.array(z.string()).optional().describe(
        '标签名列表。未知标签按业务线 unknown_tag_policy 处理（策略与现有标签见 codrive.case_field_rule.list）。',
    ),
}).strict();

const caseSetSaveInput = {
    // ≤128 字符的长度规则由后端唯一裁决（authorization-boundary 守着这条边界），这里只写进 describe。
    request_id: z.string().trim().nonempty().describe(
        '幂等键（必填，≤128 字符），同时是之后用 codrive.case_write_request.get 回查状态的凭据。'
            + 'ATK 场景建议传 task_id。重放同一 request_id 会直接返回原结果，不会重复写入；'
            + '同 request_id 仍在处理中时重放会返回 CASE_STATE_INVALID。',
    ),
    dry_run: z.boolean().optional().describe(
        'true = 仅校验不落库：返回字段/标签校验报告（violations）与归一化说明，不创建任何数据。'
            + '正式写入前建议先 dry_run 一遍。',
    ),
    set_id: z.string().optional().describe(
        '要更新的用例集稳定 ID。给定即走更新路径——生成变更提案等人工审核（status=PROPOSAL_PENDING），'
            + '不会直接改库；省略表示新建集合直写（status=DONE）。',
    ),
    catalog_type: z.string().optional().describe('目录类型，当前固定 REQUIREMENT，可省略。'),
    business_id: z.string().optional().describe(
        '业务线稳定 ID。新建集合必填，且必须在会话 case_capabilities.available_business_ids 放量名单内。',
    ),
    space_id: z.string().optional().describe('空间稳定 ID。缺省时服务端按当前页面空间 → 业务线首个空间推断。'),
    requirement_id: z.string().optional().describe('关联的 Codrive 需求稳定 ID。新建集合必填（需求用例集必须挂需求）。'),
    module_id: z.string().optional().describe('模块 ID；缺省归入「未分类」。'),
    owner_id: z.string().optional().describe('集合负责人用户 ID；缺省为当前委托人。'),
    set_name: z.string().optional().describe('用例集名称。新建集合必填。'),
    cases: z.array(caseInput).describe(
        '用例列表（1-1000 条，上限由服务端裁决）。整批原子落库：任何一条未过字段/标签校验，整批都不写入。',
    ),
};

const caseSetSaveSchema = z.object(caseSetSaveInput).strict();
type CaseSetSaveArgs = z.infer<typeof caseSetSaveSchema>;

/** 确认卡上逐条列出的标题条数上限；超出部分汇总为一行，避免 1000 条把卡片撑爆。 */
const SUMMARY_CASE_ROWS = 20;

function buildCaseSaveSummary(input: CaseSetSaveArgs): ConfirmationSummary {
    const fields: Array<{ label: string; value: string }> = [];
    if (input.set_id) fields.push({ label: '用例集', value: input.set_id });
    if (input.set_name) fields.push({ label: '集合名称', value: input.set_name });
    if (input.business_id) fields.push({ label: '业务线', value: input.business_id });
    if (input.requirement_id) fields.push({ label: '需求', value: input.requirement_id });
    if (input.space_id) fields.push({ label: '空间', value: input.space_id });
    if (input.module_id) fields.push({ label: '模块', value: input.module_id });
    if (input.owner_id) fields.push({ label: '负责人', value: input.owner_id });
    fields.push({ label: '用例数', value: String(input.cases.length) });
    input.cases.slice(0, SUMMARY_CASE_ROWS).forEach((item, index) => {
        fields.push({ label: `第 ${index + 1} 条`, value: previewText(item.title) });
    });
    if (input.cases.length > SUMMARY_CASE_ROWS) {
        fields.push({ label: '其余', value: `…等共 ${input.cases.length} 条` });
    }
    return {
        action: input.set_id ? '更新用例集（生成变更提案）' : '新建用例集并写入用例',
        fields,
    };
}

@Injectable()
export class CaseSetSaveTool implements McpTool {
    readonly name = 'codrive.case_set.save';
    readonly description = '保存测试用例集：省略 set_id 表示新建集合并整批写入用例（status=DONE，返回集合头与摘要，'
        + '含 display_no 对照与 mindmap_url）；给定 set_id 表示更新既有集合——生成变更提案等人工审核'
        + '（status=PROPOSAL_PENDING），不会直接改库。dry_run=true 仅校验不落库。'
        + '写入前先用 codrive.case_field_rule.list 查业务线的字段与标签规则；'
        + 'request_id 是幂等键（ATK 场景建议传 task_id），重放返回原结果，不会重复写入；'
        + '之后可用 codrive.case_write_request.get 按 request_id 回查状态，用 codrive.case_set.get 回读集合内容。';
    // 与所有写工具同款：confirm_token 由调用入口剥离，工具体看不到它。
    readonly inputSchema = withConfirmToken(caseSetSaveInput);

    constructor(
        private readonly confirmation: WriteConfirmationService,
        private readonly agentApi: AgentApiClient,
    ) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = caseSetSaveSchema.parse(args);
            // dry_run 一个字节都不落库（后端 §19-13 明确只校验），确认卡只会把"先校验一遍"
            // 变成一场问答；真正的写入仍然逐次过门禁。
            if (!input.dry_run) {
                const blocked = this.confirmation.inspect({
                    tool: this.name,
                    args: input,
                    token: getToolCallContext()?.confirmToken,
                    summary: buildCaseSaveSummary(input),
                });
                if (blocked) return toToolResult(blocked);
            }
            const result = await this.agentApi.request('POST', '/api/agent/case-sets/save', input);
            return toBackendReadToolResult(
                caseSetSaveResult,
                result,
                this.name,
                // 返回的必须就是本次 request_id 的结果（幂等重放返回的也是同一 request_id）。
                (value) => (value as Record<string, unknown>).request_id === input.request_id,
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, caseSetSaveSchema, args));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
