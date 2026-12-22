import { useQueryUsage } from '@/lib/analytics/queryUsage';
import { CollapsibleSectionBody } from '@/ui/CollapsibleSectionBody';
import { type ComponentProps, lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { useMutation, useQuery } from '@tanstack/react-query';
import { PlusOutlined, SearchOutlined } from '@ant-design/icons';
import { Popover } from 'antd';
import { Avatar as GateAvatar, Input as GateInput, MultiSelect as GateMultiSelect, Select as GateSelect, showNotification } from '@gate/gate-ui';
import { deleteBug } from '@/api/bugApi';
import { fetchRequirementBugStatusOptions, searchQueryPlatform } from '@/api/queryPlatformApi';
import { BUG_SEVERITY_CODE, BUG_SEVERITY_TONE, BUG_STATUS_LABELS } from '@/components/advanced-entity/entityListTagModel';
import { BugStatusTransitionPopover } from '@/components/bug/BugStatusTransitionPopover';
import { ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX } from '@/components/ArtifactPreviewModal';
import { DataTable, InlineLoading, RightDrawer, Tag, type DataTableColumnDef, type TagStatusTone } from '@/ui';
import { MANAGEMENT_DATA_TABLE_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { BugCreateModal } from '@/views/project-space/bugs/BugCreateModal';
import { buildBugDetailFullPagePath } from '@/views/project-space/bugs/bugDetailPreview';
import type { BugListItem, BugSeverity, BugStatus } from '@/types/bug';
import type { Requirement } from '@/types/requirementWorkflow';
import { RequirementDetailV5Section } from './RequirementDetailV5Layout';
import { notifyRequirementDetailEditStart } from './requirementDetailEditSession';
import { isRequirementTerminated } from './requirementLifecycle';
import { RequirementDeleteIcon } from './RequirementDeleteIcon';
import { EmptyState } from '@/ui/EmptyState';
import { RequirementBugSearchIcon } from './RequirementBugSearchIcon';
import { RequirementSectionActionButton } from './RequirementSectionActionButton';
import { RequirementConfirmDialogV5 } from './RequirementConfirmDialogV5';
import { useRequirementBugPreview } from '../project-space/bugs/BugPreviewScope';
import { buildRequirementBugSearchRequest, type RequirementBugMineFilter, type RequirementBugSort } from './requirementBugPanelModel';

type BugSortValue = RequirementBugSort;

const BugDetailPreviewDrawer = lazy(() =>
    import('@/views/project-space/bugs/BugDetailPreviewDrawer').then((module) => ({
        default: module.BugDetailPreviewDrawer,
    })),
);

const BUG_SORT_OPTIONS: Array<{ value: BugSortValue; label: string }> = [
    { value: 'updatedAt:desc', label: '最近更新' },
    { value: 'createdAt:desc', label: '最近创建' },
    { value: 'severity:desc', label: '严重程度降序' },
    { value: 'bugNo:desc', label: 'BUG 编号降序' },
];

function userInitial(name: string): string {
    return name.trim().charAt(0).toUpperCase() || '?';
}

interface BugHoverUser {
    userId: string;
    userName: string;
    avatarUrl?: string;
}

function BugUserHoverAvatar({ users }: { users: BugHoverUser[] }) {
    const visibleUsers = users.filter((user) => user.userName);
    const primaryName = visibleUsers[0]?.userName || '-';
    const primaryAvatar = visibleUsers[0]?.avatarUrl || null;

    if (visibleUsers.length === 0) {
        return (
            <GateAvatar size={20} name={primaryName} rounded autoContrast className="shrink-0">
                {userInitial(primaryName)}
            </GateAvatar>
        );
    }

    const popoverContent = (
        <div className="flex min-w-[160px] flex-col gap-2 rounded-[12px] bg-[var(--color-layer-1,var(--app-surface))] px-3 py-2">
            {visibleUsers.map((user) => (
                <div key={user.userId} className="flex min-w-0 items-center gap-2">
                    <GateAvatar size={20} src={user.avatarUrl || null} name={user.userName} rounded autoContrast className="shrink-0">
                        {!user.avatarUrl && userInitial(user.userName)}
                    </GateAvatar>
                    <span className="min-w-0 truncate text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                        {user.userName}
                    </span>
                </div>
            ))}
        </div>
    );

    return (
        <Popover
            trigger="hover"
            arrow={false}
            content={popoverContent}
            overlayInnerStyle={{ padding: 0, borderRadius: 12, boxShadow: 'none' }}
            mouseEnterDelay={0.15}
        >
            <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full">
                <GateAvatar size={20} src={primaryAvatar} name={primaryName} rounded autoContrast className="shrink-0">
                    {!primaryAvatar && userInitial(primaryName)}
                </GateAvatar>
            </span>
        </Popover>
    );
}

function BugStatusChevronIcon() {
    return (
        <svg width="12" height="12" viewBox="0 0 12 12" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden focusable="false">
            <path d="M2.00009 4.13653L2.63676 3.49986L5.93095 6.79405L9.22514 3.49986L9.86182 4.13653L6.24929 7.74906C6.07355 7.92479 5.78835 7.92479 5.61262 7.74906L2.00009 4.13653Z" fill="currentColor" />
        </svg>
    );
}

const NO_EXCLUDED_STATUSES: BugStatus[] = [];
const REMAINING_ISSUE_UNCHECKED_STATUSES = new Set(['closed', 'suspended']);

interface RequirementBugPanelV5Props {
    req: Requirement;
    enabled: boolean;
    controlsVisible?: boolean;
    embeddedPreview?: boolean;
    /** `table` 只渲染关联缺陷列表，不带区块标题和新建入口。 */
    presentation?: 'section' | 'table';
    filterMenuProps?: Pick<ComponentProps<typeof GateSelect>, 'withinPortal' | 'dropdownPosition' | 'popoverWidth' | 'popoverMaxWidth' | 'maxDropdownHeight' | 'zIndex'>;
    /** 表格模式下是否允许删除当前需求关联的 Bug。 */
    allowDelete?: boolean;
    readOnly?: boolean;
    /** 验收报告表格中的已关联 BUG；未传入时展示全部未关闭 BUG。 */
    selectedBugIds?: string[];
    /** 仅从验收报告中移除 BUG 关联，不会删除 BUG 主数据。 */
    onRemoveSelectedBug?: (bugId: string) => void;
    onCreatedBug?: (bugId: string) => void;
    excludedStatuses?: BugStatus[];
    onBugsChange?: (bugs: BugListItem[]) => void;
}

export function RequirementBugPanelV5({
    req,
    enabled,
    controlsVisible = true,
    embeddedPreview,
    presentation = 'section',
    filterMenuProps,
    allowDelete = false,
    readOnly: readOnlyOverride = false,
    selectedBugIds,
    onRemoveSelectedBug,
    onCreatedBug,
    excludedStatuses = NO_EXCLUDED_STATUSES,
    onBugsChange,
}: RequirementBugPanelV5Props) {
    const navigate = useNavigate();
    const location = useLocation();
    const [searchParams] = useSearchParams();
    const [collapsed, setCollapsed] = useState(true);
    const [searchOpen, setSearchOpen] = useState(false);
    const [keywordDraft, setKeywordDraft] = useState('');
    const [keyword, setKeyword] = useState('');
    const [statusFilters, setStatusFilters] = useState<BugStatus[]>([]);
    const [statusFilterTouched, setStatusFilterTouched] = useState(false);
    const [statusDefaultsReady, setStatusDefaultsReady] = useState(presentation !== 'table');
    const [severityFilters, setSeverityFilters] = useState<BugSeverity[]>([]);
    const [mineFilter, setMineFilter] = useState<RequirementBugMineFilter>();
    const [sortValue, setSortValue] = useState<BugSortValue | undefined>('updatedAt:desc');
    const [createOpen, setCreateOpen] = useState(false);
    const { bugId: detailBugId, setBugId: setDetailBugId, syncQuery: syncBugQuery } = useRequirementBugPreview();
    const [deleteTarget, setDeleteTarget] = useState<BugListItem | null>(null);
    const readOnly = readOnlyOverride || isRequirementTerminated(req);
    const statusOptionsQuery = useQuery({
        queryKey: ['requirement-bug-status-options'],
        queryFn: fetchRequirementBugStatusOptions,
        enabled: enabled && (searchOpen || presentation === 'table'),
        staleTime: 5 * 60_000,
    });
    useEffect(() => {
        if (presentation !== 'table' || statusFilterTouched || !statusOptionsQuery.isSuccess) return;
        const options = statusOptionsQuery.data ?? [];
        setStatusFilters(options.flatMap((option) => (
            REMAINING_ISSUE_UNCHECKED_STATUSES.has(option.value) ? [] : [option.value as BugStatus]
        )));
        setStatusDefaultsReady(true);
    }, [presentation, statusFilterTouched, statusOptionsQuery.data, statusOptionsQuery.isSuccess]);
    const bugSearchRequest = useMemo(() => buildRequirementBugSearchRequest(req.id, {
        keyword,
        statuses: statusFilters,
        severities: severityFilters,
        mine: presentation === 'table' ? undefined : mineFilter,
        sort: sortValue,
        excludedStatuses,
    }), [excludedStatuses, keyword, mineFilter, req.id, severityFilters, sortValue, statusFilters]);
    const bugsQuery = useQuery({
        queryKey: ['requirement-bugs', req.id, bugSearchRequest],
        queryFn: () => searchQueryPlatform(bugSearchRequest),
        enabled: Boolean(req.id) && enabled && (presentation !== 'table' || statusDefaultsReady || statusOptionsQuery.isError),
        staleTime: 10_000,
    });
    const deleteMutation = useMutation({
        mutationFn: deleteBug,
        onSuccess: () => {
            showNotification({ type: 'success', message: '缺陷已删除' });
            void bugsQuery.refetch();
        },
        onError: (error) => {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '删除缺陷失败' });
        },
    });

    const allBugs = (bugsQuery.data?.items ?? []) as unknown as BugListItem[];
    const selectedBugIdSet = useMemo(() => selectedBugIds ? new Set(selectedBugIds) : null, [selectedBugIds]);
    const bugs = selectedBugIdSet ? allBugs.filter((bug) => selectedBugIdSet.has(bug.id)) : allBugs;
    const bugIdentity = bugs.map((bug) => `${bug.id}:${bug.status}`).join(',');
    useEffect(() => {
        onBugsChange?.(bugs);
    }, [bugIdentity]); // eslint-disable-line react-hooks/exhaustive-deps -- identity captures the list the parent needs
    const bugTotal = bugsQuery.data?.pagination.total ?? 0;
    const section = presentation === 'table' ? 'remaining_bugs' : 'bugs';
    const usage = useQueryUsage('requirement_detail', section, enabled && controlsVisible ? req.id : undefined);
    const currentFilters = useMemo(() => ({ status: statusFilters, severity: severityFilters, mine: mineFilter ?? '', keyword }),
        [statusFilters, severityFilters, mineFilter, keyword]);
    const filterKey = useMemo(() => JSON.stringify([req.id, currentFilters]), [req.id, currentFilters]);
    function applyBugFilter(change: Partial<typeof currentFilters>) {
        const next = { ...currentFilters, ...change };
        const key = JSON.stringify([req.id, next]);
        if (key === filterKey) return;
        const fields = Object.entries(next).filter(([field, value]) => value.length > 0 &&
            (field !== 'status' || presentation !== 'table' || statusFilterTouched || change.status !== undefined)).map(([field]) => field);
        usage.apply('filter', fields, key);
    }
    function applyKeyword(value: string) {
        applyBugFilter({ keyword: value });
        setKeyword(value);
    }
    useEffect(() => {
        if (bugsQuery.isFetching) return;
        const total = bugsQuery.data?.pagination.total;
        // Reports can restrict the visible list to linked bugs. An incomplete page cannot prove zero matches.
        const matched = !selectedBugIdSet ? total : bugs.length || (selectedBugIdSet.size === 0 || total === allBugs.length ? 0 : undefined);
        usage.finish(filterKey, matched, bugsQuery.isError);
    }, [filterKey, bugsQuery.isFetching, bugsQuery.data, bugsQuery.isError, selectedBugIdSet, bugs.length, allBugs.length]);
    const spaceId = req.spaceId ?? searchParams.get('spaceId') ?? undefined;

    const openBugDetail = (bugId: string) => {
        setDetailBugId(bugId);
        syncBugQuery(bugId);
    };

    const closeBugDetail = () => {
        setDetailBugId(null);
        syncBugQuery(null);
    };

    const handleBugIdChange = (bugId: string) => {
        setDetailBugId(bugId);
        syncBugQuery(bugId);
    };

    const openBugFullPage = () => {
        if (!detailBugId) return;
        const returnSearchParams = new URLSearchParams(location.search);
        const returnSearch = returnSearchParams.toString();
        const returnTo = `${location.pathname}${returnSearch ? `?${returnSearch}` : ''}`;
        const params = new URLSearchParams({ returnTo });
        if (spaceId) params.set('spaceId', spaceId);
        navigate(buildBugDetailFullPagePath(detailBugId, params));
    };

    const handleDelete = (bug: BugListItem) => {
        setDeleteTarget(bug);
    };

    const toggleSearchOpen = () => {
        notifyRequirementDetailEditStart();
        if (searchOpen) {
            applyBugFilter({ keyword: '', status: [], severity: [], mine: '' });
            setKeywordDraft('');
            setKeyword('');
            setStatusFilters([]);
            setSeverityFilters([]);
            setMineFilter(undefined);
            setSortValue('updatedAt:desc');
            setSearchOpen(false);
            return;
        }
        usage.open('filter');
        setCollapsed(false);
        setSearchOpen(true);
    };

    const openCreateBug = () => {
        notifyRequirementDetailEditStart();
        setCollapsed(false);
        setCreateOpen(true);
    };

    const allBugColumns: DataTableColumnDef<BugListItem>[] = [
        {
            id: 'bugNo',
            header: 'BUG 编号',
            accessorKey: 'bugNo',
            cell: ({ row }) => (
                <span className="block truncate text-[12px] text-[var(--app-text-muted)]">
                    {row.original.bugNo}
                </span>
            ),
            meta: { width: 88, nowrap: true },
        },
        {
            id: 'title',
            header: '标题',
            accessorKey: 'title',
            cell: ({ row }) => (
                <button
                    type="button"
                    className="block w-full min-w-0 cursor-pointer truncate text-left text-[14px] font-normal text-[var(--app-text)]"
                    title={row.original.title}
                    onClick={(event) => {
                        event.stopPropagation();
                        openBugDetail(row.original.id);
                    }}
                >
                    {row.original.title}
                </button>
            ),
            meta: { ellipsis: true },
        },
        {
            id: 'status',
            header: '状态',
            cell: ({ row }) => {
                const bug = row.original;
                const statusMeta = BUG_STATUS_LABELS[bug.status] ?? {
                    label: bug.status,
                    tone: 'muted' as TagStatusTone,
                };
                return (
                    <BugStatusTransitionPopover
                        bug={bug}
                        onOpen={notifyRequirementDetailEditStart}
                        onSuccess={() => void bugsQuery.refetch()}
                        zIndex={embeddedPreview ? ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX : undefined}
                    >
                        <button type="button" className="shrink-0 cursor-pointer" title="更新缺陷状态">
                            <Tag variant="statusAction" tone={statusMeta.tone} className="!text-[12px]" trailingIcon={<BugStatusChevronIcon />}>
                                {statusMeta.label}
                            </Tag>
                        </button>
                    </BugStatusTransitionPopover>
                );
            },
            meta: { width: 96, nowrap: true, stopRowClick: true },
        },
        {
            id: 'severity',
            header: '严重程度',
            cell: ({ row }) => (
                <Tag variant="priority" tone={BUG_SEVERITY_TONE[row.original.severity as BugSeverity] ?? 'p3'} className="!text-[12px]">
                    {BUG_SEVERITY_CODE[row.original.severity as BugSeverity] ?? row.original.severity}
                </Tag>
            ),
            meta: { width: 80, minWidth: 80, nowrap: true, headerClassName: 'whitespace-nowrap' },
        },
        {
            id: 'assignee',
            header: '经办人',
            cell: ({ row }) => <BugUserHoverAvatar users={row.original.assignees ?? []} />,
            meta: { width: 56, nowrap: true },
        },
        {
            id: 'creator',
            header: '创建人',
            cell: ({ row }) => {
                const bug = row.original;
                return (
                    <BugUserHoverAvatar
                        users={bug.createdById || bug.createdByName ? [{
                            userId: bug.createdById || 'creator',
                            userName: bug.createdByName || bug.createdById || '-',
                            avatarUrl: bug.createdByAvatarUrl,
                        }] : []}
                    />
                );
            },
            meta: { width: 56, nowrap: true },
        },
        {
            id: 'actions',
            header: '操作',
            cell: ({ row }) => presentation === 'table' && allowDelete && !readOnly ? (
                <button
                    type="button"
                    className="flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[14px] text-[var(--color-text-text-primary,#070808)] transition-colors hover:bg-[var(--color-cmpt-button-soft-active,#DFE0E2)]"
                    aria-label="移除关联缺陷"
                    onClick={(event) => {
                        event.stopPropagation();
                        onRemoveSelectedBug?.(row.original.id);
                    }}
                >
                    <RequirementDeleteIcon size={14} />
                </button>
            ) : !readOnly ? (
                <button
                    type="button"
                    className="flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[14px] text-[var(--color-text-text-primary,#070808)] transition-colors hover:bg-[var(--color-cmpt-button-soft-active,#DFE0E2)]"
                    aria-label="删除缺陷"
                    onClick={(event) => {
                        event.stopPropagation();
                        handleDelete(row.original);
                    }}
                >
                    {deleteMutation.isPending && deleteMutation.variables === row.original.id ? <InlineLoading /> : <RequirementDeleteIcon size={14} />}
                </button>
            ) : null,
            meta: { width: 56, align: 'center', headerAlign: 'center', nowrap: true, stopRowClick: true },
        },
    ];
    const bugColumns = presentation === 'table'
        ? allBugColumns.filter((column) => column.id !== 'actions' || (allowDelete && !readOnly))
        : allBugColumns;

    const bugTable = (
        <DataTable<BugListItem>
            data={bugs}
            columns={bugColumns}
            getRowId={(bug) => bug.id}
            loading={bugsQuery.isLoading}
            loadingVariant="skeleton"
            skeletonRowCount={1}
            empty={<EmptyState variant="compact" label={keyword || severityFilters.length || mineFilter || (presentation === 'table' ? statusFilterTouched : statusFilters.length) ? '暂无符合条件的 BUG' : presentation === 'table' ? '暂无遗留 Bug' : '暂无关联 BUG'} className="h-8 px-2" />}
            stickyHeader={false}
            bordered={false}
            surface={false}
            className="w-full !overflow-visible !rounded-none !border-0"
            tableClassName={MANAGEMENT_DATA_TABLE_CLASS_NAME}
        />
    );
    const bugDetail = (
        <Suspense fallback={null}>
            <BugDetailPreviewDrawer
                open={Boolean(detailBugId)}
                bugId={detailBugId}
                bugIds={bugs.map((bug) => bug.id)}
                onBugIdChange={handleBugIdChange}
                onOpenChange={(open) => {
                    if (!open) closeBugDetail();
                }}
                spaceId={spaceId}
                onOpenFullPage={openBugFullPage}
                removeScrollLock
            />
        </Suspense>
    );
    const bugCreateDrawer = !readOnly ? (
        <RightDrawer
            dataNodeId="bug-create-drawer"
            open={createOpen}
            onOpenChange={setCreateOpen}
            width="min(1248px, calc(100vw - 48px))"
            zIndex={1002}
            closeOnClickOutside={false}
            closeOnEscape={false}
        >
            {({ close }) => (
                <BugCreateModal
                    open={createOpen}
                    spaceId={spaceId}
                    fixedRequirement={req}
                    onClose={close}
                    onCreated={(bugId) => {
                        onCreatedBug?.(bugId);
                        void bugsQuery.refetch();
                    }}
                />
            )}
        </RightDrawer>
    ) : null;
    const bugFilters = (
        <div className="flex min-w-0 flex-col gap-3">
            {presentation === 'table' ? null : (
                <div className="flex items-center gap-2">
                    {([
                        { value: undefined, label: '全部' },
                        { value: 'created', label: '我创建的' },
                        { value: 'assigned', label: '本人经办' },
                    ] as Array<{ value: RequirementBugMineFilter; label: string }>).map((item) => (
                        <button
                            key={item.label}
                            type="button"
                            className={`h-7 rounded-full px-4 text-[14px] font-medium transition-colors ${mineFilter === item.value ? 'bg-[var(--color-cmpt-button-soft-active,#DFE0E2)] text-[var(--color-text-text-primary,#070808)]' : 'bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[var(--app-text-muted)]'}`}
                            onClick={() => { applyBugFilter({ mine: item.value ?? '' }); setMineFilter(item.value); }}
                        >
                            {item.label}
                        </button>
                    ))}
                </div>
            )}
            <div className="flex min-w-0 flex-nowrap items-center gap-2 bug-filter-toolbar">
                <GateInput
                    size="sm"
                    h={28}
                    className="w-[180px] shrink-0 bug-filter-search"
                    classNames={{ input: '!px-2' }}
                    placeholder="查询 BUG 编号 / 标题"
                    leftSection={<SearchOutlined className="text-[13px] text-[var(--app-text-muted)]" />}
                    value={keywordDraft}
                    onFocus={() => {
                        notifyRequirementDetailEditStart();
                        if (presentation === 'table') usage.open('filter');
                    }}
                    onChange={(event) => {
                        const next = event.target.value;
                        setKeywordDraft(next);
                        if (!next.trim()) applyKeyword('');
                    }}
                    onKeyDown={(event) => {
                        if (event.key === 'Enter') applyKeyword(keywordDraft.trim());
                    }}
                    onBlur={() => applyKeyword(keywordDraft.trim())}
                />
                <GateMultiSelect
                    size="sm"
                    className="w-[120px] shrink-0 [--gui-multiSelect-h:28px] bug-filter-multi"
                    classNames={{ input: '!px-2' }}
                    placeholder="全部状态"
                    value={statusFilters}
                    aria-label="筛选 BUG 状态"
                    {...filterMenuProps}
                    data={statusOptionsQuery.data ?? []}
                    error={statusOptionsQuery.isError}
                    title={statusOptionsQuery.isError ? '状态加载失败，请重新展开重试' : undefined}
                    onDropdownOpen={() => {
                        notifyRequirementDetailEditStart();
                        if (presentation === 'table') usage.open('filter');
                        if (statusOptionsQuery.isError) void statusOptionsQuery.refetch();
                    }}
                    onChange={(value) => {
                        applyBugFilter({ status: value as BugStatus[] });
                        setStatusFilterTouched(true);
                        setStatusFilters(value as BugStatus[]);
                    }}
                />
                <GateMultiSelect
                    size="sm"
                    className="w-[120px] shrink-0 [--gui-multiSelect-h:28px] bug-filter-multi"
                    classNames={{ input: '!px-2' }}
                    placeholder="全部严重程度"
                    value={severityFilters}
                    aria-label="筛选 BUG 严重程度"
                    {...filterMenuProps}
                    data={Object.entries(BUG_SEVERITY_CODE).map(([value, label]) => ({ value, label }))}
                    onDropdownOpen={() => { notifyRequirementDetailEditStart(); if (presentation === 'table') usage.open('filter'); }}
                    onChange={(value) => { applyBugFilter({ severity: value as BugSeverity[] }); setSeverityFilters(value as BugSeverity[]); }}
                />
                <GateSelect
                    size="sm"
                    h={28}
                    className="w-[112px] shrink-0 bug-filter-sort"
                    classNames={{ input: '!px-2' }}
                    value={sortValue ?? 'updatedAt:desc'}
                    aria-label="BUG 排序"
                    {...filterMenuProps}
                    data={BUG_SORT_OPTIONS}
                    allowDeselect={false}
                    onDropdownOpen={notifyRequirementDetailEditStart}
                    onChange={(value: string | null) => setSortValue((value || undefined) as BugSortValue | undefined)}
                />
                <div className="ml-auto flex shrink-0 items-center gap-2">
                    {bugsQuery.isFetching ? <InlineLoading /> : null}
                    {presentation === 'table' && !readOnly ? (
                        <RequirementSectionActionButton title="新增缺陷" onClick={openCreateBug}>
                            <PlusOutlined />
                        </RequirementSectionActionButton>
                    ) : null}
                </div>
            </div>
        </div>
    );
    if (presentation === 'table') {
        return (
            <div className="flex min-w-0 flex-col gap-3">
                {bugFilters}
                {bugTable}
                {bugCreateDrawer}
                {bugDetail}
            </div>
        );
    }

    return (
        <RequirementDetailV5Section
            title={(
                <span className="inline-flex items-center gap-1.5 align-middle">
                    <span>BUG</span>
                    {bugTotal > 0 && (
                        <Tag variant="status" tone="muted" className="box-border !h-[20px] min-w-[24px] shrink-0 !rounded-[6px] !px-[6px] !py-0 tabular-nums">
                            {bugTotal}
                        </Tag>
                    )}
                </span>
            )}
            dataNodeId="1221:131276"
            collapsed={collapsed}
            collapseLabel="BUG"
            onToggleCollapse={() => setCollapsed((value) => !value)}
            actions={(
                <>
                    <RequirementSectionActionButton title="搜索缺陷" active={searchOpen} onClick={toggleSearchOpen}>
                        <RequirementBugSearchIcon />
                    </RequirementSectionActionButton>
                    {!readOnly ? (
                        <RequirementSectionActionButton title="新增缺陷" onClick={openCreateBug}>
                            <PlusOutlined />
                        </RequirementSectionActionButton>
                    ) : null}
                </>
            )}
        >
            <CollapsibleSectionBody collapsed={collapsed} gapClassName="pt-4">
                <div className="flex min-w-0 flex-col gap-4">
                    {searchOpen ? bugFilters : null}

                    {bugTable}
                </div>
            </CollapsibleSectionBody>

            {bugCreateDrawer}
            {bugDetail}
            <RequirementConfirmDialogV5
                open={deleteTarget !== null}
                onOpenChange={(open) => {
                    if (!open && !deleteMutation.isPending) setDeleteTarget(null);
                }}
                title="确认删除缺陷"
                description={deleteTarget ? `确认删除「${deleteTarget.title || deleteTarget.bugNo}」？删除后不可恢复。` : ''}
                confirmText="删除"
                cancelText="取消"
                loading={deleteMutation.isPending}
                onConfirm={() => {
                    if (!deleteTarget) return;
                    void deleteMutation.mutateAsync(deleteTarget.id).then(() => setDeleteTarget(null));
                }}
                zIndex={embeddedPreview ? ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX : undefined}
            />
        </RequirementDetailV5Section>
    );
}
