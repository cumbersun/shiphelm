import { beforeEach, expect, test, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi';
import { loadTaskQueryConfig } from './taskQueryConfig';
const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn(), delete: vi.fn() }));
vi.mock('@/utils/request', async (original) => ({ ...await original<object>(), request: api }));
const context = { spaceId: 'space-1', userId: 'me', userName: '我' };
const viewContext = { spaceId: context.spaceId, currentUserId: 'me', currentUserName: '我' };
const field = (key: string, dataType: string, jsonPath?: string) => ({ key, label: key, dataType, capability: { filterable: true, filterUIVisible: true, sortable: true, groupable: true, columnable: Boolean(jsonPath), operators: ['equals', 'contains', 'in', 'is_empty'].map(operator => ({ operator })) }, ...(jsonPath ? { columnDisplay: { jsonPath } } : {}) });
const schema: QueryPlatformSchema = { entity: 'mission', fieldGroups: [{ dataType: 'text', displayName: '字段', description: '', fields: [
    field('title', 'text', '$.title'), field('status', 'enum', '$.status'), field('created_by', 'user', '$.createdBy'), field('assignee_user', 'user', '$.members[memberType=OWNER].userId'), field('created_at', 'date', '$.createdAt'), field('mine_created', 'mine'), field('mine_participated', 'mine'), field('mine_watching', 'mine'),
] }] };
const dto = { id: 'view-1', name: '任务视图', entity: 'mission', scope: 'personal', visibility: 'custom', enableWrite: true, filter: { field: 'status', operator: 'equals', value: 'in_progress' } };
beforeEach(() => {
    vi.clearAllMocks();
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/query/schema' ? schema : { list: [dto] } }));
    api.post.mockResolvedValue({ data: { entity: 'mission', items: [], pagination: { page: 2, pageSize: 20, total: 345, hasMore: true, nextCursor: 'next' } } });
});
test('reads lead business through schema filters and does not duplicate the schema estimate column', async () => {
    const currentSchema = structuredClone(schema);
    currentSchema.fieldGroups[0].fields.push(
        { ...field('lead_business', 'text', '$.businesses[businessType=LEAD].businessId'), columnDisplay: { jsonPath: '$.businesses[businessType=LEAD].businessId', dictKey: 'lead_business' } },
        field('estimate_days', 'number', '$.estimateDays'),
    );
    api.get.mockResolvedValue({ data: currentSchema });
    const config = await loadTaskQueryConfig(context);
    api.post.mockResolvedValueOnce({ data: { items: [{ id: 'm1', title: '任务', priority: 'P2', status: 'pending', estimateDays: 0, businesses: [{ businessType: 'COLLABORATION', businessId: 'other' }, { businessType: 'LEAD', businessId: 'lead' }] }], dicts: { lead_business: { lead: '主导业务线名称' } }, pagination: { page: 1, pageSize: 20, total: 1 } } });
    const result = await config.query({ ...viewContext, config: {}, pageSize: 20 });
    expect(result.list[0].queryColumnValues).toMatchObject({ lead_business: '主导业务线名称', estimate_days: '0' });
    expect(result.list[0].queryBusinessValues?.lead_business).toEqual([{ id: 'lead', label: '主导业务线名称' }]);
    expect(config.columns.filter(column => ['estimate', 'estimate_days'].includes(column.key)).map(column => column.key)).toEqual(['estimate_days']);
});
test('loads mission schema and sends search, filter, sort and pagination to query/search', async () => {
    const config = await loadTaskQueryConfig(context);
    expect(api.get).toHaveBeenCalledWith('/api/query/schema', { params: { entity: 'mission' } });
    expect(config.fields.map(item => item.key)).toEqual(schema.fieldGroups[0].fields.map(item => item.key));
    const result = await config.query({ ...viewContext, page: 2, pageSize: 20, config: { keyword: '修复', filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'status', op: 'eq', value: 'in_progress' }] }, sort: [{ field: 'created_at', order: 'desc' }] } });
    expect(api.post).toHaveBeenCalledWith('/api/query/search', expect.objectContaining({ entity: 'mission', spaceId: 'space-1', page: 2, pageSize: 20, sort: [{ key: 'created_at', direction: 'desc' }], filter: { logic: 'and', children: expect.arrayContaining([expect.objectContaining({ field: 'title', operator: 'contains', value: '修复' })]) } }), undefined);
    expect(result).toMatchObject({ total: 345, page: 2, hasMore: true, nextCursor: 'next' });
    expect(api.get.mock.calls.some(([url]) => url === '/api/missions')).toBe(false);
});
test('keeps the estimate fallback for older schemas', async () => {
    const config = await loadTaskQueryConfig(context);
    expect(config.columns.filter(column => column.key === 'estimate')).toHaveLength(1);
});
test('schema filters preserve role selection and handle absent business data', async () => {
    const { readSafeJsonPath } = await import('@/components/advanced-entity/queryViewPageModel');
    expect(readSafeJsonPath({ roles: [{ roleKey: 'DEV', id: 'dev' }, { roleKey: 'PMO', id: 'pmo' }] }, '$.roles[roleKey=PMO|PDO].id')).toBe('pmo');
    expect(readSafeJsonPath({ businesses: [] }, '$.businesses[businessType=LEAD].businessId')).toBeUndefined();
    expect(readSafeJsonPath({ members: [{ memberType: 'OWNER', userId: 'owner' }] }, '$.members[memberType=OWNER].userId')).toBe('owner');
});
test('clears search and sends mine filters and opaque group cursors', async () => {
    const config = await loadTaskQueryConfig(context);
    await config.query({ ...viewContext, cursor: 'opaque-cursor', pageSize: 20, groupPath: [{ key: 'status', value: 'pending' }], config: { keyword: '', baseView: 'mine_watching' } });
    expect(api.post).toHaveBeenLastCalledWith('/api/query/search', expect.objectContaining({ cursor: 'opaque-cursor', filter: { logic: 'and', children: [{ field: 'mine_watching', operator: 'equals', value: true }, { field: 'status', operator: 'equals', value: 'pending' }] } }), undefined);
    expect(config.systemViews.map(view => view.name)).toEqual(['全部', '我创建的', '我参与的', '我关注的']);
});
test('groups through the server instead of loading all missions', async () => {
    const config = await loadTaskQueryConfig(context);
    api.post.mockResolvedValueOnce({ data: { groups: [{ key: 'status', value: 'pending', count: 345 }], dicts: {} } });
    expect(await config.queryGroups!({ ...viewContext, config: { groupBy: ['status'] } })).toMatchObject({ groups: [{ count: 345 }] });
    expect(api.post).toHaveBeenLastCalledWith('/api/query/groups', expect.objectContaining({ entity: 'mission', groupBy: [{ key: 'status' }] }), undefined);
});
test('persists, reloads, updates and deletes views through query/views', async () => {
    const config = await loadTaskQueryConfig(context);
    expect(await config.views!.fetch(viewContext)).toMatchObject([{ id: 'view-1', entity: 'tasks' }]);
    expect(api.get).toHaveBeenLastCalledWith('/api/query/views', expect.objectContaining({ params: expect.objectContaining({ entity: 'mission', spaceId: 'space-1' }) }));
    api.post.mockResolvedValueOnce({ data: dto });
    await config.views!.create({ name: '任务视图', visibility: 'private', config: { baseView: 'mine_created' } }, viewContext);
    expect(api.post).toHaveBeenLastCalledWith('/api/query/views', expect.objectContaining({ entity: 'mission', filter: { field: 'mine_created', operator: 'equals', value: true } }));
    api.patch.mockResolvedValueOnce({ data: { ...dto, name: '新名称' } });
    await config.views!.update('view-1', { name: '新名称' }, viewContext);
    expect(api.patch).toHaveBeenLastCalledWith('/api/query/views/view-1', { name: '新名称' });
    await config.views!.delete('view-1', viewContext);
    expect(api.delete).toHaveBeenCalledWith('/api/query/views/view-1');
});
test('preserves creator and assignee names and avatars from mission search results', async () => {
    const config = await loadTaskQueryConfig(context);
    api.post.mockResolvedValueOnce({ data: { items: [{ id: 'm1', title: '任务', priority: 'P1', status: 'pending', createdBy: 'creator', createdAt: '2026-09-21', updatedAt: '2026-09-21', creator: { username: '创建人名字', avatarUrl: '/creator.png' }, members: [{ userId: 'owner', memberType: 'OWNER', username: '经办人名字', avatarUrl: '/owner.png' }] }], pagination: { page: 1, pageSize: 20, total: 1, hasMore: false } } });
    const result = await config.query({ ...viewContext, config: {}, pageSize: 20 });
    const row = result.list[0];
    expect(row).toMatchObject({ id: 'm1', spaceId: 'space-1', assigneeName: '经办人名字', creatorName: '创建人名字' });
    render(<>{config.columns.find(column => column.key === 'created_by')!.render!(row)}{config.columns.find(column => column.key === 'assignee_user')!.render!(row)}</>);
    expect(screen.getByText('创建人名字')).toBeTruthy();
    expect(screen.getByText('经办人名字')).toBeTruthy();
    expect(row).toMatchObject({ creatorAvatarUrl: '/creator.png', assigneeAvatarUrl: '/owner.png' });
});
test('propagates query failure without falling back to a full mission scan', async () => {
    const config = await loadTaskQueryConfig(context);
    api.post.mockRejectedValueOnce(new Error('查询失败'));
    await expect(config.query({ ...viewContext, config: {}, pageSize: 20 })).rejects.toThrow('查询失败');
    expect(api.get.mock.calls.some(([url]) => url === '/api/missions')).toBe(false);
});

