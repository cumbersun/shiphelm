import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { larkSpreadsheetValuesResult, toBackendReadToolResult } from './read-result';

const larkSpreadsheetValuesInput = {
    spreadsheet_token: z.string()
        .describe('飞书电子表格 Token（spreadsheet_token），例如 shtcn...；对应云文档 URL 中的表格标识。'),
    range: z.string()
        .describe('查询范围，含 sheetId 与单元格范围，例如 sxj5ws!A1:D10。可先用 codrive.lark.spreadsheet.sheets 取得 sheet_id。'),
    value_render_option: z.enum(['ToString', 'FormattedValue', 'Formula', 'UnformattedValue']).optional()
        .describe('单元格渲染：ToString 纯文本（数值除外）；FormattedValue 计算并格式化；Formula 返回公式本身；UnformattedValue 计算但不格式化。'),
    date_time_render_option: z.enum(['FormattedString']).optional()
        .describe('日期时间渲染；FormattedString 表示按单元格格式格式化为字符串。'),
};
const larkSpreadsheetValuesSchema = z.object(larkSpreadsheetValuesInput).strict();

@Injectable()
export class LarkSpreadsheetValuesTool implements McpTool {
    readonly name = 'codrive.lark.spreadsheet.values';
    readonly description =
        '读取飞书电子表格单个范围的单元格值（二维数组）。'
        + '对应飞书 Open API「读取单个范围」。使用后端 LarkAbee 配置的当前环境机器人身份（test 为 Abee-dev，生产为 Abee）；该应用须已获得相应 API 权限，并对目标表格有读权限。'
        + 'range 形如 sheetId!A1:D10；未知 sheet_id 时先调 codrive.lark.spreadsheet.sheets。'
        + '单次返回数据上限约 10M，大表请缩小 range。';
    readonly inputSchema = larkSpreadsheetValuesInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = larkSpreadsheetValuesSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/lark-spreadsheet-values:search',
                input,
            );
            return toBackendReadToolResult(larkSpreadsheetValuesResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) {
                return toToolResult(fromValidationError(error, larkSpreadsheetValuesSchema));
            }
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
