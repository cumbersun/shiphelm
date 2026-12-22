import { boundArtifactTarget } from './artifact-target';
import { Logger } from '@nestjs/common';
import { z, type ZodTypeAny } from 'zod';
import { formatContractViolation } from '../observability/contract-log';
import type { McpToolResult } from './mcp-tool.interface';
import { internalFailure, succeeded, toToolResult } from './result';
import { publicChangeRecordSchema } from './write-result-contract';

const id = z.string().trim().min(1);
export const abeeDailySummariesResult = z.object({
    total: z.number().int().nonnegative().optional(),
    has_more: z.boolean().optional(),
    next_cursor: z.string().optional(),
    content_notice: z.string().optional(),
    start_date: z.string(),
    end_date: z.string(),
    items: z.array(z.object({
        local_date: z.string(),
        run_kind: z.enum(['daily', 'debug']),
        window_start: z.string(),
        window_end: z.string(),
        text: z.string(),
        message_id: z.string(),
        text_omitted: z.boolean().optional(),
        preview: z.string().optional(),
		record_type: z.enum(['published', 'processing']).optional(),
		status: z.string().optional(),
		reason: z.string().optional(),
		count: z.number().int().positive().optional(),
    })),
});
export const abeeTodosResult = z.object({
    field_semantics: z.object({
        evidence: z.string(), create_after: z.string(), checked_at: z.string(),
        completed_at: z.string(), time_display: z.string(), task_created_at: z.string().optional(),
        due_at: z.string(), assignee_names: z.string(), source_url: z.string(),
    }).optional().describe('本次结果各字段的解释；供续聊和不同MCP入口直接读取。'),
    items: z.array(z.object({
        id: z.string().min(1), summary: z.string(), chat_id: z.string(), assignee_open_id: z.string(),
        due_date: z.string(), due_at: z.string().datetime({ offset: true }).optional(),
        create_after: z.string().datetime({ offset: true }), local_status: z.string(),
        status: z.enum(['queued', 'checking', 'needs_recheck', 'creating', 'create_unknown', 'cancelled', 'cancel_pending', 'todo', 'done', 'fulfilled', 'unverified']),
        completed_at: z.string().datetime({ offset: true }).optional(),
        task_created_at: z.string().datetime({ offset: true }).optional(),
        checked_at: z.string().datetime({ offset: true }), source_url: z.string().optional(), run_kind: z.enum(['daily', 'debug']),
        original_assignee_open_id: z.string(), assignee_open_ids: z.array(z.string()).optional(), assignees_verified: z.boolean(),
        assignee_names: z.record(z.string()).optional(),
        original_due_date: z.string(), original_due_at: z.string().datetime({ offset: true }).optional(), deadline_verified: z.boolean(),
    })).max(20),
    has_more: z.boolean(), next_cursor: z.string().max(2048).optional(), unverified_count: z.number().int().min(0).max(20),
    checked_at: z.string().datetime({ offset: true }),
}).superRefine((value, context) => {
    if (value.has_more && !value.next_cursor) context.addIssue({ code: z.ZodIssueCode.custom, message: 'has_more requires next_cursor' });
});

const optionalString = z.string().optional();
const backendString = z.string();
const nullableBackendString = backendString.nullable();
const contractLogger = new Logger('BackendContract');

const objectRef = z.object({ id: z.string(), name: z.string() });
const stableObjectRef = z.object({ id, name: z.string() });
const userSummary = z.object({ id, name: z.string(), department: optionalString });
const changeRecord = publicChangeRecordSchema;

const artifactOnlyGetResult = z.object({
    version: z.string().optional(),
    artifact_id: id,
    // REQ-3774 A：可读编号与稳定 ID 一起给。回填完成前可能为空，所以是 optional——
    // 设成必填会让"编号还没回填"的那段时间里读产物整个失败。
    artifact_no: optionalString,
    artifact_kind: z.enum(['FILE', 'LINK']),
    artifact_type: backendString,
    work_item_id: id.optional(),
    work_item_no: optionalString,
    title: optionalString,
    file_name: optionalString,
    format: optionalString,
    content_type: optionalString,
    size_bytes: z.number().int().nonnegative().optional(),
    checksum_sha256: optionalString,
    content: z.object({
        encoding: z.literal('utf-8'),
        text: z.string(),
    }).optional(),
    download: z.object({
        url: z.string().url(),
        expires_at: z.string(),
    }).optional(),
    source_url: z.string().url().optional(),
    created_by: optionalString,
    created_at: z.string(),
});

export const nativeDocumentGetResult=z.union([
 z.object({document_id:id,document_kind:z.literal('bug_document'),target:z.object({type:z.literal('bug'),id}),title:z.string(),size_bytes:z.number()}).passthrough(),
 z.object({material_id:id,document_kind:z.literal('project_material'),target:z.object({type:z.literal('project'),id}),title:z.string(),size_bytes:z.number()}).passthrough()
]);
export const artifactGetResult=z.union([artifactOnlyGetResult,nativeDocumentGetResult]);

// REQ-3560：prepare 的回执。upload_request 里的 url 与 headers 是一枚临时 bearer secret，
// 日志脱敏在 observability/readable-payload.ts 里按 upload_request.url 与签名类 header 处理。
/**
 * codrive.image.upload 提供正文嵌图 URL。支持登记为 Bug 附件时另返上传 ID。
 */
export const imageUploadResult = z.object({
    url: z.string().describe('Public URL of the stored image; embed it as <img src="...">.'),
    file_name: z.string(),
    content_type: z.string(),
    size_bytes: z.number(),
    upload_id: id.optional(),
});

export const artifactUploadPrepareResult = z.object({
    target: boundArtifactTarget.optional(),
    destination: z.enum(['bug_attachment', 'bug_document']).optional(),
    supported_operations: z.array(z.string()).optional(),
    upload_id: id,
    expires_at: z.string(),
    upload_request: z.object({
        method: z.literal('PUT'),
        url: z.string().url(),
        headers: z.record(z.string()),
    }),
});

// REQ-3774 §2 整形规则：给了 id 就必须给名字或编号；节点对外只有 node_id + node_code。
const agentRef = z.object({
    id: z.string(),
    name: optionalString,
    no: optionalString,
    title: optionalString,
});
const agentNodeRef = z.object({
    node_id: z.string(),
    node_code: optionalString,
    title: optionalString,
});

const agentNodeScheduleTask = z.object({
    id, title: z.string(), status: backendString,
    assignee_user_id: z.string(), assignee_name: z.string(),
    planned_start: z.string(), planned_end: z.string(),
});

