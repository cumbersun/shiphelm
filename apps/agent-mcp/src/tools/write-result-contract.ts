import { boundArtifactTarget } from './artifact-target';
import { missionResult, missionDeleteResult } from './mission-schema';
import { topicMutationResult,materialSaveResult } from './collaboration-schema';
import { z, type ZodTypeAny } from 'zod';
import { entityRefMatches, looksLikeEntityNumber } from './entity-ref';
import type { McpEnvelope } from './result';
import { unicodeText } from './input-schema';
import { isoDate, utcDateTime } from './schema';

/** JSON-compatible value used where the public contract intentionally permits arbitrary details. */
export const publicJsonValue = z.union([
    z.string(),
    z.number().finite(),
    z.boolean(),
    z.null(),
    z.array(z.unknown()),
    z.record(z.unknown()),
]);

const id = z.string().trim().min(1).max(128);
const optionalOrEmptyId = z.union([id, z.literal('')]).optional();
// Backend write results are already bounded by the configured response byte
// limit. Do not reject a committed action because a backend-owned text field
// exceeds an MCP input/UI limit.
const text = z.string();
const shortText = z.string();
const timestamp = utcDateTime;
const nullableTimestamp = timestamp.nullable();
const priority = z.enum(['P0', 'P1', 'P2', 'P3']);
const objectRef = z.object({ id, name: shortText });

export const projectWriteResult = z.object({
    id,
    project_key: unicodeText(128),
    project_no: unicodeText(128),
    project_code: unicodeText(128),
    name: unicodeText(128),
    // The shared projects table stores description as TEXT. Legacy rows may
    // exceed today's write-time limit, so output validation must preserve the
    // committed backend value; the envelope response-size cap remains the
    // transport safety boundary.
    description: z.string(),
    status: z.enum(['planning', 'in_progress', 'completed']),
    // 旧 API 在滚动发布期间可能没有等级，不能将已写入动作误报失败。
    project_level: unicodeText(128).optional(),
    project_type: unicodeText(128),
    space_id: id,
    business_id: unicodeText(128),
    lead_business_id: unicodeText(128),
    business_ids: z.array(id),
    owner_user_ids: z.array(id),
    planned_delivery_date: isoDate.nullable(),
    planned_closed_date: isoDate.nullable(),
    approval_date: isoDate.nullable(),
    closed_date: isoDate.nullable(),
    project_closed: z.boolean(),
    created_at: timestamp,
    updated_at: timestamp,
    // tags 是**可选**：滚动发布期间旧版 api 还不返回它，设成必需会让整条写入被判不匹配。
    // 形状与 requirement.context / bug.get 的 tags 一致（name/code/kind）。
    tags: z.array(z.object({ name: unicodeText(128), code: unicodeText(128), kind: unicodeText(32) })).optional(),
});

const requirementCreateResult = z.object({
    id,
    requirement_no: unicodeText(128),
    title: shortText,
    status: unicodeText(128),
    project: objectRef,
    created_at: timestamp,
    url: unicodeText(2000),
});

const requirementUpdateResult = z.object({
    summary: z.string().optional(),
    id,
    requirement_no: unicodeText(128),
    title: shortText,
    description: text,
    priority,
    owner_user_id: unicodeText(128),
    status: z.enum(['in_progress', 'completed', 'terminated']).optional(),
    updated_at: timestamp,
    // tags 是**可选**：滚动发布期间旧版 api 还不返回它，设成必需会让整条写入被判不匹配。
    // 形状与 requirement.context / bug.get 的 tags 一致（name/code/kind）。
    tags: z.array(z.object({ name: unicodeText(128), code: unicodeText(128), kind: unicodeText(32) })).optional(),
});

const projectRequirementsLinkResult = z.object({
    project: z.object({
        id,
        project_no: unicodeText(128),
        project_key: unicodeText(128),
        name: shortText,
    }),
    linked_count: z.number().int().min(1).max(50),
    requirements: z.array(z.object({
        id,
        requirement_no: unicodeText(128),
        title: shortText,
    })).min(1).max(50),
}).refine((value) => value.linked_count === value.requirements.length, {
    message: 'linked_count must match requirements length',
});

const bugCreateResult = z.object({
    id,
    bug_no: unicodeText(128),
    title: shortText,
    status: unicodeText(128),
    severity: z.enum(['blocker', 'critical', 'major', 'minor', 'trivial']),
    requirement_id: optionalOrEmptyId,
    created_by_user_id: id,
    attachments: z.array(z.object({ id, file_name: z.string(), created_at: z.string() })).optional(),
});

const bugUpdateResult = bugCreateResult.omit({ created_by_user_id: true }).extend({
    updated_by_user_id: id,
    resolution: z.object({
        reason: text.optional(),
        version: text.optional(),
        note: text.optional(),
    }).nullable(),
    work_items: z.array(z.object({ id, status: z.enum(['pending', 'in_progress', 'completed', 'skipped']) })),
    // tags 是**可选**：滚动发布期间旧版 api 还不返回它，设成必需会让整条写入被判不匹配。
    // 形状与 requirement.context / bug.get 的 tags 一致（name/code/kind）。
    tags: z.array(z.object({ name: unicodeText(128), code: unicodeText(128), kind: unicodeText(32) })).optional(),
});

