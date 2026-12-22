import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { requirementNodeSearchResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const requirementNodeSearchInput = {
    assignee_user_id: z.string().describe('Required current-user UUID injected by the trusted caller. Matches non-terminal ordinary work items assigned to this task owner; it is not an authorization identity.'),
    role_keys: z.array(z.string()).describe('Optional node-role filters such as ["PD"].').optional(),
    statuses: z.array(z.enum(['pending', 'in_progress', 'blocked'])).describe('Optional logical statuses. Defaults to all three.').optional(),
    node_code: z.string().describe('Optional exact requirement-node code filter, for example P3.').optional(),
    page: z.number().int().optional(),
    page_size: z.number().int().optional(),
};

const requirementNodeSearchSchema = z.object(requirementNodeSearchInput).strict();

@Injectable()
export class RequirementNodeSearchTool implements McpTool {
    readonly name = 'codrive.requirement_node.search';
    readonly description = '在当前登录用户可见需求内，查询节点下存在当前用户非终态普通任务的节点待办，并支持节点角色、逻辑状态和 node_code 过滤。';
    readonly inputSchema = requirementNodeSearchInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = requirementNodeSearchSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/requirement-nodes:search',
                input,
            );
            return toBackendReadToolResult(requirementNodeSearchResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
