import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MulticaToolController } from '@/views/requirement-lifecycle/work-item-execution-v5/MulticaToolController';
import type { MulticaTarget } from '@/api/multicaApi';
import type { WorkItem } from '@/types/requirementWorkflow';

const mocks = vi.hoisted(() => ({
    bindingTarget: vi.fn(),
    resourcesEnabled: vi.fn(),
    createTarget: vi.fn(),
    connection: { configured: true, status: 'valid', endpoint_profile: 'zading-dev' } as Record<string, unknown>,
    binding: null as Record<string, unknown> | null,
    workspaces: [{ id: 'workspace-1', slug: 'qa-space', name: 'QA Space' }] as Array<Record<string, unknown>>,
    agents: [{ id: 'agent-1', name: 'QA Agent', runtime_available: true }] as Array<Record<string, unknown>>,
    saveCredential: vi.fn(),
    createIssue: vi.fn(),
    refetchWorkspaces: vi.fn(),
    refetchAgents: vi.fn(),
    showNotification: vi.fn(),
}));

vi.mock('@gate/gate-ui', () => ({
    Button: ({ children, loading: _loading, fullWidth: _fullWidth, ...props }: Record<string, unknown>) => (
        <button {...props}>{children as ReactNode}</button>
    ),
    Checkbox: ({ label, checked, onChange }: {
        label?: ReactNode;
        checked?: boolean;
        onChange?: (event: React.ChangeEvent<HTMLInputElement>) => void;
    }) => (
        <label>
            <input type="checkbox" checked={checked} onChange={onChange} />
            {label}
        </label>
    ),
    Input: ({ htmlType, classNames, className: _className, ...props }: {
        htmlType?: string;
        className?: string;
        classNames?: { input?: string };
    }) => <input type={htmlType} className={classNames?.input} {...props} />,
    Selector: {
        Group: ({ children, value, onChange }: {
            children?: ReactNode;
            value?: string;
            onChange?: (value: string) => void;
        }) => (
            <div
                data-value={value}
                data-testid="multica-initial-status"
                onClick={(event) => {
                    const target = (event.target as HTMLElement).closest<HTMLElement>('[data-selector-value]');
                    if (target?.dataset.selectorValue) onChange?.(target.dataset.selectorValue);
                }}
            >
                {children}
            </div>
        ),
        Item: ({ children, value, h: _h, px: _px, radius: _radius, fz: _fz, fw: _fw, bg: _bg, borderColor: _borderColor, activeColor: _activeColor, ...props }: Record<string, unknown>) => (
            <button data-selector-value={String(value)} {...props}>{children as ReactNode}</button>
        ),
    },
    showNotification: mocks.showNotification,
}));

vi.mock('@/ui', () => {
    const Dialog = Object.assign(
        ({ children, open }: { children?: ReactNode; open?: boolean }) => open ? <>{children}</> : null,
        {
            Body: ({ children, ...props }: React.HTMLAttributes<HTMLDivElement>) => <div {...props}>{children}</div>,
            Content: ({ children, style, styles, classNames, 'data-testid': dataTestId }: {
                children?: ReactNode;
                style?: React.CSSProperties;
                styles?: { content?: React.CSSProperties; body?: React.CSSProperties };
                classNames?: { content?: string };
                'data-testid'?: string;
            }) => (
                <div
                    role="dialog"
                    data-testid={dataTestId}
                    data-body-padding={styles?.body?.padding}
                    style={{ ...style, ...styles?.content }}
                    className={classNames?.content}
                >
                    {children}
                </div>
            ),
            Header: ({ children, ...props }: React.HTMLAttributes<HTMLDivElement>) => <div {...props}>{children}</div>,
            Footer: ({ children, ...props }: React.HTMLAttributes<HTMLDivElement>) => <div {...props}>{children}</div>,
        },
    );
    return {
        Dialog,
    };
});

