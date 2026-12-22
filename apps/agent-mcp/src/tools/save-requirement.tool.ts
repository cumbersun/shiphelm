import { requirementOperationShape, runRequirementOperation } from './requirement-operation';
import { Injectable, Optional } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { isoDate, isoDateOrEmpty } from './schema';
import { INFO_FIELD_BODY_HINT, mapInfoFieldToDescription, optionalStableId, PRIORITY_HINT, stableId, trimmedText, withConfirmToken , tagChange, tagChangesDescription } from './input-schema';
import { buildConfirmSummary, type SummaryLabels } from './confirmation/confirm-summary';
import { confirmationDisplayFields } from './confirmation/display-names';
import { AgentApiClient } from '../backend/agent-api-client.service';

/**
 * 确认卡字段标签（按展示顺序）；未配标签的字段会以原键名兜底列出，见 confirm-summary.ts。
 * 2026-09-04 work_item 事故的同款防线：模型往 description 写操作说明时，卡片上直接暴露。
 */
const SUMMARY_LABELS: SummaryLabels = [
    ['title', '标题'],
    ['description', '描述'],
    ['summary', '摘要'],
    ['status', '状态'],
    ['priority', '优先级'],
    ['owner_user_id', '负责人'],
    ['expected_go_live', '预计上线'],
    ['project_id', '所属项目'],
    ['template_id', '模板'],
    ['space_id', '所属空间'],
    ['business_id', '主导业务线'],
    ['business_ids', '业务线（首项为主导）'],
    ['collaboration_business_ids', '协作业务线'],
    ['info_review_sites', '所属站点'],
    ['regional_collaboration_team', '协作团队'],
    ['regional_operations', '运营需求'],
    ['regional_source', '需求来源'],
    ['regional_publicity', '是否宣发'],
    ['related_requirement_ids', '关联需求'],
    ['actual_proposer', '实际提出人'],
    ['watcher_user_ids', '关注人'],
    ['members', '成员'],
    ['member_changes', '成员变更'],
    ['tag_changes', '标签变更'],
];
const SUMMARY_LONG_TEXT = new Set(['description', 'summary']);

/**
 * 建/改合一（2026-08-14 工具合并第一波，对标 Linear save_issue）：
 * `id` 缺省即创建、给定即更新。
 *
 * **wire 层仍发旧工具名与旧参数形状**（create 扁平 + POST，update 包 patch + PATCH，
 * expected_version 与 patch 平级），后端与结果校验链路零改动。
 *
 * 更新侧保留了合并前的一条硬约束：生命周期状态变更（终止/重启）与普通字段更新互斥，
 * 由 legacyPatchSchema 的 union 保证——传了 status 就不能同时传其他字段。
 */

const requirementMember = z.object({
    role_key: stableId.describe('Participant role key, for example PMO, PM, PD, DEV, QC, UI, OPS or TS.'),
    member_type: z.enum(['OWNER', 'PARTICIPANT', 'WATCHER'])
        .describe('Use PARTICIPANT for requirement participants; watchers go through watcher_user_ids instead.'),
    users: z.array(stableId).describe(
        'Resolved user IDs for this role. Leave empty if unclear who should fill this role — '
            + 'it is fine for every role group to have zero users; a human assigns people during review. '
            + 'Do not guess or fabricate a user ID.',
    ),
}).strict();

/**
 * 标签增量。**刻意不做成"传完整标签列表"**：需求上除了人打的标签，还有系统按协作规则
 * 自动打的；模型看不到也不该关心它们，一旦做成整体替换，没回传就等于删掉——
 * 与 codrive.node.assign「整体替换顶掉原有成员」是同一个坑，这里从入参形状上堵死。
 */

const requirementMemberChange = z.object({
    operation: z.enum(['add', 'remove']).describe(
        'Incrementally add or remove only the specified users. Requirement member changes support add and '
            + 'remove only — unlike project member changes there is no replace here.',
    ),
    role_key: trimmedText(true).describe('Requirement participant role key, for example DEV, PD, PM, QC, UI, OPS or TS.'),
    member_type: z.enum(['OWNER', 'PARTICIPANT', 'WATCHER']).optional().describe(
        'Applied only when this change introduces a role group that does not exist yet, or backfills one whose '
            + 'type is missing; it then defaults to PARTICIPANT. Ignored when the role group already has a type.',
    ),
    user_ids: z.array(stableId).optional()
        .describe('Resolved user IDs to add or remove. This field is named user_ids here, not users.'),
    use_current_user: z.boolean().optional()
        .describe('Use the authenticated current user without asking the model for a user ID.'),
}).strict();

