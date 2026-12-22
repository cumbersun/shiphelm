import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { projectListResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const optionalID = z.string().optional();

const projectListInput = {
    view: z.string()
        .describe('Project relation to the current authenticated user. Defaults to all visible projects.')
        .optional(),
    statuses: z.array(z.string()).optional()
        .describe('Backend-validated project statuses: planning, in_progress or completed.'),
    project_levels: z.array(z.enum(['S', 'A', 'B', 'C'])).optional()
        .describe('按项目等级筛选，数组内 OR：S、A、B、C；不是需求/Bug 的 P0–P3 优先级。'),
    name: z.string()
        .describe('Case-insensitive project-name substring filter. 只匹配项目名称；按主题找项目用 keyword。')
        .optional(),
    keyword: z.string().optional().describe(
        '按主题找项目：在项目名称、描述、背景、业务目标里做不分大小写的子串匹配（不是语义检索）。'
            + '问"和安全相关的项目"就传 "安全"；一次只传一个最核心的词，同义词（如"风控"）需另查一次。',
    ),
    health_statuses: z.array(z.string()).optional().describe(
        '按健康度筛选，数组内 OR。取值：normal=进展正常、at_risk=存在风险、off_track=进展偏离。'
            + '问"存在风险的项目/有问题的项目"传 ["at_risk","off_track"] 两档都要，并在回答里按返回的 health_status 分开说；'
            + '只传 at_risk 会漏掉更严重的进展偏离。取值以后端配置为准，传了不认识的值会直接报错并列出可用值。',
    ),
    created_from: z.string().optional().describe(
        '创建日期下限（含当天），YYYY-MM-DD，按北京时间自然日。'
            + '问"最近两周新增的项目"就传 14 天前的日期，并配 sort="created_at"。',
    ),
    created_to: z.string().optional().describe('创建日期上限（含当天），YYYY-MM-DD，按北京时间自然日。不传表示到今天。'),
    sort: z.enum(['updated_at', 'created_at']).optional().describe(
        '排序字段，均为倒序。默认 updated_at；按新增时间看项目时用 created_at。',
    ),
    project_id: optionalID,
    space_id: optionalID.describe(
        '用户点名**别的**某个空间时传它的 ID。用户没有点名空间时不要传；要只看当前空间用 space_scope="current"，不要传当前空间的 ID——'
            + '在带 created_from/created_to、health_statuses、keyword 的查询里，传了当前页面空间的 ID 而没有 space_scope="current"，'
            + '服务端会按有权限的全部空间返回，并在结果的 scope_note 里说明。',
    ),
    space_scope: z.enum(['all', 'current']).optional().describe(
        '没传 space_id 时查哪些空间：all=用户有权限的全部空间，current=用户当前所在的空间。'
            + '一般不用传，按默认即可：带 created_from/created_to、health_statuses、keyword 的查询默认 all，其余默认 current。'
            + '用户明确说"当前空间/这个空间/本空间"时传 current；明确说"所有空间/全公司"而查询又不带上述筛选时传 all。'
            + '不能与 space_id 同时传。',
    ),
    business_id: optionalID,
};

const projectListSchema = z.object(projectListInput).strict();

@Injectable()
export class ProjectListTool implements McpTool {
    readonly name = 'codrive.project.list';
    readonly description = '无分页查询当前用户可见的项目摘要，支持关系、状态、项目等级（S/A/B/C）、项目名称、空间和业务线过滤，'
        + '以及按创建日期区间、健康度、主题关键词筛选。'
        + '每行带 created_at、health_status（健康度）、benefit_achievement（收益达成，未评估为空串）和 description 摘要（最多 200 字，全文用 codrive.project.get）。'
        + '三类常见问法：最近新增的项目 → created_from + sort="created_at"；存在风险的项目 → health_statuses=["at_risk","off_track"]；'
        + '和某主题相关的项目 → keyword。'
        + '**查询范围**：这三类问法默认查用户有权限的全部空间，不是只查当前空间；用户点名某个空间才用 space_id 收窄，说"当前空间"用 space_scope="current"。'
        + '返回的 space_scope 说明这次实际查的范围（all=有权限的全部空间，space=单个空间），回答时照它说；'
        + '结果里出现 scope_note 时先读它：它说明服务端改写了范围，以及用户想要另一种范围时该怎么重查。'
        + '跨空间的结果要带上每个项目所在的空间名（行里的 space.name），不要说成"当前空间下"。'
        + '列表不含核心成员与最新进展：问"某个项目最新进展如何/核心成员是谁"用 codrive.project.get。'
        + '结果为空时如实说明筛选条件下没有匹配项目，不要改口成"没有权限"或自行放宽条件。';
    readonly inputSchema = projectListInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = projectListSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/projects:search',
                input,
            );
            return toBackendReadToolResult(projectListResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
