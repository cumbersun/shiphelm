import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { taskSearchResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { stableId, workItemRef } from './input-schema';

// work_item 与 task 二选一：两种用法的返回体本来就不同（列表不带报错正文，
// 单条才带），摊成两个都可选会让"两个都不传"看起来也合法。
const taskSearchSchema = z.union([
    z.object({
        work_item: stableId,
        status: z.string().optional(),
        page: z.number().int().optional(),
        page_size: z.number().int().optional(),
    }).strict(),
    z.object({
        task: stableId,
    }).strict(),
]);

const taskSearchInput = {
    work_item: workItemRef.optional().describe('按工作项列它下面的全部任务执行记录。与 task 二选一。'
        + '接受稳定 ID 或 WI-123 编号（也接受只给数字）；不要传 REQ-/BUG-/ART- 编号。'),
    task: stableId.optional().describe('按任务号（如 TASK-123）或任务稳定 ID 查单条明细。与 work_item 二选一。'),
    status: z.string().optional().describe('仅按工作项列时有用：只看某个状态的任务。'),
    page: z.number().int().optional().describe('第几页，从 1 开始。'),
    page_size: z.number().int().optional().describe('每页多少条，默认 20，上限 100。'),
};

@Injectable()
export class TaskSearchTool implements McpTool {
    readonly name = 'codrive.task.search';
    readonly description = '查任务执行记录——某个工作项下跑过哪些任务、各自成没成、结果摘要是什么。'
        + '两种用法：给 work_item 列多条摘要；给 task 查单条明细。'
        + '**只有查单条时才返回 error_message**——列表里给报错正文，一屏几十条失败任务就能把上下文吃光，'
        + '而那时候你要的只是"哪几条失败了"，看到失败的再按 task 单查。'
        + '返回体里没有 prompt、输入载荷和生成的产物正文：产物正文走 codrive.artifact.get。';
    readonly inputSchema = taskSearchInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = taskSearchSchema.parse(args);
            const body: Record<string, unknown> = {};
            if ('task' in input) {
                body.task = input.task.trim();
            } else {
                body.work_item = input.work_item.trim();
                if (input.status !== undefined) body.status = input.status;
                if (input.page !== undefined) body.page = input.page;
                if (input.page_size !== undefined) body.page_size = input.page_size;
            }
            const result = await this.agentApi.request('POST', '/api/agent/tasks:search', body);
            return toBackendReadToolResult(taskSearchResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, taskSearchSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
