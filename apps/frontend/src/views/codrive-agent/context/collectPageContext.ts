/**
 * 页面上下文采集：路由 → 02 PageContext 信封
 * 只传定位信息 + 可选 entity 摘要，不传页面全文。
 * 前端不生成 object_id。
 */
import type { PageContext, PageEntity, PageTypeContract } from '@/api/codriveAgentTypes';
import {
    readOpenedBugId,
    readOpenedProjectId,
    readOpenedRequirementId,
    REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM,
} from '@/views/requirement-lifecycle/requirementDetailPreview';

export type CollectPageContextInput = {
    pathname: string;
    snapshot?: import('./pageSnapshot').PageSnapshot;
    /** 当前 URL 查询串，用于列表页筛选上下文 */
    search?: string | null;
    /** URL 尚未同步时使用的当前项目空间 ID。 */
    spaceId?: string | null;
    /** 当前项目空间的可读名称，只用于 Agent 展示与辅助理解。 */
    spaceName?: string | null;
    /** 路由参数 id（如 useParams().id） */
    routeId?: string | null;
    /** 可选：详情页已加载的标题等展示摘要 */
    entityTitle?: string | null;
    entityVersion?: string | null;
    /** 当前用户平台角色，用于非需求详情页 Chips 推荐 */
    currentUserRoles?: string[];
};

export type PageContextCollectResult = {
    context: PageContext;
    /** 用于 Context Bar 展示 */
    label: string;
    /** 是否在一期优先路由映射内，且可按合同发送 */
    known: boolean;
    /** 页面不提供可用业务实体时，Overlay 默认不展示页面关联。 */
    defaultDetached?: boolean;
};

const WORKBENCH: PageContext = {
    page_type: 'workbench',
    page_context_id: 'global',
};

/**
 * 解绑仅移除**页面级关联**；消息接口仍按契约携带通用工作台 context 外壳。
 *
 * 但"当前在哪个空间"不是页面级关联，是全局状态——解绑不该把它也抹掉，
 * 否则解绑之后写操作会因为定不了空间而整批被服务端拒（2026-09-20 pre 实测过
 * 同一类失败，见 buildGlobalPageContext 的注释）。所以这里把空间带过去。
 */
export function resolveAgentMessageContext(
    pageContext: PageContext,
    detached: boolean,
): PageContext {
    if (!detached) return pageContext;
    const spaceId = pageContext.entity?.space_id;
    const spaceName = pageContext.entity?.space_name;
    if (!spaceId && !spaceName) return { ...WORKBENCH };
    return {
        ...WORKBENCH,
        entity: {
            ...(spaceId ? { space_id: spaceId } : {}),
            ...(spaceName ? { space_name: spaceName } : {}),
        },
    };
}

/** 手动解除与页面默认策略取并集，路由变化后仍能恢复到该页面的默认值。 */
export function resolveAgentContextDetached(
    manuallyDetached: boolean,
    defaultDetached = false,
): boolean {
    return manuallyDetached || defaultDetached;
}

/**
 * 纯函数：pathname/search → PageContext
 * 覆盖：workbench，以及空间内项目、需求、BUG 的列表与详情页。
 */
