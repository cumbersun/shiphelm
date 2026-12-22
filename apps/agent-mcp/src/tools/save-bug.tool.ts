import { deleteOperation, deletePageObject } from './object-delete';
import { Injectable, Logger, Optional } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, internalFailure, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { INFO_FIELD_BODY_HINT, mapInfoFieldToDescription, stableId, trimmedText, withConfirmToken , tagChange, tagChangesDescription } from './input-schema';
import { sanitizeDescriptionImages } from './sanitize-description-html';
import { AppConfigService } from '../config/config.service';
import { buildConfirmSummary, type SummaryLabels } from './confirmation/confirm-summary';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { entityResolveResult } from './read-result';
import { confirmationDisplayFields } from './confirmation/display-names';

/**
 * 确认卡字段标签（按展示顺序）；未配标签的字段会以原键名兜底列出，见 confirm-summary.ts。
 * 2026-09-04 work_item 事故的同款防线：模型往 description 写操作说明时，卡片上直接暴露。
 */
const SUMMARY_LABELS: SummaryLabels = [
    ['title', '标题'],
    ['description', '描述'],
    ['severity', '严重程度'],
    ['bug_type', '类型'],
    ['status', '状态'],
    ['resolution', '解决信息'],
    ['client_types', '客户端'],
    ['discovery_method', '发现方式'],
    ['discovery_phase', '发现阶段'],
    ['reproducible', '是否必现'],
    ['auto_source', '来源'],
    ['expected_result', '预期结果'],
    ['actual_result', '实际结果'],
    ['requirement_id', '关联需求'],
    ['space_id', '所属空间'],
    ['primary_business_id', '主业务线'],
    ['collaboration_business_ids', '协作业务线'],
    ['assignee_user_ids', '经办人'],
    ['assignee_change', '经办人变更'],
    ['watcher_change', '关注人变更'],
    ['tag_changes', '标签变更'],
    ['attachment_upload_ids', '新增截图附件'],
];
const SUMMARY_LONG_TEXT = new Set(['description', 'expected_result', 'actual_result']);

/**
 * 建/改合一（2026-08-14 工具合并第一波，对标 Linear save_issue）：
 * 此前 codrive.bug.create / .update 两个工具里，11 个分类字段的说明文字原样抄了两遍。
 * 合并后模型只看一个扁平 schema，`id` 缺省即创建、给定即更新。
 *
 * **wire 层仍发旧工具名与旧参数形状**（create 扁平 + POST，update 包 patch + PATCH）：
 * 后端 validateAgentWrite 钉死了期望的 mcp_tool 字符串，write-result-contract.ts
 * 也按旧参数键名（bug_id）比对结果，保持旧契约让本次合并对后端零改动。
 */

const userIdChange = z.discriminatedUnion('operation', [
    z.object({ operation: z.literal('add'), user_ids: z.array(stableId) }).strict(),
    z.object({ operation: z.literal('remove'), user_ids: z.array(stableId) }).strict(),
    z.object({
        operation: z.literal('replace'),
        remove_user_ids: z.array(stableId),
        add_user_ids: z.array(stableId),
    }).strict(),
    z.object({ operation: z.literal('replace_all'), user_ids: z.array(stableId) }).strict(),
]);

