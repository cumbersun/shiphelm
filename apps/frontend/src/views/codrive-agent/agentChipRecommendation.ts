import type { LocalAgentChip } from './constants/agentCopy';

/**
 * T11：limen 链路的"按页面类型推荐快捷问题"——纯前端静态映射表，方案取舍见
 * 任务清单 T11：旧编排层有一套服务端下发的 AgentChip 推荐协议（source: 'page'/
 * 'server'，带 rank/reason），但那套逻辑长在 Orchestrator 编排层里，limen 链路
 * 走薄代理直连绕不到它；接一个新读接口给 limen 链路专用又突破了 T1"只做直通
 * 代理"的架构原则，性价比不如纯前端方案。
 *
 * **选题铁律（2026-08-14 返工后定，起因见任务清单 T11）**：宁缺毋滥。推荐问题
 * 是"亮相能力"还是"自曝其短"，取决于每一条能不能真答好——所以每条候选都必须
 * 满足两个前提，任缺其一就不收进池子：
 * 1. **有数据支撑**：答案所需字段确实由某个 MCP 工具返回（对照
 *    apps/agent-mcp/src/tools/read-result.ts 的 schema 逐条核对过），不能靠模型
 *    推算或猜测。反例（已删）："这个项目的负责人是谁"——projectListResult 只有
 *    owner_user_id 且常为 null，页面上的 PMO/PDO/TO/QCO 和项目组成员 MCP 根本
 *    读不到，问了必然答"负责人为空"，既没用又显得能力差；"有哪些超期任务"——
 *    工具不返回"是否超期"，要模型自己拿计划时间和当天比，容易算错。
 * 2. **能体现真实能力**：优先选 requirement.context 这类信息密度高的工具能撑起
 *    的问题（成员+角色、阶段进度、节点、工作项、**阻塞项与建议动作**、变更记录），
 *    以及有确定枚举/统计字段的查询（bug 的 severity/status/open_count）。
 *
 * 数据面结论（决定了各页面的问题密度差异）：需求侧 requirement.context 字段最丰富，
 * 所以需求详情页问题最多、最敢问细节；项目侧 projectListResult 只有基础字段
 * （name/status/priority/business/planned_delivery_date），所以项目详情页只保留
 * 少数几条稳妥的，不硬凑数量。
 *
 * page_type 取值来自 collectPageContext.ts，未在此登记的类型（skill_hub/
 * knowledge_base_list/agent_management 等能力中心页面，以及兜底 workbench）
 * 统一走 DEFAULT_CHIP_POOL。
 */

const WORKBENCH_POOL: LocalAgentChip[] = [
    { key: 'wb_my_requirements', label: '我的需求', text: '我名下有哪些需求？' },
    { key: 'wb_my_bugs', label: '我的Bug', text: '我名下有哪些待处理的Bug？' },
    { key: 'wb_create_requirement', label: '创建需求', text: '帮我创建一条需求' },
    { key: 'wb_active_projects', label: '进行中的项目', text: '有哪些进行中的项目？' },
    { key: 'wb_my_work_items', label: '我的任务', text: '我名下有哪些待处理的任务？' },
    { key: 'wb_high_severity_bugs', label: '严重Bug', text: '有哪些严重程度高的Bug还没解决？' },
];

const REQUIREMENT_DETAIL_POOL: LocalAgentChip[] = [
    { key: 'req_progress', label: '查询进展', text: '这条需求现在什么进展？' },
    { key: 'req_blockers', label: '有无阻塞', text: '这条需求当前有什么阻塞项？建议怎么处理？' },
    { key: 'req_members', label: '参与人员', text: '这条需求各个角色分别是谁负责？' },
    { key: 'req_work_items', label: '任务清单', text: '这条需求下有哪些任务？分别什么状态？' },
    { key: 'req_current_phase', label: '当前阶段', text: '这条需求现在在哪个阶段？下一步要做什么？' },
    { key: 'req_recent_changes', label: '最近变更', text: '这条需求最近有哪些变更记录？' },
    { key: 'req_terminate', label: '终止需求', text: '终止这条需求' },
];

// 注意：曾有"这个空间下一共有多少条需求/个项目？"两条统计题，实测删除——它们
// 依赖"当前空间"这个隐含范围，空间为空时回答就是干巴巴一句"0 条"，与"负责人为空"
// 同属没信息量的回答；而"我名下…"/"进行中的…"这类问法即使结果少也有具体内容。
const REQUIREMENTS_LIST_POOL: LocalAgentChip[] = [
    { key: 'reqs_mine', label: '我的需求', text: '我名下有哪些需求？' },
    { key: 'reqs_filter_p1', label: '筛选P1', text: '帮我筛选出P1优先级的需求' },
    { key: 'reqs_create', label: '创建需求', text: '创建一条新需求' },
    { key: 'reqs_in_progress', label: '进行中', text: '有哪些进行中的需求？' },
];

/** 「创建项目」这条推荐的 key；无创建权限的用户不展示它（见 agentChipHiddenKeys）。 */
export const PROJECT_CREATE_CHIP_KEY = 'projs_create';

