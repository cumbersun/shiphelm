import { useState } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { showNotification } from '@gate/gate-ui';
import { request } from '@/utils/request';
import { REQUIREMENT_LIST_REFRESH_EVENT, useRequirementArtifactsQuery, useRequirementQuery } from '@/api/requirementApi';
import { useRequirementAcceptanceReportsQuery } from '@/api/acceptanceReportApi';
import { useRequirementDocumentWorkItemsQuery, useWorkItemsQuery } from '@/api/workItemsApi';
import { invalidateForSignal, invalidateForVersionDiff } from '@/hooks/useRealtime';
import { useRequirementDeleteAction } from './useRequirementDeleteAction';

const mocks = vi.hoisted(() => ({ error: vi.fn() }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (selector: (state: unknown) => unknown) => selector({ user: { is_super_admin: true } }) }));
vi.mock('@gate/gate-ui', async () => {
    const { MockModal } = await import('@/ui/test/gateUiMocks');
    return {
        Modal: MockModal,
        Button: ({ children, onClick, disabled }: { children: React.ReactNode; onClick?: () => void; disabled?: boolean }) => <button disabled={disabled} onClick={onClick}>{children}</button>,
        showNotification: vi.fn(),
    };
});
vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), delete: vi.fn() } }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: mocks.error }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));
const req = { id: 'req-1', requirementNo: 'REQ-5343', title: '删除测试', spaceId: 'space-1', cards: [], phases: [] };
const taskQuery = { requirementId: req.id, workItemType: 'requirement', limit: 500 };
const clients: QueryClient[] = [];
beforeEach(() => { vi.clearAllMocks(); });
afterEach(() => { clients.forEach(client => client.clear()); clients.length = 0; });

function Detail({ close }: { close: () => void }) {
    const detail = useRequirementQuery(req.id);
    const tasks = useWorkItemsQuery(taskQuery);
    const action = useRequirementDeleteAction(detail.data, close, 1800);
    return <div data-testid="drawer">
        <span>{detail.data?.title}</span><span>{tasks.data?.items.length} tasks</span>
        {action.menuItem && <button onClick={action.menuItem.onClick}>删除需求</button>}{action.dialog}
    </div>;
}
function Page({ closed }: { closed: () => void }) {
    const [open, setOpen] = useState(true);
    useWorkItemsQuery({ requirementId: 'req-2' });
    return open ? <Detail close={() => { setOpen(false); closed(); }} /> : <div>需求列表</div>;
}

it('closes the mounted drawer before refresh; cancels reads and ignores concurrent deletion signals', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: 1 }, mutations: { retry: false } } });
    clients.push(client);
    const closed = vi.fn();
    let deleted = false;
    let finishDelete!: () => void;
    let slowReads = false;
    const aborted: string[] = [];
    const staleReads: string[] = [];
    vi.mocked(request.get).mockImplementation(async (url, config) => {
        const scoped = String(url).includes('req-1');
        if (deleted && scoped) { staleReads.push(String(url)); throw new Error('requirement not found'); }
        if (slowReads && scoped) {
            return new Promise((_resolve, reject) => {
                config?.signal?.addEventListener?.('abort', () => {
                    aborted.push(String(url)); reject(new Error('aborted'));
                });
            });
        }
        return { data: String(url).startsWith('/api/requirements/') ? req : { items: [], total: 0 } };
    });
    vi.mocked(request.delete).mockImplementation(() => new Promise(resolve => {
        finishDelete = () => { deleted = true; resolve({ data: { id: req.id } }); };
    }));
    const refresh = vi.fn(() => expect(screen.queryByTestId('drawer')).toBeNull());
    window.addEventListener(REQUIREMENT_LIST_REFRESH_EVENT, refresh);
    try {
        render(<QueryClientProvider client={client}><Page closed={closed} /></QueryClientProvider>);
        await screen.findByRole('button', { name: '删除需求' });
        await screen.findByText('0 tasks');
        slowReads = true;
        act(() => {
            void client.invalidateQueries({ queryKey: ['requirement', req.id] });
            void client.invalidateQueries({ queryKey: ['work-items', taskQuery] });
        });
        await waitFor(() => expect(client.isFetching()).toBe(2));
        fireEvent.click(screen.getByRole('button', { name: '删除需求' }));
        fireEvent.click(screen.getByRole('button', { name: '删除' }));
        await waitFor(() => expect(request.delete).toHaveBeenCalledTimes(1));
        expect(aborted).toHaveLength(2);
        const readCount = vi.mocked(request.get).mock.calls.length;
        act(() => {
            invalidateForSignal(client, { event: 'requirement.deleted', object_type: 'requirement', object_id: req.id, changed_at: '', source: 'web' });
            invalidateForSignal(client, { event: 'work_item.updated', object_type: 'requirement', object_id: req.id, changed_at: '', source: 'web' });
            const previous = { artifacts: '', work_items: '', activity: '', schedules: '', probe_interval_seconds: 30, sse_enabled: false };
            invalidateForVersionDiff(client, req.id, previous, { ...previous, work_items: 'v2' });
        });
        expect(vi.mocked(request.get).mock.calls).toHaveLength(readCount);
        await act(async () => finishDelete());
        await screen.findByText('需求列表');
        expect(closed).toHaveBeenCalledTimes(1);
        expect(refresh).toHaveBeenCalledTimes(1);
        expect(showNotification).toHaveBeenCalledExactlyOnceWith({ type: 'success', message: '删除成功' });
        expect(staleReads).toEqual([]);
        expect(mocks.error).not.toHaveBeenCalled();
        expect(client.getQueryData(['requirement', req.id])).toBeUndefined();
        expect(client.getQueryData(['work-items', taskQuery])).toBeUndefined();
        expect(vi.mocked(request.get).mock.calls.filter(([url]) => String(url).includes('req-2'))).toHaveLength(2);
    } finally { window.removeEventListener(REQUIREMENT_LIST_REFRESH_EVENT, refresh); }
});