export function collectPageContext(input: CollectPageContextInput): PageContextCollectResult {
    const pathname = normalizePath(input.pathname);
    const params = new URLSearchParams(input.search ?? "");
    const spaceId = resolveSpaceId(input);
    // T41：列表页上"抽屉打开的实体"也算当前上下文。抽屉不换路由、只往 query 里塞
    // requirementId/bugId/projectId，所以路径匹配一律落到列表分支——用户正盯着一条需求，
    // 助手却以为在看列表（A8 实测：说"完成当前节点"退化成扫全空间 126 个节点反问）。
    // 这里在落回列表前先探一次抽屉实体，读取复用 requirementDetailPreview 的标准函数
    // （已兼容 previewRequirementId/previewId 等全部历史参数名，不另写一份解析）。
    const drawer = readDrawerEntity(input.search);

    const workbench = pathname === '/';
    const project = /^\/project-space\/projects(?:\/[^/]+)?$/.test(pathname);
    const view = /^\/project-space\/view-management\/([^/]+)$/.exec(pathname);
    const bugPage = /^\/project-space\/bugs(?:\/[^/]+(?:\/detail)?)?$/.test(pathname);
    const taskPage = pathname === '/project-space/tasks';
    const detail = (type: string, id: string, label: string): PageContextCollectResult => ({
        context: { page_type: type, page_context_id: id, entity: buildDetailEntity(type, id, spaceId, input.spaceName) },
        label,
        known: true,
    });
    const list = (type: string, label: string) =>
        buildGlobalPageContext(type, label, input.currentUserRoles, spaceId, input.spaceName);
    const resourceBoard = /^\/project-space\/resource-calendar\/[^/]+$/.test(pathname);
    if (resourceBoard && input.snapshot?.object?.type === 'bug') {
        return buildBugDetailResultFromDrawer(input.snapshot.object.id, spaceId, input);
    }
    if ((resourceBoard || pathname === '/release-dashboard') && drawer.requirementId && input.snapshot) {
        return buildRequirementDetailResult(drawer.requirementId, spaceId, input, drawer.workItemId);
    }
    if (pathname === '/project-space/sprints' && input.snapshot?.object?.type === 'iteration') {
        return detail('iteration_detail', input.snapshot.object.id, input.snapshot.object.title || '迭代详情');
    }
    if (pathname === '/release-dashboard') return list('release_dashboard', '发布看板');
    if (pathname === '/creative/topics') return list('creative_topics', '议题列表');
    if (pathname === '/creative/topics-statistics') return list('creative_topic_statistics', '议题统计');
    if (pathname === '/metrics/tasks') return list('task_metrics', '任务度量');
    const mission = params.get('independentTask');
    if (view && params.has('previewId') && !params.has('requirementId') && !params.has('bugId') && !params.has('projectId') && !mission) {
        const id = params.get('previewId')!;
        switch (input.snapshot?.viewEntity) {
            case 'requirements': return buildRequirementDetailResult(id, spaceId, input, drawer.workItemId);
            case 'feedbacks': return detail('feedback_detail', id, '反馈详情');
            case 'bugs': return buildBugDetailResultFromDrawer(id, spaceId, input);
            case 'tasks': return detail('mission_detail', id, '独立任务');
            case 'projects': return detail('project_detail', id, '项目详情');
            default: return list('view_management', '视图管理');
        }
    }
    if (mission && (taskPage || workbench || view)) return detail('mission_detail', mission, '独立任务');
    if (workbench || project || view || bugPage || taskPage) {
        const bugId = workbench ? params.get('bug') : drawer.bugId;
        const requirementId = workbench ? params.get('requirement') : drawer.requirementId;
        if (requirementId && (bugPage || !bugId)) {
            return buildRequirementDetailResult(requirementId, spaceId, input, workbench ? params.get('workItem') : drawer.workItemId);
        }
        if (bugId) return buildBugDetailResultFromDrawer(bugId, spaceId, input);
        const projectId = workbench ? params.get('project') : view ? drawer.projectId : null;
        if (projectId) return detail('project_detail', projectId, '项目详情');
    }
    const reqMatch = /^(?:\/board|\/project-space\/requirements)\/([^/]+)(?:\/work-items\/([^/]+)|\/[^/]+)?$/.exec(pathname);
    if (reqMatch) {
        if (drawer.bugId) return buildBugDetailResultFromDrawer(drawer.bugId, spaceId, input);
        return buildRequirementDetailResult(reqMatch[1], spaceId, input, reqMatch[2] ?? drawer.workItemId);
    }
    if (pathname === '/requirements/create') return list('requirement_create', '创建需求');
    if (taskPage) return list('mission_list', '任务管理');
    const feedback = /^\/project-space\/feedbacks(?:\/([^/]+))?$/.exec(pathname);
    if (feedback) {
        const id = feedback[1] || params.get('feedbackId');
        return id ? detail('feedback_detail', id, '反馈详情') : list('feedback_list', '反馈中心');
    }
    if (pathname === '/test-cases') return list('case_set_list', '用例管理');
    const caseSet = /^\/test-cases\/sets\/([^/]+)$/.exec(pathname);
    if (caseSet) return detail('case_set_detail', caseSet[1], '用例集合');
    // 项目详情：/project-space/projects/:id
    const projMatch = matchPath(pathname, /^\/project-space\/projects\/([^/]+)$/);
    if (projMatch) {
        const id = projMatch[1];
        const entity: PageEntity = {
            type: 'project_detail',
            id,
            ...(spaceId ? { space_id: spaceId } : {}),
            ...(input.spaceName ? { space_name: input.spaceName } : {}),
            ...(input.entityTitle ? { title: input.entityTitle } : {}),
        };
        return {
            context: {
                page_type: 'project_detail',
                page_context_id: id,
                entity,
            },
            label: formatProjectLabel(input.entityTitle),
            known: true,
        };
    }

    // 项目管理列表：以当前空间作为集合上下文。
    if (pathname === '/project-space/projects') {
        // T41：与需求列表同理，项目抽屉打开时以抽屉里的项目为当前上下文。
        if (drawer.projectId) {
            const id = drawer.projectId;
            return {
                context: {
                    page_type: 'project_detail',
                    page_context_id: id,
                    entity: buildDetailEntity(
                        'project_detail',
                        id,
                        spaceId,
                        input.spaceName,
                        input.entityTitle,
                    ),
                },
                label: formatProjectLabel(input.entityTitle),
                known: true,
            };
        }
        return {
            context: {
                page_type: 'project_list',
                page_context_id: spaceId || 'global',
                entity: buildListEntity(
                    'project_list',
                    spaceId || 'global',
                    {},
                    input.currentUserRoles,
                    spaceId,
                    input.spaceName,
                ),
            },
            label: '项目管理',
            known: true,
        };
    }

    // 需求列表：携带空间 + 筛选条件，避免全部落到 workbench/global。
    if (
        pathname === '/project-space/requirements' ||
        pathname === '/project-space/requirements-v2'
    ) {
        // T41：抽屉开着就以抽屉里的需求为准（切换抽屉 = query 变 = 自动跟随；
        // 关闭抽屉 = query 清空 = 自动回落列表，不需要额外的状态机）。
        // 同上：需求抽屉里再叠 Bug 抽屉时，以最上层的 Bug 为当前上下文。
        if (drawer.bugId) return buildBugDetailResultFromDrawer(drawer.bugId, spaceId, input);
        if (drawer.requirementId) {
            return buildRequirementDetailResult(
                drawer.requirementId,
                spaceId,
                input,
                drawer.workItemId,
            );
        }
        const { label, filters } = buildRequirementsListContext(input.search);
        return {
            context: {
                page_type: 'requirements_list',
                page_context_id: spaceId || 'global',
                entity: buildListEntity(
                    'requirements_list',
                    spaceId || 'global',
                    filters,
                    input.currentUserRoles,
                    spaceId,
                    input.spaceName,
                ),
            },
            label,
            known: true,
        };
    }

    const bugDetailMatch = matchPath(pathname, /^\/project-space\/bugs\/([^/]+)(?:\/detail)?$/);
    if (bugDetailMatch) {
        const id = bugDetailMatch[1];
        return {
            context: {
                page_type: 'bug_detail',
                page_context_id: id,
                entity: buildDetailEntity(
                    'bug_detail',
                    id,
                    spaceId,
                    input.spaceName,
                    input.entityTitle,
                ),
            },
            label: formatBugLabel(input.entityTitle),
            known: true,
        };
    }

    if (pathname === '/project-space/bugs') {
        // T41：与需求列表同理，BUG 抽屉打开时以抽屉里的 BUG 为当前上下文。
        if (drawer.bugId) {
            const id = drawer.bugId;
            return {
                context: {
                    page_type: 'bug_detail',
                    page_context_id: id,
                    entity: buildDetailEntity(
                        'bug_detail',
                        id,
                        spaceId,
                        input.spaceName,
                        input.entityTitle,
                    ),
                },
                label: formatBugLabel(input.entityTitle),
                known: true,
            };
        }
        return {
            context: {
                page_type: 'bug_list',
                page_context_id: spaceId || 'global',
                entity: buildListEntity(
                    'bug_list',
                    spaceId || 'global',
                    {},
                    input.currentUserRoles,
                    spaceId,
                    input.spaceName,
                ),
            },
            label: 'BUG 管理',
            known: true,
        };
    }

    // 全局页面：保留各自 page_type，并与需求列表页使用相同的角色、筛选上下文结构。
    if (pathname === '/' || pathname === '') {
        return buildGlobalPageContext(
            'workbench',
            '工作台',
            input.currentUserRoles,
            spaceId,
            input.spaceName,
        );
    }
    if (pathname === '/skills' || pathname === '/project-space/skills') {
        return buildGlobalPageContext(
            'skill_hub',
            'SkillHub',
            input.currentUserRoles,
            spaceId,
            input.spaceName,
        );
    }
    if (
        pathname === '/knowledge-bases' ||
        pathname === '/project-space/knowledge-bases'
    ) {
        return buildGlobalPageContext(
            'knowledge_base_list',
            '上下文引擎',
            input.currentUserRoles,
            spaceId,
            input.spaceName,
        );
    }
    if (pathname === '/agent-management') {
        return buildGlobalPageContext(
            'agent_management',
            'AI 助手',
            input.currentUserRoles,
            spaceId,
            input.spaceName,
        );
    }

    // T47：资源日历/迭代管理/视图管理/空间配置此前未登记，统一落兜底 workbench——
    // 上下文条显示"工作台"、推荐问题落 DEFAULT_CHIP_POOL 随机抽（BUG-1748/1750）。
    // 这几页 MCP 数据面薄，没有专属查询工具，只登记 page_type + label，
    // 不构造 entity（决策点1，2026-08-21 Jory 已拍板，见推荐池那侧 THIN_DATA_PAGE_POOL）。
    if (
        pathname === '/project-space/resource-calendar' ||
        matchPath(pathname, /^\/project-space\/resource-calendar\/[^/]+$/)
    ) {
        return buildGlobalPageContext(
            'resource_calendar',
            '资源日历',
            input.currentUserRoles,
            spaceId,
            input.spaceName,
        );
    }
    if (pathname === '/project-space/sprints') {
        return buildGlobalPageContext(
            'sprint_management',
            '迭代管理',
            input.currentUserRoles,
            spaceId,
            input.spaceName,
        );
    }
    if (
        pathname === '/project-space/view-management' ||
        matchPath(pathname, /^\/project-space\/view-management\/[^/]+$/)
    ) {
        return buildGlobalPageContext(
            'view_management',
            '视图管理',
            input.currentUserRoles,
            spaceId,
            input.spaceName,
        );
    }
    if (pathname === '/project-space/space-management') {
        return buildGlobalPageContext(
            'space_management',
            '空间配置',
            input.currentUserRoles,
            spaceId,
            input.spaceName,
        );
    }

    // 所有未显式适配的页面均允许通用对话，但默认不关联当前页面。
    return buildDefaultDetachedWorkbenchContext();
}

