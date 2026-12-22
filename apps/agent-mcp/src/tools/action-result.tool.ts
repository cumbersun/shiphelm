import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { ACTION_ID_PATTERN } from './action-id';
import {
    fromAgentApiError,
    fromValidationError,
    storedActionResultUnavailable,
    toBackendWriteToolResult,
    toToolResult,
} from './result';

const actionResultInput = {
    action_id: z.string().trim().regex(ACTION_ID_PATTERN)
        .describe('action_id returned by a prior write tool call.'),
};

@Injectable()
export class ActionResultTool implements McpTool {
    readonly name = 'codrive.action.result';
    readonly description = '按 action_id 查询当前用户执行过的 Agent 动作结果和需求字段变更记录。';
    readonly inputSchema = actionResultInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(actionResultInput).strict().parse(args);
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/actions/${encodeURIComponent(input.action_id)}/result`,
                undefined,
                { actionId: input.action_id },
            );
            return toBackendWriteToolResult(
                result,
                input.action_id,
                undefined,
                storedActionResultUnavailable,
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
