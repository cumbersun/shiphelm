import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { listRead } from '@/views/codrive-agent/context/pageRead';
import { ListPeopleCell } from '@/components/advanced-entity/ListPeopleCell';
import { readListPeople } from '@/components/advanced-entity/listPeopleValues';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { ListNumberCell } from '@/components/advanced-entity/ListNumberCell';
import { ListBusinessLineCell } from '@/components/advanced-entity/ListBusinessLineCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import { readSafeJsonPath } from '@/components/advanced-entity/queryViewPageModel';
import { ManagementColumnTitle } from '@/components/advanced-entity/ManagementColumnTitle';
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, Button, Select } from '@gate/gate-ui';
import { SearchInput } from '@/ui/SearchInput';
import { useEntitySearch } from '@/components/advanced-entity/useEntitySearch';
import { LegacyEntityViewToolbar, type LegacyEntityViewState } from '@/components/advanced-entity/LegacyEntityViewToolbar';
import type { EntityView, EntityViewConfig } from '@/components/advanced-entity/advancedEntityTypes';
import { MANAGEMENT_DATA_TABLE_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_STYLES } from '@/components/advanced-entity/managementListStyles';
import tableHeaderStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import layoutStyles from '../ProjectSpaceManagementRenewal.module.css';
import { DataTable, DataTablePagination, type DataTableColumnDef } from '@/ui/data-table';
import { EmptyState } from '@/ui/EmptyState';
import { IconMessageReply } from '@/ui/icons';
import { Tag } from '@/ui/Tag';
import { FEEDBACK_STATES, queryFeedbackRows, type FeedbackRow, type FeedbackStateTab } from './feedbackQuery';

export const FEEDBACK_DEFAULT_COLUMNS = ['title', 'feedback_type', 'business_name', 'stage', 'list_state', 'current_assignees', 'updated_at'];
const columnVisibilityMigration = { version: 'feedback-list-state-v1', visible: ['list_state'] };
const defaultColumns = { visible: FEEDBACK_DEFAULT_COLUMNS, order: FEEDBACK_DEFAULT_COLUMNS, widths: {} };
const SYSTEM_VIEWS: EntityView[] = [{
    id: 'feedback_system_all', entity: 'feedbacks', name: '全部', visibility: 'space', isSystem: true,
    config: { baseView: 'all', sort: [{ field: 'created_at', order: 'desc' }], pageSize: 20, columns: defaultColumns },
}, ...FEEDBACK_STATES.filter(state => state.value !== 'terminated').map((state): EntityView => ({
    id: `feedback_system_${state.value}`, entity: 'feedbacks', name: state.label, visibility: 'space', isSystem: true,
    config: { baseView: 'all', sort: [{ field: 'created_at', order: 'desc' }], pageSize: 20, columns: defaultColumns },
}))];
type TableRow = FeedbackRow;
type FeedbackListProps = {
    spaceId?: string | null;
    currentUserId?: string;
    currentUserName?: string;
    refreshKey?: string | number;
    primaryAction?: ReactNode;
    onOpen?: (id: string) => void;
};

