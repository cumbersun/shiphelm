import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { auditListResult, toBackendReadToolResult } from './read-result';
import { isoDateTime } from './schema';

const optionalID = z.string().optional();

const auditListInput = {
    requirement_id: optionalID.describe('Filter by requirement.'),
    action_id: optionalID.describe('Filter by a specific write action.'),
    operator_user_id: optionalID.describe('Filter by who performed the change.'),
    action: z.string().optional().describe('Filter by action type, backend-defined values.'),
    time_from: isoDateTime.optional(),
    time_to: isoDateTime.optional(),
    page: z.number().int().optional(),
    page_size: z.number().int().optional(),
};

const auditListSchema = z.object(auditListInput).strict();

@Injectable()
export class AuditListTool implements McpTool {
    readonly name = 'codrive.audit.list';
    readonly description = '读取当前用户可见范围内的审计动作和字段变更摘要，不返回原始审计上下文。';
    readonly inputSchema = auditListInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = auditListSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/audit-logs:search',
                input,
            );
            return toBackendReadToolResult(auditListResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