const requirementFormFields = {
    collaboration_business_ids: z.array(stableId).optional().describe('协作业务线。新建或更新，填写协作业务线 ID，排除主导业务线。与旧参数 business_ids 二选一。'),
    info_review_sites: z.array(stableId).optional().describe('所属站点。适用于分站需求，沿用详情字段权限。可多选 MAIN、AU、TR、UK、BS、BR、AE、JP、EU、MG、VN、REGIONAL_GLOBAL。'),
    regional_collaboration_team: z.enum(['分站团队', '主站（外部团队）']).optional().describe('协作团队。适用于分站需求，沿用详情字段权限。'),
    regional_operations: z.enum(['是', '否']).optional().describe('运营需求。适用于分站需求，沿用详情字段权限。'),
    regional_source: z.enum(['高层', '运营', '商务', '合规', '其他']).optional().describe('需求来源。适用于分站需求，沿用详情字段权限。'),
    regional_publicity: z.enum(['是', '否', '暂定']).optional().describe('是否宣发。适用于分站需求，沿用详情字段权限。'),
    related_requirement_ids: z.array(stableId).optional().describe('关联需求。可新建或更新，填写当前用户可读的需求 UUID 或 REQ 编号。'),
};

/** 建/改共用字段——只写一遍，这正是合并要省下的重复。 */
const sharedShape = {
    title: trimmedText(true).optional()
        .describe('Requirement title. Required when creating; omit when updating to leave unchanged.'),
    // 2026-09-07 改名：模型可见字段叫 requirement_info，wire 层仍是 description（映射与理由见
    // input-schema.ts 的 mapInfoFieldToDescription）。
    requirement_info: trimmedText(true).optional()
        .describe(
            'Requirement description body. Optional on create: the backend uses the title when omitted or blank. Omit on update to leave unchanged; blank updates are rejected. '
                + INFO_FIELD_BODY_HINT,
        ),
    priority: z.string().optional().describe(PRIORITY_HINT + ' Omit when creating if unclear; defaults to P2 (same as the manual creation form).'),
    owner_user_id: optionalStableId.optional()
        .describe('Requirement owner. When updating, an empty string clears the current owner.'),
    expected_go_live: isoDateOrEmpty.optional()
        .describe('Expected go-live date. When updating, an empty string clears the current value.'),
};

