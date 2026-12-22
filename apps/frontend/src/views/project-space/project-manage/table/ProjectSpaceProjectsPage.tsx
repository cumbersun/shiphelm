import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { listRead } from '@/views/codrive-agent/context/pageRead';
import { resolveProjectColumnPresetKey } from '@/components/advanced-entity/queryListColumnDefaults';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { ManagementColumnTitle } from '@/components/advanced-entity/ManagementColumnTitle';
import { useListOperationFeedback } from '@/components/advanced-entity/useListOperationFeedback';
import { isListBusinessColumn } from '@/components/advanced-entity/listBusinessValues';
import { ListBusinessLineCell } from '@/components/advanced-entity/ListBusinessLineCell';
import { RequirementPeopleCell } from '@/components/advanced-entity/RequirementPeopleCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import type { RequirementDisplayValue } from '@/components/advanced-entity/requirementMultiValueModel';
import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { ProjectStatusIcon } from '../create/projectCreateOptions';
import { ProjectPriorityIcon, ProjectTypeIcon } from '../../detail-sidebar/icons';
import { ProjectHealthIcon } from '../detail/sidebar/projectHealthIcons';
import { ProjectBenefitIcon } from '../detail/sidebar/projectBenefitIcons';
import { getProjectDetailStatusMeta } from '../detail/ProjectDetailDrawerModel';
import tableHeaderStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
/**
 * @file src/views/project-space/project-manage/table/ProjectSpaceProjectsPage.tsx
 * @module project-space/project-manage
 * @description 项目列表、新建项目抽屉及项目详情入口编排。
 * @owner Jory-AI-Codrive, Steve-Tools-FE, beckham-be, black-fe, jecky, jory-ai, miquel-fe, totoro-wbe, wick-fe
 */
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Table } from 'antd';
import {
    Button as GateButton,
    Select as GateSelect,
    Tooltip,
} from '@gate/gate-ui';
import type { ColumnsType, ColumnType } from 'antd/es/table';
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useProjectEnumsQuery } from '@/api/projectEnumApi';
import { PROJECT_LIST_REFRESH_EVENT, type Project } from '@/api/requirementApi';
import {
    LegacyEntityViewToolbar,
    type LegacyEntityViewState,
} from '@/components/advanced-entity/LegacyEntityViewToolbar';
import { EntityDraftColumnConfigPopover } from '@/components/advanced-entity/EntityDraftColumnConfigPopover';
import { useEntitySearch } from '@/components/advanced-entity/useEntitySearch';
import { columnPinningPaused, orderPinnedColumns, resolveColumnPins } from '@/components/advanced-entity/columnConfigModel';
import {
    ResizableTableHeaderCell,
    type ResizableTableHeaderCellProps,
} from '@/components/advanced-entity/ResizableTableHeaderCell';
import {
    MANAGEMENT_ANT_TABLE_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
    MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME,
} from '@/components/advanced-entity/managementListStyles';
import {
    createDefaultEntityViewConfig,
    normalizeEntityGroupBy,
    normalizeEntityViewConfig,
} from '@/components/advanced-entity/advancedEntityModel';
import { EntityGroupContent, EntityGroupHeader, EntityGroupLoadStatus } from '@/components/advanced-entity/EntityGroupRows';
import { ENTITY_GROUP_LEAF_PAGE_SIZE } from '@/components/advanced-entity/entityGroupModel';
import {
    useEntityCursorGrouping,
    type EntityGroupedDisplayRow,
} from '@/components/advanced-entity/useEntityCursorGrouping';
import {
    buildEntityColumnWidthStorageKey,
    loadEntityColumnWidths,
    saveEntityColumnWidths,
} from '@/components/advanced-entity/columnWidthStorage';
import {
    loadEntityListPreferences,
    saveEntityListPreferences,
    type EntityListPreferenceContext,
} from '@/components/advanced-entity/entityListPreferenceStorage';
import type {
    EntityColumnConfig,
    EntityColumnDef,
    EntityGroupPathSegment,
    EntityView,
    FilterGroup,
} from '@/components/advanced-entity/advancedEntityTypes';
import {
    readMappedQueryViewColumn,
    type QueryViewSchemaColumn,
} from '@/components/advanced-entity/queryViewPageModel';
import { ProjectDetailDrawer } from '../detail/ProjectDetailDrawer';
import {
    buildAntdTableSkeleton,
    CreateButton,
    DataTablePagination,
    PageHeader,
    SearchInput,
} from '@/ui';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { canCreateProject, PROJECT_CREATE_DENIED_MESSAGE } from '../projectCreatePermission';
import { useAgentOverlayStore } from '@/views/codrive-agent/store/agentOverlayStore';
import { EmptyState } from '@/ui/EmptyState';
import {
    getProjectListTableScroll,
    PROJECT_COLUMN_DISPLAY_ORDER,
    PROJECT_DEFAULT_VISIBLE_PRESET_KEYS,
    type ProjectColumnPresetKey,
    formatProjectActiveDays,
} from './ProjectSpaceProjectsPageModel';
import { ProjectCreateDrawer } from '../create/ProjectCreateDrawer';
import { toSingleProjectPmoUserIds } from '../projectRoleCatalog';
import {
    buildProjectEnumLabelMap,
    displayProjectLevel,
    displayProjectType,
    lookupProjectEnumLabelFromMap,
    projectBenefitLabel,
    resolveProjectBenefitValue,
    toProjectEnumSelectOptions,
} from '../projectEnumModel';
import {
    mapQueryProjectRow,
    queryEntityGroups,
    queryEntityRows,
    withEntitySortFallback,
} from '../../legacyEntityQueryAdapter';
import frameStyles from '../../ProjectSpaceManagementRenewal.module.css';
import styles from '../../ProjectManagementPage.module.css';

function safeInternalReturnPath(value: string | null) {
    const path = value?.trim() ?? '';
    if (!path || !path.startsWith('/') || path.startsWith('//')) return '';
    return path;
}

