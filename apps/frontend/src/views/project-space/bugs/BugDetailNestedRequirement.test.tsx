import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter, useLocation, useSearchParams } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App } from 'antd';
import { BugDetailPreviewDrawer } from './BugDetailPreviewDrawer';
import { ProjectSpaceBugDetailPage } from './ProjectSpaceBugDetailPage';
import { useRequirementBugPreview } from './BugPreviewScope';

const state = vi.hoisted(() => ({ loading: false }));
vi.mock('@/api/bugApi', async (original) => ({
    ...await original<object>(),
    useBugDocumentsQuery: () => ({ data: [], isLoading: false }),
    useBugDetailQuery: () => ({
        data: state.loading ? undefined : {
            id: 'bug', bugNo: 'BUG-1', title: '示例 BUG', description: '', status: 'new', severity: 'minor',
            requirementId: 'child', requirementNo: 'REQ-2', requirementTitle: '关联需求',
            attachments: [], assigneeUserIds: [], assignees: [], watcherUserIds: [], watchers: [],
        },
        isLoading: state.loading, isError: false, isFetching: false,
    }),
    useBugEnumsQuery: () => ({ data: {} }),
    usePatchBugMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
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
vi.mock('./BugDocumentsPanel', () => ({ BugDocumentsPanel: () => null }));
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

// This suite verifies preview routing and layering; the relation picker has its own interaction suite.
vi.mock('@/views/requirement-lifecycle/RelatedRequirementsSidebarField', () => ({
    RelatedRequirementsSidebarField: ({ selectedRequirements, onOpenRequirement }: any) => <button onClick={() => onOpenRequirement(selectedRequirements[0].id)}>打开关联需求</button>,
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
    const content = () => <QueryClientProvider client={client}><App>
        <MemoryRouter initialEntries={[`/project-space/requirements-v2${initialSearch}`]}>
            <Scenario standalone={standalone} />
        </MemoryRouter>
    </App></QueryClientProvider>;
    return { ...render(content()), content };
}

beforeEach(() => {
    state.loading = false;
    vi.stubGlobal('matchMedia', (media: string) => ({ media, matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 });
});

it('preserves the full-screen host and BUG URL when BUG detail finishes loading', () => {
    state.loading = true;
    const { rerender, content } = view();
    expect(screen.getByLabelText('页面地址').textContent).toBe(hostSearch);
    state.loading = false;
    rerender(content());
    expect(screen.getByLabelText('页面地址').textContent).toBe(hostSearch);
    expect(screen.getByRole('button', { name: '编辑 BUG 标题' })).toBeTruthy();
    expect(screen.queryByRole('region', { name: '关联需求预览' })).toBeNull();
});

it('isolates associated requirement open, fullscreen, nested BUG and close from its host', () => {
    view();
    const requirementLink = within(screen.getByLabelText('BUG 属性')).getByRole('button', { name: '打开关联需求' });
    fireEvent.click(requirementLink);
    const child = screen.getByRole('region', { name: '关联需求预览' });
    expect(screen.getByLabelText('页面地址').textContent).toBe(hostSearch);
    expect(screen.getByLabelText('关联需求 ID').textContent).toBe('child');
    expect(screen.getByLabelText('关联需求全屏').textContent).toBe('false');
    expect(screen.getByLabelText('内部 BUG').textContent).toBe('closed');
    expect(Number(child.closest('[role="dialog"]')?.getAttribute('data-z-index')))
        .toBeGreaterThan(Number(screen.getByRole('button', { name: '编辑 BUG 标题' }).closest('[role="dialog"]')?.getAttribute('data-z-index')));
    fireEvent.click(screen.getByText('切换关联需求全屏'));
    expect(screen.getByLabelText('关联需求全屏').textContent).toBe('true');
    fireEvent.click(screen.getByText('打开内部 BUG'));
    expect(screen.getByLabelText('内部 BUG').textContent).toBe('nested-bug');
    expect(screen.getByLabelText('页面地址').textContent).toBe(hostSearch);
    fireEvent.click(screen.getByText('关闭内部 BUG'));
    fireEvent.click(screen.getByText('关闭关联需求'));
    expect(screen.queryByRole('region', { name: '关联需求预览' })).toBeNull();
    expect(screen.getByLabelText('页面地址').textContent).toBe(hostSearch);
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    expect(screen.getByLabelText('页面地址').textContent).toBe(hostSearch.replace('&bugId=bug', ''));
});

it('retains URL-driven associated requirement previews on standalone BUG pages', () => {
    view('?spaceId=space&requirementId=child&requirementFullscreen=1', true);
    expect(screen.getByLabelText('关联需求 ID').textContent).toBe('child');
    expect(screen.getByLabelText('关联需求全屏').textContent).toBe('true');
    fireEvent.click(screen.getByText('关闭关联需求'));
    expect(screen.getByLabelText('页面地址').textContent).toBe('?spaceId=space');
    expect(screen.getByRole('button', { name: '编辑 BUG 标题' })).toBeTruthy();
});

afterEach(() => vi.unstubAllGlobals());
