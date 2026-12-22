import { ListPersonCell } from '@/components/advanced-entity/ListPeopleCell';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
/**
 * @file src/views/project-space/resource-calendar/viewListColumns.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 资源日历视图列表表格列定义构建（名称列可拖拽调宽、创建者/时间/可见性/操作列），被 ViewListPage.tsx 引用。
 * @owner miquel-fe
 */
import { useMemo, type MouseEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import type { ScheduleView } from '@/api/scheduleCalendarApi';
import { ListRowActions } from '@/ui/ListRowActions';
import { IconPin, IconPencil, IconTrash, IconEye } from '@/ui/icons';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import {
    Tag,
    type DataTableColumnDef,
} from '@/ui';

export function useScheduleViewListColumns({
    listSearch,
    viewNameColumnWidth,
    editLoadingViewId,
    deletePending,
    pinPending,
    pinningViewId,
    onEditView,
    onDeleteView,
    onToggleViewPin,
    onViewNameColumnResizeStart,
}: {
    listSearch: string;
    viewNameColumnWidth: number;
    editLoadingViewId: string | null;
    deletePending: boolean;
    pinPending: boolean;
    pinningViewId?: string;
    onEditView: (view: ScheduleView) => void;
    onDeleteView: (view: ScheduleView) => void;
    onToggleViewPin: (view: ScheduleView) => void;
    onViewNameColumnResizeStart: (event: MouseEvent<HTMLButtonElement>) => void;
}) {
    const navigate = useNavigate();
    return useMemo<DataTableColumnDef<ScheduleView>[]>(() => [
        {
            id: 'name',
            header: () => (
                <div className="relative flex h-[28px] w-full min-w-0 items-center pr-2 select-none">
                    <span className="min-w-0 truncate">视图名称</span>
                    <button
                        type="button"
                        aria-label="拖拽调整视图名称列宽"
                        className="management-column-resize-handle border-0 absolute bottom-0 right-[-4px] top-0 z-10 w-2 cursor-col-resize bg-transparent p-0 after:absolute after:right-[3px] after:top-0 after:h-full after:w-px after:bg-transparent after:transition-colors after:content-[''] hover:after:bg-[var(--color-brand-primary,var(--app-accent))]"
                        onClick={(event) => event.stopPropagation()}
                        onMouseDown={onViewNameColumnResizeStart}
                    />
                </div>
            ),
            accessorKey: 'name',
            enableSorting: false,
            cell: ({ row }) => <ListTitleCell title={row.original.name} entityLabel="日历"
                href={`/project-space/resource-calendar/${encodeURIComponent(row.original.id)}${listSearch ? `?${listSearch}` : ''}`}
                onOpen={() => navigate(`/project-space/resource-calendar/${encodeURIComponent(row.original.id)}${listSearch ? `?${listSearch}` : ''}`)}
                icon={<SidebarMenuItemIcon itemKey="/project-space/resource-calendar" fallback={null} />} />,
            meta: {
                width: viewNameColumnWidth,
                sticky: 'left',
                headerClassName: '!bg-[var(--color-bg-secondary,var(--app-surface-alt))]',
                cellClassName: '!h-[44px] !border-b-0 !bg-[var(--project-space-content-bg)] !py-0',
            },
        },
        {
            id: 'creator',
            header: '创建者',
            accessorKey: 'creatorName',
            enableSorting: false,
            cell: ({ row }) => <ListPersonCell name={row.original.creatorName || (row.original.creatorId ? '未知用户' : undefined)} avatarUrl={row.original.creatorAvatarUrl} />,
            meta: {
                width: 220,
                cellClassName: '!h-[44px] !overflow-hidden !border-b-0 !bg-[var(--project-space-content-bg)] !py-0 text-[var(--color-text-text-primary,var(--app-text))]',
            },
        },
        {
            id: 'createdAt',
            header: '创建时间',
            accessorKey: 'createdAt',
            enableSorting: false,
            cell: ({ row }) => (
                <RequirementListTimeCell value={row.original.createdAt} includeTime enhanced />
            ),
            meta: {
                width: 260,
                cellClassName: '!h-[44px] !border-b-0 !bg-[var(--project-space-content-bg)] !py-0 text-[var(--color-text-text-primary,var(--app-text))]',
            },
        },
        {
            id: 'visibility',
            header: '可见性',
            accessorKey: 'visibility',
            enableSorting: false,
            cell: ({ row }) => (
                <Tag variant="status" tone={row.original.visibility === 'custom' ? 'warning' : 'success'}>
                    {row.original.visibility === 'custom' ? '指定成员' : '空间公开'}
                </Tag>
            ),
            meta: {
                width: 180,
                cellClassName: '!h-[44px] !border-b-0 !bg-[var(--project-space-content-bg)] !py-0',
            },
        },
        {
            id: 'actions',
            header: '操作',
            enableSorting: false,
            cell: ({ row }) => (
                <ListRowActions name={row.original.name} items={[
                    { key: 'open', label: '查看日历', icon: <IconEye size={16} stroke={1.5} aria-hidden />, onClick: () => navigate(`/project-space/resource-calendar/${encodeURIComponent(row.original.id)}${listSearch ? `?${listSearch}` : ''}`) },
                    { key: 'pin', label: row.original.isPinned ? '取消置顶' : '置顶', icon: <IconPin size={16} stroke={1.5} aria-hidden />, disabled: pinPending, onClick: () => onToggleViewPin(row.original) },
                    { key: 'edit', label: editLoadingViewId === row.original.id ? '正在加载…' : '编辑', icon: <IconPencil size={16} stroke={1.5} aria-hidden />, disabled: editLoadingViewId === row.original.id, onClick: () => onEditView(row.original) },
                    { key: 'delete', label: '删除', danger: true, icon: <IconTrash size={16} stroke={1.5} aria-hidden />, disabled: deletePending, onClick: () => onDeleteView(row.original) },
                ]} />
            ),
            meta: {
                width: 64,
                align: 'right',
                headerAlign: 'right',
                sticky: 'right',
                stopRowClick: true,
                cellClassName: '!h-[44px] !overflow-visible !border-b-0 !bg-[var(--project-space-content-bg)] !py-0',
            },
        },
    ], [deletePending, editLoadingViewId, listSearch, navigate, onDeleteView, onEditView, onToggleViewPin, onViewNameColumnResizeStart, pinPending, pinningViewId, viewNameColumnWidth]);
}