// requirement.context(node=…) 附加的节点明细（REQ-3774 G-1）。
// 四个内容块都由 include_sections 里的 node_* 分段点名才返回，因此全是 optional。
const requirementNodeDetail = z.object({
 rollback_preview:z.record(z.unknown()).optional(),
    node_id: z.string(),
    node_code: optionalString,
    title: z.string(),
    node_type: optionalString,
    status: z.string(),
    status_label: optionalString,
    phase: agentRef,
    role: agentRef.optional(),
    assignee: agentRef.optional(),
    can_skip: z.boolean(),
    description: optionalString,
    input_context: z.unknown().optional(),
    output_summary: z.unknown().optional(),
    documents: z.array(z.object({
        document_id: optionalString,
        task_id: optionalString,
        work_item_id: optionalString,
        artifact_id: optionalString,
        name: z.string(),
        file_name: optionalString,
        format: optionalString,
        mime_type: optionalString,
        size_bytes: z.number().int().optional(),
    })).optional(),
    tasks: z.array(z.object({
        task_id: z.string(),
        task_no: optionalString,
        task_type: optionalString,
        status: z.string(),
        status_label: optionalString,
        result_summary: optionalString,
        assignee: agentRef.optional(),
    })).optional(),
    progress: z.object({
        mode: optionalString,
        total_assignees: z.number().int(),
        completed_assignees: z.number().int(),
        progress_text: optionalString,
        members: z.array(z.object({
            user: agentRef.optional(),
            role_key: optionalString,
            role_name: optionalString,
            part_status: optionalString,
            part_status_label: optionalString,
            task_count: z.number().int(),
        })),
    }).optional(),
});

export const requirementContextResult = z.object({
    requirement: z.object({
        id,
        requirement_no: z.string(),
        title: z.string(),
        description: z.string(),
        summary: optionalString,
        priority: backendString,
        status: backendString,
        current_phase_code: z.string(),
        current_node_title: optionalString,
        current_node_status: optionalString,
        current_node_status_label: optionalString,
        // 2026-09-11：当前节点的执行面。平台口径是"节点下有任务在进行中，节点才是进行中"，
        // 所以 current_node_status=pending 的含义是"流程已流转到这一节点、还没有任务启动"，
        // 不是"这条需求没进展"。只看状态码模型只能在"正在开发"和"未启动"之间二选一，
        // 两种说法都会被挑错；execution 与排期给出后才能如实回答。
        current_node: z.object({
            title: z.string(),
            status: backendString,
            status_label: optionalString,
            node_id: optionalString,
            node_code: optionalString,
            is_review_node: z.boolean().optional(),
            started_at: optionalString,
            execution: z.object({
                tasks_total: z.number().int(),
                tasks_pending: z.number().int(),
                tasks_in_progress: z.number().int(),
                tasks_completed: z.number().int(),
            }),
            planned_start: optionalString,
            planned_end: optionalString,
            tasks: z.array(agentNodeScheduleTask).optional(),
        }).optional(),
        // T102：与 current_node_title 同源的完整流程节点序列（含审查虚拟节点，按正确位置
        // 插在真实节点之间）。z.object 默认剥离未声明字段，不在这里补上模型就永远看不到它，
        // 只能退回去用不含审查节点的 phases[].cards，复现"结论与明细自相矛盾"的错位。
        flow_nodes: z.array(z.object({
            title: z.string(),
            status: z.string(),
            status_label: optionalString,
            is_current: z.boolean().optional(),
            is_review_node: z.boolean().optional(),
        })).optional(),
        project: objectRef,
        space: objectRef,
        business: objectRef,
        owner_user_id: optionalString,
        expected_go_live: optionalString,
        creator: objectRef,
        updated_at: backendString,
        version: optionalString,
    }),
    members: z.array(z.object({
        role_id: z.string(),
        role_key: z.string(),
        role_name: z.string(),
        users: z.array(userSummary),
    })),
    phases: z.array(z.object({
        id,
        code: z.string(),
        name: z.string(),
        status: z.string(),
        progress_percent: z.number().finite(),
        cards: z.array(z.object({
            id,
            code: z.string(),
            name: z.string(),
            status: z.string(),
        })),
    })),
    nodes: z.array(z.object({
        id,
        code: z.string(),
        title: z.string(),
        description: optionalString,
        phase_id: id,
        phase_code: z.string(),
        role_id: z.string(),
        assignee_user_id: optionalString,
        status: z.string(),
        status_label: optionalString,
        is_current: z.boolean().optional(),
        sort_order: z.number().int(),
        can_skip: z.boolean(),
        planned_start_at: nullableBackendString,
        planned_end_at: nullableBackendString,
        started_at: nullableBackendString,
        completed_at: nullableBackendString,
        updated_at: backendString,
    })),
    work_items: z.array(z.object({
        id,
        no: optionalString,
        requirement_id: id,
        node_id: id,
        type: z.string(),
        title: z.string(),
        assignee_user_id: optionalString,
        assignee_name: optionalString,
        status: backendString,
        status_label: optionalString,
        planned_start_at: nullableBackendString,
        planned_end_at: nullableBackendString,
        planned_start_date: optionalString,
        planned_end_date: optionalString,
        estimate_days: z.number().nullable(),
        started_at: nullableBackendString,
        completed_at: nullableBackendString,
        updated_at: backendString,
    })),
    blockers: z.array(z.object({
        type: z.string(),
        id,
        title: z.string(),
        reason: z.string(),
        suggested_action: z.string(),
    })),
    recent_changes: z.array(z.object({
        id,
        action_type: z.string(),
        actor_id: optionalString,
        actor_name: optionalString,
        created_at: backendString,
    })),
    // 只在传了 node 时出现；不传 node 的返回体与本字段加入之前逐字节一致。
    node: requirementNodeDetail.optional(),
    // 只在 include_sections 含 extended 时出现（REQ-3774 G-2）。同上。
    extended: z.object({
        business: agentRef.optional(),
        lead_business: agentRef.optional(),
        parent_business: agentRef.optional(),
        project: agentRef.optional(),
        iteration: agentRef.optional(),
        template: agentRef.optional(),
        parent_requirement: agentRef.optional(),
        collaboration_business_ids: z.array(z.string()).optional(),
        info_review_sites: z.array(z.string()).optional(),
        regional_collaboration_team: optionalString,
        regional_operations: optionalString,
        regional_source: optionalString,
        regional_publicity: optionalString,
        related_requirements: z.array(agentRef),
        tags: z.array(z.object({ code: z.string(), name: z.string(), kind: optionalString })),
        actual_proposer: optionalString,
        proposed_at: optionalString,
        expected_go_live: optionalString,
        released_date: optionalString,
        terminated_at: optionalString,
        terminate_reason: optionalString,
        requires_translation: z.boolean(),
    }).optional(),
});

