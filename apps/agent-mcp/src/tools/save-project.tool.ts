import { deleteOperation, deletePageObject } from './object-delete';
import { Injectable, Optional } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { INFO_FIELD_BODY_HINT, mapInfoFieldToDescription, optionalStableId, stableId, tagChange, tagChangesDescription, withConfirmToken } from './input-schema';
import { buildConfirmSummary, type SummaryLabels } from './confirmation/confirm-summary';
import { confirmationDisplayFields } from './confirmation/display-names';
import { AgentApiClient } from '../backend/agent-api-client.service';

/**
 * 确认卡字段标签（按展示顺序）；未配标签的字段会以原键名兜底列出，见 confirm-summary.ts。
 * 2026-09-04 work_item 事故的同款防线：模型往 description 写操作说明时，卡片上直接暴露。
 */
const SUMMARY_LABELS: SummaryLabels = [
    ['name', '项目名称'],
    ['description', '项目描述'],
    ['space_id', '所属空间'],
    ['project_type', '项目类型'],
    ['project_source', '项目来源'],
    ['project_level', '项目等级'],
    ['status', '状态'],
    ['project_closed', '已关闭'],
    ['lead_business_id', '主导业务线'],
    ['business_id', '发起业务线'],
    ['business_ids', '协作业务线'],
    ['owner_user_ids', '负责人'],
    ['background', '项目背景'],
    ['business_goal', '业务目标'],
    ['include_scope', '范围（包含）'],
    ['exclude_scope', '范围（不包含）'],
    ['positioning', '项目定位'],
    ['benefit_achievement', '收益达成'],
    ['fiscal_quarter', '财年季度'],
    ['planned_delivery_date', '计划交付'],
    ['planned_closed_date', '计划关闭'],
    ['approval_date', '立项日期'],
    ['members', '成员'],
    ['member_changes', '成员变更'],
    ['tag_changes', '标签变更'],
];
const SUMMARY_LONG_TEXT = new Set([
    'description', 'background', 'business_goal', 'include_scope', 'exclude_scope', 'positioning', 'benefit_achievement',
]);

/**
 * 建/改合一（2026-08-14 工具合并第一波，对标 Linear save_issue）：
 * 项目是四对里字段重叠最多的一对（create 20 个 / update 23 个，大面积同名）。
 * `id` 缺省即创建、给定即更新。
 *
 * **wire 层仍发旧工具名与旧参数形状**（create 扁平 + POST，update 包 patch + PATCH），
 * 后端复用项目流程与审计。
 */

const projectText = z.string();
const requiredProjectText = z.string().trim().nonempty();
const projectIds = z.array(stableId);
const projectDateTime = z.union([projectText, z.number().int()]);
const projectMember = z.object({
    role_key: stableId.describe('Project participant role key, for example PM, PD, TO, QC, DEV, UI, OPS or TS.'),
    member_type: projectText.describe('Backend-validated member type, for example OWNER, PARTICIPANT or WATCHER.'),
    users: projectIds.describe('Resolved user IDs for this role.'),
}).strict();
const projectMemberChange = z.object({
    operation: z.enum(['add', 'remove', 'replace']).describe(
        'add or remove only the specified users; replace swaps the entire user set of that role group. '
            + 'Project member changes support replace — requirement member changes do not.',
    ),
    role_key: z.string().describe('Project participant role key, for example PM, PD, TO, QC, DEV, UI, OPS or TS.'),
    member_type: z.enum(['OWNER', 'PARTICIPANT', 'WATCHER']).describe(
        'Required on project member changes, unlike requirement member changes where it is optional.',
    ),
    user_ids: projectIds.optional().describe('Resolved user IDs this change applies to.'),
    use_current_user: z.boolean().optional()
        .describe('Use the authenticated current user without asking the model for a user ID.'),
}).strict();

