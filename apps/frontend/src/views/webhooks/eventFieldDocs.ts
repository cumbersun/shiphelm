/**
 * 事件字段字典：每一类对象推过来的 JSON 里，各个字段到底是什么。
 *
 * 为什么要有这份东西：之前事件详情抽屉里给的是一段"结构示意"，末尾写着
 * 「具体字段随对象而变」——等于告诉消费者"自己去猜"。接收方要写代码解析，
 * 猜不起。这里按对象类型逐个字段给中文名、含义和取值范围。
 *
 * 内容来源：2026-09-15 把 36 个可订阅事件各取一条 test 库里的**真实 outbox 行**，
 * 走与生产完全相同的增强与组包链路发到自建接收端，把收到的 JSON 逐字段汇总而来。
 * 字段名不是编的；样例值做了脱敏（UUID 截断）。
 *
 * 维护约定：新增事件类型时，`OBJECT_TYPE_BY_EVENT` 与 `FIELD_DOCS` 都要补，
 * 守卫测试 eventFieldDocs.test.ts 会断言 37 条事件每条都能查到字典。
 */

export interface FieldDoc {
    /** JSON 里的字段名 */
    name: string;
    /** 中文名 */
    label: string;
    /** 含义、取值范围、什么时候可能没有 */
    desc: string;
}

export interface EnumValueDoc {
    value: string;
    label: string;
}

export interface ObjectTypeDoc {
    /** 信封 object.type 的值 */
    objectType: string;
    /** 中文名 */
    objectLabel: string;
    /** 这类对象一句话是什么 */
    summary: string;
    /** object 块里这类对象实际会有哪些字段（信封里统一的那块） */
    objectFields: FieldDoc[];
    /** scope 块里这类对象会出现的键 */
    scopeFields: FieldDoc[];
    /** payload 里值得说明的关键字段（payload 是快照原样透传，这里只列稳定且有用的） */
    payloadFields: FieldDoc[];
    /** links 块里会出现的键 */
    linkFields: FieldDoc[];
    /** object.status 的取值（有中文标签的才列） */
    statuses?: EnumValueDoc[];
    /** 这类对象的事件会不会带 changes */
    changesNote: string;
}

/** 事件 → 对象类型。注意评论/关联/资料关联三类的对象不是需求或 Bug 本身。 */
export const OBJECT_TYPE_BY_EVENT: Record<string, string> = {
    'space.created': 'space',
    'space.updated': 'space',
    'space.deleted': 'space',
    'business.created': 'business',
    'business.updated': 'business',
    'business.deleted': 'business',
    'project.created': 'project',
    'project.updated': 'project',
    'project.members_changed': 'project',
    'project.deleted': 'project',
    'requirement.created': 'requirement',
    'requirement.updated': 'requirement',
    'requirement.status_changed': 'requirement',
    'requirement.type_changed': 'requirement',
    'requirement.deleted': 'requirement',
    'requirement.comment_changed': 'comment',
    'bug.comment_changed': 'comment',
    'requirement.relation_changed': 'requirement_relation',
    'requirement.material_link_changed': 'material_link',
    'bug.created': 'bug',
    'bug.updated': 'bug',
    'bug.status_changed': 'bug',
    'bug.deleted': 'bug',
    'node.created': 'node',
    'node.updated': 'node',
    'node.status_changed': 'node',
    'node.deleted': 'node',
    'task.created': 'task',
    'task.status_changed': 'task',
    'task.completed': 'task',
    'work_item.created': 'work_item',
    'work_item.updated': 'work_item',
    'work_item.status_changed': 'work_item',
    'work_item.deleted': 'work_item',
    'artifact.created': 'artifact',
    'artifact.updated': 'artifact',
    'artifact.deleted': 'artifact',
};

/** 信封顶层字段：所有事件都一样，与对象类型无关。 */
export const ENVELOPE_FIELDS: FieldDoc[] = [
    { name: 'eventId', label: '事件 ID', desc: 'UUID，每条事件唯一。同一事件可能因网络重试被投递多次，请以此字段做幂等。' },
    { name: 'eventType', label: '事件类型', desc: '事件的机器名，形如 bug.status_changed，即本页所述事件。可据此在代码中分流。' },
    { name: 'occurredAt', label: '发生时间', desc: 'RFC3339 格式的 UTC 时间，形如 2026-09-15T02:03:04Z。为事件发生时间，而非投递时间。' },
    { name: 'source', label: '来源', desc: '{ provider: "codrive", environment: "prod" | "pre" | "test", version: "1" }。可通过 environment 区分推送来源环境。' },
    { name: 'actor', label: '操作人', desc: '{ type: "user", id, name }，即触发该事件的操作人。系统自动触发时 name 可能为空。' },
    { name: 'scope', label: '归属范围', desc: '对象所属的空间 / 项目 / 需求，键随对象类型而异，见下方「归属范围」。' },
    { name: 'object', label: '对象', desc: '规范化的对象标识，各对象类型字段统一，建议优先使用，无需按类型分支处理。' },
    { name: 'changes', label: '变更明细', desc: '变更了哪些字段及其前后取值。仅部分事件携带，见下方「变更明细」。' },
    { name: 'change_lines', label: '变更摘要', desc: '由 changes 渲染而成的可读字符串数组，形如 ["状态：重新打开 → 已挂起"]，状态固定为第一行。适用于直接展示。' },
    { name: 'links', label: '关联对象', desc: '与该对象相关的其它对象，结构为 { 键: { id, type, url } }。键随对象类型而异。' },
    { name: 'payload', label: '对象快照', desc: '事件发生时对象的完整快照，原样透传；字段随对象类型而异，也会随平台演进增删。取值请做缺失容错。' },
];

