import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import { GroupsPage } from './GroupsPage';
import type { GroupBusinessNode } from './groupBusinessLines';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), post: vi.fn(), patch: vi.fn(), delete: vi.fn() } }));

let failNextPage = false;
let editing = false;
let businessLines: GroupBusinessNode[];
let storedBusinessIds: string[];
let memberIds: string[];
let failBusinesses = false;
let incompleteBusinesses = false;
const existingGroup = {
    id: 'group-1', name: 'QC group', description: 'QC team', groupType: 'NORMAL',
    businessPermissions: [{ businessId: 'business-1', businessName: 'GateCodrive' }],
    spaceId: 'space-1', createdBy: 'owner-1', createdAt: 0, updatedAt: 0,
};

function usersPage(keyword: string, page: number, pageSize: number) {
    const total = keyword === 'missing' ? 0 : keyword === 'dev' ? 1 : 51;
    const start = (page - 1) * pageSize;
    const list = Array.from({ length: Math.max(0, Math.min(pageSize, total - start)) }, (_, index) => ({
        id: `${keyword || 'all'}-${start + index + 1}`,
        userKey: `${keyword || 'all'}-${start + index + 1}`,
        username: `${keyword || 'all'} member ${start + index + 1}`,
        department: 'Engineering', status: 'ACTIVE', roles: [], createdAt: 0, updatedAt: 0,
    }));
    return { list, total, page, pageSize };
}

beforeEach(() => {
    failNextPage = false;
    editing = false;
    failBusinesses = false;
    incompleteBusinesses = false;
    businessLines = [{ id: 'business-1', name: 'GateCodrive', status: 'ACTIVE' }];
    storedBusinessIds = ['business-1'];
    memberIds = ['existing-1'];
    vi.mocked(request.get).mockReset();
    vi.mocked(request.post).mockReset();
    vi.mocked(request.patch).mockReset();
    vi.mocked(request.delete).mockReset();
    vi.mocked(request.get).mockImplementation(async (path) => {
        const url = new URL(String(path), 'https://codrive.test');
        if (url.pathname === '/api/users') {
            if (failNextPage && url.searchParams.get('keyword') === 'qc' && url.searchParams.get('page') === '2') {
                throw new Error('Unable to load members');
            }
            return { data: usersPage(url.searchParams.get('keyword') ?? '', Number(url.searchParams.get('page') ?? 1), Number(url.searchParams.get('pageSize') ?? 50)) };
        }
        if (url.pathname === '/api/spaces') return { data: { list: [{ id: 'space-1', name: 'Test space' }], total: 1 } };
        if (url.pathname === '/api/user-groups') return { data: { list: editing ? [existingGroup] : [], total: editing ? 1 : 0 } };
        if (url.pathname === '/api/user-groups/group-1') return { data: {
            ...existingGroup, businessPermissions: storedBusinessIds.map((businessId) => ({ businessId })),
        } };
        if (url.pathname === '/api/user-groups/group-1/members') return { data: { list: memberIds.map((userId) => ({
            id: `membership-${userId}`, userId, userKey: userId, username: userId === 'existing-1' ? 'Existing member' : `${userId} saved`,
            joinedBy: 'owner-1', joinedAt: 0,
        })), total: memberIds.length } };
        if (url.pathname === '/api/businesses') {
            if (failBusinesses) throw new Error('Business loading failed');
            // 与真实 handler 一致：省略 pageSize 才返回全部，显式传 0 会回退到 20。
            const requestedPageSize = Number(url.searchParams.get('pageSize'));
            const pageSize = url.searchParams.has('pageSize')
                ? Math.min(requestedPageSize > 0 ? requestedPageSize : 20, 100)
                : businessLines.length;
            return { data: {
                list: businessLines.slice(0, pageSize),
                total: businessLines.length + (incompleteBusinesses ? 1 : 0),
                page: 1,
                pageSize,
            } };
        }
        throw new Error(`Unexpected GET ${url.pathname}`);
    });
    vi.mocked(request.post).mockImplementation(async (path, body) => {
        if (String(path).endsWith('/members')) memberIds.push((body as { userId: string }).userId);
        return { data: { ...existingGroup, ...(body as object) } };
    });
    vi.mocked(request.delete).mockImplementation(async (path) => {
        memberIds = memberIds.filter((id) => !String(path).endsWith(`/members/${id}`));
        return { data: null };
    });
    vi.mocked(request.patch).mockResolvedValue({ data: { id: 'group-1' } });
});