// REQ-9603：project.list 补了创建时间/健康度筛选与返回字段后，「存在风险」「最近新增」
// 两条才有数据支撑（此前列表里没有健康度和创建时间，按选题铁律不能收）。
const PROJECT_LIST_POOL: LocalAgentChip[] = [
    { key: 'projs_active', label: '进行中的项目', text: '有哪些进行中的项目？' },
    { key: PROJECT_CREATE_CHIP_KEY, label: '创建项目', text: '帮我创建一个新项目' },
    { key: 'projs_high_priority', label: '高优先级', text: '有哪些P1优先级的项目？' },
    { key: 'projs_at_risk', label: '存在风险', text: '有哪些存在风险的项目？' },
    { key: 'projs_recent', label: '最近新增', text: '最近两周新增了哪些项目？' },
];

// REQ-9603 之前项目侧 MCP 数据面较薄（读不到成员、进展、健康度），只保留了几条稳妥的；
// project.get 现在返回 members / latest_progress / health_status，补上对应两条。
const PROJECT_DETAIL_POOL: LocalAgentChip[] = [
    { key: 'proj_requirements', label: '关联需求', text: '这个项目下有哪些需求？' },
    { key: 'proj_requirements_status', label: '需求进展', text: '这个项目下的需求分别进展到哪了？' },
    { key: 'proj_link_requirement', label: '新增关联', text: '帮我给这个项目关联一条需求' },
    { key: 'proj_basic_info', label: '项目概况', text: '介绍一下这个项目的基本情况' },
    { key: 'proj_latest_progress', label: '最新进展', text: '这个项目最新进展如何？' },
    { key: 'proj_core_members', label: '核心成员', text: '这个项目的核心成员是谁？' },
];

const BUG_LIST_POOL: LocalAgentChip[] = [
    { key: 'bugs_mine', label: '我的Bug', text: '我名下有哪些待处理的Bug？' },
    { key: 'bugs_high_priority', label: '严重Bug', text: '有哪些严重程度高的Bug还没解决？' },
    { key: 'bugs_create', label: '创建Bug', text: '帮我创建一个新Bug' },
    { key: 'bugs_open_count', label: '未解决数量', text: '当前还有多少个Bug未解决？' },
    { key: 'bugs_unassigned', label: '待分配', text: '有哪些Bug还没有指派处理人？' },
];

// 注意：曾有一条"这个Bug关联的是哪条需求？"，实测必须删——bugSearchResult schema
// 里虽有 requirement_no 字段，但实际数据为空，模型拿不到就反复换工具试探（实测连
// 试 6 次仍未收敛），是"自曝其短"的典型。schema 有字段 ≠ 数据有值，选题时两者都要
// 验，光看 schema 不够。
const BUG_DETAIL_POOL: LocalAgentChip[] = [
    { key: 'bug_status', label: '当前状态', text: '这个Bug现在是什么状态？' },
    { key: 'bug_assignee', label: '处理人', text: '这个Bug指派给谁处理了？' },
    { key: 'bug_urge', label: '催办', text: '催办一下这个Bug' },
    { key: 'bug_resolve', label: '标记已解决', text: '帮我把这个Bug标记为已解决' },
    { key: 'bug_comment', label: '加备注', text: '给这个Bug加条备注说明进展' },
];

// T47（2026-08-21，决策点1 已拍板）：资源日历/迭代管理/视图管理/空间配置四页 MCP 数据面薄，
// 没有专属查询工具能撑起"本页相关"的问题，硬凑会重蹈 T11「自曝其短」的坑。四页共用同一份
// 固定精选，池子大小 = AGENT_CHIP_DISPLAY_COUNT，每次展示的都是这三条（顺序可能被 shuffle，
// 但内容不变）——用"不随机变化"消掉 QC 反馈的随机感（BUG-1750），不是靠禁用 shuffle。
const THIN_DATA_PAGE_POOL: LocalAgentChip[] = [
    { key: 'thin_my_requirements', label: '我的需求', text: '我名下有哪些需求？' },
    { key: 'thin_my_work_items', label: '我的任务', text: '我名下有哪些待处理的任务？' },
    { key: 'thin_create_requirement', label: '创建需求', text: '帮我创建一条需求' },
];

const DEFAULT_CHIP_POOL = WORKBENCH_POOL;