/** 建/改共用的分类与关联字段——只写一遍，这正是合并要省下的重复。 */
const sharedShape = {
    title: z.string().optional().describe('Bug title. Required when creating; omit when updating to leave unchanged.'),
    // 2026-09-07 改名：模型可见字段叫 bug_info，wire 层仍是 description（映射与理由见
    // input-schema.ts 的 mapInfoFieldToDescription）。
    bug_info: z.string().optional()
        .describe(
            'Bug description body as platform rich-text HTML (not markdown). Required when creating; omit when '
                + 'updating to leave unchanged. To embed a screenshot the user attached as evidence, use the '
                + 'platform_url from the <attachments> block on the human message and write '
                + '<img src="{platform_url}">, placed near the text describing that screenshot\'s symptom rather '
                + 'than all at the end. Only use img and basic layout tags (p/br/ul/li/strong etc.) — do not '
                + 'write script/iframe or other non-content tags. '
                + INFO_FIELD_BODY_HINT,
        ),
    severity: z.string().optional().describe(
        'Use the active severity item_key returned by codrive.enum.list. A Bug has no separate priority field — '
            + 'when the user talks about a Bug\'s "priority" or says P0/P1/P2 they mean severity, ordered from most '
            + 'to least severe; map their wording onto the item_key list enum.list returns rather than assuming '
            + 'fixed values. Optional when creating — leave unset when you cannot tell from context; '
            + 'the backend defaults it to major (roughly P2) rather than the lowest severity, and rather than '
            + 'blocking creation.',
    ),
    bug_type: z.string().optional()
        .describe('Active bugType item_key from codrive.enum.list. Mapping: broken behaviour / '
            + 'error / wrong result → `functional`; layout, style, wording or display glitch → `ui`; '
            + 'a feature that is missing entirely → `feature_missing`; wrong config or environment → '
            + '`config`. Fallback item_key: `functional`.'),
    client_types: z.array(stableId).optional()
        .describe('Active clientType item_key values from codrive.enum.list. Web page / button / form / login page → `fe`; API, service, '
            + 'timeout, 5xx → `be`; iOS or Android app → `ios` / `android`; H5 page → `h5`. The current '
            + 'page context is also a strong hint. Fallback item_key: `fe`.'),
    discovery_method: z.string().optional()
        .describe('Active discoveryMethod item_key from codrive.enum.list. Most bugs are filed by QC while testing. Only pick '
            + 'another value when the description says so explicitly: end user complained → `user_report`; '
            + 'found on production monitoring → `prod_patrol`; found during code review → `code_review`. '
            + 'Fallback item_key: `qc_test`.'),
    discovery_phase: z.string().optional()
        .describe('Active discoveryPhase item_key from codrive.enum.list. Only deviate when the description names the environment: '
            + 'production / live / 线上 → `prod`; pre-release / 预发 → `staging`; regression run → `regress`; '
            + 'smoke run → `smoke`. Fallback item_key: `test`.'),
    primary_business_id: stableId.optional()
        .describe(
'Primary business line ID. **Optional — leave it out rather than asking.** Resolve it in this '
                + 'order and stop at the first hit: (1) the user named one → resolve it; (2) the requirement '
                + 'or bug in the current page context already has one → inherit it; (3) call '
                + 'codrive.business.list **with the verified target `space_id` (from optional authenticated context or codrive.space.list)** — '
                + 'without that filter you get hundreds of lines platform-wide and cannot choose; (4) if that '
                + 'space has exactly one line, use it without asking; (5) if a business line was already used '
                + 'earlier in this conversation, use it as the default. **If all five fail, omit this field '
                + 'and create the bug anyway** — it shows as 「无」 and the user can fill it in later from the '
                + 'bug detail page. **Whenever you omit it you MUST pass `space_id`** (from the context '
                + 'envelope): with no business line, the space is the only thing tying this bug to a list, '
                + 'so the server rejects the call rather than create something nobody can find. '
                + 'Do NOT ask the user which business line to pick: the whole point is that '
                + 'a title and a description are enough to file a bug. Mention in your confirmation card that '
                + 'the business line is empty and must be filled in before the bug can move through its '
                + 'workflow. Never guess or fabricate an ID hoping it validates.',
        ),
    collaboration_business_ids: z.array(stableId).optional(),
    reproducible: z.enum(['consistent', 'occasional']).optional()
        .describe('是否必现：consistent=必现，occasional=偶现。Optional — leave unset when unsure rather than guessing.'),
    auto_source: z.string().optional()
        .describe('Use the active autoSource item_key returned by codrive.enum.list.'),
    requirement_id: z.string().optional().describe(
        'Related requirement ID; optional when creating. When updating, use an empty string to remove the current link.',
    ),
    attachment_upload_ids: z.array(stableId).optional().describe(
        'Only for inline base64 JPEG or PNG uploaded with codrive.image.upload. Use its returned upload_id values '
        + 'on create or update. For local screenshots, attach the original file with codrive.artifact.upload.prepare '
        + 'and codrive.artifact.upload.complete. Existing attachments are kept.',
    ),
};

