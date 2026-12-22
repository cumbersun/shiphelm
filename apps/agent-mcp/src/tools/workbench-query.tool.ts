import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { toBackendReadToolResult, workbenchBoardResult, workbenchMentionsResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

// part 用 discriminated union 钉死：两块内容的入参完全不同，
// 摊成一堆可选字段会让"看板的 status 传给 mentions"这种调用看起来也合法。
const workbenchQuerySchema = z.discriminatedUnion('part', [
    z.object({
        part: z.literal('board'),
        resource_types: z.array(z.enum(['work_item','mission','bug'])).optional(),
        status: z.enum(['pending', 'in_progress', 'pending_review', 'completed']).optional()
            .describe('只看某一列。留空返回全部四列，与页面打开「我的工作」时看到的一致。'),
        cursor: z.string().optional().describe('翻页游标，取自上一次返回的 next_cursor；只在指定了 status 时有效。'),
        page_size: z.number().int().optional().describe('每列返回多少行，默认 30，上限 100。'
            + '同一需求的卡片组不会被分页切开：页边界落在组中间时会把该组补全，所以实际行数可能略多于 page_size。'),
    }).strict(),
    z.object({
        part: z.literal('mentions'),
    }).strict(),
]);

@Injectable()
export class WorkbenchQueryTool implements McpTool {
    readonly name = 'codrive.workbench.query';
    readonly description = '读当前登录用户自己的工作台。'
        + 'part=board 返回「我的工作」看板的四列（待处理/处理中/待完成/已完成，与页面上的列名逐字一致），'
        + '每列是一组扁平的行，工作项卡带 work_item_no、Bug 卡带 bug_no 与严重级别，'
        + '都已摊到行上不必再下钻——**后续动作优先传这两个编号**，比 uuid 短且不易抄错；'
        + 'part=mentions 返回 @我的评论收件箱，含未读计数。'
        + '**「我的」由服务端按当前登录用户定，本工具没有 user_id 参数**——'
        + '要查别人手上的活，用 codrive.work_item.search 带 assignee_user_id。';
    readonly inputSchema = {
        part: z.enum(['board', 'mentions'])
            .describe('board=我的工作看板；mentions=@我的评论收件箱。'),
        resource_types: z.array(z.enum(['work_item','mission','bug'])).optional().describe('仅board：显式选择节点工作项、独立任务、独立Bug；省略兼容旧工作项看板。多类型按WI/MIS/Bug顺序、各类型稳定分页，保留需求组。'),
        status: z.enum(['pending', 'in_progress', 'pending_review', 'completed']).optional()
            .describe('仅 part=board：只看某一列，留空返回全部四列。'),
        cursor: z.string().optional().describe('仅 part=board：翻页游标，取自上一次返回的 next_cursor。'),
        page_size: z.number().int().optional().describe('仅 part=board：每列返回多少行，默认 30，上限 100。'
            + '同一需求的卡片组不会被分页切开：页边界落在组中间时会把该组补全，所以实际行数可能略多于 page_size。'),
    };

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = workbenchQuerySchema.parse(args);
            if (input.part === 'mentions') {
                const result = await this.agentApi.request('GET', '/api/agent/workbench/mentions');
                return toBackendReadToolResult(workbenchMentionsResult, result, this.name);
            }
            const body: Record<string, unknown> = {};
            if (input.resource_types !== undefined) body.resource_types = input.resource_types;
            if (input.status !== undefined) body.status = input.status;
            if (input.cursor !== undefined) body.cursor = input.cursor;
            if (input.page_size !== undefined) body.page_size = input.page_size;
            const result = await this.agentApi.request('POST', '/api/agent/workbench/board:query', body);
            return toBackendReadToolResult(workbenchBoardResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, workbenchQuerySchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
