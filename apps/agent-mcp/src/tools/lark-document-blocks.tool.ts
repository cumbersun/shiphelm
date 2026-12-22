import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { larkDocumentBlocksResult, toBackendReadToolResult } from './read-result';

const larkDocumentBlocksInput = {
    document_id: z.string()
        .describe('飞书新版文档 Token（document_id），例如 doxcn...；对应云文档 URL 中的文档标识。'),
    page_size: z.number().int().optional()
        .describe('分页大小，默认 100，最大 500。'),
    page_token: z.string().optional()
        .describe('上一页返回的 page_token；首页省略。'),
    document_revision_id: z.number().int().optional()
        .describe('文档版本；-1 或省略表示最新版本。'),
};
const larkDocumentBlocksSchema = z.object(larkDocumentBlocksInput).strict();

@Injectable()
export class LarkDocumentBlocksTool implements McpTool {
    readonly name = 'codrive.lark.document.blocks';
    readonly description =
        '分页读取飞书新版文档（docx）的全部块：block_id、类型、父子关系与可读正文摘要。'
        + '对应飞书 Open API「获取文档所有块」。使用后端 LarkAbee 配置的当前环境机器人身份（test 为 Abee-dev，生产为 Abee）；该应用须已获得相应 API 权限，并对目标文档有读权限。'
        + '返回 has_more / page_token 时用同一 document_id 继续翻页；不要一次猜全文。';
    readonly inputSchema = larkDocumentBlocksInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = larkDocumentBlocksSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/lark-document-blocks:search',
                input,
            );
            return toBackendReadToolResult(larkDocumentBlocksResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) {
                return toToolResult(fromValidationError(error, larkDocumentBlocksSchema));
            }
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