const SPACE_ID: FieldDoc = { name: 'spaceId', label: '空间 ID', desc: 'UUID，形如 6c6c376f-d0c1-49e3-a708-64c7b11f43fc。空间为最外层容器（如「试用空间」）。' };
const PROJECT_ID: FieldDoc = { name: 'projectId', label: '项目 ID', desc: 'UUID，需求所属的项目；需求未关联项目时可能为空串或缺失。' };
const REQUIREMENT_ID: FieldDoc = { name: 'requirementId', label: '需求 ID', desc: 'UUID。对应一条 REQ-xxxx 需求。' };
const BUSINESS_IDS: FieldDoc = { name: 'businessId / businessIds / businessLineId / leadBusinessId', label: '业务线 ID', desc: 'UUID 或 UUID 数组。businessIds 是全部关联业务线，leadBusinessId 是主导业务线。未设置时为空串或空数组。' };

const REQUIREMENT_STATUSES: EnumValueDoc[] = [
    { value: 'in_progress', label: '进行中' },
    { value: 'completed', label: '已完成' },
    { value: 'terminated', label: '已终止' },
];

const BUG_STATUSES: EnumValueDoc[] = [
    { value: 'new', label: '新建' },
    { value: 'handling', label: '处理中' },
    { value: 'resolved', label: '已解决' },
    { value: 'closed', label: '已关闭' },
    { value: 'reopened', label: '重新打开' },
    { value: 'suspended', label: '已挂起' },
];

const NODE_STATUSES: EnumValueDoc[] = [
    { value: 'pending', label: '待开始' },
    { value: 'active / in_progress', label: '进行中' },
    { value: 'blocked', label: '阻塞中' },
    { value: 'done / completed', label: '已完成' },
    { value: 'skipped', label: '已跳过' },
    { value: 'terminated', label: '已终止' },
];

const WORK_ITEM_STATUSES: EnumValueDoc[] = [
    { value: 'pending / todo', label: '待开始' },
    { value: 'in_progress / running', label: '进行中' },
    { value: 'pending_review', label: '待评审' },
    { value: 'blocked', label: '阻塞中' },
    { value: 'completed / done', label: '已完成' },
    { value: 'skipped', label: '已跳过' },
    { value: 'cancelled / terminated', label: '已取消' },
    { value: 'failed', label: '执行失败' },
];

/** object 块的通用字段说明；各类型按实际有没有挑着用。 */
function objectFields(options: { no?: string; title: string; status: string; url?: string; parent?: boolean }): FieldDoc[] {
    const list: FieldDoc[] = [
        { name: 'object.type', label: '对象类型', desc: '固定值，见本节标题旁标注的机器名。' },
        { name: 'object.id', label: '对象 ID', desc: 'UUID，该对象的主键。' },
    ];
    if (options.no) list.push({ name: 'object.no', label: '可读编号', desc: options.no });
    list.push({ name: 'object.title', label: '标题', desc: options.title });
    list.push({ name: 'object.status', label: '状态', desc: options.status });
    list.push({ name: 'object.status_label', label: '状态中文', desc: '平台枚举对应的中文标签；平台无法识别该状态值时不提供此字段（status 原样保留）。' });
    if (options.url) list.push({ name: 'object.url', label: '详情页链接', desc: options.url });
    if (options.parent) {
        list.push({ name: 'object.parent', label: '所属主对象', desc: '{ type, id, no, title }。附属对象（评论、关联关系）本身没有编号与标题，此字段给出其所属的需求或 Bug。' });
    }
    return list;
}

const CHANGES_YES = '携带 changes：updated / status_changed / members_changed / completed 类事件携带，且须能查到该对象的上一条快照（对象的首条事件不携带）。';

