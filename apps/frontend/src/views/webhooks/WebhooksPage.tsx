import { useMemo, useState } from 'react';
import { Alert, Button, Tabs, showNotification } from '@gate/gate-ui';
import { CreateButton, DangerConfirmDialog, Dialog, PageHeader } from '@/ui';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import {
    useDeleteUserWebhookMutation,
    usePatchUserWebhookMutation,
    useResumeUserWebhookMutation,
    useTestUserWebhookMutation,
    useUserWebhookCatalogQuery,
    useUserWebhooksQuery,
    isFeatureDisabledError,
    type UserWebhookItem,
} from '@/api/userWebhookApi';
import { CreateWebhookDialog } from './CreateWebhookDialog';
import { WebhookList } from './WebhookList';
import { WebhookEditDrawer } from './WebhookEditDrawer';
import { EventCatalogTab } from './EventCatalogTab';
import { WebhookDeliveryDrawer } from './WebhookDeliveryDrawer';
import { DeveloperNotesTab } from './DeveloperNotesTab';
import { briefReason } from './deliveryReasonBrief';
import * as copy from './webhookCopy';

/**
 * Webhook 页（REQ-3732）。
 *
 * 与 MCP 共用管理页外框：统一标题、固定页签操作栏，正文独立滚动。
 * 创建、编辑、投递和签名密钥仍沿用各自的业务流程。
 */

type PageTab = 'list' | 'catalog' | 'developer';

