import assert from 'node:assert/strict';
import test from 'node:test';
import {
    collectPageContext,
    resolveAgentContextDetached,
    validatePageContext,
} from './collectPageContext';
import * as pageContextModule from './collectPageContext';
import type { PageContext, PageTypeContract } from '@/api/codriveAgentTypes';

const contracts: PageTypeContract[] = [
    {
        page_type: 'requirement_detail',
        label: '需求详情',
        page_context_required: true,
        supported_context_entities: ['requirement'],
        required_context_fields: ['page_context_id'],
        optional_context_fields: ['title', 'version'],
    },
    {
        page_type: 'project_detail',
        label: '项目详情',
        page_context_required: true,
        supported_context_entities: ['project'],
        required_context_fields: ['page_context_id'],
        optional_context_fields: ['title'],
    },
    {
        page_type: 'requirements_list',
        label: '需求列表',
        page_context_required: true,
        supported_context_entities: [],
        required_context_fields: ['page_context_id'],
        optional_context_fields: [],
    },
    {
        page_type: 'workbench',
        label: '工作台',
        page_context_required: false,
        supported_context_entities: [],
        required_context_fields: [],
        optional_context_fields: [],
    },
];

test('collectPageContext: global pages use requirements-list-shaped entity context', () => {
    const cases = [
        { pathname: '/', pageType: 'workbench', label: '工作台' },
        { pathname: '/skills', pageType: 'skill_hub', label: 'SkillHub' },
        {
            pathname: '/project-space/skills',
            pageType: 'skill_hub',
            label: 'SkillHub',
        },
        {
            pathname: '/knowledge-bases',
            pageType: 'knowledge_base_list',
            label: '上下文引擎',
        },
        {
            pathname: '/project-space/knowledge-bases',
            pageType: 'knowledge_base_list',
            label: '上下文引擎',
        },
        {
            pathname: '/agent-management',
            pageType: 'agent_management',
            label: 'AI 助手',
        },
    ];

    for (const item of cases) {
        const r = collectPageContext({
            pathname: item.pathname,
            currentUserRoles: ['PM', 'RD'],
        });
        assert.equal(r.context.page_type, item.pageType, item.pathname);
        assert.equal(r.context.page_context_id, 'global', item.pathname);
        assert.deepEqual(
            r.context.entity,
            {
                current_user_role: 'PM',
                current_user_roles: ['PM', 'RD'],
                filters: {},
            },
            item.pathname,
        );
        assert.equal(r.known, true, item.pathname);
        assert.equal(r.label, item.label, item.pathname);
        assert.equal(r.defaultDetached ?? false, false, item.pathname);
    }
});

test('collectPageContext: fallback and unknown routes default to no page association', () => {
    const paths = [
        '/admin/spaces',
        '/admin/role-management',
        '/create',
        '/topics/demo',
        '/metrics',
        '/completely-unknown-page',
    ];

    for (const pathname of paths) {
        const result = collectPageContext({ pathname });

        assert.equal(result.context.page_type, 'workbench', pathname);
        assert.equal(result.context.page_context_id, 'global', pathname);
        assert.equal(result.context.entity, undefined, pathname);
        assert.equal(result.known, true, pathname);
        assert.equal(result.label, '工作台', pathname);
        assert.equal(result.defaultDetached, true, pathname);
        assert.equal(
            resolveAgentContextDetached(false, result.defaultDetached),
            true,
            pathname,
        );
        assert.equal(
            validatePageContext(result.context, contracts, result.known).ok,
            true,
            pathname,
        );
    }

    const requirements = collectPageContext({
        pathname: '/project-space/requirements',
    });
    assert.equal(
        resolveAgentContextDetached(false, requirements.defaultDetached),
        false,
    );
});

// ---- T47：资源日历/迭代管理/视图管理/空间配置补齐专属 page_type（修 BUG-1748） ----
// 改前这四页统一落 buildDefaultDetachedWorkbenchContext()，上下文条显示"工作台"、
// defaultDetached=true；改后应各自有专属 page_type/label，且不再 defaultDetached。

