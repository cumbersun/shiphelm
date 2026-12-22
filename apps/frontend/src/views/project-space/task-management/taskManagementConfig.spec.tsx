import { renderToStaticMarkup } from 'react-dom/server';
import { missionToTask } from './missionTaskGateway';
import type { MissionData } from '@/api/taskMissionApi';
import { test, expect, vi } from 'vitest';
import { createTaskManagementConfig } from './taskManagementConfig';
import { createTaskFake } from './taskManagementFake';
import { newTaskDraft, type IndependentTask } from './taskManagementModel';
vi.mock('@/ui', () => ({ Tag: () => null }));
const context = { spaceId: 's', userId: 'me', userName: '我' };
test('查询适配先过滤再分页，分组统计与列表一致', async () => {
    const gateway = createTaskFake();
    for (let i = 0; i < 5; i++) await gateway.create(context, { ...newTaskDraft(context), title: `任务 ${i}`, priority: i < 3 ? 'P1' : 'P2', businessLineId: 'demo-business' });
    const config = createTaskManagementConfig(gateway, context, await gateway.options(context));
    const query = { filter: { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: 'priority', op: 'eq' as const, value: 'P1' }] }, groupBy: ['priority'] };
    const page = await config.query({ config: query, page: 2, pageSize: 2 });
    expect(page.total).toBe(3); expect(page.list).toHaveLength(1);
    const groups = await config.queryGroups!({ config: query });
    expect(groups.groups[0].count).toBe(3);
    const excluded = await config.query({ config: query, pageSize: 20, groupPath: [{ key: 'priority', value: 'P2' }] });
    expect(excluded.list).toHaveLength(0);
    expect(config.searchPlaceholder).toBe('搜索任务名称');
    expect(config.allowSaveSystemViews).toBe(true);
    const first = await config.query({ config: query, pageSize: 2 });
    const next = await config.query({ config: query, pageSize: 2, cursor: first.nextCursor });
    expect(next.list).toHaveLength(1);
    expect(first.list.some(row => row.id === next.list[0].id)).toBe(false);
    expect(next.hasMore).toBe(false);
});
test('存为视图完整恢复列、排序、分组和关系条件', async () => {
    const gateway = createTaskFake();
    const config = createTaskManagementConfig(gateway, context, await gateway.options(context));
    const payload = { name: '我关注的高优先级', visibility: 'private' as const, config: { baseView: 'following', sort: [{ field: 'priority', order: 'asc' as const }], groupBy: ['status'], columns: { visible: ['title', 'priority'], order: ['priority', 'title'], widths: { title: 300 } } } };
    const view = await config.views!.create(payload, {});
    expect((await config.views!.fetch({}))[0].config).toEqual(payload.config);
    await config.views!.update(view.id, { name: '改名' }, {});
    expect((await config.views!.fetch({}))[0].name).toBe('改名');
    await config.views!.delete(view.id, {});
    expect(await config.views!.fetch({})).toHaveLength(0);
});

vi.mock('@gate/gate-ui', () => ({ Tooltip: ({ children }: any) => <>{children}</>, Avatar: ({ src, alt }: { src?: string; alt?: string }) => <img src={src} alt={alt} /> }));

test('人员列使用任务接口中的姓名和头像，不依赖首批人员选项', async () => {
    const gateway = createTaskFake();
    const row = missionToTask({
        ...newTaskDraft(context), id: 'mission', spaceId: 's', missionNo: 'MIS-1',
        createdBy: 'creator-id', creator: { userId: 'creator-id', username: '创建者张三', avatarUrl: '/creator.png', memberType: '' },
        members: [{ userId: 'owner-id', userKey: '经办李四', avatarUrl: '/owner.png', memberType: 'OWNER' }],
        businesses: [], createdAt: '2026-09-18', updatedAt: '2026-09-18',
    } as unknown as MissionData, context);
    const config = createTaskManagementConfig(gateway, context, { users: [], businessLines: [], iterations: [], canCreate: true });
    for (const [key, name, avatar] of [['creatorId', '创建者张三', '/creator.png'], ['assigneeId', '经办李四', '/owner.png']]) {
        const html = renderToStaticMarkup(<>{config.columns.find(column => column.key === key)!.render!(row)}</>);
        expect(html).toContain(name);
        expect(html).toContain(`src="${avatar}"`);
        expect(html).not.toContain(row[key as 'creatorId' | 'assigneeId']);
    }
});

test('系统验收任务创建人显示 Codrive 与网页图标', () => {
    const config = createTaskManagementConfig(createTaskFake(), context, { users: [], businessLines: [], iterations: [], canCreate: true });
    const row = { ...newTaskDraft(context), taskType: 'acceptance', creatorId: '', creatorName: '系统' } as IndependentTask;
    const html = renderToStaticMarkup(<>{config.columns.find(column => column.key === 'creatorId')!.render!(row)}</>);
    expect(html).toContain('Codrive');
    expect(html).toContain('src="/logo-favicon.png"');
    expect(html).not.toContain('系统');
});

test('旧任务从人员选项补齐姓名和头像，未分配时显示空值', async () => {
    const gateway = createTaskFake();
    const row = await gateway.create(context, { ...newTaskDraft(context), title: '旧任务', businessLineId: 'demo-business' });
    const config = createTaskManagementConfig(gateway, context, { users: [{ value: 'me', label: '当前用户', avatarUrl: '/me.png' }], businessLines: [], iterations: [], canCreate: true });
    const render = config.columns.find(column => column.key === 'assigneeId')!.render!;
    const html = renderToStaticMarkup(<>{render(row)}</>);
    expect(html).toContain('当前用户');
    expect(html).toContain('src="/me.png"');
    expect(renderToStaticMarkup(<>{render({ ...row, assigneeId: '' })}</>)).toContain('查看任务详情：未分配');
});

test('演示列表复检列默认隐藏，但仍可以手动选择显示', async () => {
    const { normalizeEntityViewConfig } = await import('@/components/advanced-entity/advancedEntityModel');
    const config = createTaskManagementConfig(createTaskFake(), context, {users: [], businessLines: [], iterations: [], canCreate: true});
    for (const view of config.systemViews) {
        expect(view.config.columns!.visible).not.toContain('taskType');
        expect(view.config.columns!.visible).not.toContain('acceptanceResult');
    }
    const selected = normalizeEntityViewConfig({columns: {visible: ['title', 'taskType', 'acceptanceResult'], order: ['title', 'taskType', 'acceptanceResult'], widths: {}}}, config.columns);
    expect(selected.columns!.visible).toEqual(['title', 'taskType', 'acceptanceResult']);
});
