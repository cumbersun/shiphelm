import { ThemeProvider } from '@gate/gate-ui';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within, waitFor, act } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter, useLocation, useSearchParams } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App } from 'antd';
import { BugDetailPreviewDrawer } from './BugDetailPreviewDrawer';
import { ProjectSpaceBugDetailPage } from './ProjectSpaceBugDetailPage';
import { useRequirementBugPreview } from './BugPreviewScope';

const state = vi.hoisted(() => ({ loading: false, patch: vi.fn() }));
vi.mock('@/api/bugApi', async (original) => ({
    ...await original<object>(),
    useBugDocumentsQuery: () => ({ data: [], isLoading: false }),
    useBugDetailQuery: () => ({
        data: state.loading ? undefined : {
            id: 'bug', bugNo: 'BUG-1', title: '示例 BUG', description: '', status: 'new', severity: 'minor',
            requirementId: 'child', requirementNo: 'REQ-2', requirementTitle: '关联需求',
            attachments: [], assigneeUserIds: [], assignees: [], watcherUserIds: [], watchers: [], clientType: ['fe'],
        },
        isLoading: state.loading, isError: false, isFetching: false,
    }),
    useBugEnumsQuery: () => ({ data: { clientType: [{ key: 'fe', cnValue: 'Web' }, { key: 'app', cnValue: 'App' }] } }),
    usePatchBugMutation: () => ({ mutateAsync: state.patch, isPending: false }),
}));
vi.mock('@/api/parentBusinessApi', () => ({
    useBusinessTreeQuery: () => ({ data: { list: [] } }),
    getEditableBusinessTreeCascaderOptions: () => [],
    resolveBusinessLineOptionSelection: () => undefined,
}));
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { list: [] } }), useSearchRequirementsForRelatedQuery: () => ({ data: [], isFetching: false }) }));
vi.mock('@/api/workItemsApi', () => ({ useWorkItemsQuery: () => ({ data: { items: [] } }), fetchWorkItem: vi.fn() }));
vi.mock('@/api/dashboardApi', () => ({ fetchDashboardRequirements: async () => ({ list: [], hasMore: false }) }));
vi.mock('@/views/requirement-lifecycle/work-item-execution-v5', () => ({ MulticaHeaderButton: () => null, LocalToolsHeaderButton: () => null }));
vi.mock('@/components/activity/ActivityTimelinePanel', () => ({ ActivityTimelinePanel: () => null }));
vi.mock('@/components/bug/BugStatusTransitionPopover', () => ({ BugStatusTransitionPopover: ({ children }: { children: ReactNode }) => children }));
vi.mock('@/components/work-item-tags/WorkItemTagField', () => ({ WorkItemTagField: () => null }));
vi.mock('./BugDescriptionEditor', async () => {
    const { forwardRef } = await import('react');
    return { BugDescriptionEditor: forwardRef(() => null) };
});
vi.mock('@/components/WindowTopBar', () => ({ WINDOW_TOP_BAR_HEIGHT: 36, isDesktopClient: () => false }));
vi.mock('@/ui/RightDrawer', () => ({
    RightDrawer: ({ open, children, onOpenChange, zIndex }: {
        open: boolean; children: ReactNode | ((props: { close: () => void }) => ReactNode);
        onOpenChange: (open: boolean) => void; zIndex: number;
    }) => open ? <div role="dialog" data-z-index={zIndex}>
        {typeof children === 'function' ? children({ close: () => onOpenChange(false) }) : children}
    </div> : null,
}));
// Keep both preview wrappers and the real BUG entry; only replace the unrelated requirement body.
vi.mock('@/views/requirement-lifecycle/BoardPageV5', () => ({
    BoardPageV5: ({ requirementId, fullscreen, onToggleFullscreen, onClosePreview }: {
        requirementId: string; fullscreen: boolean; onToggleFullscreen: () => void; onClosePreview: () => void;
    }) => {
        const { bugId, setBugId, syncQuery } = useRequirementBugPreview();
        return <section aria-label="关联需求预览">
            <output aria-label="关联需求 ID">{requirementId}</output>
            <output aria-label="关联需求全屏">{String(fullscreen)}</output>
            <output aria-label="内部 BUG">{bugId ?? 'closed'}</output>
            <button onClick={onToggleFullscreen}>切换关联需求全屏</button>
            <button onClick={onClosePreview}>关闭关联需求</button>
            <button onClick={() => { setBugId('nested-bug'); syncQuery('nested-bug'); }}>打开内部 BUG</button>
            <button onClick={() => { setBugId(null); syncQuery(null); }}>关闭内部 BUG</button>
        </section>;
    },
}));

const hostSearch = '?spaceId=space&requirementId=parent&requirementFullscreen=1&bugId=bug';

