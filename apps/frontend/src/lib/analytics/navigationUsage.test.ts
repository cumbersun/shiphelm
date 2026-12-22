import { afterEach, beforeEach, expect, it, vi } from 'vitest';

vi.mock('./usage', () => ({ trackUsage: vi.fn(), usageId: () => crypto.randomUUID() }));

async function openDocument(path: string, type: PerformanceNavigationTiming['type'] = 'navigate') {
    history.replaceState(null, '', path);
    vi.stubGlobal('performance', { getEntriesByType: () => [{ type }] });
    vi.resetModules();
    const navigation = await import('./navigationUsage');
    navigation.beginDocumentArrival();
    return navigation;
}

beforeEach(() => sessionStorage.clear());
afterEach(() => {
    history.replaceState(null, '', '/');
    vi.unstubAllGlobals();
});

it.each(['workbench', 'search'])('放弃 %s 详情后再次独立打开同一对象计直接到达', async source => {
    const navigation = await openDocument('/');
    const path = '/?requirement=A';
    navigation.markNavigation(path, source);
    history.replaceState(null, '', path);
    navigation.cancelAbandonedArrival();
    expect(navigation.pageArrival('/', '/').nav_source).toBe(source);

    history.replaceState(null, '', '/');
    navigation.cancelAbandonedArrival();
    history.replaceState(null, '', '/project-space/requirements?previewRequirementId=A');
    expect(navigation.pageArrival(location.pathname, '/project-space/requirements').nav_source).toBe('direct');
});

it('分享链接经过登录回跳后，仍能关联同一次到达', async () => {
    const path = '/board/A?cd_entry=share';
    const navigation = await openDocument(path);
    const first = navigation.pageArrival(location.pathname, '/board/:id');
    expect(first.nav_source).toBe('share');
    history.replaceState(null, '', '/login');
    navigation.cancelAbandonedArrival();
    const resumed = await openDocument('/board/A');
    expect(resumed.pageArrival(location.pathname, '/board/:id')).toEqual(first);
});

it.each([
    ['navigate', 'search'], ['reload', 'direct'], ['back_forward', 'direct'],
] as const)('搜索列表的 %s 文档访问归为 %s', async (type, source) => {
    const navigation = await openDocument('/project-space/projects?cd_entry=search', type);
    expect(navigation.pageArrival(location.pathname, '/project-space/projects').nav_source).toBe(source);
});

it.each([
    ['/project-space/resource-calendar', 'resource-calendar'],
    ['/project-space/view-management', 'view-management'],
])('为 %s 的视图使用固定业务模块', async (base, module) => {
    const navigation = await openDocument(base + '/123');
    expect(navigation.pageArrival(location.pathname, base + '/:viewId')).toMatchObject({
        target_module: module, arrival_kind: 'page',
    });
});