/**
 * T47 层2（防再犯）：本文件所有显式分支能产出的 page_type 全集，包括兜底 workbench。
 * agentChipRecommendation.test.ts 用它核对 CHIP_POOL_BY_PAGE_TYPE / 豁免清单是否覆盖全部——
 * 新增一个分支忘了配对应推荐池，那边的测试会红，不再像 BUG-1750 那样静默漏掉。
 */
export const KNOWN_PAGE_TYPES = [
    'release_dashboard', 'creative_topics', 'creative_topic_statistics', 'task_metrics', 'iteration_detail',
    'mission_detail',
    'mission_list',
    'feedback_detail',
    'feedback_list',
    'case_set_detail',
    'case_set_list',
    'requirement_create',
    'workbench',
    'requirement_detail',
    'project_detail',
    'project_list',
    'requirements_list',
    'bug_detail',
    'bug_list',
    'skill_hub',
    'knowledge_base_list',
    'agent_management',
    'resource_calendar',
    'sprint_management',
    'view_management',
    'space_management',
] as const;

/**
 * 用 contracts.page_types 校验采集结果是否可发送。
 * contracts 未加载时默认通过（避免冷启动卡死）。
 */
export function validatePageContext(
    context: PageContext,
    pageTypes: PageTypeContract[] | null | undefined,
    known = true,
): { ok: boolean; reason?: string } {
    if (!known) {
        return { ok: false, reason: '当前页面暂不可用于 Agent' };
    }
    if (!context.page_type?.trim()) {
        return { ok: false, reason: '当前页面上下文不可用，请刷新后重试' };
    }
    if (!pageTypes || pageTypes.length === 0) {
        return { ok: true };
    }
    const contract = pageTypes.find((p) => p.page_type === context.page_type);
    if (!contract) {
        return {
            ok: false,
            reason: '当前页面暂不可用于 Agent',
        };
    }
    if (contract.page_context_required && !context.page_context_id?.trim()) {
        return {
            ok: false,
            reason: '当前页面上下文不完整，请刷新后重试',
        };
    }
    for (const field of contract.required_context_fields ?? []) {
        if (field === 'page_context_id' && !context.page_context_id?.trim()) {
            return { ok: false, reason: '当前页面上下文不完整，请刷新后重试' };
        }
        if (field === 'entity.type' && !context.entity?.type?.trim()) {
            return { ok: false, reason: '当前页面上下文不完整，请刷新后重试' };
        }
        if (field === 'entity.id' && !context.entity?.id?.trim()) {
            return { ok: false, reason: '当前页面上下文不完整，请刷新后重试' };
        }
    }
    if (
        context.entity?.type &&
        contract.supported_context_entities.length > 0 &&
        !contract.supported_context_entities.includes(context.entity.type)
    ) {
        return {
            ok: false,
            reason: '当前页面上下文暂不受支持',
        };
    }
    return { ok: true };
}

