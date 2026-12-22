import { CollapsibleSectionBody } from '@/ui/CollapsibleSectionBody';
import { useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { PlusOutlined } from '@ant-design/icons';
import { Alert as GateAlert, Button as GateButton, Input as GateInput, showNotification } from '@gate/gate-ui';
import { Table } from 'antd';
import { Eye, Link2, Unlink } from 'lucide-react';
import type { ColumnsType } from 'antd/es/table';
import {
    associateTranslationOrder,
    fetchRequirementTranslationOrders,
    unlinkTranslationOrder,
    type TranslationOrderItem,
} from '@/api/translationOrderApi';
import type { Requirement } from '@/types/requirementWorkflow';
import { DangerConfirmDialog, Dialog, Pagination, SectionLoading } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { getErrorMessage, showErrorToast } from '@/utils/errorToast';
import { RequirementDetailV5Section } from './RequirementDetailV5Layout';
import { RequirementSectionActionButton } from './RequirementSectionActionButton';
import { isRequirementTerminated } from './requirementLifecycle';
import {
    buildTransflowCreateUrl,
    DEFAULT_TRANSFLOW_CREATE_PAGE_URL,
    isSafeExternalHttpUrl,
    resolveTranslationOrderId,
    resolveTransflowIntegrationReadiness,
} from './translationOrderModel';

const TRANSLATION_PAGE_SIZE = 20;

const TRANSLATION_PREVIEW_ORDERS: TranslationOrderItem[] = [
    {
        translationOrderId: 'preview-zh-en',
        taskName: 'Codrive对接翻译平台',
        taskType: { code: 'ZH_EN', label: '中译英' },
        status: { code: 'MCM_UNCLAIMED', label: 'MCM待认领', group: 'IN_PROGRESS' },
        mcmOwner: null,
        detailUrl: 'https://preview.invalid/translation-orders/preview-zh-en',
        createdAt: '2026-08-20T10:16:00+08:00',
        canUnlink: true,
        associationState: 'LINKED_CURRENT',
    },
    {
        translationOrderId: 'preview-en-copy',
        taskName: 'Codrive对接翻译平台',
        taskType: { code: 'EN_COPY', label: '英译文' },
        status: { code: 'TERMS_PENDING', label: '词条待添加', group: 'PENDING' },
        mcmOwner: null,
        detailUrl: 'https://preview.invalid/translation-orders/preview-en-copy',
        createdAt: '2026-08-20T10:15:00+08:00',
        canUnlink: true,
        associationState: 'LINKED_CURRENT',
    },
];

const TRANSFLOW_CREATE_PAGE_URL = (
    import.meta.env.VITE_TRANSFLOW_CREATE_PAGE_URL || DEFAULT_TRANSFLOW_CREATE_PAGE_URL
).trim();
const TRANSFLOW_SOURCE_CODE = (import.meta.env.VITE_TRANSFLOW_SOURCE_CODE || '10').trim();
const TRANSFLOW_READINESS = resolveTransflowIntegrationReadiness({
    createPageUrl: TRANSFLOW_CREATE_PAGE_URL,
    sourceCode: TRANSFLOW_SOURCE_CODE,
});

function TranslationOwner({ order }: { order: TranslationOrderItem }) {
    if (order.mcmOwner?.name) return <span>{order.mcmOwner.name}</span>;
    return <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">—（待认领）</span>;
}

function openSafeExternalUrl(url: string) {
    if (!isSafeExternalHttpUrl(url)) {
        showNotification({ type: 'error', message: '翻译单地址无效，请联系管理员' });
        return;
    }
    window.open(url, '_blank', 'noopener,noreferrer');
}

interface RequirementTranslationPanelV5Props {
    req: Requirement;
    embeddedPreview?: boolean;
    previewMode?: boolean;
}

export function RequirementTranslationPanelV5({
    req,
    embeddedPreview,
    previewMode = false,
}: RequirementTranslationPanelV5Props) {
    const queryClient = useQueryClient();
    const [collapsed, setCollapsed] = useState(false);
    const [page, setPage] = useState(1);
    const [associateOpen, setAssociateOpen] = useState(false);
    const [associationRef, setAssociationRef] = useState('');
    const [unlinkTarget, setUnlinkTarget] = useState<TranslationOrderItem | null>(null);
    const readOnly = isRequirementTerminated(req) && !previewMode;
    const listQueryKey = ['requirement', req.id, 'translation-orders', { page, pageSize: TRANSLATION_PAGE_SIZE }] as const;
    const normalizedAssociationRef = associationRef.trim();
    const normalizedAssociationId = resolveTranslationOrderId(associationRef);

    useEffect(() => {
        setPage(1);
        setAssociateOpen(false);
        setAssociationRef('');
        setUnlinkTarget(null);
    }, [req.id]);

    const linkedOrdersQuery = useQuery({
        queryKey: listQueryKey,
        queryFn: () => fetchRequirementTranslationOrders(req.id, {
            page,
            pageSize: TRANSLATION_PAGE_SIZE,
        }),
        enabled: !previewMode && TRANSFLOW_READINESS.apiReady && Boolean(req.id) && !collapsed,
        staleTime: 10_000,
        refetchOnWindowFocus: 'always',
    });

    useEffect(() => {
        const totalPages = linkedOrdersQuery.data?.pagination.totalPages;
        if (totalPages == null) return;
        const lastPage = Math.max(1, totalPages);
        if (page > lastPage) setPage(lastPage);
    }, [linkedOrdersQuery.data?.pagination.totalPages, page]);

    const associateMutation = useMutation({
        mutationFn: (translationOrderId: string) => associateTranslationOrder(req.id, translationOrderId),
        onSuccess: async () => {
            await queryClient.invalidateQueries({ queryKey: ['requirement', req.id, 'translation-orders'] });
            showNotification({ type: 'success', message: '翻译单关联成功' });
            setAssociateOpen(false);
            setAssociationRef('');
        },
        onError: (error) => showErrorToast(error, '关联翻译单失败，请重试'),
    });

    const unlinkMutation = useMutation({
        mutationFn: (orderId: string) => unlinkTranslationOrder(req.id, orderId),
        onSuccess: async () => {
            await queryClient.invalidateQueries({ queryKey: ['requirement', req.id, 'translation-orders'] });
            showNotification({ type: 'success', message: '已取消关联' });
            setUnlinkTarget(null);
        },
        onError: (error) => showErrorToast(error, '取消关联失败，请重试'),
    });

    const handleCreate = () => {
        if (previewMode) {
            showNotification({ type: 'information', message: '当前为 UI 预览模式，暂不跳转 Transflow' });
            return;
        }
        if (!TRANSFLOW_READINESS.createReady) {
            showNotification({ type: 'information', message: '翻译平台创建入口待接口联调后启用' });
            return;
        }
        try {
            const createUrl = buildTransflowCreateUrl({
                createPageUrl: TRANSFLOW_CREATE_PAGE_URL,
                requirementUrl: window.location.href,
                sourceCode: TRANSFLOW_SOURCE_CODE,
            });
            window.open(createUrl, '_blank', 'noopener,noreferrer');
        } catch {
            showNotification({ type: 'error', message: '翻译平台创建页配置无效，请联系管理员' });
        }
    };

    const handleView = (order: TranslationOrderItem) => {
        if (previewMode) {
            showNotification({ type: 'information', message: `当前为 UI 预览模式：${order.taskName}` });
            return;
        }
        openSafeExternalUrl(order.detailUrl);
    };

    const handleAssociate = () => {
        if (!normalizedAssociationId) return;
        if (previewMode) {
            showNotification({ type: 'success', message: '预览操作完成，未产生真实关联' });
            setAssociateOpen(false);
            setAssociationRef('');
            return;
        }
        associateMutation.mutate(normalizedAssociationId);
    };

    const linkedColumns = useMemo<ColumnsType<TranslationOrderItem>>(() => [
        {
            title: '任务名称',
            dataIndex: 'taskName',
            key: 'taskName',
            width: 260,
            ellipsis: true,
            render: (value: string, order) => (
                <button
                    type="button"
                    className="block w-full cursor-pointer truncate border-0 bg-transparent p-0 text-left font-medium text-[var(--app-text)] hover:text-[var(--color-link-default)]"
                    onClick={() => handleView(order)}
                >
                    {value || '未命名翻译单'}
                </button>
            ),
        },
        {
            title: '翻译单类型',
            key: 'taskType',
            width: 130,
            render: (_, order) => <span className="text-[var(--app-text)]">{order.taskType.label || '—'}</span>,
        },
        {
            title: '状态',
            key: 'status',
            width: 130,
            render: (_, order) => <span className="text-[var(--app-text)]">{order.status.label || '—'}</span>,
        },
        {
            title: 'MCM 负责人',
            key: 'mcmOwner',
            width: 150,
            render: (_, order) => <TranslationOwner order={order} />,
        },
        {
            title: '操作',
            key: 'actions',
            width: 88,
            render: (_, order) => (
                <div className="flex h-full items-center gap-2">
                    <RequirementSectionActionButton title="查看翻译单" onClick={() => handleView(order)}>
                        <Eye aria-hidden />
                    </RequirementSectionActionButton>
                    {!readOnly ? (
                        <RequirementSectionActionButton
                            title={order.canUnlink === false ? order.unlinkDisabledReason || '当前翻译单不可取消关联' : '取消关联'}
                            disabled={order.canUnlink === false}
                            onClick={() => setUnlinkTarget(order)}
                        >
                            <Unlink aria-hidden />
                        </RequirementSectionActionButton>
                    ) : null}
                </div>
            ),
        },
    ], [previewMode, readOnly]);

    const linkedOrders = previewMode ? TRANSLATION_PREVIEW_ORDERS : (linkedOrdersQuery.data?.items ?? []);
    const linkedTotal = previewMode
        ? TRANSLATION_PREVIEW_ORDERS.length
        : linkedOrdersQuery.data?.pagination.totalItems ?? 0;
    const closeAssociateDialog = () => {
        if (associateMutation.isPending) return;
        setAssociateOpen(false);
        setAssociationRef('');
    };

    return (
        <RequirementDetailV5Section
            title="翻译单"
            contentGapClassName="gap-3"
            collapsed={collapsed}
            onToggleCollapse={() => setCollapsed((value) => !value)}
            collapseLabel="翻译单"
            actions={!readOnly ? (
                <>
                    <RequirementSectionActionButton
                        title={!previewMode && !TRANSFLOW_READINESS.createReady ? '创建入口待接口联调' : '创建'}
                        disabled={!previewMode && !TRANSFLOW_READINESS.createReady}
                        onClick={handleCreate}
                    >
                        <PlusOutlined />
                    </RequirementSectionActionButton>
                    <RequirementSectionActionButton
                        title={!previewMode && !TRANSFLOW_READINESS.apiReady ? '关联接口待联调' : '关联'}
                        disabled={!previewMode && !TRANSFLOW_READINESS.apiReady}
                        onClick={() => setAssociateOpen(true)}
                    >
                        <Link2 aria-hidden />
                    </RequirementSectionActionButton>
                </>
            ) : null}
        >
            <CollapsibleSectionBody collapsed={collapsed} gapClassName="pt-3">
                <div className="mx-[11px] flex min-w-0 flex-col gap-3">
                    {!previewMode && !TRANSFLOW_READINESS.apiReady ? (
                        <GateAlert type="info">
                            翻译清单接口已预留，等待最新接口文档后联调启用。
                        </GateAlert>
                    ) : !linkedOrdersQuery.isError && !linkedOrdersQuery.isLoading && linkedOrders.length > 0 ? (
                        <p className="m-0 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                            共 {linkedTotal} 个翻译单 · 按创建时间降序
                        </p>
                    ) : null}

                    {!previewMode && !TRANSFLOW_READINESS.apiReady ? null : !previewMode && linkedOrdersQuery.isError ? (
                        <GateAlert type="error">
                            <div className="flex items-center justify-between gap-4">
                                <span>{getErrorMessage(linkedOrdersQuery.error, '翻译单加载失败，请稍后重试')}</span>
                                <GateButton type="text" size="xxs" px={0} onClick={() => void linkedOrdersQuery.refetch()}>重试</GateButton>
                            </div>
                        </GateAlert>
                    ) : !previewMode && linkedOrdersQuery.isLoading ? (
                        <SectionLoading />
                    ) : linkedOrders.length === 0 ? (
                        <EmptyState variant="compact" label="暂无关联翻译单" className="h-8 px-2" />
                    ) : (
                        <div className="requirement-translation-table overflow-hidden rounded-xl border border-solid border-[var(--app-border)] bg-[var(--app-surface)]">
                            <Table<TranslationOrderItem>
                                size="small"
                                rowKey="translationOrderId"
                                columns={linkedColumns}
                                dataSource={linkedOrders}
                                loading={!previewMode && linkedOrdersQuery.isFetching}
                                pagination={false}
                                scroll={{ x: 850 }}
                                className="[&_.ant-table]:!bg-transparent [&_.ant-table-thead>tr>th]:!bg-[var(--app-surface-alt)] [&_.ant-table-thead>tr>th]:!text-[12px] [&_.ant-table-tbody>tr>td]:!border-[var(--app-border)]"
                            />
                            <Pagination
                                current={page}
                                pageSize={TRANSLATION_PAGE_SIZE}
                                total={linkedTotal}
                                className="justify-end border-t border-solid border-[var(--app-border)] px-4 py-3"
                                onChange={(nextPage) => setPage(nextPage)}
                            />
                        </div>
                    )}
                </div>
            </CollapsibleSectionBody>

            <Dialog
                open={associateOpen}
                onOpenChange={(open) => {
                    if (open) setAssociateOpen(true);
                    else closeAssociateDialog();
                }}
            >
                <Dialog.Content
                    type="sm"
                    title="关联已有翻译单"
                    withCloseButton
                    closeOnClickOutside={!associateMutation.isPending}
                    closeOnEscape={!associateMutation.isPending}
                    zIndex={embeddedPreview ? 1100 : undefined}
                >
                    <Dialog.Body className="flex min-w-0 flex-col gap-2">
                        <GateInput
                            type="primary"
                            size="md"
                            value={associationRef}
                            maxLength={500}
                            placeholder="请输入 Transflow Task ID 或详情链接"
                            disabled={associateMutation.isPending}
                            onChange={(event) => setAssociationRef(event.currentTarget.value)}
                            onKeyDown={(event) => {
                                if (event.key === 'Enter' && normalizedAssociationId && !associateMutation.isPending) {
                                    handleAssociate();
                                }
                            }}
                        />
                        <p className="m-0 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                            {normalizedAssociationRef && !normalizedAssociationId
                                ? '无法从该链接识别 Task ID，请检查后重试'
                                : '支持 Task ID，或包含 taskId 参数的 Transflow 详情页完整 URL'}
                        </p>
                    </Dialog.Body>
                    <Dialog.Footer className="flex justify-end gap-3">
                        <GateButton type="secondary" size="md" disabled={associateMutation.isPending} onClick={closeAssociateDialog}>
                            取消
                        </GateButton>
                        <GateButton
                            type="primary"
                            size="md"
                            disabled={!normalizedAssociationId}
                            loading={associateMutation.isPending}
                            onClick={handleAssociate}
                        >
                            确定
                        </GateButton>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>

            <DangerConfirmDialog
                open={unlinkTarget !== null}
                onOpenChange={(open) => {
                    if (!open && !unlinkMutation.isPending) setUnlinkTarget(null);
                }}
                title="确认取消关联"
                description="取消关联后，翻译单仍保留在 Transflow，Codrive 将不再展示该翻译单。"
                confirmText="取消关联"
                cancelText="返回"
                loading={unlinkMutation.isPending}
                onConfirm={() => {
                    if (!unlinkTarget) return;
                    if (previewMode) {
                        showNotification({ type: 'success', message: '预览操作完成，未取消真实关联' });
                        setUnlinkTarget(null);
                        return;
                    }
                    unlinkMutation.mutate(unlinkTarget.translationOrderId);
                }}
                zIndex={embeddedPreview ? 1100 : undefined}
            />
        </RequirementDetailV5Section>
    );
}
