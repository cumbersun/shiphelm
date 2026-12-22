import { Fragment, useMemo, useState, type ReactNode } from 'react';
import { Avatar, Tooltip } from '@gate/gate-ui';
import { useBugEnumsQuery } from '@/api/bugApi';
import { DataTable, type DataTableColumnDef } from '@/ui/data-table';
import { EmptyState } from '@/ui/EmptyState';
import { ListNumberCell } from '@/components/advanced-entity/ListNumberCell';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { RequirementTitleCell } from '@/components/advanced-entity/RequirementTitleCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import { renderBugSeverityValue, renderBugStatusValue } from '@/components/advanced-entity/entityPropertyCells';
import { RequirementPriorityValue, RequirementStatusValue } from '@/views/requirement-lifecycle/RequirementFieldValue';
import { RequirementDetailPreviewDrawer } from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';
import { BugDetailPreviewDrawer } from '@/views/project-space/bugs/BugDetailPreviewDrawer';
import { WorkItemStatusIcon, WORK_ITEM_STATUS_LABELS } from '@/views/requirement-lifecycle/work-item-execution-v5/workItemStatusPresentation';
import { BUG_SEVERITY_LABEL, type BugSeverity } from '@/types/bug';
import type { DetailRow } from './metricData';

const typeNames = { requirement: '需求', task: '任务', bug: 'Bug' } as const;

/** Shared values can truncate their own label inside an icon-and-text layout. */
function DetailValue({ children, fullText }: { children: ReactNode; fullText?: string }) {
    const [tooltip, setTooltip] = useState('');
    return (
        <Tooltip label={tooltip} opened={Boolean(tooltip)} position="top" multiline zIndex={1035}
            classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}>
            <span className="block truncate" onMouseEnter={({ currentTarget }) => {
                const labels = [currentTarget, ...currentTarget.querySelectorAll<HTMLElement>('.truncate')];
                if (labels.some(label => label.scrollWidth > label.clientWidth + 1)) {
                    setTooltip(fullText ?? currentTarget.textContent?.trim() ?? '');
                }
            }} onMouseLeave={() => setTooltip('')}>
                {children}
            </span>
        </Tooltip>
    );
}

export function MetricDetailList({ rows, space }: { rows: DetailRow[]; space?: string }) {
    const [opened, setOpened] = useState<DetailRow | null>(null);
    const type = rows[0]?.type;
    const { data: bugEnums } = useBugEnumsQuery({ enabled: type === 'bug' });
    const severityItems = bugEnums?.severity;
    const columns = useMemo(() => {
        const cols: DataTableColumnDef<DetailRow>[] = [];
        function col(id: string, header: string, width: number, render: (r: DetailRow) => ReactNode) {
            cols.push({ id, header, meta: { width, nowrap: true }, cell: ({ row }) => {
                const value = render(row.original);
                if (id === 'code' || id === 'date' || (id === 'title' && row.original.href)) return value;
                return <DetailValue fullText={id === 'members' ? row.original.members?.map(person => person.label).join('、') : undefined}>{value}</DetailValue>;
            } });
        }
        const entity = type ? typeNames[type] : '需求';
        col('code', '编号', 120, r => <ListNumberCell value={r.code} entityLabel={entity} />);
        col('title', entity === 'Bug' ? 'Bug 名称' : entity + '名称', 260, r => !r.href ? r.title : type === 'requirement'
            ? <RequirementTitleCell title={r.title} href={r.href} tooltipZIndex={1035} />
            : <ListTitleCell title={r.title} href={r.href} tooltipZIndex={1035} entityLabel={entity} />);
        col('status', '状态', 100, r => type === 'bug' ? renderBugStatusValue(r.status || '')
            : type === 'task' ? <span className="inline-flex max-w-full items-center gap-1 align-middle"><WorkItemStatusIcon status={r.status || ''} /><span className="truncate">{WORK_ITEM_STATUS_LABELS[r.status || ''] || r.state}</span></span>
            : <RequirementStatusValue status={r.status || r.state} label={r.state} />);
        if (type === 'requirement') {
            col('priority', '优先级', 84, r => {
                const p = r.priority?.toUpperCase();
                return p === 'P0' || p === 'P1' || p === 'P2' || p === 'P3' ? <RequirementPriorityValue priority={p} /> : p || '—';
            });
            col('phase', '当前阶段', 140, r => r.phase || '—');
            if (rows.some(r => r.note && r.note !== r.phase)) col('metric', '指标明细', 176, r => r.note || '—');
        }
        if (type === 'bug') {
            col('severity', '严重度', 96, r => {
                const severity = r.severity || '';
                const configuredLabel = severityItems?.find(item => item.key === severity)?.cnValue;
                return renderBugSeverityValue(severity, configuredLabel || BUG_SEVERITY_LABEL[severity as BugSeverity]);
            });
            col('phase', '发现阶段', 110, r => r.phase || '—');
        }
        if (type === 'task' || type === 'bug') {
            col('members', '经办人', 160, r => r.members?.length
                ? r.members.map(person => <Fragment key={person.userId}>
                    <span className="mr-1 inline-flex align-middle">
                        <Avatar size={16} src={person.avatarUrl || undefined} name={person.label} rounded autoContrast alt="" />
                    </span>
                    <span className="mr-2">{person.label}</span>
                </Fragment>)
                : '无经办人');
        }
        if ((type === 'task' || type === 'bug') && rows.some(r => r.note)) col('metric', '指标明细', 180, r => r.note || '—');
        if (type === 'task') col('requirement', '所属需求', 200, r => r.requirementTitle || '—');
        if (type) col('date', type === 'task' ? '截止日期' : '创建日期', 134, r => <RequirementListTimeCell value={r.date} enhanced />);
        return cols;
    }, [rows, type, severityItems]);
    return <>
        <DataTable data={rows} columns={columns} getRowId={r => r.rowKey ?? r.id} empty={<EmptyState />}
            surface={false} bordered={false} stickyHeader hoverable
            minTableWidth={columns.reduce((w, c) => w + Number(c.meta?.width ?? 100), 0)}
            className="metric-detail-table" bodyClassName="!min-h-0 !flex-1 !overflow-auto"
            rowClassName={type ? 'cursor-pointer' : undefined}
            onRowClick={type ? ({row}) => setOpened(row.original) : undefined} />
        {opened?.type === 'bug' && <BugDetailPreviewDrawer open bugId={opened.id} spaceId={space} zIndex={1040}
            onOpenChange={open => { if (!open) setOpened(null); }} />}
        {(opened?.type === 'task' || opened?.type === 'requirement') && <RequirementDetailPreviewDrawer open
            requirementId={opened.type === 'task' ? opened.requirement : opened.id}
            initialWorkItemId={opened.type === 'task' ? opened.id : undefined}
            returnInitialWorkItemToList={opened.type === 'task'} closeInitialWorkItemOnExit={opened.type === 'task'} syncFullscreenWithUrl={false} zIndex={1040}
            onOpenChange={open => { if (!open) setOpened(null); }} />}
    </>;
}
