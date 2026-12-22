import { filterFields, useQueryUsage } from '@/lib/analytics/queryUsage';
import { listRead } from '@/views/codrive-agent/context/pageRead';
import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { useListOperationFeedback } from './useListOperationFeedback';
import { ManagementColumnTitle } from './ManagementColumnTitle';
import { requirementTimeKind } from './requirementListPresentation';
import { RequirementStatusPreview } from './RequirementStatusPreview';
import { RequirementScheduleCell } from './RequirementScheduleCell';
import type { QueryViewNodeSchedule } from './queryViewPageModel';
import { InlineLoading } from '@/ui/InlineLoading';
import { AppliedFilterSummary } from './AppliedFilterSummary';
import managementTableStyles from './ManagementTableHeader.module.css';
import './RequirementOverlayTheme.css';
import { resolveColumnPins, orderPinnedColumns, columnPinningPaused } from './columnConfigModel';
import { IconDeviceFloppy } from '@/ui/icons';
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode, type RefObject } from 'react';
import { useEntitySearch } from './useEntitySearch';
import { useResizeObserver, useMediaQuery } from '@mantine/hooks';
import { useLocation, useNavigate } from 'react-router-dom';
import { Table } from 'antd';
import { DeleteOutlined, TagsOutlined } from '@ant-design/icons';
import {
    Button as GateButton,
    Alert as GateAlert,
    Loading,
    Select as GateSelect,
    showNotification,
} from '@gate/gate-ui';
import type { ColumnsType } from 'antd/es/table';
import { AdvancedFilterPopover } from './AdvancedFilterPopover';
import { ColumnConfigPopover } from './ColumnConfigPopover';
import { RequirementColumnConfigPopover } from './RequirementColumnConfigPopover';
import { RequirementSortPopover } from './RequirementSortPopover';
import { RequirementGroupPopover } from './RequirementGroupPopover';
import { EntityGroupContent, EntityGroupHeader, EntityGroupLoadStatus } from './EntityGroupRows';
import { normalizeGroupFields, ENTITY_GROUP_LEAF_PAGE_SIZE } from './entityGroupModel';
import { useEntityCursorGrouping, type EntityGroupedDisplayRow } from './useEntityCursorGrouping';
import { EntityViewTabs } from './EntityViewTabs';
import { ResizableTableHeaderCell, type ResizableTableHeaderCellProps } from './ResizableTableHeaderCell';
import { SaveManagedEntityViewModal } from './SaveManagedEntityViewModal';
import { SharedEntityViewReadOnlyNotice } from './SharedEntityViewReadOnlyNotice';
import { ManagementSaveViewIcon } from './ManagementToolbarIcons';
import {
    MANAGEMENT_ANT_TABLE_CLASS_NAME,
    MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
    MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME,
    MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME,
} from './managementListStyles';
import { ManagementListPagination } from './ManagementListPagination';
import { buildAntdTableSkeleton, ManagementListCardSkeleton, SearchInput, Tag as CodriveTag } from '@/ui';
import managementLayoutStyles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import { EmptyState } from '@/ui/EmptyState';
import { wasErrorToastShown } from '@/utils/errorToast';
import { readPageTabPreference, savePageTabPreference } from '@/utils/pageTabPreference';
import { isPlainLeftClick } from '@/utils/linkClick';
import { RequirementTitleCell } from './RequirementTitleCell';
import {
    applyEntityListPreferences,
    clearEntityListPreferences,
    loadEntityListPreferences,
    saveEntityListPreferences,
    type EntityListPreferenceContext,
} from './entityListPreferenceStorage';
import {
    areEntityViewConfigsEqual,
    buildEntityListQueryKey,
    canDeleteEntityView,
    canEditEntityView,
    canShowEntityViewSaveAction,
    doesEntityViewConfigUseCurrentUser,
    getEntityRowKey,
    isEntityListQueryReady,
    isRequestedEntityViewPending,
    normalizeEntityFilter,
    normalizeEntityViewConfig,
    omitEntityViewKeyword,
    resolveEntityListViews,
    shouldShowEntityViewUnsavedTag,
} from './advancedEntityModel';
import {
    buildEntityColumnWidthStorageKey,
    loadEntityColumnWidths,
    saveEntityColumnWidths,
} from './columnWidthStorage';
import type {
    EntityColumnDef,
    EntityListConfig,
    EntityQueryResponse,
    EntitySortRule,
    EntityView,
    EntityViewConfig,
    EntityViewContext,
    FilterGroup,
} from './advancedEntityTypes';

type EntityListDisplayRow<Row> = EntityGroupedDisplayRow<Row> | { kind: 'entity'; id: string; row: Row; leafId: '__ungrouped__' };

/**
 * 详情抽屉打开时，对应那一行的底色 —— 与 hover 用同一个 token，
 * 让「正在看哪一条」在列表里可见。
 *
 * 局部追加而不是写进 MANAGEMENT_ANT_TABLE_CLASS_NAME：那个常量项目管理等页面也在消费，
 * 它们没有这个类名，不该被牵连。
 */
const ACTIVE_ROW_CLASS_NAME =
    '[&_.ant-table-tbody>tr.advanced-entity-list-row-active>td]:!bg-[var(--color-bg-secondary,var(--app-accent-soft))]';

type AdvancedEntityListPageProps<Row extends object> = {
    config: EntityListConfig<Row>;
    spaceId?: string | null;
    currentUserId?: string;
    currentUserName?: string;
    refreshKey?: string | number;
    primaryAction?: ReactNode;
    columnConfigIconOnly?: boolean;
    onRowClick?: (row: Row, rows: Row[], participantRole?: string) => void;
    onRequirementScheduleClick?: (row: Row, rows: Row[], nodeId: string) => void;
    /**
     * 行的独立详情地址。传入后：⌘/Ctrl 点击或中键点击整行在新标签页打开该地址，
     * 首列内容渲染为真实链接（支持右键「在新标签页中打开」）；普通单击仍走 onRowClick。
     */
    getRowHref?: (row: Row) => string;
    /** 当前在详情抽屉里打开的那一行，列表里给它和 hover 一样的底色 */
    activeRowId?: string | null;
    /** One-shot Cmd+K handoff. It is applied on top of the opened view without mutating that saved view. */
    initialCommandSearch?: {
        keyword?: string;
        statuses?: string[];
        priorities?: string[];
        personId?: string;
        personName?: string;
    };
    className?: string;
};

