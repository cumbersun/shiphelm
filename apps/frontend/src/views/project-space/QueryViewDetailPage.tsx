import { useQueryUsage, filterFields } from '@/lib/analytics/queryUsage';
import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { EntityStatusDuration } from '@/components/advanced-entity/EntityStatusDuration';
import { QueryViewTypeTag } from '@/components/QueryViewTypeTag';
import { withProjectFilterPresentation } from './project-manage/projectFilterPresentation';
import { useUnsavedChangesGuard } from '@/hooks/useUnsavedChangesGuard';
import { toSingleProjectPmoUserIds } from './project-manage/projectRoleCatalog';
import { ListPeopleCell } from '@/components/advanced-entity/ListPeopleCell';
import { isListPeopleColumn, readListPeople } from '@/components/advanced-entity/listPeopleValues';
import { RequirementRelationCell } from '@/components/advanced-entity/RequirementRelationCell';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { ListNumberCell } from '@/components/advanced-entity/ListNumberCell';
import { useListOperationFeedback } from '@/components/advanced-entity/useListOperationFeedback';
import { ListBusinessLineCell } from '@/components/advanced-entity/ListBusinessLineCell';
import { businessDisplayValues } from '@/components/advanced-entity/listBusinessValues';
import { renderBugStatusValue, renderBugSeverityValue, renderBugClientTypeValue } from '@/components/advanced-entity/entityPropertyCells';
import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { TaskStatusValue, TaskPriorityValue } from './task-management/TaskPropertyValues';
import { ProjectStatusIcon } from './project-manage/create/projectCreateOptions';
import { ProjectPriorityIcon, ProjectTypeIcon } from './detail-sidebar/icons';
import { ProjectHealthIcon } from './project-manage/detail/sidebar/projectHealthIcons';
import { ProjectBenefitIcon } from './project-manage/detail/sidebar/projectBenefitIcons';
import { getProjectDetailStatusMeta } from './project-manage/detail/ProjectDetailDrawerModel';
import { IconArrowLeft, IconInfoCircle, IconDeviceFloppy, IconPlus, IconMinus, IconLayoutGrid, IconCopy, IconPencil, IconTrash, IconFileDescription, IconLayoutDashboard, IconBug } from '@/ui/icons';
import { DangerConfirmDialog } from '@/ui/DangerConfirmDialog';
import { viewMemberKey, viewMemberFromKey } from '@/components/advanced-entity/viewMemberModel';
/**
 * @file src/views/project-space/QueryViewDetailPage.tsx
 * @module query-views
 * @description 视图管理共享类型与交互支持。
 * @owner beckham-be, black-fe, jecky, totoro-wbe
 */
import { useQueryViewTitle } from './useQueryViewTitle';
import { getViewGroupFieldLabel } from '@/components/advanced-entity/viewGroupFieldModel';
import { QueryViewSaveAsDialog } from './QueryViewSaveAsDialog';
import { QueryViewColumnMenu, type ColumnCommand } from './QueryViewColumnMenu';
import { ViewFieldPickerContext } from '@/components/advanced-entity/ViewFieldPicker';
import { useViewCatalog } from '@/components/advanced-entity/useViewManagementData';
import { favoriteState, viewFolderOptions } from '@/components/advanced-entity/viewManagementTree';
import { ViewFavoriteButton } from '@/components/advanced-entity/ViewFavoriteButton';
import { defaultViewSettings, copyQueryView, setViewFavorite, type QueryViewSettings } from '@/api/queryViewManagementApi';
import { QueryViewToolbarActions } from './QueryViewToolbarActions';
import { QueryViewDataTableHeader } from './QueryViewDataTableHeader';
import { QueryViewFixedItemsDialog } from './QueryViewFixedItemsDialog';
import { QueryViewAppearancePopover } from './QueryViewAppearancePopover';
import { applySavedViewDescription, getViewColumnAppearance, getViewSourceSpaces, applyFixedViewScope, getViewRowColor, moveViewColumn, completeViewFilter, ensureViewNameColumn } from './queryViewManagementModel';
import { QueryViewDescription } from './QueryViewDescription';
import { TASK_STATUSES, type TaskStatus } from './task-management/taskManagementModel';
import { TaskDrawer } from './task-management/TaskDrawer';
import { useTaskContext } from './task-management/taskManagementRuntime';
/**
 * @file src/views/project-space/QueryViewDetailPage.tsx
 * @module project-space
 * @description 查询视图详情与实体详情预览编排。
 * @owner miquel-fe
 */
import { useCallback, useEffect, useMemo, useRef, useState, type MouseEvent, type ReactNode, type RefObject } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useDebounce } from 'ahooks';
import { useMediaQuery, useResizeObserver } from '@mantine/hooks';
import {
    useNavigate,
    useParams,
    useSearchParams,
} from 'react-router-dom';
import {
    Alert as GateAlert,
    Button as GateButton,
    Select as GateSelect,
    showNotification,
    Textarea as GateTextarea,
    Tooltip as GateTooltip,
} from '@gate/gate-ui';

import { DataTable, DataTablePagination, ManagementListCardSkeleton, PageHeader, SearchInput, Tag as CodriveTag, type DataTableColumnDef } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { QueryViewHeaderSkeleton, QUERY_VIEW_HEADER_ICON_CLASS_NAME } from '@/components/QueryViewHeaderSkeleton';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import frameStyles from './ProjectSpaceManagementRenewal.module.css';
import styles from './QueryViewDetailPage.module.css';
import type {
    QueryPlatformSearchResponse,
    QueryViewDto,
    QueryViewQuickFilterDto,
} from '@/api/queryPlatformApi';
import { request } from '@/utils/request';
import {
    deleteQueryView,
    patchQueryView,
    queryGroupsPlatform,
    saveQueryViewAs,
    searchQueryPlatform,
} from '@/api/queryPlatformApi';
import { AppliedFilterSummary } from '@/components/advanced-entity/AppliedFilterSummary';
import { AdvancedFilterPopover } from '@/components/advanced-entity/AdvancedFilterPopover';
import { ColumnConfigPopover } from '@/components/advanced-entity/ColumnConfigPopover';
import { RequirementColumnConfigPopover } from '@/components/advanced-entity/RequirementColumnConfigPopover';
import { resolveColumnPins, orderPinnedColumns, columnPinningPaused } from '@/components/advanced-entity/columnConfigModel';
import { EntityGroupContent, EntityGroupHeader, EntityGroupLoadStatus } from '@/components/advanced-entity/EntityGroupRows';
import { ENTITY_GROUP_LEAF_PAGE_SIZE } from '@/components/advanced-entity/entityGroupModel';
import { RequirementSortPopover } from '@/components/advanced-entity/RequirementSortPopover';
import { RequirementGroupPopover } from '@/components/advanced-entity/RequirementGroupPopover';
import {
    useEntityCursorGrouping,
    type EntityGroupedDisplayRow,
} from '@/components/advanced-entity/useEntityCursorGrouping';
import {
    MANAGEMENT_DATA_TABLE_CLASS_NAME,
    MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
    MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME,
} from '@/components/advanced-entity/managementListStyles';
import { SaveEntityViewModal } from '@/components/advanced-entity/SaveEntityViewModal';
import {
    RequirementScheduleCell,
    RequirementScheduleHeader,
} from '@/components/advanced-entity/RequirementScheduleCell';
import {
    countFilterConditions,
    normalizeEntityGroupBy,
} from '@/components/advanced-entity/advancedEntityModel';
import type {
    EntityColumnConfig,
    EntityColumnDef,
    EntityFieldDef,
    EntityGroupPathSegment,
    EntityKind,
    EntityViewConfig,
    EntityViewPayload,
    ViewCollaborator,
} from '@/components/advanced-entity/advancedEntityTypes';
import {
    buildQueryViewDetailConfig,
    buildQueryViewColumnWidthStorageKey,
    frontendEntityToQueryEntity,
    isRequirementScheduleColumn,
    isQueryViewIdentifierColumn,
    loadQueryViewColumnWidths,
    mapQuerySchemaToColumns,
    queryEntityToFrontendEntity,
    readQueryViewCell,
    readRequirementNodeSchedules,
    readSafeJsonPath,
    resolveQueryViewColumns,
    saveQueryViewColumnWidths,
    toPersistedEntityViewConfig,
    type ResolvedQueryViewColumns,
    type QueryViewSchemaColumn,
} from '@/components/advanced-entity/queryViewPageModel';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { wasErrorToastShown } from '@/utils/errorToast';
import { SummaryInlineActions } from './SummaryInlineActions';
import { createSummaryEditCoordinator } from './summaryEditCoordinator';
import {
    parseEntityClientTypes,
    renderEntityClientTypeTags,
    renderEntityPriorityTag,
    renderRequirementQueryViewStatusTag,
    resolveClientTypeLabels,
} from '@/components/advanced-entity/entityListTagCells';
import { RequirementDetailPreviewDrawer } from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';
import {
    BUG_ID_QUERY_PARAM,
    PROJECT_ID_QUERY_PARAM,
    REQUIREMENT_ID_QUERY_PARAM,
    REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM,
    mergeRequirementDrawerShareSearchParams,
    readOpenedBugId,
    readOpenedProjectId,
    readOpenedRequirementId,
    readRequirementDrawerShareParams,
    resolveRequirementDetailPreviewAction,
} from '@/views/requirement-lifecycle/requirementDetailPreview';
import {
    buildPatchViewPayload,
    buildQueryEntityGroupsRequest,
    buildQueryEntitySearchRequest,
    buildSaveAsViewCollaboratorPayload,
    loadViewQueryMetadata,
    mapQueryViewDto,
    mapRawRequirementRow,
    resolveQueryUsers,
    searchQueryUsers,
    searchQueryViewCollaborators,
} from './requirementManagementQueryAdapter';
import { createRequirementListCellRenderers } from './requirementManagementConfig';
import type { RequirementManagementRow } from './requirementManagementTypes';
import { RequirementTitleCell } from '@/components/advanced-entity/RequirementTitleCell';
import { RequirementStatusPreview } from '@/components/advanced-entity/RequirementStatusPreview';
import { fetchSpaces } from '@/api/spaceApi';
import type { SelectOption } from '@/components/advanced-entity/advancedEntityTypes';
import { ProjectDetailDrawer } from './project-manage/detail/ProjectDetailDrawer';
import { useProjectEnumsQuery, type ProjectEnumsMap } from '@/api/projectEnumApi';
import { buildProjectEnumLabelMap, displayProjectLevel, lookupProjectEnumLabelFromMap, projectBenefitLabel, resolveProjectBenefitValue, toProjectEnumSelectOptions, type ProjectSelectOption } from './project-manage/projectEnumModel';
import {
    formatProjectActiveDays,
    getProjectListStatusMeta,
} from './project-manage/table/ProjectSpaceProjectsPageModel';
import { displayQueryViewProjectType, resolveQueryViewProjectEnumField } from './queryViewProjectEnumColumn';
import { BugDetailPreviewDrawer } from './bugs/BugDetailPreviewDrawer';
import { QueryViewQuickFilters } from './QueryViewQuickFilters';
import {
    clearQueryViewCachesOnDelete,
    composeQueryViewQuickFilterConfig,
    parseQueryViewQuickFilter,
    queryViewDetailQueryKey,
} from './queryViewQuickFilterModel';
import { useQueryViewDetailQuery } from './useQueryViewDetailQuery';

const ENTITY_OPTIONS: Array<{ label: string; value: EntityKind }> = [
    { label: '项目', value: 'projects' },
    { label: '需求', value: 'requirements' },
    { label: 'Bug', value: 'bugs' },
    { label: '任务', value: 'tasks' },
];

type QueryViewDraft = {
    management: QueryViewSettings;
    name: string;
    entity: EntityKind;
    scope: 'personal' | 'space';
    visibility: EntityViewPayload['visibility'];
    editorIds: string[];
    viewerIds: string[];
    spaceIds?: string[];
    config: EntityViewConfig;
};

type QueryViewDisplayRow = EntityGroupedDisplayRow<Record<string, unknown>>;

