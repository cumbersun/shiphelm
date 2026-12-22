import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { useMediaQuery } from '@mantine/hooks';
import type { SortingState } from '@tanstack/react-table';
import { Alert, Button } from '@gate/gate-ui';
import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { ListPeopleCell } from '@/components/advanced-entity/ListPeopleCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import { ManagementListPagination } from '@/components/advanced-entity/ManagementListPagination';
import { ManagementTabs, type ManagementTabItem } from '@/components/advanced-entity/ManagementTabs';
import {
    MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
    MANAGEMENT_LIST_CELL_CLASS_NAME,
    MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME,
} from '@/components/advanced-entity/managementListStyles';
import { HubFavoriteIcon } from '@/components/HubFavoriteIcon';
import { HubScopeTag } from '@/components/HubScopeTag';
import { CreateButton, DataTable, SearchInput, type DataTableColumnDef } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';

/**
 * SkillHub / AgentHub / Workflow 共用的列表骨架，结构与单元格对齐需求管理：
 * 第二行视图 Tab + 新建；第三行搜索与筛选靠左；表格 44px 单行、表头固定、首屏骨架、底部总数与分页。
 */

export const HUB_TABS: ManagementTabItem[] = [
    { value: 'all', label: '全部' },
    { value: 'mine', label: '我创建的' },
    { value: 'favorites', label: '我收藏的' },
];

export function HubListHeader({ tabs = HUB_TABS, tab, onTabChange, createLabel, onCreate, searchValue, onSearchChange, searchPlaceholder, filters }: {
    tabs?: ManagementTabItem[];
    tab: string;
    onTabChange: (tab: string) => void;
    createLabel: string;
    onCreate: () => void;
    searchValue: string;
    onSearchChange: (value: string) => void;
    searchPlaceholder: string;
    /** 筛选控件，紧跟搜索框靠左排列。 */
    filters?: ReactNode;
}) {
    return (
        <div className="shrink-0">
            <div className="flex items-start justify-between gap-2">
                <ManagementTabs items={tabs} value={tab} onChange={onTabChange} className="min-w-0 flex-1" />
                <CreateButton className="self-center shrink-0" iconSize={14} size="xs" h={32} px={12} radius={99} onClick={onCreate}>
                    {createLabel}
                </CreateButton>
            </div>
            <div className={MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME}>
                <SearchInput
                    iconVariant="management-list"
                    styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                    size="xs"
                    h={32}
                    value={searchValue}
                    onChange={(event) => onSearchChange(typeof event === 'string' ? event : event.currentTarget.value)}
                    onClear={() => onSearchChange('')}
                    placeholder={searchPlaceholder}
                    aria-label={searchPlaceholder}
                    className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                />
                {filters}
            </div>
        </div>
    );
}

export type HubSortDirection = 'asc' | 'desc';


