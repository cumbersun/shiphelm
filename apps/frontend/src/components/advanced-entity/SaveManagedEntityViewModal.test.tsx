import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, expect, it, vi } from 'vitest';
import type { EntityKind, EntityViewConfig } from './advancedEntityTypes';
import { SaveManagedEntityViewModal } from './SaveManagedEntityViewModal';

const api = vi.hoisted(() => ({ catalog: vi.fn(), spaces: vi.fn(), create: vi.fn(), search: vi.fn(), navigate: vi.fn() }));
vi.mock('@/api/queryViewManagementApi', async (original) => ({ ...(await original<object>()), fetchViewManagementCatalog: api.catalog }));
vi.mock('@/api/spaceApi', () => ({ fetchSpaces: api.spaces }));
vi.mock('@/views/project-space/requirementManagementQueryAdapter', () => ({ createAllQueryEntityViewStore: () => ({ create: api.create }), searchQueryViewCollaborators: api.search }));
vi.mock('react-router-dom', () => ({ useNavigate: () => api.navigate }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (state: unknown) => unknown) => select({ user: { userId: 'user', username: '创建者' } }) }));
vi.mock('@/ui', () => ({ InlineLoading: () => <span>加载中</span>, UserSelect: () => null }));
vi.mock('./ViewCreationConfigEditor', () => ({ ViewCreationConfigEditor: ({ value, onChange }: { value: EntityViewConfig; onChange: (value: EntityViewConfig) => void }) => <button onClick={() => onChange({ ...value, sort: [{ field: 'title', order: 'desc' }], colorBy: 'priority' })}>调整数据范围</button> }));

