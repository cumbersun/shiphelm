import { Injectable, Optional } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, toToolResult } from './result';
import { isoDate, isoDateOrEmpty } from './schema';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { buildConfirmSummary, type SummaryLabels } from './confirmation/confirm-summary';
import { confirmationDisplayFields } from './confirmation/display-names';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { INFO_FIELD_BODY_HINT, mapInfoFieldToDescription, PRIORITY_HINT, stableId, trimmedText, withConfirmToken, workItemRef } from './input-schema';

/**
 * 建/改合一（2026-08-14 工具合并第一波，对标 Linear save_issue）：
 * 工作项的创建与更新 95% 字段相同，此前拆成 codrive.work_item.create /
 * .update 两个工具，同一份字段说明要写两遍，模型每次还要先判断"该建还是该改"。
 * 合并后模型只看一个扁平 schema，`id` 缺省即创建、给定即更新。
 *
 * **wire 层仍发旧工具名与旧参数形状**（create 扁平 + POST，update 包 patch + PATCH）：
 * 后端 validateAgentWrite 钉死了期望的 mcp_tool 字符串，write-result-contract.ts
 * 的结果校验也按旧参数键名（work_item_id）比对，保持旧契约可让本次合并对后端、
 * 审计留痕、结果校验链路完全零改动。以后若要清账，再让后端接受新名即可。
 */

/** 建/改共用字段——只写一遍，这正是合并要省下的重复。 */
const sharedShape = {
    title: trimmedText(true).optional()
        .describe('Work item title. Required when creating; omit when updating to leave unchanged.'),
    // 2026-09-07 改名：模型可见字段叫 work_item_info，wire 层仍是 description（映射见
    // input-schema.ts 的 mapInfoFieldToDescription，那里写了为什么不能叫 description）。
    // 沿革：2026-09-04 prod 事故——模型把 description 当"本次操作的说明"填，每次措辞不同 →
    // CONFIRM_PARAMS_DRIFTED；补 describe 对冲后 pre 仍 1/2 复现，故改名。
    work_item_info: trimmedText().optional().describe(
        `Work item description body (the long text on the item page). ${INFO_FIELD_BODY_HINT}`,
    ),
    priority: z.string().optional().describe(PRIORITY_HINT + ' Omit when creating if unclear; defaults to P2.'),
    assignee_user_id: stableId.optional().describe(
        'Resolved assignee user ID — a single ID, not an array; work items have one owner and no role or member '
            + 'structure. Leave empty when creating if the user did not name an assignee — the server defaults it '
            + 'to the creator, so state "经办人：默认当前用户" on the confirmation card, never "未分配". Do not call '
            + 'codrive.user.me just to fill this, and do not guess or fabricate a user ID.',
    ),
    // PD 反馈（2026-09-04）：用户只说"排期写到今天"，模型只填了截止日期就出确认卡，没追问开始日期。
    // 业务口径：排期 = 计划开始 + 计划截止一对，缺一个就先问用户另一个，不猜、不只写一半。
    planned_start_at: isoDateOrEmpty.optional().describe(
        'Planned start date (YYYY-MM-DD). Scheduling is a pair: when the user gives only one of start/end and '
            + 'the item has no existing value for the other, ASK the user for the missing date before calling — '
            + 'do not guess it and do not write just one side. When the item already has the other date and the '
            + 'user only changes this one, pass the existing value for the other side unchanged. Empty string clears.',
    ),
    planned_end_at: isoDateOrEmpty.optional().describe(
        'Planned end date (YYYY-MM-DD). Same pairing rule as planned_start_at: if the user only mentioned an end '
            + 'date (e.g. 「排期写到今天」) and the item has no planned start yet, ask for the start date first '
            + 'instead of writing the end date alone. Empty string clears.',
    ),
    estimate_days: z.number().optional(),
};

