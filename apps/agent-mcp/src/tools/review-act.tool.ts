import { Injectable, Optional } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { stableId, trimmedText, withConfirmToken, workItemRef } from './input-schema';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { confirmationDisplayFields } from './confirmation/display-names';

// 角色协同确认的六项角色结论。取值集合写在 describe 里、校验留在后端，
// 与 priority 同一个做法——这些是后端的领域词表，抄一份到工具里迟早对不上。
const collaborationDecisionShape = {
    promotion: z.string().trim().optional()
        .describe('是否需要推广：yes / no。'),
    ts_notification_forms: z.array(z.string().trim()).optional()
        .describe('TS 通知形式，多选，**整体替换**不是追加：'
            + 'none / group_message / announcement / help_center_doc / special_training。'
            + 'none 与其它值互斥。'),
    seo_acceptance: z.string().trim().optional()
        .describe('是否需要 SEO 验收：yes / no。'),
    risk_acceptance: z.string().trim().optional()
        .describe('是否需要风控验收：yes / no。'),
    security_acceptance: z.string().trim().optional()
        .describe('是否需要安全验收：yes / no。'),
    gatepay_contract_change: z.string().trim().optional()
        .describe('Gatepay 合约变更等级：not_involved / l0 / l1 / l2。'),
};

// 哪个动作需要哪些字段，用 discriminated union 钉死。
// 摊成一堆可选字段的话，"apply_finding 不带 finding_id" 看起来也合法，
// 要等打到后端才报错——而那时候模型已经以为自己提交成功了。
const reviewActSchema = z.discriminatedUnion('action', [
    z.object({
        work_item: stableId,
        action: z.literal('apply_finding'),
        finding_id: stableId,
    }).strict(),
    z.object({
        work_item: stableId,
        action: z.literal('mark_not_applicable'),
        finding_id: stableId,
        reason: trimmedText(),
    }).strict(),
    z.object({
        work_item: stableId,
        action: z.literal('confirm_all'),
    }).strict(),
    z.object({
        work_item: stableId,
        action: z.literal('retry'),
        // 质量审查的 retry 不需要句柄，角色协同确认的 retry 需要——同一个词，
        // 落在哪种审查上由服务端按工作项类型判。工具这层分不出来，只能放开成可选。
        confirm_handle: z.string().trim().optional(),
    }).strict(),
    z.object({
        work_item: stableId,
        action: z.literal('confirm'),
        confirm_handle: z.string().trim().nonempty(),
        decisions: z.object(collaborationDecisionShape).strict().optional(),
    }).strict(),
]);

const reviewActInput = {
    work_item: workItemRef.describe('审查工作项：稳定 ID 或 WI-123 编号（也接受只给数字）。'
        + '**不要传 REQ-/BUG-/ART- 编号**——种类不符会被直接拒绝。'),
    action: z.enum(['apply_finding', 'mark_not_applicable', 'confirm_all', 'retry', 'confirm'])
        .describe('kind=quality（需求质量审查）：apply_finding=把这条问题项的修复建议应用到需求正文；'
            + 'mark_not_applicable=标记这条不适用（必须给 reason）；'
            + 'confirm_all=一键确认全部问题项（不可逆）；retry=重新跑一轮 AI 审查（有成本）。'
            + 'kind=collaboration（角色协同确认）：confirm=确认六项角色结论（不可逆）；'
            + 'retry=AI 预测失败后重跑一次。这两个都要带 confirm_handle。'),
    finding_id: stableId.optional()
        .describe('apply_finding 与 mark_not_applicable 必填，取自 codrive.review.get 的返回。'
            + '**只在当前轮次内有效，不要缓存**。'),
    reason: trimmedText().optional().describe('mark_not_applicable 必填：为什么这条不适用。'),
    confirm_handle: z.string().trim().optional()
        .describe('角色协同确认（kind=collaboration）的 confirm 与 retry 必填：'
            + '把 codrive.review.get 返回的 collaboration.confirm_handle **原样贴回来**，不要改写、不要自己拼。'
            + '它锁住的是"你读到的那一版 PRD 和那一轮预测"；PRD 或轮次变了会回 REVIEW_STALE，'
            + '那时候重新调 codrive.review.get 拿新句柄，不要拿旧的重试。'),
    decisions: z.object(collaborationDecisionShape).strict().optional()
        .describe('只用于 confirm，且只传**你要改的那几项**：没传的沿用 review.get 里的 ai_prediction。'
            + 'collaboration.needs_decision 列出的字段是 AI 没给出结论的，确认不接受 pending，这几项必须显式给值。'),
};

