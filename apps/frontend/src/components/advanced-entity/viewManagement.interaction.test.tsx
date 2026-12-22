import { ViewFavoriteButton } from './ViewFavoriteButton';
import { QueryViewToolbarActions } from '@/views/project-space/QueryViewToolbarActions';
/**
 * @file src/components/advanced-entity/viewManagement.interaction.test.tsx
 * @module query-views
 * @description 视图管理测试。
 * @owner hankin
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, expect, it, vi } from 'vitest';
import { EntityViewManagementPage } from './EntityViewManagementPage';
import { ViewManagementTable } from './ViewManagementTable';
import type { EntityView, EntityViewStore } from './advancedEntityTypes';
import { defaultViewSettings } from '@/api/queryViewManagementDefaults';
import type { ViewManagementCatalog } from '@/api/queryViewManagementApi';
vi.mock('@/ui', async () => ({
    ...(await import('@/ui/data-table/DataTable')),
    ...(await import('@/ui/PageHeader')),
    ...(await import('@/ui/SearchInput')),
    ...(await import('@/ui/InlineLoading')),
    ...(await import('@/ui/ListActionButtons')),
    ...(await import('@/ui/ListToolbarActions')),
    ...(await import('@/ui/Pagination')),
    ...(await import('@/ui/DangerConfirmDialog')),
    ...(await import('@/ui/PopupMenu')),
    ...(await import('@/ui/Tag')),
    UserSelect: () => <div />,
}));
const api = vi.hoisted(() => ({ catalog: vi.fn(), favorite: vi.fn(), copyFolder: vi.fn(), createFolder: vi.fn(), deleteFolder: vi.fn(), updateFolder: vi.fn(), settings: vi.fn() }));
vi.mock('@/api/queryViewManagementApi', async (original) => ({ ...(await original<typeof import('@/api/queryViewManagementApi')>()), fetchViewManagementCatalog: api.catalog, setViewFavorite: api.favorite, copyViewFolder: api.copyFolder, createViewFolder: api.createFolder, deleteViewFolder: api.deleteFolder, updateViewFolder: api.updateFolder, saveViewSettings: api.settings }));
vi.mock('@/views/project-space/requirementManagementQueryAdapter', () => ({ searchQueryViewCollaborators: async () => [], searchQueryUsers: async () => [], resolveQueryUsers: async () => [], loadQueryEntityMetadata: async () => ({ schema: { entity: 'requirement', fieldGroups: [] }, fields: [] }) }));
vi.mock('@/api/userGroupApi', () => ({ fetchUserGroups: async () => ({ list: [] }) }));
vi.mock('@/api/spaceApi', () => ({ fetchSpaces: async () => ({ list: [{ id: 's', name: '空间' }] }) }));
const me: EntityView = { id: 'one', spaceId: 's', spaceIds: ['s'], name: '我的发布视图', entity: 'requirements', visibility: 'space', ownerUserId: 'me', config: {}, enableWrite: true, management: { ...defaultViewSettings(), folderId: 'child' }, permissions: { canEdit: true, canDelete: true, canChangeVisibility: true, canEditInfo: true, canCopy: true } };
const other: EntityView = { ...me, id: 'two', name: '其他人的视图', ownerUserId: 'other', enableWrite: false, permissions: { canEdit: false, canDelete: false, canChangeVisibility: false, canEditInfo: false, canCopy: false } };
let catalog: ViewManagementCatalog;
let store: EntityViewStore;
function mount(currentUserId = 'me') {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const open = vi.fn();
    const rendered = render(<QueryClientProvider client={client}><EntityViewManagementPage viewStore={store} context={{ spaceId: 's', currentUserId }} entityFilter="all" onEntityFilterChange={vi.fn()} onViewOpen={open} onCreate={vi.fn()} /></QueryClientProvider>);
    return { ...rendered, open };
}
beforeEach(() => {
    localStorage.clear();
    vi.clearAllMocks();
    catalog = { canCreateRoot: true, businesses: [{ id: 'b', name: '平台' }], favorites: [], folders: [{ id: 'root', name: '平台', spaceId: 's', businessId: 'b', parentId: '', canMaintain: true, canCreateChild: true }, { id: 'child', name: '迭代', spaceId: 's', businessId: 'b', parentId: 'root', canMaintain: true }] };
    api.catalog.mockImplementation(async () => structuredClone(catalog));
    api.favorite.mockImplementation(async (kind, id, favorite) => {
        const folderIds = kind === 'folder' ? new Set(catalog.folders.filter(f => f.id === id || f.parentId === id).map(f => f.id)) : new Set<string>();
        const targets = kind === 'view' ? [{ kind, id }] : [
            ...[...folderIds].map(id => ({ kind: 'folder' as const, id })),
            ...[me, other].filter(v => folderIds.has(v.management!.folderId)).map(v => ({ kind: 'view' as const, id: v.id })),
        ];
        catalog.favorites = catalog.favorites.filter(f => !targets.some(t => t.kind === f.kind && t.id === f.id));
        if (favorite) catalog.favorites.push(...targets);
    });
    store = { fetch: vi.fn(async () => [me, other]), fetchWithPins: vi.fn(async () => ({ views: [me, other], pinnedViews: [] })), create: vi.fn(), update: vi.fn(), delete: vi.fn(), copy: vi.fn(), pin: vi.fn(), unpin: vi.fn() };
});
it('shows folder paths, opens view rows and scopes my-created without changing permissions', async () => {
    const { open } = mount();
    const mine = await screen.findByRole('button', { name: `打开视图：${me.name}` });
    expect(screen.getAllByRole('columnheader').map((cell) => cell.textContent)).toEqual(['视图名称', '可见范围', '创建者', '创建时间', '收藏', '操作']);
    expect(within(mine.closest('tr')!).getAllByRole('button').map((button) => button.getAttribute('aria-label'))).toContain(`编辑：${me.name}`);
    expect(screen.queryByRole('button', { name: '编辑' })).toBeNull();
    expect(screen.queryByLabelText('按数据源筛选')).toBeNull();
    expect(screen.queryByLabelText('按可见范围筛选')).toBeNull();
    expect(screen.queryByRole('button', { name: `置顶：${me.name}` })).toBeNull();
    expect(screen.queryByRole('button', { name: `更多操作：${other.name}` })).toBeNull();
    expect(within(screen.getByRole('group', { name: `${other.name}的操作` })).getAllByRole('button').map(button => button.getAttribute('aria-label'))).toEqual([`创建副本：${other.name}`, `编辑：${other.name}`, `删除：${other.name}`]);
    expect((screen.getByRole('button', { name: `删除：${other.name}` }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(mine);expect(open).toHaveBeenCalledWith(me);
    fireEvent.click(screen.getByRole('tab', { name: '我创建的' }));
    await waitFor(() => expect(screen.queryByRole('button', { name: `打开视图：${other.name}` })).toBeNull());
    expect(screen.getByRole('button', { name: '文件夹：平台' })).toBeTruthy();
});

it('shows space personal and shared views together without ownership or shared tabs', async () => {
    catalog.canCreateRoot = false;
    const personal = { ...catalog.folders[0], id: 'personal', name: '我的目录', businessId: '', scope: 'personal' as const, ownerId: 'me' };
    const shared = { ...personal, id: 'shared', name: '共享目录', ownerId: 'other', canMaintain: false, canCreateChild: false, readUserIds: ['me'] };
    catalog.folders.push(personal, shared);
    const mine = { ...me, id: 'private', name: '个人晨会', visibility: 'specified' as const, management: { ...defaultViewSettings(), ownership: 'personal' as const, folderId: 'personal' } };
    const theirs = { ...mine, id: 'shared-view', name: '授权给我的晨会', ownerUserId: 'other', management: { ...mine.management, folderId: 'shared' } };
    vi.mocked(store.fetchWithPins!).mockResolvedValue({ views: [me, mine, theirs], pinnedViews: [] });
    mount();
    await screen.findByRole('button', { name: `打开视图：${me.name}` });
    expect(screen.getByRole('button', { name: '新建文件夹' })).toBeTruthy();
    expect(screen.queryByRole('tab', { name: '个人视图' })).toBeNull();
    expect(screen.queryByRole('tab', { name: '空间视图' })).toBeNull();
    expect(screen.getByRole('button', { name: '打开视图：个人晨会' })).toBeTruthy();
    expect(screen.getByRole('button', { name: `打开视图：${me.name}` })).toBeTruthy();
    expect(screen.queryByRole('tab', { name: '共享给我的' })).toBeNull();
    expect(screen.getByRole('button', { name: '打开视图：授权给我的晨会' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '打开视图：个人晨会' })).toBeTruthy();
    expect(screen.getByRole('button', { name: `打开视图：${me.name}` })).toBeTruthy();
    api.createFolder.mockResolvedValueOnce({ ...personal, id: 'new-personal' });
    fireEvent.click(screen.getByRole('button', { name: '新建文件夹' }));
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: '个人回归' } });
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    await waitFor(() => expect(api.createFolder).toHaveBeenCalledWith({ spaceId: 's', businessId: '', parentId: '', name: '个人回归', scope: 'personal', readUserIds: [], writeUserIds: [] }));
    await waitFor(() => expect(screen.getByRole('button', { name: `打开视图：${me.name}` })).toBeTruthy());
    expect(screen.getByRole('button', { name: '打开视图：个人晨会' })).toBeTruthy();
});

it('toggles folders by name and enters rename only through the Edit action', async () => {
    mount();
    const name = await screen.findByRole('button', { name: '文件夹：平台' });
    fireEvent.click(name);
    expect(screen.getByRole('button', { name: '展开文件夹：平台' })).toBeTruthy();
    expect(screen.queryByRole('textbox', { name: '修改文件夹名称' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '文件夹：平台' }));
    expect(screen.getByRole('button', { name: '折叠文件夹：平台' })).toBeTruthy();
    const folder = screen.getByRole('button', { name: '文件夹：平台' });
    fireEvent.click(within(folder.closest('tr')!).getByRole('button', { name: '编辑：平台' }));
    expect((screen.getByRole('combobox', { name: '业务线' }) as HTMLSelectElement).value).toBe('b');
    expect(screen.getByTestId('gate-modal-title').textContent).toBe('编辑文件夹');
});

it('hides closing descendants from interaction immediately and keeps them open after a rapid reversal', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: true }));
    try {
        mount();
        const folder = await screen.findByRole('button', { name: '折叠文件夹：平台' });
        const child = screen.getByRole('button', { name: `打开视图：${me.name}` });
        folder.focus();
        fireEvent.click(folder);
        expect(folder.getAttribute('aria-expanded')).toBe('false');
        expect(child.closest('[inert]')).not.toBeNull();
        expect(screen.queryByRole('button', { name: `打开视图：${me.name}` })).toBeNull();
        fireEvent.click(folder);
        await waitFor(() => expect(child.closest('[inert]')).toBeNull());
        expect(document.activeElement).toBe(folder);
        fireEvent.click(folder);
        await waitFor(() => expect(document.body.contains(child)).toBe(false));
        expect(document.activeElement).toBe(folder);
    } finally {
        vi.unstubAllGlobals();
    }
});
it('allows collapsing folder paths in the favorites tab', async () => {
    catalog.favorites = [{ kind: 'folder', id: 'root' }, { kind: 'folder', id: 'child' }, { kind: 'view', id: me.id }, { kind: 'view', id: other.id }];
    mount(); await screen.findByRole('button', { name: `打开视图：${me.name}` });
    fireEvent.click(screen.getByRole('tab', { name: '我收藏的' }));
    fireEvent.click(screen.getByRole('button', { name: '折叠文件夹：平台' }));
    expect(screen.queryByRole('button', { name: `打开视图：${me.name}` })).toBeNull();
});
it('folder favorite batch updates descendant stars and the favorites tab', async () => {
    mount();await screen.findByRole('button', { name: `打开视图：${me.name}` });
    fireEvent.click(screen.getByRole('button', { name: '收藏：平台' }));
    await waitFor(() => expect(api.favorite).toHaveBeenCalledWith('folder', 'root', true));
    await waitFor(() => expect(screen.getByRole('button', { name: `取消收藏：${me.name}` }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('tab', { name: '我收藏的' }));
    expect(await screen.findByRole('button', { name: `打开视图：${me.name}` })).toBeTruthy();
});
it('search flattens results with paths then restores collapsed state, including after refresh', async () => {
    mount();await screen.findByRole('button', { name: `打开视图：${me.name}` });
    fireEvent.click(screen.getByRole('button', { name: '折叠文件夹：平台' }));
    expect(screen.queryByRole('button', { name: `打开视图：${me.name}` })).toBeNull();
    fireEvent.change(screen.getByPlaceholderText('搜索视图名称'), { target: { value: '发布' } });
    expect(await screen.findByRole('button', { name: `打开视图：${me.name}` })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '文件夹：平台' })).toBeNull();
    expect(screen.getByText('（平台 / 迭代）')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await waitFor(() => expect(store.fetchWithPins).toHaveBeenCalledTimes(2));
    expect((screen.getByPlaceholderText('搜索视图名称') as HTMLInputElement).value).toBe('发布');
    fireEvent.change(screen.getByPlaceholderText('搜索视图名称'), { target: { value: '' } });
    expect(screen.queryByRole('button', { name: `打开视图：${me.name}` })).toBeNull();
});
it('keeps existing rows when a refresh fails', async () => {
    mount();await screen.findByRole('button', { name: `打开视图：${me.name}` });
    vi.mocked(store.fetchWithPins!).mockRejectedValueOnce(new Error('网络暂时不可用'));
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    expect(await screen.findByText('刷新失败，已保留当前列表')).toBeTruthy();
    expect(screen.getByRole('button', { name: `打开视图：${me.name}` })).toBeTruthy();
});

it('includes data range when editing from the management list and saves it with view information', async () => {
    mount();
    const mine = await screen.findByRole('button', { name: `打开视图：${me.name}` });
    fireEvent.click(within(mine.closest('tr')!).getByRole('button', { name: `编辑：${me.name}` }));
    expect(await screen.findByText('数据范围')).toBeTruthy();
    await waitFor(() => expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(store.update).toHaveBeenCalledWith(me.id, expect.objectContaining({ config: me.config, management: expect.objectContaining({ folderId: 'child' }) }), expect.anything()));
});

it('lets collaborators edit all view information and save from the management list', async () => {
    const shared = { ...other, enableWrite: true, permissions: { canDelete: false, canCopy: true, canEdit: true, canEditInfo: true, canChangeVisibility: true } };
    vi.mocked(store.fetchWithPins!).mockResolvedValue({ views: [shared], pinnedViews: [] });
    mount();
    const row = await screen.findByRole('button', { name: `打开视图：${shared.name}` });
    fireEvent.click(within(row.closest('tr')!).getByRole('button', { name: `编辑：${shared.name}` }));
    expect(await screen.findByText('数据范围')).toBeTruthy();
    expect(screen.getAllByText('可见范围').length).toBeGreaterThan(0);
    expect(screen.getByText('协作者')).toBeTruthy();
    const name = screen.getByRole('textbox', { name: '视图名称' });
    expect((name as HTMLInputElement).disabled).toBe(false);
    fireEvent.change(name, { target: { value: '协作者修改的视图' } });
    await waitFor(() => expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(store.update).toHaveBeenCalledWith(shared.id, expect.objectContaining({
        name: '协作者修改的视图', visibility: shared.visibility, config: shared.config,
        management: expect.objectContaining({ folderId: 'child' }),
    }), expect.anything()));
});

it('root folder inline actions create views and child folders in the current folder', async () => {
    const onCreateFolder = vi.fn();
    const onCreateView = vi.fn();
    const onDelete = vi.fn();
    const row = { id: 'root', kind: 'folder' as const, folder: catalog.folders[0], depth: 0, count: 2 };
    render(<ViewManagementTable rows={[row]} catalog={catalog} collapsed={new Set()} forceExpand={false}
        loading={false} busy={false} onToggle={vi.fn()} onFavorite={vi.fn()}
        onEdit={vi.fn()} onEditFolder={vi.fn()} onCopy={vi.fn()} onDelete={onDelete}
        onCreateFolder={onCreateFolder} onCreateView={onCreateView} onRetry={vi.fn()} />);
    const folderActions = screen.getByRole('group', { name: '平台的操作' });
    expect(within(folderActions).getAllByRole('button').map(button => button.getAttribute('aria-label'))).toEqual(['新建子文件夹：平台', '新建视图：平台', '编辑：平台', '删除：平台']);
    expect(screen.queryByRole('button', { name: '更多操作：平台' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '新建视图：平台' }));
    expect(onCreateView).toHaveBeenCalledWith('root');
    fireEvent.click(screen.getByRole('button', { name: '新建子文件夹：平台' }));
    expect(onCreateFolder).toHaveBeenCalledWith('root');
    fireEvent.click(screen.getByRole('button', { name: '删除：平台' }));
    expect(onDelete).toHaveBeenCalledWith(row);
});

it('creates views in the current second-level folder instead of sibling folders', async () => {
    const create = vi.fn();
    const createView = vi.fn();
    const row = { id: 'child', kind: 'folder' as const, folder: catalog.folders[1], depth: 1, count: 0 };
    render(<ViewManagementTable rows={[row]} catalog={catalog} collapsed={new Set()} forceExpand={false}
        loading={false} busy={false} onToggle={vi.fn()} onFavorite={vi.fn()} onEdit={vi.fn()}
        onEditFolder={vi.fn()} onCopy={vi.fn()} onDelete={vi.fn()} onCreateFolder={create} onCreateView={createView} onRetry={vi.fn()} />);
    expect(screen.getByText('暂无视图')).toBeTruthy();
    expect(within(screen.getByRole('group', { name: '迭代的操作' })).getAllByRole('button').map(button => button.getAttribute('aria-label'))).toEqual(['新建视图：迭代', '编辑：迭代', '删除：迭代']);
    fireEvent.click(screen.getByRole('button', { name: '新建视图：迭代' }));
    expect(createView).toHaveBeenCalledWith('child');
    expect(create).not.toHaveBeenCalled();
});

it('keeps the table header as actions with folder creation in the toolbar', () => {
    render(<ViewManagementTable rows={[]} catalog={{ ...catalog, folders: [] }} collapsed={new Set()} forceExpand={false}
        loading={false} busy={false} onToggle={vi.fn()} onFavorite={vi.fn()} onEdit={vi.fn()}
        onEditFolder={vi.fn()} onCopy={vi.fn()} onDelete={vi.fn()} onCreateFolder={vi.fn()} onCreateRoot={vi.fn()} onRetry={vi.fn()} />);
    expect(screen.getByRole('columnheader', { name: '操作' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '新建/删除' })).toBeNull();
});

async function openFolderEditor() {
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '编辑：迭代' }));
    return screen.getByRole('textbox', { name: '文件夹名称' });
}

it('opens the populated folder dialog and saves folder information through PATCH', async () => {
    api.updateFolder.mockResolvedValue({ ...catalog.folders[1], name: '新迭代' });
    const input = await openFolderEditor();
    expect((input as HTMLInputElement).value).toBe('迭代');
    expect(screen.getByLabelText('上级文件夹')).toBeTruthy();
    fireEvent.change(input, { target: { value: '  新迭代  ' } });
    fireEvent.blur(input);
    expect(api.updateFolder).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(api.updateFolder).toHaveBeenCalledWith('child', { name: '新迭代', businessId: 'b', parentId: 'root' }));
    await waitFor(() => expect(screen.queryByRole('textbox', { name: '文件夹名称' })).toBeNull());
});

it('cancels the folder draft and prevents blank saves', async () => {
    const input = await openFolderEditor();
    fireEvent.change(input, { target: { value: '   ' } });
    expect(screen.getByRole('button', { name: '保存' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(api.updateFolder).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '文件夹：迭代' })).toBeTruthy();
});

it('freezes a pending folder save and preserves the draft after failure', async () => {
    let reject!: (reason: Error) => void;
    api.updateFolder.mockImplementation(() => new Promise((_, fail) => { reject = fail; }));
    const input = await openFolderEditor();
    fireEvent.change(input, { target: { value: '新迭代' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect((input as HTMLInputElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(screen.getByRole('textbox', { name: '文件夹名称' })).toBeTruthy();
    reject(new Error('同名目录'));
    await waitFor(() => expect((input as HTMLInputElement).disabled).toBe(false));
    expect((input as HTMLInputElement).value).toBe('新迭代');
    expect(api.updateFolder).toHaveBeenCalledTimes(1);
});

it('disables save-as for a view whose backend copy permission is denied', () => {
    const saveAs = vi.fn();
    render(<QueryViewToolbarActions viewId="view" spaceId="s" visibility="指定成员" spaces="空间" dirty={false} canWrite={false} canCopy={false} saving={false} refreshing={false} deleting={false} onRefresh={vi.fn()} onSaveAs={saveAs} onSave={vi.fn()} onReset={vi.fn()} menu={[]} />);
    const action = screen.getByRole('button', { name: '另存为' });
    expect((action as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(action);
    expect(saveAs).not.toHaveBeenCalled();
});

it('shows separate icon actions with tooltips and does not trigger the row click', async () => {
    const { open } = mount();
    const copy = await screen.findByRole('button', { name: `创建副本：${me.name}` });
    expect(copy.textContent).toBe('');
    expect(copy.querySelector('svg')?.getAttribute('width')).toBe('14');
    fireEvent.mouseEnter(copy.parentElement!);
    expect(screen.getByRole('tooltip').textContent).toBe('创建副本');
    fireEvent.mouseLeave(copy.parentElement!);
    fireEvent.focus(copy);
    expect(screen.getByRole('tooltip').textContent).toBe('创建副本');
    fireEvent.click(copy);
    expect(screen.getByText(`为「${me.name}」创建一个副本？`)).toBeTruthy();
    expect(store.copy).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(store.copy).not.toHaveBeenCalled();
    fireEvent.click(copy);
    fireEvent.click(screen.getByRole('button', { name: '确认创建' }));
    await waitFor(() => expect(store.copy).toHaveBeenCalledWith(me.id, expect.anything()));
    expect(store.copy).toHaveBeenCalledTimes(1);
    expect(open).not.toHaveBeenCalled();
});

it('retains deletion confirmation before deleting from an inline icon', async () => {
    const { open } = mount();
    fireEvent.click(await screen.findByRole('button', { name: `删除：${me.name}` }));
    expect(await screen.findByText('确认删除')).toBeTruthy();
    expect(store.delete).not.toHaveBeenCalled();
    expect(open).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(store.delete).toHaveBeenCalledWith(me.id, expect.anything()));
});

it.each([
    ['root', '平台', '其下子文件夹及空间视图将一并删除'],
])('confirms cascading folder deletion and refreshes removed views (%s)', async (id, name, warning) => {
    api.deleteFolder.mockImplementationOnce(async () => {
        catalog.folders = catalog.folders.filter(folder => folder.id !== id && folder.parentId !== id);
        vi.mocked(store.fetchWithPins!).mockResolvedValue({ views: [], pinnedViews: [] });
    });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: `删除：${name}` }));
    expect(screen.getByText(new RegExp(warning))).toBeTruthy();
    expect(screen.getByText(/个人视图保留并移至未归档/)).toBeTruthy();
    expect(screen.getByText(/工作项数据不受影响/)).toBeTruthy();
    expect(api.deleteFolder).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(api.deleteFolder).toHaveBeenCalledWith(id));
    await waitFor(() => expect(screen.queryByRole('button', { name: `打开视图：${me.name}` })).toBeNull());
    expect(screen.queryByRole('button', { name: `打开视图：${other.name}` })).toBeNull();
});

it('moves child-folder views to the root and retains them after refreshing', async () => {
    api.deleteFolder.mockImplementationOnce(async () => {
        catalog.folders = catalog.folders.filter(folder => folder.id !== 'child');
        vi.mocked(store.fetchWithPins!).mockResolvedValue({ views: [me, other].map(view => ({ ...view, management: { ...view.management!, folderId: 'root' } })), pinnedViews: [] });
    });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '删除：迭代' }));
    expect(screen.getByText(/全部视图将移到一级文件夹/)).toBeTruthy();
    expect(screen.queryByText(/空间视图将一并删除/)).toBeNull();
    expect(api.deleteFolder).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(api.deleteFolder).toHaveBeenCalledWith('child'));
    await waitFor(() => expect(screen.queryByRole('button', { name: '文件夹：迭代' })).toBeNull());
    expect(screen.getByRole('button', { name: '文件夹：平台' })).toBeTruthy();
    expect(screen.getByRole('button', { name: `打开视图：${me.name}` })).toBeTruthy();
    expect(screen.getByRole('button', { name: `打开视图：${other.name}` })).toBeTruthy();
    expect(store.delete).not.toHaveBeenCalled();
});

it('keeps the folder and views visible when cascading deletion is rejected', async () => {
    api.deleteFolder.mockRejectedValueOnce(new Error('无权删除文件夹'));
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '删除：平台' }));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(api.deleteFolder).toHaveBeenCalledWith('root'));
    expect(screen.getByRole('button', { name: `打开视图：${me.name}` })).toBeTruthy();
    expect(screen.getByRole('button', { name: '文件夹：平台' })).toBeTruthy();
    expect(screen.getByText('确认删除')).toBeTruthy();
});

it('retains personal views as unfiled after deleting a space folder', async () => {
    const personal: EntityView = { ...me, id: 'personal-kept', name: '保留的个人视图', management: { ...defaultViewSettings(), ownership: 'personal', folderId: 'child' } };
    vi.mocked(store.fetchWithPins!).mockResolvedValue({ views: [me, personal], pinnedViews: [] });
    api.deleteFolder.mockImplementationOnce(async () => {
        catalog.folders = [];
        vi.mocked(store.fetchWithPins!).mockResolvedValue({ views: [{ ...personal, management: { ...personal.management!, folderId: '' } }], pinnedViews: [] });
    });
    mount();
    await screen.findByRole('button', { name: '打开视图：保留的个人视图' });
    fireEvent.click(screen.getByRole('button', { name: '删除：平台' }));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(api.deleteFolder).toHaveBeenCalledWith('root'));
    await waitFor(() => expect(screen.queryByRole('button', { name: `打开视图：${me.name}` })).toBeNull());
    expect(screen.getByRole('button', { name: '打开视图：保留的个人视图' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '文件夹：平台' })).toBeNull();
    expect(store.delete).not.toHaveBeenCalled();
});

it('warns that personal folder deletion still deletes its contained views', async () => {
    catalog.folders = catalog.folders.map(folder => ({ ...folder, scope: 'personal', ownerId: 'me' }));
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '删除：平台' }));
    expect(screen.getByText(/其下子文件夹及全部视图将一并删除/)).toBeTruthy();
    expect(screen.queryByText(/个人视图保留并移至未归档/)).toBeNull();
    expect(api.deleteFolder).not.toHaveBeenCalled();
});

it('allows PMO creation in a root folder without granting root maintenance', () => {
    const createView = vi.fn();
    const folder = { ...catalog.folders[0], canMaintain: false, canCreateChild: true };
    render(<ViewManagementTable rows={[{ id: folder.id, kind: 'folder', folder, depth: 0, count: 2 }]}
        catalog={catalog} collapsed={new Set()} forceExpand={false} loading={false} busy={false}
        onToggle={vi.fn()} onFavorite={vi.fn()} onEdit={vi.fn()} onEditFolder={vi.fn()}
        onCopy={vi.fn()} onDelete={vi.fn()} onCreateFolder={vi.fn()} onCreateView={createView} onRetry={vi.fn()} />);
    expect(screen.getByRole('button', { name: '编辑：平台' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '删除：平台' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '新建视图：平台' }));
    expect(createView).toHaveBeenCalledWith('root');
});

it.each([false, true])('shows visibility column without ownership badges on roots and unfiled views (personal=%s)', async (personal) => {
    if (personal) catalog.folders = catalog.folders.map(folder => ({ ...folder, scope: 'personal', ownerId: 'me', readUserIds: ['reader'] }));
    const unfiled = [
        { ...me, id: 'unfiled-private', name: '未归档私有', visibility: 'private' as const, management: { ...defaultViewSettings(), folderId: '' } },
        { ...me, id: 'unfiled-specified', name: '未归档指定', visibility: 'specified' as const, management: { ...defaultViewSettings(), folderId: '' } },
        { ...me, id: 'unfiled-space', name: '未归档公开', visibility: 'space' as const, management: { ...defaultViewSettings(), folderId: '' } },
    ];
    vi.mocked(store.fetchWithPins!).mockResolvedValue({ views: [me, other, ...unfiled], pinnedViews: [] });
    mount();
    await screen.findByRole('button', { name: `打开视图：${me.name}` });
    expect(screen.getByRole('columnheader', { name: '可见范围' })).toBeTruthy();
    const visibilityCell = (name: string) => within(screen.getByRole('button', { name }).closest('tr')!).getAllByRole('cell')[1];
    expect(visibilityCell('文件夹：平台').textContent).toBe('');
    for (const name of ['文件夹：迭代']) expect(visibilityCell(name).textContent).toBe('');
    expect(visibilityCell(`打开视图：${me.name}`).textContent).toBe('公开');
    expect(visibilityCell('打开视图：未归档私有').textContent).toBe('仅创建者可见');
    expect(visibilityCell('打开视图：未归档指定').textContent).toBe('指定成员');
    expect(visibilityCell('打开视图：未归档公开').textContent).toBe('公开');
    const nameCell = (name: string) => within(screen.getByRole('button', { name }).closest('tr')!).getAllByRole('cell')[0];
    for (const name of ['文件夹：平台', '文件夹：迭代', '打开视图：未归档私有', '打开视图：未归档指定', '打开视图：未归档公开']) {
        expect(within(nameCell(name)).queryByText(/^(空间|个人)$/)).toBeNull();
        expect(nameCell(name).querySelector('[aria-label*=" · "]')).toBeNull();
    }
});

it.each(['favorites', 'created'] as const)('restores the last %s tab when returning, isolated by account', (tab) => {
    const first = mount();
    const label = tab === 'favorites' ? '我收藏的' : '我创建的';
    fireEvent.click(screen.getByRole('tab', { name: label }));
    expect(localStorage.getItem('codrive:page-tab:v1:view-management:tab:user:me')).toBe(tab);
    first.unmount();
    const otherAccount = mount('other-user');
    expect(screen.getByRole('tab', { name: '全部' }).getAttribute('aria-selected')).toBe('true');
    otherAccount.unmount();
    mount();
    expect(screen.getByRole('tab', { name: label }).getAttribute('aria-selected')).toBe('true');
});

it('falls back to All when the removed shared tab was saved', async () => {
    localStorage.setItem('codrive:page-tab:v1:view-management:tab', 'shared');
    localStorage.setItem('codrive:page-tab:v1:view-management:tab:user:me', 'shared');
    mount();
    await screen.findByRole('button', { name: `打开视图：${me.name}` });
    expect(screen.getAllByRole('tab').map(tab => tab.textContent)).toEqual(['全部', '我收藏的', '我创建的']);
    expect(screen.getByRole('tab', { name: '全部' }).getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('button', { name: `打开视图：${other.name}` })).toBeTruthy();
});


it('keeps Tabler favorite sizing, pressed state, busy restrictions and click isolation', () => {
    const toggle = vi.fn();
    const parentClick = vi.fn();
    const { rerender } = render(<div onClick={parentClick}><ViewFavoriteButton name="视图" active={false} onToggle={toggle} /></div>);
    const favorite = screen.getByRole('button', { name: '收藏：视图' });
    const icon = favorite.querySelector('svg')!;
    expect(icon.getAttribute('width')).toBe('14');
    expect(icon.getAttribute('height')).toBe('14');
    expect(icon.getAttribute('stroke-width')).toBe('1.8');
    expect(icon.getAttribute('aria-hidden')).toBe('true');
    fireEvent.click(favorite);
    expect(toggle).toHaveBeenCalledTimes(1);
    expect(parentClick).not.toHaveBeenCalled();
    rerender(<ViewFavoriteButton name="视图" active onToggle={toggle} />);
    const active = screen.getByRole('button', { name: '取消收藏：视图' }) as HTMLButtonElement;
    expect(active.disabled).toBe(false);
    expect(active.getAttribute('aria-pressed')).toBe('true');
    expect(active.querySelector('svg')?.getAttribute('fill')).toBe('currentColor');
    fireEvent.click(active);
    expect(toggle).toHaveBeenCalledTimes(2);
    rerender(<ViewFavoriteButton name="视图" active={false} loading onToggle={toggle} />);
    expect((screen.getByRole('button', { name: '收藏：视图' }) as HTMLButtonElement).disabled).toBe(true);
});


it('disables actions while busy and lets ordinary members create independently protected views', () => {
    const action = vi.fn();
    const toggle = vi.fn();
    const row = { id: 'root', kind: 'folder' as const, folder: catalog.folders[0], depth: 0, count: 2 };
    const props = { rows: [row], catalog, collapsed: new Set<string>(), forceExpand: false, loading: false, busy: true,
        onToggle: toggle, onFavorite: vi.fn(), onEdit: action, onEditFolder: action, onCopy: action, onDelete: action,
        onCreateFolder: action, onCreateView: action, onRetry: vi.fn() };
    const { rerender } = render(<ViewManagementTable {...props} />);
    for (const button of within(screen.getByRole('group', { name: '平台的操作' })).getAllByRole('button')) {
        expect((button as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(button);
    }
    expect(action).not.toHaveBeenCalled();
    expect(toggle).not.toHaveBeenCalled();
    rerender(<ViewManagementTable {...props} busy={false} rows={[{ ...row, folder: { ...row.folder, canMaintain: false, canCreateChild: false } }]} />);
    expect((screen.getByRole('button', { name: '编辑：平台' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: '删除：平台' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '新建视图：平台' }));
    expect(action).toHaveBeenCalledWith('root');
});

it('unfavorites one batch-favorited view independently and keeps it removed after catalog refresh', async () => {
    catalog.favorites = [{ kind: 'folder', id: 'root' }, { kind: 'folder', id: 'child' }, { kind: 'view', id: me.id }, { kind: 'view', id: other.id }];
    mount();
    const favoriteView = await screen.findByRole('button', { name: `取消收藏：${me.name}` });
    fireEvent.click(favoriteView);
    await waitFor(() => expect(api.favorite).toHaveBeenCalledWith('view', me.id, false));
    await screen.findByRole('button', { name: `收藏：${me.name}` });
    expect(screen.getByRole('button', { name: '取消收藏：平台' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByRole('button', { name: `取消收藏：${other.name}` }).getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await waitFor(() => expect(screen.getByRole('button', { name: `收藏：${me.name}` }).getAttribute('aria-pressed')).toBe('false'));
    fireEvent.click(screen.getByRole('tab', { name: '我收藏的' }));
    expect(screen.queryByRole('button', { name: `打开视图：${me.name}` })).toBeNull();
    expect(screen.getByRole('button', { name: `打开视图：${other.name}` })).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: '全部' }));
    fireEvent.click(screen.getByRole('button', { name: `收藏：${me.name}` }));
    await waitFor(() => expect(api.favorite).toHaveBeenLastCalledWith('view', me.id, true));
    await screen.findByRole('button', { name: `取消收藏：${me.name}` });
});

it('unfavoriting a folder batch clears descendant stars and repeated favorite restores them', async () => {
    catalog.favorites = [{ kind: 'folder', id: 'root' }, { kind: 'folder', id: 'child' }, { kind: 'view', id: me.id }, { kind: 'view', id: other.id }];
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '取消收藏：平台' }));
    await screen.findByRole('button', { name: `收藏：${me.name}` });
    expect(screen.getByRole('button', { name: '收藏：迭代' }).getAttribute('aria-pressed')).toBe('false');
    fireEvent.click(screen.getByRole('button', { name: '收藏：平台' }));
    await screen.findByRole('button', { name: `取消收藏：${me.name}` });
    fireEvent.click(screen.getByRole('button', { name: `取消收藏：${me.name}` }));
    await screen.findByRole('button', { name: `收藏：${me.name}` });
    expect(screen.getByRole('button', { name: `取消收藏：${other.name}` }).getAttribute('aria-pressed')).toBe('true');
});

it('renders toolbar actions as icons with hover tips and preserves refresh/save-as handlers', () => {
    const refresh = vi.fn();
    const saveAs = vi.fn();
    render(<QueryViewToolbarActions viewId="view" spaceId="s" visibility="空间可见" spaces="空间" dirty={false} canWrite saving={false} refreshing={false} deleting={false} onRefresh={refresh} onSaveAs={saveAs} onSave={vi.fn()} onReset={vi.fn()} menu={[]} />);
    for (const name of ['刷新', '另存为', '分享', '更多视图操作']) {
        const action = screen.getByRole('button', { name });
        expect(action.textContent).toBe('');
        expect(action.querySelector('svg')?.getAttribute('width')).toBe('14');
    }
    const action = screen.getByRole('button', { name: '刷新' });
    fireEvent.mouseEnter(action.parentElement!);
    expect(screen.getByRole('tooltip').textContent).toBe('刷新');
    fireEvent.mouseLeave(action.parentElement!);
    fireEvent.click(action);
    fireEvent.click(screen.getByRole('button', { name: '另存为' }));
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(saveAs).toHaveBeenCalledTimes(1);
    fireEvent.focus(screen.getByRole('button', { name: '分享' }));
    expect(screen.getByRole('tooltip').textContent).toBe('分享');
});

it('keeps edit, creation/copy and delete in consistent slots for root, child and view rows', async () => {
    mount();
    await screen.findByRole('button', { name: `编辑：${me.name}` });
    for (const [name, expected] of [
        ['平台', ['新建子文件夹', '新建视图', '编辑', '删除']],
        ['迭代', ['新建视图', '编辑', '删除']],
        [me.name, ['创建副本', '编辑', '删除']],
    ] as const) {
        const group = screen.getByRole('group', { name: `${name}的操作` });
        expect(within(group).getAllByRole('button').map(button => button.getAttribute('aria-label'))).toEqual(expected.map(label => `${label}：${name}`));
        expect(within(group).getByRole('button', { name: `编辑：${name}` }).parentElement?.classList.contains('col-start-3')).toBe(true);
        expect(within(group).getByRole('button', { name: `删除：${name}` }).parentElement?.classList.contains('col-start-4')).toBe(true);
        expect(within(group).getByRole('button', { name: `${name === me.name ? '创建副本' : '新建视图'}：${name}` }).parentElement?.classList.contains('col-start-2')).toBe(true);
    }
});


it.each([
    ['projects', 'tabler-icon-layout-dashboard'],
    ['requirements', 'tabler-icon-file-description'],
    ['tasks', 'tabler-icon-clipboard-check'],
    ['bugs', 'tabler-icon-bug'],
    ['feedbacks', 'tabler-icon-message-reply'],
] as const)('uses a consistent Tabler icon for %s view rows', (entity, iconClass) => {
    const view = { ...me, entity, name: `${entity}视图` };
    const onOpen = vi.fn();
    render(<ViewManagementTable rows={[{ id: view.id, kind: 'view', depth: 1, view }]} catalog={catalog} collapsed={new Set()} forceExpand={false}
            loading={false} busy={false} onToggle={vi.fn()} onFavorite={vi.fn()}
            onEdit={vi.fn()} onEditFolder={vi.fn()} onCopy={vi.fn()} onDelete={vi.fn()}
            onCreateFolder={vi.fn()} onRetry={vi.fn()} onOpen={onOpen} />);
    const open = screen.getByRole('button', { name: `打开视图：${view.name}` });
    const actual = open.closest('td')!.querySelector('svg')!;
    expect(actual.classList.contains(iconClass)).toBe(true);
    expect(actual.getAttribute('width')).toBe('16');
    expect(actual.getAttribute('height')).toBe('16');
    expect(actual.getAttribute('stroke-width')).toBe('1.5');
    expect(actual.getAttribute('aria-hidden')).toBe('true');
    fireEvent.click(open);
    expect(onOpen).toHaveBeenCalledWith(view);
});


it('omits ownership labels on all folder levels before and after collapse', async () => {
    catalog.folders[0].scope = 'personal';
    catalog.folders.push({ ...catalog.folders[0], id: 'space-root', name: '空间目录', scope: 'space' });
    mount();
    await screen.findByRole('button', { name: `打开视图：${me.name}` });
    const root = screen.getByRole('button', { name: '文件夹：平台' }).closest('tr')!;
    const child = screen.getByRole('button', { name: '文件夹：迭代' }).closest('tr')!;
    const space = screen.getByRole('button', { name: '文件夹：空间目录' }).closest('tr')!;
    expect(within(root).queryByText('个人')).toBeNull();
    expect(within(child).queryByText('个人')).toBeNull();
    expect(within(child).queryByText('空间')).toBeNull();
    expect(within(space).queryByText('空间')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '文件夹：平台' }));
    expect(screen.getByRole('button', { name: '展开文件夹：平台' })).toBeTruthy();
    expect(within(root).queryByText('个人')).toBeNull();
});

it('allows a view editor to rename an admin-created cross-space view without changing inaccessible sources', async () => {
    const adminView: EntityView = { ...me, entity: 'bugs', name: '超管创建的BUG视图', ownerUserId: 'admin',
        management: { ...me.management!, sourceSpaceId: 'foreign-a', sourceSpaceIds: ['foreign-a', 'foreign-b'] } };
    store.fetchWithPins = vi.fn(async () => ({ views: [adminView], pinnedViews: [] }));
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '编辑：超管创建的BUG视图' }));
    await screen.findByText('无权限的数据源 1 / BUG');
    await waitFor(() => expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.change(screen.getByPlaceholderText('请输入视图名称'), { target: { value: '空间管理员改名' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(store.update).toHaveBeenCalledWith(adminView.id, expect.objectContaining({
        name: '空间管理员改名', spaceIds: ['s'],
        management: expect.objectContaining({ sourceSpaceId: 'foreign-a', sourceSpaceIds: ['foreign-a', 'foreign-b'] }),
    }), expect.objectContaining({ spaceId: 's', currentUserId: 'me' })));
});

it('prevents a source change from reaching the update API while an inaccessible source remains', async () => {
    const adminView: EntityView = { ...me, entity: 'bugs', name: '超管创建的BUG视图', ownerUserId: 'admin',
        management: { ...me.management!, sourceSpaceId: 'foreign-a', sourceSpaceIds: ['foreign-a', 'foreign-b'] } };
    store.fetchWithPins = vi.fn(async () => ({ views: [adminView], pinnedViews: [] }));
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '编辑：超管创建的BUG视图' }));
    const remove = await screen.findByRole('button', { name: '移除数据源：无权限的数据源 1 / BUG' });
    await waitFor(() => expect(remove.hasAttribute('disabled')).toBe(false));
    fireEvent.click(remove);
    expect(screen.getByRole('alert').textContent).toContain('修改后的数据源包含无权限的空间');
    expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(true);
    expect(store.update).not.toHaveBeenCalled();
});

it('loads more views inside a folder without showing outer pagination for 31 views', async () => {
    const views = Array.from({ length: 31 }, (_, i) => ({ ...me, id: `view-${String(i).padStart(2, '0')}`, name: `回归视图${i}` }));
    vi.mocked(store.fetchWithPins!).mockResolvedValue({ views, pinnedViews: [] });
    mount();
    await screen.findByRole('button', { name: '打开视图：回归视图0' });
    expect(screen.getByText('共 1 个文件夹 · 31 个视图')).toBeTruthy();
    expect(screen.queryByTestId('ui-pagination')).toBeNull();
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(20);
    expect(screen.getByText('加载更多（剩余 11 个）')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '加载更多视图：迭代' }));
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(31);
    expect(screen.queryByRole('button', { name: '加载更多视图：迭代' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '折叠文件夹：平台' }));
    expect(screen.queryByRole('button', { name: /^打开视图：/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '展开文件夹：平台' }));
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(31);
});
it('paginates root folders and resets pages when searching or switching tabs', async () => {
    catalog.folders = Array.from({ length: 21 }, (_, i) => ({ ...catalog.folders[0], id: `root-${i}`, name: `目录${i}` }));
    const views = Array.from({ length: 31 }, (_, i) => ({ ...me, id: `view-${String(i).padStart(2, '0')}`, name: `检索视图${i}`, management: { ...me.management!, folderId: 'root-0' } }));
    vi.mocked(store.fetchWithPins!).mockResolvedValue({ views, pinnedViews: [] });
    mount();
    await screen.findByRole('button', { name: '文件夹：目录0' });
    expect(screen.getByText('共 21 个文件夹 · 31 个视图')).toBeTruthy();
    expect(screen.getByDisplayValue('20 个文件夹/页')).toBeTruthy();
    fireEvent.click(within(screen.getByTestId('ui-pagination')).getByRole('button', { name: 'next' }));
    expect(screen.getByRole('button', { name: '文件夹：目录20' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '文件夹：目录0' })).toBeNull();
    fireEvent.change(screen.getByPlaceholderText('搜索视图名称'), { target: { value: '检索' } });
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(20);
    expect(screen.queryByRole('button', { name: /^文件夹：/ })).toBeNull();
    expect(screen.getByText('共 31 个视图')).toBeTruthy();
    expect(screen.getByDisplayValue('20 个视图/页')).toBeTruthy();
    fireEvent.click(within(screen.getByTestId('ui-pagination')).getByRole('button', { name: 'next' }));
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(11);
    fireEvent.click(screen.getByRole('tab', { name: '我创建的' }));
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(20);
    fireEvent.change(screen.getByPlaceholderText('搜索视图名称'), { target: { value: '' } });
    expect(screen.getByRole('button', { name: '文件夹：目录0' })).toBeTruthy();
    expect(screen.getByText('共 1 个文件夹 · 31 个视图')).toBeTruthy();
    expect(screen.queryByTestId('ui-pagination')).toBeNull();
});

it('shows standalone views at the top level and paginates them with folders without an unfiled group', async () => {
    catalog.folders = [catalog.folders[0]];
    const views = Array.from({ length: 25 }, (_, i) => ({ ...me, id: `standalone-${String(i).padStart(2, '0')}`, name: `独立视图${i}`, management: undefined }));
    vi.mocked(store.fetchWithPins!).mockResolvedValue({ views, pinnedViews: [] });
    mount();
    await screen.findByRole('button', { name: '打开视图：独立视图0' });
    expect(screen.queryByRole('button', { name: '文件夹：未归档' })).toBeNull();
    expect(screen.getByText('共 1 个文件夹 · 25 个视图')).toBeTruthy();
    expect(screen.getByDisplayValue('20 项/页')).toBeTruthy();
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(19);
    expect(screen.queryByRole('button', { name: /^加载更多视图：/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '折叠文件夹：平台' }));
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(19);
    fireEvent.click(within(screen.getByTestId('ui-pagination')).getByRole('button', { name: 'next' }));
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(6);
    expect(screen.queryByRole('button', { name: /^加载更多视图：/ })).toBeNull();
});
it('shows only a flat view list and view pagination when no folders exist', async () => {
    catalog.folders = [];
    const views = Array.from({ length: 21 }, (_, i) => ({ ...me, id: `flat-${i}`, name: `平铺视图${i}`, management: undefined }));
    vi.mocked(store.fetchWithPins!).mockResolvedValue({ views, pinnedViews: [] });
    mount();
    await screen.findByRole('button', { name: '打开视图：平铺视图0' });
    expect(screen.queryByRole('button', { name: /^文件夹：/ })).toBeNull();
    expect(screen.getByText('共 21 个视图')).toBeTruthy();
    expect(screen.getByDisplayValue('20 个视图/页')).toBeTruthy();
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(20);
    fireEvent.click(within(screen.getByTestId('ui-pagination')).getByRole('button', { name: 'next' }));
    expect(screen.getAllByRole('button', { name: /^打开视图：/ })).toHaveLength(1);
});


it('shows path-only folders without enabling folder actions or hiding readable views', async () => {
    catalog.folders = catalog.folders.map(folder => ({ ...folder, displayOnly: true, canMaintain: false, canCreateChild: false }));
    mount();
    await screen.findByRole('button', { name: `打开视图：${me.name}` });
    for (const name of ['平台', '迭代']) {
        expect(screen.getByRole('button', { name: `文件夹：${name}` })).toBeTruthy();
        expect(screen.queryByRole('button', { name: `收藏：${name}` })).toBeNull();
        expect(screen.queryByRole('button', { name: `新建视图：${name}` })).toBeNull();
        expect(screen.getByRole('button', { name: `编辑：${name}` }).hasAttribute('disabled')).toBe(true);
        expect(screen.getByRole('button', { name: `删除：${name}` }).hasAttribute('disabled')).toBe(true);
    }
    fireEvent.click(screen.getByRole('button', { name: '折叠文件夹：平台' }));
    expect(screen.queryByRole('button', { name: `打开视图：${me.name}` })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '展开文件夹：平台' }));
    expect(screen.getByRole('button', { name: `打开视图：${me.name}` })).toBeTruthy();
});
