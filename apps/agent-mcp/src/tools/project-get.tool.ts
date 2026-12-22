import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { projectGetResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { entityRefMatches } from './entity-ref';

const projectGetInput = {
    project: z.string().describe(
        '项目的稳定 ID，或直接给 PRJ-XXXX 编号（如 PRJ-0846，也接受只给数字）——两者都可，'
            + '不必先调 codrive.entity.resolve 换 ID。',
    ),
    section_limit: z.number().int().optional().describe('每个新增分段默认10、最多100，按服务端游标续查。'),
    schedule_cursor: z.string().optional(),
    materials_cursor: z.string().optional(),
    include_sections: z.array(z.enum(['related_projects', 'schedule', 'materials'])).optional().describe(
        '要额外带上哪些分段。不传时只返回项目本身（含标签），**不会**查关联项目。'
            + 'related_projects=关联项目；schedule=当前可见需求的节点排期；materials=原生项目材料、历史文档及ART元数据/读取引用，分段独立分页。',
    ),
};

const projectGetSchema = z.object(projectGetInput).strict();

@Injectable()
export class ProjectGetTool implements McpTool {
    readonly name = 'codrive.project.get';
    readonly description = '直读单个项目的完整内容：项目正文（项目描述全文、业务目标、项目背景、范围包含/不包含、项目定位）、'
        + '项目等级 project_level（S/A/B/C）、当前挂着的标签、成员 members、最新进展 latest_progress、'
        + '健康度 health_status、收益达成 benefit_achievement，以及可选的关联项目清单。'
        + 'codrive.project.list 是**列表投影**，只有摘要类字段，读不到正文全文、成员、最新进展和标签——'
        + '要回答"这个项目到底写了什么、最新进展如何、核心成员是谁、挂了哪些标签、跟哪些项目相关"就用本工具。'
        + '**核心成员** = members 里 member_type=OWNER 的分组（角色 PMO/PDO/TO/QCO）；PARTICIPANT 是参与人，WATCHER 是关注人。'
        + '**最新进展**看 latest_progress（与项目详情页"最新进展"同源）并结合 latest_progress_status：'
        + 'ok=有进展；none=该项目确实还没有进展；unavailable=进展暂时读取失败，此时要如实说"没读到"，不能说成"没有进展"。'
        + 'latest_progress.health_status 是那条进展上报的健康度，顶层 health_status 是项目当前健康度'
        + '（normal=进展正常、at_risk=存在风险、off_track=进展偏离）。'
        + 'benefit_achievement 为空串表示尚未评估收益，不要说成"未达成"。'
        + '**问"这个项目有哪些标签"用本工具返回的 tags**，不要用 codrive.enum.list——'
        + '那个列的是空间里可选的全部标签，不是这个项目挂着的。'
        + '可选schedule和materials分段按服务端游标分页；日期仅代表当前计划，不推断历史。材料区分material_kind和真实ID，ZIP用授权下载引用，不能把ZIP字节塞进上下文。'
        + '用 codrive.project.save 的 tag_changes 增删标签之前也先读这里，确认当前状态。';
    readonly inputSchema = projectGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = projectGetSchema.parse(args);
            const parameters: string[] = [];
            if(input.include_sections?.length) parameters.push(`include_sections=${encodeURIComponent(input.include_sections.join(','))}`);
            if(input.section_limit!==undefined) parameters.push(`section_limit=${input.section_limit}`);
            if(input.schedule_cursor) parameters.push(`schedule_cursor=${encodeURIComponent(input.schedule_cursor)}`);
            if(input.materials_cursor) parameters.push(`materials_cursor=${encodeURIComponent(input.materials_cursor)}`);
            const query=parameters.length?'?'+parameters.join('&'):'';
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/projects/${encodeURIComponent(input.project.trim())}${query}`,
            );
            return toBackendReadToolResult(
                projectGetResult,
                result,
                this.name,
                // 返回的必须就是请求指名的那一个项目。请求侧可能给 PRJ- 编号、
                // 返回侧给 uuid，所以按「稳定 ID 或编号」任一命中判定，
                // 不能硬比——硬比会把一次正常读判成不匹配（写侧同族缺陷已犯过五次）。
                (value) => entityRefMatches(
                    input.project,
                    (value as Record<string, unknown>).id,
                    (value as Record<string, unknown>).project_no,
                ),
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