const PROJECT_DEFAULT_VIEW_ID = 'project_system_all';
const PROJECT_SYSTEM_VIEWS: EntityView[] = [
    {
        id: PROJECT_DEFAULT_VIEW_ID,
        entity: 'projects',
        name: '全部',
        visibility: 'space',
        isSystem: true,
        config: {
            baseView: 'all',
            sort: [{ field: 'created_at', order: 'desc' }],
        },
    },
];

type ProjectListRow = Project & {
    queryColumnValues?: Record<string, string>;
    queryPeopleValues?: Record<string, import('@/ui/AvatarStack').AvatarStackItem[]>;
    queryBusinessValues?: Record<string, RequirementDisplayValue[]>;
};

type ProjectDisplayRow = EntityGroupedDisplayRow<ProjectListRow>;

const PROJECT_COLUMN_PRESETS: EntityColumnDef<ProjectListRow>[] = [
    { key: 'name', label: '项目名称', fixed: 'left', width: 340, minWidth: 220, maxWidth: 640 },
    { key: 'projectType', label: '项目类型', width: 140, minWidth: 110, maxWidth: 280 },
    { key: 'healthStatus', label: '健康度', width: 120, minWidth: 96, maxWidth: 220 },
    { key: 'projectLevel', label: '项目等级', width: 110, minWidth: 88, maxWidth: 180 },
    { key: 'status', label: '状态', width: 170, minWidth: 130, maxWidth: 320 },
    { key: 'leadBusiness', label: '主导业务线', width: 240, minWidth: 140, maxWidth: 480 },
    { key: 'PMO', label: 'PMO', width: 150, minWidth: 110, maxWidth: 260 },
    { key: 'requirementCount', label: '需求数', width: 100, minWidth: 80, maxWidth: 160 },
    { key: 'approvalDate', label: '立项时间', width: 150, minWidth: 120, maxWidth: 220 },
    { key: 'PDO', label: 'PDO', width: 150, minWidth: 110, maxWidth: 260, defaultVisible: false },
    { key: 'TO', label: 'TO', width: 150, minWidth: 110, maxWidth: 260, defaultVisible: false },
    { key: 'QCO', label: 'QCO', width: 150, minWidth: 110, maxWidth: 260, defaultVisible: false },
    { key: 'benefitAchievement', label: '收益达成', width: 120, minWidth: 96, maxWidth: 220, defaultVisible: false },
];

const PROJECT_DEFAULT_VISIBLE_PRESET_KEY_SET = new Set<string>(PROJECT_DEFAULT_VISIBLE_PRESET_KEYS);

const SCHEMA_BUSINESS_COLUMN_KEYS = new Set([
    'initiatorBusiness',
    'leadBusiness',
    'collaborationBusiness',
]);

const PROJECT_LIST_DATE_FIELDS: Record<string, 'approvalDate' | 'plannedDeliveryDate' | 'plannedClosedDate' | 'closedDate'> = {
    approval_date: 'approvalDate', planned_delivery_date: 'plannedDeliveryDate',
    planned_closed_date: 'plannedClosedDate', closed_date: 'closedDate',
};

const PROJECT_CORE_MEMBER_COLUMN_KEYS = new Set(['PMO', 'PDO', 'TO', 'QCO']);

const EMPTY_COLUMN_CONFIG: EntityColumnConfig = {
    visible: [],
    order: [],
    widths: {},
};

export function createProjectSchemaColumnDefs(
    schemaColumns: QueryViewSchemaColumn[],
): EntityColumnDef<ProjectListRow>[] {
    const presetByKey = new Map(PROJECT_COLUMN_PRESETS.map((column) => [column.key, column]));
    return schemaColumns.map((column, index) => {
        const presetKey = resolveProjectColumnPresetKey(column);
        const preset = presetKey ? presetByKey.get(presetKey) : undefined;
        return {
            definition: {
                ...preset,
                key: column.key,
                label: preset?.label ?? column.label,
                width: preset?.width ?? 180,
                minWidth: preset?.minWidth ?? 100,
                maxWidth: preset?.maxWidth ?? 480,
                defaultVisible: Boolean(
                    presetKey
                    && PROJECT_DEFAULT_VISIBLE_PRESET_KEY_SET.has(presetKey)
                    && preset?.defaultVisible !== false,
                ),
            },
            orderIndex: presetKey
                ? PROJECT_COLUMN_DISPLAY_ORDER.indexOf(presetKey as ProjectColumnPresetKey)
                : -1,
            fallbackIndex: index,
        };
    }).sort((left, right) => {
        const leftOrder = left.orderIndex >= 0
            ? left.orderIndex
            : PROJECT_COLUMN_DISPLAY_ORDER.length + left.fallbackIndex;
        const rightOrder = right.orderIndex >= 0
            ? right.orderIndex
            : PROJECT_COLUMN_DISPLAY_ORDER.length + right.fallbackIndex;
        return leftOrder - rightOrder;
    }).map((item) => item.definition);
}


