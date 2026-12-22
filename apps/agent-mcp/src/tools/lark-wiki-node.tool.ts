import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { larkWikiNodeResult, toBackendReadToolResult } from './read-result';

const larkWikiNodeInput = {
    token: z.string()
        .describe('知识库节点 wiki token，例如 wikcn...；通常来自 larksuite.com/wiki/<token> URL。'),
};
const larkWikiNodeSchema = z.object(larkWikiNodeInput).strict();

@Injectable()
export class LarkWikiNodeTool implements McpTool {
    readonly name = 'codrive.lark.wiki.node';
    readonly description =
        '获取飞书知识库节点信息：标题、obj_token、obj_type（docx / sheet / bitable / file 等）。'
        + '对应飞书 Open API「获取节点信息」。使用后端 LarkAbee 配置的当前环境机器人身份（test 为 Abee-dev，生产为 Abee）；该应用须已获得相应 API 权限，并对目标节点有阅读权限。'
        + 'wiki URL 不能直接当 document_id / spreadsheet_token / app_token 用；先用本工具解析出 obj_token，'
        + '再按 obj_type 调用 codrive.lark.document.blocks / spreadsheet.* / bitable.records。';
    readonly inputSchema = larkWikiNodeInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = larkWikiNodeSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/lark-wiki-nodes:get',
                input,
            );
            return toBackendReadToolResult(larkWikiNodeResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) {
                return toToolResult(fromValidationError(error, larkWikiNodeSchema));
            }
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
