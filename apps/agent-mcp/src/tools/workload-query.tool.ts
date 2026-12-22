import { STATISTICS_TIME_HINT, STATISTICS_FRESHNESS_HINT, STATISTICS_FAILURE_HINT, statisticsFailure } from './statistics-contract';
import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, toToolResult } from './result';
import { toBackendReadToolResult } from './read-result';

const resource = z.enum(['mission', 'work_item']);
const input = {
    group_filters: z.record(z.string().nullable()).optional().describe('只使用统计返回的分组下钻条件；null表示缺失归属。'),
    date_ranges: z.record(z.object({ from: z.string(), to: z.string() }).strict()).optional(),
    resource_types: z.array(resource).optional().describe('默认MIS独立任务与WI工作项两者；不含执行流水、飞书待办或独立Bug卡片。'),
    space_id: z.string().optional(), space_ids: z.array(z.string()).optional(),
    all_visible_spaces: z.boolean().optional().describe('仅用户明确要求全部可见空间时使用；默认当前页面空间。'),
    assignee_user_id: z.string().optional(), lead_business_id: z.string().optional(), iteration_id: z.string().optional(),
    keyword: z.string().optional(),
    resource_filters: z.object({ mission: z.object({ statuses: z.array(z.string()).optional() }).strict().optional(), work_item: z.object({ statuses: z.array(z.string()).optional(), work_item_types: z.array(z.string()).optional() }).strict().optional() }).strict().optional(),
    mode: z.enum(['summary', 'detail']).optional().describe('默认数据库汇总；detail用于汇总下钻，按稳定实体身份游标分页。'),
    describe_statistics: z.boolean().optional(),
    group_by: z.array(z.enum(['entity_type', 'status', 'state', 'priority', 'assignee_user', 'lead_business', 'iteration', 'work_item_type', 'created_by'])).optional(),
    cohort: z.enum(['current_set', 'created_in_period', 'planned_due_in_period', 'completed_in_period']).optional().describe('默认当前筛选集合；期间查询必须明确按创建、计划截止或实际完成，不能互换。'),
    from: z.string().optional(), to: z.string().optional(),
    risk: z.enum(['open', 'overdue', 'due_today', 'due_next_7_days', 'unscheduled', 'unassigned', 'high_priority_open']).optional(),
    age_bucket: z.enum(['0_7', '8_30', '31_90', '91_plus', 'unknown']).optional(), overdue_bucket: z.enum(['1_7', '8_30', '31_plus']).optional(),
    trend: z.object({ field: z.enum(['created_at', 'completed_at', 'planned_end_at']), bucket: z.enum(['day', 'week', 'month']), from: z.string(), to: z.string() }).strict().optional(),
    limit: z.number().int().optional(), cursor: z.string().optional(),
};
const schema = z.object(input).strict();
export const workloadResult = z.object({ items: z.array(z.record(z.unknown())), summary: z.record(z.unknown()).optional(), statistics: z.record(z.unknown()).optional() }).passthrough();
@Injectable()
export class WorkloadQueryTool implements McpTool {
    readonly name = 'codrive.workload.query';
    readonly description = '查询可见范围内WI节点工作项与MIS独立任务的统一工作量、风险、计划人天、完成率、准时率、当前任务年龄/逾期分桶和时间趋势。默认当前空间两类对象，不隐式只查本人；按人需给assignee_user_id。数据库完整去重聚合，返回两类分项、明确分母/日期口径及可复用下钻，明细分页不影响总数。WI默认含review；skipped不是完成，未知状态单列；估时不是实际工时/产能。准时率按当前保留排期计算，不推算历史状态、暂停耗时或人员绩效。describe_statistics发现能力；统计失败不得靠翻页、扩大limit或拆空间猜总数。' + STATISTICS_TIME_HINT + STATISTICS_FRESHNESS_HINT + STATISTICS_FAILURE_HINT;
    readonly inputSchema = input;
    constructor(private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try { return toBackendReadToolResult(workloadResult, await this.api.request('POST', '/api/agent/workload:query', schema.parse(args)), this.name); }
        catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, schema));
            if (error instanceof AgentApiError) return toToolResult(statisticsFailure(error, args.mode !== 'detail'));
            throw error;
        }
    }
}