export const FIELD_DOCS: Record<string, ObjectTypeDoc> = {
    space: {
        objectType: 'space',
        objectLabel: '空间',
        summary: '最外层容器，其下包含项目、需求与 Bug。',
        objectFields: objectFields({
            title: '空间名，如「试用空间」。',
            status: 'ACTIVE（启用）/ INACTIVE（停用）；删除事件里是 deleted。注意空间没有在平台枚举里登记，除 deleted 外不会有 status_label。',
        }),
        scopeFields: [SPACE_ID],
        payloadFields: [
            { name: 'name / title', label: '空间名', desc: '两个字段取值相同。' },
            { name: 'description', label: '描述', desc: '可能为空串。' },
            { name: 'spaceAdmins', label: '空间管理员', desc: '数组，元素含 id / name / avatarUrl。' },
            { name: 'isDefault', label: '是否默认空间', desc: 'true / false。' },
            { name: 'createdBy / createdByName', label: '创建人', desc: '用户 UUID 与姓名。' },
            { name: 'createdAt / updatedAt', label: '创建/更新时间', desc: '秒级 Unix 时间戳（整数），不是字符串。' },
        ],
        linkFields: [],
        changesNote: `${CHANGES_YES} 空间更新的常见变更字段：名称、描述、状态。`,
    },

    business: {
        objectType: 'business',
        objectLabel: '业务线',
        summary: '空间下的业务条线，支持二级；需求归属于业务线。',
        objectFields: objectFields({
            title: '业务线名。',
            status: 'ACTIVE / INACTIVE；删除事件里是 deleted。同样没有在平台枚举里登记。',
        }),
        scopeFields: [SPACE_ID],
        payloadFields: [
            { name: 'name / businessName / title', label: '业务线名', desc: '三个字段取值相同。' },
            { name: 'parentBusinessId / parentBusinessName', label: '上级业务线', desc: '仅二级业务线有值；一级业务线为空。' },
            { name: 'hasChildren / children', label: '下级业务线', desc: '是否存在子级，以及子级列表。' },
            { name: 'spaceId / spaceName', label: '所属空间', desc: 'UUID 与空间名。' },
            { name: 'iterationMode', label: '迭代模式', desc: 'none 表示不启用迭代。' },
            { name: 'createdAt / updatedAt', label: '创建/更新时间', desc: '秒级 Unix 时间戳。' },
        ],
        linkFields: [],
        changesNote: `${CHANGES_YES} 常见变更字段：名称、描述、状态。`,
    },

    project: {
        objectType: 'project',
        objectLabel: '项目',
        summary: '需求的容器，包含负责人、计划交付时间与成员。',
        objectFields: objectFields({
            no: '形如 PRJ-0827。',
            title: '项目名。',
            status: '项目状态在库里有多种历史写法（approved / planning / executing / pending_approval / pending_closure 等），平台枚举尚未统一，因此不提供中文标签，原样给出。如需展示请自行映射。',
            url: '项目详情页地址，形如 https://…/project-space/projects/{id}?spaceId=…',
        }),
        scopeFields: [SPACE_ID, PROJECT_ID, BUSINESS_IDS],
        payloadFields: [
            { name: 'name / title', label: '项目名', desc: '两个字段取值相同。' },
            { name: 'projectNo / projectKey', label: '编号 / 项目键', desc: '形如 PRJ-0827 与 RINA-74C5AE 的短键。' },
            { name: 'owner / ownerUserId / ownerName', label: '负责人', desc: 'owner 为对象，另两个字段为扁平的 UUID 与姓名。' },
            { name: 'members', label: '成员', desc: '数组，元素含 memberType（OWNER 等）、roleId、用户信息。成员变更事件即依据此字段比对。' },
            { name: 'plannedDeliveryDate / plannedClosedDate / startDate / endDate', label: '计划时间', desc: '日期；未设置时为 null。' },
            { name: 'projectType / projectSource / fiscalQuarter', label: '项目类型 / 来源 / 财季', desc: '如 evolution、2026 Q3。' },
            { name: 'description', label: '描述', desc: '富文本 HTML 字符串。' },
        ],
        linkFields: [],
        changesNote: `${CHANGES_YES} project.members_changed 的 changes 中成员按角色分组，键形如 members.PMO，提供 added / removed。`,
    },

    requirement: {
        objectType: 'requirement',
        objectLabel: '需求',
        summary: '一条 REQ-xxxx 需求，为流程节点、工作项、产物的根对象。',
        objectFields: objectFields({
            no: '形如 REQ-3145。',
            title: '需求名称（payload 里叫 name）。',
            status: '见下方状态取值表。',
            url: '需求详情页地址，形如 https://…/project-space/requirements/{id}?spaceId=…',
        }),
        statuses: REQUIREMENT_STATUSES,
        scopeFields: [SPACE_ID, PROJECT_ID, REQUIREMENT_ID, BUSINESS_IDS],
        payloadFields: [
            { name: 'name', label: '需求名称', desc: '需求使用 name 而非 title（工作项 / 任务使用 title）。信封中的 object.title 已做统一，建议直接使用。' },
            { name: 'requirementNo', label: '需求编号', desc: 'REQ-3145。' },
            { name: 'priority', label: '优先级', desc: 'P0 / P1 / P2 / P3，P0 最高。' },
            { name: 'creatorId / creatorName / createdById / createdByName', label: '创建人', desc: '四个字段同源，为 UUID 与姓名。' },
            { name: 'pmUserId / ownerUserId / ownerName', label: '负责人', desc: '未指派时为 null 或空串。' },
            { name: 'members', label: '成员', desc: '数组，按模板角色（PD / Dev / QC 等）分组，元素含 roleId 与用户信息。' },
            { name: 'currentPhaseCode / currentVisibleNodeId', label: '当前阶段 / 当前节点', desc: '如 START、DESIGN；结合 phases、cards 可还原流程位置。' },
            { name: 'expectedGoLive', label: '预计上线', desc: '日期，未设置时为 null。' },
            { name: 'isUrgent', label: '是否紧急', desc: 'true / false。' },
            { name: 'templateId / templateName', label: '流程模板', desc: '决定该需求包含哪些阶段与节点。' },
            { name: 'description', label: '描述', desc: '富文本 HTML，可能较长。changes 中仅标记已修改及字数增减，不包含正文。' },
            { name: 'createdAt / updatedAt / proposedAt', label: '时间', desc: '秒级 Unix 时间戳。' },
        ],
        linkFields: [],
        changesNote: `${CHANGES_YES} requirement.deleted / created 不携带。`,
    },

    bug: {
        objectType: 'bug',
        objectLabel: 'Bug',
        summary: '一条 BUG-xxxx 缺陷单。',
        objectFields: objectFields({
            no: '形如 BUG-1198。',
            title: 'Bug 标题。',
            status: '见下方状态取值表。',
            url: 'Bug 详情页地址，形如 https://…/project-space/bugs/{id}?spaceId=…',
        }),
        statuses: BUG_STATUSES,
        scopeFields: [SPACE_ID, { name: 'bugId', label: 'Bug ID', desc: 'UUID，与 object.id 相同。' }, REQUIREMENT_ID, BUSINESS_IDS, { name: 'primaryBusinessId', label: '主导业务线 ID', desc: 'UUID。' }],
        payloadFields: [
            { name: 'title', label: 'Bug 标题', desc: 'Bug 使用 title（需求使用 name）。' },
            { name: 'bugNo', label: 'Bug 编号', desc: 'BUG-1198。' },
            { name: 'severity', label: '严重级别', desc: 'blocker / critical / major / minor / trivial，默认 major。页面上 Bug 的「优先级 P0/P1/P2」即对应此字段。' },
            { name: 'bugType', label: '缺陷类型', desc: 'functional（功能）/ ui（界面）/ feature_missing（功能缺失）/ config（配置环境）。' },
            { name: 'clientType', label: '所属端', desc: 'fe / be / ios / android / h5 / web，可能是数组。' },
            { name: 'discoveryMethod', label: '发现方式', desc: 'qc_test（测试发现）/ user_report（用户反馈）/ prod_patrol（线上巡检）/ code_review。' },
            { name: 'discoveryPhase', label: '发现阶段', desc: 'test / prod / staging / regress / smoke。' },
            { name: 'reproducible', label: '是否必现', desc: 'consistent（必现）/ occasional（偶现）。' },
            { name: 'assigneeUserId / assigneeName', label: '经办人', desc: '当前负责处理的人。' },
            { name: 'creatorId / creatorName', label: '创建人', desc: '录入该 Bug 的人。' },
            { name: 'discovererId / discovererName', label: '发现人', desc: '页面上「创建人」一栏显示的即为此字段。' },
            { name: 'watchers', label: '关注人', desc: '数组，元素含 id / name / avatarUrl；无关注人时为 null。' },
            { name: 'description / expectedResult / actualResult', label: '描述 / 预期结果 / 实际结果', desc: '富文本 HTML。changes 中仅标记已修改及字数增减。' },
            { name: 'requirementId', label: '关联需求', desc: '未关联需求时为 null。' },
        ],
        linkFields: [
            { name: 'links.bug', label: 'Bug 本身', desc: '{ id, type: "bug", url }。' },
            { name: 'links.requirement', label: '关联需求', desc: '仅关联了需求时存在。' },
        ],
        changesNote: `${CHANGES_YES} bug.updated 的常见变更字段：描述、经办人、关注人、严重级别、所属端。`,
    },

    comment: {
        objectType: 'comment',
        objectLabel: '评论',
        summary: '需求或 Bug 动态区中的一条评论（含回复）。注意对象为评论本身，而非需求或 Bug。',
        objectFields: objectFields({
            no: '评论本身没有编号，此处回填所属需求或 Bug 的编号（REQ-xxxx / BUG-xxxx），便于识别其归属。',
            title: '同样回填自所属需求或 Bug 的标题。',
            status: 'active（正常）/ deleted（评论已删除）。注意：此处的 deleted 指评论本身被删除，而非需求或 Bug。',
            url: '指向所属需求或 Bug 的详情页（Bug 下的评论指向 Bug 页）。',
            parent: true,
        }),
        scopeFields: [SPACE_ID, PROJECT_ID, REQUIREMENT_ID, { name: 'bugId', label: 'Bug ID', desc: '仅 Bug 下的评论存在。' }, { name: 'commentId', label: '评论 ID', desc: 'UUID，与 object.id 相同。' }, { name: 'entityType / entityId', label: '挂载对象', desc: 'entityType 为 requirement 或 bug，entityId 为对应的 UUID。判断评论归属可直接使用此字段。' }],
        payloadFields: [
            { name: 'action', label: '动作', desc: 'created（新增）/ updated（编辑）/ deleted（删除）。change_lines 中的「评论：新增 / 修改 / 删除」即依据此字段。' },
            { name: 'body', label: '评论正文', desc: '纯文本或富文本。' },
            { name: 'authorUserId / authorName', label: '评论作者', desc: '评论的作者。' },
            { name: 'actorUserId / actorName', label: '操作人', desc: '触发本次变更的人；编辑或删除他人评论时与作者不同。' },
            { name: 'parentId', label: '父评论 ID', desc: '仅回复类评论有值，指向被回复的评论。' },
            { name: 'mentionedUserIds', label: '被 @ 的人', desc: 'UUID 数组。' },
            { name: 'entityType / entityId / ticketId', label: '挂载对象', desc: '与 scope 中的同名字段一致。' },
        ],
        linkFields: [
            { name: 'links.requirement / links.bug', label: '所属对象', desc: '评论所属的需求或 Bug。' },
            { name: 'links.parentComment', label: '父评论', desc: '仅回复类评论存在。' },
        ],
        changesNote: '不携带 changes（评论不存在字段前后对比），但 change_lines 会提供一行摘要，形如「评论：新增「内容前 40 字…」」。',
    },

    requirement_relation: {
        objectType: 'requirement_relation',
        objectLabel: '需求关联关系',
        summary: '两条需求之间的一条关系（替代、依赖、父子等）。对象为该关系本身，而非需求。',
        objectFields: objectFields({
            no: '关系本身没有编号，此处回填主需求的 REQ-xxxx。',
            title: '回填自主需求的标题。',
            status: 'active（关系存在）/ deleted（关系被解除）。',
            url: '指向主需求详情页。',
            parent: true,
        }),
        scopeFields: [SPACE_ID, PROJECT_ID, REQUIREMENT_ID, { name: 'relatedRequirementId', label: '对端需求 ID', desc: '关系另一端的需求。' }, { name: 'relationId', label: '关系 ID', desc: '形如 {对端需求id}:{本需求id}:{关系类型}。' }],
        payloadFields: [
            { name: 'relationType', label: '关系类型', desc: 'replaces（替代）/ depends_on（依赖）/ blocks（阻塞）/ related（关联）/ duplicates（重复）/ parent / child。' },
            { name: 'requirementId / relatedRequirementId', label: '两端需求', desc: '本需求与对端需求的 UUID。' },
            { name: 'status', label: '状态', desc: 'active 表示已建立，deleted 表示已解除。' },
        ],
        linkFields: [
            { name: 'links.requirement', label: '本需求', desc: '{ id, type: "ticket", url }。' },
            { name: 'links.relatedRequirement', label: '对端需求', desc: '关系的另一端。' },
        ],
        changesNote: '不携带 changes，但 change_lines 会提供一行摘要，形如「关联关系：已建立（替代）」「关联关系：已解除（依赖）」。',
    },

    material_link: {
        objectType: 'material_link',
        objectLabel: '需求关联资料',
        summary: '需求与外部资料（Wiki、文档）的一条关联。',
        objectFields: [
            { name: 'object.type', label: '对象类型', desc: '固定 material_link。' },
            { name: 'object.id', label: '关联 ID', desc: 'UUID。' },
            { name: 'object.status', label: '状态', desc: 'active（已建立）/ deleted（已解除）。' },
        ],
        scopeFields: [],
        payloadFields: [
            { name: 'status', label: '状态', desc: 'active / deleted。' },
        ],
        linkFields: [],
        changesNote: '不携带 changes；change_lines 提供一行「素材关联：已建立 / 已解除」。此类事件的上游快照仅包含 status 一个字段，无编号、标题与 links，因此无法得知具体是哪条需求的哪份资料，属事件源限制。近 30 天全平台仅 11 条，订阅前请知悉。',
    },

    node: {
        objectType: 'node',
        objectLabel: '流程节点',
        summary: '需求流程里的一个阶段节点，如「UI设计」「代码实现与审查」。',
        objectFields: objectFields({
            title: '节点名（payload 里 name 与 title 同值）。',
            status: '见下方状态取值表。',
            url: '指向所属需求的详情页（节点没有独立页面）。',
        }),
        statuses: NODE_STATUSES,
        scopeFields: [SPACE_ID, PROJECT_ID, REQUIREMENT_ID, { name: 'nodeId', label: '节点 ID', desc: 'UUID，与 object.id 相同。' }, BUSINESS_IDS],
        payloadFields: [
            { name: 'name / title', label: '节点名', desc: '两个字段取值相同。' },
            { name: 'nodeCode', label: '节点编码', desc: '如 design_1、start_1，由模板定义，同一模板内稳定，适合用于判断所处阶段。' },
            { name: 'nodeType', label: '节点类型', desc: '如 WORKFLOW_CARD。' },
            { name: 'requirementId / requirementTitle', label: '所属需求', desc: '节点所属的需求。' },
            { name: 'assigneeUserId / assigneeName', label: '负责人', desc: '未指派时为 null 或空串。' },
            { name: 'priority', label: '优先级', desc: 'P0–P3。注意部分节点事件的快照不含此键，此时不会产生优先级变更。' },
            { name: 'plannedStartAt / plannedEndAt / startedAt / completedAt', label: '排期与实际时间', desc: '未设置时为 null。' },
            { name: 'estimateDays', label: '预估天数', desc: '数字或 null。' },
            { name: 'canSkip', label: '是否可跳过', desc: 'true / false。' },
            { name: 'createdAt / updatedAt', label: '时间', desc: '节点使用 RFC3339 字符串（不同于需求 / Bug 的秒级时间戳）。' },
        ],
        linkFields: [],
        changesNote: `${CHANGES_YES} node.status_changed 的 changes.status 附 from / to 与中文标签。`,
    },

    work_item: {
        objectType: 'work_item',
        objectLabel: '工作项',
        summary: '节点下分配给具体人员的工作单元，是排期与工时的落点。',
        objectFields: objectFields({
            title: '工作项标题，如「需求信息审查」。',
            status: '见下方状态取值表。',
            url: '指向所属需求的详情页。',
        }),
        statuses: WORK_ITEM_STATUSES,
        scopeFields: [SPACE_ID, PROJECT_ID, REQUIREMENT_ID, { name: 'nodeId', label: '所属节点 ID', desc: 'UUID。' }, { name: 'workItemId', label: '工作项 ID', desc: 'UUID，与 object.id 相同。' }, BUSINESS_IDS],
        payloadFields: [
            { name: 'title', label: '标题', desc: '工作项使用 title。' },
            { name: 'workItemType', label: '类型', desc: '如 review（系统审查任务）、普通工作项。' },
            { name: 'assigneeUserId / assigneeName', label: '经办人', desc: '工作项的负责人。' },
            { name: 'requirementId / requirementTitle / requirementNodeId', label: '归属', desc: '所属的需求与节点。' },
            { name: 'plannedStartAt / plannedEndAt', label: '计划开始 / 结束', desc: '排期。注意格式不统一：同一对象的两条快照可能一条为 RFC3339 字符串、一条为秒级时间戳；平台在 changes 中已统一为年月日，自行解析 payload 时须兼容两种格式。' },
            { name: 'estimateDays', label: '预估天数', desc: '数字或 null。' },
            { name: 'startedAt / completedAt', label: '实际开始 / 完成', desc: '未发生时为 null。' },
        ],
        linkFields: [
            { name: 'links.requirement / links.node / links.workItem', label: '归属对象', desc: '所属需求、节点，以及工作项自身。' },
        ],
        changesNote: `${CHANGES_YES} work_item.updated 的常见变更字段：排期（计划开始 / 结束）、经办人、预估天数。`,
    },

    task: {
        objectType: 'task',
        objectLabel: '任务',
        summary: '工作项下由技能或 Agent 执行的一次作业。',
        objectFields: objectFields({
            no: '形如 TASK-20260915-d31379。',
            title: '任务名。',
            status: '见下方状态取值表（与工作项同一套）。',
            url: '指向所属需求的详情页；任务未直接挂需求时沿工作项归属链推出。',
        }),
        statuses: WORK_ITEM_STATUSES,
        scopeFields: [SPACE_ID, PROJECT_ID, REQUIREMENT_ID, { name: 'nodeId', label: '所属节点 ID', desc: 'UUID，可能为空。' }, { name: 'workItemId', label: '所属工作项 ID', desc: 'UUID。' }, { name: 'taskId', label: '任务 ID', desc: 'UUID，与 object.id 相同。' }],
        payloadFields: [
            { name: 'name / title / taskNo', label: '任务名 / 编号', desc: '三者通常取值相同。' },
            { name: 'taskType', label: '任务类型', desc: '如 EXECUTE_SKILL（执行技能）。' },
            { name: 'triggerSource / triggeredByUserId', label: '触发来源', desc: 'USER（人工触发）或系统；以及触发人 UUID。' },
            { name: 'skillId / skillKey / skillName / skills', label: '技能', desc: '本次执行使用的技能。' },
            { name: 'agentId / agentIds', label: 'Agent', desc: '执行本次任务的 Agent。' },
            { name: 'assigneeUserId / assigneeName', label: '经办人', desc: '任务的负责人。' },
            { name: 'resultSummary', label: '结果摘要', desc: '执行产出的摘要文本。changes 中仅标记已修改及字数增减。' },
            { name: 'statusNote / errorMessage', label: '状态说明 / 错误信息', desc: '失败时可查看这两个字段。' },
            { name: 'artifactIds', label: '产出物', desc: '本次执行产出的产物 ID 数组。' },
            { name: 'startedAt / finishedAt / completedAt / failedAt', label: '时间点', desc: '未发生时为 null。' },
        ],
        linkFields: [
            { name: 'links.task / links.workItem / links.node / links.requirement', label: '归属链', desc: '任务自身及其所属的工作项、节点、需求。task.created 的 scope 中可能没有 requirementId，此时可通过 links.workItem 追溯。' },
        ],
        changesNote: `${CHANGES_YES} task.completed 的常见变更字段：状态、结果摘要。`,
    },

    artifact: {
        objectType: 'artifact',
        objectLabel: '产物',
        summary: '归属于需求 / 节点 / 任务的文件，如方案稿、PRD、测试报告。',
        objectFields: objectFields({
            title: '产物标题。',
            status: 'ACTIVE（正常）/ deleted（已删除）。产物状态没有在平台枚举里登记，除 deleted 外不会有 status_label。',
            url: '指向所属需求的详情页。文件本身的下载地址在 payload.downloadUrl。',
        }),
        scopeFields: [SPACE_ID, PROJECT_ID, REQUIREMENT_ID, { name: 'nodeId / workItemId / taskId / bugId', label: '挂载对象 ID', desc: '产物所属的节点 / 工作项 / 任务 / Bug，未挂载时为空串。' }, { name: 'artifactId', label: '产物 ID', desc: 'UUID，与 object.id 相同。' }],
        payloadFields: [
            { name: 'title / fileName', label: '标题 / 文件名', desc: '如 qc-auto-req-detail-031.md。' },
            { name: 'artifactType / artifactKind', label: '产物类型', desc: 'FINAL（终稿）/ DRAFT 等；FILE 表示文件类型。' },
            { name: 'format / mimeType', label: '格式', desc: '如 markdown、text/plain; charset=utf-8。' },
            { name: 'sizeBytes', label: '文件大小', desc: '字节数。' },
            { name: 'downloadUrl / artifactUrl / sourceUrl', label: '下载地址', desc: '平台内部地址，形如 /internal/v1/artifacts/{id}…，需携带凭据访问。' },
            { name: 'checksumSha256 / contentVersionHash', label: '内容校验值', desc: '内容被替换时这两个值会变化；changes 中对应「内容：有更新」。' },
            { name: 'creatorId / creatorName', label: '上传人', desc: 'UUID 与姓名。' },
            { name: 'contextRole / contextSlotKey / contextIntent', label: '上下文角色', desc: '该产物在流程中的角色（如 attachment、final）。' },
            { name: 'requirementId / requirementNodeId / workItemId', label: '归属', desc: '所属的需求、节点与工作项。' },
        ],
        linkFields: [
            { name: 'links.artifact / links.downloadUrl / links.sourceUrl', label: '产物与下载地址', desc: '产物自身及其文件地址。' },
            { name: 'links.requirement / links.node / links.workItem', label: '归属对象', desc: '所属需求、节点、工作项。' },
        ],
        changesNote: `${CHANGES_YES} artifact.updated 内容被替换时提供「内容：有更新」（仅能判定哈希变化，无法给出前后值）。`,
    },
};

