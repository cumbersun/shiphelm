import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { request } from '@/utils/request';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { BoardPageV5 } from './BoardPageV5';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), patch: vi.fn(), post: vi.fn(), delete: vi.fn() } }));
vi.mock('@/hooks/useRealtime', () => ({ useRealtime: vi.fn() }));
vi.mock('@/lib/analytics/AnalyticsRuntime', () => ({ useAnalyticsView: vi.fn() }));
vi.mock('@/views/navigation', () => ({ useDocumentTitle: vi.fn() }));
vi.mock('@/ui/RightDrawer', async (original) => ({
    ...await original<typeof import('@/ui/RightDrawer')>(),
    RightDrawer: () => null,
}));
// These editable surfaces are outside the restricted branch. Keeping them
// inert avoids editor/worker dependencies; BoardPage and its report stay real.
vi.mock('./RollbackCardModal', () => ({ RollbackCardModal: () => null }));
vi.mock('./TaskManagementPanelV5', () => ({ TaskManagementPanelV5: () => null }));
vi.mock('./RequirementDescriptionPanelV5', () => ({ RequirementDescriptionPanelV5: () => null }));
vi.mock('./RequirementTranslationPanelV5', () => ({ RequirementTranslationPanelV5: () => null }));
vi.mock('./RequirementBugPanelV5', () => ({ RequirementBugPanelV5: () => null }));
vi.mock('./RequirementDocumentsPanelV5', () => ({ RequirementDocumentsPanelV5: () => null }));
vi.mock('@/components/activity/ActivityTimelinePanel', () => ({ ActivityTimelinePanel: () => null }));
vi.mock('./work-item-execution-v5', () => ({ WorkItemExecutionViewV5: () => null }));
vi.mock('./acceptance-report/AcceptanceReportView', () => ({ AcceptanceReportView: () => null }));
vi.mock('@/views/requirement-create/CreateRequirementPage', () => ({ CreateRequirementPage: () => null }));
vi.mock('@/components/RichTextEditor', () => ({ RichTextEditor: () => null }));
vi.mock('@/components/work-item-tags/WorkItemTagField', () => ({ WorkItemTagField: () => null }));
vi.mock('@/views/topics/MarkdownCodeBlock', () => ({ MarkdownCodeBlock: () => null }));

const requirementId = '11111111-1111-4111-8111-111111111111';
const snapshotId = '22222222-2222-4222-8222-222222222222';
const source = `/api/requirements/${requirementId}`;
const metadata = { id: snapshotId, requirementId, workItemId: 'completed-pd-task', reportVersion: 7, submittedBy: 'pd', submittedAt: '2026-11-02T01:00:00Z', completedAt: '2026-11-02T02:00:00Z' };
const context = { requirementId, requirementNo: 'REQ-7193', title: '复核受限需求', spaceId: 'space', readOnly: true, snapshots: [metadata] };
const attachment = `${source}/acceptance-snapshots/${snapshotId}/attachments/image/content`;
let client: QueryClient;
let sourceStatus: number;
let reportDenied: boolean;
const cachedRequirement = { id: requirementId, requirementNo: 'REQ-7193', title: '不应再展示的普通详情', cards: {}, phases: [], participants: {}, status: 'in_progress', priority: 'P2', spaceId: 'space' };
const originalUser = useCurrentUserStore.getState().user;
const createURL = URL.createObjectURL, revokeURL = URL.revokeObjectURL;

