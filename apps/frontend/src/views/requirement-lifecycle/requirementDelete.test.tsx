import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import { REQUIREMENT_LIST_REFRESH_EVENT } from '@/api/requirementApi';
import type { Requirement } from '@/types/requirementWorkflow';
import { useRequirementDeleteAction } from './useRequirementDeleteAction';

const mocks = vi.hoisted(() => ({ user: { is_super_admin: false, admin_space_ids: [] as string[] }, error: vi.fn() }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (selector: (state: unknown) => unknown) => selector({ user: mocks.user }) }));
vi.mock('@gate/gate-ui', async () => {
    const { MockModal } = await import('@/ui/test/gateUiMocks');
    return {
        Modal: MockModal,
        Button: ({ children, onClick, disabled }: { children: React.ReactNode; onClick?: () => void; disabled?: boolean }) => <button onClick={onClick} disabled={disabled}>{children}</button>,
        showNotification: vi.fn(),
    };
});
vi.mock('@/utils/request', () => ({ request: { delete: vi.fn() } }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: mocks.error }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));
const req = { id: 'req-1', requirementNo: 'REQ-5343', title: '删除测试', spaceId: 'space-1', creatorId: 'creator' } as Requirement;
const clients: QueryClient[] = [];
beforeEach(() => {
    mocks.user = { is_super_admin: false, admin_space_ids: [] };
    mocks.error.mockReset();
    vi.mocked(request.delete).mockReset().mockResolvedValue({ data: { id: req.id } });
});
afterEach(() => { clients.forEach(client => client.clear()); clients.length = 0; });
function Harness({ requirement = req, done }: { requirement?: Requirement; done: () => void }) {
    const action = useRequirementDeleteAction(requirement, done, 1800);
    return <>{action.menuItem && <button onClick={action.menuItem.onClick}>{action.menuItem.label}</button>}{action.dialog}</>;
}
function mount() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    clients.push(client);
    const done = vi.fn();
    const view = render(<QueryClientProvider client={client}><Harness done={done} /></QueryClientProvider>);
    return { client, done, ...view };
}
it.each([
    ['system administrator', true, [], true],
    ['own space administrator', false, ['space-1'], true],
    ['other space administrator', false, ['space-2'], false],
    ['ordinary creator', false, [], false],
] as const)('%s sees correct delete entry', (_role, system, spaces, allowed) => {
    mocks.user = { is_super_admin: system, admin_space_ids: [...spaces] };
    mount();
    expect(Boolean(screen.queryByRole('button', { name: '删除需求' }))).toBe(allowed);
    expect(request.delete).not.toHaveBeenCalled();
});
it('confirm shows identity; cancel does not delete', () => {
    mocks.user.is_super_admin = true;
    mount();
    fireEvent.click(screen.getByRole('button', { name: '删除需求' }));
    expect(screen.getByText(/REQ-5343 删除测试/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(request.delete).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '删除' })).toBeNull();
});
it('success deletes once, clears detail, refreshes collections and closes preview', async () => {
    mocks.user.admin_space_ids = ['space-1'];
    const { client, done } = mount();
    client.setQueryData(['requirement', req.id], req);
    client.setQueryData(['workbench', 'work-items'], ['task-1']);
    client.setQueryData(['project-related-requirements', 'project-1'], [req]);
    const refresh = vi.fn();
    window.addEventListener(REQUIREMENT_LIST_REFRESH_EVENT, refresh);
    let finish!: (value: unknown) => void;
    vi.mocked(request.delete).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    try {
        fireEvent.click(screen.getByRole('button', { name: '删除需求' }));
        const confirm = screen.getByRole('button', { name: '删除' });
        fireEvent.click(confirm); fireEvent.click(confirm);
        await waitFor(() => expect(request.delete).toHaveBeenCalledTimes(1));
        expect(done).not.toHaveBeenCalled();
        await act(async () => finish({ data: { id: req.id } }));
        await waitFor(() => expect(done).toHaveBeenCalledTimes(1));
        expect(request.delete).toHaveBeenCalledWith('/api/requirements/req-1', { skipErrorToast: true });
        expect(client.getQueryData(['requirement', req.id])).toBeUndefined();
        expect(client.getQueryState(['workbench', 'work-items'])?.isInvalidated).toBe(true);
        expect(client.getQueryState(['project-related-requirements', 'project-1'])?.isInvalidated).toBe(true);
        expect(refresh).toHaveBeenCalledTimes(1);
    } finally { window.removeEventListener(REQUIREMENT_LIST_REFRESH_EVENT, refresh); }
});
it('failed delete keeps confirmation and detail, allows retry', async () => {
    mocks.user.is_super_admin = true;
    const { client, done } = mount();
    client.setQueryData(['requirement', req.id], req);
    vi.mocked(request.delete).mockRejectedValueOnce(new Error('该需求有正在执行的任务'));
    fireEvent.click(screen.getByRole('button', { name: '删除需求' }));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(mocks.error).toHaveBeenCalledTimes(1));
    expect(done).not.toHaveBeenCalled();
    expect(client.getQueryData(['requirement', req.id])).toEqual(req);
    await waitFor(() => expect((screen.getByRole('button', { name: '删除' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(done).toHaveBeenCalledTimes(1));
});