export function AdvancedEntityListPage<Row extends object>({
    config,
    spaceId,
    currentUserId,
    currentUserName,
    refreshKey,
    primaryAction,
    columnConfigIconOnly,
    onRowClick,
    onRequirementScheduleClick,
    getRowHref,
    activeRowId,
    initialCommandSearch,
    className,
}: AdvancedEntityListPageProps<Row>) {
    const navigate = useNavigate();
    const location = useLocation();
    const requestedViewId = useMemo(
        () => new URLSearchParams(location.search).get('viewId'),
        [location.search],
    );
    const tabPreferenceKey = `entity-view:${config.entity}`;
    const allowedTabIds = useMemo(
        () => config.entity === 'requirements' ? config.systemViews.map((view) => view.id) : undefined,
        [config.entity, config.systemViews],
    );
    const rememberedViewId = useMemo(
        () => readPageTabPreference(tabPreferenceKey, allowedTabIds),
        [tabPreferenceKey, allowedTabIds],
    );
    const preferredViewId = requestedViewId ?? rememberedViewId;
    const initialViewId = preferredViewId ?? config.defaultViewId;
    const [customViews, setCustomViews] = useState<EntityView[]>([]);
    const [viewsLoaded, setViewsLoaded] = useState(!config.views);
    const [activeViewId, setActiveViewId] = useState(initialViewId);
    const [savedConfig, setSavedConfig] = useState<EntityViewConfig>(() => normalizeListViewConfig(
        omitEntityViewKeyword(
            config.systemViews.find((view) => view.id === initialViewId)?.config ?? {},
        ),
        config.columns,
        config.groupingConfigurable,
    ));
    const [draftConfig, setDraftConfig] = useState<EntityViewConfig>(savedConfig);
    const [configViewId, setConfigViewId] = useState('');
    const [page, setPage] = useState(1);
    const [filterApplied, setFilterApplied] = useState(false);
    const [filterOpen, setFilterOpen] = useState(false);
    const filterTriggerRef = useRef<HTMLButtonElement>(null);
    const [filterEditTarget, setFilterEditTarget] = useState<{ path: number[]; trigger: HTMLButtonElement }>();
    const [filterDraft, setFilterDraft] = useState<FilterGroup | undefined>(draftConfig.filter);
    const [sortOpen, setSortOpen] = useState(false);
    const [groupOpen, setGroupOpen] = useState(false);
    const [columnsOpen, setColumnsOpen] = useState(false);
    const [saveAsOpen, setSaveAsOpen] = useState(false);
    useEffect(() => {
        setSaveAsOpen(false);

    }, [spaceId, activeViewId]);
    const [submittingView, setSubmittingView] = useState(false);
    const [toolbarQuery, setToolbarQuery] = useState<{ source: 'filter' | 'sort' | 'group'; key: string }>();
    const search = useEntitySearch();
    const { keyword, setKeyword } = search;
    const enhancedSearch = config.entity === 'requirements';
    const narrowViewport = useMediaQuery('(max-width: 768px)');
    const narrowPinViewport = useMediaQuery('(max-width: 600px)');
    const [tableViewportRef, tableViewportRect] = useResizeObserver<HTMLDivElement>();
    const [searchInteracted, setSearchInteracted] = useState(false);
    const [failedQueryKey, setFailedQueryKey] = useState<string | null>(null);
    const [searchRetry, setSearchRetry] = useState(0);
    const commandSearchAppliedRef = useRef(false);
    const [data, setData] = useState<EntityQueryResponse<Row> | null>(null);
    // Keep header directions paired with the visible response during refresh/failure.
    const [resultSort, setResultSort] = useState<EntitySortRule[]>([]);
    // 供刷新逻辑判断「是否首屏」，避免把 data 放进 effect 依赖导致重复请求
    const dataRef = useRef<EntityQueryResponse<Row> | null>(null);
    dataRef.current = data;
    const [loading, setLoading] = useState(false);
    /**
     * 非分组列表的加载同样要在「渲染期」就能判断。
     *
     * setLoading 在下面的 effect 里才置位，比渲染晚一拍；切 tab（尤其是从分组视图切到
     * 非分组视图）时 data 还是 null、loading 仍是 false，中间这一帧会闪出空状态。
     * 用 queryKey 与「已完成的 key」比对，切换的当帧即可判定为加载中。
     */
    const [loadedQueryKey, setLoadedQueryKey] = useState<string | null>(null);
    const [columnWidths, setColumnWidths] = useState<Record<string, number>>(
        () => savedConfig.columns?.widths ?? {},
    );
    const queryRef = useRef(config.query);
    const queryGroupsRef = useRef(config.queryGroups);
    const lastStartedQueryKeyRef = useRef<string>();
    // Column layout is local presentation. Keep both request identity and grouping cache
    // stable when applying columns, including while a request is already in flight.
    const { columns: layoutColumns, ...queryOptions } = draftConfig;
    const requestColumns = enhancedSearch ? undefined : layoutColumns;
    const queryConfig = useMemo<EntityViewConfig>(() => ({
        ...queryOptions,
        columns: requestColumns,
        keyword: search.queryKeyword,
    }), [search.queryKeyword, requestColumns, queryOptions.baseView, queryOptions.filter,
        queryOptions.sort, queryOptions.groupBy, queryOptions.colorBy, queryOptions.includeClosed,
        queryOptions.pageSize, queryOptions.density, queryOptions.schemaVersion]);

    queryRef.current = config.query;
    queryGroupsRef.current = config.queryGroups;

    const viewContext = useMemo<EntityViewContext>(() => ({
        spaceId,
        currentUserId,
        currentUserName,
    }), [currentUserId, currentUserName, spaceId]);

    const refreshViews = useCallback(async () => {
        if (!config.views) {
            setViewsLoaded(true);
            return [];
        }
        try {
            const views = await config.views.fetch(viewContext);
            setCustomViews(views);
            return views;
        } catch (error) {
            setCustomViews([]);
            if (!wasErrorToastShown(error)) {
                showNotification({
                    type: 'error',
                    message: error instanceof Error ? error.message : '视图加载失败',
                });
            }
            return [];
        } finally {
            setViewsLoaded(true);
        }
    }, [config.views, viewContext]);

    useEffect(() => {
        void refreshViews();
    }, [refreshViews]);

    const allViews = useMemo(() => resolveEntityListViews(
        config.systemViews,
        customViews,
        {
            showSavedViewsInList: config.showSavedViewsInList,
            savedViewsReplaceSystemViews: config.savedViewsReplaceSystemViews,
            savedViewsLoaded: viewsLoaded,
        },
    ), [
        config.savedViewsReplaceSystemViews,
        config.showSavedViewsInList,
        config.systemViews,
        customViews,
        viewsLoaded,
    ]);
    useEffect(() => {
        if (!viewsLoaded) return;
        if (requestedViewId && allViews.some((view) => view.id === requestedViewId)) {
            savePageTabPreference(tabPreferenceKey, requestedViewId, allowedTabIds);
            return;
        }
        if (!requestedViewId) {
            const rememberedViewId = readPageTabPreference(tabPreferenceKey, allowedTabIds);
            if (!rememberedViewId || !allViews.some((view) => view.id === rememberedViewId)) return;
            const nextSearchParams = new URLSearchParams(location.search);
            nextSearchParams.set('viewId', rememberedViewId);
            navigate({
                pathname: location.pathname,
                search: `?${nextSearchParams.toString()}`,
            }, { replace: true, state: location.state });
            return;
        }
        const nextSearchParams = new URLSearchParams();
        if (spaceId) nextSearchParams.set('spaceId', spaceId);
        navigate({
            pathname: `/project-space/view-management/${requestedViewId}`,
            search: nextSearchParams.size > 0 ? `?${nextSearchParams.toString()}` : '',
        }, { replace: true });
    }, [allViews, allowedTabIds, location.pathname, location.search, location.state, navigate, requestedViewId, spaceId, tabPreferenceKey, viewsLoaded]);
    const activeView = allViews.find((view) => view.id === activeViewId) ?? allViews[0];
    usePublishPageSnapshot({ viewId: activeView?.id, viewEntity: config.entity,
        read: listRead(config.entity, queryConfig, spaceId, activeView && !activeView.isSystem && configViewId === activeView.id &&
            !queryConfig.keyword && JSON.stringify(draftConfig) === JSON.stringify(savedConfig) ? activeView.id : undefined),
        filters: { baseView: queryConfig.baseView,
        keyword: queryConfig.keyword, filter: queryConfig.filter, sort: queryConfig.sort, groupBy: queryConfig.groupBy } });
    const columnWidthStorageKey = useMemo(
        () => buildEntityColumnWidthStorageKey(
            config.columnWidthStorageVersion
                ? `${config.entity}.${config.columnWidthStorageVersion}`
                : config.entity,
            spaceId,
            activeView?.id,
        ),
        [activeView?.id, config.columnWidthStorageVersion, config.entity, spaceId],
    );
    const canEditActiveView = canEditEntityView(activeView);
    const canDeleteActiveView = canDeleteEntityView(activeView);
    const showSaveAction = Boolean(config.allowSaveSystemViews && activeView?.isSystem) || canShowEntityViewSaveAction(activeView);
    const isDirty = !areEntityViewConfigsEqual(draftConfig, savedConfig);
    const pageSize = draftConfig.pageSize ?? 20;
    const requestedViewPending = isRequestedEntityViewPending({
        showSavedViewsInList: config.showSavedViewsInList,
        requestedViewId: preferredViewId ?? null,
        systemViews: config.systemViews,
        customViews,
        viewsLoaded,
        activeViewId,
        configViewId,
    });
    const queryReady = isEntityListQueryReady({
        activeViewId: activeView?.id,
        configViewId,
        requestedViewPending,
    }) && search.ready;
    const queryCurrentUserId = doesEntityViewConfigUseCurrentUser(draftConfig, config.fields)
        ? currentUserId
        : undefined;
    const groupableFields = config.groupingConfigurable === false
        ? []
        : config.fields.filter((field) => field.groupable);
    const groupBy = normalizeGroupFields(queryConfig.groupBy, groupableFields);
    // 结构性标识：视图 / 筛选 / 分页等真正改变列表内容的因素，不含 refreshKey
    const structuralQueryKey = buildEntityListQueryKey({
        entity: config.entity,
        viewId: activeView?.id,
        spaceId,
        currentUserId: queryCurrentUserId,
        config: queryConfig,
        page,
        pageSize,
        fields: config.fields,
    });
    // 完整标识：额外带上 refreshKey，用于非分组模式的请求去重
    const queryKey = `${structuralQueryKey}::refresh=${refreshKey ?? ''}::retry=${searchRetry}`;
    const rowId = useCallback(
        (row: Row, _index: number) => getEntityRowKey(config.rowKey, row),
        [config.rowKey],
    );
    const loadRows = useCallback(async (
        path: import('./advancedEntityTypes').EntityGroupPathSegment[],
        cursor?: string,
    ) => {
        if (!activeView) throw new Error('当前视图尚未就绪');
        const response = await queryRef.current({
            viewId: activeView.id,
            spaceId,
            currentUserId: queryCurrentUserId,
            config: queryConfig,
            pageSize: ENTITY_GROUP_LEAF_PAGE_SIZE,
            cursor,
            groupMode: 'combination',
            groupPath: path,
        });
        return {
            rows: response.list,
            total: response.total,
            pageSize: response.pageSize,
            hasMore: response.hasMore === true,
            nextCursor: response.nextCursor,
        };
    }, [activeView, queryConfig, queryCurrentUserId, spaceId]);
    const loadGroups = useCallback(async () => {
        if (!activeView || !queryGroupsRef.current) {
            throw new Error('当前列表尚未接入分组查询');
        }
        return queryGroupsRef.current({
            groupMode: 'combination',
            viewId: activeView.id,
            spaceId,
            currentUserId: queryCurrentUserId,
            config: queryConfig,
        });
    }, [activeView, queryConfig, queryCurrentUserId, spaceId]);
    const cursorList = useEntityCursorGrouping<Row>({
        enabled: Boolean(activeView && queryReady && groupBy.length > 0),
        groupBy,
        fields: config.fields,
        // 结构变化才清空重载；refreshKey 递增（如关闭详情抽屉）走静默刷新，不清空、不显示 loading
        resetKey: structuralQueryKey,
        silentRefreshKey: refreshKey,
        getRowId: rowId,
        loadGroups,
        loadRows,
    });

    useEffect(() => {
        if (allViews.length === 0) return;
        if (
            !viewsLoaded
            && preferredViewId
            && !config.systemViews.some((view) => view.id === preferredViewId)
        ) return;
        const preferredExists = preferredViewId && allViews.some((view) => view.id === preferredViewId);
        const activeExists = allViews.some((view) => view.id === activeViewId);
        const nextViewId = preferredExists
            ? preferredViewId
            : activeExists
                ? activeViewId
                : allViews[0].id;
        if (nextViewId !== activeViewId) setActiveViewId(nextViewId);
    }, [activeViewId, allViews, config.systemViews, preferredViewId, viewsLoaded]);

    const normalizationVersion = config.fields.filter(field => field.normalizationVersion)
        .map(field => `${field.key}:${field.normalizationVersion}`).sort().join('|');

    useEffect(() => {
        if (!activeView) return;
        const nextSavedConfig = normalizeListViewConfig(
            omitEntityViewKeyword(activeView.config),
            config.columns,
            config.groupingConfigurable,
        );
        const listPreferences = config.persistTemporaryFilters
            ? loadEntityListPreferences(buildListPreferenceContext(activeView.id), {
                fields: config.fields,
                columns: config.columns,
                columnVisibilityMigration: activeView.isSystem ? config.columnVisibilityMigration : undefined,
            })
            : undefined;
        let nextDraftConfig = normalizeListViewConfig(
            applyEntityListPreferences(nextSavedConfig, listPreferences),
            config.columns,
            config.groupingConfigurable,
        );
        if (!commandSearchAppliedRef.current && initialCommandSearch) {
            const commandConditions: FilterGroup['children'] = [];
            if (initialCommandSearch.statuses?.length) commandConditions.push({ type: 'condition', field: 'status', op: 'in', value: initialCommandSearch.statuses });
            if (initialCommandSearch.priorities?.length) commandConditions.push({ type: 'condition', field: 'priority', op: 'in', value: initialCommandSearch.priorities });
            if (initialCommandSearch.personId) commandConditions.push({
                type: 'condition', field: 'user', op: 'in', value: [initialCommandSearch.personId],
                dicts: initialCommandSearch.personName ? { [initialCommandSearch.personId]: initialCommandSearch.personName } : undefined,
            });
            if (commandConditions.length) {
                const commandFilter: FilterGroup = { type: 'group', logic: 'and', children: commandConditions };
                nextDraftConfig = { ...nextDraftConfig, filter: nextDraftConfig.filter ? { type: 'group', logic: 'and', children: [nextDraftConfig.filter, commandFilter] } : commandFilter };
            }
            commandSearchAppliedRef.current = true;
        }
        setFilterApplied(false);
        setToolbarQuery(undefined);
        setSavedConfig(nextSavedConfig);
        setDraftConfig(nextDraftConfig);
        setFilterDraft(nextDraftConfig.filter);
        setKeyword(!commandSearchAppliedRef.current || !initialCommandSearch ? '' : initialCommandSearch.keyword ?? '');
        setPage(1);
        setConfigViewId(activeView.id);
    }, [
        activeView?.id,
        config.columns,
        config.columnVisibilityMigration,
        config.entity,
        config.groupingConfigurable,
        config.persistTemporaryFilters,
        normalizationVersion,
        currentUserId,
        initialCommandSearch,
        spaceId,
    ]);

    const updateDraft = (updater: (current: EntityViewConfig) => EntityViewConfig) => {
        setDraftConfig((current) => normalizeListViewConfig(
            updater(current),
            config.columns,
            config.groupingConfigurable,
        ));
        setPage(1);
    };

    useEffect(() => {
        if (!config.persistTemporaryFilters || !activeView || configViewId !== activeView.id) return;
        saveEntityListPreferences(buildListPreferenceContext(activeView.id), {
            filter: draftConfig.filter ?? null,
            sort: draftConfig.sort ?? null,
            groupBy: draftConfig.groupBy ?? null,
            columns: draftConfig.columns ?? null,
            pageSize: draftConfig.pageSize ?? null,
        });
    }, [
        activeView?.id,
        config.entity,
        config.persistTemporaryFilters,
        configViewId,
        currentUserId,
        draftConfig.columns,
        draftConfig.filter,
        draftConfig.groupBy,
        draftConfig.pageSize,
        draftConfig.sort,
        spaceId,
    ]);

    useEffect(() => {
        if (!activeView || !queryReady || groupBy.length > 0) return;
        if (lastStartedQueryKeyRef.current === queryKey) return;
        lastStartedQueryKeyRef.current = queryKey;
        setFailedQueryKey(null);
        let cancelled = false;
        // 只有首屏（还没有任何数据）才显示 loading。
        // 后续重拉（关闭详情抽屉、切页、改筛选）走静默刷新：旧数据留在原地，
        // 新数据到了直接替换，避免列表整体闪一下 loading。
        if (dataRef.current === null) setLoading(true);
        void queryRef.current({
            viewId: activeView.id,
            spaceId,
            currentUserId: queryCurrentUserId,
            config: queryConfig,
            page,
            pageSize,
        }).then((response) => {
            if (!cancelled) {
                setData(response);
                setResultSort(queryConfig.sort ?? []);
                setLoadedQueryKey(queryKey);
            }
        }).catch((error) => {
            if (!cancelled) {
                if (!enhancedSearch) setData(null);
                setFailedQueryKey(queryKey);
                setLoadedQueryKey(queryKey);
                if (!wasErrorToastShown(error)) {
                    showNotification({
                        type: 'error',
                        message: error instanceof Error ? error.message : '列表加载失败',
                    });
                }
            }
        }).finally(() => {
            if (!cancelled) setLoading(false);
        });
        return () => {
            cancelled = true;
            if (lastStartedQueryKeyRef.current === queryKey) {
                lastStartedQueryKeyRef.current = undefined;
            }
        };
    }, [activeView, enhancedSearch, groupBy.length, page, pageSize, queryConfig, queryCurrentUserId, queryKey, queryReady, spaceId]);

    useEffect(() => {
        setColumnWidths({
            ...(draftConfig.columns?.widths ?? {}),
            ...loadEntityColumnWidths(columnWidthStorageKey),
        });
    }, [columnWidthStorageKey, configViewId]);

    const handleColumnResize = useCallback((key: string, width: number) => {
        setColumnWidths((current) => {
            const next = { ...current, [key]: width };
            saveEntityColumnWidths(columnWidthStorageKey, next);
            return next;
        });
    }, [columnWidthStorageKey]);

    const buildListPreferenceContext = (viewId: string): EntityListPreferenceContext => ({
        entity: config.entity,
        spaceId,
        currentUserId,
        viewId,
    });

    const selectView = useCallback((viewId: string) => {
        // 只写 URL，不在本地乐观改 activeViewId：选中态的真源是 URL 上的 viewId，
        // 两边同时写会打架——URL 慢一帧，下面那个同步 effect 会先用旧值把 active
        // 改回去，下一帧再改回来，tab 下划线就来回弹一次。
        savePageTabPreference(tabPreferenceKey, viewId, allowedTabIds);
        const nextSearchParams = new URLSearchParams(location.search);
        nextSearchParams.set('viewId', viewId);
        navigate({
            pathname: location.pathname,
            search: `?${nextSearchParams.toString()}`,
        }, {
            replace: true,
            state: location.state,
        });
    }, [allowedTabIds, location.pathname, location.search, location.state, navigate, tabPreferenceKey]);

    const handleSaveCurrent = async () => {
        if (!activeView || !config.views) return;
        if (!canEditActiveView) {
            if (activeView.isSystem) setSaveAsOpen(true);
            return;
        }
        setSubmittingView(true);
        try {
            const updated = await config.views.update(activeView.id, {
                spaceId,
                name: activeView.name,
                visibility: activeView.visibility,
                config: omitEntityViewKeyword(draftConfig),
                nav: activeView.nav,
                collaborators: activeView.collaborators,
            }, viewContext);
            const nextConfig = normalizeListViewConfig(
                omitEntityViewKeyword(updated.config),
                config.columns,
                config.groupingConfigurable,
            );
            setSavedConfig(nextConfig);
            setDraftConfig(nextConfig);
            setFilterDraft(nextConfig.filter);
            if (config.persistTemporaryFilters) {
                clearEntityListPreferences(buildListPreferenceContext(activeView.id));
            }
            await refreshViews();
            showNotification({ type: 'success', message: '视图已保存' });
        } catch (error) {
            if (!wasErrorToastShown(error)) {
                showNotification({
                    type: 'error',
                    message: error instanceof Error ? error.message : '视图保存失败',
                });
            }
        } finally {
            setSubmittingView(false);
        }
    };

    const handleDeleteView = async () => {
        if (!activeView || !canDeleteActiveView || !config.views) return;
        try {
            await config.views.delete(activeView.id, viewContext);
            if (config.persistTemporaryFilters) {
                clearEntityListPreferences(buildListPreferenceContext(activeView.id));
            }
            const remainingViews = await refreshViews();
            const nextViewId = config.savedViewsReplaceSystemViews && remainingViews.length > 0
                ? remainingViews[0].id
                : config.defaultViewId;
            selectView(nextViewId);
            showNotification({ type: 'success', message: '视图已删除' });
        } catch (error) {
            if (!wasErrorToastShown(error)) {
                showNotification({
                    type: 'error',
                    message: error instanceof Error ? error.message : '视图删除失败',
                });
            }
        }
    };

    // Group structural changes clear old rows; only mark the new order once groups are ready.
    const displayedSort = cursorList.grouped
        ? (cursorList.groupsLoading || cursorList.groupsError ? [] : queryConfig.sort ?? [])
        : resultSort;
    // Previously saved widths must respect the readable date/schedule bounds too.
    const displayColumnWidths = useMemo(() => {
        if (config.entity !== 'requirements') return columnWidths;
        const normalized = normalizeEntityViewConfig({ ...draftConfig, columns: {
            ...draftConfig.columns!, widths: { ...draftConfig.columns?.widths, ...columnWidths },
        } }, config.columns).columns!.widths;
        const widths = { ...columnWidths };
        for (const column of config.columns) {
            if (requirementTimeKind(column.sortField ?? column.key) || ['node_schedules', 'nodeSchedules'].includes(column.key)) {
                widths[column.key] = normalized[column.key];
            }
        }
        return widths;
    }, [columnWidths, config.columns, config.entity, draftConfig]);
    const pinLayout = normalizeEntityViewConfig(draftConfig, config.columns).columns!;
    const pinnedColumns = enhancedSearch ? resolveColumnPins(pinLayout, config.columns) : [];
    const pinnedWidth = pinnedColumns.reduce((width, key) => width + (displayColumnWidths[key] ?? pinLayout.widths[key] ?? config.columns.find((column) => column.key === key)?.width ?? 160), 0);
    const pinningPaused = enhancedSearch && columnPinningPaused(narrowPinViewport ? 600 : 601, tableViewportRect.width, Number(pinnedWidth));
    const pinnedColumnKey = pinnedColumns.join('\0');
    const displayRows: EntityListDisplayRow<Row>[] = cursorList.grouped
        ? cursorList.groupedRows
        : (data?.list ?? []).map((row, index) => ({
            kind: 'entity' as const,
            id: `entity:ungrouped:${rowId(row, index)}`,
            row,
            leafId: '__ungrouped__' as const,
        }));
    const visibleEntityRows = displayRows.flatMap((record) => record.kind === 'entity' ? [record.row] : []);
    const tableColumns = useMemo<ColumnsType<EntityListDisplayRow<Row>>>(() => {
        const columnConfig = normalizeEntityViewConfig(draftConfig, config.columns).columns;
        const visible = new Set(columnConfig?.visible ?? []);
        const columnByKey = new Map(config.columns.map((column) => [column.key, column]));
        const visibleKeys = (enhancedSearch ? orderPinnedColumns(columnConfig?.order ?? [], pinnedColumns) : columnConfig?.order ?? [])
            .filter((key) => visible.has(key))
            .filter((key) => columnByKey.has(key));
        return visibleKeys.map((key, columnIndex) => {
                const column = columnByKey.get(key);
                const sort = displayedSort.find((rule) => rule.field === (column?.sortField ?? key));
                const title = column?.header ?? column?.label ?? key;
                return {
                    key,
                    title: <ManagementColumnTitle label={column?.label ?? key} direction={sort?.order}>{title}</ManagementColumnTitle>,
                    width: displayColumnWidths[key] ?? columnConfig?.widths[key] ?? column?.width ?? 160,
                    fixed: enhancedSearch ? (!pinningPaused && pinnedColumns.includes(key) ? 'left' as const : undefined) : column?.fixed,
                    // 最后一列贴右边缘：表头与单元格一起右对齐。只有一列时不生效，
                    // 否则分组行那条跨列合并的 td 也会被顶到右边
                    align: visibleKeys.length > 1 && columnIndex === visibleKeys.length - 1
                        ? ('right' as const)
                        : undefined,
                    dataIndex: key,
                    onHeaderCell: () => ({
                        columnKey: key,
                        width: displayColumnWidths[key] ?? columnConfig?.widths[key] ?? column?.width ?? 160,
                        minWidth: column?.minWidth,
                        maxWidth: column?.maxWidth,
                        resizable: true,
                        onColumnResize: handleColumnResize,
                    } as ResizableTableHeaderCellProps),
                    onCell: (record: EntityListDisplayRow<Row>) => {
                        if (record.kind === 'entity') return {};
                        return columnIndex === 0 ? { colSpan: Math.max(1, visibleKeys.length) } : { colSpan: 0 };
                    },
                    render: (_value: unknown, record: EntityListDisplayRow<Row>) => {
                        if (record.kind === 'group') {
                            return columnIndex === 0 ? (
                                <EntityGroupHeader
                                    node={record.node}
                                    expanded={record.expanded}
                                    onToggle={() => cursorList.toggleGroup(record.node)}
                                />
                            ) : null;
                        }
                        if (record.kind === 'status') {
                            return columnIndex === 0 ? (
                                <EntityGroupLoadStatus
                                    skeletonLoading={config.entity === 'requirements'}
                                    state={record.state}
                                    depth={record.depth}
                                    path={record.path}
                                    onLoadMore={() => cursorList.loadMore(record.leafId, record.path)}
                                    onRetry={() => cursorList.retryLeaf(record.leafId, record.path)}
                                />
                            ) : null;
                        }
                        const isRequirementTitle = config.entity === 'requirements' && key === 'title' && Boolean(getRowHref);
                        const isRequirementSchedule = config.entity === 'requirements' && ['node_schedules', 'nodeSchedules'].includes(key) && Boolean(onRequirementScheduleClick);
                        const isRequirementStatus = enhancedSearch && ['current_visible_node', 'status_text', 'statusText'].includes(key) && Boolean(onRequirementScheduleClick);
                        const content = isRequirementStatus
                            ? <RequirementStatusPreview requirementId={getEntityRowKey(config.rowKey, record.row)} label={String((record.row as { statusText?: string }).statusText || '需求状态')} onOpenNode={nodeId => onRequirementScheduleClick!(record.row, visibleEntityRows, nodeId)}>{column?.render ? column.render(record.row) : String(record.row[key as keyof Row] ?? '-')}</RequirementStatusPreview>
                            : isRequirementSchedule
                            ? <RequirementScheduleCell schedules={(record.row as { nodeSchedules?: QueryViewNodeSchedule[] }).nodeSchedules ?? []} onOpenNode={(nodeId) => onRequirementScheduleClick!(record.row, visibleEntityRows, nodeId)} />
                            : isRequirementTitle
                            ? <RequirementTitleCell title={String(record.row[key as keyof Row] ?? '')} href={getRowHref!(record.row)} />
                            : column?.render
                            ? column.render(record.row)
                            : String(record.row[key as keyof Row] ?? '-');
                        if (columnIndex > 0) return content;
                        // These cells own their links/buttons; never nest them in another link.
                        const primaryContent = getRowHref && !isRequirementTitle && !isRequirementStatus && !(config.entity === 'requirements' && (['requirement_no', 'summary', 'node_schedules', 'nodeSchedules', 'PM', 'PD', 'DEV', 'QC', 'ui', 'actual_proposer', 'requirement_creator'].includes(key) || requirementTimeKind(key))) ? (
                            <a
                                href={getRowHref(record.row)}
                                className="block min-w-0 !text-inherit no-underline"
                                onClick={(event) => {
                                    // 普通单击交给行点击（打开抽屉）；其余点击由浏览器原生打开，不再冒泡到行，避免重复打开
                                    if (isPlainLeftClick(event)) event.preventDefault();
                                    else event.stopPropagation();
                                }}
                                onAuxClick={(event) => event.stopPropagation()}
                            >
                                {content}
                            </a>
                        ) : content;
                        if (!cursorList.grouped) return primaryContent;
                        return (
                            <EntityGroupContent depth={draftConfig.groupBy?.length ?? 1}>
                                {primaryContent}
                            </EntityGroupContent>
                        );
                    },
                };
            });
    }, [displayColumnWidths, config.columns, config.entity, config.rowKey, cursorList, displayedSort, draftConfig, getRowHref, onRequirementScheduleClick, visibleEntityRows, handleColumnResize, enhancedSearch, pinnedColumnKey, pinningPaused]);
    const fixedStartWidth = tableColumns.reduce((width, column) => (
        column.fixed === 'left' || column.fixed === true
            ? width + Number(column.width ?? 160)
            : width
    ), 0);

    const sortableFields = config.fields.filter((field) => field.sortable);
    const colorableFields = config.coloringConfigurable === false
        ? []
        : config.fields.filter((field) => field.colorable);
    // Attribute feedback to the action and exact query it started, not every control
    // whose conditions happen to participate in the same list request.
    const queryPending = Boolean(activeView) && queryReady && groupBy.length === 0 && loadedQueryKey !== queryKey;
    const queryOperation = useListOperationFeedback(cursorList.grouped ? cursorList.groupsLoading : queryPending, `${spaceId}:${activeViewId}`);
    const usageKey = config.entity === 'requirements' && activeView && queryReady ? activeView.id : undefined;
    const usage = useQueryUsage('requirement_list', 'requirements', usageKey, groupableFields.length ? usageKey : undefined);
    const changeFilterPanel = (open: boolean) => {
        if (open && usageKey && !filterOpen) usage.open('filter');
        setFilterOpen(open);
    };
    useEffect(() => {
        if (!usageKey || !toolbarQuery || toolbarQuery.key !== queryKey || toolbarQuery.source !== 'filter') return;
        if (cursorList.grouped) {
            if (cursorList.groupsSettled && !cursorList.groupsLoading) usage.finish(queryKey, cursorList.groupTree.some(node => node.count > 0) ? 1 : 0, Boolean(cursorList.groupsError));
        } else if (loadedQueryKey === queryKey) usage.finish(queryKey, data?.total, failedQueryKey === queryKey);
    }, [usageKey, queryKey, toolbarQuery, loadedQueryKey, failedQueryKey, data, cursorList.groupsSettled, cursorList.groupsLoading, cursorList.groupTree, cursorList.groupsError]);
    const trackToolbarQuery = (source: 'filter' | 'sort' | 'group', nextConfig: EntityViewConfig, retry = searchRetry, nextPage = 1) => {
        const normalized = normalizeListViewConfig(nextConfig, config.columns, config.groupingConfigurable);
        const key = buildEntityListQueryKey({ entity: config.entity, viewId: activeView?.id, spaceId,
            currentUserId: doesEntityViewConfigUseCurrentUser(normalized, config.fields) ? currentUserId : undefined,
            config: { ...normalized, columns: enhancedSearch ? undefined : normalized.columns },
            page: nextPage, pageSize, fields: config.fields });
        const nextKey = `${key}::refresh=${refreshKey ?? ''}::retry=${retry}`;
        if (usageKey && source === 'filter' && JSON.stringify(nextConfig.filter) !== JSON.stringify(queryConfig.filter))
            usage.apply('filter', filterFields(nextConfig.filter), nextKey, filterOpen);
        if (usageKey && source === 'group' && JSON.stringify(nextConfig.groupBy ?? []) !== JSON.stringify(queryConfig.groupBy ?? []))
            usage.apply('group', nextConfig.groupBy ?? []);
        if (nextKey !== queryKey) queryOperation.begin(source);
        setToolbarQuery({ source, key: nextKey });
    };
    const retryToolbarQuery = (source: 'filter' | 'sort' | 'group') => {
        queryOperation.begin(source);
        trackToolbarQuery(source, queryConfig, cursorList.grouped ? searchRetry : searchRetry + 1, page);
        if (cursorList.grouped) cursorList.retryGroups();
        else setSearchRetry((value) => value + 1);
    };
    const handleClearAllFilters = () => {
        setFilterDraft(undefined);
    };
    const handleClearAppliedFilters = () => {
        filterTriggerRef.current?.focus();
        trackToolbarQuery('filter', { ...queryConfig, filter: undefined });
        updateDraft((current) => ({ ...current, filter: undefined }));
        setFilterDraft(undefined);
        setFilterEditTarget(undefined);
        setFilterOpen(false);
        setFilterApplied(true);
    };
    const handleFilterDraftChange = (nextFilter: FilterGroup) => {
        setFilterDraft(nextFilter);
    };
    const handleCancelFilters = () => {
        setFilterDraft(draftConfig.filter);
        setFilterOpen(false);
    };
    const handleApplyFilters = () => {
        const appliedFilter = normalizeEntityFilter(filterDraft);
        trackToolbarQuery('filter', { ...queryConfig, filter: appliedFilter });
        updateDraft((current) => ({
            ...current,
            filter: appliedFilter,
        }));
        setFilterDraft(appliedFilter);
        setFilterApplied(true);
    };
    // 视图/列元数据就绪前列表查询根本没发出，loading 仍是 false，缺这个兜底会露出空状态
    const viewPending = !activeView || !queryReady;
    const listLoading = cursorList.grouped
        ? cursorList.groupsLoading
        : (loading || queryPending || viewPending);
    // 首屏（还没有任何行）用骨架占位，避免加载中闪出空状态
    const listSkeleton = useMemo(
        () => (listLoading && displayRows.length === 0
            ? buildAntdTableSkeleton<EntityListDisplayRow<Row>>(tableColumns)
            : null),
        [displayRows.length, listLoading, tableColumns],
    );
    const tableRefreshing = config.entity !== 'requirements' && !listSkeleton && (cursorList.grouped ? cursorList.groupsLoading : loading);

    const totalItems = data?.total ?? 0;
    const searchPending = !search.composing && (!search.ready || (cursorList.grouped ? cursorList.groupsLoading : queryPending));
    const searchFailed = search.ready && (cursorList.grouped ? Boolean(cursorList.groupsError) : failedQueryKey === queryKey);
    const toolbarOwnsQuery = (source: 'filter' | 'sort' | 'group') => toolbarQuery?.source === source && toolbarQuery.key === queryKey;
    const toolbarPending = (source: 'filter' | 'sort' | 'group') => toolbarOwnsQuery(source) && queryOperation.owns(source) && search.ready && searchPending;
    const toolbarFailed = (source: 'filter' | 'sort' | 'group') => toolbarOwnsQuery(source) && searchFailed;
    const searchOperation = useListOperationFeedback(searchPending, `${spaceId}:${activeViewId}`);
    const searchFeedbackVisible = enhancedSearch && (Boolean(keyword.trim()) || (searchInteracted && (searchPending || searchFailed)));
    const searchFeedback = search.composing ? '正在输入…'
        : searchPending ? '正在搜索…'
        : searchFailed ? '搜索失败，请重试'
        : cursorList.grouped ? '搜索完成' : `找到 ${totalItems} 条需求`;
    const pageCount = Math.max(1, Math.ceil(totalItems / pageSize));
    const safePage = Math.min(page, pageCount);

    // 视图还没就绪时整块列表都没法渲染，用列表骨架占位（原来是 min-h-56 的大转圈，
    // 与就绪后的列表高度差很多，会跳一次）
    if (requestedViewPending) {
        return <ManagementListCardSkeleton />;
    }

    return (
            <section data-requirement-list={config.entity === 'requirements' ? '' : undefined} className={`${MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME}${className ? ` ${className}` : ''}`}>
            <div className="shrink-0">
                <div className="flex items-start justify-between gap-2">
                    <EntityViewTabs
                        views={allViews}
                        activeViewId={activeViewId}
                        onChange={selectView}
                        variant="renewal"
                        density="compact"
                        className="advanced-entity-view-tabs min-w-0 flex-1"
                    />
                    {primaryAction}
                </div>
                <SharedEntityViewReadOnlyNotice
                    view={activeView}
                    currentUserId={currentUserId}
                />
                <div className={MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME}>
                    <SearchInput
                        className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                        styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                        iconVariant="management-list"
                        size="xs"
                        h={32}
                        placeholder={config.searchPlaceholder ?? (enhancedSearch ? (config.entity === 'requirements' ? '搜索需求名称 / 编号' : '搜索标题 / 编号') : '搜索需求名称')}
                        aria-label={config.searchPlaceholder ?? (enhancedSearch ? (config.entity === 'requirements' ? '搜索需求名称 / 编号' : '搜索标题 / 编号') : '搜索需求名称')}
                        htmlType={enhancedSearch ? 'search' : undefined}
                        enterKeyHint={enhancedSearch ? 'search' : undefined}
                        loading={searchOperation.owns('search') && searchPending}
                        onCompositionStart={enhancedSearch ? search.onCompositionStart : undefined}
                        onCompositionEnd={enhancedSearch ? (event) => search.onCompositionEnd(event.currentTarget.value) : undefined}
                        onKeyDown={enhancedSearch ? search.onKeyDown : undefined}
                        value={keyword}
                        onChange={(event) => {
                            setSearchInteracted(true);
                            searchOperation.begin('search');
                            setKeyword(event.target.value);
                            setPage(1);
                        }}
                        onClear={() => {
                            setSearchInteracted(true);
                            searchOperation.begin('search');
                            search.clear();
                            setPage(1);
                        }}
                    />
                    <AdvancedFilterPopover
                        triggerRef={filterTriggerRef}
                        open={filterOpen}
                        editTarget={filterEditTarget}
                        queryFeedback={{
                            pending: toolbarPending('filter'),
                            failed: toolbarFailed('filter'),
                            total: cursorList.grouped ? undefined : totalItems,
                            visible: filterApplied || Boolean(draftConfig.filter),
                            onRetry: () => retryToolbarQuery('filter'),
                        }}
                        appliedValue={draftConfig.filter}
                        onOpenChange={(open) => {
                            changeFilterPanel(open);
                            if (open) {
                                setSaveAsOpen(false);
                                setFilterEditTarget(undefined);
                                setSortOpen(false);
                                setGroupOpen(false);
                                setFilterDraft(draftConfig.filter);
                            }
                        }}
                        fields={config.fields}
                        value={filterDraft}
                        onChange={handleFilterDraftChange}
                        onClear={handleClearAllFilters}
                        onCancel={handleCancelFilters}
                        onApply={handleApplyFilters}
                        searchUserOptions={config.filterUserSearch}
                        resolveUserOptions={config.filterUserResolve}
                        loadFieldOptions={config.loadFilterOptions}
                    />
                    {<RequirementSortPopover
                        key={`${spaceId}-${activeViewId}`}
                        defaultValue={savedConfig.sort ?? []}
                        open={sortOpen}
                        fields={sortableFields}
                        value={draftConfig.sort}
                        onChange={(sort) => {
                            trackToolbarQuery('sort', { ...queryConfig, sort });
                            updateDraft((current) => ({ ...current, sort }));
                        }}
                        onOpenChange={(open) => {
                            setSortOpen(open);
                            if (open) { setFilterOpen(false); setGroupOpen(false); setSaveAsOpen(false); }
                        }}
                        queryFeedback={{
                            pending: toolbarPending('sort'),
                            failed: toolbarFailed('sort'),
                            total: cursorList.grouped ? undefined : totalItems,
                            onRetry: () => retryToolbarQuery('sort'),
                        }}
                    />}
                    {groupableFields.length > 0 ? (<RequirementGroupPopover
                        key={`group-${spaceId}-${activeViewId}`}
                        open={groupOpen}
                        onOpenChange={(nextOpen) => {
                            if (usageKey && nextOpen && !groupOpen) usage.open('group');
                            setGroupOpen(nextOpen);
                            if (nextOpen) { setFilterOpen(false); setSortOpen(false); setSaveAsOpen(false); }
                        }}
                        fields={groupableFields}
                        value={groupBy}
                        onChange={(nextGroupBy) => {
                            const groupBy = nextGroupBy.length > 0 ? nextGroupBy : undefined;
                            trackToolbarQuery('group', { ...queryConfig, groupBy });
                            updateDraft((current) => ({ ...current, groupBy }));
                        }}
                        queryFeedback={{
                            pending: toolbarPending('group'), failed: toolbarFailed('group'),
                            onRetry: () => retryToolbarQuery('group'),
                        }}
                    />
                    ) : null}
                    {showSaveAction && !canEditActiveView ? (
                        <SaveManagedEntityViewModal key={activeView?.id} context={viewContext} entity={config.entity} initialConfig={draftConfig} presentation="popover" open={saveAsOpen}
                            onOpenChange={(next) => {
                                setSaveAsOpen(next);
                                if (next) { setFilterOpen(false); setSortOpen(false); setGroupOpen(false); setColumnsOpen(false); }
                            }}
                            onClose={() => setSaveAsOpen(false)}
                            trigger={<GateButton type="secondary" size="xs" h={32} px={12} radius={99}
                                leftSection={submittingView ? <InlineLoading size={14} aria-hidden="true" /> : <ManagementSaveViewIcon />} disabled={submittingView} aria-busy={submittingView || undefined}
                                className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} advanced-filter-trigger`}>存为视图</GateButton>} />
                    ) : showSaveAction ? (
                        <GateButton
                            type="secondary"
                            size="xs"
                            h={32}
                            px={12}
                            radius={99}
                            leftSection={canEditActiveView ? <IconDeviceFloppy size={14} stroke={2} aria-hidden="true" /> : <ManagementSaveViewIcon />}
                            className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME}${config.entity === 'requirements' ? ' advanced-filter-trigger' : ''}`}
                            loading={submittingView}
                            disabled={canEditActiveView && !isDirty}
                            onClick={handleSaveCurrent}
                        >
                            {canEditActiveView ? '保存' : '存为视图'}
                        </GateButton>
                    ) : null}
                    <div className="ms-auto flex min-w-0 flex-wrap items-center gap-1">
                    {enhancedSearch && <span
                        role="status"
                        aria-live="polite"
                        aria-atomic="true"
                        className="advanced-entity-search-feedback ml-auto inline-flex min-h-8 items-center gap-2 text-xs text-[var(--color-text-text-secondary)]"
                    >
                        {searchFeedbackVisible ? searchFeedback : ''}
                        {searchFeedbackVisible && searchFailed && !searchPending && <GateButton
                            type="text"
                            size="xs"
                            onClick={() => cursorList.grouped ? cursorList.retryGroups() : setSearchRetry((value) => value + 1)}
                        >重试搜索</GateButton>}
                    </span>}
                    {draftConfig.columns ? (enhancedSearch ? <RequirementColumnConfigPopover
                        key={`columns-${spaceId}-${activeViewId}`} columns={config.columns} fields={config.fields}
                        value={{ ...draftConfig.columns, widths: columnWidths }} defaultValue={savedConfig.columns}
                        pinningPaused={pinningPaused} iconOnly={columnConfigIconOnly} open={columnsOpen}
                        onOpenChange={(next) => { setColumnsOpen(next); if (next) { setFilterOpen(false); setSortOpen(false); setGroupOpen(false); setSaveAsOpen(false); } }}
                        onChange={(columns) => setDraftConfig((current) => ({ ...current, columns }))}
                    /> : (
                        <ColumnConfigPopover
                            size="small"
                            variant="renewal"
                            iconOnly={columnConfigIconOnly}
                            columns={config.columns}
                            fields={config.fields}
                            defaultValue={savedConfig.columns}
                            value={{ ...draftConfig.columns, widths: columnWidths }}
                            onChange={(columns) => updateDraft((current) => ({ ...current, columns }))}
                        />
                    )) : null}
                    {colorableFields.length > 0 ? (
                        <GateSelect
                            type="secondary"
                            size="xs"
                            className="w-[160px]"
                            placeholder="设置颜色"
                            value={draftConfig.colorBy}
                            leftSection={<TagsOutlined />}
                            data={colorableFields.map((field) => ({ value: field.key, label: field.label }))}
                            onChange={(colorBy: string | null) => updateDraft((current) => ({ ...current, colorBy: colorBy ?? undefined }))}
                        />
                    ) : null}
                    {canDeleteActiveView ? (
                        <GateButton
                            type="red"
                            size="xs"
                            h={32}
                            px={12}
                            radius={99}
                            leftSection={<DeleteOutlined />}
                            className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME}
                            onClick={handleDeleteView}
                        >
                            删除视图
                        </GateButton>
                    ) : null}
                    {shouldShowEntityViewUnsavedTag(activeView, isDirty) ? (
                        <CodriveTag variant="mono" tone="brand">未保存</CodriveTag>
                    ) : null}
                    </div>
                </div>
            </div>

            {<AppliedFilterSummary key={`${spaceId}-${activeViewId}`} value={draftConfig.filter} fields={config.fields}
                onClear={handleClearAppliedFilters}
                onEdit={(path, trigger) => {
                    setFilterEditTarget({ path, trigger });
                    setFilterDraft(draftConfig.filter);
                    setSortOpen(false);
                    setGroupOpen(false);
                    changeFilterPanel(true);
                }} />}

            {config.entity === 'requirements' && !filterOpen && (filterApplied || draftConfig.filter)
                && toolbarFailed('filter') && !searchPending && <div className="applied-filter-query-status" role="status">
                    更新失败，当前列表尚未更新
                    <GateButton type="text" size="xs" aria-label="重试筛选查询"
                        onClick={() => retryToolbarQuery('filter')}>重试</GateButton>
                </div>}

            {(cursorList.grouped ? cursorList.warnings : data?.warnings)?.length ? (
                <GateAlert
                    type="warning"
                    title="数据提示"
                >
                    {(cursorList.grouped ? cursorList.warnings : data?.warnings)?.join('；')}
                </GateAlert>
            ) : null}

            {cursorList.groupsError ? (
                <GateAlert type="error" title="分组加载失败">
                    <div className="flex items-center gap-2">
                        <span>{cursorList.groupsError}</span>
                        <GateButton type="text" size="xxs" px={0} onClick={cursorList.retryGroups}>重试</GateButton>
                    </div>
                </GateAlert>
            ) : null}

            <div ref={tableViewportRef as RefObject<HTMLDivElement>} className="flex min-h-0 flex-1 flex-col overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))]">
                <div className="flex min-h-0 flex-1 overflow-hidden">
                    <div className="advanced-entity-list-table-spin relative flex min-h-0 min-w-0 max-w-full flex-1 flex-col overflow-hidden">
                        {tableRefreshing ? (
                            <div role="status" aria-label="正在加载" className="absolute inset-0 z-10 flex items-center justify-center bg-[color-mix(in_srgb,var(--color-bg-primary,var(--app-surface))_72%,transparent)]">
                                <Loading size={24} />
                            </div>
                        ) : null}
                        <Table<EntityListDisplayRow<Row>>
                            className={`advanced-entity-list-table ${MANAGEMENT_ANT_TABLE_CLASS_NAME} ${managementTableStyles.table} ${ACTIVE_ROW_CLASS_NAME} ${config.tableClassName ?? ''}`}
                            rowKey="id"
                            size="small"
                            columns={listSkeleton ? listSkeleton.columns : tableColumns}
                            dataSource={listSkeleton ? listSkeleton.dataSource : displayRows}
                            pagination={false}
                            tableLayout="fixed"
                            components={{
                                header: {
                                    cell: ResizableTableHeaderCell,
                                },
                            }}
                            scroll={{
                                x: tableColumns.reduce((sum, column) => sum + Number(column.width ?? 160), 0),
                                y: '100%',
                            }}
                            style={{
                                '--ant-table-header-border-radius': '4px',
                                '--advanced-entity-fixed-start-width': `${fixedStartWidth}px`,
                            } as CSSProperties}
                            locale={{ emptyText: <EmptyState label="暂无符合条件的数据" className="py-12" /> }}
                            onRow={listSkeleton ? undefined : (record) => ({
                                className: record.kind === 'entity'
                                    ? `cursor-pointer${
                                        activeRowId && getEntityRowKey(config.rowKey, record.row) === activeRowId
                                            ? ' advanced-entity-list-row-active'
                                            : ''
                                    }`
                                    : '',
                                onClick: (event) => {
                                    if (record.kind !== 'entity') return;
                                    if (getRowHref && (event.metaKey || event.ctrlKey)) {
                                        window.open(getRowHref(record.row), '_blank', 'noopener');
                                        return;
                                    }
                                    if (onRowClick) {
                                        const role = config.entity === 'requirements' && event.target instanceof Element
                                            ? event.target.closest('[data-requirement-person-role]')?.getAttribute('data-requirement-person-role') ?? undefined
                                            : undefined;
                                        onRowClick(record.row, visibleEntityRows, role);
                                        return;
                                    }
                                    navigate(config.getDetailPath(record.row, {
                                        locationPath: location.pathname,
                                        locationSearch: location.search,
                                    }));
                                },
                                onAuxClick: getRowHref ? (event) => {
                                    if (record.kind !== 'entity' || event.button !== 1) return;
                                    window.open(getRowHref(record.row), '_blank', 'noopener');
                                } : undefined,
                            })}
                        />
                    </div>
                </div>
                {!cursorList.grouped ? (
                    <ManagementListPagination
                        total={totalItems}
                        unit={getEntityCountUnit(config.entity)}
                        page={safePage}
                        pageSize={pageSize}
                        compact={enhancedSearch && narrowViewport}
                        className={config.entity === 'tasks' ? managementLayoutStyles.pagination : undefined}
                        onPageChange={setPage}
                        onPageSizeChange={(nextPageSize) => {
                            setPage(1);
                            if (nextPageSize !== pageSize) {
                                updateDraft((current) => ({ ...current, pageSize: nextPageSize }));
                            }
                        }}
                    />
                ) : null}
            </div>

        </section>
    );
}

function getEntityCountUnit(entity: EntityListConfig<object>['entity']) {
    return entity === 'projects' ? '个项目' : entity === 'bugs' ? '条 BUG' : entity === 'tasks' ? '条任务' : entity === 'feedbacks' ? '条反馈' : '条需求';
}

function normalizeListViewConfig<Row extends object>(
    input: EntityViewConfig | undefined,
    columns: EntityColumnDef<Row>[],
    groupingConfigurable: boolean | undefined,
) {
    const normalized = normalizeEntityViewConfig(input, columns);
    if (groupingConfigurable !== false) return normalized;
    const { groupBy: _groupBy, ...withoutGrouping } = normalized;
    return withoutGrouping;
}