/** 建/改共用字段——只写一遍，这正是合并要省下的重复。 */
const sharedShape = {
    name: projectText.optional().describe('Project name. Required when creating.'),
    // 2026-09-07 改名：模型可见字段叫 project_info，wire 层仍是 description（映射与理由见
    // input-schema.ts 的 mapInfoFieldToDescription）。与 work_item.save 同款防线。
    project_info: projectText.optional().describe(
        `Project description body (the long text on the project page). ${INFO_FIELD_BODY_HINT}`,
    ),
    space_id: stableId.optional()
        .describe('Space the project belongs to, from codrive.entity.resolve — never a display name. Required when creating.'),
    lead_business_id: stableId.optional()
        .describe('Primary (lead) business line ID from codrive.entity.resolve. Optional when creating — omit rather than asking.'),
    business_id: optionalStableId.optional().describe('Initiating business line ID.'),
    business_ids: projectIds.optional().describe('Collaborating business line IDs.'),
    project_source: projectText.optional()
        .describe('Backend-validated project source, for example PRODUCT, TECH_DEBT, TEMPORARY or OKR.'),
    background: projectText.optional().describe('Project background; required when creating.'),
    include_scope: projectText.optional().describe('In-scope description for this period; required when creating.'),
    exclude_scope: projectText.optional().describe('Out-of-scope description for this period; optional.'),
    business_goal: projectText.optional().describe('Business goal this project serves; required when creating.'),
    positioning: projectText.optional(),
    owner_user_ids: projectIds.optional().describe('Project owner user IDs.'),
    project_type: projectText.optional()
        .describe('Backend-validated project type, for example BUSINESS, TECH or ITERATION. Required when creating.'),
    project_level: z.enum(['S', 'A', 'B', 'C']).optional()
        .describe('项目等级 S/A/B/C；新建时省略沿用平台默认 A。项目不再使用 priority，不能把 P0/P1/P2/P3 当作等级。'),
    planned_delivery_date: projectDateTime.optional(),
    planned_closed_date: projectDateTime.optional(),
    approval_date: projectDateTime.optional(),
};

/** 模型看到的合并入参：全部可选，靠 describe 说明各字段适用于哪一侧。 */
const saveProjectInput = {
    operation: deleteOperation,
    id: stableId.optional().describe(
        '要更新的项目：稳定 ID 或 PRJ-XXXX 编号（如 PRJ-0853，也接受 PRJ-853 与只给数字）——'
        + '两者都可，不必先调 codrive.entity.resolve 换 ID，与 codrive.project.get 同一口径。'
        + '留空表示新建。不要传 REQ-/BUG-/WI-/ART- 编号，种类不符会被直接拒绝。',
    ),
    ...sharedShape,
    members: z.array(projectMember).optional().describe(
        'Create only. Project team role groups beyond owners, for example PM/PD assignments. '
            + 'To change members of an existing project use member_changes instead.',
    ),
    fiscal_quarter: projectText.optional().describe('Update only.'),
    benefit_achievement: projectText.optional().describe('Update only.'),
    status: z.enum(['planning', 'in_progress', 'completed']).optional()
        .describe('Update only. Project implementation status: planning, in_progress or completed.'),
    project_closed: z.boolean().optional().describe('Update only.'),
    member_changes: z.array(projectMemberChange).optional()
        .describe('Update only. Add, remove or replace project members by role.'),
    tag_changes: z.array(tagChange).optional()
        .describe(tagChangesDescription('project', 'codrive.project.get — its tags field')),
};

/** 创建分支：保留项目必填与类型约束，项目等级可省略以使用平台默认值。 */
const legacyCreateSchema = z.object({
    name: projectText,
    description: projectText.optional(),
    space_id: stableId,
    business_id: stableId.optional(),
    business_ids: projectIds.optional(),
    lead_business_id: stableId.optional(),
    project_source: projectText.optional(),
    background: requiredProjectText,
    include_scope: requiredProjectText,
    exclude_scope: projectText.optional(),
    business_goal: requiredProjectText,
    positioning: projectText.optional(),
    owner_user_ids: projectIds.optional(),
    project_type: projectText,
    project_level: z.enum(['S', 'A', 'B', 'C']).optional(),
    planned_delivery_date: projectDateTime.optional(),
    planned_closed_date: projectDateTime.optional(),
    approval_date: projectDateTime.optional(),
    members: z.array(projectMember).optional(),
}).strict();