/** 模型看到的合并入参：全部可选，靠 describe 说明各字段适用于哪一侧。 */
const saveBugInput = {
    operation: deleteOperation,
    id: stableId.optional().describe(
        '要更新的 Bug：稳定 ID 或 BUG-XXXX 编号（如 BUG-101，也接受只给数字）——两者都可，'
        + '不必先调 codrive.entity.resolve 换 ID，与 codrive.bug.get 同一口径。'
        + '留空表示新建。不要传 REQ-/WI-/ART- 编号，种类不符会被直接拒绝。',
    ),
    ...sharedShape,
    // ⚠️ 这里才是暴露给模型的 schema（见下方 z.object(saveBugInput).strict()）。
    // space_id 一度只加在 legacyCreateSchema 里——那是内部校验用的，模型看不到，
    // 结果 describe 写着"必须传 space_id"、schema 却没这个参数，模型照做也会被 .strict() 丢掉，
    // 后端永远收不到，表现为"业务线留空建单总被拒"（2026-08-30 真机实测坐实）。
    // 新增对外参数一律加在本对象，legacyCreateSchema 只做内部二次校验。
    space_id: stableId.optional().describe(
        'Space this bug belongs to. Use the authenticated request space context when injected. '
        + 'Web and Lark private/group chats may have different context; never assume a UI supplied a space. '
        + 'Without injected context, resolve an accessible space with codrive.space.list as the current user; '
        + 'use an explicit selection or sole candidate, and ask if ambiguous. '
        + 'Pass the verified space_id without injected context, especially if primary_business_id is omitted. '
        + 'A chat ID or group name is not a space ID.'
    ),
    assignee_user_ids: z.array(stableId).optional().describe(
        'Create only. 经办人；从 codrive.user.search 返回的现有有效用户 ID 中选择。'
            + '未指定时不必调用 codrive.user.me 去猜——留空即可，后端会默认挂创建人本人（与手工建单表单'
            + '同一口径）。只有用户明确要求指定给其他人时才传具体 user_id，不要为了填这个字段去猜或编造。'
            + '更新已有 Bug 的经办人请用 assignee_change。',
    ),
    expected_result: z.string().optional().describe('Update only.'),
    actual_result: z.string().optional().describe('Update only.'),
    status: z.string().optional().describe(
        'Update only. Bug target status. Use only handling, resolved, closed, reopened or suspended; '
            + 'new is creation-only. in_progress is a work-item status, not a Bug status. '
            + 'The backend enforces this transition map, so pick a target reachable from the current status: '
            + 'new → handling/resolved/suspended; handling → resolved/suspended; '
            + 'resolved → closed/reopened/suspended; closed → reopened; reopened → resolved/suspended; '
            + 'suspended → handling/resolved. '
            + '改为 resolved 时必须同时传 resolution（否则后端报错）；closed 可选传；其余目标状态禁止传 resolution。',
    ),
    resolution: z.object({
        reason: trimmedText().optional().describe(
            '解决结果类型。枚举 codrive.enum.list(entity_type=bug) 里这个字段叫 resolveResult，'
                + '但在本工具里它的参数路径就是 resolution.reason —— 不存在 resolveResult / resolve_result 这样的参数名，'
                + '传枚举字段名当参数名会被拒绝。'
                + '**本字段只接受下列英文 item_key 之一，中文一律不要传**（中文只是释义，用来对上用户的说法）：'
                + 'fixed（已修复）、delayed（延迟修复）、unreproduce（无法复现）、no_fix（无需修复）、'
                + 'duplicate（重复 Bug）、by_design（设计如此）、invalid（无效 Bug）；以 enum.list 返回的为准。'
                + '用户话里出现上述任一说法（例如"设计如此""无法复现""重复了""不用改"）时，'
                + '要把它映射成对应的英文 item_key 填进本字段，不要改填 note 绕过去。'
                + 'Do not use cannot reproduce, wontfix or works as designed.',
        ),
        version: trimmedText().optional().describe('修复版本号，自由文本，可选。'),
        note: trimmedText().optional().describe(
            '解决说明/备注，自由文本，可选。状态流转时同时保存为缺陷根因，可从 codrive.bug.get 的 note 读取。它是对 reason 的补充说明，**不能替代 reason**：'
                + '用户给的是解决结果类型就填 reason，只有确实是一段自由描述（原因分析、排查结论等）才填这里。',
        ),
    }).strict().optional().describe(
        'Update only. 解决信息，只接受 reason / version / note 三个键，其余键一律拒绝。'
            + 'status=resolved 时必填（三键至少给一个）；status=closed 时可选；'
            + '不传 status 或目标状态是其他值时禁止传本参数。',
    ),
    assignee_change: userIdChange.optional().describe(
        'Update only. 增量调整经办人。四种 operation：add / remove 传 user_ids；replace 必须传 remove_user_ids '
            + '和 add_user_ids（不是 user_ids）；replace_all 传 user_ids 整组替换，且经办人不接受空数组。'
            + 'Bug 的经办人与关注人各自独立管理，没有 role_key、也没有 member_type——与需求/项目的成员结构不同。',
    ),
    watcher_change: userIdChange.optional().describe(
        'Update only. 增量调整关注人。operation 取值与 assignee_change 一致；差别是 replace_all 允许传空 user_ids '
            + '来清空全部关注人，经办人不允许这么做。',
    ),
    tag_changes: z.array(tagChange).optional()
        .describe(tagChangesDescription('bug', 'codrive.bug.get — its tags field')),
};

