import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { requiredStableId } from './input-schema';
import { bugRemindCandidatesResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const bugRemindCandidatesInput = {
    requirement_id: requiredStableId.describe('Requirement to search for remindable bugs.'),
};

const bugRemindCandidatesSchema = z.object(bugRemindCandidatesInput).strict();

@Injectable()
export class BugRemindCandidatesTool implements McpTool {
    readonly name = 'codrive.bug.remind_candidates';
    readonly description = '查询指定需求下未解决、未关闭且存在可催经办人的 Bug，按严重程度降序、同级按创建时间升序返回。';
    readonly inputSchema = bugRemindCandidatesInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = bugRemindCandidatesSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/bugs/remind-candidates:search',
                input,
            );
            return toBackendReadToolResult(bugRemindCandidatesResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