/** 更新分支：只传本次指定的项目字段。 */
const legacyPatchSchema = z.object({
    space_id: stableId.optional(),
    name: projectText.optional(),
    description: projectText.optional(),
    lead_business_id: stableId.optional(),
    project_source: z.enum(['PRODUCT', 'TECH_DEBT', 'TEMPORARY', 'OKR']).optional(),
    fiscal_quarter: projectText.optional(),
    background: projectText.optional(),
    include_scope: projectText.optional(),
    exclude_scope: projectText.optional(),
    business_goal: projectText.optional(),
    positioning: projectText.optional(),
    benefit_achievement: projectText.optional(),
    business_id: optionalStableId.optional(),
    business_ids: projectIds.optional(),
    owner_user_ids: projectIds.optional(),
    project_type: z.enum(['BUSINESS', 'TECH', 'ITERATION']).optional(),
    project_level: z.enum(['S', 'A', 'B', 'C']).optional(),
    status: z.enum(['planning', 'in_progress', 'completed']).optional(),
    project_closed: z.boolean().optional(),
    planned_delivery_date: projectDateTime.optional(),
    planned_closed_date: projectDateTime.optional(),
    approval_date: projectDateTime.optional(),
    member_changes: z.array(projectMemberChange).optional(),
    tag_changes: z.array(tagChange).optional(),
}).strict();

const saveProjectSchema = z.object(saveProjectInput).strict();

function omitUndefined(value: Record<string, unknown>): Record<string, unknown> {
    return Object.fromEntries(Object.entries(value).filter(([, item]) => item !== undefined));
}

@Injectable()
export class SaveProjectTool implements McpTool {
    readonly name = 'codrive.project.save';
    readonly description = '已有 项目 的删除用 operation=delete，将预览连带影响。创建或更新项目：省略 id 表示新建（业务目标、项目背景和项目范围（包含）必填，'
        + '项目范围（不包含）可选，项目等级 project_level 为 S/A/B/C，不使用项目优先级）；给定 id 表示更新该项目，只传用户明确要求改的字段，不要把未提及字段、历史值或猜测值一起传；用户只说\"改一下\"却没给出具体字段和新值时先追问，不要生成空更新，成员用 member_changes 增量调整。'
        + '**新建项目有身份门槛：只有系统管理员和资源池角色为 PMO 的人可以创建**（更新已有项目不受这条限制，仍按项目成员权限）。'
        + '工具无法预先得知当前用户是否满足，无权限时 backend 会拒绝并给出原因——'
        + '此时把原因原样告诉用户并建议联系 PMO 或系统管理员代为创建，不要重试、不要改参数再试、不要改用其他工具绕行。'
        + 'backend 复用现有项目流程完成权限、业务规则、事务、Nexus 映射和审计，返回可查询 action_id。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(saveProjectInput);

    constructor(private readonly executor: AgentWriteExecutor, @Optional() private readonly agentApi?: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        if (args.operation !== undefined) return deletePageObject('project', args, this.agentApi, this.executor);
        let activeSchema: z.ZodTypeAny = saveProjectSchema;
        try {
            const { id, ...rest } = saveProjectSchema.parse(args);
            // 模型侧 project_info → wire 层 description；后端、审计、确认票指纹全部照旧。
            const fields = mapInfoFieldToDescription(omitUndefined(rest), 'project_info');

            if (id === undefined) {
                activeSchema = legacyCreateSchema;
                const created = legacyCreateSchema.parse(fields);
                const summaryFields = await confirmationDisplayFields(created, this.agentApi);
                return this.executor.execute({
                    tool: 'codrive.project.create',
                    target: { type: 'space', id: created.space_id },
                    arguments: created,
                    method: 'POST',
                    path: '/api/agent/projects',
                    confirmSummary: buildConfirmSummary('新建项目', summaryFields, SUMMARY_LABELS, { longTextKeys: SUMMARY_LONG_TEXT }),
                });
            }

            activeSchema = legacyPatchSchema;
            const patch = legacyPatchSchema.parse(fields);
            const summaryPatch = await confirmationDisplayFields(patch, this.agentApi);
            const projectDisplay = await confirmationDisplayFields({ project_id: id }, this.agentApi);
            return this.executor.execute({
                tool: 'codrive.project.update',
                target: { type: 'project', id },
                arguments: { project_id: id, patch },
                method: 'PATCH',
                path: `/api/agent/projects/${encodeURIComponent(id)}`,
                confirmSummary: buildConfirmSummary('更新项目', summaryPatch, SUMMARY_LABELS, {
                    longTextKeys: SUMMARY_LONG_TEXT,
                    extra: [['项目', String(projectDisplay.project_id)]],
                }),
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, activeSchema, args, { infoKey: 'project_info' }));
            throw error;
        }
    }
}
