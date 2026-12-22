import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { toBackendReadToolResult, workItemSearchResult } from './read-result';
import { isoDate } from './schema';
import { PRIORITY_HINT } from './input-schema';

const optionalID = z.string().optional();

const workItemSearchInput = {
    requirement_id: optionalID.describe('Filter by requirement.'),
    node_id: optionalID.describe('Filter by requirement node.'),
    assignee_user_id: optionalID.describe('Filter by assignee.'),
    status: z.string().optional()
        .describe('Backend-validated work item status: pending, in_progress, completed or skipped.'),
    priority: z.string().optional().describe(PRIORITY_HINT),
    keyword: z.string().describe('Case-insensitive title/description substring filter.').optional(),
    planned_end_from: isoDate.optional(),
    planned_end_to: isoDate.optional(),
    overdue_only: z.boolean().optional(),
    sort: z.string().optional(),
    page: z.number().int().optional(),
    page_size: z.number().int().optional(),
    // REQ-3774 G-2 R8：聚合统计。
    summary_only: z.boolean().optional().describe('只要统计不要行：按状态、优先级分组计数，其余过滤条件照常生效，items 返回空数组。'
        + '回答"某人手上各状态的工作项各多少"这类问题用它，不要翻页拉行自己数。'),
};

const workItemSearchSchema = z.object(workItemSearchInput).strict();

@Injectable()
export class WorkItemSearchTool implements McpTool {
    readonly name = 'codrive.work_item.search';
    readonly description = '在当前用户可见需求范围内查询工作项，支持我的工作、计划截止时间范围和逾期过滤。'
        + '要按状态/优先级分组统计，传 summary_only=true 一次拿到计数，不要翻页拉行自己数。'
        + '返回的每一行都带 no（WI-123 形式的可读编号）与 id（uuid）两个标识：'
        + '**后续动作优先传 no**，它更短、更不容易抄错，也是人在对话里认得出的那个；'
        + 'id 只在 no 为空时用。';
    readonly inputSchema = workItemSearchInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = workItemSearchSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/work-items:search',
                input,
            );
            return toBackendReadToolResult(workItemSearchResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
