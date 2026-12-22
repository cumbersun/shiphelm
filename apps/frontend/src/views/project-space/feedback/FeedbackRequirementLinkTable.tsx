import { Link } from 'react-router-dom';
import type { FeedbackLink } from '@/api/feedbackApi';
import { MANAGEMENT_DATA_TABLE_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { DataTable } from '@/ui/data-table/DataTable';
import type { DataTableColumnDef } from '@/ui/data-table/dataTable.types';
import { EmptyState } from '@/ui/EmptyState';
import { Tag } from '@/ui/Tag';
import { resolveFeedbackRequirementStatus } from './feedbackRequirementStatus';

export function FeedbackRequirementLinkTable({ links, spaceId }: { links: FeedbackLink[]; spaceId: string }) {
    const columns: DataTableColumnDef<FeedbackLink>[] = [
        { id: 'title', header: '标题', cell: ({ row }) => row.original.canOpen ? <Link className="block min-w-0 truncate text-[var(--color-text-text-primary)] no-underline" aria-label={`${row.original.number ?? ''} ${row.original.title ?? ''}`.trim()} title={row.original.title} to={`/project-space/requirements/${encodeURIComponent(row.original.targetId)}?spaceId=${encodeURIComponent(spaceId)}`}>{row.original.title}</Link> : <span>暂无访问权限</span>, meta: { ellipsis: true } },
        { id: 'status', header: '状态', cell: ({ row }) => {
            if (!row.original.canOpen || !row.original.status) return <span>-</span>;
            const status = resolveFeedbackRequirementStatus(row.original.status);
            return <Tag variant="status" tone={status.tone}>{status.label}</Tag>;
        }, meta: { width: 96, nowrap: true, align: 'right', headerAlign: 'right' } },
    ];
    return <DataTable data={links} columns={columns} getRowId={(link) => link.id} empty={<EmptyState variant="compact" className="h-8 px-2" />} stickyHeader={false} bordered={false} surface={false} className="w-full !overflow-visible !rounded-none !border-0" tableClassName={MANAGEMENT_DATA_TABLE_CLASS_NAME} />;
}