test('T47: resource calendar, sprints, view management and space management get their own page_type', () => {
    const cases = [
        { pathname: '/project-space/resource-calendar', pageType: 'resource_calendar', label: '资源日历' },
        { pathname: '/project-space/resource-calendar/calendar-view-1', pageType: 'resource_calendar', label: '资源日历' },
        { pathname: '/project-space/sprints', pageType: 'sprint_management', label: '迭代管理' },
        { pathname: '/project-space/view-management', pageType: 'view_management', label: '视图管理' },
        { pathname: '/project-space/view-management/new', pageType: 'view_management', label: '视图管理' },
        { pathname: '/project-space/view-management/view-1', pageType: 'view_management', label: '视图管理' },
        { pathname: '/project-space/space-management', pageType: 'space_management', label: '空间配置' },
    ];

    for (const item of cases) {
        const r = collectPageContext({ pathname: item.pathname, currentUserRoles: ['PM'] });
        assert.equal(r.context.page_type, item.pageType, item.pathname);
        assert.equal(r.context.page_context_id, 'global', item.pathname);
        assert.equal(r.known, true, item.pathname);
        assert.equal(r.label, item.label, item.pathname);
        assert.equal(r.defaultDetached ?? false, false, item.pathname);
    }
});

test('collectPageContext: board requirement', () => {
    const r = collectPageContext({
        pathname: '/board/REQ-A',
        entityTitle: '支付链路重构',
    });
    assert.equal(r.context.page_type, 'requirement_detail');
    assert.equal(r.context.page_context_id, 'REQ-A');
    assert.equal(r.context.entity?.type, 'requirement_detail');
    assert.equal(r.context.entity?.id, 'REQ-A');
    assert.equal(r.context.entity?.title, '支付链路重构');
    assert.equal(r.label, '需求 · 支付链路重构');
    assert.doesNotMatch(r.label, /REQ-A/);
});

test('collectPageContext: project-space requirements path', () => {
    const r = collectPageContext({
        pathname: '/project-space/requirements/req_123',
        search: '?spaceId=space_001',
    });
    assert.equal(r.context.page_type, 'requirement_detail');
    assert.equal(r.context.page_context_id, 'req_123');
    assert.equal(r.context.entity?.space_id, 'space_001');
    assert.equal(r.known, true);
});

test('collectPageContext: project detail', () => {
    const r = collectPageContext({
        pathname: '/project-space/projects/PROJ-P',
        search: '?spaceId=space_001',
        entityTitle: '核心交易',
    });
    assert.equal(r.context.page_type, 'project_detail');
    assert.equal(r.context.page_context_id, 'PROJ-P');
    assert.equal(r.context.entity?.type, 'project_detail');
    assert.equal(r.context.entity?.space_id, 'space_001');
    assert.ok(r.label.includes('核心交易'));
});

test('collectPageContext: project-space projects list carries its space', () => {
    const r = collectPageContext({
        pathname: '/project-space/projects',
        search: '?spaceId=space_001',
    });
    assert.equal(r.context.page_type, 'project_list');
    assert.equal(r.context.page_context_id, 'space_001');
    assert.equal(r.context.entity?.type, 'project_list');
    assert.equal(r.context.entity?.id, 'space_001');
    assert.equal(r.context.entity?.space_id, 'space_001');
    assert.equal(r.label, '项目管理');
    assert.equal(r.known, true);
});