vi.mock('@/ui/EmptyState', () => ({
    EmptyState: ({ label, className }: { label?: ReactNode; className?: string }) => (
        <div className={className}>{label}</div>
    ),
}));

vi.mock('@/api/multicaApi', () => ({
    useMulticaConnectionQuery: () => ({ data: mocks.connection, isLoading: false }),
    useMulticaBindingQuery: (target: unknown) => { mocks.bindingTarget(target); return { data: mocks.binding, isLoading: false }; },
    useMulticaWorkspacesQuery: (enabled: boolean) => (mocks.resourcesEnabled(enabled), {
        data: mocks.workspaces,
        isLoading: false,
        isFetching: false,
        refetch: mocks.refetchWorkspaces,
    }),
    useMulticaProjectsQuery: () => ({
        data: [{ id: 'project-1', name: 'QA Project' }],
        isLoading: false,
    }),
    useMulticaAgentsQuery: () => ({
        data: mocks.agents,
        isLoading: false,
        isFetching: false,
        refetch: mocks.refetchAgents,
    }),
    useSaveMulticaCredentialMutation: () => ({
        mutateAsync: mocks.saveCredential,
        isPending: false,
    }),
    useCreateMulticaIssueMutation: (target: unknown) => (mocks.createTarget(target), {
        mutateAsync: mocks.createIssue,
        isPending: false,
    }),
}));

const testWorkItem = {
    id: 'work-item-1',
    requirementId: 'req-1',
    requirementNodeId: 'node-1',
    nodeCode: 'design_3',
    nodeTitle: '需求测试',
    workItemType: 'requirement',
    title: '需求测试',
    assigneeName: 'QC',
    status: 'pending',
} as WorkItem;

function renderController(workItem: WorkItem | undefined = testWorkItem, active = true, target?: MulticaTarget) {
    const onActivate = vi.fn();
    const onCloseMenu = vi.fn();
    render(
        <MulticaToolController
            enabled
            workItem={target ? undefined : workItem}
            target={target}
            currentUserId="user-1"
            menuOpen
            active={active}
            onActivate={onActivate}
            onCloseMenu={onCloseMenu}
        >
            {({ menuItem, menuAction, panel, dialogs }: {
                menuItem: ReactNode;
                menuAction: ReactNode;
                panel: ReactNode;
                dialogs: ReactNode;
            }) => (
                <>
                    <div data-testid="multica-main-menu">
                        {menuItem}
                        {menuAction}
                    </div>
                    <div data-testid="multica-side-panel">{panel}</div>
                    {dialogs}
                </>
            )}
        </MulticaToolController>,
    );
    return { onActivate, onCloseMenu };
}