// REQ-3774 G-1：单条工作项的完整视图。
export const workItemGetResult = z.object({
    work_item_id: z.string(),
    no: optionalString,
    title: z.string(),
    description: z.string(),
    work_item_type: z.string(),
    priority: optionalString,
    status: z.string(),
    status_label: optionalString,
    readiness: optionalString,
    requirement: agentRef.optional(),
    node: agentNodeRef.optional(),
    assignee: agentRef.optional(),
    blocked_by: z.array(z.object({
        node: agentNodeRef.optional(),
        status: z.string(),
        status_label: optionalString,
    })),
    final_artifacts: z.array(z.object({
        artifact_id: z.string(),
        file_name: z.string(),
        title: optionalString,
        format: optionalString,
        mime_type: optionalString,
        size_bytes: z.number().int().optional(),
        producer: agentRef.optional(),
        created_at: optionalString,
        updated_at: optionalString,
    })),
    review: z.object({
        review_type: z.string(),
        system_managed: z.boolean(),
        blocks_next_node: z.boolean(),
    }).optional(),
    planned_start_at: optionalString,
    planned_end_at: optionalString,
    estimate_days: z.number().optional(),
    started_at: optionalString,
    completed_at: optionalString,
    created_at: optionalString,
    updated_at: optionalString,
});

// REQ-3774 G-1：「我的工作」看板。页面那套「列 → 需求分组 → 卡片」的三层结构
// 在服务端已经摊平成行 + 分组键，这里只是把形状钉死。
export const workbenchBoardResult = z.object({
    current_user: z.object({ id: z.string(), name: optionalString, avatar_url: optionalString, lark_open_id: optionalString }).optional(),
    columns: z.array(z.object({
        status: z.string(),
        status_label: optionalString,
        resource_counts: z.record(z.number().int()).optional(),
        count: z.number().int(),
        rows: z.array(z.object({
            kind: z.string(),
            entity_type: optionalString, entity_id: optionalString, entity_no: optionalString,
            space_id: optionalString, url: optionalString, mission_id: optionalString, mission_no: optionalString,
            work_item_id: optionalString,
            work_item_no: optionalString,
            title: z.string(),
            priority: optionalString,
            status: z.string(),
            status_label: optionalString,
            overdue_hint: z.boolean(),
            has_materials: z.boolean(),
            planned_start: optionalString,
            planned_end: optionalString,
            completed_at: optionalString,
            updated_at: optionalString,
            requirement: agentRef.optional(),
            assignee: agentRef.optional(),
            pd: z.object({ id: z.string(), name: optionalString, avatar_url: optionalString, lark_open_id: optionalString }).optional(),
            bug_creator: z.object({ id: z.string(), name: optionalString, avatar_url: optionalString, lark_open_id: optionalString }).optional(),
            bug_id: optionalString,
            bug_no: optionalString,
            severity: optionalString,
            severity_label: optionalString,
            group_key: optionalString,
        })),
        next_cursor: optionalString,
    })),
    generated_at: optionalString,
});

// REQ-3774 G-1：@我的评论收件箱。
export const workbenchMentionsResult = z.object({
    items: z.array(z.object({
        comment_id: z.string(),
        object: z.object({
            type: z.string(),
            id: z.string(),
            no: optionalString,
            title: optionalString,
        }),
        author: agentRef.optional(),
        excerpt: z.string(),
        created_at: optionalString,
        read: z.boolean(),
    })),
    unread_count: z.number().int(),
});

// codrive.workbench.query 的两块内容形状不同（part=board / part=mentions），
// 对外的输出契约是二者的联合——allowAdditiveObjectFields 支持 union，逐支放开附加字段。
// REQ-3774 E：两种需求审查的统一视图。
// **不含 guard 四字段**——服务端在写的时候自己现算，模型既猜不出也不该拿。
// 角色协同确认的一项结论。单选项用 value，多选（TS 通知形式）单列一个形状。
const collaborationDecision = z.object({
    value: z.string(),
    tag_code: optionalString,
    reason: optionalString,
});
const collaborationDecisions = z.object({
    promotion: collaborationDecision,
    ts_notification_forms: z.object({
        values: z.array(z.string()),
        tag_codes: z.array(z.string()).optional(),
        reason: optionalString,
    }),
    seo_acceptance: collaborationDecision,
    risk_acceptance: collaborationDecision,
    security_acceptance: collaborationDecision,
    gatepay_contract_change: collaborationDecision,
});

export const reviewGetResult = z.object({
    kind: z.enum(['quality', 'info', 'collaboration']),
    work_item_id: z.string(),
    work_item_no: optionalString,
    round: z.object({
        round_no: z.number().int(),
        status: z.string(),
        status_label: optionalString,
        score: z.number().int().optional(),
        started_at: optionalString,
    }),
    findings: z.array(z.object({
        finding_id: z.string(),
        title: z.string(),
        severity: optionalString,
        location_label: optionalString,
        excerpt: optionalString,
        suggestion: optionalString,
        write_mode: optionalString,
        status: optionalString,
        status_label: optionalString,
        resolved_as: optionalString,
    })),
    items: z.array(z.object({
        item: z.string(),
        label: optionalString,
        passed: z.boolean(),
        message: optionalString,
    })),
    // 只有 kind=collaboration 才有（2026-09-22 第三轮 P0）。
    collaboration: z.object({
        requirement_id: z.string(),
        status: z.string(),
        quality_status: optionalString,
        ai_prediction: collaborationDecisions.optional(),
        confirmed: collaborationDecisions.optional(),
        confirmed_by: optionalString,
        confirmed_at: optionalString,
        needs_decision: z.array(z.string()).optional(),
        failure_message: optionalString,
        can_confirm: z.boolean(),
        can_edit: z.boolean(),
        can_retry: z.boolean(),
        confirm_handle: optionalString,
    }).optional(),
});

// REQ-3774 F：视图当前结果的快照。
// 行是扁平的 map——视图的可见列是人自己配的，这里不可能预先枚举出字段名，
// 只能放开成任意键值，并把"哪些列可见"单独作为 columns 给出来。
const viewSummary = z.object({
    view_id: z.string(),
    name: z.string(),
    entity: z.string(),
    visibility: optionalString,
    owner: agentRef.optional(),
    pinned: z.boolean().optional(),
});

/** 跑一个视图：拿到的就是那个人打开这个视图时看到的东西。 */
export const viewRunResult = z.object({
    view: viewSummary,
    columns: z.array(z.string()),
    group_by: z.array(z.string()).optional(),
    rows: z.array(z.record(z.unknown())),
    page: z.number().int(),
    page_size: z.number().int(),
    total: z.number().int(),
    next_cursor: optionalString,
});