export function formatContextBarLabel(result: PageContextCollectResult): string {
    return result.label;
}

function normalizePath(pathname: string): string {
    if (!pathname) return '/';
    const p = pathname.startsWith('/') ? pathname : `/${pathname}`;
    // 去掉尾部斜杠（根除外）
    if (p.length > 1 && p.endsWith('/')) return p.slice(0, -1);
    return p;
}

function matchPath(pathname: string, re: RegExp): RegExpMatchArray | null {
    return pathname.match(re);
}

function getPrimaryRole(roles?: string[]): string | undefined {
    return roles?.find((role) => role.trim())?.trim();
}

function buildDefaultDetachedWorkbenchContext(): PageContextCollectResult {
    return {
        context: { ...WORKBENCH },
        label: '工作台',
        known: true,
        defaultDetached: true,
    };
}

function buildListEntity(
    type: string,
    id: string,
    filters: Record<string, string>,
    roles?: string[],
    spaceId?: string,
    spaceName?: string | null,
): PageEntity {
    return {
        type,
        id,
        current_user_role: getPrimaryRole(roles),
        current_user_roles: roles,
        ...(spaceId ? { space_id: spaceId } : {}),
        ...(spaceName ? { space_name: spaceName } : {}),
        filters,
    };
}

/**
 * T41：从查询串里读"当前抽屉打开的实体"。
 *
 * 读取一律走 requirementDetailPreview 里的标准函数，不在这里另写一份 query 解析——
 * 那几个参数名有历史包袱（requirementId / previewRequirementId / previewId 三代并存），
 * 各写各的迟早漏掉一种，链接一换形态上下文就悄悄绑不上。
 */