export function QueryViewDetailPage() {
    const { viewId = '' } = useParams<{ viewId: string }>();
    const [searchParams, setSearchParams] = useSearchParams();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const currentUser = useCurrentUserStore((state) => state.user);
    const routeSpaceId = searchParams.get('spaceId') ?? '';
    const catalogQuery = useViewCatalog({ spaceId: routeSpaceId, currentUserId: currentUser?.userId });
    const [draft, setDraft] = useState<QueryViewDraft>();
    // 健康度 / 项目类型的中文映射，与项目管理页同源；非项目视图不发请求
    const { data: projectEnums } = useProjectEnumsQuery({ showAll: true, enabled: draft?.entity === 'projects' });
    const projectStatusLabels = useMemo(() => buildProjectEnumLabelMap(projectEnums?.status), [projectEnums?.status]);
    const projectBenefitOptions = useMemo(() => toProjectEnumSelectOptions(projectEnums?.benefitAchievement), [projectEnums?.benefitAchievement]);
    const [savedDraft, setSavedDraft] = useState<QueryViewDraft>();
    const [hydratedViewId, setHydratedViewId] = useState('');
    const [keyword, setKeyword] = useState('');
    const [descriptionEditing, setDescriptionEditing] = useState(false);
    const [descriptionSaving, setDescriptionSaving] = useState(false);
    const descriptionBusy = useRef(false);
    const [quickFilterToolbar, setQuickFilterToolbar] = useState<HTMLDivElement | null>(null);
    const [fixedAddOpen, setFixedAddOpen] = useState(false);
    const [quickFilterReset, setQuickFilterReset] = useState(0);
    const [refreshing, setRefreshing] = useState(false);
    const [page, setPage] = useState(1);
    // 关闭详情抽屉后的静默刷新标识。只喂给分组列表的 silentRefreshKey，
    // 不进 resetKey / queryKey —— 进了就会清空数据并显示整表 loading。
    const [silentRefreshKey, setSilentRefreshKey] = useState(0);
    // 非分组模式走 searchQuery.refetch()，refetch 期间 isFetching 会变 true，
    // 这个标记用来把那一次 loading 压掉，让刷新对用户不可见。
    const [silentRefreshing, setSilentRefreshing] = useState(false);
    const summaryEditCoordinator = useMemo(() => createSummaryEditCoordinator(), []);
    const [filterOpen, setFilterOpen] = useState(false);
    const [filterEditTarget, setFilterEditTarget] = useState<{ path: number[]; trigger: HTMLButtonElement }>();
    const [sortOpen, setSortOpen] = useState(false);
    const [groupOpen, setGroupOpen] = useState(false);
    const [columnsOpen, setColumnsOpen] = useState(false);
    const narrowPinViewport = useMediaQuery('(max-width: 600px)');
    const [tableViewportRef, tableViewportRect] = useResizeObserver<HTMLDivElement>();
    const [filterDraft, setFilterDraft] = useState<EntityViewConfig['filter']>();
    const [basicInfoOpen, setBasicInfoOpen] = useState(false);
    const [saveAsOpen, setSaveAsOpen] = useState(false);
    const openedObjectId = draft
        ? readQueryViewOpenedObjectId(draft.entity, searchParams)
        : undefined;
    const openedWorkItemId = draft?.entity === 'requirements'
        ? (readRequirementDrawerShareParams(searchParams).workItemId ?? undefined)
        : undefined;
    // 与需求管理一致：点需求状态里的节点定位到该节点，点人员单元格定位到对应角色。
    const [requirementPreviewFocus, setRequirementPreviewFocus] = useState<{ nodeId?: string; participantRole?: string }>({});
    const [saving, setSaving] = useState(false);
    const [saveAsSubmitting, setSaveAsSubmitting] = useState(false);
    const [deleting, setDeleting] = useState(false);
    const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);
    const [selectedQuickFilter, setSelectedQuickFilter] = useState<QueryViewQuickFilterDto>();
    const spacesQuery = useQuery({
        queryKey: ['query-view-detail', 'spaces'],
        queryFn: () => fetchSpaces({ status: 'ACTIVE', pageSize: 1000 }),
        staleTime: 5 * 60_000,
    });
    const detailSpaceOptions = useMemo<SelectOption[]>(
        () => (spacesQuery.data?.list ?? []).map((space) => ({ value: space.id, label: space.name })),
        [spacesQuery.data?.list],
    );

    const viewQuery = useQueryViewDetailQuery(viewId, !deleting);
    const sourceEntity = draft?.entity ?? queryEntityToFrontendEntity(viewQuery.data?.entity ?? '');
    const queryEntity = sourceEntity ? frontendEntityToQueryEntity(sourceEntity) : '';
    const effectiveSpaceId = viewQuery.data?.spaceId || routeSpaceId;
    useQueryViewTitle(viewQuery.data?.name);
    const sourceSpaceId = draft?.management.sourceSpaceIds?.[0] || draft?.management.sourceSpaceId || viewQuery.data?.management?.sourceSpaceId || effectiveSpaceId;
    const sourceSpaceIds = useMemo(() => getViewSourceSpaces(draft?.management ?? viewQuery.data?.management, draft?.spaceIds ?? viewQuery.data?.spaceIds ?? (effectiveSpaceId ? [effectiveSpaceId] : [])), [draft?.management, draft?.spaceIds, viewQuery.data, effectiveSpaceId]);
    const taskContext = useTaskContext(sourceSpaceId);
    const metadataQuery = useQuery({
        queryKey: ['view-entity-metadata', queryEntity, sourceSpaceIds],
        queryFn: async () => withProjectFilterPresentation(queryEntity, await loadViewQueryMetadata(queryEntity, sourceSpaceIds)),
        enabled: Boolean(queryEntity),
    });
    const schemaColumns = useMemo(
        () => metadataQuery.data ? mapQuerySchemaToColumns(metadataQuery.data.schema) : [],
        [metadataQuery.data],
    );
    const resolvedColumns = useMemo(
        () => resolveQueryViewColumns(sourceEntity, schemaColumns, viewQuery.data?.columns),
        [schemaColumns, sourceEntity, viewQuery.data?.columns],
    );
    const requirementCellRenderers = useMemo(
        () => sourceEntity === 'requirements' ? createRequirementListCellRenderers(schemaColumns) : null,
        [schemaColumns, sourceEntity],
    );
    // 需求视图按需求管理的行模型渲染单元格；同一行在各列间复用映射结果。
    const requirementRowCache = useMemo(
        () => new WeakMap<object, { dicts: unknown; row: RequirementManagementRow }>(),
        [metadataQuery.data?.fields, schemaColumns],
    );
    const columnDefs = useMemo<Array<EntityColumnDef<Record<string, unknown>>>>(
        () => resolvedColumns.columns.map((column) => {
            const presentation = getQueryViewColumnPresentation(sourceEntity, column);
            return {
                key: column.key,
                label: column.label,
                defaultVisible: !isQueryViewIdentifierColumn(column),
                fixed: sourceEntity === 'requirements' && getQueryViewColumnKind(sourceEntity, column) === 'title' ? 'left' : undefined,
                width: presentation.width,
                minWidth: presentation.minWidth,
                maxWidth: 640,
            };
        }),
        [resolvedColumns.columns, sourceEntity],
    );

    useEffect(() => {
        if (!viewQuery.hydrationData || viewQuery.hydrationData.id !== viewId || !metadataQuery.data) return;
        if (draft && hydratedViewId === viewId) return;
        const nextDraft = createDraftFromDto(
            viewQuery.hydrationData,
            resolvedColumns,
            effectiveSpaceId,
            currentUser?.userId,
        );
        setDraft(nextDraft);
        setSavedDraft(nextDraft);
        setHydratedViewId(viewId);
    }, [currentUser?.userId, draft, effectiveSpaceId, hydratedViewId, metadataQuery.data, resolvedColumns, viewId, viewQuery.hydrationData]);

    useEffect(() => {
        if (!draft || draft.config.columns || resolvedColumns.columns.length === 0) return;
        if (frontendEntityToQueryEntity(draft.entity) !== metadataQuery.data?.schema.entity) return;
        const widths = loadQueryViewColumnWidths(buildQueryViewColumnWidthStorageKey(
            effectiveSpaceId,
            viewId,
            frontendEntityToQueryEntity(draft.entity),
        ));
        setDraft((current) => current ? {
            ...current,
            config: {
                ...current.config,
                columns: createColumnConfig(
                    resolvedColumns.columns.map((column) => column.key),
                    resolvedColumns.persistedKeys,
                    widths,
                ),
            },
        } : current);
    }, [draft, effectiveSpaceId, metadataQuery.data?.schema.entity, resolvedColumns, viewId]);

    useEffect(() => {
        setSelectedQuickFilter(undefined);
    }, [viewId]);

    const isDirty = useMemo(
        () => Boolean(draft && savedDraft && serializeDraft(draft) !== serializeDraft(savedDraft)),
        [draft, savedDraft],
    );

    const leaveGuard = useUnsavedChangesGuard(isDirty || descriptionEditing || descriptionSaving);

    const pageSize = draft?.config.pageSize ?? 20;
    const debouncedKeyword = useDebounce(keyword, { wait: 300 });
    const queryConfig = useMemo(
        () => draft ? {
            ...draft.config,
            keyword: keyword.trim() ? debouncedKeyword : '',
        } : undefined,
        [debouncedKeyword, draft, keyword],
    );
    const effectiveQueryConfig = useMemo(
        () => queryConfig
            ? composeQueryViewQuickFilterConfig(queryConfig, selectedQuickFilter)
            : undefined,
        [queryConfig, selectedQuickFilter],
    );
    const selectedQuickFilterValue = useMemo(
        () => parseQueryViewQuickFilter(selectedQuickFilter),
        [selectedQuickFilter],
    );
    const queryGroupBy = useMemo(
        () => normalizeEntityGroupBy(effectiveQueryConfig?.groupBy, metadataQuery.data?.fields ?? []) ?? [],
        [effectiveQueryConfig?.groupBy, metadataQuery.data?.fields],
    );
    const needsDistinctGroupTotal = metadataQuery.data?.fields.some(
        (field) => field.key === queryGroupBy[0] && field.type === 'user',
    ) ?? false;
    const searchRequest = useMemo(() => {
        if (!draft || !metadataQuery.data || !effectiveQueryConfig?.columns) return undefined;
        const built = buildQueryEntitySearchRequest(
            frontendEntityToQueryEntity(draft.entity),
            {
                // 按人归组时同一需求可出现在多个组，使用搜索接口的去重总数。
                config: needsDistinctGroupTotal ? { ...effectiveQueryConfig, sort: undefined } : effectiveQueryConfig,
                groupMode: 'combination',
                currentUserId: currentUser?.userId,
                page: needsDistinctGroupTotal ? 1 : page,
                pageSize: needsDistinctGroupTotal ? 1 : pageSize,
                spaceIds: sourceSpaceIds,
            },
            metadataQuery.data.fields,
        );
        built.request.filter = applyFixedViewScope(built.request.filter, draft.management);
        return built;
    }, [currentUser?.userId, draft, effectiveQueryConfig, needsDistinctGroupTotal, metadataQuery.data, page, pageSize, sourceSpaceIds]);
    const effectiveRead = useMemo(() => {
        if (!draft || !savedDraft || hydratedViewId !== viewId || !effectiveQueryConfig || !metadataQuery.data || !searchRequest) return;
        // The server obtains membership and source spaces from the authorized saved view.
        if (draft.entity !== savedDraft.entity || draft.management.viewType !== savedDraft.management.viewType
            || JSON.stringify(draft.management.itemIds) !== JSON.stringify(savedDraft.management.itemIds)
            || JSON.stringify(getViewSourceSpaces(savedDraft.management, savedDraft.spaceIds)) !== JSON.stringify(getViewSourceSpaces(draft.management, draft.spaceIds))) return;
        const built = buildQueryEntitySearchRequest(frontendEntityToQueryEntity(draft.entity), {
            config: effectiveQueryConfig, groupMode: 'combination', currentUserId: currentUser?.userId,
            page, pageSize, spaceIds: sourceSpaceIds,
        }, metadataQuery.data.fields);
        if (built.unsupportedBaseView || built.warnings.length) return;
        return { tool: 'codrive.view.query', args: { view: viewId, page: queryGroupBy.length ? 1 : page, limit: pageSize,
            effective: { filter: built.request.filter, sort: built.request.sort ?? [], group_by: queryGroupBy } } };
    }, [draft, savedDraft, hydratedViewId, viewId, effectiveQueryConfig, metadataQuery.data, searchRequest, currentUser?.userId, page, pageSize, sourceSpaceIds, queryGroupBy]);
    usePublishPageSnapshot({ viewId, viewEntity: draft?.entity, read: effectiveRead ?? { unavailable: '视图尚未就绪或包含无法执行的条件' },
        filters: { keyword: effectiveQueryConfig?.keyword, filter: effectiveQueryConfig?.filter, sort: effectiveQueryConfig?.sort, groupBy: queryGroupBy } });
    const loadViewRows = useCallback(async (path: EntityGroupPathSegment[], cursor?: string, signal?: AbortSignal) => {
        if (!draft || !metadataQuery.data || !effectiveQueryConfig?.columns) {
            throw new Error('当前视图尚未就绪');
        }
        const built = buildQueryEntitySearchRequest(
            frontendEntityToQueryEntity(draft.entity),
            {
                config: effectiveQueryConfig,
                groupMode: 'combination',
                currentUserId: currentUser?.userId,
                pageSize: ENTITY_GROUP_LEAF_PAGE_SIZE,
                cursor,
                groupPath: path,
                spaceIds: sourceSpaceIds,
            },
            metadataQuery.data.fields,
        );
        if (built.unsupportedBaseView) throw new Error(built.warnings[0] ?? '当前视图不支持查询');
        built.request.filter = applyFixedViewScope(built.request.filter, draft.management);
        const response = await searchQueryPlatform(built.request, signal);
        return {
            rows: response.items,
            total: response.pagination.total,
            pageSize: response.pagination.pageSize,
            hasMore: response.pagination.hasMore,
            nextCursor: response.pagination.nextCursor,
            dicts: response.dicts,
        };
    }, [currentUser?.userId, draft, effectiveQueryConfig, metadataQuery.data, sourceSpaceIds]);
    const loadViewGroups = useCallback(async () => {
        if (!draft || !metadataQuery.data || !effectiveQueryConfig?.columns) {
            throw new Error('当前视图尚未就绪');
        }
        const built = buildQueryEntityGroupsRequest(
            frontendEntityToQueryEntity(draft.entity),
            {
                config: effectiveQueryConfig,
                groupMode: 'combination',
                currentUserId: currentUser?.userId,
                spaceIds: sourceSpaceIds,
            },
            metadataQuery.data.fields,
        );
        if (built.unsupportedBaseView) throw new Error(built.warnings[0] ?? '当前视图不支持分组');
        built.request.filter = applyFixedViewScope(built.request.filter, draft.management);
        const response = await queryGroupsPlatform(built.request);
        return { groups: response.groups, dicts: response.dicts, warnings: built.warnings };
    }, [currentUser?.userId, draft, effectiveQueryConfig, metadataQuery.data, sourceSpaceIds]);
    const queryCursorList = useEntityCursorGrouping<Record<string, unknown>>({
        enabled: Boolean(searchRequest && queryGroupBy.length > 0),
        groupBy: queryGroupBy,
        fields: metadataQuery.data?.fields ?? [],
        resetKey: JSON.stringify([
            viewId,
            currentUser?.userId,
            searchRequest?.request,
            queryGroupBy,
            needsDistinctGroupTotal ? effectiveQueryConfig?.sort : undefined,
        ]),
        getRowId: (row, index) => getRowId(row) || `row-${index}`,
        silentRefreshKey,
        loadGroups: loadViewGroups,
        loadRows: loadViewRows,
    });
    const searchQuery = useQuery({
        queryKey: ['query-view-search', viewId, searchRequest?.request],
        queryFn: ({ signal }) => searchQueryPlatform(searchRequest!.request, signal),
        enabled: Boolean(searchRequest && (queryGroupBy.length === 0 || needsDistinctGroupTotal)),
        placeholderData: needsDistinctGroupTotal ? undefined : (previous) => previous,
    });

    const toolbarPending = queryCursorList.grouped ? queryCursorList.groupsLoading : searchQuery.isFetching;
    const toolbarFailed = queryCursorList.grouped ? Boolean(queryCursorList.groupsError) : searchQuery.isError;
    const usageKey = draft?.entity === 'requirements' && metadataQuery.data?.fields.length ? viewId : undefined;
    const groupUsageKey = metadataQuery.data?.fields.some(field => field.groupable) ? usageKey : undefined;
    const usage = useQueryUsage('requirement_list', 'saved_view', usageKey, groupUsageKey);
    const changeFilterPanel = (open: boolean) => {
        if (open && usageKey && !filterOpen) usage.open('filter');
        setFilterOpen(open);
    };
    const appliedKey = useMemo(() => JSON.stringify([viewId, draft?.config.filter]), [viewId, draft?.config.filter]);
    useEffect(() => {
        if (toolbarPending || !usageKey || (queryCursorList.grouped && !queryCursorList.groupsSettled)) return;
        if (queryCursorList.grouped) usage.finish(appliedKey, queryCursorList.groupTree.some(group => group.count > 0) ? 1 : 0, toolbarFailed);
        else if (!searchQuery.isPlaceholderData) usage.finish(appliedKey, searchQuery.data?.pagination.total, toolbarFailed);
    }, [usageKey, appliedKey, toolbarPending, toolbarFailed, queryCursorList.groupsSettled, queryCursorList.grouped, queryCursorList.groupTree, searchQuery.data, searchQuery.isPlaceholderData]);
    const toolbarOperation = useListOperationFeedback(toolbarPending, viewId);
    const operationFeedback = (source: string) => ({
        visible: toolbarOperation.matches(source),
        pending: toolbarPending && toolbarOperation.owns(source),
        failed: toolbarFailed && toolbarOperation.matches(source),
        onRetry: () => {
            toolbarOperation.begin(source);
            if (queryCursorList.grouped) queryCursorList.retryGroups();
            else void searchQuery.refetch();
        },
    });

    const canWrite = viewQuery.data?.enableWrite === true;
    const canEditInfo = viewQuery.data?.permissions?.canEditInfo ?? canWrite;
    const canDeleteView = viewQuery.data?.permissions?.canDelete ?? canWrite;
    const sortableFields = metadataQuery.data?.fields.filter((field) => field.sortable) ?? [];
    const basicInfoSpaceIds = useMemo(
        () => draft?.spaceIds ?? (effectiveSpaceId ? [effectiveSpaceId] : []),
        [draft?.spaceIds, effectiveSpaceId],
    );
    const basicInfoCollaborators = useMemo(
        () => {
            if (!draft) return [];
            const collaboratorNameById = new Map(
                [...(viewQuery.data?.writeUsers ?? []), ...(viewQuery.data?.readUsers ?? [])]
                    .map((user) => [user.id, user.username || user.userKey || user.id] as const),
            );
            for (const group of [...(viewQuery.data?.readGroups ?? []), ...(viewQuery.data?.writeGroups ?? [])]) collaboratorNameById.set(`group:${group.id}`, group.name);
            return buildCollaborators(draft, collaboratorNameById).map((member) => ({
                ...member,
                avatarUrl: member.type === 'user' ? [...(viewQuery.data?.writeUsers ?? []), ...(viewQuery.data?.readUsers ?? [])].find((user) => user.id === member.id)?.avatarUrl : undefined,
            }));
        },
        [draft, viewQuery.data?.readUsers, viewQuery.data?.writeUsers, viewQuery.data?.readGroups, viewQuery.data?.writeGroups],
    );

    const updateConfig = (updater: (config: EntityViewConfig) => EntityViewConfig) => {
        setDraft((current) => current ? { ...current, config: updater(current.config) } : current);
        setPage(1);
    };

    const handleQuickFilterSelection = useCallback((quickFilter: QueryViewQuickFilterDto | undefined) => {
        setSelectedQuickFilter(quickFilter);
        setPage(1);
    }, []);

    const handleColumnsChange = (columns: EntityColumnConfig) => {
        if (!draft) return;
        columns = ensureViewNameColumn(columns, resolvedColumns.columns.find((c) => getQueryViewColumnKind(draft.entity, c) === 'title')?.key);
        const storageKey = buildQueryViewColumnWidthStorageKey(
            effectiveSpaceId,
            viewId,
            frontendEntityToQueryEntity(draft.entity),
        );
        saveQueryViewColumnWidths(storageKey, columns.widths);
        setDraft((current) => current ? { ...current, config: { ...current.config, columns } } : current);
    };

    const handleColumnResize = (key: string, width: number) => {
        if (!draft?.config.columns) return;
        handleColumnsChange({
            ...draft.config.columns,
            widths: {
                ...draft.config.columns.widths,
                [key]: width,
            },
        });
    };

    const handleColumnCommand = (command: ColumnCommand) => {
        if (!draft?.config.columns) return;
        const columns = draft.config.columns;
        const key = command.key;
        if (command.type === 'filter') {
            const field = metadataQuery.data?.fields.find((f) => f.key === key);
            if (!field) return;
            setFilterDraft({ type: 'group', logic: 'and', children: [...(draft.config.filter?.children ?? []), { type: 'condition', field: key, op: field.operators[0] ?? 'eq', value: '' }] });
            changeFilterPanel(true); setSortOpen(false); setGroupOpen(false); return;
        }
        if (command.type === 'sort') { updateConfig((config) => ({ ...config, sort: [{ field: key, order: command.direction }] })); return; }
        if (command.type === 'group') {
            const current = draft.config.groupBy ?? [];
            const groupBy = current.includes(key) ? current.filter(field => field !== key) : [key];
            if (usageKey) usage.apply('group', groupBy, undefined, false);
            updateConfig(config => ({ ...config, groupBy }));
            return;
        }
        if (command.type === 'hide') { handleColumnsChange({ ...columns, visible: columns.visible.filter((v) => v !== key), fixedLeft: columns.fixedLeft?.filter((v) => v !== key) }); return; }
        if (command.type === 'freeze') { handleColumnsChange({ ...columns, fixedLeft: columns.fixedLeft?.[columns.fixedLeft.length - 1] === key ? [] : columns.order.slice(0, columns.order.indexOf(key) + 1).filter((v) => columns.visible.includes(v)) }); return; }
        if (command.type === 'insert') {
            const order = columns.order.filter((v) => v !== key);
            order.splice(order.indexOf(command.target) + (command.side === 'right' ? 1 : 0), 0, key);
            handleColumnsChange({ ...columns, order, visible: [...columns.visible, key] }); return;
        }
        if (command.type === 'reset') {
            const columnNames = { ...draft.management.columnNames };
            const widths = { ...columns.widths };
            delete columnNames[key];
            delete widths[key];
            setDraft({ ...draft, management: { ...draft.management, columnNames }, config: { ...draft.config, columns: { ...columns, widths } } });
            return;
        }
        if (command.type === 'edit') setDraft({ ...draft, management: { ...draft.management, columnNames: { ...draft.management.columnNames, [key]: command.name } }, config: { ...draft.config, columns: { ...columns, widths: { ...columns.widths, [key]: command.width } } } });
    };
    const handleColumnMove = (from: string, to: string) => {
        if (!draft?.config.columns) return;
        const requiredKey = resolvedColumns.columns.find((c) => getQueryViewColumnKind(draft.entity, c) === 'title')?.key;
        if (from === requiredKey || to === requiredKey) return;
        handleColumnsChange(moveViewColumn(draft.config.columns, from, to));
    };

    // The table treats each column's cell function as a React component. Keep that function
    // stable while rows refresh, so an open summary editor keeps its focus and draft.
    const requirementNodeOpenRef = useRef<(requirementId: string, nodeId: string) => void>(() => undefined);
    const liveCellContextRef = useRef({
        queryCursorList, queryGroupBy, searchQuery, projectEnums, projectStatusLabels,
        projectBenefitOptions, handleColumnResize, handleColumnCommand, handleColumnMove, handleColumnsChange,
        columnDefs, columnConfig: draft?.config.columns,
    });
    liveCellContextRef.current = {
        queryCursorList, queryGroupBy, searchQuery, projectEnums, projectStatusLabels,
        projectBenefitOptions, handleColumnResize, handleColumnCommand, handleColumnMove, handleColumnsChange,
        columnDefs, columnConfig: draft?.config.columns,
    };
    const viewColumnLayout = draft?.config.columns;
    const pinnedColumns = viewColumnLayout && draft?.entity === 'requirements' ? resolveColumnPins(viewColumnLayout, columnDefs) : [];
    const pinnedWidth = pinnedColumns.reduce((sum, key) => sum + Number(viewColumnLayout?.widths[key] ?? columnDefs.find((column) => column.key === key)?.width ?? 160), 0);
    const pinningPaused = columnPinningPaused(narrowPinViewport ? 600 : 601, tableViewportRect.width, pinnedWidth);
    const pinnedColumnKey = pinnedColumns.join('\0');
    const hasMultilineTable = draft?.entity === 'requirements' && viewColumnLayout && resolvedColumns.columns.some((column) => (
        viewColumnLayout.visible.includes(column.key)
        && viewColumnLayout.order.includes(column.key)
        && isRequirementScheduleColumn(column)
    ));
    const tableColumns = useMemo<DataTableColumnDef<QueryViewDisplayRow>[]>(() => {
        if (!draft?.config.columns) return [];
        const byKey = new Map(resolvedColumns.columns.map((column) => [column.key, column]));
        const visible = new Set(draft.config.columns.visible);
        const visibleColumnCount = draft.config.columns.order.filter((key) => visible.has(key) && byKey.has(key)).length;
        const result: DataTableColumnDef<QueryViewDisplayRow>[] = orderPinnedColumns(draft.config.columns.order, pinnedColumns).flatMap((key, columnIndex) => {
            const column = byKey.get(key);
            if (!column || !visible.has(key)) return [];
            const presentation = getQueryViewColumnPresentation(draft.entity, column);
            const isScheduleColumn = isRequirementScheduleColumn(column);
            const maxWidth = isScheduleColumn ? 960 : 480;
            const width = Math.max(isScheduleColumn || getQueryViewColumnKind(draft.entity, column) === 'identifier' ? presentation.minWidth : 60, Math.min(maxWidth, draft.config.columns?.widths[key] ?? presentation.width));
            // 需求视图名称列与需求管理同名「需求名称」；其他实体沿用实体名。
            const customLabel = draft.management.columnNames[key] || (getQueryViewColumnKind(draft.entity, column) === 'title' ? (draft.entity === 'requirements' ? '需求名称' : getEntityDisplayName(draft.entity)) : column.label);
            const headerLabel = isScheduleColumn
                ? <RequirementScheduleHeader title={customLabel} />
                : customLabel;
            return [{
                id: key,
                header: () => (
                    <QueryViewDataTableHeader
                        label={headerLabel}
                        sortDirection={draft.config.sort?.find((sort) => sort.field === key)?.order}
                        frozen={draft.config.columns?.fixedLeft?.[draft.config.columns.fixedLeft.length - 1] === key}
                        menu={<QueryViewColumnMenu minWidth={isScheduleColumn ? presentation.minWidth : 60} maxWidth={maxWidth} defaultWidth={presentation.width} columnKey={key} label={customLabel} width={width} config={draft.config.columns!} columns={resolvedColumns.columns} field={metadataQuery.data?.fields.find((f) => f.key === key)} grouped={Boolean(draft.config.groupBy?.includes(key))} required={getQueryViewColumnKind(draft.entity, column) === 'title'} onCommand={(command) => liveCellContextRef.current.handleColumnCommand(command)} />}
                        onMove={(from, to) => liveCellContextRef.current.handleColumnMove(from, to)}
                        columnKey={key}
                        width={width}
                        minWidth={presentation.minWidth}
                        maxWidth={maxWidth}
                        nested={isScheduleColumn}
                        onColumnResize={(columnKey, nextWidth) => liveCellContextRef.current.handleColumnResize(columnKey, nextWidth)}
                    />
                ),
                enableSorting: false,
                cell: ({ row }) => {
                    const { queryCursorList, queryGroupBy, searchQuery, projectEnums,
                        projectStatusLabels, projectBenefitOptions } = liveCellContextRef.current;
                    const record = row.original;
                    if (record.kind === 'group') {
                        return columnIndex === 0 ? (
                            draft.entity === 'requirements' ? (
                                <EntityGroupHeader
                                    node={record.node}
                                    expanded={record.expanded}
                                    onToggle={() => queryCursorList.toggleGroup(record.node)}
                                />
                            ) : (
                                <EntityGroupHeader
                                    node={record.node}
                                    fieldLabel={getViewGroupFieldLabel(record.node.key, metadataQuery.data?.fields.find((field) => field.key === record.node.key)?.label ?? record.node.key, getEntityDisplayName(draft.entity))}
                                    expanded={record.expanded}
                                    stickyOffset={8}
                                    onToggle={() => queryCursorList.toggleGroup(record.node)}
                                />
                            )
                        ) : null;
                    }
                    if (record.kind === 'status') {
                        return columnIndex === 0 ? (
                            <EntityGroupLoadStatus
                                skeletonLoading={draft.entity === 'requirements'}
                                state={record.state}
                                depth={record.depth}
                                path={record.path}
                                onLoadMore={() => queryCursorList.loadMore(record.leafId, record.path)}
                                onRetry={() => queryCursorList.retryLeaf(record.leafId, record.path)}
                            />
                        ) : null;
                    }
                    const dicts = queryCursorList.grouped ? queryCursorList.mergedDicts : searchQuery.data?.dicts;
                    let content = draft.entity === 'requirements' && requirementCellRenderers
                        ? renderRequirementViewCell({
                            column,
                            kind: getQueryViewColumnKind(draft.entity, column),
                            row: readRequirementViewRow(requirementRowCache, record.row, metadataQuery.data?.fields ?? [], schemaColumns, dicts),
                            spaceId: String(record.row.spaceId ?? record.row.space_id ?? sourceSpaceId),
                            renderers: requirementCellRenderers,
                            onOpenNode: (requirementId, nodeId) => requirementNodeOpenRef.current(requirementId, nodeId),
                        })
                        : undefined;
                    content ??= renderQueryViewCell({
                        entity: draft.entity,
                        spaceId: sourceSpaceId,
                        row: record.row,
                        column,
                        dicts,
                        projectEnums,
                        projectStatusLabels,
                        projectBenefitOptions,
                        onSummarySaved: summaryEditCoordinator.summarySaved,
                        onSummaryEditingChange: summaryEditCoordinator.editorChanged,
                    });
                    if (getQueryViewColumnKind(draft.entity, column) === 'title') {
                        // 编号只在列配置勾选了编号列时单独展示，标题内不再带编号
                        const color = getViewRowColor(record.row, draft.management.color, draft.entity);
                        content = <div className="flex min-w-0 items-center gap-2">
                            {color ? <span aria-hidden className={styles.rowColorIndicator} style={{ backgroundColor: color }} /> : null}
                            <div className="min-w-0 flex-1">{content}</div>
                        </div>;
                    }
                    if (draft.management.viewType === 'fixed' && canWrite && getQueryViewColumnKind(draft.entity, column) === 'title') {
                        content = <div className="flex min-w-0 items-center gap-2"><div className="min-w-0 flex-1">{content}</div><GateTooltip label="移出固定视图，不删除工作项"><button type="button" className="inline-flex size-6 cursor-pointer items-center justify-center rounded border-0 bg-transparent p-0 text-[var(--color-text-text-tertiary)]" aria-label={`移出固定视图：${getRowId(record.row)}`} onClick={(event) => { event.stopPropagation(); setDraft((current) => current ? { ...current, management: { ...current.management, itemIds: current.management.itemIds.filter((id) => id !== getRowId(record.row)) } } : current); }}><IconMinus size={14} aria-hidden="true" /></button></GateTooltip></div>;
                    }
                    if (queryGroupBy.length > 0 && columnIndex === 0) {
                        content = <EntityGroupContent depth={queryGroupBy.length}>{content}</EntityGroupContent>;
                    }
                    return content;
                },
                meta: {
                    width,
                    sticky: !pinningPaused && pinnedColumns.includes(key) ? 'left' : undefined,
                    minWidth: presentation.minWidth,
                    maxWidth: 640,
                    ellipsis: presentation.ellipsis,
                    nowrap: presentation.ellipsis,
                    headerClassName: isScheduleColumn
                        ? '!h-[32px] !overflow-visible !border-b-0 !px-2 !py-0 !align-middle'
                        : '!h-[32px] !border-b-0 !px-2 !py-0 !text-[12px] !font-normal !text-[var(--color-text-text-secondary,var(--app-text-secondary))]',
                    cellClassName: ({ row }) => row.original.kind !== 'entity'
                        ? '!h-8 !bg-[var(--color-bg-secondary,var(--app-surface-alt))] !py-1'
                        : isScheduleColumn
                            ? '!h-[44px] !overflow-visible !align-middle !border-b-0 !px-2 !py-0'
                            : presentation.ellipsis
                                ? '!h-[44px] !border-b-0 !px-2 !py-0'
                                : '!h-[44px] !overflow-visible !border-b-0 !px-2 !py-0',
                    colSpan: ({ row }) => {
                        if (row.original.kind === 'entity') return 1;
                        return columnIndex === 0 ? Math.max(visibleColumnCount, 1) + 1 : 0;
                    },
                },
            }];
        });
        return result;
    }, [columnDefs, draft?.config.columns, draft?.config.groupBy, draft?.config.sort, draft?.management, draft?.entity, canWrite, metadataQuery.data?.fields, resolvedColumns.columns, summaryEditCoordinator, pinnedColumnKey, pinningPaused, sourceSpaceId, requirementCellRenderers, requirementRowCache, schemaColumns]);

    const tableScrollX = useMemo(
        () => Math.max(720, tableColumns.reduce((sum, column) => sum + Number(column.meta?.width ?? 160), 0)),
        [tableColumns],
    );
    const persistDraft = async (
        candidateDraft: QueryViewDraft,
        options: {
            persistConfig?: boolean;
            preserveLocalConfig?: boolean;
            successMessage?: string;
        } = {},
    ): Promise<boolean> => {
        if (!viewQuery.data || !metadataQuery.data || !canWrite || saving || descriptionBusy.current) return false;
        const {
            persistConfig = true,
            preserveLocalConfig = false,
            successMessage = '视图已保存',
        } = options;
        setSaving(true);
        try {
            const context = {
                spaceId: effectiveSpaceId,
                currentUserId: currentUser?.userId,
                currentUserName: currentUser?.username,
            };
            const currentView = mapQueryViewDto(
                viewQuery.data,
                context,
                new Map(),
                queryEntityToFrontendEntity(viewQuery.data.entity) ?? candidateDraft.entity,
            );
            const collaborators = buildCollaborators(candidateDraft);
            const payload = buildPatchViewPayload({
                ...(canEditInfo ? {
                    spaceIds: candidateDraft.spaceIds, name: candidateDraft.name,
                    visibility: candidateDraft.visibility, collaborators,
                    nav: { pinned: true, scope: candidateDraft.scope },
                } : {}),
                config: persistConfig ? candidateDraft.config : undefined,
            }, context, metadataQuery.data.fields, currentView, frontendEntityToQueryEntity(candidateDraft.entity));
            payload.management = {
                ...candidateDraft.management,
                ...getViewColumnAppearance(candidateDraft.config.columns),
            };
            const updated = await patchQueryView(viewId, payload);
            queryClient.setQueryData(queryViewDetailQueryKey(viewId), updated);
            const updatedColumns = resolveQueryViewColumns(
                queryEntityToFrontendEntity(updated.entity) ?? candidateDraft.entity,
                schemaColumns,
                updated.columns,
            );
            const serverDraft = createDraftFromDto(
                updated,
                updatedColumns,
                effectiveSpaceId,
                currentUser?.userId,
            );
            const nextDraft = preserveLocalConfig
                ? { ...serverDraft, config: candidateDraft.config }
                : serverDraft;
            setDraft(nextDraft);
            setSavedDraft(serverDraft);
            if (persistConfig) setPage(1);
            showNotification({ type: 'success', message: successMessage });
            return true;
        } catch (error) {
            if (!wasErrorToastShown(error)) {
                showNotification({
                    type: 'error',
                    message: error instanceof Error ? error.message : '视图保存失败',
                });
            }
            return false;
        } finally {
            setSaving(false);
        }
    };

    const saveDescription = async (description: string) => {
        if (!savedDraft || !canEditInfo || saving || descriptionBusy.current) throw new Error('暂时无法保存描述');
        descriptionBusy.current = true;
        setDescriptionSaving(true);
        try {
            // Only persist the description against saved settings; never commit local filters,
            // colors or column edits as a side effect of leaving the description editor.
            const updated = await patchQueryView(viewId, { management: { ...savedDraft.management, description } }, { skipErrorToast: true });
            queryClient.setQueryData(queryViewDetailQueryKey(viewId), updated);
            setDraft(current => current ? { ...current, management: applySavedViewDescription(current.management, updated.management!) } : current);
            setSavedDraft(current => current ? { ...current, management: applySavedViewDescription(current.management, updated.management!) } : current);
        } finally {
            descriptionBusy.current = false;
            setDescriptionSaving(false);
        }
    };

    const handleSave = async () => {
        if (!draft) return;
        await persistDraft(draft);
    };

    const handleReset = () => {
        if (!savedDraft) return;
        setDraft(savedDraft);
        setPage(1);
        setFilterOpen(false);
        setSortOpen(false);
        setGroupOpen(false);
    };

    const setOpenedObjectId = (id: string | undefined) => {
        if (!draft) return;
        setSearchParams(
            (prev) => mergeQueryViewOpenedObjectSearchParams(prev, draft.entity, id ?? null),
            { replace: true },
        );
    };
    requirementNodeOpenRef.current = (requirementId, nodeId) => {
        setRequirementPreviewFocus({ nodeId });
        setOpenedObjectId(requirementId);
    };

    // 就地刷新列表，但必须是静默的：不清空现有行、不显示整表 loading，
    // 也不收起已展开的分组，否则用户刚读到的位置会闪一下。详见 DESIGN.md「列表页」。
    const refreshListSilently = () => {
        if (queryCursorList.grouped) {
            setSilentRefreshKey((current) => current + 1);
            if (needsDistinctGroupTotal) void searchQuery.refetch();
        } else {
            setSilentRefreshing(true);
            void searchQuery.refetch().finally(() => setSilentRefreshing(false));
        }
    };
    summaryEditCoordinator.setRefresh(refreshListSilently);

    const handleClosePreview = () => {
        setRequirementPreviewFocus({});
        setOpenedObjectId(undefined);
        refreshListSilently();
    };

    const handlePageClick = (event: MouseEvent<HTMLDivElement>) => {
        if (!openedObjectId || !draft || (draft.entity !== 'requirements' && draft.entity !== 'bugs')) return;

        const target = event.target;
        if (!(target instanceof Element)) return;

        // 详情抽屉及其浮层通过 Portal 渲染，React 事件会冒泡到页面组件，
        // 但真实 DOM 不在页面容器内；先排除，避免详情控件误关抽屉。
        if (!event.currentTarget.contains(target)) return;

        // 点击数据行时继续切换详情；页面控件继续原交互，只有非交互空白关闭详情。
        if (target.closest([
            '[data-row-id]',
            'thead',
            'button',
            'a',
            'input',
            'textarea',
            'select',
            'label',
            '[contenteditable="true"]',
            '[role="button"]',
            '[role="link"]',
            '[role="checkbox"]',
            '[role="radio"]',
            '[role="switch"]',
            '[role="combobox"]',
            '[role="option"]',
            '[role="menuitem"]',
            '[role="tab"]',
        ].join(','))) return;

        handleClosePreview();
    };

    const handleApplyBasicInfo = async (
        payload: Pick<EntityViewPayload, 'name' | 'visibility' | 'collaborators' | 'nav' | 'spaceIds' | 'management'>,
    ) => {
        if (!draft || !canWrite || !payload.name.trim()) return;
        const collaborators = payload.collaborators ?? [];
        const editorIds = collaborators
            .filter((collaborator) => collaborator.role === 'editor')
            .map(viewMemberKey);
        const editorSet = new Set(editorIds);
        const viewerIds = collaborators
            .filter((collaborator) => collaborator.role !== 'editor' && !editorSet.has(viewMemberKey(collaborator)))
            .map(viewMemberKey);
        const nextDraft = {
            ...draft,
            management: payload.management ?? draft.management,
            name: payload.name,
            visibility: payload.visibility,
            scope: payload.nav?.scope ?? draft.scope,
            editorIds,
            viewerIds,
            spaceIds: payload.spaceIds ?? draft.spaceIds,
        };
        const saved = await persistDraft(nextDraft, {
            persistConfig: false,
            preserveLocalConfig: true,
            successMessage: '基本信息已保存',
        });
        if (saved) setBasicInfoOpen(false);
    };

    const handleSaveAs = async (name: string) => {
        if (!draft || saveAsSubmitting || !name.trim()) return;
        setSaveAsSubmitting(true);
        try {
            const scope = draft.scope;
            const visibility = draft.visibility === 'space' ? 'all' : 'custom';
            const members = buildSaveAsViewCollaboratorPayload(basicInfoCollaborators);
            const snapshot = metadataQuery.data ? buildPatchViewPayload({ config: draft.config }, { spaceId: effectiveSpaceId, currentUserId: currentUser?.userId }, metadataQuery.data.fields, undefined, queryEntity) : {};
            const created = await saveQueryViewAs(viewId, {
                ...snapshot,
                management: { ...draft.management, ...getViewColumnAppearance(draft.config.columns) },
                name: name.trim(),
                scope,
                visibility,
                ...members,
                readUserIds: members.readUserIds,
                writeUserIds: members.writeUserIds,
            });
            queryClient.setQueryData(queryViewDetailQueryKey(created.id), created);
            setSaveAsOpen(false);
            leaveGuard.allowNextNavigation();
            setDraft(undefined);
            setSavedDraft(undefined);
            setKeyword('');
            setPage(1);
            showNotification({ type: 'success', message: '视图已创建' });
            const nextSearchParams = new URLSearchParams();
            if (effectiveSpaceId) nextSearchParams.set('spaceId', effectiveSpaceId);
            navigate({
                pathname: `/project-space/view-management/${created.id}`,
                search: nextSearchParams.size > 0 ? `?${nextSearchParams.toString()}` : '',
            });
        } catch (error) {
            if (!wasErrorToastShown(error)) {
                showNotification({
                    type: 'error',
                    message: error instanceof Error ? error.message : '视图创建失败',
                });
            }
        } finally {
            setSaveAsSubmitting(false);
        }
    };

    const handleDelete = () => {
        if (canDeleteView && !deleting) setDeleteConfirmOpen(true);
    };
    const confirmDelete = async () => {
        if (!canDeleteView || deleting) return;
        setDeleting(true);
        setSelectedQuickFilter(undefined);
        try {
            await queryClient.cancelQueries({ queryKey: queryViewDetailQueryKey(viewId) });
            await deleteQueryView(viewId);
            await clearQueryViewCachesOnDelete(queryClient, viewId);
            leaveGuard.allowNextNavigation();
            setDraft(undefined);
            setSavedDraft(undefined);
            setDeleteConfirmOpen(false);
            showNotification({ type: 'success', message: '视图已删除' });
            goToViewList(navigate, effectiveSpaceId, true);
        } catch (error) {
            setDeleting(false);
            if (!wasErrorToastShown(error)) {
                showNotification({ type: 'error', message: error instanceof Error ? error.message : '视图删除失败' });
            }
        }
    };

    if (viewQuery.isError || metadataQuery.isError || (viewQuery.data && !sourceEntity)) {
        const error = viewQuery.error ?? metadataQuery.error;
        return (
            <div className="p-4">
                <GateAlert
                    type="error"
                    title="视图加载失败"
                    rightSection={(
                        <GateButton type="secondary" size="xs" onClick={() => goToViewList(navigate, effectiveSpaceId)}>
                            返回列表
                        </GateButton>
                    )}
                >
                    {error instanceof Error ? error.message : '无法读取视图或数据源 Schema'}
                </GateAlert>
            </div>
        );
    }

    if (viewQuery.isPending || metadataQuery.isPending || !draft) {
        return (
            <div className={`flex min-h-0 min-w-0 flex-1 flex-col ${frameStyles.page} project-space-renewal-page`}>
                <div className={frameStyles.surface}>
                    <QueryViewHeaderSkeleton className={frameStyles.header} />
                    <div className={`flex flex-col ${frameStyles.body} ${styles.body}`}>
                        <ManagementListCardSkeleton />
                    </div>
                </div>
            </div>
        );
    }

    const queryRows: QueryViewDisplayRow[] = queryCursorList.grouped
        ? queryCursorList.groupedRows
        : (searchQuery.data?.items ?? []).map((row, index) => ({
            kind: 'entity',
            id: `entity:ungrouped:${getRowId(row) || index}`,
            row,
            leafId: '__ungrouped__',
        }));
    const previewEntityIds = draft.entity === 'requirements' || draft.entity === 'bugs'
        ? Array.from(new Set(queryRows.flatMap((row) => {
            if (row.kind !== 'entity') return [];
            const entityId = getRowId(row.row);
            return entityId ? [entityId] : [];
        })))
        : [];
    const queryViewTotal = queryCursorList.grouped && !needsDistinctGroupTotal
        ? queryCursorList.groupTree.reduce((total, group) => total + group.count, 0)
        : searchQuery.data?.pagination.total ?? 0;
    const queryViewPageCount = Math.max(1, Math.ceil(queryViewTotal / pageSize));
    const safeQueryViewPage = Math.min(page, queryViewPageCount);
    const queryViewPageSizeOptions = ['10', '20', '50', '100'].map((value) => ({
        value,
        label: `${value} 条/页`,
    }));
    const handleFavorite = async () => {
        const favorite = favoriteState('view', viewId, catalogQuery.data?.folders ?? [], catalogQuery.data?.favorites ?? [], draft.management.folderId);
        if (favorite.inherited) return;
        try { await setViewFavorite('view', viewId, !favorite.active); await catalogQuery.refetch(); showNotification({ type: 'success', message: favorite.active ? '已取消收藏' : '已收藏' }); }
        catch (e) { if (!wasErrorToastShown(e)) showNotification({ type: 'error', message: '收藏操作失败' }); }
    };
    const handleCopy = async () => {
        try { const created = await copyQueryView(viewId); navigate(`/project-space/view-management/${created.id}?spaceId=${encodeURIComponent(effectiveSpaceId)}`); }
        catch (e) { if (!wasErrorToastShown(e)) showNotification({ type: 'error', message: '创建副本失败' }); }
    };
    const handleRefresh = async () => {
        if (refreshing) return;
        setRefreshing(true);
        try {
            if (queryCursorList.grouped && !await queryCursorList.refreshSilently()) throw new Error('分组刷新失败');
            if (!queryCursorList.grouped || needsDistinctGroupTotal) {
                const result = await searchQuery.refetch();
                if (result.error) throw result.error;
            }
            showNotification({ type: 'success', message: '已刷新' });
        } catch (e) { if (!wasErrorToastShown(e)) showNotification({ type: 'error', message: '刷新失败，请重试' }); }
        finally { setRefreshing(false); }
    };
    const moreMenuItems = [
        {
            key: 'basic-info',
            icon: <IconInfoCircle size={16} stroke={1.8} aria-hidden="true" />,
            label: '编辑视图信息',
            disabled: !canEditInfo,
            onClick: () => setBasicInfoOpen(true),
        },
        { key: 'copy', label: '创建副本', icon: <IconCopy size={16} aria-hidden="true" />, disabled: viewQuery.data?.permissions?.canCopy === false || saving, onClick: () => void handleCopy() },
        ...([{
            key: 'delete',
            icon: <IconTrash size={16} stroke={1.8} className="text-[var(--function-error,var(--app-danger))]" aria-hidden="true" />,
            label: <span className="text-[var(--function-error,var(--app-danger))]">删除视图</span>,
            disabled: !canDeleteView,
            onClick: () => handleDelete(),
        }]),
    ];

    return (
        <ViewFieldPickerContext.Provider value={{ entityLabel: getEntityDisplayName(draft.entity) }}>
        <div
            className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${frameStyles.page} project-space-renewal-page`}
            onClick={handlePageClick}
            onMouseDownCapture={(event) => {
                if (event.target instanceof Element && event.target.closest('[data-query-view-title]')) {
                    summaryEditCoordinator.pointerDownOnTitle();
                }
            }}
        >
            <div className={frameStyles.surface}>
            <PageHeader
                variant="management"
                className={frameStyles.header}
                icon={<IconLayoutGrid size={16} aria-hidden="true" />}
                iconClassName={QUERY_VIEW_HEADER_ICON_CLASS_NAME}
                title={draft.name || '未命名视图'}
                titleClassName="!whitespace-normal min-w-0 truncate"
                leading={(
                    <button
                        type="button"
                        aria-label="返回视图列表"
                        className="inline-flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-[8px] border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-secondary))] transition-colors hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                        onClick={() => goToViewList(navigate, effectiveSpaceId)}
                    >
                        <IconArrowLeft size={16} stroke={1.8} aria-hidden="true" />
                    </button>
                )}
                titleAddon={(
                    <>
                        <QueryViewTypeTag type={draft.management.viewType} />
                        <ViewFavoriteButton name={draft.name} {...favoriteState('view', viewId, catalogQuery.data?.folders ?? [], catalogQuery.data?.favorites ?? [], draft.management.folderId)} loading={saving} onToggle={() => void handleFavorite()} />
                        <QueryViewDescription value={draft.management.description} editable={canEditInfo} saving={saving}
                            onSave={saveDescription} onDirtyChange={setDescriptionEditing} />
                    </>
                )}
            />
            <div className={`flex min-h-0 min-w-0 flex-1 flex-col ${frameStyles.body} ${styles.body}`}>
                {searchRequest?.warnings.length ? (
                    <GateAlert type="warning" title="查询提示" className="mb-2 shrink-0">
                        {searchRequest.warnings.join('；')}
                    </GateAlert>
                ) : null}

                <section className={MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME}>
                    <div className="flex shrink-0 flex-wrap items-center gap-1">
                        <SearchInput className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                            styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES} iconVariant="management-list" size="xs" h={32}
                            placeholder="搜索名称 / 编号" aria-label="搜索工作项" value={keyword}
                            onChange={event => { setKeyword(event.target.value); setPage(1); }}
                            onClear={() => { setKeyword(''); setPage(1); }} />
                        <AdvancedFilterPopover
                            queryFeedback={operationFeedback('filter')}
                            conditionCountOverride={countFilterConditions(completeViewFilter(draft.config.filter))}
                            editTarget={filterEditTarget}
                            open={filterOpen}
                            appliedValue={draft.config.filter}
                            onOpenChange={(open) => {
                                changeFilterPanel(open);
                                setFilterEditTarget(undefined);
                                if (open) {
                                    setSortOpen(false);
                                    setGroupOpen(false);
                                    setFilterDraft(draft.config.filter);
                                }
                            }}
                            fields={metadataQuery.data?.fields ?? []}
                            value={filterOpen ? filterDraft : draft.config.filter}
                            onChange={setFilterDraft}
                            onClear={() => {
                                setFilterDraft(undefined);
                            }}
                            onCancel={() => {
                                setFilterDraft(draft.config.filter);
                                setFilterOpen(false);
                            }}
                            onApply={() => {
                                const next = completeViewFilter(filterDraft);
                                if (JSON.stringify(draft.config.filter) !== JSON.stringify(next)) {
                                    if (usageKey) usage.apply('filter', filterFields(next), JSON.stringify([viewId, next]));
                                    toolbarOperation.begin('filter');
                                }
                                setDraft((current) => current ? {
                                    ...current,
                                    config: { ...current.config, filter: completeViewFilter(filterDraft) },
                                } : current);
                                setPage(1);
                                setFilterOpen(false);
                            }}
                            searchUserOptions={searchQueryUsers}
                            resolveUserOptions={resolveQueryUsers}
                            loadFieldOptions={metadataQuery.data?.loadFieldOptions}
                            readOnlySection={selectedQuickFilter ? {
                                title: selectedQuickFilter.name,
                                value: selectedQuickFilterValue,
                            } : undefined}
                            disabled={!metadataQuery.data?.fields?.length}
                        />
                        {<RequirementSortPopover key={`sort:${viewId}`} defaultValue={savedDraft?.config.sort ?? []} fields={sortableFields} value={draft.config.sort} open={sortOpen}
                            onOpenChange={(open) => { setSortOpen(open); if (open) { setFilterOpen(false); setGroupOpen(false); } }}
                            onChange={(sort) => { toolbarOperation.begin('sort'); updateConfig((config) => ({ ...config, sort })); }} queryFeedback={operationFeedback('sort')} />}
                        {<RequirementGroupPopover key={`group:${viewId}`} fields={metadataQuery.data?.fields ?? []} value={draft.config.groupBy ?? []} open={groupOpen}
                            onOpenChange={(open) => { if (open && usageKey && !groupOpen) usage.open('group'); setGroupOpen(open); if (open) { setFilterOpen(false); setSortOpen(false); } }}
                            onChange={(groupBy) => { if (usageKey && JSON.stringify(groupBy) !== JSON.stringify(draft.config.groupBy ?? [])) usage.apply('group', groupBy); toolbarOperation.begin('group'); updateConfig((config) => ({ ...config, groupBy })); }} queryFeedback={operationFeedback('group')} />}
                        <QueryViewAppearancePopover entity={draft.entity} color={draft.management.color} onChange={(color) => setDraft({ ...draft, management: { ...draft.management, color } })} />
                        {canWrite && <span aria-hidden="true" className="mx-1 h-4 w-px shrink-0 bg-[var(--color-line-divider-strong)]" />}
                        <div ref={setQuickFilterToolbar} className="flex shrink-0 items-center" />
                        {draft.management.viewType === 'fixed' && canWrite ? <GateButton type="secondary" size="xs" h={32} radius={99} leftSection={<IconPlus size={14} aria-hidden="true" />} onClick={() => setFixedAddOpen(true)}>添加</GateButton> : null}
                        <div className="ms-auto flex min-w-0 flex-wrap items-center gap-1">
                        <QueryViewToolbarActions viewId={viewId} spaceId={effectiveSpaceId} visibility={draft.scope === 'personal' ? '个人可见' : draft.visibility === 'specified' ? '指定成员' : '空间可见'} spaces={(draft.spaceIds ?? []).map((id) => detailSpaceOptions.find((s) => s.value === id)?.label ?? id).join('、')}
                            saveAsAction={<QueryViewSaveAsDialog key={viewId} open={saveAsOpen}
                                initialName={`${draft.name} 副本`.slice(0, 50)} submitting={saveAsSubmitting}
                                onOpenChange={(open) => { setSaveAsOpen(open); if (open) { setFilterOpen(false); setSortOpen(false); setGroupOpen(false); } }}
                                onCancel={() => setSaveAsOpen(false)} onSubmit={handleSaveAs}
                                trigger={<GateButton type="text" size="xs" h={32} w={32} p={0} radius={99} aria-label="另存为" className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME}
                                    disabled={saving || descriptionSaving || saveAsSubmitting || viewQuery.data?.permissions?.canCopy === false}><IconDeviceFloppy size={14} stroke={1.5} aria-hidden /></GateButton>} />}
                            dirty={isDirty} canWrite={canWrite} canCopy={viewQuery.data?.permissions?.canCopy !== false} saving={saving || descriptionSaving || saveAsSubmitting} refreshing={refreshing} deleting={deleting} onRefresh={() => void handleRefresh()} onSaveAs={() => setSaveAsOpen(true)} onSave={() => void handleSave()} onReset={handleReset} menu={moreMenuItems} columns={draft.config.columns ? draft.entity === 'requirements' ? <RequirementColumnConfigPopover iconOnly requiredKeys={resolvedColumns.columns.filter(column => getQueryViewColumnKind(draft.entity, column) === 'title').map(column => column.key)} defaultValue={savedDraft?.config.columns} columns={columnDefs} fields={metadataQuery.data?.fields ?? []} value={draft.config.columns} onChange={handleColumnsChange} open={columnsOpen} onOpenChange={setColumnsOpen} pinningPaused={pinningPaused} /> : <ColumnConfigPopover key={viewId} defaultValue={savedDraft?.config.columns} iconOnly size="small" variant="renewal" columns={columnDefs} fields={metadataQuery.data?.fields ?? []} requiredKeys={resolvedColumns.columns.filter(column => getQueryViewColumnKind(draft.entity, column) === 'title').map(column => column.key)} value={draft.config.columns} onChange={handleColumnsChange} /> : null} />
                        </div>
                    </div>
                    <AppliedFilterSummary value={draft.config.filter} fields={metadataQuery.data?.fields ?? []} loadFieldOptions={metadataQuery.data?.loadFieldOptions}
                        onEdit={(path, trigger) => {
                            setFilterDraft(draft.config.filter); setFilterEditTarget({ path, trigger });
                            changeFilterPanel(true); setSortOpen(false); setGroupOpen(false);
                        }}
                        />


                    <QueryViewQuickFilters
                        toolbarContainer={quickFilterToolbar}
                        key={viewId}
                        resetToken={quickFilterReset}
                        viewId={viewId}
                        enabled={!deleting}
                        canWrite={canWrite}
                        fields={metadataQuery.data?.fields ?? []}
                        searchUserOptions={searchQueryUsers}
                        resolveUserOptions={resolveQueryUsers}
                        loadFieldOptions={metadataQuery.data?.loadFieldOptions}
                        onSelectionChange={handleQuickFilterSelection}
                    />

                    <div ref={tableViewportRef as RefObject<HTMLDivElement>} className="min-h-0 min-w-0 flex-1 overflow-hidden">
                        <DataTable
                            data={queryRows}
                            columns={tableColumns}
                            getRowId={(row) => row.id}
                            loading={queryCursorList.grouped
                                ? queryCursorList.groupsLoading
                                : searchQuery.isFetching && !silentRefreshing}
                            loadingVariant="skeleton"
                            empty={(
                                <div className="flex flex-col items-center gap-2 py-8"><EmptyState
                                    label={draft.management.viewType === 'fixed' && !draft.management.itemIds.length ? '固定视图还没有工作项' : `暂无符合条件的${getEntityDisplayName(draft.entity)}`}
                                    className="py-4"
                                />{selectedQuickFilter || keyword ? <GateButton type="secondary" size="xs" radius={99} onClick={() => { setKeyword(''); setPage(1); setQuickFilterReset((n) => n + 1); }}>清除快捷筛选与查找</GateButton> : draft.management.viewType === 'fixed' && canWrite ? <GateButton type="secondary" size="xs" radius={99} onClick={() => setFixedAddOpen(true)}>添加工作项</GateButton> : null}</div>
                            )}
                            stickyHeader
                            bordered={false}
                            hoverable={false}
                            surface={false}
                            minTableWidth={tableScrollX}
                            rowClassName={(row) => {
                                if (row.original.kind === 'group') return styles.groupRow;
                                if (row.original.kind !== 'entity') {
                                    return '!bg-[var(--color-bg-secondary,var(--app-surface-alt))]';
                                }
                                // 详情抽屉打开的那一行，底色与 hover 一致
                                const active = Boolean(openedObjectId)
                                    && getRowId(row.original.row) === openedObjectId;
                                return `${styles.row}${active ? ` ${styles.activeRow}` : ''}`;
                            }}
                            onRowClick={({ row, event }) => {
                                if (row.original.kind === 'group') {
                                    queryCursorList.toggleGroup(row.original.node);
                                    return;
                                }
                                if (row.original.kind !== 'entity') return;
                                // 反馈详情容器尚未接入，不借用 BUG 的预览参数。
                                if (draft.entity === 'feedbacks') return;
                                if (!summaryEditCoordinator.shouldOpenRow()) return;
                                const id = getRowId(row.original.row);
                                if (!id) return;
                                if (draft.entity === 'requirements') {
                                    // 人员单元格与需求管理一致：打开详情并定位到对应角色。
                                    const participantRole = event?.target instanceof Element
                                        ? event.target.closest('[data-requirement-person-role]')?.getAttribute('data-requirement-person-role') ?? undefined
                                        : undefined;
                                    setRequirementPreviewFocus({ participantRole });
                                    resolveRequirementDetailPreviewAction({
                                        requirementId: id,
                                        navigate,
                                        openDrawer: () => setOpenedObjectId(id),
                                    });
                                    return;
                                }
                                setOpenedObjectId(id);
                            }}
                            className="query-view-detail-table !flex !h-full !min-h-0 !flex-1 !flex-col !rounded-none !border-0 [--color-bg-card:transparent]"
                            bodyClassName="!min-h-0 !flex-1 !overflow-auto"
                            tableClassName={`${MANAGEMENT_DATA_TABLE_CLASS_NAME}${draft.entity === 'requirements' ? ` ${styles.requirementTable}` : ''}${hasMultilineTable ? ` ${styles.multilineTable}` : ''}${queryCursorList.grouped ? ` ${styles.groupedTable}` : ''}`}
                        />
                    </div>
                    <div className="flex shrink-0 flex-wrap items-center justify-between gap-x-4 gap-y-1" aria-label="视图列表页脚">
                        <div className="flex min-w-0 flex-1 flex-wrap items-center justify-start gap-x-4 gap-y-1 text-[12px] text-[var(--color-text-text-tertiary)]">
                            <span>{`共 ${needsDistinctGroupTotal && !searchQuery.data ? '—' : queryViewTotal} ${getEntityCountUnit(draft.entity)}`}{selectedQuickFilter || keyword ? '（含本次快捷筛选 / 搜索）' : ''}</span>
                            <span>数据源 {sourceSpaceIds.map(id => detailSpaceOptions.find(space => space.value === id)?.label ?? id).join('、')} / {getEntityDisplayName(draft.entity)}</span>
                        </div>
                        {!queryCursorList.grouped && queryViewTotal > 0 ? (
                            <DataTablePagination
                                bordered={false}
                                className={`ms-auto shrink-0 !flex-row !items-center ${styles.pagination}`}
                                end={(
                                    <GateSelect
                                        data={queryViewPageSizeOptions}
                                        value={String(pageSize)}
                                        allowDeselect={false}
                                        size="sm"
                                        className="w-[104px]"
                                        classNames={{
                                            wrapper: '!w-[104px]',
                                            input: '!h-8 !rounded-full !border-0 !bg-[var(--color-bg-secondary,var(--app-surface-alt))] !px-3 !text-[12px] !font-medium !text-[var(--color-text-text-primary,var(--app-text))]',
                                        }}
                                        onChange={(value: string | null) => {
                                            const nextPageSize = Number(value) || 20;
                                            setPage(1);
                                            if (nextPageSize !== pageSize) {
                                                updateConfig((config) => ({ ...config, pageSize: nextPageSize }));
                                            }
                                        }}
                                    />
                                )}
                                pagination={{
                                    total: queryViewPageCount,
                                    value: safeQueryViewPage,
                                    size: 'sm',
                                    className: 'query-view-detail-pagination',
                                    classNames: {
                                        root: '!flex !items-center !gap-1',
                                        control: '!flex !h-8 !min-w-8 !items-center !justify-center !rounded-full !px-0 !text-[13px] !font-medium !leading-none data-[active=true]:!bg-[var(--color-bg-secondary,var(--app-surface-alt))] data-[active=true]:!text-[var(--color-text-text-primary,var(--app-text))]',
                                        dots: '!flex !h-8 !min-w-8 !items-center !justify-center !px-0 !text-[13px] !leading-none',
                                    },
                                    onChange: setPage,
                                }}
                            />
                        ) : null}
                    </div>
                    {!queryCursorList.grouped && searchQuery.isError ? <GateAlert type="error" title="工作项加载失败"><GateButton type="text" size="xs" onClick={() => void searchQuery.refetch()}>重试</GateButton></GateAlert> : null}
                    {queryCursorList.groupsError ? (
                        <div className="shrink-0 px-3 py-2 text-[12px] text-[var(--color-text-text-error,var(--app-danger))]">
                            {queryCursorList.groupsError}
                            <GateButton type="text" size="xxs" onClick={queryCursorList.retryGroups}>重试</GateButton>
                        </div>
                    ) : null}
                </section>
            </div>
            </div>

            <SaveEntityViewModal
                canCreateSpaceView={catalogQuery.data?.canCreateSpaceView === true}
                open={basicInfoOpen}
                title="编辑视图信息"
                presentation="management-modal"
                creatorName={viewQuery.data?.creator?.username}
                managementMode
                requiredSpaceId={viewQuery.data?.spaceId}
                editing
                initialManagement={draft.management}
                folderOptions={viewFolderOptions(catalogQuery.data?.folders ?? [])}
                submitText="保存信息"
                initialName={draft.name}
                initialVisibility={draft.visibility}
                initialCollaborators={basicInfoCollaborators}
                initialNavScope={draft.scope}
                initialSpaceIds={basicInfoSpaceIds}
                entity={draft.entity}
                entityOptions={ENTITY_OPTIONS}
                entityDisabled
                readOnly={!canEditInfo}
                submitting={saving}
                showSpaceSelector
                spaceOptions={detailSpaceOptions}
                sourceOptionsLoading={spacesQuery.isFetching}
                sourceOptionsError={spacesQuery.isError}
                searchCollaborators={searchQueryViewCollaborators}
                onCancel={() => {
                    if (!saving) setBasicInfoOpen(false);
                }}
                onSubmit={handleApplyBasicInfo}
            />

            <DangerConfirmDialog compact zIndex={1700} open={leaveGuard.open} onOpenChange={open => { if (!open) leaveGuard.cancel(); }}
                title="放弃未保存的修改？" description="当前视图仍有未保存的修改，离开后不会保留。"
                confirmText="放弃修改并离开" cancelText="继续编辑" onConfirm={leaveGuard.discard} />
            <DangerConfirmDialog compact open={deleteConfirmOpen} onOpenChange={setDeleteConfirmOpen}
                title="删除这个视图？" description="删除后无法恢复。" loading={deleting} onConfirm={() => void confirmDelete()} />


            {fixedAddOpen ? <QueryViewFixedItemsDialog entity={queryEntity} spaceIds={sourceSpaceIds} settings={draft.management} saving={saving} onClose={() => setFixedAddOpen(false)} onAdd={(ids) => { setDraft({ ...draft, management: { ...draft.management, itemIds: [...new Set([...draft.management.itemIds, ...ids])] } }); setFixedAddOpen(false); showNotification({ type: 'success', message: `已添加 ${ids.length} 个工作项，保存后对协作者生效` }); }} /> : null}

            {draft.entity === 'tasks' && openedObjectId ? <TaskDrawer key={openedObjectId} context={taskContext} taskId={openedObjectId} onClose={handleClosePreview} /> : null}

            {draft.entity === 'projects' && openedObjectId ? (
                <ProjectDetailDrawer
                    open
                    projectId={openedObjectId}
                    onClose={handleClosePreview}
                    onOpenProject={setOpenedObjectId}
                />
            ) : null}

            <RequirementDetailPreviewDrawer
                open={draft.entity === 'requirements' && Boolean(openedObjectId)}
                requirementId={openedObjectId}
                initialWorkItemId={openedWorkItemId}
                onOpenChange={(open) => {
                    if (!open) handleClosePreview();
                }}
                requirementIds={previewEntityIds}
                onRequirementIdChange={(requirementId) => {
                    setRequirementPreviewFocus({});
                    setOpenedObjectId(requirementId);
                }}
                initialSelectedCardId={requirementPreviewFocus.nodeId}
                initialParticipantRole={requirementPreviewFocus.participantRole}
            />

            <BugDetailPreviewDrawer
                open={draft.entity === 'bugs' && Boolean(openedObjectId)}
                bugId={openedObjectId}
                spaceId={sourceSpaceId}
                onOpenChange={(open) => {
                    if (!open) handleClosePreview();
                }}
                bugIds={previewEntityIds}
                onBugIdChange={setOpenedObjectId}
                width="68vw"
                navigationStyle={{ right: 'calc(68vw + 16px)' }}
                removeScrollLock
            />
        </div>
        </ViewFieldPickerContext.Provider>
    );
}

type QueryViewCellRenderInput = {
    entity: EntityKind;
    spaceId: string;
    row: Record<string, unknown>;
    column: QueryViewSchemaColumn;
    dicts?: QueryPlatformSearchResponse['dicts'];
    /** 项目枚举（健康度 / 类型的中文映射），只在 projects 实体下有值 */
    projectEnums?: ProjectEnumsMap;
    /** 项目状态 item_key → 中文，与项目管理页同源 */
    projectStatusLabels?: Record<string, string>;
    /** 收益达成的选项（value / 中文），与项目详情侧栏同源 */
    projectBenefitOptions?: ProjectSelectOption[];
    /** 摘要保存成功后刷新列表。由页面注入，走静默刷新而不是整表 loading。 */
    onSummarySaved?: () => void;
    onSummaryEditingChange?: (rowId: string, editing: boolean) => void;
};

function readRequirementViewRow(
    cache: WeakMap<object, { dicts: unknown; row: RequirementManagementRow }>,
    row: Record<string, unknown>,
    fields: EntityFieldDef[],
    schemaColumns: QueryViewSchemaColumn[],
    dicts: QueryPlatformSearchResponse['dicts'] | undefined,
): RequirementManagementRow {
    const cached = cache.get(row);
    if (cached && cached.dicts === dicts) return cached.row;
    const mapped = mapRawRequirementRow(row, fields, schemaColumns, dicts);
    cache.set(row, { dicts, row: mapped });
    return mapped;
}

/** 需求视图按需求管理同一套单元格渲染；返回 undefined 时沿用视图通用渲染（如可编辑摘要）。 */
function renderRequirementViewCell({ column, kind, row, spaceId, renderers, onOpenNode }: {
    column: QueryViewSchemaColumn;
    kind: QueryViewColumnKind;
    row: RequirementManagementRow;
    spaceId: string;
    renderers: Map<string, (row: RequirementManagementRow) => ReactNode>;
    onOpenNode: (requirementId: string, nodeId: string) => void;
}): ReactNode | undefined {
    if (kind === 'title') {
        return <RequirementTitleCell title={row.title} href={`/project-space/requirements/${encodeURIComponent(row.id)}?spaceId=${encodeURIComponent(spaceId)}`} />;
    }
    if (kind === 'summary') return undefined;
    if (kind === 'schedule') {
        return <RequirementScheduleCell schedules={row.nodeSchedules ?? []} onOpenNode={(nodeId) => onOpenNode(row.id, nodeId)} />;
    }
    const render = renderers.get(column.key);
    if (!render) return undefined;
    const content = render(row);
    if (REQUIREMENT_STATUS_COLUMN_KEYS.has(column.key)) {
        return (
            <RequirementStatusPreview requirementId={row.id} label={row.statusText || '需求状态'} onOpenNode={(nodeId) => onOpenNode(row.id, nodeId)}>
                {content}
            </RequirementStatusPreview>
        );
    }
    return content;
}

const REQUIREMENT_STATUS_COLUMN_KEYS = new Set(['current_visible_node', 'status_text', 'statusText']);

function renderQueryViewCell({ entity, spaceId, row, column, dicts, projectEnums, projectStatusLabels, projectBenefitOptions, onSummarySaved, onSummaryEditingChange }: QueryViewCellRenderInput) {
    const raw = readSafeJsonPath(row, column.jsonPath);
    const scalarRaw = Array.isArray(raw) ? raw[0] : raw;
    const rawText = scalarRaw == null ? '' : String(scalarRaw);
    const kind = getQueryViewColumnKind(entity, column);

    if (kind === 'schedule') {
        return <RequirementScheduleCell schedules={readRequirementNodeSchedules(row, column)} />;
    }
    if (kind === 'requirement-role') {
        return renderRequirementRoleCell(row, column);
    }

    const display = readQueryViewCell(row, column, dicts);
    if (isListPeopleColumn(column)) {
        const peopleRow = entity === 'projects' && ['pmo', 'pdo', 'to', 'qco'].includes(column.key.toLowerCase()) && Array.isArray(row.members)
            ? { ...row, members: row.members.filter(member => member && typeof member === 'object' && String(member.memberType).toUpperCase() === 'OWNER') } : row;
        const users = readListPeople(peopleRow, column, dicts);
        const visibleUsers = entity === 'projects' && column.key.toLowerCase() === 'pmo'
            ? users.filter(user => user.id === toSingleProjectPmoUserIds(users.map(item => item.id))[0]).slice(0, 1) : users;
        return <ListPeopleCell items={visibleUsers} roleKey={column.label}
            readOnly={entity === 'feedbacks'} detailLabel={`查看${getEntityDisplayName(entity)}详情`} />;
    }

    if (kind === 'title' && entity !== 'feedbacks') {
        const id = getRowId(row);
        const scope = String(row.spaceId ?? row.space_id ?? spaceId);
        const href = entity === 'tasks'
            ? `/project-space/tasks?spaceId=${encodeURIComponent(scope)}&independentTask=${encodeURIComponent(id)}`
            : `/project-space/${entity}/${encodeURIComponent(id)}?spaceId=${encodeURIComponent(scope)}`;
        return <span data-query-view-title="true"><ListTitleCell title={display} href={href} entityLabel={getEntityDisplayName(entity)}
            icon={entity === 'projects' ? <IconLayoutDashboard size={16} /> : entity === 'bugs' ? <IconBug size={16} /> : <IconFileDescription size={16} />} /></span>;
    }
    if (kind === 'title') {
        return (
            <span data-query-view-title={'true'} className="flex min-w-0 items-center gap-2 font-normal text-[var(--color-text-text-primary,var(--app-text))]" title={display === '-' ? undefined : display}>
                {display !== '-' ? (
                    <span className="inline-flex shrink-0 text-[var(--color-text-text-secondary)]">
                        {kind === 'title' && (entity === 'requirements' || entity === 'tasks' || entity === 'feedbacks') ? <IconFileDescription size={16} aria-hidden /> : (
                            entity === 'projects' ? <IconLayoutDashboard size={16} aria-hidden /> : <IconBug size={16} aria-hidden />
                        )}
                    </span>
                ) : null}
                <span className="min-w-0 truncate">{display}</span>
            </span>
        );
    }
    if (kind === 'identifier') {
        return <ListNumberCell value={display === '-' ? undefined : display} entityLabel={getEntityDisplayName(entity)} />;
    }
    if (kind === 'status') {
        if (entity === 'projects') return renderProjectQueryViewStatus(rawText, row, projectStatusLabels);
        return renderQueryViewStatus(entity, rawText, display, row);
    }
    if (kind === 'projectHealth') {
        if (!rawText.trim()) return renderMutedValue('—');
        const label = lookupProjectEnumLabelFromMap(projectEnums, 'healthStatus', rawText, rawText);
        return (
            <EntityPropertyValue icon={<ProjectHealthIcon value={rawText} />}>{label}</EntityPropertyValue>
        );
    }
    if (kind === 'projectType') {
        return (
            <EntityPropertyValue icon={<ProjectTypeIcon />} empty={!rawText}>{displayQueryViewProjectType(rawText, projectEnums?.projectType)}</EntityPropertyValue>
        );
    }
    if (kind === 'projectBenefit') {
        // 库里可能存旧值或中文，先归一化再取中文；对不上就原样显示，不吞数据
        const value = resolveProjectBenefitValue(rawText, projectBenefitOptions ?? []);
        const label = value ? projectBenefitLabel(value, projectBenefitOptions ?? [], rawText) : rawText;
        return label.trim() ? (
            <EntityPropertyValue icon={<ProjectBenefitIcon />}>{label}</EntityPropertyValue>
        ) : renderMutedValue('—');
    }
    if (kind === 'projectLevel') {
        const label = displayProjectLevel(rawText);
        if (label === '—') return renderMutedValue('—');
        return (
            <EntityPropertyValue icon={<ProjectPriorityIcon />}>{label}</EntityPropertyValue>
        );
    }
    if (kind === 'priority') {
        if (entity === 'tasks') return <TaskPriorityValue value={rawText} />;
        return renderEntityPriorityTag(rawText, display);
    }
    if (kind === 'severity') {
        return renderBugSeverityValue(rawText, display);
    }
    if (kind === 'clientType') {
        const types = parseEntityClientTypes(raw);
        const dict = column.dictKey ? dicts?.[column.dictKey] : undefined;
        const labels = resolveClientTypeLabels(types, dict);
        return entity === 'bugs' ? renderBugClientTypeValue(types, labels) : renderEntityClientTypeTags(types, labels);
    }
    if (kind === 'business') {
        return <ListBusinessLineCell label={column.label} values={businessDisplayValues(raw, dicts?.[column.dictKey ?? column.key])} />;
    }
    if (kind === 'time') return <RequirementListTimeCell value={scalarRaw} includeTime={shouldShowTimeOfDay(column)} fallback={display} enhanced />;
    if (['iteration', 'iteration_id', 'space_id', 'requirement_id'].includes(column.key)) return <RequirementRelationCell value={display} />;
    if (kind === 'project') return <RequirementRelationCell value={display} icon={<IconLayoutDashboard size={16} />} />;
    if (kind === 'summary') {
        return (
            <SummaryInlineCell
                value={display === '-' ? '' : display}
                rowId={String(row.id ?? '')}
                onSaved={onSummarySaved}
                onEditingChange={onSummaryEditingChange}
            />
        );
    }
    return (
        <span className="block min-w-0 truncate text-[13px] text-[var(--color-text-text-primary)]" title={display === '-' ? undefined : display}>
            {display}
        </span>
    );
}

function SummaryInlineCell({ value, rowId, onSaved, onEditingChange }: {
    value: string;
    rowId: string;
    onSaved?: () => void;
    onEditingChange?: (rowId: string, editing: boolean) => void;
}) {
    const [editing, setEditing] = useState(false);
    const [draftValue, setDraftValue] = useState(value);
    const [savedValue, setSavedValue] = useState(value);
    const [saving, setSaving] = useState(false);

    useEffect(() => setSavedValue(value), [value]);
    useEffect(() => () => onEditingChange?.(rowId, false), [onEditingChange, rowId]);

    const handleStartEdit = (event?: MouseEvent) => {
        event?.stopPropagation();
        setDraftValue(savedValue);
        setEditing(true);
        onEditingChange?.(rowId, true);
    };

    const handleCancel = () => {
        if (saving) return;
        setDraftValue(savedValue);
        setEditing(false);
        onEditingChange?.(rowId, false);
    };

    const handleSave = async (event?: MouseEvent) => {
        event?.stopPropagation();
        if (!rowId || saving) return;
        setSaving(true);
        try {
            const nextValue = draftValue.trim();
            await request.patch<unknown>(`/api/requirements/${rowId}`, { summary: nextValue });
            setSavedValue(nextValue);
            setEditing(false);
            // 交给页面做静默刷新：这里直接 invalidate 会让整表切成骨架屏，
            // 而且分组模式吃的不是 query-view-search 这个 key，改完根本不刷新。
            onSaved?.();
            onEditingChange?.(rowId, false);
        } catch (error) {
            if (!wasErrorToastShown(error)) {
                showNotification({ type: 'error', message: '摘要保存失败' });
            }
        } finally {
            setSaving(false);
        }
    };

    if (editing) {
        return (
            <div
                className="relative flex min-w-0 flex-col"
                onClick={(event) => event.stopPropagation()}
            >
                <GateTextarea
                    autoFocus
                    maxLength={100}
                    // 单元格里的编辑框放不下字数提示和按钮两样，让位给按钮
                    showLimitText={false}
                    value={draftValue}
                    onChange={(event) => setDraftValue(event.currentTarget.value)}
                    onClick={(event) => event.stopPropagation()}
                    onBlur={() => void handleSave()}
                    onKeyDown={(event) => {
                        if (event.key !== 'Enter') return;
                        if (!event.shiftKey) {
                            event.preventDefault();
                            void handleSave();
                        }
                    }}
                    disabled={saving}
                    rows={3}
                    resize="none"
                    className="w-full text-[12px]"
                    // 底部留出按钮的位置，文字不会被浮层压住
                    classNames={{ input: '!pb-9' }}
                />
                <SummaryInlineActions
                    saving={saving}
                    onConfirm={() => void handleSave()}
                    onCancel={handleCancel}
                    className="absolute bottom-2 right-2"
                />
            </div>
        );
    }

    return (
        <div
            className="group relative flex min-w-0 items-center gap-1.5 py-0.5"
            onClick={(event) => handleStartEdit(event)}
        >
            <span
                className="block min-w-0 flex-1 truncate text-[12px] text-[var(--app-text)]"
                title={savedValue || undefined}
            >
                {savedValue || <span className="text-[var(--app-text-muted)]">暂无</span>}
            </span>
            <IconPencil size={12} stroke={1.5} className="shrink-0 text-[var(--color-text-text-tertiary)]" aria-hidden />
        </div>
    );
}

/** 项目状态：详情属性图标和文案 + 右侧「未开始 / 已进行 N 天」灰字，与项目管理页状态列一致 */
function renderProjectQueryViewStatus(raw: string, row: Record<string, unknown>, statusLabels?: Record<string, string>) {
    const meta = getProjectListStatusMeta(raw, statusLabels);
    const detailMeta = getProjectDetailStatusMeta(raw, statusLabels);
    const activeDays = meta.key === 'planning' ? meta.subLabel : formatProjectActiveDays({
        status: raw,
        createdAt: (row.created_at ?? row.createdAt) as number | string | null | undefined,
        updatedAt: (row.updated_at ?? row.updatedAt) as number | string | null | undefined,
    });
    return (
        <div className="inline-flex max-w-full min-w-0 items-center gap-2">
            <EntityPropertyValue icon={<ProjectStatusIcon status={raw} />}>{detailMeta.label}</EntityPropertyValue>
            {activeDays ? (
                <span className="min-w-0 truncate text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]" title={activeDays}>
                    {activeDays}
                </span>
            ) : null}
        </div>
    );
}

function renderQueryViewStatus(entity: EntityKind, raw: string, display: string, row?: Record<string, unknown>) {
    if (entity === 'feedbacks') {
        return <CodriveTag variant="status" tone={raw === 'pending_acceptance' ? 'warning' : ['closed', 'suspended'].includes(raw) ? 'muted' : 'success'}>{display}</CodriveTag>;
    }
    if (entity === 'tasks') {
        const label = TASK_STATUSES[raw as TaskStatus] || display;
        return <TaskStatusValue value={raw} label={label} />;
    }
    const time = {
        createdAt: (row?.created_at ?? row?.createdAt) as number | string | null | undefined,
        updatedAt: (row?.updated_at ?? row?.updatedAt) as number | string | null | undefined,
    };
    if (entity === 'requirements') {
        const lifecycleStatus = readSafeJsonPath(row, '$.status') as string | undefined;
        return <EntityStatusDuration entity={time} kind="requirement" status={lifecycleStatus || raw}>{renderRequirementQueryViewStatusTag(raw, display, lifecycleStatus)}</EntityStatusDuration>;
    }
    return <EntityStatusDuration entity={time} kind="bug" status={raw}>{renderBugStatusValue(raw, display)}</EntityStatusDuration>;
}

function getQueryViewColumnPresentation(entity: EntityKind | undefined, column: QueryViewSchemaColumn) {
    const kind = getQueryViewColumnKind(entity, column);
    if (kind === 'schedule') return { width: 560, minWidth: 560, ellipsis: false };
    if (kind === 'summary') return { width: 280, minWidth: 180, ellipsis: true };
    if (kind === 'title') return { width: entity === 'bugs' ? 260 : 340, minWidth: 220, ellipsis: true };
    if (kind === 'identifier') return { width: 110, minWidth: 110, ellipsis: true };
    if (kind === 'status') return { width: entity === 'requirements' ? 240 : entity === 'bugs' ? 220 : entity === 'projects' ? 170 : 110, minWidth: entity === 'requirements' || entity === 'bugs' ? 180 : 88, ellipsis: true };
    if (kind === 'projectHealth') return { width: 120, minWidth: 96, ellipsis: true };
    if (kind === 'projectType') return { width: 140, minWidth: 110, ellipsis: true };
    if (kind === 'projectLevel') return { width: 110, minWidth: 88, ellipsis: true };
    if (kind === 'priority' || kind === 'severity') return { width: 110, minWidth: 88, ellipsis: true };
    if (kind === 'clientType') return { width: 160, minWidth: 120, ellipsis: true };
    if (kind === 'time') return { width: 160, minWidth: 140, ellipsis: true };
    return { width: 180, minWidth: 100, ellipsis: true };
}

type QueryViewColumnKind = 'title' | 'project' | 'identifier' | 'status' | 'priority' | 'severity' | 'clientType' | 'business' | 'time' | 'schedule' | 'requirement-role' | 'summary' | 'projectHealth' | 'projectType' | 'projectLevel' | 'projectBenefit' | 'default';

function getQueryViewColumnKind(entity: EntityKind | undefined, column: QueryViewSchemaColumn): QueryViewColumnKind {
    const key = column.key.replace(/[A-Z]/g, (letter) => `_${letter.toLowerCase()}`).toLowerCase();
    const label = column.label.trim().toLowerCase();
    if (entity !== 'projects' && (['project_name', 'project_title', 'project'].includes(key) || label === '所属项目')) return 'project';
    const titleLabels: Record<EntityKind, string[]> = {
        tasks: ['任务名称', '任务标题'],
        projects: ['项目名称', '项目标题'],
        requirements: ['需求名称', '需求标题'],
        bugs: ['bug 名称', 'bug名称', 'bug 标题', 'bug标题', '标题'],
        feedbacks: ['反馈名称', '反馈标题', '名称', '标题'],
    };
    if (['title', 'name', 'project_title', 'requirement_title', 'bug_title'].includes(key)
        || (entity && titleLabels[entity].includes(label))) return 'title';
    if (isQueryViewIdentifierColumn(column)) return 'identifier';
    // 项目的健康度 / 类型要和项目管理页走同一套枚举映射。必须排在状态判定之前：
    // health_status 以 _status 结尾，不先拦就会被当成项目状态渲染、原样吐英文
    const projectEnumField = resolveQueryViewProjectEnumField(entity, column.key);
    if (projectEnumField === 'healthStatus') return 'projectHealth';
    if (projectEnumField === 'projectType') return 'projectType';
    if (projectEnumField === 'projectLevel') return 'projectLevel';
    if (projectEnumField === 'projectBenefit') return 'projectBenefit';
    if (key === 'status' || key.endsWith('_status') || label.endsWith('状态')) return 'status';
    if (key === 'priority' || label === '优先级') return 'priority';
    if (key === 'severity' || label.includes('严重程度') || label.includes('bug等级')) return 'severity';
    if (key === 'client_type' || key === 'clienttype' || label.includes('所属端')) return 'clientType';
    if (label.includes('业务线')) return 'business';
    if (entity === 'requirements' && column.key === 'summary') return 'summary';
    if (entity === 'requirements' && isRequirementScheduleColumn(column)) return 'schedule';
    if (entity === 'requirements' && getRequirementRoleKeys(column.key).length > 0) return 'requirement-role';
    if (/(^|_)(created|updated|proposed|expected|actual|due)(_at|_time|_date)?$/.test(key)
        || key.endsWith('_at')
        || label.includes('时间')
        || label.endsWith('日期')) return 'time';
    return 'default';
}

function shouldShowTimeOfDay(column: QueryViewSchemaColumn) {
    const key = column.key.replace(/[A-Z]/g, (letter) => `_${letter.toLowerCase()}`).toLowerCase();
    const label = column.label.trim();
    return /(^|_)(created|updated|modified)(_at|_time)?$/.test(key)
        || ['创建时间', '更新时间', '修改时间'].some((text) => label.includes(text));
}

function renderRequirementRoleCell(
    row: Record<string, unknown>,
    column: QueryViewSchemaColumn,
) {
    const users = readRequirementRoleUsers(row.members, getRequirementRoleKeys(column.key));
    if (users.length === 0) return renderMutedValue('-');
    return <ListPeopleCell items={users} roleKey={column.label} readOnly={false} detailLabel="查看需求详情" />;
}

function getRequirementRoleKeys(columnKey: string) {
    const key = columnKey.replace(/[^a-zA-Z0-9]/g, '').toLowerCase();
    if (key === 'pmo' || key === 'pm') return ['PMO', 'PM'];
    if (key === 'pd') return ['PD'];
    if (key === 'ui') return ['UI'];
    if (key === 'dev') return ['DEV', 'FE', 'WBE'];
    if (key === 'qc') return ['QC', 'QCO'];
    return [];
}

function readRequirementRoleUsers(value: unknown, roleKeys: string[]) {
    if (!Array.isArray(value) || roleKeys.length === 0) return [];
    const acceptedRoles = new Set(roleKeys.map((key) => key.toUpperCase()));
    const users: Array<{ id: string; name: string; avatarUrl?: string }> = [];
    const seen = new Set<string>();

    for (const member of value) {
        if (!member || typeof member !== 'object' || Array.isArray(member)) continue;
        const record = member as Record<string, unknown>;
        const roleKey = String(record.roleKey ?? record.role_key ?? '').trim().toUpperCase();
        if (!acceptedRoles.has(roleKey) || !Array.isArray(record.users)) continue;
        for (const rawUser of record.users) {
            if (!rawUser || typeof rawUser !== 'object' || Array.isArray(rawUser)) continue;
            const user = rawUser as Record<string, unknown>;
            const id = String(user.id ?? user.userId ?? user.userKey ?? user.username ?? '').trim();
            const name = String(user.username ?? user.userKey ?? user.userId ?? user.id ?? '').trim();
            if (!id || !name || seen.has(id)) continue;
            seen.add(id);
            users.push({
                id,
                name,
                avatarUrl: typeof user.avatarUrl === 'string' && user.avatarUrl.trim()
                    ? user.avatarUrl.trim()
                    : undefined,
            });
        }
    }
    return users;
}

function renderMutedValue(display: string) {
    return <span className="text-[12px] text-[var(--app-text-muted)]">{display}</span>;
}

function getEntityDisplayName(entity: EntityKind) {
    if (entity === 'tasks') return '任务';
    if (entity === 'feedbacks') return '反馈';
    if (entity === 'projects') return '项目';
    if (entity === 'bugs') return 'BUG';
    return '需求';
}

function getEntityCountUnit(entity: EntityKind) {
    return entity === 'projects' ? '个项目' : entity === 'bugs' ? '条 BUG' : entity === 'tasks' ? '条任务' : entity === 'feedbacks' ? '条反馈' : '条需求';
}

function createDraftFromDto(
    dto: QueryViewDto,
    resolvedColumns: ResolvedQueryViewColumns,
    spaceId: string,
    currentUserId?: string,
): QueryViewDraft {
    const entity = queryEntityToFrontendEntity(dto.entity) ?? 'requirements';
    const mapped = mapQueryViewDto(dto, { spaceId, currentUserId }, new Map(), entity);
    const widths = loadQueryViewColumnWidths(buildQueryViewColumnWidthStorageKey(spaceId, dto.id, dto.entity));
    const editorIds = [...(dto.writeUsers ?? []).map((user) => user.id), ...(dto.writeGroups ?? []).map((group) => `group:${group.id}`)];
    const editorSet = new Set(editorIds);
    const viewerIds = [...(dto.readUsers ?? []).map((user) => user.id), ...(dto.readGroups ?? []).map((group) => `group:${group.id}`)].filter((id) => !editorSet.has(id));
    return {
        management: { ...defaultViewSettings(), ...dto.management },
        name: dto.name,
        entity,
        scope: dto.scope,
        visibility: mapped.visibility,
        editorIds,
        viewerIds,
        spaceIds: dto.spaceIds ?? (dto.spaceId ? [dto.spaceId] : []),
        config: buildQueryViewDetailConfig(
            mapped.config,
            createColumnConfig(
                resolvedColumns.columns.map((column) => column.key),
                resolvedColumns.persistedKeys,
                dto.management?.columnWidths ?? widths,
                dto.fixedLeft ?? dto.management?.fixedLeft,
            ),
        ),
    };
}

function createColumnConfig(
    allKeys: string[],
    persistedKeys: string[],
    widths: Record<string, number>,
    fixedLeft?: string[],
): EntityColumnConfig {
    const validPersisted = persistedKeys.filter((key) => allKeys.includes(key));
    const visible = validPersisted.length > 0 ? validPersisted : allKeys;
    const frozen = fixedLeft?.filter((key) => visible.includes(key)) ?? [];
    return {
        visible,
        order: [...visible, ...allKeys.filter((key) => !visible.includes(key))],
        widths,
        fixedLeft: fixedLeft !== undefined ? frozen : visible.slice(0, 1),
    };
}

function buildCollaborators(
    draft: QueryViewDraft,
    collaboratorNameById: ReadonlyMap<string, string> = new Map(),
): ViewCollaborator[] {
    if (draft.visibility === 'private') return [];
    const editors = draft.editorIds.map((id) => viewMemberFromKey(id, 'editor', collaboratorNameById.get(id)));
    const editorSet = new Set(draft.editorIds);
    const viewers = draft.viewerIds.filter((id) => !editorSet.has(id)).map((id) => viewMemberFromKey(id, 'viewer', collaboratorNameById.get(id)));
    return [...editors, ...viewers];
}

function serializeDraft(draft: QueryViewDraft) {
    return JSON.stringify({
        management: { ...draft.management, ...getViewColumnAppearance(draft.config.columns) },
        name: draft.name.trim(),
        entity: draft.entity,
        scope: draft.scope,
        visibility: draft.visibility,
        editorIds: [...draft.editorIds].sort(),
        viewerIds: [...draft.viewerIds].sort(),
        config: toPersistedEntityViewConfig(draft.config),
    });
}

function getRowId(row: Record<string, unknown>): string {
    const candidates = ['id', 'projectId', 'project_id', 'requirementId', 'requirement_id', 'bugId', 'bug_id'];
    for (const key of candidates) {
        const value = row[key];
        if (typeof value === 'string' || typeof value === 'number') return String(value);
    }
    return '';
}

function readQueryViewOpenedObjectId(entity: EntityKind, searchParams: URLSearchParams): string | undefined {
    const legacyPreviewId = searchParams.get('previewId')?.trim() || undefined;
    if (entity === 'tasks') return searchParams.get('independentTask')?.trim() || legacyPreviewId;
    if (entity === 'projects') {
        return readOpenedProjectId(searchParams) || legacyPreviewId;
    }
    if (entity === 'requirements') {
        return readOpenedRequirementId(searchParams) || undefined;
    }
    return readOpenedBugId(searchParams) || legacyPreviewId;
}

function mergeQueryViewOpenedObjectSearchParams(
    current: URLSearchParams,
    entity: EntityKind,
    id: string | null,
): URLSearchParams {
    const params = new URLSearchParams(current);
    params.delete('previewId');
    params.delete('previewProjectId');
    params.delete('previewRequirementId');
    params.delete('previewBugId');
    params.delete('independentTask');
    if (entity === 'tasks') {
        params.delete(PROJECT_ID_QUERY_PARAM);
        params.delete(REQUIREMENT_ID_QUERY_PARAM);
        params.delete(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM);
        params.delete(BUG_ID_QUERY_PARAM);
        if (id) params.set('independentTask', id);
        return params;
    }

    if (entity === 'requirements') {
        const next = mergeRequirementDrawerShareSearchParams(params, {
            previewRequirementId: id,
            workItemId: null,
        });
        next.delete(PROJECT_ID_QUERY_PARAM);
        next.delete('previewProjectId');
        return next;
    }

    if (entity === 'projects') {
        const previous = readOpenedProjectId(current) || current.get('previewId')?.trim() || undefined;
        if (id) params.set(PROJECT_ID_QUERY_PARAM, id);
        else params.delete(PROJECT_ID_QUERY_PARAM);
        if (!id || previous !== id) {
            params.delete(REQUIREMENT_ID_QUERY_PARAM);
            params.delete(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM);
            params.delete(BUG_ID_QUERY_PARAM);
        }
        return params;
    }

    params.delete(PROJECT_ID_QUERY_PARAM);
    params.delete(REQUIREMENT_ID_QUERY_PARAM);
    params.delete(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM);
    if (id) params.set(BUG_ID_QUERY_PARAM, id);
    else params.delete(BUG_ID_QUERY_PARAM);
    return params;
}

function goToViewList(
    navigate: ReturnType<typeof useNavigate>,
    spaceId: string,
    replace = false,
) {
    const next = new URLSearchParams();
    if (spaceId) next.set('spaceId', spaceId);
    navigate({
        pathname: '/project-space/view-management',
        search: next.size > 0 ? `?${next.toString()}` : '',
    }, { replace });
}
