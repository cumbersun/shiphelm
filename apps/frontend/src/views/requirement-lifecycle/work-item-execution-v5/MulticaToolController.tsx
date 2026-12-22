import { ExecutionSurface } from '@/lib/analytics/executionUsage';
import { trackUsage, usageId } from '@/lib/analytics/usage';
import { useContext, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { Button, Input, Selector, showNotification } from '@gate/gate-ui';
import {
    useCreateMulticaIssueMutation,
    useMulticaAgentsQuery,
    useMulticaBindingQuery,
    useMulticaConnectionQuery,
    useMulticaWorkspacesQuery,
    useSaveMulticaCredentialMutation,
    type MulticaBinding,
    type MulticaTarget,
    type MulticaResource,
    type MulticaResourceSnapshot,
} from '@/api/multicaApi';
import { Dialog } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import type { WorkItem } from '@/types/requirementWorkflow';
import { getErrorMessage, showErrorToast } from '@/utils/errorToast';
import { LocalToolsSparkIcon } from './LocalToolsMenuIcons';
import {
    buildMulticaDraftStorageKey,
    EMPTY_MULTICA_DRAFT,
    parseMulticaDraft,
    serializeMulticaDraft,
    type MulticaDraft,
} from './multicaDraft';

export interface MulticaToolRenderState {
    menuItem: ReactNode;
    menuAction: ReactNode;
    panel: ReactNode;
    dialogs: ReactNode;
    /** 供 V5 面板自行渲染「空间 / Agent」两行与其二级页（Figma 5228:544891）。 */
    state: MulticaToolState;
}

/** Multica 的选择数据与操作，UI 由调用方按设计稿渲染。 */
export interface MulticaToolState {
    visible: boolean;
    credentialReady: boolean;
    /** Token 弹窗是否打开；弹窗是 portal，宿主面板据此忽略「点到外面」的关闭 */
    credentialDialogOpen: boolean;
    bound: boolean;
    boundLabel: string;
    boundIssueUrl: string;
    workspace: MulticaResourceSnapshot | null;
    agent: MulticaResourceSnapshot | null;
    workspaces: MulticaResource[];
    agents: MulticaResource[];
    workspacesLoading: boolean;
    agentsLoading: boolean;
    workspacesError: boolean;
    agentsError: boolean;
    creating: boolean;
    createError?: string;
    /** Issue 初始状态：true=Todo（立即开始），false=Backlog */
    startImmediately: boolean;
    setStartImmediately: (value: boolean) => void;
    resourceName: (resource: MulticaResource) => string;
    openCredential: () => void;
    selectWorkspace: (resource: MulticaResource) => void;
    selectAgent: (resource: MulticaResource) => void;
    createIssue: () => void;
    refreshWorkspaces: () => void;
    refreshAgents: () => void;
}

const EMPTY_MULTICA_STATE: MulticaToolState = {
    visible: false,
    credentialReady: false,
    credentialDialogOpen: false,
    bound: false,
    boundLabel: '',
    boundIssueUrl: '',
    workspace: null,
    agent: null,
    workspaces: [],
    agents: [],
    workspacesLoading: false,
    agentsLoading: false,
    workspacesError: false,
    agentsError: false,
    creating: false,
    startImmediately: false,
    setStartImmediately: () => {},
    resourceName: () => '',
    openCredential: () => {},
    selectWorkspace: () => {},
    selectAgent: () => {},
    createIssue: () => {},
    refreshWorkspaces: () => {},
    refreshAgents: () => {},
};

interface MulticaToolControllerProps {
    enabled?: boolean;
    workItem?: WorkItem;
    target?: MulticaTarget;
    currentUserId?: string;
    menuOpen: boolean;
    active: boolean;
    onActivate: () => void;
    onCloseMenu: () => void;
    panelShellClass?: string;
    children: (state: MulticaToolRenderState) => ReactNode;
}

export function hasMulticaToolTarget(workItem?: WorkItem): boolean {
    return Boolean(workItem?.id?.trim());
}

function bugIssueErrorMessage(error: Error): string {
    const response = (error as Error & { apiData?: { errMsg?: unknown } }).apiData;
    return typeof response?.errMsg === 'string' && response.errMsg.trim()
        ? response.errMsg.trim()
        : getErrorMessage(error, '创建 Multica 任务失败');
}

function resourceName(resource: MulticaResource): string {
    return resource.name?.trim() || resource.title?.trim() || resource.id;
}

function snapshot(resource: MulticaResource): MulticaResourceSnapshot {
    const slug = resource.slug?.trim();
    return slug
        ? { id: resource.id, slug, name: resourceName(resource) }
        : { id: resource.id, name: resourceName(resource) };
}

function SelectionMark({ selected }: { selected: boolean }) {
    return (
        <span
            aria-hidden
            className={`inline-flex size-4 shrink-0 items-center justify-center rounded-full border border-solid text-[10px] leading-none ${
                selected
                    ? 'border-[var(--color-text-text-primary)] bg-[var(--color-text-text-primary)] text-[var(--color-text-inverse-primary)]'
                    : 'border-[var(--color-line-border-subtle)] text-transparent'
            }`}
        >
            ✓
        </span>
    );
}

function SectionTitle({ children }: { children: ReactNode }) {
    return (
        <div className="px-3 pb-1 pt-3 text-[12px] font-normal leading-4 text-[var(--color-text-text-tertiary)]">
            {children}
        </div>
    );
}

function ResourceButton({
    resource,
    selected,
    onClick,
}: {
    resource: MulticaResource;
    selected: boolean;
    onClick: () => void;
}) {
    const name = resourceName(resource);
    return (
        <button
            type="button"
            aria-label={name}
            className={`flex h-9 w-full items-center gap-2 rounded-[6px] px-3 text-left text-[13px] font-medium leading-5 text-[var(--color-text-text-primary)] ${
                selected
                    ? 'bg-[var(--color-cmpt-button-soft)]'
                    : 'hover:bg-[var(--color-cmpt-button-soft)]'
            }`}
            onClick={onClick}
        >
            <span className="min-w-0 flex-1 truncate">{name}</span>
            <SelectionMark selected={selected} />
        </button>
    );
}

export function MulticaToolController({
    enabled = false,
    workItem,
    target,
    currentUserId,
    menuOpen,
    active,
    onActivate,
    onCloseMenu,
    panelShellClass = 'rounded-[8px] border border-solid border-[var(--color-line-border-subtle)] bg-[var(--color-layer-1)] shadow-[0_8px_28px_var(--color-bg-mask)]',
    children,
}: MulticaToolControllerProps) {
    const queryTarget = target ?? workItem?.id;
    const visible = enabled && Boolean(target?.id?.trim() || hasMulticaToolTarget(workItem));
    const workItemId = target?.id ?? workItem?.id;
    const storageKey = visible && currentUserId && workItemId
        ? buildMulticaDraftStorageKey(currentUserId, target ?? workItemId)
        : '';
    const [draft, setDraft] = useState<MulticaDraft>(EMPTY_MULTICA_DRAFT);
    const [createdBinding, setCreatedBinding] = useState<MulticaBinding | null>(null);
    const [credentialOpen, setCredentialOpen] = useState(false);
    const [credentialToken, setCredentialToken] = useState('');
    const [credentialError, setCredentialError] = useState('');
    const skipNextDraftPersistRef = useRef(false);
    const creatingRef = useRef(false);

    const connectionQuery = useMulticaConnectionQuery(visible && menuOpen);
    const bindingQuery = useMulticaBindingQuery(queryTarget, visible && menuOpen);
    const connection = connectionQuery.data;
    const binding = createdBinding ?? bindingQuery.data ?? null;
    const credentialReady = Boolean(connection?.configured && connection.status !== 'invalid' && connection.status !== 'reauth_required');
    const canLoadResources = visible && menuOpen && active && credentialReady && binding?.state !== 'bound' && binding?.state !== 'creating';
    const workspacesQuery = useMulticaWorkspacesQuery(canLoadResources);
    const agentsQuery = useMulticaAgentsQuery(
        draft.workspace?.id,
        canLoadResources && Boolean(draft.workspace),
    );
    const saveCredential = useSaveMulticaCredentialMutation();
    const createIssue = useCreateMulticaIssueMutation(queryTarget);
    const surface = useContext(ExecutionSurface);
    const createFlow = useRef<{ id: string; target?: string }>();
    const pendingBinding = useRef<{ id: string; dims: { flow_id: string; attempt_id: string; surface: string } }>();
    useEffect(() => {
        const pending = pendingBinding.current;
        const updated = bindingQuery.data;
        if (!pending || updated?.id !== pending.id || (updated.state !== 'bound' && updated.state !== 'failed')) return;
        pendingBinding.current = undefined;
        trackUsage('multica_create_result', { ...pending.dims, result: updated.state === 'bound' ? 'success' : 'fail' });
    }, [bindingQuery.data]);
    const createVisible = visible && menuOpen && active && bindingQuery.isSuccess && binding?.state !== 'bound' && binding?.state !== 'creating';
    function currentCreateFlow() {
        if (!createFlow.current || createFlow.current.target !== workItemId) {
            createFlow.current = { id: usageId(), target: workItemId };
            trackUsage('multica_create_open', { flow_id: createFlow.current.id, surface });
        }
        return createFlow.current.id;
    }
    useEffect(() => {
        if (createVisible) currentCreateFlow();
        else createFlow.current = undefined;
    }, [createVisible, workItemId]);

    useEffect(() => {
        setCreatedBinding(null);
        skipNextDraftPersistRef.current = true;
        if (!storageKey || typeof window === 'undefined') {
            setDraft(EMPTY_MULTICA_DRAFT);
            return;
        }
        setDraft(parseMulticaDraft(window.localStorage.getItem(storageKey)) ?? EMPTY_MULTICA_DRAFT);
    }, [storageKey]);

    useEffect(() => {
        if (!storageKey || typeof window === 'undefined' || binding?.state === 'bound') return;
        if (skipNextDraftPersistRef.current) {
            skipNextDraftPersistRef.current = false;
            return;
        }
        window.localStorage.setItem(storageKey, serializeMulticaDraft(draft));
    }, [binding, draft, storageKey]);

    const workspaceResources = useMemo(
        () => (workspacesQuery.data ?? []).filter((item) => !item.archived),
        [workspacesQuery.data],
    );
    const agentResources = useMemo(
        () => (agentsQuery.data ?? []).filter((item) => !item.archived && item.runtime_available !== false),
        [agentsQuery.data],
    );

    const handleSaveCredential = async () => {
        const token = credentialToken.trim();
        if (!token) {
            setCredentialError('请输入 Multica API Token');
            return;
        }
        try {
            await saveCredential.mutateAsync(token);
            setCredentialToken('');
            setCredentialError('');
            setCredentialOpen(false);
            showNotification({ type: 'success', message: 'Multica 授权已保存并验证' });
        } catch (error) {
            setCredentialError(getErrorMessage(error, 'Multica API Token 验证失败'));
        }
    };

    const handleCreateIssue = async () => {
        if (!draft.workspace?.slug || !draft.agent || creatingRef.current || binding?.state === 'creating' || binding?.state === 'bound') return;
        const dims = { flow_id: currentCreateFlow(), attempt_id: usageId(), surface };
        let responseReceived = false;
        trackUsage('multica_create_submit', dims);
        creatingRef.current = true;
        try {
            const nextBinding = await createIssue.mutateAsync({
                workspace_id: draft.workspace.id,
                workspace_slug: draft.workspace.slug,
                agent_id: draft.agent.id,
                project_id: null,
                start_immediately: draft.start_immediately,
            });
            responseReceived = true;
            if (nextBinding.state === 'bound' || nextBinding.state === 'failed') {
                trackUsage('multica_create_result', { ...dims, result: nextBinding.state === 'bound' ? 'success' : 'fail' });
            } else if (nextBinding.state === 'creating') {
                pendingBinding.current = { id: nextBinding.id, dims };
            }
            setCreatedBinding(nextBinding);
            if (storageKey && typeof window !== 'undefined') {
                window.localStorage.removeItem(storageKey);
            }
            showNotification({ type: 'success', message: 'Mutica Issue 创建成功' });
            const issueURL = nextBinding.remote_issue_url?.trim();
            if (issueURL) {
                onCloseMenu();
                window.open(issueURL, '_blank', 'noopener,noreferrer');
            }
        } catch (error) {
            if (!responseReceived) trackUsage('multica_create_result', { ...dims, result: 'fail' });
            showErrorToast(error, '创建 Mutica Issue 失败');
        } finally {
            creatingRef.current = false;
        }
    };

    if (!visible) {
        return <>{children({ menuItem: null, menuAction: null, panel: null, dialogs: null, state: EMPTY_MULTICA_STATE })}</>;
    }

    const rowBadge = binding?.state === 'bound'
        ? (binding.remote_identifier || '已绑定')
        : credentialReady
            ? '已配置'
            : '未配置';

    const handleMenuItemClick = () => {
        if (!credentialReady) {
            setCredentialOpen(true);
            return;
        }
        if (!active) {
            void workspacesQuery.refetch();
            if (draft.workspace) {
                void agentsQuery.refetch();
            }
        }
        onActivate();
    };

    const menuItem = (
        <button
            type="button"
            disabled={binding?.state === 'bound'}
            aria-label={`Mutica平台${rowBadge ? ` ${rowBadge}` : ''}`}
            className={`mx-2 flex h-10 w-[calc(100%-16px)] items-center gap-2 rounded-[6px] px-2 text-left ${
                active && binding?.state !== 'bound'
                    ? 'bg-[var(--color-cmpt-button-soft)]'
                    : binding?.state === 'bound'
                        ? 'cursor-not-allowed'
                        : 'hover:bg-[var(--color-cmpt-button-soft)]'
            }`}
            onClick={handleMenuItemClick}
        >
            <span aria-hidden className="inline-flex size-5 shrink-0 items-center justify-center text-[var(--color-text-text-primary)]">
                <LocalToolsSparkIcon />
            </span>
            <span className="min-w-0 flex-1 truncate text-[14px] font-medium leading-5 text-[var(--color-text-text-primary)]">
                Mutica平台
            </span>
            {rowBadge ? (
                <span className="inline-flex h-5 max-w-[72px] shrink-0 items-center truncate rounded-[4px] bg-[var(--color-bg-secondary)] px-1.5 text-[11px] leading-none text-[var(--color-text-text-secondary)]">
                    {rowBadge}
                </span>
            ) : null}
            <span aria-hidden className="text-[var(--color-text-text-tertiary)]">›</span>
        </button>
    );

    const menuAction = binding?.state === 'bound' ? (
        <div className="mx-[14px] mb-1.5 mt-2">
            {binding.remote_issue_url ? (
                <a
                    className="inline-flex h-9 w-full items-center justify-center rounded-[10px] bg-[#1f2329] px-3 text-[13px] font-semibold text-white no-underline hover:bg-[#2b2f36]"
                    href={binding.remote_issue_url}
                    target="_blank"
                    rel="noreferrer"
                    onClick={() => { trackUsage('multica_bound_open', { placement: 'binding_card', surface }); onCloseMenu(); }}
                >
                    打开 Multica Issue
                </a>
            ) : (
                <button
                    type="button"
                    disabled
                    className="inline-flex h-9 w-full cursor-not-allowed items-center justify-center rounded-[10px] bg-[#eceef0] px-3 text-[13px] font-semibold text-[#a0a4ab]"
                >
                    Issue 地址生成中
                </button>
            )}
        </div>
    ) : credentialReady && draft.workspace && draft.agent ? (
        <div className="mx-[14px] mb-1.5 mt-2">
            <Button
                type="primary"
                size="sm"
                fullWidth
                loading={createIssue.isPending}
                className="!h-9 !w-full !rounded-[10px] !bg-[#1f2329] !px-3 !text-[13px] !font-semibold hover:!bg-[#2b2f36]"
                onClick={() => void handleCreateIssue()}
            >
                确认创建 Multica Issue
            </Button>
        </div>
    ) : null;

    let panel: ReactNode = null;
    if (active && binding?.state !== 'bound') {
        if (credentialReady) {
            panel = (
                <div className={`${panelShellClass} flex max-h-[440px] w-[240px] flex-col overflow-hidden`} data-testid="multica-selection-panel">
                    <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-2">
                        <div
                            className="mt-2 flex h-16 w-56 flex-col items-start gap-2"
                            data-testid="multica-connection-summary"
                        >
                            <div className="flex h-7 w-full items-center justify-between gap-2 px-2">
                                <span className="text-[12px] font-semibold leading-4 text-[var(--color-text-text-primary)]">
                                    Multica平台
                                </span>
                                <Button
                                    type="secondary"
                                    size="sm"
                                    className="!h-7 !w-[72px] !rounded-full !px-3 !text-[12px] !font-medium"
                                    onClick={() => setCredentialOpen(true)}
                                >
                                    重新配置
                                </Button>
                            </div>
                            <div className="flex h-7 w-full items-center gap-1 rounded-[6px] bg-[var(--multica-credential-valid-bg)] px-2 py-1.5">
                                <span
                                    aria-hidden
                                    className="size-1.5 shrink-0 rounded-full bg-[var(--multica-credential-valid-dot)]"
                                />
                                <span className="text-[12px] font-normal leading-4 text-[var(--color-text-text-primary)]">
                                    API Token 已配置 · 授权有效
                                </span>
                            </div>
                        </div>

                        <SectionTitle>选择空间</SectionTitle>
                        {workspacesQuery.isLoading || workspacesQuery.isFetching ? (
                            <div className="px-3 py-2 text-[12px] text-[var(--color-text-text-tertiary)]">加载中…</div>
                        ) : workspaceResources.length ? (
                            workspaceResources.map((resource) => (
                                <ResourceButton
                                    key={resource.id}
                                    resource={resource}
                                    selected={draft.workspace?.id === resource.id}
                                    onClick={() => setDraft((current) => ({
                                        ...current,
                                        workspace: snapshot(resource),
                                        project: null,
                                        agent: null,
                                    }))}
                                />
                            ))
                        ) : (
                            <EmptyState className="!items-start px-3 py-2 [&>img]:hidden [&>svg]:hidden" label="暂无空间" />
                        )}

                        <SectionTitle>选择Agent</SectionTitle>
                        {!draft.workspace ? (
                            <div className="px-3 py-2 text-[12px] text-[var(--color-text-text-tertiary)]">请先选择空间</div>
                        ) : agentsQuery.isLoading || agentsQuery.isFetching ? (
                            <div className="px-3 py-2 text-[12px] text-[var(--color-text-text-tertiary)]">加载中…</div>
                        ) : agentResources.length ? (
                            agentResources.map((resource) => (
                                <ResourceButton
                                    key={resource.id}
                                    resource={resource}
                                    selected={draft.agent?.id === resource.id}
                                    onClick={() => setDraft((current) => ({ ...current, agent: snapshot(resource) }))}
                                />
                            ))
                        ) : (
                            <EmptyState className="!items-start px-3 py-2 [&>img]:hidden [&>svg]:hidden" label="暂无 Agent" />
                        )}

                        <SectionTitle>Issue 初始状态</SectionTitle>
                        <div
                            role="group"
                            aria-label="Issue 初始状态"
                            className="flex h-7 w-[129px] items-start gap-2 px-2"
                        >
                            <Selector.Group
                                value={draft.start_immediately ? 'todo' : 'backlog'}
                                onChange={(value) => setDraft((current) => ({
                                    ...current,
                                    start_immediately: value === 'todo',
                                }))}
                            >
                                <Selector.Item
                                    value="backlog"
                                    h={28}
                                    px={8}
                                    radius={5}
                                    fz={12}
                                    fw={500}
                                    bg="var(--color-cmpt-input,#f5f6f7)"
                                    borderColor="transparent"
                                    activeColor="var(--color-text-text-primary,#070808)"
                                    className="w-[61px] shrink-0"
                                    role="button"
                                    aria-label="Backlog"
                                    aria-pressed={!draft.start_immediately}
                                >
                                    Backlog
                                </Selector.Item>
                                <Selector.Item
                                    value="todo"
                                    h={28}
                                    px={8}
                                    radius={5}
                                    fz={12}
                                    fw={500}
                                    bg="var(--color-cmpt-input,#f5f6f7)"
                                    borderColor="transparent"
                                    activeColor="var(--color-text-text-primary,#070808)"
                                    className="w-11 shrink-0"
                                    role="button"
                                    aria-label="Todo"
                                    aria-pressed={draft.start_immediately}
                                >
                                    Todo
                                </Selector.Item>
                            </Selector.Group>
                        </div>
                    </div>

                </div>
            );
        }
    }

    const dialogs = (
        <>
            <Dialog
                open={credentialOpen}
                onOpenChange={(open) => {
                    setCredentialOpen(open);
                    if (!open) {
                        setCredentialToken('');
                        setCredentialError('');
                    }
                }}
            >
                <Dialog.Content
                    type="sm"
                    withCloseButton
                    zIndex={1500}
                    data-node-id="3373:310593"
                    data-testid="multica-token-dialog"
                    styles={{
                        content: {
                            '--gui-modal-size': '588px',
                            flex: '0 1 588px',
                            width: 588,
                            minWidth: 'min(588px, calc(100vw - 32px))',
                            height: 370,
                            maxWidth: 'calc(100vw - 32px)',
                        } as CSSProperties,
                        body: { padding: 0 },
                    }}
                    classNames={{
                        content: 'multica-token-dialog !w-[588px] !max-w-[calc(100vw-32px)] !overflow-hidden [scrollbar-width:none] [&::-webkit-scrollbar]:hidden [&_*]:[scrollbar-width:none] [&_*::-webkit-scrollbar]:hidden !rounded-[12px] !bg-[var(--color-layer-1)]',
                        close: '!h-[26px] !w-6 !rounded-full !px-0.5 !py-[3px] [&_svg]:!size-5',
                    }}
                >
                    <Dialog.Header
                        data-testid="multica-token-dialog-header"
                        className="!h-[74px] !rounded-t-[12px] !bg-[var(--color-layer-1)] !px-8 !pb-4 !pt-8"
                    >
                        <div className="flex h-[26px] flex-1 items-center text-[20px] font-semibold leading-[26px] text-[var(--color-text-text-primary)]">
                            配置 Multica API Token
                        </div>
                    </Dialog.Header>
                    <Dialog.Body
                        data-testid="multica-token-dialog-body"
                        className="h-[208px] bg-[var(--color-layer-1)] px-8 pb-4 pt-2"
                    >
                        <div
                            className="flex h-[184px] w-full flex-col items-stretch gap-4"
                            data-testid="multica-token-dialog-inner"
                        >
                            <div className="flex h-[74px] shrink-0 items-center rounded-[12px] bg-[var(--color-bg-secondary)] p-4 text-[14px] font-medium leading-[21px] text-[var(--color-text-text-primary)]">
                                用于获取你可访问的空间和 Agent，并创建 Issue。保存后不会显示 Token 明文。
                            </div>
                            <div
                                className="flex h-[62px] shrink-0 flex-col justify-center gap-1"
                                data-testid="multica-token-input-group"
                            >
                                <label className="flex h-[18px] items-center text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary)]">
                                    API Token
                                </label>
                                <Input
                                    htmlType="password"
                                    autoComplete="off"
                                    value={credentialToken}
                                    placeholder="输入 Multica API Token"
                                    className="w-full"
                                    classNames={{
                                        wrapper: '!w-full',
                                        input: '!h-10 !w-full !rounded-[6px] !border-0 !bg-[var(--color-cmpt-input,#f5f6f7)] !px-2 !py-[11px] !text-[14px] !font-medium !leading-[18px] placeholder:!text-[var(--color-text-text-secondary,#84888c)]',
                                    }}
                                    onChange={(event) => {
                                        setCredentialToken(event.currentTarget.value);
                                        if (credentialError) setCredentialError('');
                                    }}
                                />
                            </div>
                            <div className={`flex h-4 shrink-0 items-center text-[12px] font-normal leading-4 ${
                                credentialError
                                    ? 'text-[var(--color-text-text-error,var(--app-danger))]'
                                    : 'text-[var(--color-text-text-tertiary)]'
                            }`}>
                                {credentialError || `目标服务：${connection?.endpoint_profile || 'Mutica'} · Token 将由 Codrive 安全保存。`}
                            </div>
                        </div>
                    </Dialog.Body>
                    <Dialog.Footer
                        data-testid="multica-token-dialog-footer"
                        className="!flex !h-[88px] !items-start !justify-end !rounded-b-[12px] !bg-[var(--color-layer-1)] !px-8 !pb-8 !pt-4"
                    >
                        <Button
                            type="primary"
                            size="md"
                            className="!h-10 !w-[110px] !rounded-full !px-5 !text-[14px] !font-medium !leading-[18px]"
                            loading={saveCredential.isPending}
                            onClick={() => void handleSaveCredential()}
                        >
                            保存并验证
                        </Button>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>
        </>
    );

    const state: MulticaToolState = {
        visible,
        credentialReady,
        credentialDialogOpen: credentialOpen,
        bound: binding?.state === 'bound',
        boundLabel: binding?.remote_identifier?.trim() || '',
        boundIssueUrl: binding?.remote_issue_url?.trim() || '',
        workspace: draft.workspace,
        agent: draft.agent,
        workspaces: workspaceResources,
        agents: agentResources,
        workspacesLoading: workspacesQuery.isLoading || workspacesQuery.isFetching,
        agentsLoading: agentsQuery.isLoading || agentsQuery.isFetching,
        workspacesError: workspacesQuery.isError,
        agentsError: agentsQuery.isError,
        createError: target?.type === 'bug' && createIssue.error
            ? bugIssueErrorMessage(createIssue.error)
            : undefined,
        creating: createIssue.isPending || binding?.state === 'creating',
        startImmediately: draft.start_immediately,
        setStartImmediately: (value) => setDraft((current) => ({ ...current, start_immediately: value })),
        resourceName,
        openCredential: () => setCredentialOpen(true),
        selectWorkspace: (resource) => setDraft((current) => ({
            ...current,
            workspace: snapshot(resource),
            project: null,
            agent: null,
        })),
        selectAgent: (resource) => setDraft((current) => ({ ...current, agent: snapshot(resource) })),
        createIssue: () => void handleCreateIssue(),
        refreshWorkspaces: () => void workspacesQuery.refetch(),
        refreshAgents: () => void agentsQuery.refetch(),
    };

    return <>{children({ menuItem, menuAction, panel, dialogs, state })}</>;
}