export const CHIP_POOL_BY_PAGE_TYPE: Record<string, LocalAgentChip[]> = {
    mission_detail: [{ key: 'mission_detail_query', label: '这条独立任务进展如何？', text: '这条独立任务进展如何？' }],
    mission_list: [{ key: 'mission_list_query', label: '我有哪些未完成的独立任务？', text: '我有哪些未完成的独立任务？' }],
    feedback_detail: [{ key: 'feedback_detail_query', label: '这条反馈目前处理到哪一步了？', text: '这条反馈目前处理到哪一步了？' }],
    feedback_list: [{ key: 'feedback_list_query', label: '当前空间有哪些待处理的反馈？', text: '当前空间有哪些待处理的反馈？' }],
    case_set_detail: [{ key: 'case_set_detail_query', label: '这个集合的用例和评审状态是什么？', text: '这个集合的用例和评审状态是什么？' }],
    case_set_list: [{ key: 'case_set_list_query', label: '查看当前筛选范围内的用例集合', text: '查看当前筛选范围内的用例集合' }],
    requirement_create: [{ key: 'requirement_create_query', label: '创建需求需要哪些字段？', text: '创建需求需要哪些字段？' }],
    workbench: WORKBENCH_POOL,
    requirement_detail: REQUIREMENT_DETAIL_POOL,
    requirements_list: REQUIREMENTS_LIST_POOL,
    project_list: PROJECT_LIST_POOL,
    project_detail: PROJECT_DETAIL_POOL,
    bug_list: BUG_LIST_POOL,
    bug_detail: BUG_DETAIL_POOL,
    release_dashboard: [{ key: 'release_today', label: '查看当前发布情况', text: '按现在筛选查询发布情况' }],
    iteration_detail: [{ key: 'iteration_phases', label: '查看迭代阶段', text: '查看当前迭代的阶段和日期' }],
    creative_topics: THIN_DATA_PAGE_POOL,
    creative_topic_statistics: THIN_DATA_PAGE_POOL,
    task_metrics: THIN_DATA_PAGE_POOL,
    resource_calendar: THIN_DATA_PAGE_POOL,
    sprint_management: THIN_DATA_PAGE_POOL,
    view_management: THIN_DATA_PAGE_POOL,
    space_management: THIN_DATA_PAGE_POOL,
};

/**
 * T47 层2（防再犯）：collectPageContext.ts 里已注册、但本文件暂未配专属推荐池的 page_type——
 * 显式豁免，而不是让它们悄悄退化到 DEFAULT_CHIP_POOL 却没人知道。目前是 SkillHub/上下文引擎/
 * AI 助手三个能力中心页面：T47 本次只排期了资源日历/迭代/视图/空间配置四页（同一缺口，
 * 但这三页不在本次验收范围内，未来要修先补池子再从这里摘掉，不许直接删测试兜过去）。
 */
export const CHIP_POOL_EXEMPT_PAGE_TYPES = new Set<string>([
    'skill_hub',
    'knowledge_base_list',
    'agent_management',
]);

/** 每次展示的快捷问题数量。 */
export const AGENT_CHIP_DISPLAY_COUNT = 3;

function shuffle<T>(items: T[]): T[] {
    const result = [...items];
    for (let i = result.length - 1; i > 0; i -= 1) {
        const j = Math.floor(Math.random() * (i + 1));
        [result[i], result[j]] = [result[j], result[i]];
    }
    return result;
}

/**
 * 从页面对应的候选池里随机抽 N 条；exclude 传上一批的 key，池子够大时尽量不
 * 重复，避免"换一批"换出一模一样的三条。
 *
 * 同批展示按 label 去重（2026-08-14 实测发现的真实 bug：PROJECT_DETAIL_POOL
 * 里两条不同 key/text 的问题手误写了同一个 label"关联需求"，抽中两条时用户
 * 看到的三个按钮里有两个文案一样，像没去重——key 唯一不代表显示文案唯一）。
 * 池子太小、去重后凑不够 count 条时，允许退化保留重复，宁可展示够数。
 */
/**
 * 当前用户不该看到的推荐 key（REQ-9603）：没有创建项目权限时不推荐「创建项目」——
 * 推荐一条点了必被拒绝的问题，是"自曝其短"里最直接的一种。
 * 只有后端明确下发 false 才隐藏，口径与 canCreateProject 一致。
 */
export function agentChipHiddenKeys(user: { can_create_project?: boolean } | null | undefined): ReadonlySet<string> {
    return user?.can_create_project === false ? new Set([PROJECT_CREATE_CHIP_KEY]) : new Set();
}

export function pickAgentChips(
    pageType: string | undefined,
    count: number = AGENT_CHIP_DISPLAY_COUNT,
    exclude: ReadonlySet<string> = new Set(),
    hidden: ReadonlySet<string> = new Set(),
): LocalAgentChip[] {
    // hidden 是"永远不展示"，exclude 只是"尽量别和上一批重复"——前者不能在池子不够时被放回来。
    const pool = ((pageType && CHIP_POOL_BY_PAGE_TYPE[pageType]) || DEFAULT_CHIP_POOL).filter((chip) => !hidden.has(chip.key));
    const fresh = pool.filter((chip) => !exclude.has(chip.key));
    const source = fresh.length >= count ? fresh : pool;
    const shuffled = shuffle(source);

    const seenLabels = new Set<string>();
    const picked: LocalAgentChip[] = [];
    for (const chip of shuffled) {
        if (picked.length >= count) break;
        if (seenLabels.has(chip.label)) continue;
        seenLabels.add(chip.label);
        picked.push(chip);
    }
    if (picked.length < count) {
        for (const chip of shuffled) {
            if (picked.length >= count) break;
            if (picked.includes(chip)) continue;
            picked.push(chip);
        }
    }
    return picked;
}
