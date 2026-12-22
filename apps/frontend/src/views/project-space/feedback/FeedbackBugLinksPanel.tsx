import { useState } from 'react';
import { Link } from 'react-router-dom';
import { Plus } from 'lucide-react';
import type { FeedbackDetail, FeedbackLink } from '@/api/feedbackApi';
import { resolveBugStatusLabel } from '@/types/bug';
import { BUG_STATUS_LABELS } from '@/components/advanced-entity/entityListTagModel';
import { MANAGEMENT_DATA_TABLE_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { DataTable } from '@/ui/data-table/DataTable';
import type { DataTableColumnDef } from '@/ui/data-table/dataTable.types';
import { EmptyState } from '@/ui/EmptyState';
import { Tag } from '@/ui/Tag';
import { CollapsibleSectionBody } from '@/ui/CollapsibleSectionBody';
import { RequirementDetailV5Section } from '@/views/requirement-lifecycle/RequirementDetailV5Layout';
import { RequirementDeleteIcon } from '@/views/requirement-lifecycle/RequirementDeleteIcon';
import { RequirementSectionActionButton } from '@/views/requirement-lifecycle/RequirementSectionActionButton';

export function FeedbackBugLinksPanel({ detail, disabled, canEdit, onAssociate, onRemove }: {
    detail: FeedbackDetail; disabled: boolean; canEdit: boolean;
    onAssociate: () => void; onRemove: (link: FeedbackLink) => void;
}) {
    const [collapsed, setCollapsed] = useState(false);
    const links = detail.links.filter((link) => link.targetType === 'bug');
    const columns: DataTableColumnDef<FeedbackLink>[] = [
        { id: 'number', header: '编号', cell: ({ row }) => <span className="block truncate text-xs text-[var(--color-text-text-secondary)]">{row.original.canOpen ? row.original.number || '-' : '-'}</span>, meta: { width: 88, nowrap: true } },
        { id: 'title', header: '标题', cell: ({ row }) => row.original.canOpen ? <Link className="block min-w-0 truncate text-[var(--color-text-text-primary)] no-underline" aria-label={`${row.original.number ?? ''} ${row.original.title ?? ''}`.trim()} title={row.original.title} to={`/project-space/bugs/${encodeURIComponent(row.original.targetId)}?spaceId=${encodeURIComponent(detail.spaceId)}`}>{row.original.title}</Link> : <span>暂无访问权限</span>, meta: { ellipsis: true } },
        { id: 'status', header: '状态', cell: ({ row }) => {
            if (!row.original.canOpen || !row.original.status) return <span>-</span>;
            const label = resolveBugStatusLabel(row.original.status);
            return <Tag variant="status" tone={Object.values(BUG_STATUS_LABELS).find((item) => item.label === label)?.tone ?? 'muted'}>{label}</Tag>;
        }, meta: { width: 96, nowrap: true } },
        { id: 'actions', header: '操作', cell: ({ row }) => canEdit && row.original.canOpen ? <RequirementSectionActionButton title={`解除关联 Bug ${row.original.number ?? ''}`.trim()} disabled={disabled} onClick={() => onRemove(row.original)}><RequirementDeleteIcon size={14} /></RequirementSectionActionButton> : null, meta: { width: 56, align: 'right', headerAlign: 'right', nowrap: true, stopRowClick: true } },
    ];
    return <RequirementDetailV5Section title="BUG" collapsed={collapsed} collapseLabel="BUG" onToggleCollapse={() => setCollapsed((value) => !value)} actions={canEdit ? <RequirementSectionActionButton title="关联 Bug" disabled={disabled} onClick={() => { setCollapsed(false); onAssociate(); }}><Plus size={14} /></RequirementSectionActionButton> : null}>
        <CollapsibleSectionBody collapsed={collapsed}>
            <DataTable data={links} columns={columns} getRowId={(link) => link.id} empty={<EmptyState variant="compact" label="暂无关联 BUG" className="h-8 px-2" />} stickyHeader={false} bordered={false} surface={false} className="w-full !overflow-visible !rounded-none !border-0" tableClassName={MANAGEMENT_DATA_TABLE_CLASS_NAME} />
        </CollapsibleSectionBody>
    </RequirementDetailV5Section>;
}