test('maps mission views to task management and writes the supported mission entity', async () => {
    const { queryEntityToFrontendEntity, frontendEntityToQueryEntity } = await import('@/components/advanced-entity/queryViewPageModel');
    expect(queryEntityToFrontendEntity('mission')).toBe('tasks');
    expect(frontendEntityToQueryEntity('tasks')).toBe('mission');
});

test('loads filter choices from the schema value provider', async () => {
    const optionSchema = structuredClone(schema);
    optionSchema.fieldGroups[0].fields.find(item => item.key === 'status')!.valueProvider = {
        endpoint: '/api/query/options?entity=mission&fieldKey=status',
        optionMapping: { listPath: '$.items[*]', valuePath: 'value', displayNamePath: 'displayName' },
    };
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/query/schema' ? optionSchema : { items: [{ value: 'pending', displayName: '待启动' }] } }));
    const config = await loadTaskQueryConfig(context);
    expect(await config.loadFilterOptions!('status')).toMatchObject([{ value: 'pending', label: '待启动' }]);
    expect(api.get).toHaveBeenLastCalledWith('/api/query/options?entity=mission&fieldKey=status');
});

test('自定义任务视图只在视图管理展示', async () => {
    const config = await loadTaskQueryConfig(context);
    expect(config.showSavedViewsInList).toBe(false);
});

