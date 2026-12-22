import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, succeeded, toToolResult } from './result';

const fact = z.object({
    key: z.string().trim(),
    category: z.enum(['important_change', 'plan', 'todo', 'blocker', 'stage_result']),
    title: z.string().trim(),
    conclusion: z.string().trim().describe('有来源支持的业务结论；业务日期、截止时刻、预计安排和条件分别对应具体动作，保留来源精度。'),
    source_message_ids: z.array(z.string()),
    synced_message_id: z.string(),
    reference: z.string().optional(),
    strong_blocker: z.boolean().optional(),
}).strict();
const fields = {
    decision: z.enum(['publish', 'skip']),
    markdown: z.string().describe('旧合同 publish 提交 Markdown；facts 合同及 skip 时为空字符串。'),
    facts: z.array(fact).optional().describe('可选 facts_v1 交付：每事实一次，分类、自然语言短标题与结论、原消息证据和同步消息。Backend 核来源并生成消息同步时间与版式；业务时间保留在结论中，不另传 URL 或消息同步时间字段。'),
};
const input = z.object(fields).strict().superRefine((value, context) => {
    if (value.facts !== undefined && (value.decision !== 'publish' || value.markdown !== '')) {
        context.addIssue({ code: z.ZodIssueCode.custom, message: 'facts requires publish and empty Markdown' });
    }
    if (value.facts !== undefined && value.facts.length === 0) {
        context.addIssue({ code: z.ZodIssueCode.custom, message: 'facts requires at least one item' });
    }
    if (value.decision === 'publish' && value.facts === undefined && !value.markdown.trim()) {
        context.addIssue({ code: z.ZodIssueCode.custom, message: 'publish requires Markdown' });
    }
    if (value.decision === 'skip' && value.markdown !== '') {
        context.addIssue({ code: z.ZodIssueCode.custom, message: 'skip requires empty Markdown' });
    }
});

@Injectable()
export class AbeeDailySubmitTool implements McpTool {
    readonly name = 'codrive.abee.daily.submit';
    readonly description = '只用于 Abee 群日报最终交付。完成必要查询后调用一次：publish 提交完整 Markdown，skip 提交空正文。可选 facts 结构化交付由 Backend 核来源和确定性排版，不与 Markdown 并交。工具只校验参数并返回短回执，不发送群消息或修改业务对象。';
    readonly inputSchema = fields;
    readonly outputSchema = z.object({
        ok: z.boolean(),
        status: z.enum(['succeeded', 'failed']),
        result: z.object({ accepted: z.boolean() }).nullable(),
        error: z.object({ code: z.string(), message: z.string(), details: z.unknown().nullable() }).nullable(),
    });

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            input.parse(args);
            return toToolResult(succeeded({ accepted: true }));
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            throw error;
        }
    }
}