describe('MulticaToolController', () => {
    beforeEach(() => {
        window.localStorage.clear();
        mocks.connection = { configured: true, status: 'valid', endpoint_profile: 'zading-dev' };
        mocks.binding = null;
        mocks.workspaces = [{ id: 'workspace-1', slug: 'qa-space', name: 'QA Space' }];
        mocks.agents = [{ id: 'agent-1', name: 'QA Agent', runtime_available: true }];
        mocks.saveCredential.mockReset();
        mocks.createIssue.mockReset();
        mocks.refetchWorkspaces.mockReset();
        mocks.refetchAgents.mockReset();
        mocks.showNotification.mockReset();
    });

    it('exposes Mutica from every work item tool menu, including Bug details', () => {
        renderController({ ...testWorkItem, workItemType: 'BUG' });
        expect(screen.getByRole('button', { name: /Mutica平台/ })).not.toBeNull();

        renderController({ ...testWorkItem, nodeCode: 'design_1', nodeTitle: '需求开发' });
        expect(screen.getAllByRole('button', { name: /Mutica平台/ })).toHaveLength(2);
    });

    it('shows configured status and keeps project hidden while creating without a project', async () => {
        const openIssue = vi.spyOn(window, 'open').mockImplementation(() => null);
        mocks.createIssue.mockResolvedValue({
            id: 'binding-created',
            state: 'bound',
            remote_identifier: 'QA-43',
            remote_issue_url: 'https://zading-dev.halftrust.xyz/qa-space/issues/QA-43',
        });
        const { onCloseMenu } = renderController();

        expect(screen.getByRole('button', { name: 'Mutica平台 已配置' })).not.toBeNull();
        const connectionSummary = screen.getByTestId('multica-connection-summary');
        expect(connectionSummary.className).toContain('h-16');
        expect(connectionSummary.className).toContain('gap-2');
        expect(within(connectionSummary).getByText('Multica平台')).not.toBeNull();
        expect(within(connectionSummary).getByRole('button', { name: '重新配置' })).not.toBeNull();
        expect(within(connectionSummary).getByText('API Token 已配置 · 授权有效')).not.toBeNull();
        expect(within(connectionSummary).queryByText('zading-dev')).toBeNull();
        expect(within(connectionSummary).queryByRole('button', { name: '重新配置授权' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: 'QA Space' }));
        fireEvent.click(screen.getByRole('button', { name: 'QA Agent' }));

        expect(screen.queryByText('选择项目（可选）')).toBeNull();
        expect(screen.queryByRole('button', { name: 'QA Project' })).toBeNull();
        const mainMenu = screen.getByTestId('multica-main-menu');
        const sidePanel = screen.getByTestId('multica-side-panel');
        const createButton = within(mainMenu).getByRole('button', { name: '确认创建 Multica Issue' });
        expect(mainMenu.children[1]?.contains(createButton)).toBe(true);
        expect(within(sidePanel).queryByRole('button', { name: '确认创建 Multica Issue' })).toBeNull();
        expect(screen.getByText('Issue 初始状态')).not.toBeNull();
        const selectionPanel = screen.getByTestId('multica-selection-panel');
        expect(selectionPanel.className).toContain('w-[240px]');
        expect(selectionPanel.className).toContain('max-h-[440px]');
        expect(selectionPanel.className).not.toContain('h-[412px]');
        expect(within(sidePanel).queryByRole('button', { name: '清除授权' })).toBeNull();
        expect(screen.getByTestId('multica-initial-status').getAttribute('data-value')).toBe('backlog');
        expect(screen.getByRole('button', { name: 'Backlog' }).getAttribute('aria-pressed')).toBe('true');
        expect(screen.getByRole('button', { name: 'Todo' }).getAttribute('aria-pressed')).toBe('false');

        fireEvent.click(screen.getByRole('button', { name: 'Todo' }));
        expect(screen.getByTestId('multica-initial-status').getAttribute('data-value')).toBe('todo');
        expect(screen.getByRole('button', { name: 'Todo' }).getAttribute('aria-pressed')).toBe('true');

        fireEvent.click(createButton);

        expect(mocks.createIssue).toHaveBeenCalledWith({
            workspace_id: 'workspace-1',
            workspace_slug: 'qa-space',
            agent_id: 'agent-1',
            project_id: null,
            start_immediately: true,
        });
        await waitFor(() => {
            expect(openIssue).toHaveBeenCalledWith(
                'https://zading-dev.halftrust.xyz/qa-space/issues/QA-43',
                '_blank',
                'noopener,noreferrer',
            );
        });
        expect(onCloseMenu).toHaveBeenCalledTimes(1);
        expect(await within(mainMenu).findByRole('link', { name: '打开 Multica Issue' })).not.toBeNull();
        expect(within(mainMenu).queryByRole('button', { name: '确认创建 Multica Issue' })).toBeNull();
        expect((within(mainMenu).getByRole('button', { name: /Mutica平台/ }) as HTMLButtonElement).disabled).toBe(true);
        expect(within(sidePanel).queryByTestId('multica-bound-panel')).toBeNull();
        openIssue.mockRestore();
    });

    it('refreshes spaces whenever the configured Multica panel is opened', () => {
        const { onActivate } = renderController(testWorkItem, false);

        fireEvent.click(screen.getByRole('button', { name: 'Mutica平台 已配置' }));

        expect(mocks.refetchWorkspaces).toHaveBeenCalledTimes(1);
        expect(onActivate).toHaveBeenCalledTimes(1);
    });

    it('refreshes agents on open when a workspace was already selected', () => {
        window.localStorage.setItem(
            'codrive:requirement-test:multica-draft:v2:user-1:work-item-1',
            JSON.stringify({
                version: 2,
                workspace: { id: 'workspace-1', slug: 'qa-space', name: 'QA Space' },
                project: null,
                agent: null,
                start_immediately: false,
            }),
        );
        renderController(testWorkItem, false);

        fireEvent.click(screen.getByRole('button', { name: 'Mutica平台 已配置' }));

        expect(mocks.refetchWorkspaces).toHaveBeenCalledTimes(1);
        expect(mocks.refetchAgents).toHaveBeenCalledTimes(1);
    });

    it('uses compact text-only empty states when no spaces or agents are returned', () => {
        mocks.workspaces = [];
        mocks.agents = [];
        window.localStorage.setItem(
            'codrive:requirement-test:multica-draft:v2:user-1:work-item-1',
            JSON.stringify({
                version: 2,
                workspace: { id: 'workspace-1', slug: 'qa-space', name: 'QA Space' },
                project: null,
                agent: null,
                start_immediately: false,
            }),
        );

        renderController();

        const workspaceEmpty = screen.getByText('暂无空间');
        const agentEmpty = screen.getByText('暂无 Agent');
        expect(workspaceEmpty.className).toContain('[&>img]:hidden');
        expect(workspaceEmpty.className).toContain('[&>svg]:hidden');
        expect(agentEmpty.className).toContain('[&>img]:hidden');
        expect(agentEmpty.className).toContain('[&>svg]:hidden');
    });

    it('offers credential configuration without exposing a token value', () => {
        mocks.connection = { configured: false, endpoint_profile: 'zading-dev' };
        const { onActivate } = renderController(testWorkItem, false);

        fireEvent.click(screen.getByRole('button', { name: 'Mutica平台 未配置' }));

        expect(onActivate).not.toHaveBeenCalled();
        expect(screen.queryByTestId('multica-credential-panel')).toBeNull();
        expect(screen.queryByText('尚未配置 API Token')).toBeNull();
        expect(screen.getByRole('dialog')).not.toBeNull();
        const tokenDialog = screen.getByTestId('multica-token-dialog');
        expect(tokenDialog.style.width).toBe('588px');
        expect(tokenDialog.style.minWidth).toBe('min(588px, calc(100vw - 32px))');
        expect(tokenDialog.style.height).toBe('370px');
        expect(tokenDialog.style.flex).toBe('0 1 588px');
        expect(tokenDialog.style.getPropertyValue('--gui-modal-size')).toBe('588px');
        expect(tokenDialog.getAttribute('data-body-padding')).toBe('0');
        expect(tokenDialog.className).toContain('!w-[588px]');
        expect(tokenDialog.className).toContain('!max-w-[calc(100vw-32px)]');
        expect(tokenDialog.className).toContain('!overflow-hidden');
        expect(tokenDialog.className).toContain('[scrollbar-width:none]');
        expect(tokenDialog.className).toContain('[&_*::-webkit-scrollbar]:hidden');
        expect(screen.getByTestId('multica-token-dialog-header').className).toContain('h-[74px]');
        expect(screen.getByTestId('multica-token-dialog-body').className).toContain('h-[208px]');
        expect(screen.getByTestId('multica-token-dialog-footer').className).toContain('h-[88px]');
        const dialogTitle = screen.getByText('配置 Multica API Token');
        expect(dialogTitle.className).toContain('text-[20px]');
        expect(dialogTitle.className).toContain('leading-[26px]');
        const tokenDialogInner = screen.getByTestId('multica-token-dialog-inner');
        expect(tokenDialogInner.className).toContain('h-[184px]');
        expect(tokenDialogInner.className).toContain('gap-4');
        const credentialDescription = screen.getByText(
            '用于获取你可访问的空间和 Agent，并创建 Issue。保存后不会显示 Token 明文。',
        );
        expect(credentialDescription.className).toContain('h-[74px]');
        expect(credentialDescription.className).toContain('rounded-[12px]');
        expect(credentialDescription.className).toContain('p-4');
        expect(credentialDescription.className).toContain('text-[14px]');
        expect(credentialDescription.className).toContain('font-medium');
        expect(credentialDescription.className).toContain('leading-[21px]');
        const tokenInputGroup = screen.getByTestId('multica-token-input-group');
        expect(tokenInputGroup.className).toContain('h-[62px]');
        expect(tokenInputGroup.className).toContain('gap-1');
        const tokenInput = screen.getByPlaceholderText('输入 Multica API Token') as HTMLInputElement;
        expect(tokenInput.value).toBe('');
        expect(tokenInput.className).toContain('h-10');
        expect(screen.getByText('API Token').className).toContain('text-[14px]');
        const targetService = within(tokenDialogInner).getByText(/目标服务：zading-dev/);
        expect(targetService.className).toContain('h-4');
        expect(targetService.className).toContain('text-[12px]');
        expect(screen.queryByRole('button', { name: '取消' })).toBeNull();
        const saveButton = screen.getByRole('button', { name: '保存并验证' });
        expect(saveButton.className).toContain('h-10');
        expect(saveButton.className).toContain('w-[110px]');
        expect(saveButton.className).toContain('rounded-full');
        expect(screen.queryByText(/Bearer/)).toBeNull();
    });

    it('keeps the credential dialog open and reports an unusable token', async () => {
        mocks.connection = { configured: false, endpoint_profile: 'zading-dev' };
        mocks.saveCredential.mockRejectedValue(new Error('Token 不可用'));
        const { onActivate } = renderController(testWorkItem, false);

        fireEvent.click(screen.getByRole('button', { name: 'Mutica平台 未配置' }));
        const tokenInput = screen.getByPlaceholderText('输入 Multica API Token') as HTMLInputElement;
        fireEvent.change(tokenInput, { target: { value: 'unusable-token' } });
        fireEvent.click(screen.getByRole('button', { name: '保存并验证' }));

        const dialog = screen.getByRole('dialog');
        await waitFor(() => {
            expect(within(dialog).getByText('Token 不可用')).not.toBeNull();
        });
        expect(mocks.showNotification).not.toHaveBeenCalled();
        expect(tokenInput.value).toBe('unusable-token');
        expect(onActivate).not.toHaveBeenCalled();

        fireEvent.change(tokenInput, { target: { value: 'replacement-token' } });
        expect(within(dialog).queryByText('Token 不可用')).toBeNull();
    });

    it('reports other credential save failures only inside the dialog', async () => {
        mocks.connection = { configured: false, endpoint_profile: 'zading-dev' };
        mocks.saveCredential.mockRejectedValue(new Error('Multica 服务暂不可用'));
        renderController(testWorkItem, false);

        fireEvent.click(screen.getByRole('button', { name: 'Mutica平台 未配置' }));
        fireEvent.change(screen.getByPlaceholderText('输入 Multica API Token'), {
            target: { value: 'candidate-token' },
        });
        fireEvent.click(screen.getByRole('button', { name: '保存并验证' }));

        const dialog = screen.getByRole('dialog');
        await waitFor(() => {
            expect(within(dialog).getByText('Multica 服务暂不可用')).not.toBeNull();
        });
        expect(mocks.showNotification).not.toHaveBeenCalled();
    });

    it('shows an empty token error in the same inline position as an unusable token', () => {
        mocks.connection = { configured: false, endpoint_profile: 'zading-dev' };
        renderController(testWorkItem, false);

        fireEvent.click(screen.getByRole('button', { name: 'Mutica平台 未配置' }));
        fireEvent.click(screen.getByRole('button', { name: '保存并验证' }));

        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByText('请输入 Multica API Token')).not.toBeNull();
        expect(mocks.showNotification).not.toHaveBeenCalled();
        expect(mocks.saveCredential).not.toHaveBeenCalled();
    });

    it('replaces selection controls with a bound Issue link', () => {
        mocks.binding = {
            id: 'binding-1',
            state: 'bound',
            remote_identifier: 'QA-42',
            remote_issue_url: 'https://zading-dev.halftrust.xyz/qa-space/issues/QA-42',
            metadata: { agent: { id: 'agent-1', name: 'QA Agent' } },
        };
        const { onActivate } = renderController();

        const mainMenu = screen.getByTestId('multica-main-menu');
        const sidePanel = screen.getByTestId('multica-side-panel');
        const platformButton = within(mainMenu).getByRole('button', { name: /Mutica平台/ }) as HTMLButtonElement;
        expect(platformButton.disabled).toBe(true);
        fireEvent.click(platformButton);
        expect(onActivate).not.toHaveBeenCalled();
        expect(within(mainMenu).getByRole('link', { name: '打开 Multica Issue' }).getAttribute('href')).toBe(
            'https://zading-dev.halftrust.xyz/qa-space/issues/QA-42',
        );
        expect(within(sidePanel).queryByRole('link', { name: '打开 Multica Issue' })).toBeNull();
        expect(within(sidePanel).queryByTestId('multica-bound-panel')).toBeNull();
        expect(screen.queryByText('选择空间')).toBeNull();
    });
});