/** 模型看到的合并入参：全部可选，靠 describe 说明各字段适用于哪一侧。 */
const saveWorkItemInput = {
    id: workItemRef.optional().describe(
        '要更新的工作项：稳定 ID 或 WI-123 编号（也接受只给数字）。留空表示新建。'
        + '不要传 REQ-/BUG-/ART- 编号——种类不符会被直接拒绝。',
    ),
    requirement_id: stableId.optional().describe(
        'Requirement owning the target node, from codrive.entity.resolve — never a display name or title. '
            + 'Required when creating; ignored when updating.',
    ),
    node_id: stableId.optional().describe(
        'Node to create the work item under, from codrive.requirement_node.search or codrive.entity.resolve. '
            + 'Required when creating; ignored when updating. '
            + 'Some names that look like nodes in the flow bar are actually work items sitting under a real '
            + 'node — most often the AI review items 「需求信息审查」and「需求质量审查」. When the user names one '
            + 'of those, create under the real node it sits on and spell that relationship out on the '
            + 'confirmation card, e.g. 「需求提出（你说的『需求信息审查』是挂在该节点下的 AI 审查项）」, so the user '
            + 'can see where the task actually lands and correct it there. A bare node name would read as if '
            + 'you misheard them. If the name matches no node and no work item, say so and list the real nodes '
            + 'instead of picking the closest-sounding one.',
    ),
    ...sharedShape,
    status: z.string().optional()
        .describe(
            'Update only. Backend-validated work item status: pending, in_progress, completed or skipped. '
            + 'Only set skipped when the user explicitly asks to skip/mark this item as skipped — never '
            + 'propose it as a workaround when the user actually asked to delete the item (there is no '
            + 'delete tool; tell the user deletion is unsupported instead of substituting skipped).',
        ),
};

/** 创建分支：与合并前 codrive.work_item.create 完全一致的必填与类型约束。 */
const legacyCreateSchema = z.object({
    requirement_id: stableId.describe('Requirement owning the target node.'),
    node_id: stableId.describe('Node to create the work item under.'),
    title: trimmedText(true),
    description: trimmedText().optional(),
    priority: z.string().optional(),
    assignee_user_id: stableId.optional(),
    planned_start_at: isoDate.optional(),
    planned_end_at: isoDate.optional(),
    estimate_days: z.number().optional(),
}).strict();

/** 更新分支：与合并前 codrive.work_item.update 的 patch 完全一致。 */
const legacyPatchSchema = z.object({
    title: trimmedText(true).optional(),
    description: trimmedText().optional(),
    priority: z.string().optional(),
    assignee_user_id: stableId.optional(),
    status: z.string().optional(),
    planned_start_at: isoDateOrEmpty.optional(),
    planned_end_at: isoDateOrEmpty.optional(),
    estimate_days: z.number().optional(),
}).strict();

const saveWorkItemSchema = z.object(saveWorkItemInput).strict();

function omitUndefined(value: Record<string, unknown>): Record<string, unknown> {
    return Object.fromEntries(Object.entries(value).filter(([, item]) => item !== undefined));
}

/**
 * 更新分支要剥掉的创建专用字段。describe 早就承诺 "ignored when updating"，但此前代码是交给
 * `legacyPatchSchema.strict()` 直接拒（prod 2026-09-04 10:55 实测："Unrecognized key(s) in object:
 * 'requirement_id'"）——模型照 describe 做也失败。现在让代码兑现 describe：剥离、不报错。
 */
const CREATE_ONLY_FIELDS = ['requirement_id', 'node_id'] as const;

/** 确认卡字段标签（按展示顺序）；生成逻辑见 confirmation/confirm-summary.ts（四个写工具共用）。 */
const SUMMARY_LABELS: SummaryLabels = [
    ['requirement_id', '所属需求'],
    ['node_id', '所属节点'],
    ['title', '标题'],
    ['description', '描述'],
    ['status', '状态'],
    ['priority', '优先级'],
    ['assignee_user_id', '经办人'],
    ['planned_start_at', '计划开始'],
    ['planned_end_at', '计划截止'],
    ['estimate_days', '预估天数'],
];
const SUMMARY_LONG_TEXT = new Set(['title', 'description']);