/** 取某条事件对应的字段字典；查不到返回 null（守卫测试保证 37 条都查得到）。 */
export function fieldDocsForEvent(eventType: string): ObjectTypeDoc | null {
    const objectType = OBJECT_TYPE_BY_EVENT[eventType];
    if (!objectType) return null;
    return FIELD_DOCS[objectType] ?? null;
}

/** 这条事件会不会带 changes：与后端 webhookEventCarriesChanges 的口径一致。 */
export function eventCarriesChanges(eventType: string): boolean {
    return /\.(updated|status_changed|members_changed|completed)$/.test(eventType);
}

/** 各对象类型在样例里用的编号与标题（取自 test 库真实数据，做了脱敏）。 */
const SAMPLE_IDENTITY: Record<string, { no?: string; title: string; url?: string }> = {
    space: { title: '试用空间' },
    business: { title: '交易中台' },
    project: { no: 'PRJ-0827', title: '钱包体验升级', url: 'https://codrive.example.com/project-space/projects/9f1c2a7e-…?spaceId=6c6c376f-…' },
    requirement: { no: 'REQ-3145', title: '钱包页展示当日收益', url: 'https://codrive.example.com/project-space/requirements/9f1c2a7e-…?spaceId=6c6c376f-…' },
    bug: { no: 'BUG-1198', title: '登录页偶发白屏', url: 'https://codrive.example.com/project-space/bugs/9f1c2a7e-…?spaceId=6c6c376f-…' },
    comment: { no: 'BUG-1198', title: '登录页偶发白屏', url: 'https://codrive.example.com/project-space/bugs/3c8d5f10-…?spaceId=6c6c376f-…' },
    requirement_relation: { no: 'REQ-3145', title: '钱包页展示当日收益', url: 'https://codrive.example.com/project-space/requirements/3c8d5f10-…?spaceId=6c6c376f-…' },
    material_link: { title: '' },
    node: { title: 'UI设计', url: 'https://codrive.example.com/project-space/requirements/3c8d5f10-…?spaceId=6c6c376f-…' },
    work_item: { title: '需求信息审查', url: 'https://codrive.example.com/project-space/requirements/3c8d5f10-…?spaceId=6c6c376f-…' },
    task: { no: 'TASK-20260915-d31379', title: '生成测试用例', url: 'https://codrive.example.com/project-space/requirements/3c8d5f10-…?spaceId=6c6c376f-…' },
    artifact: { title: '方案设计稿 v2', url: 'https://codrive.example.com/project-space/requirements/3c8d5f10-…?spaceId=6c6c376f-…' },
};

