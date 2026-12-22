import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import dayjs from 'dayjs';
import { Button, showNotification } from '@gate/gate-ui';
import { DataTable, Dialog, Pagination, createDataTableColumn } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { fetchSkillCoverageDetails, type MetricsFilter } from '@/api/metricsApi';
import { collectDrilldownPages } from './metricsDrilldownExport';
import { coverageStageLabel, createSkillCoverageWorkbook, type CoverageScope, type SkillCoverageDetail } from './skillCoverageDetails';

const columns = [
    createDataTableColumn<SkillCoverageDetail>({ accessorKey: 'taskTitle', header: '交付型任务', width: 240, cell: ({ row }) => row.original.taskTitle || row.original.workItemId }),
    createDataTableColumn<SkillCoverageDetail>({ id: 'requirement', header: '需求', width: 250, cell: ({ row }) => <a href={row.original.requirementUrl} target="_blank" rel="noopener noreferrer">{row.original.requirementNo} {row.original.requirementTitle || row.original.requirementId}</a> }),
    createDataTableColumn<SkillCoverageDetail>({ accessorKey: 'nodeCode', header: '节点', width: 130, cell: ({ row }) => coverageStageLabel(row.original.nodeCode) }),
    createDataTableColumn<SkillCoverageDetail>({ accessorKey: 'covered', header: '覆盖状态', width: 100, cell: ({ row }) => row.original.covered ? '已覆盖' : '未覆盖' }),
    createDataTableColumn<SkillCoverageDetail>({ accessorKey: 'runs', header: '执行次数', width: 90 }),
    createDataTableColumn<SkillCoverageDetail>({ accessorKey: 'completedAt', header: '需求完成时间', width: 160, meta: { align: 'right' }, cell: ({ row }) => dayjs(row.original.completedAt).format('YYYY-MM-DD HH:mm') }),
];

export function SkillCoverageDrilldownDialog({ filter, onClose }: { filter: MetricsFilter; onClose: () => void }) {
    const [scope, setScope] = useState<CoverageScope>('all');
    const [page, setPage] = useState(1);
    const [exporting, setExporting] = useState(false);
    const { data, isFetching, isError, refetch } = useQuery({
        queryKey: ['metrics-skill-coverage-details', filter, scope, page],
        queryFn: () => fetchSkillCoverageDetails(filter, scope, { limit: 10, offset: (page - 1) * 10 }),
        retry: false,
    });
    async function exportAll() {
        setExporting(true);
        try {
            const items = await collectDrilldownPages(paging => fetchSkillCoverageDetails(filter, scope, paging));
            const blob = await createSkillCoverageWorkbook(items);
            const url = URL.createObjectURL(blob);
            const anchor = document.createElement('a');
            anchor.href = url;
            anchor.download = `Skill-Agent覆盖-${scope}-${dayjs().format('YYYYMMDD-HHmm')}.xlsx`;
            anchor.click();
            window.setTimeout(() => URL.revokeObjectURL(url), 0);
            showNotification({ type: 'success', message: `已导出 ${items.length} 条明细` });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '导出失败，请重试' });
        } finally { setExporting(false); }
    }
    return <Dialog open onOpenChange={open => { if (!open) onClose(); }}>
        <Dialog.Content title="整体 Skill / Agent 覆盖明细" type="lg" withCloseButton styles={{ content: { width: 'min(1240px, calc(100vw - 32px))', maxWidth: 'min(1240px, calc(100vw - 32px))' } }}>
            <Dialog.Body>
                <p className="text-[12px] text-[var(--color-text-text-secondary)]">仅统计已完成需求中四类节点下的交付型任务，按任务去重。有执行及有效 DRAFT / FINAL 产物回写计为已覆盖；执行过但无有效回写仍为未覆盖。</p>
                <div className="mb-4 flex items-center justify-between gap-4">
                    <div className="flex gap-2">{([['all', '全部（分母）'], ['covered', '已覆盖（分子）'], ['uncovered', '未覆盖']] as const).map(([value, label]) => <Button key={value} size="sm" type={scope === value ? 'primary' : 'secondary'} onClick={() => { setScope(value); setPage(1); }}>{label}</Button>)}</div>
                    <Button size="sm" type="secondary" loading={exporting} disabled={!data?.total || isFetching || isError} onClick={() => void exportAll()}>导出 Excel（全部明细）</Button>
                </div>
                {isError ? <div role="alert">明细加载失败，请重试。<Button size="sm" onClick={() => void refetch()}>重新加载</Button></div> : <DataTable data={data?.items ?? []} columns={columns} getRowId={row => row.workItemId} loading={isFetching} loadingVariant="skeleton" empty={<EmptyState />} bordered={false} minTableWidth={970} maxBodyHeight="50vh" />}
                {!!data?.total && <div className="pt-4"><Pagination total={data.total} current={page} pageSize={10} showTotal={total => `共 ${total} 条任务`} showQuickJumper hideOnSinglePage onChange={setPage} /></div>}
            </Dialog.Body>
        </Dialog.Content>
    </Dialog>;
}