/** 创建分支：与合并前 codrive.bug.create 完全一致的必填与类型约束。 */
const legacyCreateSchema = z.object({
    requirement_id: stableId.optional(),
    title: z.string(),
    description: z.string(),
    // T113（PD 拍板 2026-08-26，推翻 T71.1 的 minor 拍板）：severity 是唯一取值固定（5 档）、
    // 可安全硬编码默认值的分类字段，留空时后端按 major（对应 P2 语义）处理，不必为它单独
    // 打断用户问 ask_user_input。
    severity: z.string().optional(),
    // 2026-09-22：四个分类字段由必填改为选填。
    //
    // 原设计把"推不出就取 is_default"这条规则只写在 Abee 的系统提示词里，schema 仍标必填。
    // 对 Abee 成立，对**没有系统提示词的通用 MCP 客户端**（Claude Code / Codex / Cursor）
    // 不成立——它们只看得到 schema 与 describe，于是"只给标题和描述建一条 Bug"
    // 这条最基本的路径 100% 被工具层挡死（2026-09-22 test 实测：四个字段全报 Required）。
    //
    // 放开的前提逐条核过：后端 validateAgentBugCreate 只要求 title + description；
    // applyAgentBugEnumDefaults 按 enum_configs.is_default 补值；test 与 prod 实测默认项
    // 一致且均为启用态。所以留空不会写出空值，也不会把卡点从工具层挪到后端。
    //
    // 枚举值与默认值**不写进 schema**：item 的启用/停用由运营在 enum_configs 里调
    // （bugType 现有 19 项、其中 2 项已停用），写死一份快照迟早与库里不一致——
    // 要么放行一个已停用的值，要么挡住一个新加的值，又变回现在这堵墙。
    // 值域与兜底项写在各字段 describe 里（建议性，后端校验为准），policy 只在工具
    // description 里说一次。
    bug_type: stableId.optional(),
    client_types: z.array(stableId).optional(),
    discovery_method: stableId.optional(),
    discovery_phase: stableId.optional(),
    // F11 起改为选填（推翻 T131 的回归必填）。T131 当初收紧，是因为留空只能落到全局共用的
    // "无归属"占位业务线，而那条业务线挂在多个空间上，导致 Bug 跨空间可见（P0）。
    // 现在 Bug 有了自己的 space_id 字段，空间归属不再依赖业务线反推，留空不再泄漏，
    // 占位业务线也已退役，收紧的前提消失了。
    // 注意：这里必须与 describe、系统提示词、技能卡口径一致——T131 只改了校验层没改 describe，
    // 模型在"提示词说可选、schema 说必填"之间反复试探，卡死过一次。
    primary_business_id: stableId.optional(),
    // F11 配套：Bug 的空间归属。业务线留空时，这条 Bug 只能靠 space_id 被列表查到，
    // 后端在业务线为空且推不出空间时会直接拒绝创建——所以这里必须能传。
    // 后端 AgentBugCreateArguments 早有 SpaceID 字段（T129），此前工具 schema 漏了没暴露，
    // 且 schema 是 .strict()，模型就算想传也会被拒。
    space_id: stableId.optional().describe(
        'Space this bug belongs to. Take it from authenticated request context when available — '
        + 'if no space is injected, resolve accessible spaces as the current user with codrive.space.list and ask if ambiguous. '
        + '**Pass it on every create.** It is what makes the bug show up in the right space, and it is '
        + '**mandatory whenever you leave primary_business_id empty**: with neither one, the bug cannot be '
        + 'found in any list and the server will reject the call rather than create something invisible.',
    ),
    collaboration_business_ids: z.array(stableId).optional(),
    assignee_user_ids: z.array(stableId).optional(),
    reproducible: z.enum(['consistent', 'occasional']).optional(),
    auto_source: z.string().optional(),
    attachment_upload_ids: sharedShape.attachment_upload_ids,
}).strict();