const larkChatSaveResult = z.object({
    object_type: z.enum(['requirement', 'project']),
    object_id: id,
    action: z.enum(['create', 'bind', 'rebind', 'unbind']),
    bound: z.boolean(),
    chat_id: unicodeText(128).optional(),
    name: unicodeText(256).optional(),
    chat_url: unicodeText(1024).optional(),
    member_count: z.number().int().optional(),
    bind_source: unicodeText(32).optional(),
    abee_joined: z.boolean().optional(),
    // skipped 是"这些人没拉进群、以及为什么"。丢掉它用户会以为全员都进群了。
    skipped: z.array(z.object({
        user_id: unicodeText(128),
        user_name: unicodeText(128).optional(),
        reason: unicodeText(256),
    })).optional(),
});

const nodeCompletionBase = z.object({
    requirement_id: id,
    node_id: id,
    status: unicodeText(128),
    completed_by_user_id: id,
    requirement_status: unicodeText(128),
    current_phase_code: unicodeText(128),
    completed_at: nullableTimestamp,
});

const nodeTransitionResult=z.union([nodeCompletionBase,z.object({requirement_id:id,node_id:id,status:z.enum(['active','own_part_completed']),transition:z.enum(['rollback','complete_own_part']),preview_token:z.string()}).passthrough()]);
// REQ-3774 D：改派返回每个被改的节点，且自带改派前的成员——
// "整体替换"这个语义靠 before/after 同时可见才对用户是安全的。
// REQ-3774 E：审查处理结果。confirm_all / retry 是异步的，status 会是 accepted——
// 契约里如实允许它，不要在这一层把 accepted 粉饰成 succeeded。
const reviewActResult = z.object({
    work_item_id: id,
    // REQ-3774 A：服务端一并回可读编号，下面的关联校验才能在"模型给的是 WI-123"时对上号。
    work_item_no: z.string().optional(),
    action: z.enum(['apply_finding', 'mark_not_applicable', 'confirm_all', 'retry', 'confirm']),
    finding_id: optionalOrEmptyId,
    // confirmed 是角色协同确认走完的同步结果；accepted 留给异步的 confirm_all / retry。
    // 用 accepted 冒充会让模型把"已排队"和"已落库"当成一回事。
    status: z.enum(['applied', 'marked_not_applicable', 'already_applied', 'accepted', 'confirmed']),
    resolved_as: z.string().optional(),
});
const nodeAssignResult = z.object({
    requirement_id: id,
    nodes: z.array(z.object({
        node_id: id,
        before_member_user_ids: z.array(id),
        member_user_ids: z.array(id),
        primary_assignee_user_id: z.union([id, z.literal('')]),
    })),
});
const stageAdvanceResult = nodeCompletionBase.extend({
    from_phase_code: unicodeText(128),
    to_phase_code: unicodeText(128),
    advanced: z.boolean(),
});
const gatePassResult = nodeCompletionBase.extend({
    decision: z.literal('pass'),
    blocking_bug_count: z.number().int().nonnegative(),
});

export const workItemWriteResult = z.object({
    id,
    work_item_id: id,
    // REQ-3774 A：可读编号。回填完成前可能为空，所以是 optional。
    no: z.string().optional(),
    work_item_no: z.string().optional(),
    requirement_id: id,
    node_id: id,
    title: shortText,
    description: text,
    priority,
    assignee_user_id: unicodeText(128),
    status: z.enum(['pending', 'in_progress', 'completed', 'skipped']),
    planned_start_at: nullableTimestamp,
    planned_end_at: nullableTimestamp,
    estimate_days: z.number().finite().nullable(),
    updated_at: timestamp,
});

const workItemDeleteResult = workItemWriteResult.extend({
    deleted: z.literal(true),
});

const bugRemindResult = z.object({
    bug_id: id,
    /**
     * 调用方给 uuid 时是空串——那种情况按 id 逐字比对本来就成立，不需要编号。
     *
     * **刻意不进必需字段**：进了就把 agent-mcp 与 api 的版本绑死——滚动发布时
     * 旧 api 不回这个字段，新 agent-mcp 会把每一次催办都判成响应不合契约。
     * 缺字段时 entityRefMatches 拿不到编号、退回按 id 比对，即今天的行为，不会更糟。
     */
    bug_no: unicodeText(128).optional(),
    sent: z.boolean(),
    target_user_id: id,
    target_user_name: z.string(),
});

// REQ-2847：动态区建/改返回的是一条 AgentActivityItem。建与改共用一个工具名，
// 结果形状也一致，因此不需要 .save 家族那种 create/update 双变体。
const activitySaveResult = z.object({
    id: z.string(),
    item_type: z.string(),
    object_type: z.string(),
    object_id: z.string(),
    content: z.string(),
    mentioned_user_ids: z.array(z.string()),
    attachments: z.array(publicJsonValue),
    occurred_at: z.string(),
}).passthrough();

// REQ-3560：直传登记完成后的回执。文件字节从不经过 MCP，这里只有元数据。
const artifactUploadArtifactResult = z.object({
    target: boundArtifactTarget.optional(),
    artifact_id: z.string(),
    storage_object_id: z.string(),
    work_item_id: z.string(),
    artifact_type: z.string(),
    file_name: z.string(),
    format: z.string(),
    content_type: z.string(),
    size_bytes: z.number(),
    checksum_sha256: z.string().optional(),
});