@Injectable()
export class ReviewActTool implements McpTool {
    readonly name = 'codrive.review.act';
    readonly description = '处理需求质量审查的问题项：应用修复、标记不适用、一键确认全部、重新审查。'
        + '**先调 codrive.review.get 拿到当前轮次的 finding_id**，本工具不接受缓存的旧 id。'
        + 'apply_finding 应用的是审查阶段已经算好的修复补丁，你不需要（也不能）自己构造改动内容；'
        + '只有 write_mode 是结构化补丁的问题项能被应用，其余的只能标不适用。'
        + '**confirm_all 与 retry 是异步的**：返回 status=accepted 只代表提交成功，不代表审查已通过——'
        + '之后要用 codrive.review.get 轮询轮次状态，不要把 accepted 当成完成。'
        + '同一条问题项重复处理会返回 already_applied，不会写第二遍。'
        + '本工具同时覆盖**角色协同确认**（kind=collaboration）：confirm 确认六项角色结论、retry 重跑失败的 AI 预测，'
        + '两者都必须带 codrive.review.get 给的 confirm_handle。'
        + 'confirm 只传你要改的项，其余沿用 ai_prediction；needs_decision 列出的字段必须显式给值（不接受 pending）。'
        + 'confirm 是不可逆的：它会完成这个工作项，并把六项结论作为标签打到需求上。'
        + '需求信息审查（kind=info）的写侧本期不开放，对它调用本工具会明确报错。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(reviewActInput);

    constructor(private readonly executor: AgentWriteExecutor, @Optional() private readonly agentApi?: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = reviewActSchema.parse(args);
            const workItem = input.work_item.trim();
            const display = await confirmationDisplayFields({ work_item_id: workItem }, this.agentApi);
            const summaryFields: Array<{ label: string; value: string }> = [
                { label: '审查工作项', value: String(display.work_item_id) },
                { label: '动作', value: reviewActLabel(input.action) },
            ];
            if ('finding_id' in input) summaryFields.push({ label: '问题项', value: input.finding_id.trim() });
            if ('reason' in input) summaryFields.push({ label: '不适用原因', value: input.reason });
            // 确认框要让人看见"到底确认了哪六项"，而不是只看到一个不透明句柄。
            if ('decisions' in input && input.decisions) {
                for (const [field, value] of Object.entries(input.decisions)) {
                    if (value === undefined) continue;
                    summaryFields.push({
                        label: `改为 ${field}`,
                        value: Array.isArray(value) ? value.join('、') : String(value),
                    });
                }
            }

            return this.executor.execute({
                tool: this.name,
                target: { type: 'work_item', id: workItem },
                arguments: {
                    work_item_id: workItem,
                    action: input.action,
                    ...('finding_id' in input ? { finding_id: input.finding_id.trim() } : {}),
                    ...('reason' in input ? { reason: input.reason } : {}),
                    ...('confirm_handle' in input && input.confirm_handle
                        ? { confirm_handle: input.confirm_handle } : {}),
                    ...('decisions' in input && input.decisions ? { decisions: input.decisions } : {}),
                },
                method: 'POST',
                path: `/api/agent/reviews/${encodeURIComponent(workItem)}:act`,
                confirmSummary: { action: reviewActLabel(input.action), fields: summaryFields },
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, reviewActSchema));
            throw error;
        }
    }
}

function reviewActLabel(action: string): string {
    switch (action) {
        case 'apply_finding': return '应用这条问题项的修复建议（会改写需求正文）';
        case 'mark_not_applicable': return '标记这条问题项不适用';
        case 'confirm_all': return '一键确认全部问题项（不可逆）';
        case 'retry': return '重新跑一轮 AI 审查 / AI 预测（有成本）';
        case 'confirm': return '确认角色协同确认的六项结论（不可逆，会给需求打标签）';
        default: return action;
    }
}
