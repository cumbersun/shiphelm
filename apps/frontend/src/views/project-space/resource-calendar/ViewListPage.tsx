import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { ColumnConfigPopover } from '@/components/advanced-entity/ColumnConfigPopover';
import { useLocalListColumns } from '@/components/advanced-entity/useLocalListColumns';
import { SCHEDULE_VIEW_COLUMNS, SCHEDULE_VIEW_DEFAULT_COLUMNS } from './viewListColumnConfig';
import { CreateButton } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { useListPagination } from '@/ui/useListPagination';
import tableHeaderStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
/**
 * @file src/views/project-space/resource-calendar/ViewListPage.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 资源日历视图列表页：视图 Tab/搜索/新建、视图表格（骨架屏加载）与路由分发到排期看板，是模块对外入口组件（由 index.tsx 再导出）。
 * @owner miquel-fe
 */
import {
    useCallback,
    useDeferredValue,
    useEffect,
    useMemo,
    useRef,
    useState,
    type MouseEvent,
} from 'react';
import {
    Select as GateSelect,
    Tabs,
    showNotification,
} from '@gate/gate-ui';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import {
    fetchScheduleView,
    splitSchedulePeopleGroupValues,
    useCreateScheduleViewMutation,
    useDeleteScheduleViewMutation,
    useScheduleViewsQuery,
    useSetScheduleViewPinMutation,
    useUpdateScheduleViewMutation,
    type ScheduleView,
} from '@/api/scheduleCalendarApi';
import { sortScheduleViewsWithPinnedFirst } from '@/api/scheduleCalendarPin';
import { readPageTabPreference, savePageTabPreference } from '@/utils/pageTabPreference';
import {
    MANAGEMENT_DATA_TABLE_CLASS_NAME,
    MANAGEMENT_LIST_SECTION_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
    MANAGEMENT_PRIMARY_TAB_SIZE,
    VIEW_MANAGEMENT_PRIMARY_TAB_CLASS_NAMES,
} from '@/components/advanced-entity/managementListStyles';
import styles from '../ProjectSpaceManagementRenewal.module.css';
import {
    DataTable,
    DataTablePagination,
    PageHeader,
    SearchInput,
} from '@/ui';
import { ResourceCalendarBoard } from './ResourceCalendarBoard';
import {
    VIEW_NAME_COLUMN_MAX_WIDTH,
    VIEW_NAME_COLUMN_MIN_WIDTH,
    VIEW_NAME_COLUMN_WIDTH,
    initialCreateFormState,
    tabs,
    type CreateViewFormState,
    type PeopleGroupOption,
    type ViewModalMode,
} from './types';
import {
    buildFormStateFromScheduleView,
    getScheduleViewDateRange,
    getScheduleViewInitialOptions,
    getScheduleViewMemberValues,
    getScheduleViewPeopleValues,
} from './utils';
import {
    DeleteScheduleViewModal,
    ScheduleViewFormModal,
} from './ViewFormModal';
import { useScheduleViewListColumns } from './viewListColumns';

/** 与需求管理等列表页共用一套偏好存储，key 前缀由 pageTabPreference 统一加 */
const RESOURCE_CALENDAR_TAB_PREFERENCE_KEY = 'resource-calendar:view-list';
const RESOURCE_CALENDAR_TAB_VALUES = ['all', 'mine'] as const;
const RESOURCE_CALENDAR_PAGE_SIZE_PREFERENCE_KEY = 'resource-calendar:view-list-page-size';
const RESOURCE_CALENDAR_PAGE_SIZE_VALUES = ['10', '20', '50', '100'] as const;
const RESOURCE_CALENDAR_VIEW_PAGE_SIZE_OPTIONS = RESOURCE_CALENDAR_PAGE_SIZE_VALUES.map((value) => ({
    value,
    label: `${value} 条/页`,
}));

function readResourceCalendarPageSize() {
    const saved = readPageTabPreference(
        RESOURCE_CALENDAR_PAGE_SIZE_PREFERENCE_KEY,
        RESOURCE_CALENDAR_PAGE_SIZE_VALUES,
    );
    return saved ? Number(saved) : 20;
}