export function ProjectSpaceProjectsPage() {
    const [searchParams] = useSearchParams();
    const { id: detailProjectId } = useParams<{ id: string }>();
    const location = useLocation();
    const navigate = useNavigate();
    const currentSpaceId = searchParams.get('spaceId') ?? undefined;
    const currentUser = useCurrentUserStore((state) => state.user);
    const qc = useQueryClient();
    const { data: projectEnums } = useProjectEnumsQuery({ showAll: true });
    const statusLabels = useMemo(
        () => buildProjectEnumLabelMap(projectEnums?.status),
        [projectEnums?.status],
    );
    const benefitOptions = useMemo(
        () => toProjectEnumSelectOptions(projectEnums?.benefitAchievement),
        [projectEnums?.benefitAchievement],
    );
    const [projectEntityView, setProjectEntityView] = useState<LegacyEntityViewState | null>(null);
    const commandSearchRef = useRef(searchParams.get('source') === 'cmdk');
    const search = useEntitySearch(commandSearchRef.current ? searchParams.get('keyword') ?? '' : '');
    const { keyword: projectKeyword, setKeyword: setProjectKeyword, queryKeyword: debouncedProjectKeyword } = search;
    const [columnMenuOpen, setColumnMenuOpen] = useState(false);
    const [tableViewport, setTableViewport] = useState({ screen: window.innerWidth, width: 0 });
    const [projectPage, setProjectPage] = useState(1);
    const [projectPageSize, setProjectPageSize] = useState(20);
    const [projectListRefreshKey, setProjectListRefreshKey] = useState(0);
    const [projectViewError, setProjectViewError] = useState(false);
    const [projectColumnConfig, setProjectColumnConfig] = useState<EntityColumnConfig>(
        EMPTY_COLUMN_CONFIG,
    );
    const [projectViewLoading, setProjectViewLoading] = useState(() => {
        const requestedViewId = searchParams.get('viewId');
        return Boolean(requestedViewId && !PROJECT_SYSTEM_VIEWS.some((view) => view.id === requestedViewId));
    });
    const projectViewContext = useMemo(() => ({
        spaceId: currentSpaceId,
        currentUserId: currentUser?.userId,
        currentUserName: currentUser?.username,
    }), [currentSpaceId, currentUser?.userId, currentUser?.username]);
    const handleProjectViewChange = useCallback((state: LegacyEntityViewState) => {
        setProjectEntityView(state);
        setProjectPage(1);
    }, []);
    useEffect(() => {
        if (commandSearchRef.current) {
            commandSearchRef.current = false;
            return;
        }
        setProjectKeyword('');
    }, [projectEntityView?.view.id]);
    const projectColumnDefs = useMemo(
        () => createProjectSchemaColumnDefs(projectEntityView?.columns ?? []),
        [projectEntityView?.columns],
    );
    const projectDefaultColumnConfig = useMemo(
        () => createDefaultEntityViewConfig(projectColumnDefs).columns ?? EMPTY_COLUMN_CONFIG,
        [projectColumnDefs],
    );
    const projectColumnWidthStorageKey = useMemo(
        () => buildEntityColumnWidthStorageKey(
            'projects',
            currentSpaceId,
            projectEntityView?.view.id ?? PROJECT_DEFAULT_VIEW_ID,
        ),
        [currentSpaceId, projectEntityView?.view.id],
    );
    const projectListPreferenceContext = useMemo<EntityListPreferenceContext | undefined>(() => (
        projectEntityView ? {
            entity: 'projects',
            spaceId: currentSpaceId,
            currentUserId: currentUser?.userId,
            viewId: projectEntityView.view.id,
        } : undefined
    ), [currentSpaceId, currentUser?.userId, projectEntityView?.view.id]);

    useEffect(() => {
        if (projectColumnDefs.length === 0) {
            setProjectColumnConfig(EMPTY_COLUMN_CONFIG);
            return;
        }
        const preferences = projectListPreferenceContext
            ? loadEntityListPreferences(projectListPreferenceContext, {
                fields: projectEntityView?.fields ?? [],
                columns: projectColumnDefs,
            })
            : undefined;
        const normalizedColumns = normalizeEntityViewConfig({
            columns: preferences?.columns
                ?? projectEntityView?.config.columns
                ?? projectDefaultColumnConfig,
        }, projectColumnDefs).columns ?? projectDefaultColumnConfig;
        setProjectColumnConfig({
            ...normalizedColumns,
            widths: {
                ...normalizedColumns.widths,
                ...loadEntityColumnWidths(projectColumnWidthStorageKey),
            },
        });
        setProjectPageSize(preferences?.pageSize ?? projectEntityView?.config.pageSize ?? 20);
        setProjectPage(1);
    }, [
        projectColumnDefs,
        projectColumnWidthStorageKey,
        projectDefaultColumnConfig,
        projectEntityView?.config.columns,
        projectEntityView?.config.pageSize,
        projectEntityView?.fields,
        projectListPreferenceContext,
    ]);

    const handleProjectColumnConfigChange = useCallback((columns: EntityColumnConfig) => {
        setProjectColumnConfig(columns);
        saveEntityColumnWidths(projectColumnWidthStorageKey, columns.widths);
        if (projectListPreferenceContext) {
            saveEntityListPreferences(projectListPreferenceContext, { columns });
        }
    }, [projectColumnWidthStorageKey, projectListPreferenceContext]);

    const handleProjectColumnResize = useCallback((key: string, width: number) => {
        setProjectColumnConfig((current) => {
            const next = {
                ...current,
                widths: { ...current.widths, [key]: width },
            };
            saveEntityColumnWidths(projectColumnWidthStorageKey, next.widths);
            if (projectListPreferenceContext) {
                saveEntityListPreferences(projectListPreferenceContext, { columns: next });
            }
            return next;
        });
    }, [projectColumnWidthStorageKey, projectListPreferenceContext]);

    const projectListConfig = useMemo(() => {
        if (!projectEntityView) return undefined;
        const commandConditions: FilterGroup['children'] = [];
        if (searchParams.get('source') === 'cmdk') {
            const statuses = searchParams.get('status')?.split(',').filter(Boolean) ?? [];
            const priorities = searchParams.get('priority')?.split(',').filter(Boolean) ?? [];
            if (statuses.length) commandConditions.push({ type: 'condition', field: 'status', op: 'in', value: statuses });
            if (priorities.length) commandConditions.push({ type: 'condition', field: 'priority', op: 'in', value: priorities });
        }
        const commandFilter: FilterGroup | undefined = commandConditions.length ? { type: 'group', logic: 'and', children: commandConditions } : undefined;
        return withEntitySortFallback(
            {
                ...projectEntityView.config,
                filter: commandFilter
                    ? projectEntityView.config.filter
                        ? { type: 'group', logic: 'and', children: [projectEntityView.config.filter, commandFilter] }
                        : commandFilter
                    : projectEntityView.config.filter,
                keyword: debouncedProjectKeyword.trim() || undefined,
                pageSize: projectPageSize,
            },
            projectEntityView.fields,
            ['updated_at', 'updatedAt'],
            'desc',
        );
    }, [debouncedProjectKeyword, projectEntityView, projectPageSize, searchParams]);
    usePublishPageSnapshot({ viewId: projectEntityView?.view.id, filters: projectListConfig && {
        keyword: projectListConfig.keyword, filter: projectListConfig.filter, baseView: projectListConfig.baseView },
        read: projectListConfig ? listRead('projects', projectListConfig, currentSpaceId) : { unavailable: '项目视图条件尚未加载' },
    });
    const projectGroupBy = useMemo(
        () => normalizeEntityGroupBy(projectListConfig?.groupBy, projectEntityView?.fields ?? []) ?? [],
        [projectEntityView?.fields, projectListConfig?.groupBy],
    );
    const projectsQuery = useQuery({
        queryKey: [
            'projects',
            currentSpaceId,
            'query-platform-view',
            currentUser?.userId,
            projectEntityView?.view.id,
            projectListConfig,
            projectEntityView?.columns,
            projectPage,
            projectPageSize,
        ],
        queryFn: async () => {
            const response = await queryEntityRows({
                queryEntity: 'project',
                fields: projectEntityView!.fields,
                config: projectListConfig!,
                spaceId: currentSpaceId,
                currentUserId: currentUser?.userId,
                page: projectPage,
                pageSize: projectPageSize,
                columns: projectEntityView!.columns,
            });
            return {
                rows: response.items.map((item) => mapQueryProjectRow(
                    item,
                    projectEntityView!.columns,
                    response.dicts,
                )),
                total: response.pagination.total,
            };
        },
        enabled: Boolean(
            search.ready && !projectViewLoading
            && projectEntityView
            && projectEntityView.columns.length > 0
            && projectListConfig
            && projectGroupBy.length === 0
        ),
        placeholderData: (previous) => previous,
    });
    const loadProjectRows = useCallback(async (path: EntityGroupPathSegment[], cursor?: string) => {
        if (!projectEntityView || !projectListConfig) throw new Error('当前视图尚未就绪');
        const response = await queryEntityRows({
            queryEntity: 'project',
            fields: projectEntityView.fields,
            config: projectListConfig,
            spaceId: currentSpaceId,
            currentUserId: currentUser?.userId,
            pageSize: ENTITY_GROUP_LEAF_PAGE_SIZE,
            cursor,
            groupMode: 'combination',
            groupPath: path,
            columns: projectEntityView.columns,
        });
        return {
            rows: response.items.map((item) => mapQueryProjectRow(
                item,
                projectEntityView.columns,
                response.dicts,
            )),
            total: response.pagination.total,
            pageSize: response.pagination.pageSize,
            hasMore: response.pagination.hasMore,
            nextCursor: response.pagination.nextCursor,
            dicts: response.dicts,
        };
    }, [currentSpaceId, currentUser?.userId, projectEntityView, projectListConfig]);
    const loadProjectGroups = useCallback(async () => {
        if (!projectEntityView || !projectListConfig) throw new Error('当前视图尚未就绪');
        return queryEntityGroups('project', projectEntityView.fields, {
            groupMode: 'combination',
            config: projectListConfig,
            spaceId: currentSpaceId,
            currentUserId: currentUser?.userId,
        });
    }, [currentSpaceId, currentUser?.userId, projectEntityView, projectListConfig]);
    const projectCursorList = useEntityCursorGrouping<ProjectListRow>({
        enabled: Boolean(
            !projectViewLoading
            && projectEntityView
            && projectEntityView.columns.length > 0
            && projectListConfig
            && projectGroupBy.length > 0
        ),
        groupBy: projectGroupBy,
        fields: projectEntityView?.fields ?? [],
        resetKey: JSON.stringify([
            currentSpaceId,
            currentUser?.userId,
            projectEntityView?.view.id,
            projectListConfig,
            projectEntityView?.columns,
        ]),
        silentRefreshKey: projectListRefreshKey,
        getRowId: (row) => row.id,
        loadGroups: loadProjectGroups,
        loadRows: loadProjectRows,
    });
    const [drawerOpen, setDrawerOpen] = useState(false);
    const setDetailOpen = useAgentOverlayStore((s) => s.setDetailOpen);
    const collapseToDrawerIfHalfOpen = useAgentOverlayStore(
        (s) => s.collapseToDrawerIfHalfOpen,
    );
    const [detailProject, setDetailProject] = useState<Project | null>(null);
    const [previewProjectIds, setPreviewProjectIds] = useState<string[]>([]);
    const list: ProjectDisplayRow[] = projectCursorList.grouped
        ? projectCursorList.groupedRows
        : (projectsQuery.data?.rows ?? []).map((row) => ({
            kind: 'entity',
            id: `entity:ungrouped:${row.id}`,
            row,
            leafId: '__ungrouped__',
        }));
    const projectTotal = projectsQuery.data?.total ?? 0;
    const queryPending = projectCursorList.grouped ? projectCursorList.groupsLoading : projectsQuery.isFetching;
    const searchOperation = useListOperationFeedback(queryPending || !search.ready, `${currentSpaceId}:${projectEntityView?.view.id}`);
    const queryFailed = projectCursorList.grouped ? Boolean(projectCursorList.groupsError) : projectsQuery.isError;
    const retryQuery = () => projectCursorList.grouped ? projectCursorList.retryGroups() : void projectsQuery.refetch();
    const projectPageCount = Math.max(1, Math.ceil(projectTotal / projectPageSize));
    const safeProjectPage = Math.min(projectPage, projectPageCount);
    const projectPageSizeOptions = ['10', '20', '50', '100'].map((value) => ({
        value,
        label: `${value} 条/页`,
    }));

    // REQ-9603：仅系统管理员和资源池 PMO 可创建项目；真正的拦截在后端，这里只是不让人白点。
    const projectCreateAllowed = canCreateProject(currentUser);
    const handleOpenDrawer = () => {
        if (!projectCreateAllowed) return;
        collapseToDrawerIfHalfOpen();
        setDrawerOpen(true);
    };

    useEffect(() => {
        setDetailOpen(Boolean(detailProjectId) || drawerOpen);
    }, [detailProjectId, drawerOpen, setDetailOpen]);

    // 依赖变化时不能先写 false：从列表进入 /projects/:id 会先执行旧 effect 的 cleanup，
    // 造成 Agent 半屏态闪烁，并与详情抽屉内的 detailOpen 写入互相覆盖。
    useEffect(() => () => {
        setDetailOpen(false);
    }, [setDetailOpen]);

    useEffect(() => {
        if (detailProjectId) collapseToDrawerIfHalfOpen();
    }, [collapseToDrawerIfHalfOpen, detailProjectId]);

    const handleCloseDrawer = () => {
        setDrawerOpen(false);
    };

    async function refreshProjectList(spaceId?: string) {
        if (projectGroupBy.length > 0) {
            setProjectListRefreshKey((current) => current + 1);
        }
        await Promise.all([
            qc.refetchQueries({ queryKey: ['projects', spaceId] }),
            qc.refetchQueries({ queryKey: ['projects-summary', spaceId] }),
        ]);
    }

    /**
     * T75：分组态的数据在 useEntityCursorGrouping 自持的 state 里，invalidateQueries 命中不到，
     * 只能靠这个全局事件通知本页重载——Abee（limen）建项目后不手动刷新也能看到。
     * refreshProjectList 每次渲染都是新函数（闭包里带着当次的 projectGroupBy/qc），用 ref
     * 存最新一版再在事件里调，避免只订阅一次却调到首帧的旧闭包。
     */
    const refreshProjectListRef = useRef(refreshProjectList);
    refreshProjectListRef.current = refreshProjectList;
    useEffect(() => {
        const handler = () => { void refreshProjectListRef.current(currentSpaceId); };
        window.addEventListener(PROJECT_LIST_REFRESH_EVENT, handler);
        return () => window.removeEventListener(PROJECT_LIST_REFRESH_EVENT, handler);
    }, [currentSpaceId]);

    const handleCloseDetailDrawer = useCallback(() => {
        setDetailProject(null);
        // 平铺列表由详情抽屉刷新查询缓存；分组数据需要单独静默刷新。
        if (projectGroupBy.length > 0) setProjectListRefreshKey((current) => current + 1);

        const returnTo = safeInternalReturnPath(searchParams.get('returnTo'));
        if (returnTo) {
            navigate(returnTo, { replace: true });
            return;
        }

        navigate({ pathname: '/project-space/projects', search: location.search }, { replace: true });
    }, [location.search, navigate, projectGroupBy.length, searchParams]);

    const baseColumns: ColumnsType<ProjectListRow> = useMemo(() => [
        {
            title: '名称',
            dataIndex: 'name',
            key: 'name',
            width: 340,
            ellipsis: true,
            fixed: 'left',
            render: (name: string, record) => <ListTitleCell title={name} entityLabel="项目"
                href={`/project-space/projects/${encodeURIComponent(record.id)}${location.search}`}
                icon={<SidebarMenuItemIcon itemKey="/project-space/projects" fallback={null} />} />,
        },
        {
            title: '状态',
            dataIndex: 'status',
            key: 'status',
            width: 170,
            render: (status: string, record) => {
                const duration = formatProjectActiveDays(record);
                const detailMeta = getProjectDetailStatusMeta(status, statusLabels);
                return (
                    <div className="inline-flex max-w-full min-w-0 items-center gap-2 align-middle">
                        <EntityPropertyValue icon={<ProjectStatusIcon status={status} />}>{detailMeta.label}</EntityPropertyValue>
                        {duration && <span className="min-w-0 truncate text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]"
                            title={duration}>
                            {duration}
                        </span>}
                    </div>
                );
            },
        },
        {
            title: '项目等级',
            dataIndex: 'projectLevel',
            key: 'projectLevel',
            width: 110,
            render: (projectLevel: string) => {
                const label = displayProjectLevel(projectLevel);
                if (label === '—') {
                    return <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>;
                }
                return (
                    <EntityPropertyValue icon={<ProjectPriorityIcon />}>{label}</EntityPropertyValue>
                );
            },
        },
        {
            title: '健康度',
            dataIndex: 'healthStatus',
            key: 'healthStatus',
            width: 120,
            render: (healthStatus: string) => {
                if (!healthStatus?.trim()) {
                    return <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>;
                }
                const label = lookupProjectEnumLabelFromMap(
                    { healthStatus: projectEnums?.healthStatus },
                    'healthStatus',
                    healthStatus,
                    healthStatus,
                );
                return (
                    <EntityPropertyValue icon={<ProjectHealthIcon value={healthStatus} />}>{label}</EntityPropertyValue>
                );
            },
        },
        {
            title: '项目类型',
            dataIndex: 'projectType',
            key: 'projectType',
            width: 140,
            render: (projectType: string) => (
                <EntityPropertyValue icon={<ProjectTypeIcon />} empty={!projectType}>{displayProjectType(projectType, projectEnums?.projectType)}</EntityPropertyValue>
            ),
        },
        {
            title: '收益达成',
            dataIndex: 'benefitAchievement',
            key: 'benefitAchievement',
            width: 120,
            render: (benefitAchievement: string) => {
                // 库里可能存旧值或中文，先归一化再取中文；对不上就原样显示，不吞数据
                const raw = benefitAchievement?.trim() ?? '';
                const value = resolveProjectBenefitValue(raw, benefitOptions);
                const label = value ? projectBenefitLabel(value, benefitOptions, raw) : raw;
                if (!label) {
                    return <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>;
                }
                return (
                    <EntityPropertyValue icon={<ProjectBenefitIcon />}>{label}</EntityPropertyValue>
                );
            },
        },
    ], [benefitOptions, projectEnums, statusLabels, location.search]);
    const baseProjectColumnByKey = new Map(
        baseColumns.flatMap((column) => (
            typeof column.key === 'string' ? [[column.key, column] as const] : []
        )),
    );
    const projectSchemaColumnByKey = new Map(
        (projectEntityView?.columns ?? []).map((column) => [column.key, column]),
    );
    const projectColumnDefByKey = new Map(projectColumnDefs.map((column) => [column.key, column]));
    const projectPins = resolveColumnPins(projectColumnConfig, projectColumnDefs);
    const pinnedWidth = projectPins.reduce((sum, key) => sum + (projectColumnConfig.widths[key] ?? projectColumnDefByKey.get(key)?.width ?? 160), 0);
    const pinningPaused = columnPinningPaused(tableViewport.screen, tableViewport.width, pinnedWidth);
    const visibleProjectColumnKeys = orderPinnedColumns(projectColumnConfig.order, projectPins).filter(
        (key) => projectColumnConfig.visible.includes(key),
    );
    const columns: ColumnsType<ProjectListRow> = visibleProjectColumnKeys.flatMap((key) => {
        const schemaColumn = projectSchemaColumnByKey.get(key);
        const semanticKey = schemaColumn ? resolveProjectColumnPresetKey(schemaColumn) : undefined;
        const baseColumn = semanticKey ? baseProjectColumnByKey.get(semanticKey) : undefined;
        const definition = projectColumnDefByKey.get(key);
        if (!schemaColumn || !definition) return [];
        const width = projectColumnConfig.widths[key] ?? definition?.width ?? 160;
        const useSchemaBusinessValue = isListBusinessColumn(schemaColumn) || (semanticKey !== undefined
            && SCHEMA_BUSINESS_COLUMN_KEYS.has(semanticKey));
        const useSchemaCoreMemberValue = semanticKey !== undefined
            && PROJECT_CORE_MEMBER_COLUMN_KEYS.has(semanticKey);
        return [{
            ...baseColumn,
            fixed: !pinningPaused && projectPins.includes(key) ? 'left' : undefined,
            key,
            title: <ManagementColumnTitle label={definition.label} direction={!queryPending && !queryFailed ? projectEntityView?.config.sort?.find(rule => rule.field === key)?.order : undefined}>{definition.label}</ManagementColumnTitle>,
            width,
            render: useSchemaBusinessValue
                ? ((_value: unknown, record: ProjectListRow) => {
                    return <ListBusinessLineCell values={record.queryBusinessValues?.[key]} label={definition.label} />;
                })
                : useSchemaCoreMemberValue
                    ? ((_value: unknown, record: ProjectListRow) => {
                        const roleKey = semanticKey!;
                        const members = (record as any).members;
                        if (!Array.isArray(members) || members.length === 0) {
                            return <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>;
                        }
                        const group = members.find(
                            (m: any) => String(m.memberType).toUpperCase() === 'OWNER' && String(m.roleKey).toUpperCase() === roleKey && Array.isArray(m.users) && m.users.length > 0,
                        );
                        if (!group) {
                            return <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>;
                        }
                        const items = group.users.map((u: any) => ({
                            id: u.userId ?? u.id ?? '',
                            name: u.username ?? u.name ?? '',
                            avatarUrl: u.avatarUrl ?? u.avatar_url ?? undefined,
                        })).filter((item: any) => item.id && item.name);
                        const visibleItems = roleKey === 'PMO'
                            ? items.filter((item: { id: string }) => item.id === toSingleProjectPmoUserIds(items.map((entry: { id: string }) => entry.id))[0]).slice(0, 1)
                            : items;
                        if (visibleItems.length === 0) {
                            return <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>;
                        }
                        return <RequirementPeopleCell items={visibleItems} roleKey={roleKey} detailLabel="查看项目详情" />;
                    })
                    : ['created_at', 'updated_at', 'createdAt', 'updatedAt'].includes(key)
                        ? ((_value: unknown, record: ProjectListRow) => <RequirementListTimeCell enhanced includeTime value={key.startsWith('created') ? record.createdAt : record.updatedAt} />)
                    : PROJECT_LIST_DATE_FIELDS[key]
                        ? ((_value: unknown, record: ProjectListRow) => <RequirementListTimeCell enhanced value={record[PROJECT_LIST_DATE_FIELDS[key]]} />)
                    : key === 'created_by'
                        ? ((_value: unknown, record: ProjectListRow) => <RequirementPeopleCell roleKey="创建人" detailLabel="查看项目详情" items={record.queryPeopleValues?.[key] ?? []} />)
                    : baseColumn?.render ?? ((_value: unknown, record: ProjectListRow) => (
                        <span
                            className="block min-w-0 truncate text-[13px] text-[var(--app-text)]"
                            title={readMappedQueryViewColumn(record, key)}
                        >
                            {readMappedQueryViewColumn(record, key)}
                        </span>
                    )),
            onHeaderCell: () => ({
                columnKey: key,
                width,
                minWidth: definition?.minWidth,
                maxWidth: definition?.maxWidth,
                resizable: true,
                onColumnResize: handleProjectColumnResize,
            } as ResizableTableHeaderCellProps),
        }];
    });
    const displayColumns: ColumnsType<ProjectDisplayRow> = columns.map((column, columnIndex) => {
        const sourceColumn = column as ColumnType<ProjectListRow>;
        return ({
        ...sourceColumn,
        align: columns.length > 1 && columnIndex === columns.length - 1 ? 'right' : undefined,
        render: (_value: unknown, record: ProjectDisplayRow, rowIndex: number) => {
            if (record.kind === 'group') {
                if (columnIndex > 0) return { children: null, props: { colSpan: 0 } };
                return {
                    children: (
                        <EntityGroupHeader
                            node={record.node}
                            expanded={record.expanded}
                            onToggle={() => projectCursorList.toggleGroup(record.node)}
                        />
                    ),
                    props: { colSpan: columns.length },
                };
            }
            if (record.kind === 'status') {
                if (columnIndex > 0) return { children: null, props: { colSpan: 0 } };
                return {
                    children: (
                        <EntityGroupLoadStatus
                            state={record.state}
                            depth={record.depth}
                            path={record.path}
                            onLoadMore={() => projectCursorList.loadMore(record.leafId, record.path)}
                            onRetry={() => projectCursorList.retryLeaf(record.leafId, record.path)}
                        />
                    ),
                    props: { colSpan: columns.length },
                };
            }
            const dataIndex = typeof sourceColumn.dataIndex === 'string' ? sourceColumn.dataIndex : undefined;
            const cellValue = dataIndex ? record.row[dataIndex as keyof ProjectListRow] : undefined;
            const content = typeof sourceColumn.render === 'function'
                ? sourceColumn.render(cellValue, record.row, rowIndex)
                : String(cellValue ?? '-');
            if (projectGroupBy.length === 0 || columnIndex > 0) return content;
            if (
                typeof content === 'object'
                && content !== null
                && 'props' in content
                && 'children' in content
            ) {
                return {
                    ...content,
                    children: (
                        <EntityGroupContent depth={projectGroupBy.length}>
                            {(content as { children?: ReactNode }).children}
                        </EntityGroupContent>
                    ),
                };
            }
            return (
                <EntityGroupContent depth={projectGroupBy.length}>
                    {content as ReactNode}
                </EntityGroupContent>
            );
        },
    } as ColumnType<ProjectDisplayRow>);
    });

    const projectListLoading = projectCursorList.grouped
        ? projectCursorList.groupsLoading
        : projectsQuery.isLoading;
    // 视图就绪前列表查询是 disabled 的，此时 isLoading 为 false；缺了这个兜底会在
    // 视图元数据回来之前露出「暂无项目」空态（与 BugsWorkspace 的 isFetching 判断对齐）
    const projectViewReady = Boolean(projectEntityView && projectEntityView.columns.length > 0);
    // 首屏（还没有任何行）用骨架占位；视图切换期间同样按首屏处理，避免闪出「暂无项目」空态
    const projectSkeleton = useMemo(
        () => ((projectListLoading || projectViewLoading || !projectViewReady) && list.length === 0
            ? buildAntdTableSkeleton<ProjectDisplayRow>(displayColumns)
            : null),
        [displayColumns, list.length, projectListLoading, projectViewLoading, projectViewReady],
    );

    const tableAreaRef = useRef<HTMLDivElement>(null);
    const [tableScrollY, setTableScrollY] = useState(320);
    const tableScroll = useMemo(() => getProjectListTableScroll(tableScrollY), [tableScrollY]);
    const configuredTableScroll = useMemo(() => ({
        ...tableScroll,
        x: Math.max(720, displayColumns.reduce((sum, column) => sum + Number(column?.width ?? 160), 0)),
    }), [displayColumns, tableScroll]);

    useLayoutEffect(() => {
        const tableArea = tableAreaRef.current;
        if (!tableArea) return undefined;

        let animationFrameId: number | undefined;
        const updateTableScrollHeight = () => {
            setTableViewport(previous => previous.screen === window.innerWidth && previous.width === tableArea.clientWidth
                ? previous : { screen: window.innerWidth, width: tableArea.clientWidth });
            const headerHeight = tableArea
                .querySelector<HTMLElement>('.ant-table-thead')
                ?.getBoundingClientRect().height ?? 40;
            const nextHeight = Math.max(1, Math.floor(tableArea.clientHeight - headerHeight));
            setTableScrollY((currentHeight) => (
                currentHeight === nextHeight ? currentHeight : nextHeight
            ));
        };
        const scheduleTableScrollHeightUpdate = () => {
            if (animationFrameId !== undefined) cancelAnimationFrame(animationFrameId);
            animationFrameId = requestAnimationFrame(() => {
                animationFrameId = undefined;
                updateTableScrollHeight();
            });
        };

        scheduleTableScrollHeightUpdate();
        window.addEventListener('resize', scheduleTableScrollHeightUpdate);
        if (typeof ResizeObserver === 'undefined') {
            return () => {
                window.removeEventListener('resize', scheduleTableScrollHeightUpdate);
                if (animationFrameId !== undefined) cancelAnimationFrame(animationFrameId);
            };
        }

        const resizeObserver = new ResizeObserver(scheduleTableScrollHeightUpdate);
        resizeObserver.observe(tableArea);
        return () => {
            resizeObserver.disconnect();
            window.removeEventListener('resize', scheduleTableScrollHeightUpdate);
            if (animationFrameId !== undefined) cancelAnimationFrame(animationFrameId);
        };
    }, [list.length]);

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${frameStyles.page} project-space-renewal-page`}>
            <div className={frameStyles.surface}>
            <PageHeader
                title="项目管理"
                className={frameStyles.header}
                showIcon={false}
                variant="management"
            />

            <div className={`flex flex-col ${frameStyles.body} ${styles.body}`}>
                <section className={`${MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME} !border-0`}>
                    <LegacyEntityViewToolbar
                        showFilterSummary
                        queryFeedback={{ pending: queryPending, failed: queryFailed, total: projectGroupBy.length ? undefined : projectTotal, onRetry: retryQuery }}
                        queryEntity="project"
                        frontendEntity="projects"
                        systemViews={PROJECT_SYSTEM_VIEWS}
                        defaultViewId={PROJECT_DEFAULT_VIEW_ID}
                        context={projectViewContext}
                        persistTemporaryFilters
                        variant="renewal"
                        density="compact"
                        primaryAction={(
                            // 禁用态按钮不触发鼠标事件，提示挂在外层 span 上；title 兜底键盘与无 hover 的场景。
                            <Tooltip disabled={projectCreateAllowed} label={PROJECT_CREATE_DENIED_MESSAGE}>
                                <span className="inline-flex shrink-0" title={projectCreateAllowed ? undefined : PROJECT_CREATE_DENIED_MESSAGE}>
                                    <CreateButton iconSize={14} size="xs" h={32} px={12} radius={99} disabled={!projectCreateAllowed} onClick={handleOpenDrawer}>
                                        新建项目
                                    </CreateButton>
                                </span>
                            </Tooltip>
                        )}
                        saveConfigPatch={{
                            columns: projectColumnConfig,
                            pageSize: projectPageSize,
                        }}
                        leadingActions={(
                            <SearchInput
                                className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                                styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                                iconVariant="management-list"
                                size="xs"
                                h={32}
                                placeholder="搜索项目标题"
                                aria-label="搜索项目标题"
                                htmlType="search"
                                enterKeyHint="search"
                                loading={searchOperation.owns('search') && (!search.ready || queryPending)}
                                onCompositionStart={search.onCompositionStart}
                                onCompositionEnd={event => search.onCompositionEnd(event.currentTarget.value)}
                                onKeyDown={search.onKeyDown}
                                value={projectKeyword}
                                onChange={(event) => {
                                    searchOperation.begin('search');
                                    setProjectKeyword(event.target.value);
                                    setProjectPage(1);
                                }}
                                onClear={() => {
                                    searchOperation.begin('search');
                                    search.clear();
                                    setProjectPage(1);
                                }}
                            />
                        )}
                        trailingActions={(
                            <EntityDraftColumnConfigPopover
                                iconOnly
                                open={columnMenuOpen}
                                onOpenChange={setColumnMenuOpen}
                                fields={projectEntityView?.fields ?? []}
                                defaultValue={projectDefaultColumnConfig}
                                pinningPaused={pinningPaused}
                                columns={projectColumnDefs}
                                value={projectColumnConfig}
                                onChange={handleProjectColumnConfigChange}
                            />
                        )}
                        onChange={handleProjectViewChange}
                        onRequestedViewLoadingChange={setProjectViewLoading}
                        onRequestedViewErrorChange={setProjectViewError}
                    />

                    {projectKeyword.trim() && <span role="status" aria-live="polite" className="px-2 py-1 text-[12px] text-[var(--color-text-text-secondary)]">
                        {search.composing ? '正在输入…' : !search.ready || queryPending ? '正在搜索…' : queryFailed ? '搜索失败，请重试' : projectCursorList.grouped ? '分组结果已更新' : `共 ${projectTotal} 个项目`}
                    </span>}
                    {!projectViewError && <div className="flex min-h-0 flex-1 flex-col overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))]">
                        <div ref={tableAreaRef} className="flex min-h-0 flex-1 overflow-hidden">
                            <Table<ProjectDisplayRow>
                                size="small"
                                rowKey="id"
                                columns={projectSkeleton ? projectSkeleton.columns : displayColumns}
                                dataSource={projectSkeleton ? projectSkeleton.dataSource : list}
                                pagination={false}
                                // 首屏走骨架行，不再叠 antd 的转圈遮罩；有数据的刷新态仍用原生 loading
                                loading={projectSkeleton ? false : projectListLoading}
                                tableLayout="fixed"
                                components={{
                                    header: {
                                        cell: ResizableTableHeaderCell,
                                    },
                                }}
                                locale={{
                                    emptyText: <EmptyState label="暂无项目" className="py-12" />,
                                }}
                                scroll={configuredTableScroll}
                                style={{ '--ant-table-header-border-radius': '4px' } as CSSProperties}
                                className={`project-list-table ${MANAGEMENT_ANT_TABLE_CLASS_NAME} ${tableHeaderStyles.table}`}
                                onRow={projectSkeleton ? undefined : (record) => ({
                                    onClick: () => {
                                        if (record.kind !== 'entity') return;
                                        collapseToDrawerIfHalfOpen();
                                        setDetailProject(record.row);
                                        setPreviewProjectIds(
                                            list
                                                .filter((row): row is Extract<ProjectDisplayRow, { kind: 'entity' }> => row.kind === 'entity')
                                                .map((row) => row.row.id),
                                        );
                                        navigate({
                                            pathname: `/project-space/projects/${encodeURIComponent(record.row.id)}`,
                                            search: location.search,
                                        });
                                    },
                                    className: record.kind === 'entity'
                                        ? `cursor-pointer${record.row.id === detailProjectId ? ' project-list-row-active' : ''}`
                                        : '',
                                    'aria-selected': record.kind === 'entity' ? record.row.id === detailProjectId : undefined,
                                })}
                            />
                        </div>
                        {!projectCursorList.grouped && projectTotal > 0 ? (
                            <DataTablePagination
                                bordered={false}
                                className={frameStyles.pagination}
                                start={<span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">共 {projectTotal} 个项目</span>}
                                end={(
                                    <GateSelect
                                        data={projectPageSizeOptions}
                                        value={String(projectPageSize)}
                                        allowDeselect={false}
                                        size="sm"
                                        className="w-[104px]"
                                        classNames={{
                                            wrapper: '!w-[104px]',
                                            input: '!h-8 !rounded-full !border-0 !bg-[var(--color-bg-secondary,var(--app-surface-alt))] !px-3 !text-[12px] !font-medium !text-[var(--color-text-text-primary,var(--app-text))]',
                                        }}
                                        onChange={(value: string | null) => {
                                            const nextPageSize = Number(value) || 20;
                                            setProjectPage(1);
                                            setProjectPageSize(nextPageSize);
                                            if (projectListPreferenceContext) {
                                                saveEntityListPreferences(projectListPreferenceContext, {
                                                    pageSize: nextPageSize,
                                                });
                                            }
                                        }}
                                    />
                                )}
                                pagination={{
                                    total: projectPageCount,
                                    value: safeProjectPage,
                                    size: 'sm',
                                    className: 'project-list-pagination',
                                    classNames: {
                                        root: '!flex !items-center !gap-1',
                                        control: '!flex !h-8 !min-w-8 !items-center !justify-center !rounded-full !px-0 !text-[14px] !font-medium !leading-none data-[active=true]:!bg-[var(--color-bg-secondary,var(--app-surface-alt))] data-[active=true]:!text-[var(--color-text-text-primary,var(--app-text))]',
                                        dots: '!flex !h-8 !min-w-8 !items-center !justify-center !px-0 !text-[14px] !leading-none',
                                    },
                                    onChange: setProjectPage,
                                }}
                            />
                        ) : null}
                        {projectCursorList.groupsError ? (
                            <div className="shrink-0 px-3 py-2 text-[12px] text-[var(--color-text-text-error,var(--app-danger))]">
                                {projectCursorList.groupsError}
                                <GateButton type="text" size="xxs" onClick={projectCursorList.retryGroups}>重试</GateButton>
                            </div>
                        ) : null}
                    </div>}
                </section>
            </div>
            </div>

            <ProjectDetailDrawer
                open={Boolean(detailProjectId)}
                onClose={handleCloseDetailDrawer}
                project={detailProject?.id === detailProjectId
                    ? detailProject
                    : projectsQuery.data?.rows.find((project) => project.id === detailProjectId) ?? null}
                projectId={detailProjectId ?? null}
                projectIds={previewProjectIds}
                onProjectIdChange={(nextProjectId) => {
                    setDetailProject(
                        projectsQuery.data?.rows.find((project) => project.id === nextProjectId) ?? null,
                    );
                    navigate({
                        pathname: `/project-space/projects/${encodeURIComponent(nextProjectId)}`,
                        search: location.search,
                    });
                }}
            />

            <ProjectCreateDrawer
                open={drawerOpen}
                spaceId={currentSpaceId}
                onClose={handleCloseDrawer}
                onCreated={() => refreshProjectList(currentSpaceId)}
            />
        </div>
    );
}