/** 查询列表可独立接入；详情和新建入口由反馈业务容器提供。 */
export function FeedbackList({ spaceId, currentUserId, currentUserName, refreshKey, primaryAction, onOpen }: FeedbackListProps) {
    const client = useQueryClient();
    const [view, setView] = useState<LegacyEntityViewState | null>(null);
    const [viewLoading, setViewLoading] = useState(false);
    const [viewError, setViewError] = useState(false);
    const search = useEntitySearch();
    const appliedKeyword = search.queryKeyword.trim();
    const [selectedPageSize, setSelectedPageSize] = useState<number | null>(null);
    const [pagePosition, setPagePosition] = useState({ identity: '', page: 1 });
    const context = useMemo(() => ({ spaceId, currentUserId, currentUserName }), [spaceId, currentUserId, currentUserName]);
    const handleViewChange = useCallback((next: LegacyEntityViewState) => { setView(next); }, []);
    const state: FeedbackStateTab = FEEDBACK_STATES.find((item) => view?.view.id === `feedback_system_${item.value}`)?.value ?? 'all';
    const config: EntityViewConfig = useMemo(() => ({ ...view?.config, groupBy: undefined, keyword: appliedKeyword }), [view?.config, appliedKeyword]);
    const requestedPageSize = selectedPageSize ?? config.pageSize ?? 20;
    const pageSize = [10, 20, 50].includes(requestedPageSize) ? requestedPageSize : 20;
    const scope = `${spaceId ?? ''}:${currentUserId ?? ''}`;
    const { columns: _layout, ...queryConfig } = config;
    const identity = JSON.stringify([scope, view?.view.id, queryConfig, state]);
    // 条件变化的首帧即回到第一页，避免 effect 之前发出旧页请求。
    const pageIdentity = `${identity}:${pageSize}`;
    const page = pagePosition.identity === pageIdentity ? pagePosition.page : 1;
    const ready = Boolean(spaceId && currentUserId && view && view.columns.length && !viewLoading && !viewError);
    const queryContext = { fields: view?.fields ?? [], config, spaceId, currentUserId };
    const feedbackRead = listRead('feedbacks', config, spaceId);
    usePublishPageSnapshot({ viewId: view?.view.id, filters: { state, keyword: appliedKeyword, filter: config.filter },
        read: !ready ? { unavailable: '反馈视图条件尚未加载' } : 'tool' in feedbackRead
            ? { ...feedbackRead, args: { ...feedbackRead.args, page, limit: pageSize,
                ...(state !== 'all' && { filter: { field: 'list_state', operator: 'equals', value: state } }) } } : feedbackRead,
    });
    const listQuery = useQuery({
        queryKey: ['query-platform', 'feedback', scope, 'rows', identity, view?.columns, page, pageSize],
        queryFn: () => queryFeedbackRows({ ...queryContext, columns: view?.columns ?? [], state, page, pageSize }),
        enabled: ready,
    });
    const previousRefresh = useRef(refreshKey);
    useEffect(() => {
        if (previousRefresh.current === refreshKey) return;
        previousRefresh.current = refreshKey;
        void client.invalidateQueries({ queryKey: ['query-platform', 'feedback', scope] });
    }, [client, refreshKey, scope]);

    const rows: TableRow[] = listQuery.data?.rows ?? [];
    const schemaColumns = view?.columns ?? [];
    const visible = config.columns?.visible ?? schemaColumns.map((column) => column.key);
    const ordered = config.columns?.order ?? visible;
    const visibleColumns = [...ordered, ...visible.filter((key) => !ordered.includes(key))]
        .filter((key, index, keys) => visible.includes(key) && keys.indexOf(key) === index)
        .flatMap((key) => schemaColumns.filter((column) => column.key === key));
    const tableColumns: DataTableColumnDef<TableRow>[] = visibleColumns.map((column, index) => ({
        id: column.key, header: () => <ManagementColumnTitle label={column.label} direction={!listQuery.isFetching && !listQuery.isError ? config.sort?.find(rule => rule.field === column.key)?.order : undefined}>{column.label}</ManagementColumnTitle>, enableSorting: false,
        cell: ({ row }) => {
            const record = row.original;
            const label = record.queryColumnValues[column.key] ?? '-';
            // This schema column contains one complete business name, never a delimited ID list.
            if (column.key === 'business_name') return <ListBusinessLineCell values={label === '-' ? [] : [{ id: column.key, label }]} label={column.label} />;
            if (column.key === 'created_at' || column.key === 'updated_at') return <RequirementListTimeCell value={readSafeJsonPath(record, column.jsonPath)} includeTime enhanced />;
            if (column.key === 'feedback_no') return <ListNumberCell value={label === '-' ? undefined : label} entityLabel="反馈" />;
            if (column.key === 'created_by') return <ListPeopleCell roleKey="创建人" items={readListPeople(record, column, listQuery.data?.dicts)} />;
            const content = column.key === 'list_state'
                ? <Tag variant="status" tone={record.listState === 'pending_acceptance' ? 'warning' : ['closed', 'suspended', 'terminated'].includes(String(record.listState)) ? 'muted' : 'success'}>{label}</Tag>
                : column.key === 'title'
                    ? (
                        <ListTitleCell title={label} entityLabel="反馈" onOpen={onOpen ? () => onOpen(record.id) : undefined}
                            href={`/project-space/feedbacks?spaceId=${encodeURIComponent(String(record.spaceId ?? spaceId ?? ''))}&feedbackId=${encodeURIComponent(record.id)}`}
                            icon={<IconMessageReply size={16} stroke={1.5} />} />
                    )
                    : <span className="block truncate" title={label}>{label}</span>;
            return content;
        },
        meta: {
            width: config.columns?.widths[column.key] ?? (column.key === 'title' ? 320 : 160),
            align: visibleColumns.length > 1 && index === visibleColumns.length - 1 ? 'right' : 'left',
            nowrap: true,
        },
    }));
    const loading = !viewError && (!ready || listQuery.isLoading);
    const failed = viewError || listQuery.isError;
    const total = listQuery.data?.total ?? 0;
    const warnings = listQuery.data?.warnings;
    const retry = () => {
        if (viewError) void client.invalidateQueries({ queryKey: ['query-platform', 'schema'] });
        else void listQuery.refetch();
    };

    return <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-3">
        <LegacyEntityViewToolbar queryFeedback={{ pending: listQuery.isFetching, failed: listQuery.isError, total, onRetry: () => void listQuery.refetch() }} queryEntity="feedback" frontendEntity="feedbacks" systemViews={SYSTEM_VIEWS} systemViewsMode="configured" defaultViewId="feedback_system_all" context={context} variant="renewal" density="compact" persistTemporaryFilters allowSaveView={false} allowGrouping={false} allowColumnConfig requiredColumnKeys={['title']} columnVisibilityMigration={columnVisibilityMigration}
            onChange={handleViewChange} onRequestedViewLoadingChange={setViewLoading} onRequestedViewErrorChange={setViewError} primaryAction={primaryAction}
            leadingActions={<SearchInput iconVariant="management-list" value={search.keyword} onChange={(event) => search.setKeyword(event.currentTarget.value)} onClear={search.clear} htmlType="search" enterKeyHint="search" onCompositionStart={search.onCompositionStart} onCompositionEnd={(event) => search.onCompositionEnd(event.currentTarget.value)} onKeyDown={search.onKeyDown} placeholder="按名称或编号搜索" aria-label="搜索反馈" className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME} styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES} size="xs" h={32} />}
        />
        {warnings?.length ? <Alert title="部分查询条件不受支持">{warnings.join('；')}</Alert> : null}
        {!spaceId || !currentUserId ? <Alert title="请选择有权限的空间后查看反馈">选择空间后加载反馈列表。</Alert> : failed ? <Alert title="反馈列表加载失败"><Button type="text" size="xxs" onClick={retry}>重试</Button></Alert> : <>
            <DataTable data={rows} columns={tableColumns} getRowId={(row) => row.id} loading={loading} loadingVariant="skeleton" empty={<EmptyState />} emptyContentClassName="sticky left-0 w-[100cqw]" stickyHeader bordered={false} surface={false}
                onRowClick={onOpen ? ({ row }) => onOpen(row.original.id) : undefined}
                rowClassName={onOpen ? () => 'cursor-pointer' : undefined}
                className="flex min-h-0 flex-1 flex-col [container-type:inline-size]" bodyClassName="min-h-0 flex-1 overflow-auto" tableClassName={`${MANAGEMENT_DATA_TABLE_CLASS_NAME} ${tableHeaderStyles.table} [&_[data-dt-empty-row]>td]:!px-0`}
            />
            {total > 0 ? <DataTablePagination
                bordered={false}
                className={layoutStyles.pagination}
                start={<span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">共 {total} 条反馈</span>}
                end={<Select
                    className="w-[104px] shrink-0"
                    aria-label="每页反馈数量"
                    size="sm"
                    allowDeselect={false}
                    value={String(pageSize)}
                    data={[10, 20, 50].map((size) => ({ value: String(size), label: `${size} 条/页` }))}
                    onChange={(value: string | null) => { if (value) setSelectedPageSize(Number(value)); }}
                />}
                pagination={{
                    total: Math.max(1, Math.ceil(total / pageSize)), value: page, size: 'sm',
                    classNames: { root: '!flex !items-center !gap-1' },
                    onChange: (next) => setPagePosition({ identity: pageIdentity, page: next }),
                }}
            /> : null}
        </>}
    </div>;
}