/** 更新分支：与合并前 codrive.bug.update 的 patch 完全一致。 */
const legacyPatchSchema = z.object({
    title: z.string().optional(),
    description: z.string().optional(),
    severity: z.string().optional(),
    bug_type: z.string().optional(),
    client_types: z.array(stableId).optional(),
    discovery_method: z.string().optional(),
    discovery_phase: z.string().optional(),
    reproducible: z.enum(['consistent', 'occasional']).optional(),
    auto_source: z.string().optional(),
    expected_result: z.string().optional(),
    actual_result: z.string().optional(),
    requirement_id: z.string().optional(),
    primary_business_id: stableId.optional(),
    collaboration_business_ids: z.array(stableId).optional(),
    status: z.string().optional(),
    resolution: z.object({
        reason: trimmedText().optional(),
        version: trimmedText().optional(),
        note: trimmedText().optional(),
    }).strict().optional(),
    assignee_change: userIdChange.optional(),
    watcher_change: userIdChange.optional(),
    tag_changes: z.array(tagChange).optional(),
    attachment_upload_ids: sharedShape.attachment_upload_ids,
}).strict();

function omitUndefined(value: Record<string, unknown>): Record<string, unknown> {
    return Object.fromEntries(Object.entries(value).filter(([, item]) => item !== undefined));
}

/**
 * 建 Bug 分支进入写执行器时用的**线上工具名**。
 *
 * `codrive.bug.save` 是 create/update 合并来的，wire 层仍发旧名（见下面 handle 的分支）：
 * 省略 id 走 `codrive.bug.create`。写前确认门禁比对的就是这个名字，
 * **不是** MCP 注册名 `codrive.bug.save`。
 *
 * 抽成常量并被 `grant-bug-batch.tool.ts` 直接引用，是因为 F25 在这里栽过：
 * 批次票当时按注册名 `codrive.bug.save` 铸，核销时收到的却是 `codrive.bug.create`，
 * 必然 tool_mismatch —— 而且**门禁只会安静地拒绝**，表现为 subagent 一条也建不出来，
 * 从外面看像是"卡住了"。两边共用同一个常量，这种错就不可能再发生。
 */
export const BUG_CREATE_WIRE_TOOL = 'codrive.bug.create';