function renderPage() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    render(<QueryClientProvider client={client}><MemoryRouter initialEntries={['/?spaceId=space-1']}><GroupsPage /></MemoryRouter></QueryClientProvider>);
    return client;
}

async function openCreate() {
    renderPage();
    const create = await screen.findByRole('button', { name: /新建群组/ });
    await waitFor(() => expect((create as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(create);
    return screen.getByRole('dialog');
}

function searchMembers(dialog: HTMLElement, keyword: string) {
    fireEvent.change(within(dialog).getByRole('textbox', { name: '搜索用户和部门' }), { target: { value: keyword } });
}

it('shows the full search total and lets users select and save members beyond the first 50 results', async () => {
    const dialog = await openCreate();
    searchMembers(dialog, 'qc');
    await within(dialog).findByText('qc member 1');
    expect(within(dialog).getByText('51 条结果')).toBeTruthy();
    const first = within(dialog).getByText('qc member 1').parentElement?.parentElement?.parentElement;
    fireEvent.click(within(first!).getByRole('button', { name: '添加' }));
    fireEvent.click(within(dialog).getByTestId('gate-pagination-next'));
    await within(dialog).findByText('qc member 51');
    expect((within(dialog).getByTestId('gate-pagination-next') as HTMLButtonElement).disabled).toBe(true);
    expect(within(dialog).getByText('qc member 1')).toBeTruthy();
    const last = within(dialog).getByText('qc member 51').parentElement?.parentElement?.parentElement;
    fireEvent.click(within(last!).getByRole('button', { name: '添加' }));
    expect(within(dialog).getByText('已选择 2')).toBeTruthy();
    fireEvent.change(within(dialog).getByPlaceholderText('请输入群组名称'), { target: { value: 'QC group' } });
    fireEvent.change(within(dialog).getByPlaceholderText('输入群组描述，帮助识别职责边界'), { target: { value: 'QC team' } });
    fireEvent.click(within(dialog).getByRole('button', { name: '请选择业务线' }));
    fireEvent.click(await screen.findByRole('checkbox', { name: 'GateCodrive' }));
    fireEvent.click(within(dialog).getByRole('button', { name: '创建' }));
    await waitFor(() => {
        expect(request.post).toHaveBeenCalledWith('/api/user-groups/group-1/members', { userId: 'qc-1' });
        expect(request.post).toHaveBeenCalledWith('/api/user-groups/group-1/members', { userId: 'qc-51' });
    });
});

it('resets to the first page when changing or clearing the search and keeps selected members', async () => {
    const dialog = await openCreate();
    searchMembers(dialog, 'qc');
    await within(dialog).findByText('qc member 1');
    fireEvent.click(within(dialog).getByTestId('gate-pagination-next'));
    const member = await within(dialog).findByText('qc member 51');
    fireEvent.click(within(member.parentElement!.parentElement!.parentElement!).getByRole('button', { name: '添加' }));
    searchMembers(dialog, 'dev');
    await within(dialog).findByText('dev member 1');
    expect(within(dialog).getByText('1 条结果')).toBeTruthy();
    expect(within(dialog).queryByRole('navigation', { name: '候选成员分页' })).toBeNull();
    expect(within(dialog).getByText('qc member 51')).toBeTruthy();
    searchMembers(dialog, '');
    await within(dialog).findByText('all member 1');
    expect(within(dialog).getByTestId('gate-pagination-label').textContent).toBe('1/2');
    expect(within(dialog).getByText('qc member 51')).toBeTruthy();
    const requests = vi.mocked(request.get).mock.calls.map(([path]) => new URL(String(path), 'https://codrive.test'));
    expect(requests.some((url) => url.searchParams.get('keyword') === 'qc' && url.searchParams.get('page') === '2' && url.searchParams.get('pageSize') === '50' && url.searchParams.get('status') === 'ACTIVE')).toBe(true);
    expect(requests.some((url) => url.searchParams.get('keyword') === 'dev' && url.searchParams.get('page') === '2')).toBe(false);
});

it('paginates without a keyword and resets pagination when reopening the editor', async () => {
    const dialog = await openCreate();
    await within(dialog).findByText('all member 1');
    fireEvent.click(within(dialog).getByTestId('gate-pagination-next'));
    await within(dialog).findByText('all member 51');
    fireEvent.click(within(dialog).getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByRole('button', { name: /新建群组/ }));
    await screen.findByText('all member 1');
    expect(screen.getByTestId('gate-pagination-label').textContent).toBe('1/2');
});

it('shows a failed page and retries the same search and page', async () => {
    const dialog = await openCreate();
    searchMembers(dialog, 'qc');
    await within(dialog).findByText('qc member 1');
    failNextPage = true;
    fireEvent.click(within(dialog).getByTestId('gate-pagination-next'));
    const error = await within(dialog).findByRole('alert');
    expect(error.textContent).toContain('成员列表加载失败');
    expect(within(dialog).queryByText('没有匹配的成员')).toBeNull();
    failNextPage = false;
    fireEvent.click(within(dialog).getByRole('button', { name: '重试' }));
    await within(dialog).findByText('qc member 51');
    expect(within(dialog).getByTestId('gate-pagination-label').textContent).toBe('2/2');
});

it('shows an empty search result without pagination', async () => {
    const dialog = await openCreate();
    searchMembers(dialog, 'missing');
    await within(dialog).findByText('没有匹配的成员');
    expect(within(dialog).getByText('0 条结果')).toBeTruthy();
    expect(within(dialog).queryByRole('navigation', { name: '候选成员分页' })).toBeNull();
});

it('preserves existing group members while adding a member from the second search page', async () => {
    editing = true;
    renderPage();
    fireEvent.click(await screen.findByText('QC group'));
    const dialog = screen.getByRole('dialog');
    await within(dialog).findByText('Existing member');
    searchMembers(dialog, 'qc');
    await within(dialog).findByText('qc member 1');
    fireEvent.click(within(dialog).getByTestId('gate-pagination-next'));
    const member = await within(dialog).findByText('qc member 51');
    fireEvent.click(within(member.parentElement!.parentElement!.parentElement!).getByRole('button', { name: '添加' }));
    expect(within(dialog).getByText('已选择 2')).toBeTruthy();
    expect(within(dialog).getByText('Existing member')).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(request.post).toHaveBeenCalledWith('/api/user-groups/group-1/members', { userId: 'qc-51' });
    expect(request.delete).not.toHaveBeenCalled();
});

async function openEdit() {
    editing = true;
    const client = renderPage();
    fireEvent.click(await screen.findByText('QC group'));
    const dialog = screen.getByRole('dialog');
    await within(dialog).findByText('Existing member');
    return { dialog, client };
}

async function addFirstMember(dialog: HTMLElement) {
    const member = await within(dialog).findByText('all member 1');
    fireEvent.click(within(member.parentElement!.parentElement!.parentElement!).getByRole('button', { name: '添加' }));
}

function useHistoricalBindings() {
    businessLines = [{
        id: 'parent', name: '交易', status: 'ACTIVE', children: [
            { id: 'spot', name: '现货', status: 'ACTIVE' },
            { id: 'futures', name: '合约', status: 'ACTIVE' },
            { id: 'paused-child', name: '停用二级', status: 'INACTIVE' },
        ],
    }, { id: 'leaf', name: '钱包', status: 'ACTIVE' }, { id: 'paused', name: '停用一级', status: 'INACTIVE' }];
    storedBusinessIds = ['parent', 'leaf', 'paused', 'paused-child', 'unknown'];
}

it('expands historical bindings, drops invalid IDs and saves leaf IDs only before changing members', async () => {
    useHistoricalBindings();
    const { dialog } = await openEdit();
    expect(within(dialog).getByRole('button', { name: '现货, 合约, 钱包' })).toBeTruthy();
    await addFirstMember(dialog);
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(request.patch).toHaveBeenNthCalledWith(1, '/api/user-groups/group-1', expect.objectContaining({
        businessPermissions: [{ businessId: 'spot' }, { businessId: 'futures' }, { businessId: 'leaf' }],
    }));
    expect(vi.mocked(request.patch).mock.invocationCallOrder[0]).toBeLessThan(vi.mocked(request.post).mock.invocationCallOrder[0]);
    expect(request.patch).toHaveBeenNthCalledWith(2, '/api/user-groups/group-1', { name: 'QC group' });
});

it('preserves a manual child removal and form edits across background refreshes', async () => {
    useHistoricalBindings();
    const { dialog, client } = await openEdit();
    fireEvent.click(within(dialog).getByRole('button', { name: '清除合约' }));
    await addFirstMember(dialog);
    await client.invalidateQueries({ queryKey: ['user-groups'] });
    expect(within(dialog).getByText('已选择 2')).toBeTruthy();
    expect(within(dialog).getByRole('button', { name: '现货, 钱包' })).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(request.patch).toHaveBeenNthCalledWith(1, '/api/user-groups/group-1', expect.objectContaining({
        businessPermissions: [{ businessId: 'spot' }, { businessId: 'leaf' }],
    }));
});

it('does not change members when business binding validation fails', async () => {
    const { dialog } = await openEdit();
    await addFirstMember(dialog);
    vi.mocked(request.patch).mockRejectedValueOnce(new Error('请绑定当前空间内启用中的最后一级业务线'));
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(request.patch).toHaveBeenCalledTimes(1));
    await waitFor(() => expect((within(dialog).getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(false));
    expect(request.post).not.toHaveBeenCalled();
    expect(request.delete).not.toHaveBeenCalled();
    expect(within(dialog).getByText('已选择 2')).toBeTruthy();
});

it('reports partial member synchronization and retries only missing changes', async () => {
    const { dialog } = await openEdit();
    await addFirstMember(dialog);
    const member = within(dialog).getByText('all member 2');
    fireEvent.click(within(member.parentElement!.parentElement!.parentElement!).getByRole('button', { name: '添加' }));
    vi.mocked(request.post).mockRejectedValueOnce(new Error('Member synchronization failed'));
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(within(dialog).getByRole('alert').textContent).toContain('群组资料和业务线已保存，成员未全部同步，请点击保存重试'));
    expect(within(dialog).getByText('已选择 3')).toBeTruthy();
    expect(request.patch).toHaveBeenCalledTimes(1);
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const added = vi.mocked(request.post).mock.calls.map(([, body]) => (body as { userId: string }).userId);
    expect(added.filter((id) => id === 'all-1')).toHaveLength(2);
    expect(added.filter((id) => id === 'all-2')).toHaveLength(1);
});

it('reports a failed final snapshot and retries without adding the same member again', async () => {
    const { dialog } = await openEdit();
    await addFirstMember(dialog);
    vi.mocked(request.patch).mockResolvedValueOnce({ data: existingGroup }).mockRejectedValueOnce(new Error('Snapshot failed'));
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(within(dialog).getByRole('alert').textContent).toContain('群组资料、业务线和成员已保存，最终同步失败，请点击保存重试'));
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(request.post).toHaveBeenCalledTimes(1);
    expect(request.patch).toHaveBeenCalledTimes(3);
});

it('blocks saving when business loading fails and supports retrying it', async () => {
    failBusinesses = true;
    editing = true;
    renderPage();
    fireEvent.click(await screen.findByText('QC group'));
    const dialog = screen.getByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await within(dialog).findByText('业务线未完整加载，请重新加载后再保存');
    expect(request.patch).not.toHaveBeenCalled();
    expect(request.post).not.toHaveBeenCalled();
    failBusinesses = false;
    fireEvent.click(await within(dialog).findByRole('button', { name: '重新加载业务线' }));
    await within(dialog).findByText('Existing member');
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('requests the full business tree and blocks truncated results', async () => {
    incompleteBusinesses = true;
    editing = true;
    renderPage();
    fireEvent.click(await screen.findByText('QC group'));
    const dialog = screen.getByRole('dialog');
    const businessRequest = vi.mocked(request.get).mock.calls.find(([path]) => String(path).startsWith('/api/businesses?'));
    expect(new URL(String(businessRequest?.[0]), 'https://codrive.test').searchParams.has('pageSize')).toBe(false);
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await within(dialog).findByText('业务线未完整加载，请重新加载后再保存');
    expect(request.patch).not.toHaveBeenCalled();
    expect(request.post).not.toHaveBeenCalled();
});

it('loads more than 20 business lines, restores five members and saves an added member', async () => {
    businessLines = Array.from({ length: 31 }, (_, index) => ({
        id: `business-${index + 1}`, name: `业务线 ${index + 1}`, status: 'ACTIVE',
    }));
    storedBusinessIds = ['business-31'];
    memberIds = ['existing-1', 'existing-2', 'existing-3', 'existing-4', 'existing-5'];
    const { dialog } = await openEdit();
    expect(within(dialog).getByText('已选择 5')).toBeTruthy();
    expect(within(dialog).getByRole('button', { name: '业务线 31' })).toBeTruthy();
    expect(within(dialog).queryByRole('button', { name: '重新加载业务线' })).toBeNull();
    await addFirstMember(dialog);
    expect(within(dialog).getByText('已选择 6')).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(request.patch).toHaveBeenNthCalledWith(1, '/api/user-groups/group-1', expect.objectContaining({
        businessPermissions: [{ businessId: 'business-31' }],
    }));
    expect(request.post).toHaveBeenCalledWith('/api/user-groups/group-1/members', { userId: 'all-1' });
    expect(request.delete).not.toHaveBeenCalled();
    expect(memberIds).toHaveLength(6);
});

it('requires a valid business line when all historical bindings are invalid', async () => {
    storedBusinessIds = ['unknown'];
    const { dialog } = await openEdit();
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await within(dialog).findByText('请至少绑定一个业务线');
    expect(request.patch).not.toHaveBeenCalled();
    expect(request.post).not.toHaveBeenCalled();
});

it('saves bindings before removing a member and emits the final member snapshot', async () => {
    const { dialog } = await openEdit();
    const member = within(dialog).getByText('Existing member');
    fireEvent.click(within(member.parentElement!.parentElement!.parentElement!).getByRole('button', { name: '移除' }));
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(request.delete).toHaveBeenCalledWith('/api/user-groups/group-1/members/existing-1');
    expect(vi.mocked(request.patch).mock.invocationCallOrder[0]).toBeLessThan(vi.mocked(request.delete).mock.invocationCallOrder[0]);
    expect(request.patch).toHaveBeenLastCalledWith('/api/user-groups/group-1', { name: 'QC group' });
});

it('retries member synchronization after creation without creating a duplicate group', async () => {
    memberIds = [];
    const dialog = await openCreate();
    await addFirstMember(dialog);
    fireEvent.change(within(dialog).getByPlaceholderText('请输入群组名称'), { target: { value: 'QC group' } });
    fireEvent.change(within(dialog).getByPlaceholderText('输入群组描述，帮助识别职责边界'), { target: { value: 'QC team' } });
    fireEvent.click(within(dialog).getByRole('button', { name: '请选择业务线' }));
    fireEvent.click(await screen.findByRole('checkbox', { name: 'GateCodrive' }));
    vi.mocked(request.post).mockResolvedValueOnce({ data: existingGroup }).mockRejectedValueOnce(new Error('Member synchronization failed'));
    fireEvent.click(within(dialog).getByRole('button', { name: '创建' }));
    await waitFor(() => expect(within(dialog).getByRole('alert').textContent).toContain('成员未全部同步'));
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(vi.mocked(request.post).mock.calls.filter(([path]) => path === '/api/user-groups')).toHaveLength(1);
    expect(memberIds).toEqual(['all-1']);
});