const artifactUploadCompleteResult = z.union([artifactUploadArtifactResult,
    z.object({ storage_object_id: z.string(), target: boundArtifactTarget,
        attachment_id: z.string(), destination: z.literal('bug_attachment'), file_name: z.string(),
        content_type: z.string(), size_bytes: z.number(),
    }),
    z.object({ storage_object_id: z.string(), target: boundArtifactTarget,
        document_id: z.string(), document_kind: z.literal('bug_document'), file_name: z.string(), content_type: z.string(), size_bytes: z.number(),
    }).passthrough(),
    z.object({ storage_object_id: z.string(), target: boundArtifactTarget,
        material_id: z.string(), document_kind: z.literal('project_material'), file_name: z.string(), content_type: z.string(), size_bytes: z.number(),
    }).passthrough(),
]);

const childRemovalResult = z.object({
    id: z.string().uuid(), child_kind: z.enum(['document','artifact','attachment']), deleted: z.literal(true), title: text,
    target: z.object({type: z.enum(['requirement','mission','bug','project']), id: z.string().uuid()}),
});
const artifactSaveResult = z.union([
    childRemovalResult,
    z.object({ artifact_id: id, artifact_kind: z.enum(['FILE', 'LINK']), artifact_type: z.string(), version: z.string(), target: boundArtifactTarget }).passthrough(),
    z.object({ document_id: id, document_kind: z.literal('bug_document'), source_url: z.string(), target: boundArtifactTarget }).passthrough(),
]);

const feedbackWriteResult=z.object({id:z.string(),feedback_id:z.string(),feedbackNo:z.string(),version:z.number().int(),operation_id:z.string()}).passthrough();
const iterationSaveResult=z.union([z.object({id:z.string(),version:z.string(),iteration:z.record(z.unknown())}).passthrough(),z.object({items:z.array(z.record(z.unknown())),created_count:z.number().int(),preview_token:z.string()}).passthrough()]);
const missionActResult = z.object({
    mission_id: id,
    action: z.enum(['save_result', 'start', 'complete', 'reopen', 'cancel', 'restore', 'assign_reviewer']),
    status: z.enum(['pending', 'in_progress', 'completed', 'canceled']),
    result: z.enum(['passed', 'conditional_passed', 'failed', 'not_required']).optional(),
    result_version: z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER),
    changed: z.boolean(),
});

export const WRITE_RESULT_SCHEMAS: Readonly<Record<string, ZodTypeAny>> = {
 'codrive.mission.create': missionResult, 'codrive.mission.update': missionResult, 'codrive.mission.delete': missionDeleteResult,
    'codrive.artifact.upload.complete': artifactUploadCompleteResult,
    'codrive.artifact.save': artifactSaveResult,
    'codrive.artifact.delete': childRemovalResult,
    'codrive.iteration.save':iterationSaveResult,
 'codrive.topic.save':topicMutationResult,'codrive.discussion.save':topicMutationResult,'codrive.knowledge.material.save':materialSaveResult,
    'codrive.feedback.save':feedbackWriteResult,'codrive.feedback.act':feedbackWriteResult,
    'codrive.activity.save': activitySaveResult,
    'codrive.project.create': projectWriteResult,
    'codrive.lark_chat.save': larkChatSaveResult,
    'codrive.project.delete': z.object({ id, number: shortText, title: text, deleted: z.literal(true), children: z.number().int() }),
    'codrive.project.update': projectWriteResult,
    'codrive.project.requirements.link': projectRequirementsLinkResult,
    'codrive.requirement.create': requirementCreateResult,
    'codrive.requirement.update': requirementUpdateResult,
    'codrive.requirement.delete': z.object({ id, requirement_no: shortText, title: text, deleted: z.literal(true) }),
    'codrive.requirement.switch_type': z.object({ id, requirement_no: shortText, title: text, target_type: z.enum(['PRODUCT', 'QUICK_OPT']), template_id: id }),
    'codrive.bug.create': bugCreateResult,
    'codrive.bug.delete': z.object({ id, number: shortText, title: text, deleted: z.literal(true), children: z.number().int() }),
    'codrive.bug.update': bugUpdateResult,
    'codrive.bug.remind': bugRemindResult,
    'codrive.node.assign': nodeAssignResult,
    'codrive.review.act': reviewActResult,
    'codrive.mission.act': missionActResult,
    'codrive.node.transition': nodeTransitionResult,
    'codrive.stage.advance': stageAdvanceResult,
    'codrive.gate.pass': gatePassResult,
    'codrive.work_item.create': workItemWriteResult,
    'codrive.work_item.delete': workItemDeleteResult,
    'codrive.work_item.update': workItemWriteResult,
};