test('collectPageContext: requirements list includes space and filters', () => {
    const r = collectPageContext({
        pathname: '/project-space/requirements',
        // 原用例用 previewRequirementId 验证"非白名单参数不进 filters"；T41 起该参数有了
        // 新语义（抽屉打开的需求 → 绑定为需求详情上下文，见下方专项用例），
        // 这里换成另一个同样不在白名单里的参数，保持本用例原本的断言意图不变。
        search: '?spaceId=space_001&status=active&title=pay&page=2&groupBy=project',
        spaceName: '研发协同空间',
        currentUserRoles: ['PM', 'RD'],
    });
    assert.equal(r.context.page_type, 'requirements_list');
    assert.equal(r.context.page_context_id, 'space_001');
    assert.deepEqual(r.context.entity, {
        type: 'requirements_list',
        id: 'space_001',
        current_user_role: 'PM',
        current_user_roles: ['PM', 'RD'],
        space_id: 'space_001',
        space_name: '研发协同空间',
        filters: {
            status: 'active',
            title: 'pay',
            page: '2',
        },
    });
    assert.equal(r.label, '需求列表');
    assert.doesNotMatch(r.label, /space_001/);
});

test('collectPageContext: space-aware details include the readable space name', () => {
    const r = collectPageContext({
        pathname: '/project-space/projects/PROJ-P',
        search: '?spaceId=space_001',
        spaceName: '研发协同空间',
    });

    assert.equal(r.context.entity?.space_id, 'space_001');
    assert.equal(r.context.entity?.space_name, '研发协同空间');
});

test('collectPageContext: requirements-v2 list carries its space', () => {
    const r = collectPageContext({
        pathname: '/project-space/requirements-v2',
        search: '?spaceId=space_002',
    });

    assert.equal(r.context.page_type, 'requirements_list');
    assert.equal(r.context.page_context_id, 'space_002');
    assert.equal(r.context.entity?.space_id, 'space_002');
});

test('collectPageContext: bug list and detail routes carry their space', () => {
    const list = collectPageContext({
        pathname: '/project-space/bugs',
        search: '?spaceId=space_003',
    });
    assert.equal(list.context.page_type, 'bug_list');
    assert.equal(list.context.page_context_id, 'space_003');
    assert.equal(list.context.entity?.space_id, 'space_003');

    const detail = collectPageContext({
        pathname: '/project-space/bugs/BUG-1',
        search: '?spaceId=space_003',
    });
    assert.equal(detail.context.page_type, 'bug_detail');
    assert.equal(detail.context.page_context_id, 'BUG-1');
    assert.equal(detail.context.entity?.type, 'bug_detail');
    assert.equal(detail.context.entity?.id, 'BUG-1');
    assert.equal(detail.context.entity?.space_id, 'space_003');
});

test('collectPageContext: explicit fallback space is used before URL synchronization', () => {
    const r = collectPageContext({
        pathname: '/project-space/projects/PROJ-P',
        spaceId: 'space_saved',
    });

    assert.equal(r.context.entity?.space_id, 'space_saved');
});

test('resolveAgentMessageContext removes page-specific fields when detached', () => {
    const resolveAgentMessageContext = (
        pageContextModule as unknown as {
            resolveAgentMessageContext?: (
                context: PageContext,
                detached: boolean,
            ) => PageContext;
        }
    ).resolveAgentMessageContext;

    assert.equal(typeof resolveAgentMessageContext, 'function');

    const requirementContext: PageContext = {
        page_type: 'requirement_detail',
        page_context_id: 'REQ-A',
        entity: {
            type: 'requirement',
            id: 'REQ-A',
            title: '支付链路重构',
            space_id: 'space_001',
        },
    };

    assert.deepEqual(
        resolveAgentMessageContext!(requirementContext, false),
        requirementContext,
    );
    // 2026-09-20 有意推翻此前的断言：解绑后**空间要留下**。
    // 原断言把「解绑 = 连 space_id 一起丢」钉成了不变量，而 pre 实测证明那会让解绑后的
    // 写操作因为定不了空间被服务端整批拒绝（批次票还被扣光，用户被迫确认两次）。
    // 解绑要摘掉的是「当前页面关联的那个业务实体」，不是「用户在哪个空间」——后者是全局状态。
    assert.deepEqual(resolveAgentMessageContext!(requirementContext, true), {
        page_type: 'workbench',
        page_context_id: 'global',
        entity: { space_id: 'space_001' },
    });
});