beforeEach(() => {
    vi.clearAllMocks(); sourceStatus = 403; reportDenied = false;
    client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    useCurrentUserStore.setState({ user: { userId: 'reviewer', username: '复核人', user_key: 'reviewer', roles: [], is_super_admin: false } });
    URL.createObjectURL = vi.fn(() => 'blob:board-frozen-image'); URL.revokeObjectURL = vi.fn();
    vi.mocked(request.get).mockImplementation(async url => {
        const path = String(url);
        if (path === source) throw Object.assign(new Error('source unavailable'), { status: sourceStatus });
        if (path === `${source}/acceptance-review-context`) {
            if (reportDenied) throw Object.assign(new Error('review transferred'), { status: 403 });
            return { data: context };
        }
        if (path === `${source}/acceptance-snapshots/${snapshotId}`) return { data: {
            ...metadata, readOnly: true, bugIds: [], attachments: [{ id: 'image', fileName: '证据.png', contentType: 'image/png', sizeBytes: 5, contentUrl: attachment }],
            content: { schemaVersion: 1, environment: 'test', basicInfo: { acceptor: '执行 PD' },
                scope: { coreFlow: { columns: [], rows: [] }, keyMetrics: { columns: [], rows: [] } },
                checklist: { groups: [] }, checklistResults: {}, resultHtml: `<p>冻结报告证据</p><img src="${attachment}" alt="完成时截图">`, conclusion: 'passed' },
        } };
        if (path === attachment) return { data: new Blob(['image'], { type: 'image/png' }) };
        return { data: { list: [], items: [], total: 0 } };
    });
});
afterEach(() => { cleanup(); client.clear(); useCurrentUserStore.setState({ user: originalUser }); URL.createObjectURL = createURL; URL.revokeObjectURL = revokeURL; });

function mountBoard() {
    const close = vi.fn();
    render(<QueryClientProvider client={client}><MemoryRouter initialEntries={[`/board/${requirementId}`]} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
        <Routes><Route path="/board/:id" element={<BoardPageV5 onClosePreview={close} embeddedPreview />} /></Routes>
    </MemoryRouter></QueryClientProvider>);
    return close;
}

async function mountDeniedCache(status: number) {
    sourceStatus = status;
    // This is the state TanStack preserves after an already cached detail's
    // background refresh is denied. The real detail hook must hide the cache.
    client.setQueryData(['requirement', requirementId], cachedRequirement);
    await client.fetchQuery({ queryKey: ['requirement', requirementId], staleTime: 0,
        queryFn: async () => { throw Object.assign(new Error('denied refresh'), { status }); } }).catch(() => undefined);
    return mountBoard();
}

test('普通需求403保持原有权限反馈，不增加报告入口或替换需求流程', async () => {
    await mountDeniedCache(403);
    await screen.findByText('没有权限查看该需求');
    expect(screen.queryByText('不应再展示的普通详情')).toBeNull();
    expect(screen.queryByText('完成时验收报告')).toBeNull();
    expect(vi.mocked(request.get).mock.calls.some(([url]) => String(url).includes('acceptance-review-context'))).toBe(false);
    expect(request.patch).not.toHaveBeenCalled(); expect(request.post).not.toHaveBeenCalled();
});

test('缓存404进入实际不可用页面，不尝试读取冻结报告或保留旧详情', async () => {
    const close = await mountDeniedCache(404);
    await screen.findByText('需求不存在或已删除');
    expect(screen.queryByText('不应再展示的普通详情')).toBeNull();
    expect(vi.mocked(request.get).mock.calls.some(([url]) => String(url).includes('acceptance-review-context'))).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '关闭需求详情' })); expect(close).toHaveBeenCalledOnce();
});

test.each([403, 404])('已挂载的普通需求在后台刷新%s后卸载旧详情', async status => {
    sourceStatus = status;
    client.setQueryData(['requirement', requirementId], cachedRequirement);
    mountBoard();
    await screen.findByText('不应再展示的普通详情');
    await act(async () => { await client.invalidateQueries({ queryKey: ['requirement', requirementId] }); });
    if (status === 403) await screen.findByText('没有权限查看该需求');
    else {
        await screen.findByText('需求不存在或已删除');
        expect(vi.mocked(request.get).mock.calls.some(([url]) => String(url).includes('acceptance-review-context'))).toBe(false);
    }
    expect(screen.queryByText('不应再展示的普通详情')).toBeNull();
    expect(client.getQueryData(['requirement', requirementId])).toMatchObject({ title: '不应再展示的普通详情' });
    expect(request.patch).not.toHaveBeenCalled(); expect(request.post).not.toHaveBeenCalled();
});