function readDrawerEntity(search?: string | null): {
    requirementId: string | null;
    bugId: string | null;
    projectId: string | null;
    workItemId: string | null;
} {
    if (!search) return { requirementId: null, bugId: null, projectId: null, workItemId: null };
    const params = new URLSearchParams(search);
    return {
        requirementId: readOpenedRequirementId(params),
        bugId: readOpenedBugId(params),
        projectId: readOpenedProjectId(params),
        workItemId: params.get(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM)?.trim() || null,
    };
}

/**
 * REQ-2847 区块级上下文：用户正在看这个对象的**哪一部分**。
 *
 * 只认 URL 上已有的信号，不去监听滚动或焦点——那属于 DOM 级：噪音大（鼠标每动一下
 * 上下文就变）、会挤占 2KB 信封里 entity 的位置，而用户的意图本来就在他打的字里。
 * 判据取自既有的 workItemId：它天然在 URL 上，所以既可靠又零耦合。
 *
 * 当前唯一可靠的一类是评论深链（从工作台/通知点进来定位到某条评论），
 * 参数名沿用 WorkbenchBoardPage 已在用的 comment / parentComment，不另起一套。
 * 详情页的"描述/文档/动态"目前是单页垂直排列、没有 tab，也没有 URL 表达，
 * 所以那部分暂时无信号可取——宁可不说，也不猜。
 */
