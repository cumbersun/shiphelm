import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { toBackendReadToolResult, viewRunResult } from './read-result';
import { fromAgentApiError, fromValidationError, succeeded, toToolResult } from './result';

import { effectiveViewInput } from './page-query-input';

const STABLE_ID_SHAPE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

const viewQueryInput = {
    view: z.string().optional()
        .describe('要跑哪个视图：给视图名（如「Codrive晨会看板」）或视图的稳定 ID。'
            + '不传就只返回你能看到的视图清单，不跑任何一个。'),
    effective: effectiveViewInput.optional().describe('仅运行已打开的保存视图时使用。传页面生成的生效筛选、排序及分组；不传沿用已保存定义。'),
    entity: z.enum(['requirement', 'bug', 'project', 'mission', 'feedback']).optional()
        .describe('只在列视图时有用：按视图针对的对象类型过滤。'),
    keyword: z.string().optional().describe('只在列视图时有用：按视图名关键字过滤。'),
    page: z.number().int().optional().describe('第几页，从 1 开始。'),
    limit: z.number().int().optional().describe('每页多少行，默认 50，上限 100。'),
};

const viewQuerySchema = z.union([
    z.object({ ...viewQueryInput, effective: z.undefined() }).strict(),
    z.object({ ...viewQueryInput, view: z.string().trim().nonempty(), effective: effectiveViewInput }).strict(),
]);

interface ViewSummary {
    view_id: string;
    name: string;
    entity: string;
}

@Injectable()
export class ViewQueryTool implements McpTool {
    readonly name = 'codrive.view.query';
    readonly description = '按人已经保存好的「视图」拉列表——晨会看板、我的待办这类。'
        + '视图里存着筛选条件、排序和要显示哪些列，本工具按它跑一遍，返回的就是那个人打开这个视图时看到的东西。'
        + '不传 view 时只返回你能看到的视图清单（可用 entity / keyword 过滤），不跑任何一个。'
        + '默认执行保存定义；问“按现在筛选”时传已加载页面的 effective 快照、页码及每页行数。'
        + '视图名重复时会返回候选清单让你确认，不会替你挑第一个。'
        + '默认最多 50 行并带 next_cursor；分组视图返回扁平的行加一个 group_key，不是嵌套结构。';
    readonly inputSchema = viewQueryInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = viewQuerySchema.parse(args);
            const requested = input.view?.trim() ?? '';

            // 不指定视图：只列清单。列清单本身就是这个工具的一半用途——
            // 模型得先知道有哪些视图，才谈得上跑哪一个。
            if (requested === '') {
                const listed = await this.listViews(input);
                return toToolResult(succeeded({ result_type: 'views', ...listed }));
            }

            if (STABLE_ID_SHAPE.test(requested)) {
                // await 不能省：runView 自己不接错误，少了 await 它的 rejection 会绕过
                // 下面那个 catch（async 函数返回未 await 的 Promise 时，try 块已经结束了），
                // 于是后端如实返回的 404 OBJECT_NOT_FOUND 被外层兜底吞成 INTERNAL_ERROR。
                // 2026-09-14 pre 实测：查一个不存在的 view_id 得到的是
                // INTERNAL_ERROR + "sql: no rows in result set"，模型完全无从判断该换 id 还是该放弃。
                return await this.runView(requested, input);
            }

            // 给的是名字：先解析。同名多个就把候选交回去让用户确认——
            // 静默取第一个是最糟的选择：跑错了视图，返回的数据看起来完全正常。
            const listed = await this.listViews({ ...input, keyword: requested });
            const matched = listed.items.filter(
                (item) => item.name.trim().toLowerCase() === requested.toLowerCase(),
            );
            const candidates = matched.length > 0 ? matched : listed.items;
            if (candidates.length === 1) {
                return await this.runView(candidates[0].view_id, input);
            }
            return toToolResult(succeeded({
                result_type: 'candidates',
                requested,
                candidates,
                message: candidates.length === 0
                    ? `没有找到名为「${requested}」的视图，也可能是你看不到它。`
                    : `有 ${candidates.length} 个视图能对上「${requested}」，请确认要跑哪一个后用 view_id 重试。`,
            }));
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, viewQuerySchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }

    private async listViews(input: {
        entity?: string;
        keyword?: string;
        page?: number;
        limit?: number;
    }): Promise<{ items: ViewSummary[]; page: number; page_size: number; total: number }> {
        const body: Record<string, unknown> = {};
        if (input.entity !== undefined) body.entity = input.entity;
        if (input.keyword !== undefined && input.keyword.trim() !== '') body.keyword = input.keyword.trim();
        if (input.page !== undefined) body.page = input.page;
        if (input.limit !== undefined) body.page_size = input.limit;
        return this.agentApi.request('POST', '/api/agent/query-views:search', body);
    }

    private async runView(viewId: string, input: { page?: number; limit?: number; effective?: z.infer<typeof effectiveViewInput> }): Promise<McpToolResult> {
        const body: Record<string, unknown> = {};
        if (input.page !== undefined) body.page = input.page;
        if (input.limit !== undefined) body.limit = input.limit;
        if (input.effective) body.effective = input.effective;
        const result = await this.agentApi.request(
            'POST',
            `/api/agent/query-views/${encodeURIComponent(viewId)}:run`,
            body,
        );
        // 这里只校验"跑视图"那一种形状——本方法只会产出它。
        // 对外发布的 outputSchema（viewQueryResult）是三种形状的并集。
        return toBackendReadToolResult(
            viewRunResult,
            result,
            this.name,
            // 跑出来的必须就是请求指名的那个视图，不能把别的视图的结果当成本次的。
            (value) => value.view.view_id === viewId,
        );
    }
}