/** 模型看到的合并入参：全部可选，靠 describe 说明各字段适用于哪一侧。 */
const saveRequirementInput = {
    ...requirementOperationShape,
    id: stableId.optional().describe(
        'Existing requirement ID. Omit to create a new requirement; provide it to update that requirement.',
    ),
    expected_version: z.string().optional()
        .describe('Update only. Requirement updated_at captured when the confirmation was created.'),
    project_id: stableId.optional()
        .describe('Create only. Project ID from codrive.entity.resolve — never a display name. '
            + '**Omit it unless the user actually named a project** — the server then files the requirement '
            + 'under the space\'s "no owner" placeholder project, which shows up blank in the UI. '
            + 'When no project was specified, do not ask for one. When the user named a project but resolution is absent or ambiguous, ask the user to correct or select it before creating; never silently replace an explicit project with the placeholder. Do not infer a project from unrelated page or conversation history.'),
    template_id: stableId.optional()
        .describe('Create only. **Omit it by default** — the server then applies the platform default '
            + 'requirement template, which is exactly what the manual "new requirement" form does when the '
            + 'user does not pick another type or supply regional-only fields. Do not ask which template to use '
            + 'for a title-only request.\n'
            + 'Note this field IS what the product calls 「需求类型」: the type shown on a requirement is its '
            + 'template name. This tool only sets it at creation; afterwards only the requirement PM/PD can '
            + 'switch between 常规需求 and 快速优化 from the detail page. So when the user explicitly asks for a '
            + 'different type (e.g.「快速优化」) or supplies info_review_sites or regional_* fields (分站需求), select the template: '
            + 'call codrive.template.list with the verified target space_id, then '
            + '**list what comes back and let the user pick using the client’s available user interaction**.\n'
            + 'Do NOT match by name and do NOT take the first hit. Template names are neither unique nor '
            + 'stable: one environment currently has four published templates whose names all begin with '
            + '「快速」, and template keys differ from environment to environment. Guessing silently files the '
            + 'requirement under the wrong workflow, and fixing it later needs a manual type switch by the PM/PD. '
            + 'Ask once and wait for the answer — do not call template.list again for the same gap. '
            + 'Never invent a template ID.'),
    space_id: stableId.optional().describe(
        "Create only. Space (工作空间) ID: use authenticated request space context when injected. Without context (including Lark private/group chats), resolve accessible spaces with codrive.space.list as the current user; use an explicit selection or sole candidate, and ask if ambiguous. Pass the verified space_id when no space is injected. A chat ID is not a space ID. Omitted project_id uses that space’s placeholder project.",
    ),
    business_id: stableId.optional().describe(
        "Primary business line ID. **Optional — leave it out rather than asking.** Resolve it in this order and stop at the first hit: (1) the user named one → resolve it; (2) the requirement or bug in the current page context already has one → inherit it; (3) call codrive.business.list **with the verified target `space_id` (from optional authenticated context or codrive.space.list)** — without that filter you get hundreds of lines platform-wide and cannot choose; (4) if that space has exactly one line, use it without asking; (5) if a business line was already used earlier in this conversation, use it as the default. **If all five fail, omit this field and create the requirement anyway** — it shows as 「无」 and the user can fill it in later from the requirement detail page. Do NOT ask the user which business line to use. Never guess or fabricate an ID.",
    ),
    business_ids: z.array(stableId).nonempty().optional().describe(
        'Create only. Ordered business line IDs including the primary one; first entry must match business_id. '
            + 'For new calls use collaboration_business_ids for collaborators. Omit business_ids when there is only the primary business line.',
    ),
    actual_proposer: trimmedText(true).optional().describe('Create only.'),
    watcher_user_ids: z.array(stableId).optional().describe('Create only.'),
    members: z.array(requirementMember).optional().describe(
        'Create only. **Omit it by default** — the server fills the same participant role groups the manual '
            + 'create form uses (PMO, PD, DEV, QC, OPS, TS; PD defaults to the authenticated creator, other groups start empty), which is what keeps the '
            + 'requirement workflow complete. Do NOT invent a role group just to satisfy this field, and do NOT '
            + 'ask the user which roles to include. Pass it only when the user explicitly named who fills a role: '
            + 'then send the full set of role groups you want enabled, each with resolved user IDs '
            + '(role_key/member_type/users are all required inside a group). Note the role_key list also controls '
            + 'which workflow nodes stay active — sending only one role group skips every node belonging to the '
            + 'other roles. To change members of an existing requirement use member_changes instead.',
    ),
    ...requirementFormFields,
    ...sharedShape,
    summary: z.string().optional().describe('Update only. 需求管理页的「摘要」字段，用于日报进展；与 requirement_info 正文独立。省略保留原值，空字符串清空。'),
    member_changes: z.array(requirementMemberChange).optional()
        .describe('Update only. Incrementally add or remove requirement participants; 1 to 50 changes per call.'),
    tag_changes: z.array(tagChange).optional()
        .describe(tagChangesDescription('requirement', 'codrive.requirement.context — its tags field')),
    status: z.enum(['terminated', 'in_progress']).optional().describe(
        'Update only. Use terminated to terminate the requirement or in_progress to restart it. '
            + 'Lifecycle status transitions are exclusive — do not combine with any other field. '
            + 'terminated is NOT a substitute for rejecting/sending-back a gate or node review — those have no '
            + 'reject capability in this tool set (codrive.gate.pass only accepts "pass", codrive.node.transition/'
            + 'stage.advance only accept "complete"). When the user is asking to reject, send back, or fail a '
            + 'specific node or gate, do not call this field at all — say the capability does not exist instead.',
    ),
};

/** 创建分支：与合并前 codrive.requirement.create 一致的必填与类型约束；
 * T44 起 template_id 放开为可选，T64 起留空直接透传给后端——和手动创建走同一条默认模板
 * 解析路径（is_default=true），不再有独立于手动创建的"AI 专属默认模板"。
 * T66 起 members 同样放开为可选：留空由后端补成与手动创建一致的默认角色组。此前这里的
 * .nonempty() 是真正的拦截点——请求根本到不了后端，模型只能反复猜结构，实测把整轮对话
 * 卡死（QC 2026-08-24）。
 * T123 曾把 project_id / business_id 放开；T131（2026-08-28）business_id 回归必填（占位业务线
 * 因跨空间泄漏退役），project_id 维持可选。历史口径：留空由后端
 * 落到该空间的"无归属"占位实体（resolvePlaceholderOwnership）。此前这两个必填是单条建
 * 需求"用户明说不填也反复追问项目/业务线"的真正拦截点——模型留空调用被 zod 拒掉后，
 * 只能转头再问用户（2026-08-27 实测确认卡都过了还再问一轮项目）。 */