it('failed deletion keeps the drawer and resumes its queries for retry', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    clients.push(client);
    const closed = vi.fn();
    vi.mocked(request.get).mockImplementation(async (url) => ({ data: String(url).startsWith('/api/requirements/') ? req : { items: [], total: 0 } }));
    vi.mocked(request.delete).mockRejectedValue(new Error('该需求有正在执行的任务'));
    render(<QueryClientProvider client={client}><Page closed={closed} /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '删除需求' }));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(mocks.error).toHaveBeenCalledTimes(1));
    expect(screen.getByTestId('drawer')).toBeTruthy();
    expect(closed).not.toHaveBeenCalled();
    expect(showNotification).not.toHaveBeenCalled();
    await waitFor(() => expect(client.isMutating()).toBe(0));
    const before = vi.mocked(request.get).mock.calls.length;
    await act(async () => { await client.invalidateQueries({ queryKey: ['work-items', taskQuery] }); });
    expect(vi.mocked(request.get).mock.calls.length).toBeGreaterThan(before);
});

it('does not reread a deleted requirement while its drawer is still mounted', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    clients.push(client);
    const reads: string[] = [];
    vi.mocked(request.get).mockImplementation(async (url) => {
        reads.push(String(url));
        return { data: String(url).startsWith('/api/requirements/') && !String(url).includes('/artifacts') && !String(url).includes('/acceptance-reports')
            ? req
            : { items: [], total: 0, offset: 0, reports: [], artifacts: [] } };
    });
    let finishDelete!: () => void;
    vi.mocked(request.delete).mockImplementation(() => new Promise(resolve => {
        finishDelete = () => resolve({ data: { id: req.id } });
    }));
    function StayMounted() {
        const detail = useRequirementQuery(req.id);
        useRequirementDocumentWorkItemsQuery(req.id);
        useWorkItemsQuery(taskQuery);
        useRequirementArtifactsQuery(req.id, { scope: 'requirement' });
        useRequirementAcceptanceReportsQuery(req.id);
        const action = useRequirementDeleteAction(detail.data, () => {}, 1800);
        return <>{action.menuItem && <button onClick={action.menuItem.onClick}>删除需求</button>}{action.dialog}</>;
    }
    render(<QueryClientProvider client={client}><StayMounted /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '删除需求' }));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(request.delete).toHaveBeenCalledTimes(1));
    const before = reads.length;
    await act(async () => finishDelete());
    await waitFor(() => expect(client.isMutating()).toBe(0));
    await act(async () => {
        invalidateForSignal(client, { event: 'work_item.updated', object_type: 'requirement', object_id: req.id, changed_at: '', source: 'web' });
        await client.invalidateQueries({ queryKey: ['work-items'] });
        await client.invalidateQueries({ queryKey: ['requirement', req.id] });
    });
    expect(reads.slice(before).filter((url) => url.includes(req.id))).toEqual([]);
    expect(showNotification).toHaveBeenCalledExactlyOnceWith({ type: 'success', message: '删除成功' });
});
