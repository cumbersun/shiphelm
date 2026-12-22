import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { toBackendReadToolResult, workItemGetResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { workItemRef } from './input-schema';
import { entityRefMatches } from './entity-ref';

const workItemGetInput = {
    work_item: workItemRef,
};

const workItemGetSchema = z.object(workItemGetInput).strict();

@Injectable()
export class WorkItemGetTool implements McpTool {
    readonly name = 'codrive.work_item.get';
    readonly description = '直读单条工作项的完整内容：描述正文、就绪状态、被哪些前置节点挡住、'
        + '终稿产物清单（含文件名）、以及它是不是审查类工作项。'
        + 'codrive.work_item.search 的返回只有标题与状态类字段，读不到上面这些——'
        + '要回答"这个工作项现在能不能开工、卡在哪、产出是什么"就用本工具。'
        + '产物正文不在这里，拿到 artifact_id 之后走 codrive.artifact.get。';
    readonly inputSchema = workItemGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = workItemGetSchema.parse(args);
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/work-items/${encodeURIComponent(input.work_item.trim())}`,
            );
            return toBackendReadToolResult(
                workItemGetResult,
                result,
                this.name,
                // 返回的必须就是请求指名的那一条，不能把别的工作项当成本次结果。
                // 请求可能给的是 WI-123，返回的是 uuid——两条写法任一对上即命中，
                // 直接比字符串会把一次正确的读取判成串号（REQ-3774 A）。
                (value) => entityRefMatches(input.work_item, value.work_item_id, value.no),
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, workItemGetSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