const WRITE_RESULT_REQUIRED_FIELDS: Readonly<Record<string, readonly string[]>> = {
    'codrive.artifact.save': ['target'],
    'codrive.iteration.save':['operation'],
 'codrive.topic.save':['id','kind','version','operation_id'],'codrive.discussion.save':['id','kind','version','operation_id'],'codrive.knowledge.material.save':['wiki_id','items','total'],
    'codrive.feedback.save':['id','feedback_id','feedbackNo','version','operation_id'],'codrive.feedback.act':['id','feedback_id','feedbackNo','version','operation_id'],
 'codrive.mission.create': ['id','spaceId','missionNo','title','status','updatedAt'],
 'codrive.mission.update': ['id','spaceId','missionNo','title','status','updatedAt'],
 'codrive.mission.delete': ['id','missionNo','deleted'],
    'codrive.artifact.upload.complete': [
        'storage_object_id', 'file_name', 'content_type', 'size_bytes',
    ],
    'codrive.activity.save': ['id', 'item_type', 'object_type', 'object_id', 'content', 'occurred_at'],
    'codrive.project.create': [
        'id', 'project_key', 'project_no', 'project_code', 'name', 'description', 'status',
        'project_type', 'space_id', 'business_id', 'lead_business_id', 'business_ids', 'owner_user_ids',
        'planned_delivery_date', 'planned_closed_date', 'approval_date', 'closed_date', 'project_closed',
        'created_at', 'updated_at',
    ],
    // bound/action 之外一律可选：create 失败时后端只回对象与动作，
    // 把 chat_id 设成必需会让一次如实的失败被判成契约不符。
    'codrive.lark_chat.save': ['object_type', 'object_id', 'action', 'bound'],
    'codrive.project.delete': ['id','number','title','deleted','children'],
    'codrive.project.update': [
        'id', 'project_key', 'project_no', 'project_code', 'name', 'description', 'status',
        'project_type', 'space_id', 'business_id', 'lead_business_id', 'business_ids', 'owner_user_ids',
        'planned_delivery_date', 'planned_closed_date', 'approval_date', 'closed_date', 'project_closed',
        'created_at', 'updated_at',
    ],
    'codrive.project.requirements.link': ['project', 'linked_count', 'requirements'],
    'codrive.requirement.create': [
        'id', 'requirement_no', 'title', 'status', 'project', 'created_at', 'url',
    ],
    'codrive.requirement.delete': ['id', 'requirement_no', 'title', 'deleted'],
    'codrive.requirement.switch_type': ['id', 'requirement_no', 'title', 'target_type', 'template_id'],
    'codrive.requirement.update': [
        'id', 'requirement_no', 'title', 'description', 'priority', 'owner_user_id', 'updated_at',
    ],
    'codrive.bug.create': [
        'id', 'bug_no', 'title', 'status', 'severity', 'created_by_user_id',
    ],
    'codrive.bug.delete': ['id','number','title','deleted','children'],
    'codrive.bug.update': [
        'id', 'bug_no', 'title', 'status', 'severity', 'updated_by_user_id',
        'resolution', 'work_items',
    ],
    'codrive.bug.remind': [
        'bug_id', 'sent', 'target_user_id', 'target_user_name',
    ],
    'codrive.node.assign': ['requirement_id', 'nodes'],
    'codrive.review.act': ['work_item_id', 'action', 'status'],
    'codrive.mission.act': ['mission_id', 'action', 'status', 'result_version', 'changed'],
    'codrive.node.transition': [
        'requirement_id', 'node_id', 'status',
    ],
    'codrive.stage.advance': [
        'requirement_id', 'node_id', 'status', 'completed_by_user_id', 'requirement_status',
        'current_phase_code', 'completed_at', 'from_phase_code', 'to_phase_code', 'advanced',
    ],
    'codrive.gate.pass': [
        'requirement_id', 'node_id', 'status', 'completed_by_user_id', 'requirement_status',
        'current_phase_code', 'completed_at', 'decision', 'blocking_bug_count',
    ],
    'codrive.work_item.create': [
        'id', 'work_item_id', 'requirement_id', 'node_id', 'title', 'description', 'priority',
        'assignee_user_id', 'status', 'planned_start_at', 'planned_end_at', 'estimate_days', 'updated_at',
    ],
    'codrive.work_item.delete': [
        'id', 'work_item_id', 'requirement_id', 'node_id', 'title', 'description', 'priority',
        'assignee_user_id', 'status', 'planned_start_at', 'planned_end_at', 'estimate_days', 'updated_at',
        'deleted',
    ],
    'codrive.work_item.update': [
        'id', 'work_item_id', 'requirement_id', 'node_id', 'title', 'description', 'priority',
        'assignee_user_id', 'status', 'planned_start_at', 'planned_end_at', 'estimate_days', 'updated_at',
    ],
};

const WRITE_RESULT_STRUCTURAL_SCHEMAS: Readonly<Record<string, ZodTypeAny>> = Object.fromEntries(
    Object.entries(WRITE_RESULT_REQUIRED_FIELDS).map(([tool, fields]) => [
        tool,
        z.object(Object.fromEntries(fields.map((field) => [field, publicJsonValue]))).passthrough(),
    ]),
);

/**
 * 建/改合一的 .save 工具（2026-08-14 合并第一波）在 wire 层仍按分支发旧工具名，
 * 所以结果校验、审计留痕都沿用旧契约；但 MCP SDK 是按注册名（.save）校验 outputSchema 的，
 * 而一次 .save 调用可能返回 create 或 update 两种结果形状，故其输出契约取两者的并集。
 */
const SAVE_TOOL_LEGACY_VARIANTS: Readonly<Record<string, readonly [string, string, ...string[]]>> = {
 'codrive.mission.save': ['codrive.mission.create','codrive.mission.update'],
    'codrive.bug.save': ['codrive.bug.create', 'codrive.bug.update', 'codrive.bug.delete'],
    'codrive.project.save': ['codrive.project.create', 'codrive.project.update', 'codrive.project.delete'],
    'codrive.requirement.save': ['codrive.requirement.create', 'codrive.requirement.update', 'codrive.requirement.delete', 'codrive.requirement.switch_type'],
    'codrive.work_item.save': ['codrive.work_item.create', 'codrive.work_item.update'],
};