const folders = [
    { id: 'personal-folder', name: '个人目录', scope: 'personal', parentId: '', canMaintain: true },
    { id: 'space-folder', name: '空间目录', scope: 'space', parentId: '', canMaintain: true },
];
const initialConfig: EntityViewConfig = {
    baseView: 'all', keyword: '临时查找',
    filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'title', op: 'contains', value: '原筛选' }] },
    sort: [{ field: 'title', order: 'asc' }], groupBy: ['status'],
    columns: { visible: ['title', 'status'], order: ['status', 'title'], widths: { title: 260 }, fixedLeft: ['status'] },
};
beforeEach(() => {
    vi.clearAllMocks();
    api.catalog.mockResolvedValue({ folders, favorites: [], businesses: [], canCreateRoot: true, canCreateSpaceView: true });
    api.spaces.mockResolvedValue({ list: [{ id: 'current', name: '当前空间' }, { id: 'other', name: '其他空间' }] });
    api.search.mockResolvedValue([]);
    api.create.mockResolvedValue({ id: 'created' });
});
function setup(entity: EntityKind = 'requirements', config = initialConfig) {
    const close = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(['view-management-list', 'current', 'user'], { views: [] });
    const view = render(<QueryClientProvider client={client}><SaveManagedEntityViewModal context={{ spaceId: 'current', currentUserId: 'user' }} entity={entity} initialConfig={config} onClose={close} /></QueryClientProvider>);
    return { close, client, ...view };
}
it.each(['requirements', 'tasks', 'projects', 'bugs'] as const)('saves %s using managed folders and retains the originating list configuration', async entity => {
    const view = setup(entity);
    await waitFor(() => expect((screen.getByRole('combobox', { name: '所属文件夹' }) as HTMLSelectElement).value).toBe('personal-folder'));
    expect(screen.getByRole('button', { name: `移除数据源：当前空间 / ${{ requirements: '需求', tasks: '任务', projects: '项目', bugs: 'BUG' }[entity]}` })).toBeTruthy();
    expect(screen.getByText('可见范围')).toBeTruthy();
    expect((screen.getByRole('radio', { name: /公开/ }) as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByText('协作者')).toBeTruthy();
    expect(screen.queryByText('添加至导航')).toBeNull();
    expect(screen.queryByText('视图类型')).toBeNull();
    fireEvent.change(screen.getByPlaceholderText('请输入视图名称'), { target: { value: '保存当前清单' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(api.create).toHaveBeenCalledTimes(1));
    expect(api.create).toHaveBeenCalledWith(expect.objectContaining({
        entity, name: '保存当前清单', spaceIds: ['current'],
        management: expect.objectContaining({ folderId: 'personal-folder', ownership: 'personal', sourceSpaceIds: ['current'], viewType: 'condition', columnWidths: initialConfig.columns?.widths, fixedLeft: initialConfig.columns?.fixedLeft }),
        config: expect.objectContaining({ filter: initialConfig.filter, sort: initialConfig.sort, groupBy: initialConfig.groupBy, columns: initialConfig.columns }),
    }), expect.objectContaining({ spaceId: 'current' }));
    expect(api.create.mock.calls[0][0].config.keyword).toBeUndefined();
    await waitFor(() => expect(view.close).toHaveBeenCalledTimes(1));
    expect(api.navigate).toHaveBeenCalledWith('/project-space/view-management/created?spaceId=current');
    expect(view.client.getQueryState(['view-management-list', 'current', 'user'])?.isInvalidated).toBe(true);
});
it('supports space ownership, multiple same-type sources and changes to the captured configuration', async () => {
    setup();
    await screen.findByRole('button', { name: '移除数据源：当前空间 / 需求' });
    fireEvent.change(screen.getByPlaceholderText('请输入视图名称'), { target: { value: '多空间清单' } });
    await waitFor(() => expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.change(screen.getByRole('combobox', { name: '视图归属' }), { target: { value: 'space' } });
    fireEvent.change(screen.getByRole('combobox', { name: '所属文件夹' }), { target: { value: 'space-folder' } });
    fireEvent.click(screen.getByRole('combobox', { name: '数据源' }));
    fireEvent.click(await screen.findByRole('button', { name: '其他空间' }));
    fireEvent.click(screen.getByRole('button', { name: '需求' }));
    fireEvent.click(screen.getByRole('button', { name: '调整数据范围' }));
    fireEvent.change(screen.getByPlaceholderText('请输入视图名称'), { target: { value: '多空间清单' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(api.create).toHaveBeenCalledTimes(1));
    const payload = api.create.mock.calls[0][0];
    expect(payload.management).toMatchObject({ folderId: 'space-folder', ownership: 'space', sourceSpaceIds: ['current', 'other'], color: 'priority' });
    expect(payload.visibility).toBe('space');
    expect(api.search).toHaveBeenCalled();
    expect(payload.collaborators).toEqual([]);
    expect(payload.config).toMatchObject({ sort: [{ field: 'title', order: 'desc' }], columns: initialConfig.columns });
});
it('keeps the draft and permits retry when saving fails', async () => {
    api.create.mockRejectedValueOnce(new Error('保存失败'));
    const view = setup();
    await waitFor(() => expect((screen.getByRole('combobox', { name: '所属文件夹' }) as HTMLSelectElement).value).toBe('personal-folder'));
    fireEvent.change(screen.getByPlaceholderText('请输入视图名称'), { target: { value: '保留草稿' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(api.create).toHaveBeenCalledTimes(1));
    await waitFor(() => expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(false));
    expect(view.close).not.toHaveBeenCalled();
    expect(api.navigate).not.toHaveBeenCalled();
    expect((screen.getByPlaceholderText('请输入视图名称') as HTMLInputElement).value).toBe('保留草稿');
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(view.close).toHaveBeenCalledTimes(1));
});
it('blocks saving on a catalog failure and restores selection after retry', async () => {
    api.catalog.mockRejectedValueOnce(new Error('目录加载失败'));
    setup();
    await screen.findByText('视图配置加载失败');
    expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(true);
    expect(api.create).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await waitFor(() => expect((screen.getByRole('combobox', { name: '所属文件夹' }) as HTMLSelectElement).value).toBe('personal-folder'));
    expect(screen.queryByText('视图配置加载失败')).toBeNull();
});
it('blocks saving when there is no writable folder', async () => {
    api.catalog.mockResolvedValue({ folders: [], favorites: [], businesses: [], canCreateRoot: false });
    setup();
    await screen.findByText('还没有可用文件夹，请先在对应的管理页新建文件夹。');
    fireEvent.change(screen.getByPlaceholderText('请输入视图名称'), { target: { value: '没有目录' } });
    expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(true);
    expect(api.create).not.toHaveBeenCalled();
});


it('ordinary users receive only personal creation even inside a space folder', async () => {
    api.catalog.mockResolvedValue({ folders, favorites: [], businesses: [], canCreateRoot: false, canCreateSpaceView: false });
    setup();
    await waitFor(() => expect((screen.getByRole('combobox', { name: '所属文件夹' }) as HTMLSelectElement).value).toBe('personal-folder'));
    expect(screen.getByRole('option', { name: '空间视图' }).hasAttribute('disabled')).toBe(true);
    fireEvent.change(screen.getByRole('combobox', { name: '视图归属' }), { target: { value: 'space' } });
    fireEvent.change(screen.getByRole('combobox', { name: '所属文件夹' }), { target: { value: 'space-folder' } });
    fireEvent.change(screen.getByPlaceholderText('请输入视图名称'), { target: { value: '空间目录的个人视图' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(api.create).toHaveBeenCalledTimes(1));
    expect(api.create.mock.calls[0][0].management).toMatchObject({ ownership: 'personal', folderId: 'space-folder' });
});

it('navigates after successful creation even if refreshing view lists fails, without creating twice', async () => {
    const view = setup();
    vi.spyOn(view.client, 'invalidateQueries').mockRejectedValue(new Error('刷新失败'));
    await waitFor(() => expect((screen.getByRole('combobox', { name: '所属文件夹' }) as HTMLSelectElement).value).toBe('personal-folder'));
    fireEvent.change(screen.getByPlaceholderText('请输入视图名称'), { target: { value: '合并验证' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(api.navigate).toHaveBeenCalledWith('/project-space/view-management/created?spaceId=current'));
    expect(api.create).toHaveBeenCalledTimes(1);
    expect(view.close).toHaveBeenCalledTimes(1);
});
