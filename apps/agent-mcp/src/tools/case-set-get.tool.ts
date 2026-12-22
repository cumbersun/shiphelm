import { readMarkdown, runCaseOperation } from './case-management.tools';
import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { caseSetGetResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const caseSetGetInput = {
    format: z.enum(['json', 'markdown']).optional().describe('默认 json。Markdown 集合读取原文用 markdown，可传文档 version，省略 view。'),
    set_id: z.string().trim().nonempty().describe(
        '用例集的稳定 ID（uuid），可用 codrive.case_set.list 按空间或需求查找，也可取自保存结果或用例集页面。'
            + '用例集没有 REQ-/PRJ- 式编号，别传其他对象的编号。',
    ),
    view: z.enum(['published', 'working']).optional().describe(
        '读哪个视图：published（默认）= 已发布版本（集合未发布时报 CASE_SET_UNPUBLISHED）；'
            + 'working = 工作区当前内容（api_credential 凭证需 case:working-read scope，集合创建者读自己的草稿集合不受限）。',
    ),
    version: z.number().int().optional().describe(
        'published 视图下指定要读的集合版本号（正整数，存在性由服务端校验，查不到报 CASE_VERSION_NOT_FOUND）；'
            + '省略读最新已发布版本。working 视图不接受版本号。',
    ),
};

const caseSetGetSchema = z.object(caseSetGetInput).strict();

@Injectable()
export class CaseSetGetTool implements McpTool {
    readonly name = 'codrive.case_set.get';
    readonly description = '读取单个测试用例集的完整内容（graph）：集合头、分组树（groups）与全部用例'
        + '（cases，含标题/前置条件/步骤/等级/自定义字段/标签、display_no、生命周期与评审状态）。'
        + 'Markdown 集合原文用 format=markdown，version 指文档版本。默认读已发布版本；view=working 读工作区草稿。'
        + '刚用 codrive.case_set.save 新建的集合尚未发布，回读请用 view=working。';
    readonly inputSchema = caseSetGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = caseSetGetSchema.parse(args);
            if (input.format === 'markdown') {
                const { format, ...fields } = input;
                return runCaseOperation(this.name, readMarkdown, fields, this.agentApi);
            }
            const params = new URLSearchParams();
            if (input.view) params.set('view', input.view);
            if (input.version !== undefined) params.set('version', String(input.version));
            const encoded = params.toString();
            const query = encoded ? `?${encoded}` : '';
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/case-sets/${encodeURIComponent(input.set_id)}${query}`,
            );
            return toBackendReadToolResult(
                caseSetGetResult,
                result,
                this.name,
                // 返回的必须就是请求指名的那个集合；set_id 只有 uuid 一种写法，逐字比对即可。
                (value) => (value as { set: { id: string } }).set.id === input.set_id,
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, caseSetGetSchema, args));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
