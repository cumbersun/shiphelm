import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fetchQueryPlatformSchema, searchQueryPlatform } from '@/api/queryPlatformApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { ProjectRequirementsTab } from './ProjectRequirementsTab';

vi.mock('@gate/gate-ui', async (importOriginal) => ({
    ...await importOriginal<typeof import('@gate/gate-ui')>(),
}));

vi.mock('@/api/queryPlatformApi', async (importOriginal) => ({
    ...await importOriginal<typeof import('@/api/queryPlatformApi')>(),
    fetchQueryPlatformSchema: vi.fn(),
    searchQueryPlatform: vi.fn(),
}));

vi.mock('@/views/requirement-create/CreateRequirementPage', () => ({
    CreateRequirementPage: () => null,
}));
vi.mock('./ProjectRelatedProjectsSection', () => ({
    ProjectRelatedProjectsSection: () => null,
}));

beforeEach(() => {
    localStorage.clear();
    useCurrentUserStore.setState({
        loading: false,
        user: { userId: 'user-1', user_key: 'user-1', username: 'Test User', roles: [], is_super_admin: false },
    });
    vi.stubGlobal('matchMedia', vi.fn(() => ({
        matches: false,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
    })));
});

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    useCurrentUserStore.setState(useCurrentUserStore.getInitialState());
});

function mockRelatedRequirements(key = 'node_schedules') {
    vi.mocked(fetchQueryPlatformSchema).mockResolvedValue({
        entity: 'requirement',
        fieldGroups: [{
            dataType: 'other',
            displayName: '关联需求字段',
            fields: [
                {
                    key: 'title', label: '需求名称', dataType: 'text',
                    capability: { columnable: true }, columnDisplay: { jsonPath: '$.title' },
                },
                {
                    key, label: '需求排期', dataType: 'other',
                    capability: { columnable: true }, columnDisplay: { jsonPath: '$.nodeSchedules' },
                },
            ],
        }],
    });
    vi.mocked(searchQueryPlatform).mockResolvedValue({
        entity: 'requirement',
        items: [
            {
                id: 'req-scheduled', title: '已安排需求',
                nodeSchedules: [
                    { nodeTitle: '新建', requirementNodeId: 'created-node' },
                    {
                        nodeTitle: '开发', requirementNodeId: 'dev-node',
                        plannedStartAt: '2026-11-18', plannedEndAt: '2026-11-20',
                        users: [],
                    },
                ],
            },
            {
                id: 'req-unscheduled', title: '未安排需求',
                nodeSchedules: [{ nodeTitle: '新建', requirementNodeId: 'unscheduled-node' }],
            },
        ],
        pagination: { page: 1, pageSize: 10, total: 2, hasMore: false },
    });
}

function openProject(projectId = 'project-1') {
    return render(
        <ThemeProvider>
            <QueryClientProvider client={new QueryClient()}>
                <ProjectRequirementsTab canAddRequirements projectId={projectId} spaceId="space-1" active onOpenRequirement={vi.fn()} />
            </QueryClientProvider>
        </ThemeProvider>,
    );
}

it.each(['node_schedules', 'nodeSchedules'])('renders schedule dates and 待排期 for the %s schema key', async (key) => {
    mockRelatedRequirements(key);
    openProject();
    await screen.findByText('已安排需求');
    fireEvent.click(screen.getByRole('button', { name: '列设置' }));
    fireEvent.click(await screen.findByRole('checkbox', { name: '需求排期' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));

    const scheduled = within(screen.getByRole('row', { name: /已安排需求/ }));
    expect(scheduled.getByText('开发')).toBeTruthy();
    expect(scheduled.getByText('2026/11/18 - 2026/11/20')).toBeTruthy();
    expect(within(screen.getByRole('row', { name: /未安排需求/ })).getByText('待排期')).toBeTruthy();
    expect(screen.queryByText(/"requirementNodeId"/)).toBeNull();
});

it('restores applied columns after reopening the same project and retains defaults for other projects', async () => {
    mockRelatedRequirements();
    const project = openProject();
    await screen.findByText('已安排需求');
    expect(screen.queryByRole('columnheader', { name: '需求排期' })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '列设置' }));
    fireEvent.click(await screen.findByRole('checkbox', { name: '需求排期' }));
    fireEvent.click(screen.getByRole('button', { name: '上移需求排期' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.getAllByRole('columnheader').map((header) => header.textContent)).toEqual(['需求排期', '需求名称']);
    project.unmount();

    const anotherProject = openProject('project-2');
    await screen.findByText('已安排需求');
    expect(screen.queryByRole('columnheader', { name: '需求排期' })).toBeNull();
    anotherProject.unmount();

    const reopened = openProject();
    await screen.findByText('已安排需求');
    expect(screen.getAllByRole('columnheader').map((header) => header.textContent)).toEqual(['需求排期', '需求名称']);

    fireEvent.click(screen.getByRole('button', { name: '列设置' }));
    fireEvent.click(await screen.findByRole('button', { name: '恢复默认' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    reopened.unmount();

    openProject();
    await screen.findByText('已安排需求');
    expect(screen.queryByRole('columnheader', { name: '需求排期' })).toBeNull();
});

it('shows skeleton rows while related requirements load, then renders the empty result', async () => {
    mockRelatedRequirements();
    let finish!: (result: Awaited<ReturnType<typeof searchQueryPlatform>>) => void;
    vi.mocked(searchQueryPlatform).mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
    const { container } = openProject();
    await waitFor(() => expect(finish).toBeTypeOf('function'));
    expect(container.querySelectorAll('[data-dt-skeleton-row]').length).toBeGreaterThan(0);
    expect(container.querySelector('[data-dt-loading-row]')).toBeNull();
    finish({ entity: 'requirement', items: [], pagination: { page: 1, pageSize: 10, total: 0, hasMore: false } });
    await screen.findByText('暂无关联需求');
    expect(container.querySelector('[data-dt-skeleton-row]')).toBeNull();
});