/**
 * codrive.view.query 有**三种**返回形状，靠 result_type 区分：
 * 不传 view 时列清单（views）、给的名字对上多个时交回候选（candidates）、
 * 指名一个视图时跑它（没有 result_type）。
 *
 * 这里必须是三者的并集。契约只写"跑视图"那一种的话，另外两条分支会被
 * **MCP SDK 的 outputSchema 校验**在工具外层直接拒掉，模型只拿到一句
 * "Invalid structured content"，连错在哪都看不见——而"先列清单再挑一个跑"
 * 正是 describe 里教的第一步，等于这个工具最常用的入口是死的。
 * 2026-09-10 test 环境实测踩到。
 *
 * 单测直调 handle() 不会触发这层校验（SDK 校验先于 handle 之外的返回路径），
 * 所以配套的回归测试要拿本 schema 直接 parse 三种形状，见 view-query-contract.spec.ts。
 */
export const viewQueryResult = z.union([
    z.object({
        result_type: z.literal('views'),
        items: z.array(viewSummary),
        page: z.number().int(),
        page_size: z.number().int(),
        total: z.number().int(),
    }),
    z.object({
        result_type: z.literal('candidates'),
        requested: z.string(),
        candidates: z.array(viewSummary),
        message: z.string(),
    }),
    viewRunResult,
]);

// REQ-3774 G-2：任务执行记录。
// prompt / input_payload / generated_material 不在契约里——它们不该出现在返回体中。
export const taskSearchResult = z.object({
    items: z.array(z.object({
        task_id: z.string(),
        task_no: optionalString,
        task_type: optionalString,
        work_item: agentRef.optional(),
        status: z.string(),
        status_label: optionalString,
        result_summary: optionalString,
        // 只在按 task 查单条时出现。
        error_message: optionalString,
        started_at: optionalString,
        finished_at: optionalString,
        created_at: optionalString,
        updated_at: optionalString,
    })),
    page: z.number().int(),
    page_size: z.number().int(),
    total: z.number().int(),
});

// REQ-3774 G-2：统一三段排期查询。
export const scheduleQueryResult = z.union([z.object({
    scope: z.enum(['my_nodes', 'requirement_nodes', 'user_busy']),
    items: z.array(z.object({
        requirement: agentRef.optional(),
        node: agentNodeRef.optional(),
        assignee: agentRef.optional(),
        status: optionalString,
        status_label: optionalString,
        planned_start: optionalString,
        planned_end: optionalString,
        planned_start_date: optionalString,
        planned_end_date: optionalString,
        tasks: z.array(agentNodeScheduleTask).optional(),
    })),
    // 只在 scope=user_busy 时有值。
    dates: z.array(z.string()),
}), z.object({
    scope: z.literal('resource_calendar'), view_id: id, people: z.array(z.record(z.string(), z.unknown())),
    total: z.number().int(), page: z.number().int(), page_size: z.number().int(),
})]);

export const workbenchQueryResult = z.union([workbenchBoardResult, workbenchMentionsResult]);

// REQ-3774 G-2 R8：列表类读工具 summary_only=true 时的聚合结果。码 + 标签 + 条数；
// 已知枚举值即使为 0 也占一行，模型不会把"没出现"误读成"没有这个状态"。
const agentCountBucket = z.object({ key: z.string(), label: optionalString, count: z.number().int() });
export const agentListSummary = z.object({
    count_basis: z.string().optional(),
    group_by: z.array(z.string()).optional(),
    groups: z.array(z.object({
        dimensions: z.record(z.object({ key: z.string(), label: z.string() })),
        count: z.number().int(),
    })).optional(),
    total: z.number().int(),
    by_status: z.array(agentCountBucket),
    by_priority: z.array(agentCountBucket).optional(),
    by_severity: z.array(agentCountBucket).optional(),
    open_count: z.number().int().optional(),
});

export const requirementListResult = z.object({
    statistics_fields: z.array(z.object({
        key: z.string(), label: z.string(), data_type: z.string(),
        filterable: z.boolean(), groupable: z.boolean(), operators: z.array(z.string()).optional(),
    })).optional(),
    summary: agentListSummary.optional(),
    total: z.number().int(),
    truncated: z.boolean().optional(),
    // next_cursor 必须在这里声明：zod 会把 schema 里没有的字段**静默剥掉**，
    // 后端返回了、模型也看不到，翻页就永远停在第一页（REQ-3774 踩过同类）。
    next_cursor: z.string().optional(),
    requirements: z.array(z.object({
        id,
        requirement_no: z.string(),
        title: z.string(),
        summary: optionalString,
        status: backendString,
        status_label: optionalString,
        priority: backendString,
        owner: stableObjectRef.nullable(),
        current_phase_code: z.string(),
        current_phase_name: optionalString,
        workflow_status: z.string().optional(),
        expected_go_live: nullableBackendString,
        created_at: z.string().datetime().optional().describe('需求记录的创建时间（UTC，保留小数秒）；不是更新时间或需求编号顺序。旧后端可能不返回。'),
        updated_at: backendString,
    })),
});

export const currentUserResult = z.object({
    user_id: id,
    auth_mode: z.enum(['platform_session', 'api_credential']),
    credential_id: id.optional(),
    scopes: z.array(z.string()),
});

export const projectListResult = z.object({
    total: z.number().int(),
    // 这次实际查的范围；optional 是为了滚动发布期间兼容不返回它的旧 API。
    space_scope: z.enum(['all', 'space']).optional(),
    // 服务端改写了调用方给的范围时才出现。
    scope_note: z.string().optional(),
    projects: z.array(z.object({
        id,
        project_key: z.string(),
        project_code: z.string(),
        name: z.string(),
        status: backendString,
        // 兼容滚动发布中的旧 API；缺失时不推断等级。
        project_level: optionalString,
        project_type: z.string(),
        // 库里存在 space_id 为 NULL 的历史项目；后端据此返回 null。
        // 早先这里是必填的 stableObjectRef，空 space_id 序列化成 {"id":""} 后
        // 触发 id 的 min(1)，一条脏数据就让整个 project.list 响应被判非法、
        // 工具彻底不可用（2026-09-02 test 实测 INTERNAL_ERROR）。
        space: stableObjectRef.nullable(),
        business: stableObjectRef.nullable(),
        initiating_business: stableObjectRef.nullable().optional(),
        lead_business: stableObjectRef.nullable().optional(),
        collaboration_businesses: z.array(stableObjectRef).optional(),
        owner_user_id: id.nullable(),
        planned_delivery_date: nullableBackendString,
        updated_at: backendString,
        // REQ-9603 新增四项。全部 optional：滚动发布期间旧 API 不返回它们，
        // 必填会让整份列表在契约校验上失败。
        created_at: optionalString,
        health_status: optionalString,
        benefit_achievement: optionalString,
        description: optionalString,
    })),
});

