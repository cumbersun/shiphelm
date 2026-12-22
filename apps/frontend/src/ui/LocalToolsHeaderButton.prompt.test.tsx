import type { ChangeEvent, ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { buildLocalToolTaskPromptText } from '@/views/requirement-lifecycle/cursorDeeplink';
import { CopyPromptButton } from '@/views/requirement-lifecycle/work-item-execution-v5/CopyPromptButton';
import { LocalToolsHeaderButton } from '@/views/requirement-lifecycle/work-item-execution-v5/LocalToolsHeaderButton';

const mocks = vi.hoisted(() => ({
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

vi.mock('@/api/agentApi', () => ({
    useAgentsQuery: () => ({ data: [], isLoading: false, isError: false }),
    usePlatformAgentsQuery: () => ({ data: [], isLoading: false, isError: false }),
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
        data: undefined,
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

describe('LocalToolsHeaderButton prompt actions', () => {
    beforeEach(() => {
        mocks.copyText.mockReset();
        mocks.createTaskMutateAsync.mockReset();
        mocks.fetchTaskRenderedPrompt.mockReset();
        mocks.launchGatewayTaskMutateAsync.mockReset();
        mocks.runSkillMutateAsync.mockReset();
        mocks.showErrorToast.mockReset();
        mocks.showNotification.mockReset();
        mocks.updateTaskStatusMutateAsync.mockReset();
        mocks.copyText.mockResolvedValue(true);
        mocks.createTaskMutateAsync.mockResolvedValue({ id: 'unused-task' });
        mocks.fetchTaskRenderedPrompt.mockResolvedValue('');
        mocks.launchGatewayTaskMutateAsync.mockResolvedValue(undefined);
        mocks.runSkillMutateAsync
            .mockResolvedValueOnce({ id: 'task-copy' })
            .mockResolvedValueOnce({ id: 'task-launch' });
        mocks.updateTaskStatusMutateAsync.mockResolvedValue(undefined);
    });

    it('hides the Mutica platform entry while keeping local tool actions available', () => {
        render(
            <MemoryRouter>
                <LocalToolsHeaderButton
                    requirementId="req-1"
                    workItem={workItem}
                />
            </MemoryRouter>,
        );

        expect(screen.queryByRole('button', { name: /Mutica平台/ })).toBeNull();
        expect(screen.getByRole('radio', { name: 'Codex CLI' })).not.toBeNull();
        // 配置入口已并入主按钮：代理已连通时只显示「本地工具」，不再有独立的配置项
        expect(screen.getByRole('button', { name: '本地工具' })).not.toBeNull();
        expect(screen.queryByRole('button', { name: '配置本地工具' })).toBeNull();
    });

    it('copies the backend-rendered prompt and lets gateway fetch the launch prompt itself', async () => {
        mocks.fetchTaskRenderedPrompt.mockResolvedValueOnce('# backend prompt for copy');

        render(
            <MemoryRouter>
                <CopyPromptButton requirementId="req-1" workItem={workItem} />
                <LocalToolsHeaderButton
                    requirementId="req-1"
                    workItem={workItem}
                />
            </MemoryRouter>,
        );

        // 复制 Prompt 面板的主按钮即执行复制
        fireEvent.click(screen.getByRole('button', { name: '复制为Prompt' }));

        await waitFor(() => {
            expect(mocks.copyText).toHaveBeenCalledWith('# backend prompt for copy');
        });

        fireEvent.click(screen.getByRole('radio', { name: 'Codex CLI' }));
        fireEvent.click(screen.getByRole('button', { name: '在Codex CLI中打开' }));

        await waitFor(() => {
            expect(mocks.launchGatewayTaskMutateAsync).toHaveBeenCalledTimes(1);
        });

        expect(mocks.launchGatewayTaskMutateAsync).toHaveBeenCalledWith(
            expect.objectContaining({
                platform: 'codex-cli',
                prompt: '',
                task_id: 'task-launch',
            }),
        );
        expect(mocks.fetchTaskRenderedPrompt).toHaveBeenNthCalledWith(1, 'task-copy', {
            gatewayVersion: '1.2.3',
            platform: 'codex-cli',
        });
        expect(mocks.fetchTaskRenderedPrompt).toHaveBeenCalledTimes(1);
        expect(mocks.createTaskMutateAsync).not.toHaveBeenCalled();
    });

    it('falls back to the local prompt builder only for copy when rendered prompt is unavailable', async () => {
        render(
            <MemoryRouter>
                <CopyPromptButton requirementId="req-1" workItem={workItem} />
                <LocalToolsHeaderButton
                    requirementId="req-1"
                    workItem={workItem}
                />
            </MemoryRouter>,
        );

        // 复制 Prompt 面板的主按钮即执行复制
        fireEvent.click(screen.getByRole('button', { name: '复制为Prompt' }));

        await waitFor(() => {
            expect(mocks.copyText).toHaveBeenCalledTimes(1);
        });

        fireEvent.click(screen.getByRole('radio', { name: 'Codex CLI' }));
        fireEvent.click(screen.getByRole('button', { name: '在Codex CLI中打开' }));

        await waitFor(() => {
            expect(mocks.launchGatewayTaskMutateAsync).toHaveBeenCalledTimes(1);
        });

        expect(mocks.copyText).toHaveBeenCalledWith(
            buildLocalToolTaskPromptText({
                selectedSkills: [],
                taskId: 'task-copy',
            }),
        );
        expect(mocks.launchGatewayTaskMutateAsync).toHaveBeenCalledWith(
            expect.objectContaining({
                prompt: '',
            }),
        );
        expect(mocks.fetchTaskRenderedPrompt).toHaveBeenCalledTimes(1);
    });
});

 it('creates a mission execution through its adapter and uses the existing gateway launch', async () => {
    const create = vi.fn().mockResolvedValue({ id: 'mission-execution' });
    render(<MemoryRouter><LocalToolsHeaderButton requirementId="" disabledReason="" executionTarget={{ id: 'mission-1', create }} /></MemoryRouter>);
    fireEvent.click(screen.getByRole('radio', { name: 'Codex CLI' }));
    fireEvent.click(screen.getByRole('button', { name: '在Codex CLI中打开' }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({ skillIds: [], agentIds: undefined, prompt: '', launchPlatform: 'codex-cli' }));
    await waitFor(() => expect(mocks.launchGatewayTaskMutateAsync).toHaveBeenCalledWith(expect.objectContaining({ task_id: 'mission-execution', platform: 'codex-cli', reqId: undefined, cardId: undefined })));
 });

it('marks only the new execution failed when the local gateway launch fails', async () => {
    mocks.launchGatewayTaskMutateAsync.mockRejectedValueOnce(new Error('gateway unavailable'));
    const create = vi.fn().mockResolvedValue({ id: 'mission-failed-execution' });
    render(<MemoryRouter><LocalToolsHeaderButton requirementId="" disabledReason="" executionTarget={{ id: 'mission-fail', create }} /></MemoryRouter>);
    fireEvent.click(screen.getByRole('radio', { name: 'Codex CLI' }));
    fireEvent.click(screen.getByRole('button', { name: '在Codex CLI中打开' }));
    await waitFor(() => expect(mocks.updateTaskStatusMutateAsync).toHaveBeenCalledWith({ taskId: 'mission-failed-execution', status: 'failed' }));
    expect(mocks.showErrorToast).toHaveBeenCalled();
});