test('validatePageContext: requirement needs id', () => {
    const bad = validatePageContext(
        { page_type: 'requirement_detail', page_context_id: '' },
        contracts,
    );
    assert.equal(bad.ok, false);
    assert.equal(bad.reason, '当前页面上下文不完整，请刷新后重试');

    const good = validatePageContext(
        { page_type: 'requirement_detail', page_context_id: 'REQ-A' },
        contracts,
    );
    assert.equal(good.ok, true);
});

test('validatePageContext never exposes protocol field names or technical values', () => {
    const results = [
        validatePageContext(
            { page_type: 'requirements_list', page_context_id: '' },
            contracts,
        ),
        validatePageContext(
            { page_type: 'not_supported', page_context_id: 'x' },
            contracts,
        ),
        validatePageContext(
            {
                page_type: 'requirement_detail',
                page_context_id: 'REQ-A',
                entity: { type: 'project', id: 'PROJ-A' },
            },
            contracts,
        ),
    ];

    for (const result of results) {
        assert.equal(result.ok, false);
        assert.doesNotMatch(
            result.reason ?? '',
            /page_type|page_context_id|entity\.|requirements_list|not_supported|requirement_detail/,
        );
    }
});

test('validatePageContext: workbench optional context', () => {
    const r = validatePageContext(
        { page_type: 'workbench', page_context_id: 'global' },
        contracts,
    );
    assert.equal(r.ok, true);
});

test('validatePageContext: empty contracts pass-through', () => {
    const r = validatePageContext(
        { page_type: 'anything', page_context_id: 'x' },
        null,
    );
    assert.equal(r.ok, true);
});

// ---- T41：详情抽屉打开时的上下文自动绑定 ----
// 背景：抽屉不换路由，只往 query 里塞 requirementId/bugId/projectId，
// 改动前一律落到列表上下文——用户正看着一条需求，助手却以为在看列表。

test('T41: requirements list with drawer open binds to that requirement', () => {
    const r = collectPageContext({
        pathname: '/project-space/requirements',
        search: '?spaceId=space_001&requirementId=req-42',
        spaceName: '研发协同空间',
    });
    assert.equal(r.context.page_type, 'requirement_detail');
    assert.equal(r.context.page_context_id, 'req-42');
    assert.equal(r.context.entity?.id, 'req-42');
    assert.equal(r.context.entity?.space_id, 'space_001');
    assert.equal(r.known, true);
});

test('T41: drawer binding accepts all three historical param names', () => {
    for (const param of ['requirementId', 'previewRequirementId', 'previewId']) {
        const r = collectPageContext({
            pathname: '/project-space/requirements',
            search: `?spaceId=space_001&${param}=req-legacy`,
        });
        assert.equal(r.context.page_type, 'requirement_detail', `${param} should bind`);
        assert.equal(r.context.page_context_id, 'req-legacy');
    }
});

test('T41: closing the drawer falls back to the list context', () => {
    const r = collectPageContext({
        pathname: '/project-space/requirements',
        search: '?spaceId=space_001&status=active',
    });
    assert.equal(r.context.page_type, 'requirements_list');
    assert.equal(r.context.page_context_id, 'space_001');
});

test('T41: switching drawers follows the newest requirement', () => {
    const first = collectPageContext({
        pathname: '/project-space/requirements',
        search: '?spaceId=space_001&requirementId=req-a',
    });
    const second = collectPageContext({
        pathname: '/project-space/requirements',
        search: '?spaceId=space_001&requirementId=req-b',
    });
    assert.equal(first.context.page_context_id, 'req-a');
    assert.equal(second.context.page_context_id, 'req-b');
});