/**
 * codrive.project.get 的返回形状。基础字段与 projectListResult 的行**逐字段同名**——
 * 同一个对象在两个工具里字段名不一致，模型会以为是两种东西。
 */
/**
 * codrive.lark_chat.get 的返回形状。**没绑不是错误**：bound=false + 其余字段缺省，
 * 而不是报错让调用方猜是没绑还是没权限。
 */
export const larkChatGetResult = z.object({
    bound: z.boolean(),
    object_type: z.enum(['requirement', 'project']),
    object_id: id,
    chat_id: z.string().optional(),
    name: z.string().optional(),
    chat_url: z.string().optional(),
    member_count: z.number().int().optional(),
    bind_source: z.string().optional(),
    abee_joined: z.boolean(),
});

const projectSectionPage = z.object({items:z.array(z.object({}).passthrough()),limit:z.number().int(),has_more:z.boolean(),next_cursor:z.string().optional(),count_basis:z.string()}).passthrough();
export const projectGetResult = z.object({
    schedule: projectSectionPage.optional(),
    materials: projectSectionPage.optional(),
    id,
    project_key: z.string(),
    project_no: z.string(),
    project_code: z.string(),
    name: z.string(),
    status: backendString,
    // 兼容滚动发布中的旧 API；缺失时不推断等级。
    project_level: optionalString,
    project_type: z.string(),
    // 与 project.list 同一处理：库里存在 space_id 为 NULL 的历史项目。
    space: stableObjectRef.nullable(),
    business: stableObjectRef.nullable(),
    initiating_business: stableObjectRef.nullable().optional(),
    lead_business: stableObjectRef.nullable().optional(),
    collaboration_businesses: z.array(stableObjectRef).optional(),
    owner_user_id: id.nullable(),
    planned_delivery_date: nullableBackendString,
    updated_at: backendString,
    description: z.string(),
    background: z.string(),
    include_scope: z.string(),
    exclude_scope: z.string(),
    business_goal: z.string(),
    // REQ-9603 新增；optional 的理由同 projectListResult。
    created_at: optionalString,
    health_status: optionalString,
    benefit_achievement: optionalString,
    positioning: optionalString,
    members: z.array(z.object({
        role_key: z.string(),
        role_name: z.string(),
        member_type: z.string(),
        users: z.array(z.object({ id, name: z.string() })),
    })).optional(),
    // null = 没有进展或没读到，由 latest_progress_status 区分。
    latest_progress: z.object({
        source: z.enum(['progress_topic', 'progress_description']),
        content: z.string(),
        health_status: z.string(),
        author_user_id: z.string(),
        author_name: z.string(),
        occurred_at: z.string(),
    }).nullable().optional(),
    latest_progress_status: z.enum(['ok', 'none', 'unavailable']).optional(),
    // tags 与 requirement.context / bug.get 同形（name/code/kind）。
    tags: z.array(z.object({ name: z.string(), code: z.string(), kind: z.string() })),
    // 只在 include_sections 点名时出现；不点名时这个键根本不在返回体里。
    related_projects: z.array(z.object({
        id,
        project_no: z.string(),
        project_code: z.string(),
        name: z.string(),
        status: backendString,
    })).optional(),
});

export const templateListResult = z.object({
    total: z.number().int(),
    templates: z.array(z.object({
        id,
        template_key: z.string(),
        name: z.string(),
        version: z.number().int(),
        is_default: z.boolean(),
    })),
});

export const spaceListResult = z.object({
    total: z.number().int(),
    spaces: z.array(z.object({
        id,
        name: z.string(),
        status: backendString,
    })),
});

export const businessListResult = z.object({
    total: z.number().int(),
    businesses: z.array(z.object({
        id,
        name: z.string(),
        status: backendString,
        space: stableObjectRef,
        parent_business_id: id.nullable(),
    })),
});

export const ENTITY_TYPES = [
    'space', 'project', 'requirement', 'business', 'bug', 'template', 'node', 'user', 'work_item',
] as const;
export type EntityType = typeof ENTITY_TYPES[number];

const entityCandidate = z.object({
    entity_type: z.enum(ENTITY_TYPES),
    id,
    display_name: z.string(),
    secondary_text: optionalString,
    parent: stableObjectRef.optional(),
    current_status: optionalString,
    allowed_next_statuses: z.array(z.string()).optional(),
});

function buildEntityResolveResult(candidateSchema: ZodTypeAny) {
    return z.object({
        resolution: z.enum(['resolved', 'ambiguous', 'not_found']),
        entity: candidateSchema.optional(),
        candidates: z.array(candidateSchema),
    });
}

export const entityResolveResult = buildEntityResolveResult(entityCandidate);

/** 仅校验响应目标与当前请求的实体类型关联，不在 MCP 中判断解析业务语义。 */
export function entityResolveResultMatchesTypes(
    value: z.infer<typeof entityResolveResult>,
    allowedTypes: readonly EntityType[],
): boolean {
    const allowed = new Set<EntityType>(allowedTypes);
    return (!value.entity || allowed.has(value.entity.entity_type))
        && value.candidates.every((candidate) => allowed.has(candidate.entity_type));
}

export const userSearchResult = z.object({
    items: z.array(z.object({
        id,
        name: z.string(),
        department: optionalString,
        roles: z.array(z.object({ role_id: z.string(), role_key: z.string() })),
        assignable: z.boolean(),
    })),
    total: z.number().int(),
    page: z.number().int(),
    page_size: z.number().int(),
});

export const workItemSearchResult = z.object({
    summary: agentListSummary.optional(),
    items: z.array(z.object({
        id,
        // 行自己的可读编号（WI-123）。声明了才透得过去——z.object 默认剥掉未声明的键，
        // 后端加了字段而这里不加，等于没加。
        no: optionalString,
        title: z.string(),
        type: z.string(),
        status: backendString,
        priority: backendString,
        assignee_user_id: optionalString,
        assignee_name: optionalString,
        requirement: stableObjectRef,
        node: stableObjectRef,
        planned_start_at: nullableBackendString,
        planned_end_at: nullableBackendString,
        estimate_days: z.number().nullable(),
        started_at: nullableBackendString,
        completed_at: nullableBackendString,
        updated_at: backendString,
    })),
    total: z.number().int(),
    page: z.number().int(),
    page_size: z.number().int(),
});