test('视图管理创建与读取任务视图统一使用后端 mission 实体', async () => {
    const { createAllQueryEntityViewStore } = await import('../requirementManagementQueryAdapter');
    const store = createAllQueryEntityViewStore();
    api.post.mockResolvedValueOnce({ data: dto });
    const created = await store.create({ entity: 'tasks', name: '任务视图', visibility: 'private', config: { baseView: 'all', pageSize: 20 } }, viewContext);
    expect(created).toMatchObject({ id: 'view-1', entity: 'tasks' });
    expect(api.post).toHaveBeenLastCalledWith('/api/query/views', expect.objectContaining({ entity: 'mission', spaceId: 'space-1' }));
    expect(await store.fetch(viewContext)).toMatchObject([{ id: 'view-1', entity: 'tasks' }]);
});

test('renders optional planned dates as dates and keeps ordinary title routing', async () => {
    const currentSchema = structuredClone(schema);
    currentSchema.fieldGroups[0].fields.push(field('planned_start_at', 'date', '$.plannedStartAt'));
    api.get.mockResolvedValue({ data: currentSchema });
    const config = await loadTaskQueryConfig(context);
    api.post.mockResolvedValueOnce({ data: { items: [{ id: 'm1', title: '任务标题', priority: 'P2', status: 'pending', plannedStartAt: '2026-11-03T00:00:00Z' }], pagination: { page: 1, pageSize: 20, total: 1 } } });
    const result = await config.query({ ...viewContext, config: {}, pageSize: 20 });
    const row = result.list[0];
    const { container } = render(<>{config.columns.find(column => column.key === 'planned_start_at')!.render!(row)}</>);
    expect(container.querySelector('time')?.textContent).toBe('2026-11-03');
    expect(config.getDetailPath(row, { locationPath: '', locationSearch: '' })).toBe('/project-space/tasks?spaceId=space-1&independentTask=m1');
});

test('系统验收任务列表显示系统创建人，使用上海排他截止日而非通用日期格式', async () => {
    const dates = structuredClone(schema);
    dates.fieldGroups[0].fields.push(field('planned_start_at', 'date', '$.plannedStartAt'), field('planned_end_at', 'date', '$.plannedEndAt'));
    api.get.mockResolvedValue({data: dates});
    const config = await loadTaskQueryConfig(context);
    api.post.mockResolvedValueOnce({data: {items: [{id: 'review', taskType: 'acceptance', title: '验收联调', priority: 'P2', status: 'pending', createdBy: '',
        plannedStartAt: '2026-11-01T16:00:00Z', plannedEndAt: '2026-11-09T16:00:00Z', businesses: [], members: []}], pagination: {page: 1, pageSize: 20, total: 1}}});
    const result = await config.query({...viewContext, config: {}, pageSize: 20});
    const row = result.list[0];
    render(<>{['created_by', 'planned_start_at', 'planned_end_at'].map(key => <div key={key}>{config.columns.find(column => column.key === key)!.render!(row)}</div>)}</>);
    expect(screen.getByText('系统')).toBeTruthy();
    expect(screen.getByText('2026-11-02')).toBeTruthy();
    expect(screen.getByText('2026-11-09')).toBeTruthy();
    expect(screen.queryByText('2026-11-10')).toBeNull();
});