function readSectionSignal(search?: string | null): { section: string; sectionRef?: string } | undefined {
    if (!search) return undefined;
    const params = new URLSearchParams(search);
    const comment = params.get('comment')?.trim() || '';
    const parentComment = params.get('parentComment')?.trim() || '';
    if (comment || parentComment) {
        // 回复深链时 comment 是那条回复、parentComment 是被回复的主贴；
        // 指代"这条讨论"时主贴更有用，所以优先取它。
        const ref = parentComment || comment;
        return ref ? { section: 'activity', sectionRef: ref } : { section: 'activity' };
    }
    /**
     * QC 2026-09-03 第二条：从需求详情点进任务详情后，助手仍以为用户在看整条需求
     * （实测直接问它，答"需求：技能成长 H5"）。
     *
     * 任务抽屉不换路由，只往 query 里加 workItemId/cardId，需求实体本身没变——
     * 所以这里不把任务另立为顶层实体（那会让后续所有基于上下文的工具调用改换主体，
     * 影响面远超这条 QC），而是复用已有的区块信号：实体仍是需求，
     * 但明确告诉模型"用户此刻停在这条需求下的这个任务上"。
     */
    const workItemId = params.get(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM)?.trim() || '';
    const cardId = params.get('cardId')?.trim() || '';
    if (workItemId || cardId) {
        // workItemId 是稳定 ID，优先；只有卡片深链时退而取 cardId（如 research_1）。
        const ref = workItemId || cardId;
        return { section: 'work_item', sectionRef: ref };
    }
    return undefined;
}

/** 把区块信号并进实体，无信号时保持字段缺席（不写 undefined 键，信封要精简）。 */
function withSection<T extends Record<string, unknown>>(
    entity: T,
    signal: { section: string; sectionRef?: string } | undefined,
): T {
    if (!signal) return entity;
    return {
        ...entity,
        section: signal.section,
        ...(signal.sectionRef ? { section_ref: signal.sectionRef } : {}),
    };
}

/**
 * 抽屉态 Bug 上下文的唯一构造点。
 *
 * 与全屏 /project-space/bugs/:id 走同一个 page_type 与实体形状，
 * 免得"同一条 Bug 在抽屉里和全屏里对模型长得不一样"。
 */
function buildBugDetailResultFromDrawer(
    id: string,
    spaceId: string | undefined,
    input: CollectPageContextInput,
): PageContextCollectResult {
    return {
        context: {
            page_type: 'bug_detail',
            page_context_id: id,
            entity: withSection(
                buildDetailEntity('bug_detail', id, spaceId, input.spaceName, input.entityTitle),
                readSectionSignal(input.search),
            ),
        },
        label: formatBugLabel(input.entityTitle),
        known: true,
    };
}

