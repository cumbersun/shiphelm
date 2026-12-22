import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { scheduleQueryResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { stableId, trimmedText } from './input-schema';

import { pageFilter } from './page-query-input';

const calendarArgs = {
    view_id: stableId,
    filter: pageFilter.describe('资源日历生效条件，包含人员与人员组、日期重叠、关键词和已完成开关。'),
    page: z.number().int().optional(),
    limit: z.number().int().optional(),
};

// 哪个 scope 需要哪个参数，用 discriminated union 钉死。
// 摊成一堆可选字段的话，"scope=requirement_nodes 不给 requirement" 看起来也合法，
// 要打到后端才报错。
const scheduleQuerySchema = z.discriminatedUnion('scope', [
    z.object({ scope: z.literal('resource_calendar'), ...calendarArgs }).strict(),
    z.object({ scope: z.literal('my_nodes') }).strict(),
    z.object({
        scope: z.literal('requirement_nodes'),
        requirement: stableId,
    }).strict(),
    z.object({
        scope: z.literal('user_busy'),
        user: stableId,
        from: trimmedText().optional(),
        to: trimmedText().optional(),
    }).strict(),
]);

const scheduleQueryInput = {
    view_id: calendarArgs.view_id.optional(), filter: pageFilter.optional(), page: calendarArgs.page, limit: calendarArgs.limit,
    scope: z.enum(['my_nodes', 'requirement_nodes', 'user_busy', 'resource_calendar'])
        .describe('resource_calendar=按打开的资源日历视图与有效筛选分页查人员及任务，必须给 view_id 和 filter；my_nodes=我手上的节点日历（「我的」由服务端按登录用户定，没有 user 参数）；'
            + 'requirement_nodes=某个需求下全部节点的排期，必须给 requirement；'
            + 'user_busy=某个人哪几天是满的，必须给 user。'),
    requirement: stableId.optional().describe('scope=requirement_nodes 必填。接受稳定 ID 或 REQ-XXXX 编号。'),
    user: stableId.optional().describe('scope=user_busy 必填。用 codrive.user.search 查到的用户 ID。'),
    from: trimmedText().optional().describe('scope=user_busy 可选：起始日期 YYYY-MM-DD，不给默认今天。'),
    to: trimmedText().optional().describe('scope=user_busy 可选：结束日期 YYYY-MM-DD，不给默认 from 起 14 天。'
        + '问"下周排满了吗"这类不带具体日期的问题，两个都不用传。'),
};

@Injectable()
export class ScheduleQueryTool implements McpTool {
    readonly name = 'codrive.schedule.query';
    readonly description = '查排期——谁、在什么时候、要做什么。'
        + '资源日历使用 resource_calendar，分页单位为人员。其余三个问法，本工具用 scope 分流成一个：我手上的节点日历、'
        + '某个需求下所有节点的排期、某个人哪几天是满的。'
        + '前两种返回 items（一个节点挂多个成员时摊成一人一行）；'
        + 'user_busy 额外返回 dates（那几天是满的）——它本来就没有节点粒度。'
        + '**「我的」由服务端按登录用户定**，scope=my_nodes 没有指定别人的参数；'
        + '要看别人手上的活用 scope=user_busy 或 codrive.work_item.search。';
    readonly inputSchema = scheduleQueryInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = scheduleQuerySchema.parse(args);
            const body: Record<string, unknown> = input.scope === 'resource_calendar' ? { ...input } : { scope: input.scope };
            if (input.scope === 'requirement_nodes') body.requirement = input.requirement.trim();
            if (input.scope === 'user_busy') {
                body.user = input.user.trim();
                if (input.from !== undefined) body.from = input.from;
                if (input.to !== undefined) body.to = input.to;
            }
            const result = await this.agentApi.request('POST', '/api/agent/schedules:query', body);
            return toBackendReadToolResult(
                scheduleQueryResult,
                result,
                this.name,
                (value) => value.scope === input.scope && (input.scope !== 'resource_calendar'
                    || (value.scope === 'resource_calendar' && value.view_id === input.view_id && value.page === (input.page ?? 1))),
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, scheduleQuerySchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
