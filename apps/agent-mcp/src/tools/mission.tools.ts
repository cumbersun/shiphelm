import { STATISTICS_TIME_HINT, STATISTICS_FRESHNESS_HINT, STATISTICS_FAILURE_HINT, statisticsFailure } from './statistics-contract';
import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { getUserContext } from '../auth/user-context';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { withConfirmToken, INFO_FIELD_BODY_HINT } from './input-schema';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, internalFailure, toToolResult } from './result';
import { toBackendReadToolResult } from './read-result';
import { entityRefMatches } from './entity-ref';
import { missionListResult, missionResult, type Mission } from './mission-schema';
import { buildConfirmSummary } from './confirmation/confirm-summary';
import { confirmationDisplayFields } from './confirmation/display-names';
import { isoDate } from './schema';

const uuid = z.string().trim();
const ref = z.string().trim().describe('任务管理UUID或MIS-编号；格式与对象归属由后端校验。');
const status = z.enum(['pending', 'in_progress', 'completed']);
const priority = z.enum(['P0', 'P1', 'P2', 'P3']);
const filter = z.object({ logic: z.enum(['AND', 'OR']).optional(), children: z.array(z.record(z.unknown())).optional(), field: z.string().optional(), operator: z.string().optional(), value: z.unknown().optional() }).strict();
const listInput = {
    space_id: uuid.optional().describe('单空间；不传沿用当前页面空间。与space_ids、all_visible_spaces互斥。'),
    space_ids: z.array(uuid).optional(),
    all_visible_spaces: z.boolean().optional().describe('仅用户明确要求跨全部可见空间时使用；仍受调用者权限限制。'),
    view: z.enum(['all', 'created', 'participating', 'watching']).optional().describe('默认all；其余指当前认证用户创建/参与/关注的，不从模型取得当前用户ID。'),
    keyword: z.string().trim().optional().describe('与任务管理页面相同，搜索任务标题或MIS编号。'),
    filter: filter.optional().describe('字段及操作符通过describe_statistics发现；支持AND/OR组合，与列表和统计共用。'),
    sort: z.array(z.object({ key: z.string(), direction: z.enum(['asc', 'desc']) }).strict()).optional(),
    limit: z.number().int().optional().describe('仅明细，默认10，最多100；不影响统计总量。'),
    cursor: z.string().optional().describe('原样传上页next_cursor；保持全部过滤条件不变。'),
    summary_only: z.boolean().optional().describe('数量、分布、风险或工作分布用true，数据库聚合，不取明细自己数。'),
    describe_statistics: z.boolean().optional().describe('单独true可发现筛选、分组字段和统计定义，不查业务数据。'),
    group_by: z.array(z.string()).optional().describe('仅统计，最多3维：如status、priority、assignee_user、lead_business、iteration、created_by。'),
    risk: z.enum(['overdue', 'due_today', 'due_next_7_days', 'unscheduled', 'unassigned', 'open']).optional().describe('可直接用于统计后的列表下钻；逾期不包括已完成和无截止日期任务。'),
    trend: z.object({ field: z.enum(['created_at', 'completed_at', 'planned_end_at']), bucket: z.enum(['day', 'week', 'month']), from: isoDate, to: isoDate }).strict().optional().describe('仅统计，必须明确时间字段；日期含首尾日，UTC+8，周从周一开始。'),
};
const listSchema = z.object(listInput).strict();
const memberChange = z.object({ operation: z.enum(['add', 'remove', 'replace']), member_type: z.enum(['PARTICIPANT', 'WATCHER']), user_ids: z.array(uuid) }).strict();
const businessChange = z.object({ operation: z.enum(['add', 'remove', 'replace']), business_ids: z.array(uuid) }).strict();
const saveInput = {
    id: ref.optional().describe('无id新建，有id修改。'),
    space_id: uuid.optional().describe('新建所属空间，不传沿用当前页面空间；修改不能移动空间。'),
    title: z.string().trim().describe('任务标题1至100字，后端校验。').optional(),
    mission_info: z.string().optional().describe(`任务描述正文；空串清空。${INFO_FIELD_BODY_HINT}`),
    mission_info_format: z.enum(['text', 'markdown', 'html']).optional().describe('mission_info的格式；Markdown转页面富文本，HTML经过安全清理；省略兼容原正文。'),
    priority: priority.optional().describe('新建默认P2；修改时省略保留。'),
    status: status.optional().describe('仅修改；已完成为终态，不能重开。'),
    assignee_user_id: uuid.optional().describe('经办人的平台用户ID；新建未指定默认当前认证用户，修改省略保留，不允许清空。'),
    lead_business_id: uuid.optional().describe('新建必填，主导业务线ID。修改此字段会清除旧迭代，除非同时指定合法新迭代。'),
    iteration_id: uuid.or(z.literal('')).optional().describe('空串清除迭代。'),
    estimate_days: z.number().finite().nullable().optional().describe('计划人天，精度0.1；null明确清空。首次完整排期且估时未填时按含首尾自然日补值，显式值（含0）优先。'),
    planned_start_at: isoDate.nullable().optional().describe('开始日期YYYY-MM-DD；null清除。最终首尾必须成对。'),
    planned_end_at: isoDate.nullable().optional().describe('完成日期YYYY-MM-DD；null清除。'),
    member_changes: z.array(memberChange).optional().describe('参与人或关注人增删；replace仅在用户明确整体替换时使用。经办人使用assignee_user_id。'),
    collaboration_business_changes: z.array(businessChange).optional().describe('协作业务线增删；不改动主导业务线。'),
};
// Business defaults, ranges, required creation fields and final-state rules are authoritative in backend.
const saveSchema = z.object(saveInput).strict();
const deleteSchema = z.object({ id: ref }).strict();
function toolError(error: unknown, schema: z.ZodTypeAny, statistics = false): McpToolResult {
    if (error instanceof ZodError) return toToolResult(fromValidationError(error, schema, undefined, { infoKey: 'mission_info' }));
    if (error instanceof AgentApiError) return toToolResult(statisticsFailure(error, statistics));
    throw error;
}
async function readMission(api: AgentApiClient, id: string): Promise<Mission | null> {
    const data = missionResult.safeParse(await api.request('GET', `/api/agent/missions/${encodeURIComponent(id)}`));
    return data.success && entityRefMatches(id, data.data.id, data.data.missionNo) ? data.data : null;
}
@Injectable()
export class MissionListTool implements McpTool {
    readonly name = 'codrive.mission.list';
    readonly description = '查询Codrive「任务管理」的MIS独立任务，支持关系、筛选、排序、游标分页。默认当前空间最近更新10条；明确全部可见空间才用all_visible_spaces。数量/分布/逾期/到期/未排期/未分配/按人计划估时/时间趋势用summary_only=true，数据库完整聚合，不翻页自己数。describe_statistics=true发现字段。时间问题必须先确定创建/完成/计划截止口径，不能互换；trend仅代表当前存储时间，不重建历史快照。统计返回口径、快照时刻及下钻条件；空估时不等于0工时，计划估时不代表真实投入或产能。统计失败不得自动拆空间、抽样或重试冒充完整结果。节点子任务用work_item.search，执行记录用task.search，飞书待办用abee.todos。' + STATISTICS_TIME_HINT + STATISTICS_FRESHNESS_HINT + STATISTICS_FAILURE_HINT;
    readonly inputSchema = listInput;
    constructor(private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try { const input = listSchema.parse(args); return toBackendReadToolResult(missionListResult, await this.api.request('POST', '/api/agent/missions:search', input), this.name); }
        catch (error) { return toolError(error, listSchema, args.summary_only === true); }
    }
}
export { MissionGetTool } from './mission-get.tool';
@Injectable()
export class SaveMissionTool implements McpTool {
    readonly name = 'codrive.mission.save';
    readonly description = '创建或修改Codrive「任务管理」独立任务（MIS），不依赖需求/节点。无id新建，title和lead_business_id必填；当前空间、当前用户经办、P2、pending为创建默认值，无需询问用户补默认。给id修改，只传用户明确字段；省略保留，成员/协作业务线用增量变更。排期成对，估时可空；改主导业务线清旧迭代。创建人/经办人/管理员可改，完成态不能重开。复用确认、版本冲突、权限、幂等及审计，不将操作说明写进mission_info。';
    readonly inputSchema = withConfirmToken(saveInput);
    constructor(private readonly executor: AgentWriteExecutor, private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const { id, mission_info, mission_info_format, ...rest } = saveSchema.parse(args);
            const fields: Record<string, unknown> = Object.fromEntries(Object.entries(rest).filter(([, value]) => value !== undefined));
            if (mission_info !== undefined) fields.description = mission_info;
            if (mission_info_format !== undefined) fields.description_format = mission_info_format;
            // Bind the effective creation space to both confirmation and idempotency fingerprints.
            const pageSpace = getUserContext()?.spaceId;
            if (!id && fields.space_id === undefined && pageSpace) fields.space_id = pageSpace;
            const current = id ? await readMission(this.api, id) : undefined;
            if (id && !current) return toToolResult(internalFailure());
            const display = await confirmationDisplayFields(fields, this.api);
            return this.executor.execute({
                tool: current ? 'codrive.mission.update' : 'codrive.mission.create',
                target: { type: current ? 'mission' : 'space', id: current?.id ?? String(fields.space_id ?? '') },
                arguments: current ? { mission_id: current.id, expected_updated_at: current.updatedAt, patch: fields } : fields,
                method: current ? 'PATCH' : 'POST', path: `/api/agent/missions${current ? `/${encodeURIComponent(current.id)}` : ''}`,
                confirmSummary: buildConfirmSummary(current ? `修改任务「${current.missionNo} ${current.title}」` : '新建独立任务', display, [
                    ['space_id', '空间'], ['title', '任务名称'], ['description', '任务描述'], ['priority', '优先级'], ['status', '状态'],
                    ['assignee_user_id', '经办人'], ['lead_business_id', '主导业务线'], ['iteration_id', '迭代'],
                    ['planned_start_at', '开始排期'], ['planned_end_at', '完成排期'], ['estimate_days', '计划人天'],
                    ['member_changes', '成员变更'], ['collaboration_business_changes', '协作业务线变更'],
                ], { longTextKeys: new Set(['description']), extra: !current ? [
                    ...(!fields.assignee_user_id ? [['经办人', '默认当前用户'] as [string, string]] : []),
                    ...(!fields.space_id ? [['空间', '当前页面空间'] as [string, string]] : []),
                    ['初始状态', '待处理'], ...(!fields.priority ? [['优先级', 'P2'] as [string, string]] : []),
                ] : [] }),
            });
        } catch (error) { return toolError(error, saveSchema); }
    }
}
@Injectable()
export class DeleteMissionTool implements McpTool {
    readonly name = 'codrive.mission.delete';
    readonly description = '删除任务管理MIS独立任务；仅创建人/所属空间管理员/系统管理员，已完成或有受保护产出物不能删。展示任务并取得用户确认后执行，版本变化须重新确认。不是WI工作项或飞书待办。';
    readonly inputSchema = withConfirmToken({ id: ref });
    constructor(private readonly executor: AgentWriteExecutor, private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const { id } = deleteSchema.parse(args); const current = await readMission(this.api, id);
            if (!current) return toToolResult(internalFailure());
            return this.executor.execute({ tool: this.name, target: { type: 'mission', id: current.id }, arguments: { mission_id: current.id, expected_updated_at: current.updatedAt }, method: 'DELETE', path: `/api/agent/missions/${current.id}`, confirmSummary: { action: '删除任务', fields: [{ label: '任务', value: `${current.missionNo} ${current.title}` }] } });
        } catch (error) { return toolError(error, deleteSchema); }
    }
}