/** scope / links 的键名在字典里可能写成 "a / b / c" 的合并形式，取第一个作为样例键。 */
function firstKey(name: string): string {
    return name.split('/')[0].trim().replace(/^(object|links)\./, '');
}

function sampleScopeValue(key: string): unknown {
    if (key.endsWith('Ids')) return ['4c31f482-…'];
    if (key === 'entityType') return 'bug';
    if (key === 'relationType') return 'replaces';
    return '6c6c376f-…';
}

/**
 * 按事件类型拼一份样例 JSON。
 *
 * **字段名与真实推送一致**（来自 36 条真实投递的汇总），值是脱敏后的示例。
 * 不写死某一条真实数据：那会让人以为值也是固定的。
 */
export function buildEventSample(eventType: string): string {
    const docs = fieldDocsForEvent(eventType);
    if (!docs) return '';
    const identity = SAMPLE_IDENTITY[docs.objectType] ?? { title: '' };
    const has = (field: string) => docs.objectFields.some((item) => item.name === `object.${field}`);

    const object: Record<string, unknown> = { type: docs.objectType, id: '9f1c2a7e-…' };
    if (has('no') && identity.no) object.no = identity.no;
    if (has('title') && identity.title) object.title = identity.title;
    if (has('status')) {
        const status = eventType.endsWith('.deleted') ? 'deleted' : docs.statuses?.[0]?.value ?? 'ACTIVE';
        object.status = status;
        const label = eventType.endsWith('.deleted') ? '已删除' : docs.statuses?.[0]?.label;
        if (label) object.status_label = label;
    }
    if (has('url') && identity.url) object.url = identity.url;
    if (has('parent')) object.parent = { type: docs.objectType === 'comment' ? 'bug' : 'requirement', id: '3c8d5f10-…', no: identity.no, title: identity.title };

    const scope: Record<string, unknown> = {};
    docs.scopeFields.forEach((field) => { scope[firstKey(field.name)] = sampleScopeValue(firstKey(field.name)); });

    const links: Record<string, unknown> = {};
    docs.linkFields.forEach((field) => {
        const key = firstKey(field.name);
        links[key] = { id: '3c8d5f10-…', type: key === 'requirement' ? 'ticket' : key, url: 'https://codrive.example.com/…' };
    });

    const envelope: Record<string, unknown> = {
        eventId: '8b375385-7d29-4511-a33d-b93f854ac3ad',
        eventType,
        occurredAt: '2026-09-15T02:03:04Z',
        source: { provider: 'codrive', environment: 'prod', version: '1' },
        actor: { type: 'user', id: '7c4cf6be-…', name: '张三' },
        scope,
        object,
    };

    if (eventCarriesChanges(eventType) && docs.statuses && docs.statuses.length > 1) {
        envelope.changes = {
            status: {
                kind: 'value', label: '状态',
                from: docs.statuses[0].value, to: docs.statuses[1].value,
                from_label: docs.statuses[0].label, to_label: docs.statuses[1].label,
            },
        };
        envelope.change_lines = [`状态：${docs.statuses[0].label} → ${docs.statuses[1].label}`];
    } else if (eventCarriesChanges(eventType)) {
        envelope.changes = { title: { kind: 'value', label: '标题', from: '旧标题', to: '新标题' } };
        envelope.change_lines = ['标题：旧标题 → 新标题'];
    }

    if (Object.keys(links).length > 0) envelope.links = links;
    envelope.payload = { '…': '对象当时的完整快照，关键字段见下方「对象快照」' };

    return JSON.stringify(envelope, null, 2);
}