export function writeResultSchemaForTool(tool: string): ZodTypeAny | undefined {
    const saveVariants = SAVE_TOOL_LEGACY_VARIANTS[tool];
    if (saveVariants) {
        const variants = saveVariants
            .map((variant) => writeResultSchemaForTool(variant))
            .filter((schema): schema is ZodTypeAny => schema !== undefined);
        return variants.length === saveVariants.length ? z.union(variants as [ZodTypeAny, ZodTypeAny, ...ZodTypeAny[]]) : undefined;
    }
    const detailed = WRITE_RESULT_SCHEMAS[tool];
    if (['codrive.topic.save','codrive.discussion.save','codrive.knowledge.material.save','codrive.iteration.save','codrive.feedback.save','codrive.feedback.act','codrive.artifact.save','codrive.artifact.delete','codrive.artifact.upload.complete'].includes(tool)) return detailed;
    const structural = WRITE_RESULT_STRUCTURAL_SCHEMAS[tool];
    return detailed && structural ? z.union([detailed, structural]) : undefined;
}

const actionWriteResultVariants = Object.keys(WRITE_RESULT_SCHEMAS)
    .map((tool) => writeResultSchemaForTool(tool))
    .filter((schema): schema is ZodTypeAny => schema !== undefined);

export const actionWriteResult = z.union(actionWriteResultVariants as [ZodTypeAny, ZodTypeAny, ...ZodTypeAny[]]);

