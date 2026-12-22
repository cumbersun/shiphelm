import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { larkSpreadsheetSheetsResult, toBackendReadToolResult } from './read-result';

const larkSpreadsheetSheetsInput = {
    spreadsheet_token: z.string()
        .describe('飞书电子表格 Token（spreadsheet_token），例如 shtcn...；对应云文档 URL 中的表格标识。'),
};
const larkSpreadsheetSheetsSchema = z.object(larkSpreadsheetSheetsInput).strict();

@Injectable()
export class LarkSpreadsheetSheetsTool implements McpTool {
    readonly name = 'codrive.lark.spreadsheet.sheets';
    readonly description =
        '获取飞书电子表格下全部工作表：sheet_id、标题、索引、是否隐藏、行列规模与类型。'
        + '对应飞书 Open API「获取工作表」。使用后端 LarkAbee 配置的当前环境机器人身份（test 为 Abee-dev，生产为 Abee）；该应用须已获得相应 API 权限，并对目标表格有读权限。'
        + '拿到 sheet_id 后再调用 codrive.lark.spreadsheet.values 读单元格。';
    readonly inputSchema = larkSpreadsheetSheetsInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = larkSpreadsheetSheetsSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/lark-spreadsheet-sheets:search',
                input,
            );
            return toBackendReadToolResult(larkSpreadsheetSheetsResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) {
                return toToolResult(fromValidationError(error, larkSpreadsheetSheetsSchema));
            }
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
