import { MemoryRouter, useLocation } from 'react-router-dom';
import type { ChangeEvent, ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { CopyPromptButton } from '@/views/requirement-lifecycle/work-item-execution-v5/CopyPromptButton';
import { LocalToolsHeaderButton } from '@/views/requirement-lifecycle/work-item-execution-v5/LocalToolsHeaderButton';

const mocks = vi.hoisted(() => ({
    skillPages: undefined as unknown,
    agentsLoading: false, agentsFailed: false,
    agents: [{ id: 'agent-1', name: '目标 Agent', description: 'Agent 描述' }],
    copyText: vi.fn(),
    createTaskMutateAsync: vi.fn(),
    fetchTaskRenderedPrompt: vi.fn(),
    launchGatewayTaskMutateAsync: vi.fn(),
    runSkillMutateAsync: vi.fn(),
    showErrorToast: vi.fn(),
    showNotification: vi.fn(),
    updateTaskStatusMutateAsync: vi.fn(),
}));

vi.mock('@gate/gate-ui', () => ({
    Button: ({ children, ...props }: { children?: ReactNode }) => <button {...props}>{children}</button>,
    Checkbox: () => null,
    Input: () => null,
    Loading: () => <span data-testid="loading" />,
    Tooltip: ({ children }: { children?: ReactNode }) => <>{children}</>,
    showNotification: mocks.showNotification,
}));

vi.mock('@/api/multicaApi', () => ({
    useMulticaConnectionQuery: () => ({ data: undefined, isLoading: false }),
    useMulticaBindingQuery: () => ({ data: undefined, isLoading: false }),
    useMulticaWorkspacesQuery: () => ({ data: [], isLoading: false }),
    useMulticaProjectsQuery: () => ({ data: [], isLoading: false }),
    useMulticaAgentsQuery: () => ({ data: [], isLoading: false }),
    useSaveMulticaCredentialMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useDeleteMulticaCredentialMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useCreateMulticaIssueMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));

vi.mock('@gate/popover', () => ({
    Popover: ({ children, content }: { children: ReactNode; content?: ReactNode }) => (
        <div>
            {children}
            {content}
        </div>
    ),
}));

vi.mock('@/api/gatewayApi', () => ({
    getGatewayProxyState: () => 'connected',
    getLaunchableGatewayTools: () => [
        {
            key: 'codex-cli',
            displayName: 'Codex CLI',
            launchPlatform: 'codex-cli',
        },
    ],
    resolveLocalGatewayUrl: () => 'http://gateway.local',
    useFsListMutation: () => ({
        mutate: vi.fn(),
        isError: false,
        isPending: false,
    }),
    useGatewayConfigQuery: () => ({
        data: { gateway_url: 'http://gateway.local' },
    }),
    useGatewayStatusQuery: () => ({
        data: { gateway_version: '1.2.3' },
        isError: false,
        isFetching: false,
    }),
    useLaunchGatewayTaskMutation: () => ({
        mutateAsync: mocks.launchGatewayTaskMutateAsync,
    }),
    useWorkspaceMutation: () => ({
        mutate: vi.fn(),
    }),
    useWorkspaceQuery: () => ({
        data: { working_dir: '/tmp/workspace' },
    }),
}));

vi.mock('@/api/requirementApi', () => ({
    fetchTaskRenderedPrompt: mocks.fetchTaskRenderedPrompt,
    useCreateTaskMutation: () => ({
        mutateAsync: mocks.createTaskMutateAsync,
    }),
    useRunSkillMutation: () => ({
        mutateAsync: mocks.runSkillMutateAsync,
    }),
    useUpdateTaskStatusMutation: () => ({
        mutateAsync: mocks.updateTaskStatusMutateAsync,
    }),
}));

vi.mock('@/api/workItemsApi', () => ({
    useWorkItemSkillsInfiniteQuery: () => ({
        data: mocks.skillPages,
        hasNextPage: false,
        isFetchingNextPage: false,
        isLoading: false,
    }),
}));

vi.mock('@/components/GatewayProxyPanel', () => ({
    GatewaySetupModal: () => null,
}));

vi.mock('@/ui', () => ({
    DangerConfirmDialog: () => null,
    Dialog: Object.assign(({ children }: { children?: ReactNode }) => <>{children}</>, {
        Body: ({ children }: { children?: ReactNode }) => <>{children}</>,
        Content: () => null,
        Footer: ({ children }: { children?: ReactNode }) => <>{children}</>,
        Header: ({ children }: { children?: ReactNode }) => <>{children}</>,
    }),
    SearchInput: ({ value = '', onChange, placeholder }: {
        value?: string;
        onChange?: (event: ChangeEvent<HTMLInputElement>) => void;
        placeholder?: string;
    }) => (
        <input
            aria-label={placeholder || 'search'}
            onChange={onChange}
            value={value}
        />
    ),
}));

vi.mock('@/ui/EmptyState', () => ({
    EmptyState: ({ label }: { label?: ReactNode }) => <div>{label}</div>,
}));

vi.mock('@/utils/clipboard', () => ({
    copyText: mocks.copyText,
}));

vi.mock('@/utils/errorToast', () => ({
    showErrorToast: mocks.showErrorToast,
}));

const workItem = {
    id: 'work-item-1',
    requirementId: 'req-1',
    requirementNodeId: 'node-1',
    nodeCode: 'DEV-1',
    nodeTitle: '开发',
    workItemType: 'DEV',
    title: '实现功能',
    assigneeName: 'Tyler',
    status: 'pending',
    canExecute: true,
} as const;


vi.mock('@/api/agentApi', () => ({
    useAgentsQuery: () => ({ data: mocks.agentsLoading || mocks.agentsFailed ? undefined : mocks.agents, isLoading: mocks.agentsLoading, isError: mocks.agentsFailed }),
    usePlatformAgentsQuery: () => ({ data: [{ id: 'public-1', name: '公开 Agent', pressed: true }], isLoading: false }),
}));
function Location() { const l = useLocation(); return <output data-testid="location">{l.search}</output>; }
function Page() { return <><LocalToolsHeaderButton requirementId="req-1" workItem={workItem} disabledReason="" /><Location /></>; }
function open(id = 'agent-1') {
    return render(<MemoryRouter initialEntries={['/task?spaceId=space-1&agentId=' + id]}><Page /></MemoryRouter>);
}
beforeEach(() => {
    mocks.agentsLoading = false;
    mocks.agentsFailed = false;
    vi.clearAllMocks();
    mocks.runSkillMutateAsync.mockResolvedValue({ id: 'task-copy' });
    mocks.fetchTaskRenderedPrompt.mockResolvedValue('# agent prompt');
    mocks.copyText.mockResolvedValue(true);
});
it('opens local tools and selects the requested agent without executing', async () => {
    open();
    await waitFor(() => expect(screen.getByRole('button', { name: '本地工具' }).getAttribute('aria-expanded')).toBe('true'));
    expect(screen.getByRole('radio', { name: /目标 Agent.*Agent 描述/, checked: true }).getAttribute('aria-checked')).toBe('true');
    expect(screen.getByTestId('location').textContent).toBe('?spaceId=space-1');
    expect(mocks.runSkillMutateAsync).not.toHaveBeenCalled();
    expect(mocks.launchGatewayTaskMutateAsync).not.toHaveBeenCalled();
});
it('creates an Agent task when copying as Prompt so the copy counts as usage', async () => {
    render(<MemoryRouter initialEntries={['/task?spaceId=space-1']}><CopyPromptButton requirementId="req-1" workItem={workItem} disabledReason="" /></MemoryRouter>);
    fireEvent.click(screen.getByRole('button', { name: /Agent.*点击配置/ }));
    fireEvent.click(screen.getByRole('radio', { name: /目标 Agent.*Agent 描述/ }));
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    fireEvent.click(screen.getByRole('button', { name: '复制为Prompt' }));

    await waitFor(() => expect(mocks.copyText).toHaveBeenCalledWith('# agent prompt'));
    expect(mocks.runSkillMutateAsync).toHaveBeenCalledWith(expect.objectContaining({
        agentId: 'agent-1',
        skillIds: [],
    }));
});
it('waits for agent data before selecting', async () => {
    mocks.agentsLoading = true;
    const result = open();
    expect(screen.getByTestId('location').textContent).toContain('agentId=agent-1');
    mocks.agentsLoading = false;
    result.rerender(<MemoryRouter><Page /></MemoryRouter>);
    await waitFor(() => expect(screen.getByRole('radio', { name: /目标 Agent.*Agent 描述/, checked: true }).getAttribute('aria-checked')).toBe('true'));
});
it('selects a public AgentHub agent by its exact id', async () => {
    open('public-1');
    await waitFor(() => expect(screen.getByRole('radio', { name: '公开 Agent', checked: true }).getAttribute('aria-checked')).toBe('true'));
});
it('reports an unavailable agent instead of silently selecting a different one', async () => {
    open('missing');
    await waitFor(() => expect(mocks.showNotification).toHaveBeenCalledWith(expect.objectContaining({ message: '该 Agent 已不可用，请重新选择' })));
    expect(screen.getByTestId('location').textContent).toBe('?spaceId=space-1');
});

it('retains the Agent parameter after query failure and never executes', () => {
    mocks.agentsFailed = true;
    open();
    expect(screen.getByTestId('location').textContent).toContain('agentId=agent-1');
    expect(mocks.runSkillMutateAsync).not.toHaveBeenCalled();
});
it('preserves SkillHub automatic opening and skill selection', async () => {
    mocks.skillPages = { pages: [{ skills: [{ id: 'skill-1', name: '目标 Skill', skillKey: 'target-skill' }] }] };
    render(<MemoryRouter initialEntries={['/task?skillId=skill-1']}><Page /></MemoryRouter>);
    await waitFor(() => expect(screen.getByRole('button', { name: '本地工具' }).getAttribute('aria-expanded')).toBe('true'));
    expect(screen.getByTestId('location').textContent).toBe('');
    expect(screen.getAllByText('目标 Skill').length).toBeGreaterThan(0);
    mocks.skillPages = undefined;
});
