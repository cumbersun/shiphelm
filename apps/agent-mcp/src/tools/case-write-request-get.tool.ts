import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { caseWriteRequestGetResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const caseWriteRequestGetInput = {
    request_id: z.string().trim().nonempty().describe(
        '用例管理写入时传入的 request_id（ATK 场景即 task_id）。只查得到当前用户自己发起的写请求。',
    ),
};

const caseWriteRequestGetSchema = z.object(caseWriteRequestGetInput).strict();

@Injectable()
export class CaseWriteRequestGetTool implements McpTool {
    readonly name = 'codrive.case_write_request.get';
    readonly description = '按 request_id 查询一次用例写入（codrive.case_set.save、Markdown 导入、评审、发布或归档）的状态与结果：'
        + 'status 为 PENDING（处理中）/ DONE（已落库）/ PROPOSAL_PENDING（提案待审核）/ FAILED（失败，可重试）等，'
        + 'result 是当时的保存响应原文。用于写入调用超时或结果不明时回查「到底写进去没有」，'
        + '不要在结果不明时直接重发写入。';
    readonly inputSchema = caseWriteRequestGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = caseWriteRequestGetSchema.parse(args);
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/case-write-requests/${encodeURIComponent(input.request_id)}`,
            );
            return toBackendReadToolResult(
                caseWriteRequestGetResult,
                result,
                this.name,
                // 返回的必须就是请求指名的那一次写入。
                (value) => (value as { request_id: string }).request_id === input.request_id,
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, caseWriteRequestGetSchema, args));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
