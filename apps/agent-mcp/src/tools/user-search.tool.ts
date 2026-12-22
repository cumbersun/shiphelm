import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { toBackendReadToolResult, userSearchResult } from './read-result';

const optionalScopeID = z.string().optional();

const userSearchInput = {
    keyword: z.string()
        .describe('Name, nickname or account to search for. Does not accept the literal "me" — call codrive.user.me first to resolve the current user. If the caller already has this user\'s stable platform ID from elsewhere in the conversation, skip this tool and use that ID directly.'),
    space_id: optionalScopeID.describe('Narrow candidates to this space.'),
    project_id: optionalScopeID.describe('Narrow candidates to this project.'),
    role_key: z.string().optional().describe('Narrow candidates to those eligible for this role key.'),
    status: z.string().optional().describe('Backend-validated account status filter.'),
    page: z.number().int().optional(),
    page_size: z.number().int().optional(),
};

@Injectable()
export class UserSearchTool implements McpTool {
    readonly name = 'codrive.user.search';
    readonly description = '搜索当前用户可见且可在指定范围选择或分派的人员候选。';
    readonly inputSchema = userSearchInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(userSearchInput).strict().parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/users:search',
                input,
            );
            return toBackendReadToolResult(userSearchResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