export function writeResultMatchesRequest(
    tool: string | undefined,
    result: unknown,
    request: { target: { type: string; id: string }; arguments: Record<string, unknown> },
): boolean {
    if (!tool || !result || typeof result !== 'object' || Array.isArray(result)) return false;
    const value = result as Record<string, unknown>;
    const args = request.arguments;
    const same = (resultKey: string, argumentKey: string) => identifiersEqual(value[resultKey], args[argumentKey]);
    switch (tool) {
 case 'codrive.mission.create':
 return (args.space_id === undefined || value.spaceId === args.space_id) && value.title === args.title;
 case 'codrive.mission.update':
 case 'codrive.mission.delete':
 return typeof args.mission_id === 'string' && entityRefMatches(args.mission_id,value.id,value.missionNo);

        case 'codrive.project.create': return same('space_id', 'space_id');
        case 'codrive.lark_chat.save': {
            if (typeof args.object_id !== 'string') return false;
            // 对象类型必须对上：需求的群不能当成项目的群回给用户。
            if (value.object_type !== args.object_type) return false;
            // 返回体只给**解析后的 uuid**，没有 *_no 可比。这种情况按既有口径
            // 跳过该项校验，而不是硬比——硬比必然不等，会把一次真的建好了群的写入
            // 判成 DELIVERY_STATUS_UNKNOWN。
            //
            // 2026-09-22 test e2e：这正是本工具第一版犯的错，也是这一族缺陷的**第 6 例**。
            // 前五例见 write-result-contract 顶部注释。第一版写成
            // entityRefMatches(ref, uuid, undefined)——那个函数第三参不是字符串时直接返回
            // false，等于永远不匹配；四个写动作全部真的生效了，却条条回报失败。
            if (looksLikeEntityNumber(args.object_id)) return true;
            return identifiersEqual(value.object_id, args.object_id);
        }
        // project 与 bug / requirement / work_item 同族，只是晚了一天才产生不对称：
        // 2026-09-22 的 codrive.project.get 给**读**侧加了 PRJ-XXXX 解析，写侧没跟；
        // 现在后端 UpdateProject 也解析了，返回的是 uuid，硬比 project_id 必然不等
        // → envelope 丢弃 → DELIVERY_STATUS_UNKNOWN。服务端一并回了 project_no
        // （PRJ-0853 形式），按「稳定 ID 或编号」任一命中判定，**不是放弃校验**。
        case 'codrive.project.update': {
            if (typeof args.project_id !== 'string') return false;
            return entityRefMatches(args.project_id, value.id, value.project_no);
        }
        case 'codrive.project.requirements.link': {
            const linkedProject = value.project as Record<string, unknown> | undefined;
            if (typeof args.project_id !== 'string'
                || !entityRefMatches(args.project_id, linkedProject?.id, linkedProject?.project_no)
                || !Array.isArray(value.requirements)
                || !Array.isArray(args.requirement_ids)
                || value.linked_count !== value.requirements.length) return false;
            const returned = stringFields(value.requirements, 'id');
            const expected = args.requirement_ids.every((item) => typeof item === 'string')
                ? [...args.requirement_ids] as string[]
                : undefined;
            if (!returned || !expected) return false;
            returned.sort();
            expected.sort();
            return returned.length === expected.length
                && returned.every((requirementId, index) => identifiersEqual(requirementId, expected[index]));
        }
        case 'codrive.requirement.create': {
            // project_id 是**选填**（F17）：留空时服务端把需求落到该空间的「无归属」占位项目，
            // 返回的 project.id 必然与请求不同（请求里压根没有）。
            //
            // 原来这里无条件比对二者，于是"没传 project_id"被判成"响应与请求不匹配"，
            // 整个 envelope 被丢弃、返回 DELIVERY_STATUS_UNKNOWN——
            // **需求其实已经落库了**，模型却告诉用户"服务端暂时无法返回最终结果"。
            // 用户会以为失败而重试，产生重复需求。2026-08-30 真机实测复现。
            //
            // 与同文件 codrive.bug.create 同款处理：请求没传就不校验，传了才要求一致。
            const expectedProjectId = normalizedOptionalIdentifier(args.project_id);
            if (expectedProjectId === null) return true;
            return identifiersEqual((value.project as Record<string, unknown> | undefined)?.id, expectedProjectId);
        }
        // 请求侧给的可能是 REQ-188（stableId 就是个 z.string()，"backend validates accepted
        // values"；后端 resolveAgentRequirementRef 确实解析编号，写入是成功的），
        // 而返回的 id 是 uuid——直接比必然不等，于是一次**已经落库**的更新被判成
        // 响应与请求不匹配，整个 envelope 被丢弃、回 DELIVERY_STATUS_UNKNOWN。
        // 用户看到"失败"就会重试。2026-09-21 test 实测：同一条需求，传 REQ-188 必失败、
        // 传 uuid 必成功，写入两次都真的生效了。
        //
        // 与 requirement.create 的 project_id（08-30）、activity.save 的 object_id（09-02）、
        // work_item.update 的 WI- 编号（REQ-3774）是同一族缺陷，这是第四次。
        // 服务端一并返回了 requirement_no（它在本工具的必需字段里），所以按
        // "稳定 ID 或编号"任一命中判定，不是放弃校验。
        case 'codrive.requirement.switch_type':
            return args.requirement_id === value.id && args.target_type === value.target_type;
        case 'codrive.bug.delete':
            return args.id === value.id && value.deleted === true;
        case 'codrive.project.delete':
            return args.id === value.id && value.deleted === true;
        case 'codrive.requirement.delete':
            return args.requirement_id === value.id && value.deleted === true;
        case 'codrive.requirement.update': {
            if (typeof args.requirement_id !== 'string') return false;
            return entityRefMatches(args.requirement_id, value.id, value.requirement_no);
        }
        case 'codrive.bug.create': {
            const expectedRequirementId = normalizedOptionalIdentifier(args.requirement_id);
            const actualRequirementId = normalizedOptionalIdentifier(value.requirement_id);
            return expectedRequirementId === null
                ? actualRequirementId === null
                : actualRequirementId === expectedRequirementId;
        }
        // bug 与 requirement / work_item 同族：后端 UpdateBug / RemindBug 现在会把
        // BUG-101 解析掉（bug.get 早就接受编号并在 describe 里明说，模型自然会照着用），
        // **写入真的发生**，返回的却是 uuid，硬比必然不等 → envelope 丢弃 →
        // DELIVERY_STATUS_UNKNOWN。服务端一并回了 bug_no，按"稳定 ID 或编号"任一命中判定，
        // **不是放弃校验**：编号对不上、或给了稳定 ID 却与返回不符，两种都仍然拒。
        case 'codrive.bug.update': {
            if (typeof args.bug_id !== 'string') return false;
            return entityRefMatches(args.bug_id, value.id, value.bug_no);
        }
        case 'codrive.bug.remind': {
            if (typeof args.bug_id !== 'string') return false;
            return entityRefMatches(args.bug_id, value.bug_id, value.bug_no);
        }
        // requirement_id 与 requirement.update 同一族：请求侧可能给 REQ-188——后端
        // CompleteNode / AdvanceStage / PassGate / CreateWorkItem 都会先走
        // resolveAgentRequirementRef 把编号解析掉，**写入是真的发生的**，返回的却是 uuid，
        // 硬比必然不等，于是整个 envelope 被丢弃、回 DELIVERY_STATUS_UNKNOWN。
        //
        // 2026-09-21 test 实测 work_item.create：requirement_id 传 REQ-188 回
        // DELIVERY_STATUS_UNKNOWN，而 action.result 是 succeeded、工作项
        // 5b337acf 真的建出来了；传 uuid 则 ok=true。**模型看到"失败"会重试，
        // 于是建出重复工作项**——比需求更新那条更糟。
        //
        // node_id 是强关联键（schema 是 stableId，后端不解析节点编码，永远是稳定 ID），
        // 继续逐字比对——**不是放弃校验**，只是不再拿编号去比 uuid。
        // 写法与同文件 codrive.node.assign 一致。
        case 'codrive.node.transition': {
            if(!same('node_id','node_id'))return false;
            if(args.transition!==undefined&&args.transition!=='complete'&&(!identifiersEqual(value.transition,args.transition)||!identifiersEqual(value.preview_token,args.preview_token)))return false;
            const requirement=normalizedOptionalIdentifier(args.requirement_id);
            return requirement===null||looksLikeEntityNumber(requirement)||identifiersEqual(value.requirement_id,requirement);
        }
        case 'codrive.stage.advance':
        case 'codrive.gate.pass':
        case 'codrive.work_item.create': {
            if (!same('node_id', 'node_id')) return false;
            const requestedRequirement = normalizedOptionalIdentifier(args.requirement_id);
            if (requestedRequirement === null || looksLikeEntityNumber(requestedRequirement)) return true;
            return identifiersEqual(value.requirement_id, requestedRequirement);
        }
        case 'codrive.activity.save': {
            // 2026-09-02 真机实测复现：本 case 缺失时落到 default: return false，
            // 于是每一次动态区写入都被判成"响应与请求不匹配"，整个 envelope 被丢弃、
            // 返回 DELIVERY_STATUS_UNKNOWN——**评论其实已经落库了**，模型却告诉用户
            // 服务端没返回最终结果，用户会以为失败而重试，产生重复评论。
            // 与 codrive.requirement.create 的 project_id（2026-08-30）是同一族缺陷。
            const requestedId = normalizedOptionalIdentifier(args.id);
            // 编辑：返回行必须就是请求指名的那一条。
            if (requestedId !== null) return identifiersEqual(value.id, requestedId);
            // 新建回复：父条目必须一致。
            const parentId = normalizedOptionalIdentifier(args.parent_item_id);
            if (parentId !== null) return identifiersEqual(value.parent_item_id, parentId);
            // 新建评论/话题：object_id 在请求侧可能是 REQ-XXXX / BUG-XXXX 编号，
            // 服务端解析成稳定 ID 才返回，直接比必然不等。只有请求本来就给的是稳定 ID
            // 时才逐字比对；给编号时退到类型一致性，不因为"能用编号"就放弃全部校验。
            const requestedObjectId = normalizedOptionalIdentifier(args.object_id);
            // 只给数字也是编号写法，一并算进来——否则纯数字 object_id 会走进
            // "逐字比对稳定 ID"的分支，把一次成功写入判成不匹配。
            const requestUsedEntityNumber = requestedObjectId !== null
                && looksLikeEntityNumber(requestedObjectId);
            if (requestedObjectId !== null && !requestUsedEntityNumber
                && !identifiersEqual(value.object_id, requestedObjectId)) return false;
            return identifiersEqual(value.item_type, args.item_type)
                && identifiersEqual(value.object_type, args.object_type);
        }
        // REQ-3560：complete 的结果必须对得上本次请求的 upload_id。
        // 缺这条会落到 default:false，于是"后端明明写成功了、MCP 却回
        // DELIVERY_STATUS_UNKNOWN"——库里有 Artifact 而模型以为没成，
        // 是最坏的一种失败模式。2026-09-08 test 端到端实测踩到。
        case 'codrive.feedback.save':
        case 'codrive.feedback.act':return !args.feedback_id||identifiersEqual(value.feedback_id,args.feedback_id);
        case 'codrive.topic.save':return value.kind===args.kind&&(!args.id||identifiersEqual(value.id,args.id))&&(!args.topic_id||identifiersEqual(value.topic_id,args.topic_id))&&(!args.room_id||identifiersEqual(value.room_id,args.room_id));
        case 'codrive.discussion.save':return value.kind==='message'&&identifiersEqual(value.topic_id,args.topic_id);
        case 'codrive.knowledge.material.save':return identifiersEqual(value.wiki_id,args.wiki_id)&&Array.isArray(args.items)&&value.total===args.items.length;
        case 'codrive.iteration.save':return args.preview_token?identifiersEqual(value.preview_token,args.preview_token):!args.id||identifiersEqual(value.id,args.id);
        case 'codrive.artifact.delete': {
            const owner = value.target as Record<string, unknown> | undefined;
            return value.deleted === true && identifiersEqual(value.id, args.id) && value.child_kind === args.child_kind
                && !!owner && identifiersEqual(owner.type, request.target.type) && identifiersEqual(owner.id, request.target.id);
        }
        case 'codrive.artifact.save': {
            if (value.deleted === true) return false;
            const owner = value.target as Record<string, unknown> | undefined;
            const expected = args.target as Record<string, unknown> | undefined;
            return !!owner && !!expected && identifiersEqual(owner.type, expected.type) && identifiersEqual(owner.id, expected.id)
                && (!args.artifact_id || identifiersEqual(value.artifact_id, args.artifact_id));
        }
        case 'codrive.artifact.upload.complete':
            return identifiersEqual(value.storage_object_id, args.upload_id)
                && (!args.target || (typeof value.target === 'object' && value.target !== null && typeof args.target === 'object' && args.target !== null
                    && identifiersEqual((value.target as Record<string, unknown>).type, (args.target as Record<string, unknown>).type) && identifiersEqual((value.target as Record<string, unknown>).id, (args.target as Record<string, unknown>).id)));
        // REQ-3774 D：改派的强关联键是节点集合——请求侧的 node_id 已经在工具层由
        // node_code 翻译成稳定 ID，两边逐个对得上就说明这条响应确实是本次请求的。
        // requirement 只在调用方本来就给了稳定 ID 时才逐字比对：给 REQ-3774 或纯数字时，
        // 返回的是服务端解析后的 uuid，硬比必然不等，会把一次成功写入判成不匹配、
        // 回 DELIVERY_STATUS_UNKNOWN——与 requirement.create 的 project_id、
        // activity.save 的 object_id 是同一族缺陷，不再踩第三次。
        case 'codrive.node.assign': {
            const requestedAssignments = Array.isArray(args.assignments) ? args.assignments : undefined;
            if (!requestedAssignments || !Array.isArray(value.nodes)) return false;
            const expected = stringFields(requestedAssignments, 'node_id');
            const returned = stringFields(value.nodes, 'node_id');
            if (!expected || !returned || expected.length !== returned.length) return false;
            expected.sort();
            returned.sort();
            if (!expected.every((nodeId, index) => identifiersEqual(nodeId, returned[index]))) return false;
            const requestedRequirement = normalizedOptionalIdentifier(args.requirement_id);
            if (requestedRequirement === null || looksLikeEntityNumber(requestedRequirement)) return true;
            return identifiersEqual(value.requirement_id, requestedRequirement);
        }
        // REQ-3774 E：审查处理的关联键是"哪个工作项 + 哪个动作（+ 哪条问题项）"。
        // 三者都对得上才认这条响应，防止把上一次动作的结果当成本次的。
        case 'codrive.mission.act': {
            if (!identifiersEqual(value.mission_id, args.mission_id) || !identifiersEqual(value.action, args.action)) return false;
            return args.action !== 'save_result' || identifiersEqual(value.result, args.result);
        }
        case 'codrive.review.act': {
            // 请求侧可能给的是 WI-123，返回的 work_item_id 是 uuid——
            // 直接比必然不等，会把一次已经落库的处理判成响应不匹配，回 DELIVERY_STATUS_UNKNOWN。
            // 服务端一并返回了 work_item_no，所以这里按"稳定 ID 或编号"任一命中判定，
            // 不是放弃校验（REQ-3774 A）。
            if (typeof args.work_item_id !== 'string'
                || !entityRefMatches(args.work_item_id, value.work_item_id, value.work_item_no)) return false;
            if (!identifiersEqual(value.action, args.action)) return false;
            const requestedFinding = normalizedOptionalIdentifier(args.finding_id);
            if (requestedFinding === null) return true;
            return identifiersEqual(value.finding_id, requestedFinding);
        }
        // 同上：双接受编号之后，两个 id 字段都按"稳定 ID 或编号"判（REQ-3774 A）。
        case 'codrive.work_item.update':
        case 'codrive.work_item.delete':
            if (typeof args.work_item_id !== 'string') return false;
            return entityRefMatches(args.work_item_id, value.id, value.work_item_no)
                && entityRefMatches(args.work_item_id, value.work_item_id, value.work_item_no);
        default: return false;
    }
}