function StatCell({ label, value, hint }: { label: string; value: string; hint?: string }) {
    return (
        <div className="flex min-w-0 flex-col gap-1 bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-3">
            <span className="truncate text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{label}</span>
            <span className="truncate text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{value}</span>
            {hint ? <span className="truncate text-[12px] leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{hint}</span> : null}
        </div>
    );
}

export function WebhooksPage() {
    const [tab, setTab] = useState<PageTab>('list');
    const [createOpen, setCreateOpen] = useState(false);
    const [editing, setEditing] = useState<UserWebhookItem | null>(null);
    const [deliveryTarget, setDeliveryTarget] = useState<UserWebhookItem | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<UserWebhookItem | null>(null);
    const [oneTimeSecret, setOneTimeSecret] = useState<string | null>(null);

    const listQuery = useUserWebhooksQuery();
    const catalogQuery = useUserWebhookCatalogQuery();
    const patchMutation = usePatchUserWebhookMutation();
    const resumeMutation = useResumeUserWebhookMutation();
    const testMutation = useTestUserWebhookMutation();
    const deleteMutation = useDeleteUserWebhookMutation();

    const items = listQuery.data?.items ?? [];
    const limit = listQuery.data?.limit ?? 3;
    const used = listQuery.data?.used ?? items.length;

    // 服务没开时后端回 503；这一屏什么都做不了，直接给一句说明而不是空列表，
    // 更不能一直转圈——那会让人以为是网卡了（test 实测踩到过）。
    const featureDisabled = isFeatureDisabledError(listQuery.error);
    const listFailed = !featureDisabled && (listQuery.isError || listQuery.isPaused);
    const listLoading = listQuery.isPending && !listQuery.isPaused && !featureDisabled;
    const canCreate = Boolean(listQuery.data) && !featureDisabled && used < limit;
    const catalogFailed = catalogQuery.isError || catalogQuery.isPaused;

    const stats = useMemo(() => {
        const enabled = items.filter((item) => item.enabled && !item.pausedBySystem).length;
        const autoPaused = items.filter((item) => item.pausedBySystem).length;
        return [
            { label: '全部 Webhook', value: listQuery.data ? `${used} / ${limit}` : '--' },
            { label: '启用中', value: listQuery.data ? String(enabled) : '--' },
            { label: '已自动暂停', value: listQuery.data ? String(autoPaused) : '--' },
            { label: '可订阅事件', value: catalogQuery.data ? String(catalogQuery.data.events.length) : '--' },
        ];
    }, [items, used, limit, catalogQuery.data, listQuery.data]);

    const runAction = async (label: string, action: () => Promise<unknown>, successText: string) => {
        try {
            await action();
            showNotification({ type: 'success', message: successText });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : `${label}失败` });
        }
    };

    /**
     * 「发一条测试」要报真实结果。
     *
     * 接口成功（HTTP 200）只说明平台发出去了，对方收没收到写在返回的投递
     * 记录里。一律弹绿色「已发出」会让人以为地址是通的——测试这个动作存在的
     * 全部意义就是提前发现地址不通，报喜不报忧等于把它废掉。
     */
    const runTest = async (item: UserWebhookItem) => {
        try {
            const delivery = await testMutation.mutateAsync(item.id);
            if (delivery?.status === 'succeeded') {
                showNotification({ type: 'success', message: '测试消息已送达' });
                return;
            }
            const reason = delivery?.reasonText || delivery?.statusText || '';
            showNotification({ type: 'error', message: reason ? `未送达：${briefReason(reason)}` : '未送达，请在「投递记录」中查看原因' });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '发送失败' });
        }
    };

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <PageHeader title={copy.WEBHOOK_PAGE_TITLE} showIcon={false} variant="management" className={styles.header} />
                <main className={styles.body}>
                    <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-hidden">
                        <div className="flex shrink-0 flex-wrap items-center justify-between gap-x-4 gap-y-2">
                            <Tabs
                                type="primary"
                                size="sm"
                                value={tab}
                                removeTabsPx
                                removeAnimation
                                className="shrink-0"
                                classNames={{ list: 'gap-5', tab: '!h-10 !px-0 !text-[14px] !font-medium !leading-[1.3]' }}
                                onChange={(value) => setTab(value as PageTab)}
                            >
                                <Tabs.List>
                                    <Tabs.Tab value="list">{copy.MY_WEBHOOKS_TAB_LABEL}</Tabs.Tab>
                                    <Tabs.Tab value="catalog">{copy.EVENT_CATALOG_TAB_LABEL}</Tabs.Tab>
                                    <Tabs.Tab value="developer">{copy.DEVELOPER_TAB_LABEL}</Tabs.Tab>
                                </Tabs.List>
                            </Tabs>

                            <CreateButton
                                iconSize={14}
                                size="xs"
                                h={32}
                                px={12}
                                radius={99}
                                disabled={!canCreate}
                                title={featureDisabled ? '当前环境尚未开启' : listQuery.data && used >= limit ? copy.limitReachedHint(limit) : undefined}
                                onClick={() => setCreateOpen(true)}
                            >
                                新建 Webhook
                            </CreateButton>
                        </div>

                        <div className="min-h-0 flex-1 overflow-y-auto">
                            <div className="flex min-h-full flex-col gap-5 pb-3">
                                {featureDisabled && <Alert type="info" title="尚未开启">个人 Webhook 尚未在当前环境开启。</Alert>}

                                {tab === 'list' && (
                                    <>
                                        <div className="grid grid-cols-2 gap-px overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-line-divider-strong,var(--app-border))] md:grid-cols-4">
                                            {stats.map((cell) => <StatCell key={cell.label} {...cell} />)}
                                        </div>

                                        {/* 说明块：两条并列说明，同字号同色，用列表而不是两段不同层级的文字（2026-09-17 反馈：两行字体不统一）。 */}
                                        <ul className="m-0 flex list-disc flex-col gap-1 rounded-[8px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] py-4 pl-8 pr-4 text-[13px] leading-6 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                            <li>{copy.WEBHOOK_PAGE_INTRO}</li>
                                            <li>{copy.WEBHOOK_PAGE_INTRO_LIMIT_HINT}</li>
                                        </ul>

                                        {listFailed ? (
                                            <Alert type="error" title="Webhook 加载失败" rightSection={<Button type="secondary" size="sm" onClick={() => void listQuery.refetch()}>重新加载</Button>}>
                                                暂时无法获取 Webhook，请检查网络后重试。
                                            </Alert>
                                        ) : null}
                                        {!featureDisabled && (!listFailed || listQuery.data) ? (
                                            <WebhookList
                                                items={items}
                                                loading={listLoading}
                                                canCreate={canCreate}
                                                onCreate={() => setCreateOpen(true)}
                                                onEdit={(item) => setEditing(item)}
                                                onTest={(item) => void runTest(item)}
                                                onToggleEnabled={(item) => void runAction('操作', () => patchMutation.mutateAsync({ id: item.id, input: { enabled: !item.enabled } }), item.enabled ? '已暂停' : '已启用')}
                                                onResume={(item) => void runAction('恢复', () => resumeMutation.mutateAsync(item.id), '已恢复')}
                                                onDeliveries={(item) => setDeliveryTarget(item)}
                                                onDelete={(item) => setDeleteTarget(item)}
                                            />
                                        ) : null}
                                    </>
                                )}

                                {tab === 'catalog' && (
                                    <EventCatalogTab
                                        events={catalogQuery.data?.events ?? []}
                                        loading={catalogQuery.isPending && !catalogQuery.isPaused}
                                        error={catalogFailed}
                                        onRetry={() => void catalogQuery.refetch()}
                                    />
                                )}

                                {tab === 'developer' && <DeveloperNotesTab />}
                            </div>
                        </div>
                    </div>
                </main>
            </div>

            <CreateWebhookDialog
                open={createOpen}
                onClose={() => setCreateOpen(false)}
                onCreatedSecret={(secret) => setOneTimeSecret(secret)}
            />

            <WebhookEditDrawer
                item={editing}
                events={catalogQuery.data?.events ?? []}
                onClose={() => setEditing(null)}
            />

            <WebhookDeliveryDrawer item={deliveryTarget} onClose={() => setDeliveryTarget(null)} />

            <DangerConfirmDialog
                open={Boolean(deleteTarget)}
                title={copy.DELETE_CONFIRM_TITLE}
                description={copy.DELETE_CONFIRM_DESC}
                confirmText="删除"
                loading={deleteMutation.isPending}
                onOpenChange={(open) => { if (!open) setDeleteTarget(null); }}
                onConfirm={async () => {
                    if (!deleteTarget) return;
                    await runAction('删除', () => deleteMutation.mutateAsync(deleteTarget.id), '已删除');
                    setDeleteTarget(null);
                }}
            />

            {/* 一次性密钥：关掉就再也取不回来，所以必须用弹窗强提示，不能只发个 toast。 */}
            <Dialog open={Boolean(oneTimeSecret)} onOpenChange={(open) => { if (!open) setOneTimeSecret(null); }}>
                <Dialog.Content title="签名密钥（仅展示一次）" type="md" withCloseButton>
                    <Dialog.Body className="flex flex-col gap-3">
                        <Alert type="warning" title="请立即保存">
                            关闭此窗口后将无法再次查看完整密钥，页面仅显示末 4 位。
                        </Alert>
                        <pre className="m-0 overflow-auto rounded-[8px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4 text-[12px]">{oneTimeSecret}</pre>
                        <p className="m-0 text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            该密钥用于校验消息来源，校验方式见「开发者说明」。
                        </p>
                    </Dialog.Body>
                    <Dialog.Footer className="!flex !justify-end">
                        <Button type="primary" size="sm" onClick={() => setOneTimeSecret(null)}>已保存</Button>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>
        </div>
    );
}