test('复检列默认隐藏，保留列配置选项、筛选和分组能力', async () => {
    const { normalizeEntityViewConfig } = await import('@/components/advanced-entity/advancedEntityModel');
    const currentSchema = structuredClone(schema);
    currentSchema.fieldGroups[0].fields.unshift(field('task_type', 'enum', '$.taskType'), field('acceptance_result', 'enum', '$.acceptanceResult'));
    api.get.mockResolvedValue({data: currentSchema});
    const config = await loadTaskQueryConfig(context);
    for (const view of config.systemViews) {
        const normalized = normalizeEntityViewConfig(view.config, config.columns);
        expect(normalized.columns!.visible).not.toContain('task_type');
        expect(normalized.columns!.visible).not.toContain('acceptance_result');
        expect(normalized.columns!.visible).toContain('title');
    }
    for (const key of ['task_type', 'acceptance_result']) {
        expect(config.columns.find(column => column.key === key)).toMatchObject({defaultVisible: false, groupable: true});
        expect(config.fields.some(item => item.key === key && item.operators.length)).toBe(true);
    }
    const selected = normalizeEntityViewConfig({columns: {visible: ['title', 'task_type', 'acceptance_result'], order: ['title', 'task_type', 'acceptance_result'], widths: {task_type: 180}}}, config.columns);
    expect(selected.columns!.visible).toEqual(['title', 'task_type', 'acceptance_result']);
});

test.each([{visible: ['title', 'acceptance_result', 'task_type']}, {visible: ['title', 'status']}])('已有用户列配置原样保留且不重写存储 %j', async ({visible}) => {
    const { loadEntityListPreferences, saveEntityListPreferences, buildEntityListPreferenceStorageKey } = await import('@/components/advanced-entity/entityListPreferenceStorage');
    const currentSchema = structuredClone(schema);
    currentSchema.fieldGroups[0].fields.push(field('task_type', 'enum', '$.taskType'), field('acceptance_result', 'enum', '$.acceptanceResult'));
    api.get.mockResolvedValue({data: currentSchema});
    const config = await loadTaskQueryConfig(context);
    const preferenceContext = {entity: 'tasks' as const, spaceId: 'space-1', currentUserId: 'me', viewId: 'all'};
    const columns = {visible, order: config.columns.map(column => column.key).reverse(), widths: {title: 320, task_type: 180}};
    saveEntityListPreferences(preferenceContext, {columns}, localStorage);
    const key = buildEntityListPreferenceStorageKey(preferenceContext);
    const before = localStorage.getItem(key);
    const previousDefaults = loadEntityListPreferences(preferenceContext, {fields: config.fields, columns: config.columns.map(column => ({...column, defaultVisible: true}))}, localStorage);
    const preferences = loadEntityListPreferences(preferenceContext, {fields: config.fields, columns: config.columns}, localStorage);
    expect(preferences).toEqual(previousDefaults);
    expect(preferences?.columns).toMatchObject(columns);
    expect(localStorage.getItem(key)).toBe(before);
    localStorage.removeItem(key);
});


test('keeps combination group paths and mine filters separate for task details', async () => {
    const config = await loadTaskQueryConfig(context);
    const groupPath = [{ key: 'status', value: ['pending'] }];
    await config.query({ ...viewContext, groupMode: 'combination', groupPath, cursor: 'next', pageSize: 20, config: { baseView: 'mine_watching', groupBy: ['status'] } });
    expect(api.post).toHaveBeenLastCalledWith('/api/query/search', expect.objectContaining({
        groupMode: 'combination', groupPath, cursor: 'next',
        filter: { field: 'mine_watching', operator: 'equals', value: true },
    }), undefined);
    api.post.mockResolvedValueOnce({ data: { groups: [{ key: 'status', value: ['pending'], count: 1 }] } });
    await config.queryGroups!({ ...viewContext, groupMode: 'combination', config: { groupBy: ['status'], baseView: 'mine_watching' } });
    expect(api.post).toHaveBeenLastCalledWith('/api/query/groups', expect.objectContaining({
        groupMode: 'combination', groupBy: [{ key: 'status' }],
        filter: { field: 'mine_watching', operator: 'equals', value: true },
    }), undefined);
});