@Injectable()
export class SaveWorkItemTool implements McpTool {
    readonly name = 'codrive.work_item.save';
    readonly description = '创建或更新工作项：省略 id 表示在指定需求节点下新建（需求、节点、标题必填，'
        + '用户没点名经办人时 assignee_user_id 留空即可，后端会默认挂创建人本人，确认卡写"经办人：默认当前用户"，不要写"未分配"，也不必先调 codrive.user.me 取 uid）；'
        + '给定 id 表示更新该工作项，只传用户明确要求改的字段，不要把未提及字段、历史值或猜测值一起传；用户只说\"改一下\"却没给出具体字段和新值时先追问，不要生成空更新。'
        + '流程条上像节点、节点列表里却查不到的名字（最常见的是「需求信息审查」「需求质量审查」这两个 AI 审查项），'
        + '其实是挂在某个真实节点下的工作项：照它所在的真实节点建，并在确认卡上把关系写出来，'
        + '例如"需求提出（你说的『需求信息审查』是挂在该节点下的 AI 审查项）"，让用户看得出任务实际落在哪儿；'
        + '名字连工作项里也找不到时，如实说找不到并列出真实节点，不要挑个名字最像的顶上。'
        + '排期是"计划开始 + 计划截止"一对：用户只给了其中一个、而该项另一个日期还是空的，先反问另一个日期再调用，不要只写一半；'
        + '不支持删除或新增评论，返回可查询 action_id。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(saveWorkItemInput);

    constructor(private readonly executor: AgentWriteExecutor, @Optional() private readonly agentApi?: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        let activeSchema: z.ZodTypeAny = saveWorkItemSchema;
        try {
            const { id, ...rest } = saveWorkItemSchema.parse(args);
            // 模型侧 work_item_info → wire 层 description；后端、审计、确认票指纹全部照旧。
            const fields = mapInfoFieldToDescription(omitUndefined(rest), 'work_item_info');

            if (id === undefined) {
                activeSchema = legacyCreateSchema;
                const created = legacyCreateSchema.parse(fields);
                const summaryFields = await confirmationDisplayFields(created, this.agentApi);
                return this.executor.execute({
                    tool: 'codrive.work_item.create',
                    target: { type: 'node', id: created.node_id },
                    arguments: created,
                    method: 'POST',
                    path: '/api/agent/work-items',
                    confirmSummary: buildConfirmSummary('新建工作项', summaryFields, SUMMARY_LABELS, {
                        longTextKeys: SUMMARY_LONG_TEXT,
                        // T74：留空由服务端默认挂创建人，卡片上照实写，不留"未分配"的想象空间。
                        extra: created.assignee_user_id === undefined ? [['经办人', '默认当前用户']] : [],
                    }),
                });
            }

            // describe 承诺 "ignored when updating"，这里兑现：剥掉而不是让 strict() 拒。
            for (const key of CREATE_ONLY_FIELDS) delete fields[key];

            activeSchema = legacyPatchSchema;
            const patch = legacyPatchSchema.parse(fields);
            const summaryPatch = await confirmationDisplayFields(patch, this.agentApi);
            const workItemDisplay = await confirmationDisplayFields({ work_item_id: id }, this.agentApi);
            return this.executor.execute({
                tool: 'codrive.work_item.update',
                target: { type: 'work_item', id },
                arguments: { work_item_id: id, patch },
                method: 'PATCH',
                path: `/api/agent/work-items/${encodeURIComponent(id)}`,
                confirmSummary: buildConfirmSummary('更新工作项', summaryPatch, SUMMARY_LABELS, {
                    longTextKeys: SUMMARY_LONG_TEXT,
                    extra: [['工作项', String(workItemDisplay.work_item_id)]],
                }),
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, activeSchema, undefined, { infoKey: 'work_item_info' }));
            throw error;
        }
    }
}
