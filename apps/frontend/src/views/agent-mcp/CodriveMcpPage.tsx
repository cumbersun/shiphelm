import { useCallback, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { IconBook as BookOpen } from '@/ui/icons';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import { useAgentMcpConnectionQuery, useAgentMcpToolsQuery, type AgentMcpToolItem } from '@/api/agentMcpCatalogApi';
import {
    AGENT_MCP_CREDENTIAL_LIMIT,
    useAgentMcpCredentialsQuery,
    useDeleteAgentMcpCredentialMutation,
    useDisableAgentMcpCredentialMutation,
    useEnableAgentMcpCredentialMutation,
    useRenameAgentMcpCredentialMutation,
    type AgentMcpCredentialItem,
    type AgentMcpCredentialSecretResponse,
} from '@/api/agentMcpCredentialApi';
import { ConfigTab } from './ConfigTab';
import { McpOverviewSummary } from './McpOverviewSummary';
import { CreateCredentialDialog } from './CreateCredentialDialog';
import { OneTimeSecretDialog } from './OneTimeSecretDialog';
import { ToolCatalogTab, type ToolKindFilter } from './ToolCatalogTab';
import { ToolDetailDrawer } from './ToolDetailDrawer';
import { Alert, Input, Tooltip, showNotification } from '@gate/gate-ui';
import { ManagementTabs } from '@/components/advanced-entity/ManagementTabs';
import { ADMIN_FORM_CONTROL_STYLES, AdminFormDialog } from '@/views/admin/AdminFormDialog';
import { CreateButton, DangerConfirmDialog, PageHeader } from '@/ui';
import { useScrollbarOffset } from '@/ui/useScrollbarOffset';
import { DEFAULT_MCP_CLIENT_ID, findClientPreset, type McpClientId } from './clientPresets';
import { dangerActionDescription, summarizeCredentials } from './credentialStatus';
import { getApiErrorCode } from '@/utils/request';

const CLIENT_PREFERENCE_KEY = 'codrive-mcp-client';
type PageTab = 'config' | 'tools';

function readClientPreference(): McpClientId {
    try {
        const saved = window.localStorage.getItem(CLIENT_PREFERENCE_KEY);
        return saved ? findClientPreset(saved).id : DEFAULT_MCP_CLIENT_ID;
    } catch {
        return DEFAULT_MCP_CLIENT_ID;
    }
}

export function CodriveMcpPage() {
    const [searchParams, setSearchParams] = useSearchParams();
    const tab: PageTab = searchParams.get('tab') === 'tools' ? 'tools' : 'config';
    const toolName = searchParams.get('tool') ?? '';
    const clientParam = searchParams.get('client');

    const [client, setClient] = useState<McpClientId>(() => (clientParam ? findClientPreset(clientParam).id : readClientPreference()));
    const [createOpen, setCreateOpen] = useState(false);
    const [secretResult, setSecretResult] = useState<AgentMcpCredentialSecretResponse | null>(null);
    const [renameTarget, setRenameTarget] = useState<AgentMcpCredentialItem | null>(null);
    const [renameName, setRenameName] = useState('');
    const [renameError, setRenameError] = useState('');
    const [dangerAction, setDangerAction] = useState<{ type: 'disable' | 'delete'; item: AgentMcpCredentialItem } | null>(null);
    const [keyword, setKeyword] = useState('');
    const [kind, setKind] = useState<ToolKindFilter>('all');
    const now = Date.now();

    const credentialsQuery = useAgentMcpCredentialsQuery();
    const connectionQuery = useAgentMcpConnectionQuery();
    const toolsQuery = useAgentMcpToolsQuery();
    const renameMutation = useRenameAgentMcpCredentialMutation();
    const disableMutation = useDisableAgentMcpCredentialMutation();
    const enableMutation = useEnableAgentMcpCredentialMutation();
    const deleteMutation = useDeleteAgentMcpCredentialMutation();

    // 请求被 React Query 暂停（离线、网络切换）时 status 一直是 pending、isError 永远 false。
    // 直接把 isLoading/isError 喂给子组件，页面会在"还没拿到数据"时显示空状态，
    // 用户会以为凭证被删了、工具目录是空的。所以 paused 归到"加载失败可重试"。
    const credentialsPending = credentialsQuery.isPending;
    const connectionFailed = connectionQuery.isError || connectionQuery.isPaused;
    const toolsFailed = toolsQuery.isError || toolsQuery.isPaused;

    const credentials = useMemo(() => credentialsQuery.data?.items ?? [], [credentialsQuery.data]);
    const summary = useMemo(() => summarizeCredentials(credentials, now), [credentials, now]);
    const tools = toolsQuery.data?.tools ?? [];
    const selectedTool: AgentMcpToolItem | null = toolName ? tools.find((item) => item.name === toolName) ?? null : null;

    const updateParams = useCallback((mutate: (params: URLSearchParams) => void) => {
        const next = new URLSearchParams(searchParams);
        mutate(next);
        setSearchParams(next, { replace: true });
    }, [searchParams, setSearchParams]);

    useEffect(() => {
        if (!clientParam) return;
        setClient(findClientPreset(clientParam).id);
    }, [clientParam]);

    const handleClientChange = (id: McpClientId) => {
        setClient(id);
        try {
            window.localStorage.setItem(CLIENT_PREFERENCE_KEY, id);
        } catch {
            // 本地偏好存不下不影响使用，只是下次回到默认客户端。
        }
        updateParams((params) => params.set('client', id));
    };

    const handleTabChange = (next: PageTab) => {
        updateParams((params) => {
            params.set('tab', next);
            if (next !== 'tools') params.delete('tool');
        });
    };

    const submitRename = async () => {
        if (!renameTarget) return;
        const name = renameName.trim();
        if (!name) {
            setRenameError('请输入名称');
            return;
        }
        try {
            setRenameError('');
            await renameMutation.mutateAsync({ id: renameTarget.id, name });
            showNotification({ type: 'success', message: '已重命名' });
            setRenameTarget(null);
        } catch (error) {
            if (getApiErrorCode(error) === 'CREDENTIAL_NAME_DUPLICATED') {
                setRenameError('该名称已被使用，换一个名字');
                return;
            }
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '重命名失败' });
        }
    };

    const confirmDanger = async () => {
        if (!dangerAction) return;
        const { type, item } = dangerAction;
        try {
            if (type === 'disable') {
                await disableMutation.mutateAsync(item.id);
                showNotification({ type: 'success', message: '已禁用，所有使用该凭证的客户端将立即失效' });
            } else {
                await deleteMutation.mutateAsync(item.id);
                showNotification({ type: 'success', message: '已删除' });
            }
            setDangerAction(null);
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '操作失败' });
        }
    };

    const handleEnable = async (item: AgentMcpCredentialItem) => {
        try {
            await enableMutation.mutateAsync(item.id);
            showNotification({ type: 'success', message: '已重新启用' });
        } catch (error) {
            const message = getApiErrorCode(error) === 'CREDENTIAL_EXPIRED'
                ? '该凭证已过期，只能删除后重新创建'
                : error instanceof Error ? error.message : '启用失败';
            showNotification({ type: 'error', message });
        }
    };

    const scrollOffset = useScrollbarOffset<HTMLDivElement>();
    // 额度只算有到期时间的凭证：老的永久凭证照常列出、可管理，但不挤占新建名额。
    const canCreate = summary.dated < AGENT_MCP_CREDENTIAL_LIMIT;
    const closeRenameDialog = () => {
        if (renameMutation.isPending) return;
        setRenameTarget(null);
        setRenameName('');
        setRenameError('');
    };

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <PageHeader title="MCP" showIcon={false} variant="management" className={styles.header} />
                <main className={styles.body}>
                    <section className="flex h-full min-h-0 w-full flex-col overflow-hidden rounded-[12px] bg-transparent p-0">
                        <div className="min-h-0 flex-1 overflow-hidden bg-transparent p-0">
                            <section className="flex h-full min-h-0 flex-col gap-3 overflow-hidden rounded-none bg-transparent p-0">
                            <div className="flex shrink-0 items-center justify-between gap-4">
                                <ManagementTabs
                                    items={[{ value: 'config', label: '接入配置' }, { value: 'tools', label: 'MCP 工具' }]}
                                    value={tab}
                                    onChange={(value) => handleTabChange(value as PageTab)}
                                    className="shrink-0"
                                />

                                <div className="flex shrink-0 items-center gap-2">
                                    <Tooltip
                                        label="获取更多上下文信息，可参考安装 Nexus MCP。比如：需求文档，需求信息，任务等"
                                        position="bottom"
                                        multiline
                                        w={280}
                                        events={{ hover: true, focus: true, touch: false }}
                                    >
                                        <a
                                            href="https://gtglobal.jp.larksuite.com/wiki/H5fQwZD3Biq9zAkxe4AjGZQkpad"
                                            target="_blank"
                                            rel="noopener noreferrer"
                                            className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-full px-3 text-[13px] font-medium text-[var(--color-text-text-secondary)] no-underline transition-colors hover:bg-[var(--color-cmpt-button-soft-active)] hover:text-[var(--color-text-text-primary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-brand-primary)]"
                                        >
                                            <BookOpen size={14} stroke={1.5} aria-hidden />
                                            知识库MCP
                                        </a>
                                    </Tooltip>
                                    <CreateButton
                                        iconSize={14}
                                        size="xs"
                                        h={32}
                                        px={12}
                                        radius={99}
                                        disabled={!canCreate}
                                        onClick={() => setCreateOpen(true)}
                                    >
                                        创建访问凭证
                                    </CreateButton>
                                </div>
                            </div>

                            {/* 滚动条挪到右侧留白，内容右端与「创建访问凭证」按钮对齐。 */}
                            <div ref={scrollOffset.ref} style={scrollOffset.style} className="min-h-0 flex-1 overflow-y-auto">
                                <div className="flex min-h-full flex-col gap-5">
                                    {!canCreate ? (
                                        <Alert
                                            type="warning"
                                            title={`新建凭证已达 ${AGENT_MCP_CREDENTIAL_LIMIT} 个上限`}
                                        >
                                            永久凭证不计入限额；删除不再使用的有期限凭证后可以继续创建。
                                        </Alert>
                                    ) : null}

                                    <McpOverviewSummary
                                        summary={summary}
                                        toolTotal={toolsFailed ? null : toolsQuery.data?.total ?? null}
                                        loading={credentialsPending}
                                    />

                                    {tab === 'config' ? (
                                        <ConfigTab
                                            connection={connectionQuery.data}
                                            connectionLoading={connectionQuery.isPending && !connectionQuery.isPaused}
                                            connectionError={connectionFailed}
                                            onRetryConnection={() => void connectionQuery.refetch()}
                                            credentials={credentials}
                                            credentialsLoading={credentialsPending}
                                            now={now}
                                            canCreate={canCreate}
                                            onCreate={() => setCreateOpen(true)}
                                            onRename={(item) => {
                                                setRenameTarget(item);
                                                setRenameName(item.name);
                                                setRenameError('');
                                            }}
                                            onDisable={(item) => setDangerAction({ type: 'disable', item })}
                                            onEnable={(item) => void handleEnable(item)}
                                            onDelete={(item) => setDangerAction({ type: 'delete', item })}
                                            client={client}
                                            onClientChange={handleClientChange}
                                        />
                                    ) : (
                                        <ToolCatalogTab
                                            tools={tools}
                                            loading={toolsQuery.isPending && !toolsQuery.isPaused}
                                            error={toolsFailed}
                                            keyword={keyword}
                                            kind={kind}
                                            onKeywordChange={setKeyword}
                                            onKindChange={setKind}
                                            onSelect={(tool) => updateParams((params) => { params.set('tab', 'tools'); params.set('tool', tool.name); })}
                                            onRetry={() => void toolsQuery.refetch()}
                                        />
                                    )}
                                </div>
                            </div>
                            </section>
                        </div>
                    </section>
                </main>
            </div>

            <ToolDetailDrawer
                tool={selectedTool}
                missingToolName={toolName && !selectedTool && toolsQuery.isSuccess ? toolName : undefined}
                onClose={() => updateParams((params) => params.delete('tool'))}
            />

            <CreateCredentialDialog
                open={createOpen}
                onClose={() => setCreateOpen(false)}
                onCreated={(result) => {
                    setCreateOpen(false);
                    setSecretResult(result);
                }}
            />

            <OneTimeSecretDialog
                result={secretResult}
                connection={connectionQuery.data}
                client={client}
                onClientChange={handleClientChange}
                // 关闭即清空内存里的 Secret，刷新也找不回来。
                onClose={() => setSecretResult(null)}
            />

            {/* 与其他管理弹窗共用外壳：标题、按钮位置、提交中不可关闭一致；校验错误显示在字段下方。 */}
            <AdminFormDialog
                open={Boolean(renameTarget)}
                title="重命名访问凭证"
                width={480}
                submitText="保存"
                submitting={renameMutation.isPending}
                onClose={closeRenameDialog}
                onSubmit={() => void submitRename()}
            >
                <div className="flex flex-col gap-1 pb-2">
                    <label className="text-[13px] leading-[1.3] text-[var(--color-text-text-primary)]" htmlFor="agent-mcp-rename-name">
                        名称
                    </label>
                    <Input
                        id="agent-mcp-rename-name"
                        autoFocus
                        size="md"
                        value={renameName}
                        maxLength={50}
                        error={Boolean(renameError)}
                        aria-invalid={Boolean(renameError)}
                        styles={ADMIN_FORM_CONTROL_STYLES}
                        onChange={(event) => {
                            setRenameName(event.currentTarget.value);
                            if (renameError) setRenameError('');
                        }}
                    />
                    {renameError ? (
                        <span role="alert" className="text-[12px] leading-[18px] text-[var(--color-text-text-error,var(--color-function-error))]">{renameError}</span>
                    ) : null}
                </div>
            </AdminFormDialog>

            <DangerConfirmDialog
                open={Boolean(dangerAction)}
                onOpenChange={(open) => { if (!open) setDangerAction(null); }}
                title={dangerAction?.type === 'delete' ? '删除访问凭证' : '禁用访问凭证'}
                description={dangerActionDescription(dangerAction)}
                confirmText={dangerAction?.type === 'delete' ? '删除' : '禁用'}
                loading={disableMutation.isPending || deleteMutation.isPending}
                onConfirm={() => void confirmDanger()}
            />
        </div>
    );
}