/**
 * 2026-09-01 关于标题长度的取舍（**故意不在这里加校验**）：
 *
 * 真实库 `requirements.title` 是 varchar(256)、`bugs.title` 是 text 无上限
 * （test 库 information_schema 实查，没照 scripts/sql 抄——那份不是真相源）。
 * 一度想在这里加长度校验给模型一个可读错误，但那违反本仓既有架构约束
 * 「MCP 工具层不做业务校验，交给后端」（见 authorization-boundary.spec.ts）：
 * 长度是业务规则，写在这里就会和后端口径两处漂移。
 *
 * 超长标题真正的杀伤力不在写库，而在**打崩批量确认票**（2026-09-01 回归 C12：
 * 506 字标题让模型复述出错、指纹漂移、反复重申授权、9 条一条没建成）。
 * 那个问题已在 grant-bug-batch.tool.ts 用「确认卡标题截断」根治，与本文件无关。
 */
const legacyCreateSchema = z.object({
    ...requirementFormFields,
    project_id: stableId.optional(),
    template_id: stableId.optional(),
    title: trimmedText(true),
    description: trimmedText(true).optional(),
    priority: z.string().optional(),
    space_id: stableId.optional(),
    // F17：业务线选填（对齐 Bug 侧 F11）。沿革：T123 放开 → T131 因占位业务线跨空间泄漏收紧回必填
    //      → F17 随占位业务线永久废除重新放开，这次是留 NULL 而不是补占位。
    // 必须与 describe、系统提示词、批量工具四处口径一致——Bug 侧踩过"提示词说可选、schema 说必填"，
    // 模型在两者之间反复试探，最后仍去追问用户。
    business_id: stableId.optional(),
    business_ids: z.array(stableId).nonempty().optional(),
    owner_user_id: stableId.optional(),
    actual_proposer: trimmedText(true).optional(),
    expected_go_live: isoDate.optional(),
    members: z.array(requirementMember).optional(),
    watcher_user_ids: z.array(stableId).optional(),
}).strict();

/** 更新分支：与合并前 codrive.requirement.update 一致——状态变更与字段更新互斥。 */
const legacyStatusPatchSchema = z.object({
    status: z.enum(['terminated', 'in_progress']),
}).strict();

const legacyFieldPatchSchema = z.object({
    ...requirementFormFields,
    summary: z.string().optional(),
    title: trimmedText(true).optional(),
    description: trimmedText(true).optional(),
    priority: z.string().optional(),
    owner_user_id: optionalStableId.optional(),
    expected_go_live: isoDateOrEmpty.optional(),
    member_changes: z.array(requirementMemberChange).optional(),
    tag_changes: z.array(tagChange).optional(),
}).strict();

const legacyPatchSchema = z.union([legacyStatusPatchSchema, legacyFieldPatchSchema]);

const saveRequirementSchema = z.object(saveRequirementInput).strict();

function omitUndefined(value: Record<string, unknown>): Record<string, unknown> {
    return Object.fromEntries(Object.entries(value).filter(([, item]) => item !== undefined));
}

/**
 * 建需求分支进入写执行器时用的 **wire 名**。
 *
 * codrive.requirement.save 是 create/update 合并来的，wire 层仍发旧名——省略 id 时以
 * `codrive.requirement.create` 进执行器，写前确认门禁比对的正是这个名字，**不是 MCP 注册名**。
 *
 * 抽成常量是为了让批次票的铸票方直接引用，两边不可能对不上：F25 在 Bug 侧栽过一次
 * （票按注册名 codrive.bug.save 铸、核销时收到 codrive.bug.create，必然 tool_mismatch），
 * 而**门禁只会安静地拒绝**——subagent 一条也建不出来，从外面看像是"卡住了"，
 * 花了两轮完整端到端才定位。需求侧不重蹈。
 */
export const REQUIREMENT_CREATE_WIRE_TOOL = 'codrive.requirement.create';