function Scenario({ standalone = false }: { standalone?: boolean }) {
    const [searchParams, setSearchParams] = useSearchParams();
    return <>
        <output aria-label="页面地址">{useLocation().search}</output>
        {standalone ? <ProjectSpaceBugDetailPage bugId="bug" /> : (
            <BugDetailPreviewDrawer
                open={searchParams.has('requirementId') && searchParams.has('bugId')}
                bugId={searchParams.get('bugId')}
                onOpenChange={open => {
                    if (open) return;
                    setSearchParams(current => {
                        const next = new URLSearchParams(current);
                        next.delete('bugId');
                        return next;
                    });
                }}
            />
        )}
    </>;
}

function view(initialSearch = hostSearch, standalone = false) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const content = () => <QueryClientProvider client={client}><ThemeProvider><App>
        <MemoryRouter initialEntries={[`/project-space/requirements-v2${initialSearch}`]}>
            <Scenario standalone={standalone} />
        </MemoryRouter>
    </App></ThemeProvider></QueryClientProvider>;
    return { ...render(content()), content };
}

beforeEach(() => {
    state.loading = false; state.patch.mockReset();
    vi.stubGlobal('matchMedia', (media: string) => ({ media, matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 });
});


vi.mock('@gate/gate-ui', async original => ({
    ...await original<object>(),
    SearchMultiSelect: ({ onChange, onDropdownClose }: any) => <div><button onClick={() => onChange(['fe', 'app'])}>增加 App</button><button onClick={onDropdownClose}>收起所属端</button></div>,
}));
vi.mock('@/ui/SidebarUserSelect', async original => ({
    ...await original<object>(),
    SidebarUserMultiSelect: ({ onChange, onDropdownClose }: any) => <div><button onClick={() => onChange(['u2'])}>增加关注人</button><button onClick={() => onChange([])}>清空人员</button><button onClick={onDropdownClose}>收起关注人</button></div>,
}));

it('所属端退出后后台保存，失败时仍可重试原选择', async () => {
    let reject!: (error: Error) => void;
    state.patch.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail; })).mockResolvedValueOnce({});
    view();
    fireEvent.click(within(screen.getByLabelText('BUG 属性')).getByRole('button', { name: 'Web' }));
    fireEvent.click(screen.getByRole('button', { name: '增加 App' }));
    expect(state.patch).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '收起所属端' }));
    expect(screen.queryByRole('button', { name: '增加 App' })).toBeNull();
    expect(state.patch).toHaveBeenCalledExactlyOnceWith({ clientType: ['fe', 'app'] });
    await act(async () => reject(new Error('offline')));
    fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(state.patch).toHaveBeenNthCalledWith(2, { clientType: ['fe', 'app'] }));
});

it('关注人 Esc 提交当前选择，不关闭详情；失败保留可重试', async () => {
    state.patch.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({});
    view();
    fireEvent.click(screen.getByRole('button', { name: '添加关注人' }));
    fireEvent.click(screen.getByRole('button', { name: '增加关注人' }));
    expect(state.patch).not.toHaveBeenCalled();
    fireEvent.keyDown(screen.getByRole('button', { name: '收起关注人' }), { key: 'Escape' });
    expect(screen.queryByRole('button', { name: '增加关注人' })).toBeNull();
    expect(screen.getByLabelText('页面地址').textContent).toBe(hostSearch);
    fireEvent.click(await screen.findByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(state.patch).toHaveBeenNthCalledWith(2, { watchers: ['u2'] }));
});

afterEach(() => vi.unstubAllGlobals());

it('经办人使用真正的多选草稿，退出后保存，失败重试保留 ID', async () => {
    state.patch.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({});
    view();
    fireEvent.click(screen.getByRole('button', { name: '编辑经办人' }));
    fireEvent.click(screen.getByRole('button', { name: '增加关注人' }));
    expect(state.patch).not.toHaveBeenCalled();
    fireEvent.keyDown(screen.getByRole('button', { name: '收起关注人' }), { key: 'Escape' });
    expect(screen.queryByRole('button', { name: '增加关注人' })).toBeNull();
    expect(screen.getByLabelText('页面地址').textContent).toBe(hostSearch);
    fireEvent.click(await screen.findByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(state.patch).toHaveBeenNthCalledWith(2, { assigneeUserIds: ['u2'] }));
});
it('经办人清空或未改动时关闭，不提交无效更新', () => {
    view();
    fireEvent.click(screen.getByRole('button', { name: '编辑经办人' }));
    fireEvent.click(screen.getByRole('button', { name: '增加关注人' }));
    fireEvent.click(screen.getByRole('button', { name: '清空人员' }));
    fireEvent.click(screen.getByRole('button', { name: '收起关注人' }));
    expect(state.patch).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '清空人员' })).toBeNull();
});