export const workItemUrgeCandidateResult = z.object({
    items: z.array(z.object({
        target_type: z.literal('work_item'),
        target_id: id,
        title: z.string(),
        project_id: id,
        project_name: z.string(),
        requirement_id: id,
        requirement_no: z.string(),
        requirement_title: z.string(),
        assignee_user_id: id,
        assignee_name: z.string(),
        planned_end_at: backendString,
        overdue_days: z.number().int().nonnegative(),
        urge_allowed: z.boolean(),
        last_urged_at: nullableBackendString,
        next_allowed_at: nullableBackendString,
    })),
    total: z.number().int().nonnegative(),
    page: z.number().int().positive(),
    page_size: z.number().int().positive(),
});

export const requirementNodeSearchResult = z.object({
    items: z.array(z.object({
        id,
        node_code: z.string(),
        title: z.string(),
        status: z.enum(['pending', 'in_progress', 'blocked']),
        role_key: z.string(),
        assignee_user_id: id,
        requirement: stableObjectRef,
        requirement_no: z.string(),
        planned_start_at: nullableBackendString,
        planned_end_at: nullableBackendString,
        started_at: nullableBackendString,
        updated_at: backendString,
    })),
    total: z.number().int(),
    page: z.number().int(),
    page_size: z.number().int(),
});

export const auditListResult = z.object({
    items: z.array(z.object({
        id,
        resource: z.object({ type: z.string(), id }),
        operator: userSummary,
        action: z.string(),
        time: backendString,
        source: z.string(),
        execution_status: z.string(),
        result_summary: z.string(),
        change_records: z.array(changeRecord),
    })),
    total: z.number().int(),
    page: z.number().int(),
    page_size: z.number().int(),
});

const bugListItem = z.object({
    id,
    bug_no: z.string(),
    title: z.string(),
    severity: backendString,
    severity_label: optionalString,
    bug_type: z.string(),
    bug_type_label: optionalString,
    status: backendString,
    status_label: optionalString,
    assignees: z.array(z.object({
        userId: id,
        userName: z.string(),
        avatarUrl: optionalString,
    })).optional(),
    requirement_id: optionalString,
    requirement_no: optionalString,
    requirement_title: optionalString,
    project_name: optionalString,
    primary_business_name: optionalString,
    created_at: backendString,
    updated_at: backendString,
});

// REQ-2847：单条 Bug 的完整读取投影。bugListItem 只有标题与状态类字段，
// 描述正文、复现步骤、期望/实际结果、附件一律不含，而 context.read 不接受对象 ID，
// 对象直读工具又已于 2026-08-25 退出目录——此前没有任何路径能读到 Bug 正文。
// 对标 Linear get_issue（"including attachments"）。
export const bugGetResult = bugListItem.extend({
    description: backendString,
    expected_result: optionalString,
    actual_result: optionalString,
    reproducible: optionalString,
    discovery_method: optionalString,
    discovery_phase: optionalString,
    client_type: z.array(z.string()),
    discoverer_name: optionalString,
    created_by_name: optionalString,
    iteration_id: optionalString,
    resolution_reason: optionalString.describe('解决结果，取自 Bug 的 resolveResult 枚举键。'),
    note: optionalString.describe('缺陷根因，取自 Bug 当前保存的根因文本。'),
    resolved_at: optionalString,
    closed_at: optionalString,
    attachments: z.array(z.object({
        id,
        file_name: backendString,
        created_at: optionalString,
    })),
});

export const bugSearchResult = z.object({
    applied_scope: z.discriminatedUnion('kind', [
        z.object({ kind: z.literal('current_space'), space_id: id }),
        z.object({ kind: z.literal('credential_visible') }),
    ]).optional(),
    page: z.number().int().positive().optional(),
    page_size: z.number().int().positive().max(100).optional(),
    has_more: z.boolean().optional(),
    summary: agentListSummary.optional(),
    items: z.array(bugListItem.extend({
        created_by_id: optionalString,
        created_by_name: optionalString,
        created_by_avatar_url: optionalString,
        created_by_lark_open_id: optionalString,
        assignee_profiles: z.array(z.object({ id: z.string(), name: optionalString, avatar_url: optionalString, lark_open_id: optionalString })).optional(),
    })),
    total: z.number().int(),
    open_count: z.number().int(),
});

// T21 方案 A：按批次号召回整批 Bug。items 是快照里仍存在的 Bug（含最新状态，同构 bugSearchResult），
// missing_items 是快照里有但现在查不到的（比如被软删）。
export const bugBatchGetResult = z.object({
    import_batch_id: id,
    created_total: z.number().int(),
    items: z.array(bugListItem),
    missing_items: z.array(z.object({
        id,
        bug_no: z.string(),
        title: z.string(),
    })).optional(),
});

// T28：批次召回（需求侧），与 bugBatchGetResult 对称。字段取自需求行本身，
// 只覆盖"这批建了什么、现在到哪了"，不含成员/阶段名等需要额外预加载的字段。
export const requirementBatchGetResult = z.object({
    import_batch_id: id,
    created_total: z.number().int(),
    items: z.array(z.object({
        id,
        requirement_no: backendString,
        title: z.string(),
        status: backendString,
        priority: backendString,
        current_phase_code: backendString,
        updated_at: backendString,
    })),
    missing_items: z.array(z.object({
        id,
        requirement_no: z.string(),
        title: z.string(),
    })).optional(),
});

// REQ-2847：动态区四类条目（评论/话题/回复/系统事件）压成同一种形状。
// 按类型拆成四个 schema 只会让模型多认三种返回结构、多三分挑错字段的机会；
// 差异由 item_type 表达，类型专属字段按需出现。
export const activityItem = z.object({
    id,
    item_type: z.enum(['comment', 'topic', 'reply', 'system_event']),
    object_type: z.enum(['requirement', 'task', 'mission', 'feedback', 'project', 'bug']),
    object_id: backendString,
    // 评论/话题/回复是 markdown 正文；系统事件是后端已脱敏的一句话摘要。
    content: backendString,
    title: optionalString,
    status: optionalString,
    author_user_id: optionalString,
    author_name: optionalString,
    mentioned_user_ids: z.array(z.string()),
    attachments: z.array(z.object({
        id,
        file_name: backendString,
        file_size: z.number(),
        content_type: backendString,
    })),
    reply_count: z.number().int(),
    parent_item_id: optionalString,
    parent_item_type: optionalString,
    event_type: optionalString,
    edited: z.boolean().optional(),
    deleted: z.boolean().optional(),
    occurred_at: backendString,
    updated_at: optionalString,
});

export const activityListResult = z.object({
    object_type: z.enum(['requirement', 'task', 'mission', 'feedback', 'project', 'bug']),
    object_id: backendString,
    items: z.array(activityItem),
    next_cursor: optionalString,
    has_more: z.boolean(),
});

export const activityAttachmentURLResult = z.object({
    attachment_id: id,
    url: backendString,
});