@Injectable()
export class SaveRequirementTool implements McpTool {
    readonly name = 'codrive.requirement.save';
    readonly description = '创建或更新需求：省略 id 表示新建（支持有序多业务线、实际提出人、参与人员和关注人，'
        + '创建人取当前登录用户）；给定 id 表示更新该需求，只传用户明确要求改的字段，不要把未提及字段、历史值或猜测值一起传；用户只说\"改一下\"却没给出具体字段和新值时先追问，不要生成空更新，成员用 member_changes 增量调整，'
        + '终止/重启用 status（与其他字段互斥）。'
        // 2026-09-22：建单口径写在这里，不再只依赖 Abee 的系统提示词——
        // 通用 MCP 客户端（Claude Code / Codex / Cursor）没有系统提示词，只看 describe 与 schema。
        + '【新建时 title 必填；requirement_info 可省略，由后端用标题兜底】'
        + '未指定的可选字段直接省略。'
        + '业务线 business_id 按其 describe 的五步解析，解析不出就留空（界面显示「无」，用户事后可补）；'
        + 'project_id 留空由后端归到该空间的占位项目；owner_user_id 与成员留空即可；'
        // 2026-09-24（REQ-5209 / 2.3）：原文是「template_id 留空由后端套平台默认模板，不要自己挑」，
        // 这句连同字段级 describe 一起，把模型**挑模板这件事本身**禁掉了。但产品里的「需求类型」
        // 正是 template_id（新建表单上那个必填下拉，详情页显示模板名且只读），于是用户说
        // 「建个快速优化需求」时 Abee 只能回「缺少类型参数」——不是缺参数，是 describe 不让它挑。
        + '未指定需求类型或分站专属字段时，template_id 留空，使用人工新建表单的默认模板。'
        + '指定了类型（如「快速优化」）或提供了分站专属字段时，按 template_id 的说明选择对应模板，'
        + '「查 codrive.template.list → 列候选 → 请用户指认」，不要按名字猜。'
        + '新建前先定对象类型：用户只说"开/建/提一条 {标题}"，既没点明是需求还是 Bug、标题里也没有缺陷信号词'
        + '（报错/崩溃/异常/失败/无法复现等）、当前又没有绑定具体对象的上下文时，视为对象类型不明确，'
        + '先向用户问清楚建需求还是建 Bug 再动手，不要默认走本工具；'
        + '用户已明说要建需求、或标题本身就是功能诉求、或正在需求详情页上下文里操作的，不要多此一问。'
        + '已有需求切换常规或快速流程用 operation=switch_type 指定 target_type，删除用 operation=delete，独立操作均需确认。'
        + 'backend 在最终事务中校验权限与业务规则并防并发覆盖，返回可查询 action_id。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(saveRequirementInput);

    constructor(private readonly executor: AgentWriteExecutor, @Optional() private readonly agentApi?: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        if (args.operation !== undefined) return runRequirementOperation(args, this.agentApi, this.executor);
        let activeSchema: z.ZodTypeAny = saveRequirementSchema;
        try {
            const { id, expected_version: expectedVersion, ...rest } = saveRequirementSchema.parse(args);
            // 模型侧 requirement_info → wire 层 description；后端、审计、确认票指纹全部照旧。
            const fields = mapInfoFieldToDescription(omitUndefined(rest), 'requirement_info');

            if (id === undefined) {
                // expected_version 是更新专用；放回待校验字段里，由 .strict() 当未知键拒掉。
                activeSchema = legacyCreateSchema;
                const created = legacyCreateSchema.parse(
                    expectedVersion === undefined ? fields : { ...fields, expected_version: expectedVersion },
                );
                const summaryFields = await confirmationDisplayFields(created, this.agentApi);
                return this.executor.execute({
                    tool: REQUIREMENT_CREATE_WIRE_TOOL,
                    // project_id 可省略（后端落该空间的占位项目，每空间独立无泄漏）。target 只用于本地
                    // 结果校验与审计展示，空串与批量创建的处理一致。
                    target: { type: 'project', id: created.project_id ?? '' },
                    arguments: created,
                    method: 'POST',
                    path: '/api/agent/requirements',
                    confirmSummary: buildConfirmSummary('新建需求', summaryFields, SUMMARY_LABELS, { longTextKeys: SUMMARY_LONG_TEXT }),
                });
            }

            activeSchema = legacyPatchSchema;
            const patch = legacyPatchSchema.parse(fields);
            const summaryPatch = await confirmationDisplayFields(patch, this.agentApi);
            const requirementDisplay = await confirmationDisplayFields({ requirement_id: id }, this.agentApi);
            return this.executor.execute({
                tool: 'codrive.requirement.update',
                target: { type: 'requirement', id },
                arguments: {
                    requirement_id: id,
                    ...(expectedVersion !== undefined ? { expected_version: expectedVersion } : {}),
                    patch,
                },
                method: 'PATCH',
                path: `/api/agent/requirements/${encodeURIComponent(id)}`,
                confirmSummary: buildConfirmSummary('更新需求', summaryPatch, SUMMARY_LABELS, {
                    longTextKeys: SUMMARY_LONG_TEXT,
                    extra: [['需求', String(requirementDisplay.requirement_id)]],
                }),
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, activeSchema, undefined, { infoKey: 'requirement_info' }));
            throw error;
        }
    }
}
