import { useEffect, useMemo, useState } from 'react';
import dayjs from 'dayjs';
import { IconDownload as Download, IconExternalLink as ExternalLink } from '@/ui/icons';
import { Button, showNotification } from '@gate/gate-ui';

import {
    fetchAllQualityReviewDetails,
    useQualityReviewDetailsQuery,
    type MetricsFilter,
    type QualityReviewDetailItem,
    type QualityReviewDrilldownMetric,
} from '@/api/metricsApi';
import { DataTable, Dialog, Pagination, createDataTableColumn, type DataTableColumnDef } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { createQualityReviewWorkbook, qualityReviewActionLabel, qualityReviewRejectionReason } from './qualityReviewExport';

const PAGE_SIZE = 10;

export interface QualityReviewDrilldownTarget {
    metric: QualityReviewDrilldownMetric;
    title: string;
    itemType?: string;
}

function formatDateTime(value?: string) {
    if (!value) return '-';
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format('YYYY-MM-DD HH:mm') : value;
}

export function QualityReviewDrilldownDialog({
    target,
    filter,
    onClose,
}: {
    target: QualityReviewDrilldownTarget | null;
    filter: MetricsFilter;
    onClose: () => void;
}) {
    const [page, setPage] = useState(1);
    const [isExporting, setIsExporting] = useState(false);
    useEffect(() => setPage(1), [target?.metric, target?.itemType, filter]);

    const metric = target?.metric ?? 'duration';
    const { data, isFetching, isError } = useQualityReviewDetailsQuery(
        metric,
        target?.itemType,
        filter,
        { enabled: !!target },
        { limit: PAGE_SIZE, offset: (page - 1) * PAGE_SIZE },
    );

    const columns = useMemo<DataTableColumnDef<QualityReviewDetailItem>[]>(() => {
        const requirementColumn = createDataTableColumn<QualityReviewDetailItem>({
            id: 'requirement',
            header: '需求',
            width: 250,
            cell: ({ row }) => {
                const item = row.original;
                return (
                    <div className="min-w-0">
                        <a
                            href={item.requirementUrl}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="inline-flex max-w-full items-center gap-1 text-[var(--app-accent)] hover:underline"
                            title={item.requirementTitle || item.requirementId}
                        >
                            <span className="truncate">{item.requirementTitle || item.requirementId}</span>
                            <ExternalLink size={12} className="shrink-0" aria-hidden="true" />
                        </a>
                        <div className="mt-0.5 text-[11px] text-[var(--app-text-muted)]">{item.requirementNo || item.requirementId}</div>
                    </div>
                );
            },
        });

        if (metric === 'duration') {
            return [
                requirementColumn,
                createDataTableColumn<QualityReviewDetailItem>({
                    accessorKey: 'durationHours', header: '审查耗时', width: 110,
                    cell: ({ row }) => <span className="tabular-nums">{(row.original.durationHours ?? 0).toFixed(2)} 小时</span>,
                }),
                createDataTableColumn<QualityReviewDetailItem>({ accessorKey: 'startedAt', header: '开始时间', width: 150, cell: ({ row }) => formatDateTime(row.original.startedAt) }),
                createDataTableColumn<QualityReviewDetailItem>({ accessorKey: 'completedAt', header: '完成时间', width: 150, cell: ({ row }) => formatDateTime(row.original.completedAt) }),
                createDataTableColumn<QualityReviewDetailItem>({ accessorKey: 'reviewWorkItemId', header: '审查工作项 ID', width: 220 }),
            ];
        }

        return [
            requirementColumn,
            createDataTableColumn<QualityReviewDetailItem>({
                id: 'finding', header: '检查项 / 建议', width: 320,
                cell: ({ row }) => (
                    <div className="min-w-0">
                        <div className="font-medium text-[var(--app-text)]">{row.original.findingTitle || '-'}</div>
                        <div className="mt-1 whitespace-normal text-[12px] text-[var(--app-text-muted)]">{row.original.suggestion || '未提供修改建议'}</div>
                    </div>
                ),
            }),
            createDataTableColumn<QualityReviewDetailItem>({ accessorKey: 'itemLabel', header: '类型', width: 110 }),
            createDataTableColumn<QualityReviewDetailItem>({ accessorKey: 'severity', header: '严重级别', width: 90, cell: ({ row }) => row.original.severity || '-' }),
            createDataTableColumn<QualityReviewDetailItem>({
                id: 'adoption', header: '采纳判定', width: 150,
                cell: ({ row }) => (
                    <span className={row.original.adopted ? 'text-[var(--app-success)]' : 'text-[var(--app-text-muted)]'}>
                        {qualityReviewActionLabel(row.original)}
                    </span>
                ),
            }),
            createDataTableColumn<QualityReviewDetailItem>({
                id: 'rejectionReason', header: '不采纳理由', width: 220,
                cell: ({ row }) => <span className="whitespace-normal text-[var(--app-text-muted)]">{qualityReviewRejectionReason(row.original) || '-'}</span>,
            }),
            createDataTableColumn<QualityReviewDetailItem>({ accessorKey: 'roundNo', header: '轮次', width: 70, cell: ({ row }) => row.original.roundNo ? `第 ${row.original.roundNo} 轮` : '-' }),
            createDataTableColumn<QualityReviewDetailItem>({ accessorKey: 'roundCreatedAt', header: '审查时间', width: 150, cell: ({ row }) => formatDateTime(row.original.roundCreatedAt) }),
        ];
    }, [metric]);

    const total = data?.total ?? 0;
    const safePage = Math.min(page, Math.max(1, Math.ceil(total / PAGE_SIZE)));

    const handleExport = async () => {
        if (!target || isExporting) return;
        setIsExporting(true);
        try {
            const items = await fetchAllQualityReviewDetails(metric, target.itemType, filter);
            const blob = await createQualityReviewWorkbook(items, metric);
            const href = URL.createObjectURL(blob);
            const anchor = document.createElement('a');
            anchor.href = href;
            anchor.download = `${target.title}明细-${dayjs().format('YYYYMMDD-HHmm')}.xlsx`;
            anchor.click();
            window.setTimeout(() => URL.revokeObjectURL(href), 0);
            showNotification({ type: 'success', message: `已导出 ${items.length} 条明细` });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '导出失败，请稍后重试' });
        } finally {
            setIsExporting(false);
        }
    };

    return (
        <Dialog open={!!target} onOpenChange={(open) => { if (!open) onClose(); }}>
            <Dialog.Content
                title={`${target?.title ?? ''}明细`}
                type="lg"
                withCloseButton
                styles={{ content: { width: 'min(1240px, calc(100vw - 32px))', maxWidth: 'min(1240px, calc(100vw - 32px))', top: 24 }, body: { padding: 0, display: 'flex', maxHeight: 'calc(100vh - 140px)', minHeight: 0, flexDirection: 'column', overflow: 'hidden' } }}
            >
                <Dialog.Body className="flex min-h-0 flex-1 flex-col px-6 pb-6">
                    <div className="mb-3 flex shrink-0 items-center justify-between gap-4">
                        <div className="text-[12px] text-[var(--app-text-muted)]">
                            {metric === 'duration'
                                ? '与审查耗时汇总使用同一批实际执行过 AI 审查的已完成工作项，自动通过样本已排除，按耗时倒序。'
                                : metric === 'suggestion'
                                  ? '展示全部 AI 建议及其有效、采纳和排除判定，可与汇总分子分母逐条核对。'
                                  : `仅展示计入检查项占比的有效建议${target?.itemType ? `（${target.title}）` : ''}。`}
                        </div>
                        <Button type="secondary" size="xs" leftSection={<Download size={14} />} loading={isExporting} disabled={!total || data?.available === false} onClick={() => void handleExport()}>
                            导出 Excel
                        </Button>
                    </div>
                    {isError ? (
                        <EmptyState className="py-16" label="明细加载失败，请稍后重试" />
                    ) : data?.available === false ? (
                        <EmptyState className="py-16" label="质量审查明细数据源未连接" />
                    ) : (
                        <DataTable<QualityReviewDetailItem>
                            className="min-h-0 flex-1 overflow-hidden rounded-[12px] border border-solid border-[var(--app-border)]"
                            bodyClassName="min-h-0 flex-1 overflow-auto"
                            data={data?.items ?? []}
                            columns={columns}
                            getRowId={(row) => `${row.roundId || row.reviewWorkItemId}-${row.findingId || row.requirementId}`}
                            loading={isFetching}
                            empty={<EmptyState label="暂无明细" />}
                            bordered={false}
                            minTableWidth={metric === 'duration' ? 900 : 1320}
                            maxBodyHeight="calc(100vh - 330px)"
                        />
                    )}
                    {data?.available !== false && total > 0 ? (
                        <div className="pt-4">
                            <Pagination total={total} current={safePage} pageSize={PAGE_SIZE} showTotal={(value) => `共 ${value} 条`} showQuickJumper hideOnSinglePage onChange={setPage} />
                        </div>
                    ) : null}
                </Dialog.Body>
            </Dialog.Content>
        </Dialog>
    );
}