@Injectable()
export class SaveBugTool implements McpTool {
    readonly name = 'codrive.bug.save';
    readonly description = '已有 Bug 的删除用 operation=delete，将预览连带影响。创建或更新 Bug：省略 id 表示新建（分类字段规则与前端创建表单一致，关联需求可选）。'
        // F3：把新建必填清单前置到工具描述开头。此前模型不知道要哪些字段，先发一次不完整的调用、
        // 被服务端校验拒绝后才发起第二轮追问（实测会话原文："服务端校验拦截：还缺 4 个必填字段"）。
        + '【新建时只有 title 和 bug_info（Bug 描述正文）是必须的】本工具没有 description 参数。'
        + '【本地 JPG/JPEG/PNG 截图】新 Bug 先创建并取得 result.id，已有 Bug 使用其稳定 ID。'
        + '用 codrive.artifact.upload.prepare 准备 target.type=bug 的上传，按 upload_request 用终端 PUT 原文件，'
        + '再用返回的 target 和 upload_id 调用 codrive.artifact.upload.complete 并按提示确认。'
        + '收到 attachment_id 后，截图才出现在 Bug 描述下方的「上传附件」区。'
        + '业务可选字段不要追问用户以求填满；身份、目标空间和对象类型必须明确，缺失或歧义时先澄清，不承诺仅凭标题和描述在所有入口均可创建。'
        + '分类字段（bug_type / client_types / discovery_method / discovery_phase）：'
        + '**你应当按各字段 describe 里的映射从描述推断并带上值**，推断不出就留空，'
        + '服务端会补平台默认项（functional / fe / qc_test / test）；'
        + 'severity 留空即可（后端默认 major/P2）；'
        + 'assignee_user_ids 留空即可（后端默认挂创建人本人，与手工建单表单同一口径，'
        + '不用调 codrive.user.me 去猜），用户明确指定了其他人才传；'
        + '业务线按 primary_business_id 的说明解析，解析不出就留空并带上 space_id。'
        + '给定 id 表示更新该 Bug，只传用户明确要求改的字段，不要把未提及字段、历史值或猜测值一起传；'
        + '用户只说"改一下"却没给出具体字段和新值时先追问，不要生成空更新。'
        + '经办人/关注人用 assignee_change/watcher_change 增量调整。'
        + '新建前先定对象类型：用户只说"开/建/提一条 {标题}"，既没点明是需求还是 Bug、标题里也没有缺陷信号词'
        + '（报错/崩溃/异常/失败/无法复现等）、当前又没有绑定具体对象的上下文时，视为对象类型不明确，'
        + '先向用户问清楚建需求还是建 Bug 再动手，不要默认走本工具；'
        + '用户已明说要建 Bug、或标题自带缺陷信号词、或正在 Bug 详情页上下文里操作的，不要多此一问。'
        + '未显式预授权时，默认确认门禁启用则返回确认票，本次不写入；用户同意后带 confirm_token 原样重发；门禁关闭时可能直接执行，按返回结果处理，不重复执行；'
        + '返回可查询 action_id。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(saveBugInput);

    private readonly logger = new Logger(SaveBugTool.name);
    /** 只告警一次：这条是配置提醒，不该每建一个 Bug 刷一行。 */
    private warnedEmptyImageAllowlist = false;

    constructor(
        private readonly executor: AgentWriteExecutor,
        @Optional() private readonly config?: AppConfigService,
        @Optional() private readonly agentApi?: AgentApiClient,
    ) {}

    private async resolveDisplayName(entityType: 'space' | 'user', id: string): Promise<string> {
        if (!this.agentApi) throw new Error('确认卡名称解析服务不可用');
        const parsed = entityResolveResult.safeParse(await this.agentApi.request(
            'POST', '/api/agent/entities:resolve',
            { query: id, entity_types: [entityType], limit: 2 },
        ));
        if (!parsed.success) throw new Error(`${entityType === 'space' ? '所属空间' : '经办人'}名称无法确认，请稍后重试`);
        const response = parsed.data;
        const entity = response.entity;
        if (response.resolution !== 'resolved' || entity?.entity_type !== entityType
            || entity.id !== id || !entity.display_name.trim() || entity.display_name === id) {
            throw new Error(`${entityType === 'space' ? '所属空间' : '经办人'}名称无法确认，请稍后重试`);
        }
        return entity.display_name;
    }