it('creates a Mission from its own draft and suppresses repeated submission while pending', async () => {
    mocks.binding = null;
    mocks.connection = { configured: true, status: 'valid' };
    const target = { type: 'mission' as const, id: 'mission-1' };
    window.localStorage.setItem('codrive:mission:multica-draft:v2:user-1:mission-1', JSON.stringify({ version: 2, workspace: { id: 'workspace-1', slug: 'qa-space', name: 'QA Space' }, agent: { id: 'agent-1', name: 'QA Agent' }, project: null, start_immediately: true }));
    let resolve!: (value: unknown) => void;
    mocks.createIssue.mockReset().mockImplementation(() => new Promise(done => { resolve = done; }));
    renderController(undefined, true, target);
    const submit = await screen.findByRole('button', { name: '确认创建 Multica Issue' });
    fireEvent.click(submit); fireEvent.click(submit);
    expect(mocks.createIssue).toHaveBeenCalledTimes(1);
    expect(mocks.createTarget).toHaveBeenLastCalledWith(target);
    expect(mocks.bindingTarget).toHaveBeenLastCalledWith(target);
    expect(mocks.createIssue).toHaveBeenCalledWith(expect.objectContaining({ start_immediately: true }));
    resolve({ state: 'bound', remote_identifier: 'MIS-REMOTE' });
    await waitFor(() => expect(window.localStorage.getItem('codrive:mission:multica-draft:v2:user-1:mission-1')).toBeNull());
});

it('allows selecting resources and preserves drafts after a failed binding', () => {
    mocks.binding = { state: 'failed' };
    mocks.connection = { configured: true, status: 'valid' };
    renderController(undefined, true, { type: 'mission', id: 'retry-mission' });
    expect(mocks.resourcesEnabled).toHaveBeenLastCalledWith(true);
    fireEvent.click(screen.getByRole('button', { name: 'QA Space' }));
    const draft = JSON.parse(window.localStorage.getItem('codrive:mission:multica-draft:v2:user-1:retry-mission') || '{}');
    expect(draft.workspace.id).toBe('workspace-1');
});