/**
 * T41：需求详情上下文的唯一构造点，全屏形态与抽屉形态共用。
 *
 * workItemId 只在抽屉/深链里进入任务执行视图时才有，带上它模型才能消歧"这个工作项"；
 * 没有就不写这个键，保持信封精简（信封有 2KB 上限，见 pageContext.ts）。
 */
function buildRequirementDetailResult(
    id: string,
    spaceId: string | undefined,
    input: CollectPageContextInput,
    workItemId?: string | null,
): PageContextCollectResult {
    const entity: PageEntity = withSection({
        type: 'requirement_detail',
        id,
        ...(spaceId ? { space_id: spaceId } : {}),
        ...(input.spaceName ? { space_name: input.spaceName } : {}),
        ...(input.entityTitle ? { title: input.entityTitle } : {}),
        ...(input.entityVersion ? { version: input.entityVersion } : {}),
        ...(workItemId ? { work_item_id: workItemId } : {}),
    }, readSectionSignal(input.search) ?? (workItemId ? { section: 'work_item', sectionRef: workItemId } : undefined));
    return {
        context: {
            page_type: 'requirement_detail',
            page_context_id: id,
            entity,
        },
        label: formatRequirementLabel(input.entityTitle),
        known: true,
    };
}

function buildDetailEntity(
    type: string,
    id: string,
    spaceId?: string,
    spaceName?: string | null,
    title?: string | null,
): PageEntity {
    return {
        type,
        id,
        ...(spaceId ? { space_id: spaceId } : {}),
        ...(spaceName ? { space_name: spaceName } : {}),
        ...(title ? { title } : {}),
    };
}

/**
 * 全局页面（工作台 / SkillHub / 上下文引擎 / AI 助手）同样要带**当前空间**。
 *
 * 2026-09-20 pre 实测：在工作台让 Abee 批量建 10 条 Bug，业务线留空时服务端要求
 * 能确定所属空间，而信封里没有 space_id——整批被拒、一条没写，批次票还被扣光，
 * 用户被迫重新授权、确认两次。空间在左侧选择器里一直是选中的，只是没进信封。
 *
 * 这些页面本身不指向某个业务实体（所以 page_context_id 仍是 'global'），
 * 但"用户现在在哪个空间"是全局状态，每个页面都有，不该只有列表页和详情页带。
 */
function buildGlobalPageContext(
    pageType: string,
    label: string,
    roles?: string[],
    spaceId?: string,
    spaceName?: string | null,
): PageContextCollectResult {
    return {
        context: {
            page_type: pageType,
            page_context_id: 'global',
            entity: {
                current_user_role: getPrimaryRole(roles),
                current_user_roles: roles,
                ...(spaceId ? { space_id: spaceId } : {}),
                ...(spaceName ? { space_name: spaceName } : {}),
                filters: {},
            },
        },
        label,
        known: true,
    };
}

function buildRequirementsListContext(search?: string | null): {
    label: string;
    filters: Record<string, string>;
} {
    const params = new URLSearchParams(search ?? '');
    const filterKeys = [
        'mine',
        'title',
        'projectName',
        'projectId',
        'status',
        'page',
        'pageSize',
        'sortField',
        'sortOrder',
    ];
    const filterParams = new URLSearchParams();
    for (const key of filterKeys) {
        const value = params.get(key)?.trim();
        if (value) filterParams.set(key, value);
    }
    return {
        label: '需求列表',
        filters: Object.fromEntries(filterParams.entries()),
    };
}

function resolveSpaceId(input: CollectPageContextInput): string {
    const params = new URLSearchParams(input.search ?? '');
    return params.get('spaceId')?.trim() || input.spaceId?.trim() || '';
}


function formatRequirementLabel(title?: string | null): string {
    const t = title?.trim();
    return t ? `需求 · ${t}` : '需求详情';
}

function formatProjectLabel(title?: string | null): string {
    const t = title?.trim();
    return t ? `项目 · ${t}` : '项目详情';
}

function formatBugLabel(title?: string | null): string {
    const t = title?.trim();
    if (t) return `BUG · ${t}`;
    return 'BUG 详情';
}