export function sanitizeBackendWriteEnvelope(
    envelope: McpEnvelope,
    tool?: string,
): McpEnvelope | null {
    const resultSchema = tool ? writeResultSchemaForTool(tool) : actionWriteResult;
    if (!resultSchema) return null;
    const publicResult = envelope.result === null ? null : publicJsonValue.safeParse(envelope.result);
    const resultMatchesSchema = envelope.result !== null
        && resultSchema.safeParse(envelope.result).success;
    if (envelope.ok && (!publicResult?.success || !resultMatchesSchema)) return null;
    // /api/agent/* is the public, allowlisted backend boundary. MCP preserves
    // its JSON result consistently instead of switching between a local field
    // projection and raw passthrough when backend result versions evolve.
    // A failed action's public error remains authoritative. Keep a known
    // partial result (for example per-recipient delivery outcomes), but drop an
    // unknown/corrupt ancillary result before SDK output validation so it
    // cannot replace the backend code/message/details with a protocol error.
    const sanitizedResult = !envelope.ok && (!publicResult?.success || !resultMatchesSchema)
        ? null
        : envelope.result;
    const changeRecordCandidates = envelope.change_records?.map((record) => {
        const parsed = publicChangeRecordSchema.safeParse(record);
        return parsed.success ? parsed.data : null;
    });
    const changeRecordsAreValid = !changeRecordCandidates?.some((record) => record === null);
    if (envelope.ok && !changeRecordsAreValid) return null;
    const changeRecords = changeRecordsAreValid
        ? changeRecordCandidates as NonNullable<McpEnvelope['change_records']> | undefined
        : undefined;
    const nextChips = envelope.next_chips;

    return {
        ok: envelope.ok,
        status: envelope.status,
        ...(envelope.action_id ? { action_id: envelope.action_id } : {}),
        result: sanitizedResult,
        ...(envelope.result_ref ? { result_ref: envelope.result_ref } : {}),
        error: envelope.error ? {
            code: envelope.error.code,
            message: envelope.error.message,
            details: envelope.error.details,
        } : null,
        ...(changeRecords ? {
            change_records: changeRecords,
        } : {}),
        ...(nextChips ? {
            next_chips: nextChips,
        } : {}),
    };
}

function stringFields(values: unknown[], field: string): string[] | null {
    const result: string[] = [];
    for (const value of values) {
        if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
        const fieldValue = (value as Record<string, unknown>)[field];
        const normalized = normalizedIdentifier(fieldValue);
        if (normalized === null) return null;
        result.push(normalized);
    }
    return result;
}

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function identifiersEqual(left: unknown, right: unknown): boolean {
    const normalizedLeft = normalizedIdentifier(left);
    const normalizedRight = normalizedIdentifier(right);
    return normalizedLeft !== null && normalizedRight !== null && normalizedLeft === normalizedRight;
}

function normalizedIdentifier(value: unknown): string | null {
    if (typeof value !== 'string') return null;
    const normalized = value.trim();
    return UUID_PATTERN.test(normalized) ? normalized.toLowerCase() : normalized;
}

function normalizedOptionalIdentifier(value: unknown): string | null {
    const normalized = normalizedIdentifier(value);
    return normalized === '' ? null : normalized;
}

function normalizedText(value: unknown): string | null {
    return typeof value === 'string' ? value.trim() : null;
}

export const publicChangeRecordSchema = z.object({
    field: z.string(),
    before: publicJsonValue,
    after: publicJsonValue,
}).passthrough();