// 需求与 Bug 上都带 iteration_id，但此前没有工具能把它翻译成人看得懂的迭代。
// 对标 Linear list_cycles。
export const iterationListResult = z.object({
    total: z.number().int(),
    iterations: z.array(z.object({
        id,
        version:z.string().optional(),
        name: backendString,
        display_name: optionalString,
        year: z.number().int(),
        sequence: z.number().int(),
        iteration_type: backendString,
        start_date: backendString,
        end_date: backendString,
        // REQ-3774 G-2：只在 include_phases=true 时有值。
        phases: z.array(z.object({
            key: z.string(),
            is_manual: z.boolean().optional(),
            start_date: optionalString,
            end_date: optionalString,
        })).optional(),
    })),
});

// 需求下的产物清单。刻意不含正文：产物正文可能很大，整份列表带正文会撑爆响应预算，
// 读正文走 codrive.artifact.get 或 context.search/read。
export const requirementArtifactsResult = z.object({
    requirement_id: backendString,
    total: z.number().int(),
    artifacts: z.array(z.object({
        id: backendString,
        // REQ-3774 A：可读编号 ART-123。回填完成前可能为空。
        no: optionalString,
        name: backendString,
        file_name: optionalString,
        artifact_type: optionalString,
        artifact_kind: optionalString,
        format: optionalString,
        mime_type: optionalString,
        size_bytes: z.number().optional(),
        work_item_id: optionalString,
        producer_name: optionalString,
        created_at: optionalString,
        updated_at: optionalString,
    })),
});

// 飞书新版文档块分页投影：结构 + 可读正文，不含样式树。
export const larkDocumentBlocksResult = z.object({
    document_id: backendString,
    blocks: z.array(z.object({
        block_id: backendString,
        parent_id: optionalString,
        children: z.array(z.string()).optional(),
        block_type: z.number().int(),
        text: optionalString,
    })),
    has_more: z.boolean(),
    page_token: optionalString,
});

// 飞书电子表格工作表列表投影。
export const larkSpreadsheetSheetsResult = z.object({
    spreadsheet_token: backendString,
    sheets: z.array(z.object({
        sheet_id: backendString,
        title: backendString,
        index: z.number().int(),
        hidden: z.boolean(),
        resource_type: optionalString,
        grid_properties: z.object({
            frozen_row_count: z.number().int(),
            frozen_column_count: z.number().int(),
            row_count: z.number().int(),
            column_count: z.number().int(),
        }).optional(),
    })),
    total: z.number().int(),
});

// 飞书电子表格单个范围单元格值投影。
export const larkSpreadsheetValuesResult = z.object({
    spreadsheet_token: backendString,
    revision: z.number().int(),
    value_range: z.object({
        major_dimension: optionalString,
        range: optionalString,
        revision: z.number().int(),
        values: z.array(z.array(z.unknown())),
    }),
});

const larkBitablePerson = z.object({
    id: optionalString,
    name: optionalString,
    en_name: optionalString,
    email: optionalString,
    avatar_url: optionalString,
});

// 飞书多维表格记录查询投影。
export const larkBitableRecordsResult = z.object({
    app_token: backendString,
    table_id: backendString,
    items: z.array(z.object({
        record_id: backendString,
        fields: z.record(z.unknown()),
        created_by: larkBitablePerson.optional(),
        created_time: z.number().int().optional(),
        last_modified_by: larkBitablePerson.optional(),
        last_modified_time: z.number().int().optional(),
    })),
    has_more: z.boolean(),
    page_token: optionalString,
    total: z.number().int(),
});

// 飞书知识库节点信息投影。
export const larkWikiNodeResult = z.object({
    token: backendString,
    node: z.object({
        space_id: backendString,
        node_token: backendString,
        obj_token: backendString,
        obj_type: backendString,
        parent_node_token: optionalString,
        node_type: optionalString,
        origin_node_token: optionalString,
        origin_space_id: optionalString,
        has_child: z.boolean(),
        title: optionalString,
        obj_create_time: optionalString,
        obj_edit_time: optionalString,
        node_create_time: optionalString,
        creator: optionalString,
        owner: optionalString,
    }),
});

export const commentListResult = z.object({
    items: z.array(z.object({
        id,
        entity_type: z.enum(['bug', 'requirement', 'project']),
        entity_id: id,
        parent_id: optionalString,
        content: z.string(),
        author_user_id: backendString,
        author_name: backendString,
        // 后端 nil slice 会序列化成 null；没有 @ 人的评论是常态，不能因此判定整份响应非法。
        mentioned_user_ids: z.array(id).nullish().transform((value) => value ?? []),
        reply_count: z.number().int(),
        created_at: backendString,
    })),
    total: z.number().int(),
    page: z.number().int(),
    page_size: z.number().int(),
});

export const bugRemindCandidatesResult = z.object({
    items: z.array(z.object({
        bug_id: id,
        bug_no: z.string(),
        title: z.string(),
        severity: backendString,
        severity_label: z.string(),
        status: backendString,
        status_label: z.string(),
        assignees: z.array(z.object({
            userId: id,
            userName: z.string(),
            avatarUrl: optionalString,
        })),
        created_at: backendString,
    })),
    total: z.number().int().nonnegative(),
});

export const enumListResult = z.object({
    fields: z.array(z.object({
        field_key: z.string(),
        items: z.array(z.object({
            item_key: id,
            cn_value: z.string(),
            en_value: z.string(),
            // F13：「推不出就取 is_default=true 的那项」——system_prompt 要求模型这么做，
            // 但后端此前没把这个标志投影出来，规则在工具层无法执行。
            // optional：滚动发布期间旧后端不带该字段时不应判为契约违例。
            is_default: z.boolean().optional(),
        })),
    })),
    // REQ-3774 G-2：只在 keys 含 "tags" 时有值。标签按空间维护，不在枚举表里，
    // 因此单独一栏——混进 fields 会让 item_key/cn_value 这些字段名说谎。
    tags: z.array(z.object({ code: z.string(), name: z.string(), kind: optionalString })).optional(),
});

// ===== 用例管理（§8）=====
// 四个 case 工具的返回契约。backend 这组端点返回的是业务 DTO（不是写信封），
// Go 侧无 omitempty 的 slice/map 字段在空值时序列化为 null，因此一律 .nullable()，
// 设成必需数组会把一次如实的空结果判成契约违例。

/** 集合头（codrive.case_set.save 的 set 与 case_set.get 的 set 同一形状，字段逐一同名）。 */
export const caseSetItem = z.object({
    doc_key: optionalString,
    markdown_format: optionalString,
    markdown_version: z.number().int().optional(),
    id,
    space_id: z.string(),
    business_id: z.string(),
    module_id: z.string(),
    catalog_type: z.string(),
    requirement_id: optionalString,
    name: z.string(),
    owner_id: optionalString,
    status: backendString,
    effective_review_status: backendString,
    active_case_count: z.number().int(),
    approved_effective_count: z.number().int(),
    head_version: z.number().int(),
    commit_seq: z.number().int(),
    last_published_commit_seq: z.number().int(),
    has_unpublished_changes: z.boolean(),
    blocking_op: optionalString,
    version: z.number().int(),
    created_by: optionalString,
    updated_at: backendString,
});