export const hubColumns = {
    name<T>({ id = 'name', header = '名称', width = 240, getName, icon, getSuffix }: {
        id?: string; header?: string; width?: number; getName: (row: T) => string; icon: ReactNode; getSuffix?: (row: T) => ReactNode;
    }): DataTableColumnDef<T> {
        return {
            id, header,
            cell: ({ row }) => <span className="flex min-w-0 items-center gap-2">
                <ListTitleCell title={getName(row.original)} icon={icon} actionLabel={`查看 ${getName(row.original)}`} />
                {getSuffix?.(row.original)}
            </span>,
            meta: { width, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        };
    },
    description<T>(getDescription: (row: T) => string | undefined, minWidth = 200): DataTableColumnDef<T> {
        return {
            id: 'description', header: '描述',
            cell: ({ row }) => {
                const value = getDescription(row.original)?.trim();
                return value
                    ? <span className="block min-w-0 truncate text-[13px] font-normal text-[var(--color-text-text-primary)]" title={value}>{value}</span>
                    : <span className="text-[13px] font-normal text-[var(--color-text-text-tertiary)]">-</span>;
            },
            meta: { minWidth, ellipsis: true, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        };
    },
    custom<T>(id: string, header: string, width: number, render: (row: T) => ReactNode, overflow = false): DataTableColumnDef<T> {
        return { id, header, cell: ({ row }) => render(row.original), meta: { width, cellClassName: overflow ? MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME : MANAGEMENT_LIST_CELL_CLASS_NAME } };
    },
    scope<T>(isOrganization: (row: T) => boolean | undefined): DataTableColumnDef<T> {
        return {
            id: 'scope', header: '级别',
            cell: ({ row }) => {
                const organization = isOrganization(row.original);
                return organization === undefined ? <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span> : <HubScopeTag organization={organization} />;
            },
            meta: { width: 96, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        };
    },
    owner<T>(getOwner: (row: T) => { id?: string; name?: string; avatarUrl?: string | null }): DataTableColumnDef<T> {
        return {
            id: 'owner', header: '所有者',
            // 与需求列表人员列一致：20px 头像 + 姓名，可点击（悬停下划线）打开详情。
            cell: ({ row }) => {
                const owner = getOwner(row.original);
                return <ListPeopleCell readOnly={false} detailLabel="查看详情" roleKey="所有者"
                    items={owner.name ? [{ id: owner.id || owner.name, name: owner.name, avatarUrl: owner.avatarUrl }] : []} />;
            },
            meta: { width: 160, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        };
    },
    version<T>(getVersion: (row: T) => string | undefined): DataTableColumnDef<T> {
        return {
            id: 'version', header: '版本',
            cell: ({ row }) => {
                const version = getVersion(row.original);
                return version ? <span className="whitespace-nowrap text-[13px]">{version}</span> : <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>;
            },
            meta: { width: 80, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        };
    },
    count<T>(id: string, header: string, getCount: (row: T) => number | undefined): DataTableColumnDef<T> {
        return {
            id, header, accessorFn: (row) => getCount(row) ?? 0, enableSorting: true, sortDescFirst: true,
            cell: ({ row }) => <span className="whitespace-nowrap text-[13px] tabular-nums">{getCount(row.original) ?? 0}</span>,
            meta: { width: 104, align: 'right', headerAlign: 'right', cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        };
    },
    favorite<T>({ getCount, isFavorited, getName, isPending, onToggle }: {
        getCount: (row: T) => number | undefined; isFavorited: (row: T) => boolean; getName: (row: T) => string;
        isPending?: (row: T) => boolean; onToggle: (row: T) => void;
    }): DataTableColumnDef<T> {
        return {
            id: 'favoriteCount', header: '收藏人数', accessorFn: (row) => getCount(row) ?? 0, enableSorting: true, sortDescFirst: true,
            cell: ({ row }) => {
                const favorited = isFavorited(row.original);
                return <button
                    type="button"
                    aria-label={`${favorited ? '取消收藏' : '收藏'} ${getName(row.original)}`}
                    disabled={isPending?.(row.original)}
                    className="inline-flex items-center gap-1 rounded border-0 bg-transparent p-0 text-[13px] tabular-nums text-[var(--color-text-text-secondary)] disabled:cursor-not-allowed disabled:opacity-50"
                    onClick={(event) => { event.stopPropagation(); onToggle(row.original); }}
                >
                    <HubFavoriteIcon active={favorited} />
                    <span>{getCount(row.original) ?? 0}</span>
                </button>;
            },
            meta: { width: 104, stopRowClick: true, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        };
    },
    updatedAt<T>(getTime: (row: T) => unknown, header = '最近更新时间', id = 'updatedAt'): DataTableColumnDef<T> {
        return {
            id, header, accessorFn: (row) => hubTimeValue(getTime(row)), enableSorting: true, sortDescFirst: true,
            // 与需求列表时间列一致：精确到分钟的北京时间，悬停显示完整时间（替代「N天前」）。
            cell: ({ row }) => <RequirementListTimeCell value={normalizeHubTime(getTime(row.original))} includeTime enhanced />,
            meta: { width: 150, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        };
    },
};

/** 服务端返回不带时区的本地日期字符串，按北京时间解析；数字时间戳原样使用。 */
function normalizeHubTime(value: unknown) {
    if (typeof value === 'string') return value.trim() || undefined;
    return value;
}

function hubTimeValue(value: unknown) {
    if (typeof value === 'number') return value > 9_999_999_999 ? value : value * 1000;
    if (typeof value === 'string' && value.trim()) {
        const text = value.trim();
        if (/^\d+(?:\.\d+)?$/.test(text)) return hubTimeValue(Number(text));
        const local = /^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?$/.test(text);
        return Date.parse(local ? `${text.replace(' ', 'T')}+08:00` : text) || 0;
    }
    return 0;
}

/**
 * Hub 表格：前端排序（排序在分页前完成）、每页 20 条、表头固定、首屏骨架；
 * 无排序时保持调用方给出的默认顺序（最近更新在前）。
 */
/** Server-paged lists own sorting and paging; rows are already the current page. */
export type HubListRemotePaging = {
    page: number;
    pageSize: number;
    total: number;
    sorting: SortingState;
    onSortingChange: (sorting: SortingState) => void;
    onPageChange: (page: number) => void;
    onPageSizeChange: (pageSize: number) => void;
};

export function HubListTable<T>({ rows, columns, getRowId, loading, error, onRetry, onRowClick, empty, entityUnit, minTableWidth, resetKey, remote }: {
    rows: T[];
    columns: DataTableColumnDef<T>[];
    getRowId: (row: T) => string;
    loading: boolean;
    error?: string | false;
    onRetry?: () => void;
    onRowClick: (row: T) => void;
    empty: ReactNode;
    /** 底部总数单位，如「个 Skill」。 */
    entityUnit: string;
    minTableWidth: number;
    /** 切换 Tab、搜索、筛选时回到第一页。 */
    resetKey: string;
    remote?: HubListRemotePaging;
}) {
    const [sorting, setSorting] = useState<SortingState>([]);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const narrowViewport = useMediaQuery('(max-width: 768px)');
    useEffect(() => { setPage(1); }, [resetKey]);

    const sortedRows = useMemo(() => {
        if (remote) return rows;
        const active = sorting[0];
        const column = active ? columns.find((item) => item.id === active.id) : undefined;
        const accessor = column && 'accessorFn' in column ? (column.accessorFn as ((row: T, index: number) => unknown) | undefined) : undefined;
        if (!active || !accessor) return rows;
        return rows.map((row, index) => ({ row, index, value: Number(accessor(row, index)) || 0 }))
            .sort((a, b) => (active.desc ? b.value - a.value : a.value - b.value) || a.index - b.index)
            .map((item) => item.row);
    }, [columns, remote, rows, sorting]);
    const total = remote ? remote.total : sortedRows.length;
    const currentPageSize = remote ? remote.pageSize : pageSize;
    const pageCount = Math.max(1, Math.ceil(total / currentPageSize));
    const safePage = Math.min(remote ? remote.page : page, pageCount);
    const pagedRows = useMemo(() => remote ? sortedRows : sortedRows.slice((safePage - 1) * pageSize, safePage * pageSize), [pageSize, remote, safePage, sortedRows]);

    if (error && rows.length === 0) {
        return <Alert type="error" title={error} rightSection={onRetry ? <Button type="secondary" size="xs" onClick={onRetry}>重试</Button> : undefined}>请稍后重试</Alert>;
    }
    return (
        <>
            {error ? <Alert type="warning" title={error} rightSection={onRetry ? <Button type="secondary" size="xs" onClick={onRetry}>重试</Button> : undefined}>已显示可用数据</Alert> : null}
            <DataTable
                data={pagedRows}
                columns={columns}
                getRowId={getRowId}
                loading={loading}
                loadingVariant="skeleton"
                empty={empty}
                sorting={remote ? remote.sorting : sorting}
                manualSorting
                onSortingChange={(next) => {
                    if (remote) { remote.onSortingChange(typeof next === 'function' ? next(remote.sorting) : next); return; }
                    setSorting(next); setPage(1);
                }}
                onRowClick={({ row }) => onRowClick(row.original)}
                rowClassName={() => `${styles.listRow} cursor-pointer`}
                minTableWidth={minTableWidth}
                fixedHeader
                hoverable
                bordered={false}
                surface={false}
                className="!flex !h-full !min-h-0 !flex-1 !flex-col !rounded-none !border-0 [--color-bg-card:transparent]"
                bodyClassName="!min-h-0 !flex-1 !overflow-auto"
                tableClassName={`${tableStyles.table} border-separate border-spacing-0`}
            />
            <ManagementListPagination
                total={total}
                unit={entityUnit}
                page={safePage}
                pageSize={currentPageSize}
                compact={narrowViewport}
                onPageChange={remote ? remote.onPageChange : setPage}
                onPageSizeChange={(next) => {
                    if (remote) { remote.onPageSizeChange(next); return; }
                    setPage(1); setPageSize(next);
                }}
            />
        </>
    );
}

/** 列表首次为空时的引导：与 EmptyState 统一，操作按钮放在文字下方。 */
export function HubInitialEmpty({ label, actionLabel, onAction }: { label: string; actionLabel: string; onAction: () => void }) {
    return <EmptyState className="py-24" label={label} action={<Button type="secondary" size="xs" radius={99} onClick={onAction}>{actionLabel}</Button>} />;
}