    /**
     * 白名单为空 = 描述里的图片会被**全部**剥掉。
     *
     * 这种失效是静默的：上传照常成功、建单照常 200，只是图没了，排查时很容易怀疑到
     * 模型或 describe 头上（实测就误判过）。所以在真正剥图之前先把话说明白。
     * agent-mcp 只读 env 不读 Nacos——这一项要配在 Nimbus 的分组配置里。
     */
    private warnIfImageAllowlistEmpty(html: string): void {
        if (this.warnedEmptyImageAllowlist || !html.includes('<img')) return;
        if ((this.config?.trustedMaterialImageHosts ?? []).length > 0) return;
        this.warnedEmptyImageAllowlist = true;
        this.logger.warn(
            'TRUSTED_MATERIAL_IMAGE_HOSTS is empty; every <img> in bug descriptions will be stripped. '
                + 'Set it (in the Nimbus env config, not Nacos) to this environment\'s image-bed host.',
        );
    }

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        if (args.operation !== undefined) return deletePageObject('bug', args, this.agentApi, this.executor);
        // T26：错键报错要按"当前正在校验的那一层"给合法键，否则创建分支会列出 update-only 字段误导模型。
        const inputSchema = z.object(saveBugInput).strict();
        let activeSchema: unknown = inputSchema;
        try {
            const { id, ...rest } = inputSchema.parse(args);
            // 模型侧 bug_info → wire 层 description；图片清洗与后端契约都基于 wire 层，改名对其透明。
            const fields = mapInfoFieldToDescription(omitUndefined(rest), 'bug_info');
            if (typeof fields.description === 'string') {
                this.warnIfImageAllowlistEmpty(fields.description);
                fields.description = sanitizeDescriptionImages(
                    fields.description,
                    this.config?.trustedMaterialImageHosts,
                );
            }

            if (id === undefined) {
                activeSchema = legacyCreateSchema;
                const created = legacyCreateSchema.parse(fields);
                const summaryFields = await confirmationDisplayFields(created, this.agentApi);
                if (!created.assignee_user_ids?.length && this.agentApi) {
                    const { userId: creatorId } = await this.agentApi.validateCurrentSession();
                    summaryFields.assignee_user_ids = [await this.resolveDisplayName('user', creatorId)];
                }
                return this.executor.execute({
                    tool: BUG_CREATE_WIRE_TOOL,
                    // F11 起 primary_business_id 选填。target 只用于本地结果校验与审计展示，
                    // 留空时用空串，与建需求的处理一致。
                    target: created.requirement_id
                        ? { type: 'requirement', id: created.requirement_id }
                        : { type: 'business', id: created.primary_business_id ?? '' },
                    arguments: created,
                    method: 'POST',
                    path: '/api/agent/bugs',
                    confirmSummary: buildConfirmSummary('新建 Bug', summaryFields, SUMMARY_LABELS, { longTextKeys: SUMMARY_LONG_TEXT }),
                });
            }

            activeSchema = legacyPatchSchema;
            const patch = legacyPatchSchema.parse(fields);
            const summaryPatch = await confirmationDisplayFields(patch, this.agentApi);
            const bugDisplay = await confirmationDisplayFields({ bug_id: id }, this.agentApi);
            return this.executor.execute({
                tool: 'codrive.bug.update',
                target: { type: 'bug', id },
                arguments: { bug_id: id, patch },
                method: 'PATCH',
                path: `/api/agent/bugs/${encodeURIComponent(id)}`,
                confirmSummary: buildConfirmSummary('更新 Bug', summaryPatch, SUMMARY_LABELS, {
                    longTextKeys: SUMMARY_LONG_TEXT,
                    extra: [['Bug', String(bugDisplay.bug_id)]],
                }),
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, activeSchema, args, { infoKey: 'bug_info' }));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            if (error instanceof Error && error.message.includes('名称无法确认')) return toToolResult(internalFailure(error));
            throw error;
        }
    }
}
