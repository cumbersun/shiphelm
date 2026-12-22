import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { currentUserResult } from './read-result';
import { fromAgentApiError, fromValidationError, succeeded, toToolResult } from './result';

const currentUserInput = {};
const currentUserInputSchema = z.object(currentUserInput).strict();

@Injectable()
export class CurrentUserTool implements McpTool {
    readonly name = 'codrive.user.me';
    readonly description = '返回当前已认证的 Codrive 用户 ID 和认证方式；查询“我的需求”或“我的工作”时，先调用本工具，再把 user_id 传给对应查询工具。';
    readonly inputSchema = currentUserInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            currentUserInputSchema.parse(args);
            const {
                userId: user_id,
                authMode: auth_mode,
                credentialId: credential_id,
                scopes: granted_scopes,
            } = await this.agentApi.validateCurrentSession();
            const parsed = currentUserResult.parse({
                user_id,
                auth_mode,
                ...(credential_id ? { credential_id } : {}),
                scopes: granted_scopes,
            });
            return toToolResult(succeeded(parsed));
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
