import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { activityAttachmentURLResult, toBackendReadToolResult } from './read-result';
import { stableId } from './input-schema';

const activityAttachmentGetInput = {
    attachment_id: stableId.describe('附件 ID，来自 codrive.activity.list 返回条目的 attachments[].id。'),
};

const activityAttachmentGetSchema = z.object(activityAttachmentGetInput).strict();

@Injectable()
export class ActivityAttachmentGetTool implements McpTool {
    readonly name = 'codrive.activity.attachment.get';
    readonly description = '换取动态区附件的下载地址。地址是临时签名链接，用完即取，不要缓存或转述给他人。';
    readonly inputSchema = activityAttachmentGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = activityAttachmentGetSchema.parse(args);
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/activity/attachments/${encodeURIComponent(input.attachment_id)}/download-url`,
            );
            return toBackendReadToolResult(
                activityAttachmentURLResult,
                result,
                this.name,
                (value) => value.attachment_id === input.attachment_id,
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, activityAttachmentGetSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