export function ProjectSpaceResourceCalendarPage() {
    const navigate = useNavigate();
    const { viewId } = useParams<{ viewId?: string }>();
    const [searchParams] = useSearchParams();
    const currentSpaceId = searchParams.get('spaceId') ?? undefined;
    const previousSpaceIdRef = useRef(currentSpaceId);
    const currentUserId = useCurrentUserStore(state => state.user?.userId);
    const [columnConfig, setColumnConfig] = useLocalListColumns({
        entity: 'resource-calendar', spaceId: currentSpaceId, currentUserId, viewId: 'view-list',
    }, SCHEDULE_VIEW_COLUMNS, SCHEDULE_VIEW_DEFAULT_COLUMNS);
    // 初值直接读偏好：先渲染 all 再用 effect 纠正的话，会多打一次「全部视图」的请求
    const [activeTab, setActiveTab] = useState<'all' | 'mine'>(
        () => readPageTabPreference(RESOURCE_CALENDAR_TAB_PREFERENCE_KEY, RESOURCE_CALENDAR_TAB_VALUES) ?? 'all',
    );
    const [keyword, setKeyword] = useState('');
    const deferredKeyword = useDeferredValue(keyword.trim());
    const [createOpen, setCreateOpen] = useState(false);
    const [modalMode, setModalMode] = useState<ViewModalMode>('create');
    const [editingViewId, setEditingViewId] = useState<string | null>(null);
    const [editingViewDetail, setEditingViewDetail] = useState<ScheduleView | null>(null);
    const [editLoadingViewId, setEditLoadingViewId] = useState<string | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<ScheduleView | null>(null);
    const [initialSelectOptions, setInitialSelectOptions] = useState<PeopleGroupOption[]>([]);
    const [formState, setFormState] = useState<CreateViewFormState>(() => initialCreateFormState());
    const [viewNameColumnWidth, setViewNameColumnWidth] = useState(VIEW_NAME_COLUMN_WIDTH);
    const viewNameColumnResizeRef = useRef<{ startX: number; startWidth: number } | null>(null);
    const { page, pageSize, onChange: onPaginationChange, syncTotal } = useListPagination(
        JSON.stringify([currentSpaceId, activeTab, deferredKeyword]),
        undefined,
        readResourceCalendarPageSize,
    );
    usePublishPageSnapshot({
        filters: { tab: activeTab, keyword: deferredKeyword },
        read: { unavailable: '现有工具未提供资源日历视图目录' },
    }, !viewId);
    const viewsQuery = useScheduleViewsQuery({
        spaceId: currentSpaceId,
        tab: activeTab,
        keyword: deferredKeyword,
        page,
        pageSize,
    });
    const viewTotal = viewsQuery.data?.total ?? 0;
    const viewPageCount = Math.max(1, Math.ceil(viewTotal / pageSize));
    const safePage = Math.min(page, viewPageCount);
    useEffect(() => {
        if (!viewsQuery.isFetching && viewsQuery.data) syncTotal(viewsQuery.data.total);
    }, [viewsQuery.isFetching, viewsQuery.data, syncTotal]);
    const createViewMutation = useCreateScheduleViewMutation();
    const updateViewMutation = useUpdateScheduleViewMutation();
    const deleteViewMutation = useDeleteScheduleViewMutation();
    const setViewPinMutation = useSetScheduleViewPinMutation();
    const views = useMemo(
        () => sortScheduleViewsWithPinnedFirst(
            viewsQuery.data?.list ?? [],
            viewsQuery.data?.pinnedViews ?? [],
        ),
        [viewsQuery.data?.list, viewsQuery.data?.pinnedViews],
    );

    useEffect(() => {
        if (previousSpaceIdRef.current === currentSpaceId) return;
        previousSpaceIdRef.current = currentSpaceId;
        if (!viewId || !currentSpaceId) return;
        navigate(`/project-space/resource-calendar?spaceId=${encodeURIComponent(currentSpaceId)}`, { replace: true });
    }, [currentSpaceId, navigate, viewId]);

    const fallbackPeopleRangeIds = modalMode === 'edit' && editingViewDetail ? getScheduleViewPeopleValues(editingViewDetail) : [];
    const fallbackVisibleMemberIds = modalMode === 'edit' && editingViewDetail
        ? getScheduleViewMemberValues(editingViewDetail.readUsers, editingViewDetail.readGroups)
        : [];
    const fallbackDateRange = modalMode === 'edit' && editingViewDetail ? getScheduleViewDateRange(editingViewDetail) : null;
    const effectivePeopleRangeIds = formState.peopleRangeIds.length > 0 ? formState.peopleRangeIds : fallbackPeopleRangeIds;
    const effectiveVisibleMemberIds = formState.visibleMemberIds.length > 0 ? formState.visibleMemberIds : fallbackVisibleMemberIds;
    const effectiveDateRange = formState.dateRange ?? fallbackDateRange;
    const canSubmitView = Boolean(formState.name.trim())
        && effectivePeopleRangeIds.length > 0
        && Boolean(effectiveDateRange)
        && (formState.visibility === 'space' || effectiveVisibleMemberIds.length > 0);
    const canSaveModal = modalMode === 'edit' ? Boolean(formState.name.trim()) : canSubmitView;

    const handleConfirmDeleteView = async () => {
        if (!deleteTarget) return;
        await deleteViewMutation.mutateAsync(deleteTarget.id);
        showNotification({ type: 'success', message: '视图已删除' });
        setDeleteTarget(null);
    };

    const handleCloseDeleteView = () => {
        if (!deleteViewMutation.isPending) setDeleteTarget(null);
    };

    const handleToggleViewPin = useCallback(async (view: ScheduleView) => {
        const nextPinned = !view.isPinned;
        try {
            await setViewPinMutation.mutateAsync({ id: view.id, pinned: nextPinned });
            showNotification({
                type: 'success',
                message: `${view.name}已${nextPinned ? '置顶' : '取消置顶'}`,
            });
        } catch (error) {
            showNotification({
                type: 'error',
                message: error instanceof Error
                    ? error.message
                    : `${nextPinned ? '置顶' : '取消置顶'}失败，请稍后重试`,
            });
        }
    }, [setViewPinMutation]);

    const resetViewModal = () => {
        setCreateOpen(false);
        setModalMode('create');
        setEditingViewId(null);
        setEditingViewDetail(null);
        setInitialSelectOptions([]);
        setFormState(initialCreateFormState());
    };

    const openCreateModal = () => {
        setModalMode('create');
        setEditingViewId(null);
        setEditingViewDetail(null);
        setInitialSelectOptions([]);
        setFormState(initialCreateFormState());
        setCreateOpen(true);
    };

    const handleEditView = async (view: ScheduleView) => {
        setEditLoadingViewId(view.id);
        try {
            const detail = await fetchScheduleView(view.id);
            setModalMode('edit');
            setEditingViewId(detail.id);
            setEditingViewDetail(detail);
            setInitialSelectOptions(getScheduleViewInitialOptions(detail));
            setFormState(buildFormStateFromScheduleView(detail));
            setCreateOpen(true);
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '视图加载失败' });
        } finally {
            setEditLoadingViewId(null);
        }
    };

    const handleSaveView = async () => {
        if (!currentSpaceId) return;
        if (modalMode === 'create' && !canSubmitView) {
            showNotification({ type: 'warning', message: '请完善视图名称、人员范围和时间范围' });
            return;
        }
        const collaborators = splitSchedulePeopleGroupValues(formState.collaboratorIds);
        const payload = {
            name: formState.name.trim(),
            visibility: formState.visibility === 'space' ? 'all' : 'custom',
            writeUserIds: collaborators.userIds,
            writeGroupIds: collaborators.groupIds,
        } as {
            name: string;
            visibility: 'all' | 'custom';
            filter?: {
                timeRangeStart: string;
                timeRangeEnd: string;
                scopePersonIds: string[];
                scopeGroupIds: string[];
            };
            readUserIds?: string[];
            readGroupIds?: string[];
            writeUserIds: string[];
            writeGroupIds: string[];
        };
        if (effectiveDateRange && effectivePeopleRangeIds.length > 0) {
            const peopleRange = splitSchedulePeopleGroupValues(effectivePeopleRangeIds);
            payload.filter = {
                timeRangeStart: effectiveDateRange[0].format('YYYY-MM-DD'),
                timeRangeEnd: effectiveDateRange[1].format('YYYY-MM-DD'),
                scopePersonIds: peopleRange.userIds,
                scopeGroupIds: peopleRange.groupIds,
            };
        }
        if (formState.visibility === 'members') {
            const visibleMembers = splitSchedulePeopleGroupValues(effectiveVisibleMemberIds);
            payload.readUserIds = visibleMembers.userIds;
            payload.readGroupIds = visibleMembers.groupIds;
        } else {
            payload.readUserIds = [];
            payload.readGroupIds = [];
        }
        if (modalMode === 'edit' && editingViewId) {
            await updateViewMutation.mutateAsync({ id: editingViewId, input: payload });
            showNotification({ type: 'success', message: '视图已保存' });
        } else {
            await createViewMutation.mutateAsync({
                ...payload,
                spaceId: currentSpaceId,
            });
            showNotification({ type: 'success', message: '视图已创建' });
        }
        resetViewModal();
    };

    const handleCancelCreate = () => {
        resetViewModal();
    };

    const listSearch = searchParams.toString();
    const listPath = `/project-space/resource-calendar${listSearch ? `?${listSearch}` : ''}`;

    const handleViewNameColumnResizeStart = (event: MouseEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();
        viewNameColumnResizeRef.current = {
            startX: event.clientX,
            startWidth: viewNameColumnWidth,
        };
        const originalCursor = document.body.style.cursor;
        const originalUserSelect = document.body.style.userSelect;
        document.body.style.cursor = 'col-resize';
        document.body.style.userSelect = 'none';
        const handleResizeMove = (moveEvent: globalThis.MouseEvent) => {
            const resizeState = viewNameColumnResizeRef.current;
            if (!resizeState) return;
            const nextWidth = Math.min(
                VIEW_NAME_COLUMN_MAX_WIDTH,
                Math.max(VIEW_NAME_COLUMN_MIN_WIDTH, resizeState.startWidth + moveEvent.clientX - resizeState.startX),
            );
            setViewNameColumnWidth(nextWidth);
        };
        const handleResizeEnd = () => {
            viewNameColumnResizeRef.current = null;
            document.body.style.cursor = originalCursor;
            document.body.style.userSelect = originalUserSelect;
            window.removeEventListener('mousemove', handleResizeMove);
            window.removeEventListener('mouseup', handleResizeEnd);
        };
        window.addEventListener('mousemove', handleResizeMove);
        window.addEventListener('mouseup', handleResizeEnd);
    };

    const allColumns = useScheduleViewListColumns({
        listSearch,
        viewNameColumnWidth,
        editLoadingViewId,
        deletePending: deleteViewMutation.isPending,
        pinPending: setViewPinMutation.isPending,
        pinningViewId: setViewPinMutation.variables?.id,
        onEditView: (view) => void handleEditView(view),
        onDeleteView: setDeleteTarget,
        onToggleViewPin: (view) => void handleToggleViewPin(view),
        onViewNameColumnResizeStart: handleViewNameColumnResizeStart,
    });

    const columns = [
        ...columnConfig.order.filter(key => key === 'name' || columnConfig.visible.includes(key))
            .flatMap(key => allColumns.filter(column => column.id === key)),
        ...allColumns.filter(column => column.id === 'actions'),
    ];

    if (viewId) {
        return (
            <ResourceCalendarBoard
                viewId={viewId}
                spaceId={currentSpaceId}
                onBack={() => navigate(listPath)}
            />
        );
    }

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <PageHeader
                    title="资源日历"
                    showIcon={false}
                    variant="management"
                    className={styles.header}
                />

            <div className={`${styles.body} ${tableHeaderStyles.container}`}>
                <section className={`${MANAGEMENT_LIST_SECTION_CLASS_NAME} !gap-3 !border-0 !px-0 !pt-0 !pb-0 !bg-transparent`}>
                    <div className="flex flex-wrap items-center justify-between gap-3">
                        <Tabs
                            type="primary"
                            size={MANAGEMENT_PRIMARY_TAB_SIZE}
                            value={activeTab}
                            removeTabsPx
                            removeAnimation
                            classNames={VIEW_MANAGEMENT_PRIMARY_TAB_CLASS_NAMES}
                            onChange={(nextValue) => {
                                if (nextValue === 'all' || nextValue === 'mine') {
                                    setActiveTab(nextValue);
                                    savePageTabPreference(RESOURCE_CALENDAR_TAB_PREFERENCE_KEY, nextValue);
                                }
                            }}
                        >
                            <Tabs.List>
                                {tabs.map((tab) => (
                                    <Tabs.Tab key={tab.key} value={tab.key}>
                                        {tab.label}
                                    </Tabs.Tab>
                                ))}
                            </Tabs.List>
                        </Tabs>

                        <div className="flex min-w-0 items-center gap-3">

                            <CreateButton iconSize={14} size="xs" h={32} px={12} radius={99} onClick={openCreateModal}>新建视图</CreateButton>
                        </div>
                    </div>

                    <div className="flex flex-wrap items-center gap-2">
                            <SearchInput
                                className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                                styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                                iconVariant="management-list"
                                value={keyword}
                                onChange={(event) => setKeyword(event.target.value)}
                                onClear={() => setKeyword('')}
                                placeholder="搜索视图名称"
                                aria-label="搜索资源日历视图"
                                size="xs"
                                h={32}
                            />
                        <div className="ms-auto flex items-center gap-1">
                            <ColumnConfigPopover key={`${currentSpaceId}:${currentUserId}`} columns={SCHEDULE_VIEW_COLUMNS}
                                value={columnConfig} defaultValue={SCHEDULE_VIEW_DEFAULT_COLUMNS}
                                requiredKeys={['name']} onChange={setColumnConfig} iconOnly />
                        </div>
                    </div>
                    <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
                        <DataTable
                            data={views}
                            columns={columns}
                            getRowId={(view) => view.id}
                            loading={viewsQuery.isPending}
                            loadingVariant="skeleton"
                            empty={<EmptyState label="暂无资源日历视图" />}
                            minTableWidth={columns.reduce((sum, column) => sum + Number(column.meta?.width ?? 160), 0)}
                            stickyHeader
                            bordered
                            surface={false}
                            hoverable={false}
                            rowClassName={`${styles.listRow} cursor-pointer`}
                            onRowClick={({ row }) => navigate(`/project-space/resource-calendar/${encodeURIComponent(row.original.id)}${listSearch ? `?${listSearch}` : ''}`)}
                            className="resource-calendar-view-table codrive-v5-view-table !flex !h-full !min-h-0 !flex-1 !flex-col !rounded-none !border-0 [--color-bg-card:transparent]"
                            bodyClassName="!min-h-0 !flex-1 !overflow-auto"
                            tableClassName={`${MANAGEMENT_DATA_TABLE_CLASS_NAME} ${tableHeaderStyles.table}`}
                        />
                        {viewTotal > 0 ? (
                            <DataTablePagination
                                bordered
                                className="shrink-0 justify-between border-[var(--color-line-divider-strong,var(--app-border))] px-2 pt-2 pb-0"
                                start={(
                                    <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                        共 {viewTotal} 个视图
                                    </span>
                                )}
                                end={(
                                    <GateSelect
                                        data={RESOURCE_CALENDAR_VIEW_PAGE_SIZE_OPTIONS}
                                        value={String(pageSize)}
                                        allowDeselect={false}
                                        size="sm"
                                        className="w-[104px]"
                                        classNames={{
                                            wrapper: '!w-[104px]',
                                            input: '!h-8 !rounded-[8px] !border-0 !bg-[var(--color-bg-secondary,var(--app-surface-alt))] !px-3 !text-[12px] !font-medium !text-[var(--color-text-text-primary,var(--app-text))]',
                                        }}
                                        onChange={(value: string | null) => {
                                            const nextPageSize = Number(value) || 20;
                                            onPaginationChange(1, nextPageSize);
                                            savePageTabPreference(
                                                RESOURCE_CALENDAR_PAGE_SIZE_PREFERENCE_KEY,
                                                String(nextPageSize),
                                            );
                                        }}
                                    />
                                )}
                                pagination={{
                                    total: viewPageCount,
                                    value: safePage,
                                    size: 'sm',
                                    className: 'resource-calendar-view-pagination',
                                    classNames: {
                                        root: '!flex !items-center !gap-1',
                                        control: '!flex !h-8 !min-w-8 !items-center !justify-center !rounded-full !px-0 !text-[13px] !font-medium !leading-none data-[active=true]:!bg-[var(--color-bg-secondary,var(--app-surface-alt))] data-[active=true]:!text-[var(--color-text-text-primary,var(--app-text))]',
                                        dots: '!flex !h-8 !min-w-8 !items-center !justify-center !px-0 !text-[13px] !leading-none',
                                    },
                                    onChange: (nextPage) => onPaginationChange(nextPage, pageSize),
                                }}
                            />
                        ) : null}
                    </div>
                </section>
            </div>
            </div>

            <ScheduleViewFormModal
                open={createOpen}
                mode={modalMode}
                formState={formState}
                spaceId={currentSpaceId}
                initialSelectOptions={initialSelectOptions}
                canSave={canSaveModal}
                saving={createViewMutation.isPending || updateViewMutation.isPending}
                onCancel={handleCancelCreate}
                onSave={() => void handleSaveView()}
                onFormStateChange={setFormState}
            />
            <DeleteScheduleViewModal
                open={Boolean(deleteTarget)}
                targetName={deleteTarget?.name ?? ''}
                pending={deleteViewMutation.isPending}
                onCancel={handleCloseDeleteView}
                onConfirm={() => void handleConfirmDeleteView()}
            />
        </div>
    );
}