test('T41: work item deep link rides along for disambiguation', () => {
    const r = collectPageContext({
        pathname: '/project-space/requirements',
        search: '?spaceId=space_001&requirementId=req-42&workItemId=wi-7',
    });
    assert.equal(r.context.page_type, 'requirement_detail');
    assert.equal(r.context.entity?.work_item_id, 'wi-7');
});

test('T41: no work item key when the deep link is absent', () => {
    const r = collectPageContext({
        pathname: '/project-space/requirements',
        search: '?spaceId=space_001&requirementId=req-42',
    });
    assert.equal('work_item_id' in (r.context.entity ?? {}), false);
});

test('T41: fullscreen requirement route still carries work item id', () => {
    const r = collectPageContext({
        pathname: '/project-space/requirements/req-42',
        search: '?spaceId=space_001&workItemId=wi-9',
    });
    assert.equal(r.context.page_type, 'requirement_detail');
    assert.equal(r.context.page_context_id, 'req-42');
    assert.equal(r.context.entity?.work_item_id, 'wi-9');
});

test('T41: bug list with drawer open binds to that bug', () => {
    const r = collectPageContext({
        pathname: '/project-space/bugs',
        search: '?spaceId=space_001&bugId=bug-7',
    });
    assert.equal(r.context.page_type, 'bug_detail');
    assert.equal(r.context.page_context_id, 'bug-7');
});

test('T41: project list with drawer open binds to that project', () => {
    const r = collectPageContext({
        pathname: '/project-space/projects',
        search: '?spaceId=space_001&projectId=proj-3',
    });
    assert.equal(r.context.page_type, 'project_detail');
    assert.equal(r.context.page_context_id, 'proj-3');
});

test('T41: bug list without drawer stays a list', () => {
    const r = collectPageContext({
        pathname: '/project-space/bugs',
        search: '?spaceId=space_001',
    });
    assert.equal(r.context.page_type, 'bug_list');
});

// 2026-09-20 pre 实测：在工作台批量建 10 条 Bug，业务线留空时服务端要求能确定所属空间，
// 而信封里没有 space_id——整批被拒、一条没写，批次票还被扣光，用户被迫确认两次。
// 空间在左侧选择器里一直是选中的，只是全局页面没把它放进信封。
test('工作台等全局页面要带上当前空间', () => {
    for (const pathname of ['/', '/skills', '/knowledge-bases', '/agent-management']) {
        const { context } = collectPageContext({
            pathname,
            search: '',
            spaceId: 'sp-测试空间',
            spaceName: '测试空间',
        });
        assert.equal(context.page_context_id, 'global', `${pathname} 仍是全局页面`);
        assert.equal(context.entity?.space_id, 'sp-测试空间', `${pathname} 缺 space_id`);
        assert.equal(context.entity?.space_name, '测试空间', `${pathname} 缺 space_name`);
    }
});

// 没有空间时不要凭空造一个键出来。
test('取不到空间时全局页面不带空字段', () => {
    const { context } = collectPageContext({ pathname: '/', search: '', spaceId: '', spaceName: null });
    assert.equal(context.entity?.space_id, undefined);
    assert.equal(context.entity?.space_name, undefined);
});

// 解绑移除的是"页面级关联"，不该把"当前在哪个空间"也抹掉——
// 否则解绑之后的写操作同样会因为定不了空间而整批被拒。
test('解绑后仍保留当前空间', () => {
    const bound: PageContext = {
        page_type: 'requirement_detail',
        page_context_id: 'req-1',
        entity: { type: 'requirement', id: 'req-1', space_id: 'sp-1', space_name: '测试空间' },
    };
    const detached = pageContextModule.resolveAgentMessageContext(bound, true);
    assert.equal(detached.page_type, 'workbench');
    assert.equal(detached.page_context_id, 'global');
    assert.equal(detached.entity?.space_id, 'sp-1');
    assert.equal(detached.entity?.space_name, '测试空间');
    // 页面级关联确实被摘掉了
    assert.equal(detached.entity?.id, undefined);
    assert.equal(detached.entity?.type, undefined);
});