export const caseSetSaveResult = z.object({
    request_id: z.string(),
    status: z.enum(['DONE', 'PROPOSAL_PENDING', 'DRY_RUN_OK', 'DRY_RUN_REJECTED']),
    // DONE 时带集合头；提案/dry_run 不带。
    set: caseSetItem.optional(),
    summary: z.object({
        // path 为 null 表示集合根层（后端对根层不建分组节点）。
        groups: z.array(z.object({
            path: z.array(z.string()).nullable(),
            case_count: z.number().int(),
        })).nullable().optional(),
        case_count: z.number().int(),
        display_no: z.record(z.number()).nullable(),
        incomplete: z.array(z.string()).nullable(),
        pending_tags: z.record(z.array(z.string())).nullable().optional(),
        normalized: z.array(z.string()).nullable().optional(),
        mindmap_url: z.string(),
    }).optional(),
    proposal_id: optionalString,
    // dry_run 校验报告：字段/标签违规清单，形状由后端 casefield 包定义，这里原样透传。
    violations: z.unknown().optional(),
});

export const caseSetGetResult = z.object({
    set: caseSetItem,
    view: z.enum(['working', 'published']),
    version: z.number().int(),
    groups: z.array(z.object({
        id: z.string(),
        parent_id: optionalString,
        name: z.string(),
        description: optionalString,
        sort_key: z.string(),
    })).nullable(),
    cases: z.array(z.object({
        id: z.string(),
        group_id: optionalString,
        display_no: z.number().int(),
        data: z.object({
            title: z.string(),
            precondition: z.string(),
            test_object: z.string(),
            test_type: z.string(),
            level: z.string(),
            steps: z.array(z.object({
                sid: z.string(),
                step: z.string(),
                expected: z.string(),
            })).nullable(),
            custom_fields: z.record(z.string()).nullable(),
            tags: z.array(z.string()).nullable(),
        }),
        lifecycle: z.string(),
        review_state: z.string(),
        effective_review_state: z.string(),
        case_version: z.number().int(),
        content_hash: z.string(),
        hash_version: z.number().int(),
        sort_key: z.string(),
        external_source: optionalString,
        external_id: optionalString,
    })).nullable(),
    next_cursor: optionalString,
    truncated: z.boolean().optional(),
});

export const caseWriteRequestGetResult = z.object({
    request_id: z.string(),
    status: z.string(),
    // target/result 是写入时登记的原始 JSON（成功时 result 即当时的 save 响应），原样透传。
    target: z.unknown().optional(),
    result: z.unknown().optional(),
    created_at: z.string(),
    updated_at: z.string(),
});

export const caseFieldRuleListResult = z.object({
    business_id: z.string(),
    unknown_tag_policy: z.string(),
    fields: z.array(z.object({
        id: z.string(),
        business_id: z.string(),
        field_key: z.string(),
        field_type: z.string(),
        required: z.boolean(),
        options: z.array(z.string()).nullable(),
        default_value: optionalString,
        disabled: z.boolean(),
        fill_guide: optionalString,
        version: z.number().int(),
    })).nullable(),
    tags: z.array(z.object({
        id: z.string(),
        business_id: z.string(),
        name: z.string(),
        status: z.string(),
        merged_into: optionalString,
        version: z.number().int(),
    })).nullable(),
    template: z.record(z.string()),
    max_cases_per_set: z.number().int(),
});

/** 校验固定结构；公共字段投影由 /api/agent/* 后端统一负责。 */
export function toBackendReadToolResult<TSchema extends ZodTypeAny>(
    schema: TSchema,
    value: unknown,
    tool = 'unknown',
    matchesRequest?: (result: z.infer<TSchema>) => boolean,
): McpToolResult {
    const parsed = schema.safeParse(value);
    const correlated = parsed.success && (!matchesRequest || matchesRequest(parsed.data));
    if (!parsed.success) {
        try {
            contractLogger.warn(formatContractViolation('read_result', tool, parsed.error.issues));
        } catch {
            // Contract diagnostics must never change the public MCP result.
        }
    } else if (!correlated) {
        try {
            contractLogger.warn(`read_result target mismatch tool=${tool}`);
        } catch {}
    }
    if (parsed.success && correlated) return toToolResult(succeeded(value));
    const cause = parsed.success
        ? new Error(`backend result does not match the request for ${tool}`)
        : parsed.error;
    return toToolResult(internalFailure(cause));
}

// Task-management Mission public response; independent of execution tasks.
const missionResultVersionSchema = z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER);
const missionAcceptanceResultSchema = z.enum(['passed', 'conditional_passed', 'failed', 'not_required']).nullable();
const missionAcceptanceSchema = z.object({
    requirementId: z.string().min(1), role: z.enum(['owner', 'leader']), reviewerId: z.string().min(1),
    explanation: z.string().optional(),
    assignmentState: z.enum(['assigned', 'pending_pmo']), result: missionAcceptanceResultSchema, resultVersion: missionResultVersionSchema,
    canSubmitAcceptance: z.boolean(), canComplete: z.boolean(), canManage: z.boolean(),
    canEditMetadata: z.boolean(), canManageDocuments: z.boolean(),
}).strict();
export const missionGetResult = z.object({
    id: z.string().uuid(), missionNo: z.string(), title: z.string(), status: z.enum(['pending', 'in_progress', 'completed', 'canceled']),
    taskType: z.enum(['normal', 'acceptance']), acceptanceResult: missionAcceptanceResultSchema,
    spaceId: z.string().optional(), description: z.string().optional(), priority: z.string().optional(),
    assigneeUserId: z.string().optional(), plannedStartAt: z.string().nullable().optional(), plannedEndAt: z.string().nullable().optional(),
    acceptance: missionAcceptanceSchema.optional(),
}).strict().superRefine((value, ctx) => {
    if (value.taskType === 'acceptance' && (!value.acceptance || value.acceptance.result !== value.acceptanceResult)) {
        ctx.addIssue({code: z.ZodIssueCode.custom, message: 'acceptance result and capabilities must be consistent'});
    }
    if (value.taskType === 'normal' && (value.acceptance !== undefined || value.acceptanceResult !== null)) {
        ctx.addIssue({code: z.ZodIssueCode.custom, message: 'normal Mission has no acceptance result or capabilities'});
    }
});
