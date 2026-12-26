import { useCallback, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import { useAgentMcpConnectionQuery, useAgentMcpToolsQuery, type AgentMcpToolItem } from '@/api/agentMcpCatalogApi';
import {
    AGENT_MCP_CREDENTIAL_LIMIT,
    redactMcpTokenText,
    useAgentMcpCredentialsQuery,
    useRevokeAgentMcpCredentialMutation,
    useRotateAgentMcpCredentialMutation,
    type AgentMcpCredentialItem,
    type AgentMcpCredentialSecretResponse,
} from '@/api/agentMcpCredentialApi';
import { ConfigTab } from './ConfigTab';
import { McpOverviewSummary } from './McpOverviewSummary';
import { CreateCredentialDialog } from './CreateCredentialDialog';
import { OneTimeSecretDialog } from './OneTimeSecretDialog';
import { ToolCatalogTab, type ToolKindFilter } from './ToolCatalogTab';
import { ToolDetailDrawer } from './ToolDetailDrawer';
import { Alert, showNotification } from '@/ui/compat';
import { ManagementTabs } from '@/components/advanced-entity/ManagementTabs';
import { CreateButton, DangerConfirmDialog, PageHeader } from '@/ui';
import { useScrollbarOffset } from '@/ui/useScrollbarOffset';
import { DEFAULT_MCP_CLIENT_ID, findClientPreset, type McpClientId } from './clientPresets';
import { dangerActionDescription, summarizeCredentials, type CredentialDangerAction } from './credentialStatus';

const CLIENT_PREFERENCE_KEY = 'shiphelm-mcp-client';
const LEGACY_CLIENT_PREFERENCE_KEY = 'codrive-mcp-client';
type PageTab = 'config' | 'tools';

function readClientPreference(): McpClientId {
    try {
        const saved = window.localStorage.getItem(CLIENT_PREFERENCE_KEY)
            ?? window.localStorage.getItem(LEGACY_CLIENT_PREFERENCE_KEY);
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
    const [dangerAction, setDangerAction] = useState<CredentialDangerAction | null>(null);
    const [keyword, setKeyword] = useState('');
    const [kind, setKind] = useState<ToolKindFilter>('all');
    const now = Date.now();

    const credentialsQuery = useAgentMcpCredentialsQuery();
    const connectionQuery = useAgentMcpConnectionQuery();
    const toolsQuery = useAgentMcpToolsQuery();
    const rotateMutation = useRotateAgentMcpCredentialMutation();
    const revokeMutation = useRevokeAgentMcpCredentialMutation();

    const credentialsPending = credentialsQuery.isPending && !credentialsQuery.isPaused;
    const credentialsFailed = credentialsQuery.isError || credentialsQuery.isPaused;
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
            // 本地偏好写入失败不影响页面使用。
        }
        updateParams((params) => params.set('client', id));
    };

    const handleTabChange = (next: PageTab) => {
        updateParams((params) => {
            params.set('tab', next);
            if (next !== 'tools') params.delete('tool');
        });
    };

    const confirmDanger = async () => {
        if (!dangerAction) return;
        const { type, item } = dangerAction;
        try {
            if (type === 'rotate') {
                const rotated = await rotateMutation.mutateAsync({ id: item.id });
                setDangerAction(null);
                setSecretResult(rotated);
                showNotification({ type: 'success', message: 'Token 已轮换，旧 Token 已失效' });
            } else {
                await revokeMutation.mutateAsync(item.id);
                setDangerAction(null);
                showNotification({ type: 'success', message: 'Token 已撤销，相关客户端将立即失效' });
            }
        } catch (error) {
            const rawMessage = error instanceof Error ? error.message : '操作失败';
            showNotification({ type: 'error', message: redactMcpTokenText(rawMessage) });
        }
    };

    const scrollOffset = useScrollbarOffset<HTMLDivElement>();
    const canCreate = summary.active < AGENT_MCP_CREDENTIAL_LIMIT;

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <PageHeader title="ShipHelm MCP" showIcon={false} variant="management" className={styles.header} />
                <main className={styles.body}>
                    <section className="flex h-full min-h-0 w-full flex-col overflow-hidden rounded-[12px] bg-transparent p-0">
                        <div className="min-h-0 flex-1 overflow-hidden bg-transparent p-0">
                            <section className="flex h-full min-h-0 flex-col gap-3 overflow-hidden rounded-none bg-transparent p-0">
                                <div className="flex shrink-0 items-center justify-between gap-4">
                                    <ManagementTabs
                                        items={[{ value: 'config', label: 'Token 与接入配置' }, { value: 'tools', label: 'MCP 工具' }]}
                                        value={tab}
                                        onChange={(value) => handleTabChange(value as PageTab)}
                                        className="shrink-0"
                                    />

                                    <div className="flex shrink-0 items-center gap-2">
                                        <CreateButton
                                            iconSize={14}
                                            size="xs"
                                            h={32}
                                            px={12}
                                            radius={99}
                                            disabled={!canCreate}
                                            onClick={() => setCreateOpen(true)}
                                        >
                                            创建 MCP Token
                                        </CreateButton>
                                    </div>
                                </div>

                                <div ref={scrollOffset.ref} style={scrollOffset.style} className="min-h-0 flex-1 overflow-y-auto">
                                    <div className="flex min-h-full flex-col gap-5">
                                        {!canCreate ? (
                                            <Alert
                                                type="warning"
                                                title={`活跃个人 Token 已达 ${AGENT_MCP_CREDENTIAL_LIMIT} 个上限`}
                                            >
                                                撤销不再使用的 Token 后可以继续创建。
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
                                                credentials={credentials}
                                                credentialsLoading={credentialsPending}
                                                credentialsError={credentialsFailed}
                                                onRetryCredentials={() => void credentialsQuery.refetch()}
                                                now={now}
                                                canCreate={canCreate}
                                                onCreate={() => setCreateOpen(true)}
                                                onRotate={(item: AgentMcpCredentialItem) => setDangerAction({ type: 'rotate', item })}
                                                onRevoke={(item: AgentMcpCredentialItem) => setDangerAction({ type: 'revoke', item })}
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
                // 关闭即清空内存里的明文 Token，刷新页面也无法再次获取。
                onClose={() => setSecretResult(null)}
            />

            <DangerConfirmDialog
                open={Boolean(dangerAction)}
                onOpenChange={(open) => { if (!open) setDangerAction(null); }}
                title={dangerAction?.type === 'rotate' ? '轮换 MCP 个人 Token' : '撤销 MCP 个人 Token'}
                description={dangerActionDescription(dangerAction)}
                confirmText={dangerAction?.type === 'rotate' ? '确认轮换' : '确认撤销'}
                loading={rotateMutation.isPending || revokeMutation.isPending}
                onConfirm={() => void confirmDanger()}
            />
        </div>
    );
}

export const ShipHelmMcpPage = CodriveMcpPage;
