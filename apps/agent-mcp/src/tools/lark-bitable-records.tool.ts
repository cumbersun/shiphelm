import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { larkBitableRecordsResult, toBackendReadToolResult } from './read-result';

const bitableCondition = z.object({
    field_name: z.string().describe('筛选左值：字段名称。'),
    operator: z.enum([
        'is', 'isNot', 'contains', 'doesNotContain',
        'isEmpty', 'isNotEmpty', 'isGreater', 'isGreaterEqual',
        'isLess', 'isLessEqual',
    ]).describe('条件运算符。'),
    value: z.array(z.string()).optional()
        .describe('条件右值；isEmpty/isNotEmpty 可不传。'),
}).strict();

const larkBitableRecordsInput = {
    app_token: z.string()
        .describe('多维表格 App Token。base URL 中 base 后的标识；wiki 形态需先取知识库节点 obj_token。'),
    table_id: z.string()
        .describe('数据表 ID，例如 tbl...；可从多维表格 URL 或列出数据表接口获取。'),
    page_size: z.number().int().optional()
        .describe('分页大小，默认 100，最大 500。'),
    page_token: z.string().optional()
        .describe('上一页返回的 page_token；首页省略。'),
    view_id: z.string().optional()
        .describe('视图 ID。若同时传 filter 或 sort，view_id 会被忽略。'),
    field_names: z.array(z.string()).optional()
        .describe('仅返回这些字段名；省略则返回全部字段。'),
    sort: z.array(z.object({
        field_name: z.string(),
        desc: z.boolean().optional(),
    }).strict()).optional()
        .describe('排序条件。'),
    filter: z.object({
        conjunction: z.enum(['and', 'or'])
            .describe('条件逻辑连接词。'),
        conditions: z.array(bitableCondition).optional(),
    }).strict().optional()
        .describe('筛选条件；详见飞书记录筛选指南。'),
    automatic_fields: z.boolean().optional()
        .describe('为 true 时额外返回创建/修改时间与创建/修改人。'),
};
const larkBitableRecordsSchema = z.object(larkBitableRecordsInput).strict();

@Injectable()
export class LarkBitableRecordsTool implements McpTool {
    readonly name = 'codrive.lark.bitable.records';
    readonly description =
        '查询飞书多维表格（Bitable）数据表中的现有记录，支持分页、视图、字段裁剪、排序与筛选。'
        + '对应飞书 Open API「查询记录」。使用后端 LarkAbee 配置的当前环境机器人身份（test 为 Abee-dev，生产为 Abee）；该应用须已获得相应 API 权限，并对目标多维表格有读权限。'
        + '单次最多 500 行；返回 has_more / page_token 时用同一 app_token + table_id 继续翻页。'
        + '若开启了高级权限，应用需具备可管理权限，否则可能成功但返回空列表。';
    readonly inputSchema = larkBitableRecordsInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = larkBitableRecordsSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/lark-bitable-records:search',
                input,
            );
            return toBackendReadToolResult(larkBitableRecordsResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) {
                return toToolResult(fromValidationError(error, larkBitableRecordsSchema));
            }
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
