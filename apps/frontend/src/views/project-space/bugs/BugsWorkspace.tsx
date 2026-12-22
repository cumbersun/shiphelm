import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { listRead } from '@/views/codrive-agent/context/pageRead';
import { resolveBugColumnPresetKey } from '@/components/advanced-entity/queryListColumnDefaults';
import { EntityStatusDuration } from '@/components/advanced-entity/EntityStatusDuration';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { ListNumberCell } from '@/components/advanced-entity/ListNumberCell';
import tableHeaderStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { ManagementColumnTitle } from '@/components/advanced-entity/ManagementColumnTitle';
import { RequirementRelationCell } from '@/components/advanced-entity/RequirementRelationCell';
import { RequirementDocumentIcon } from '@/views/requirement-lifecycle/RequirementDocumentIcon';
import { ListBusinessLineCell } from '@/components/advanced-entity/ListBusinessLineCell';
import { isListBusinessColumn } from '@/components/advanced-entity/listBusinessValues';
import { RequirementPeopleCell } from '@/components/advanced-entity/RequirementPeopleCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import type { RequirementDisplayValue } from '@/components/advanced-entity/requirementMultiValueModel';
import { renderBugStatusValue, renderBugSeverityValue, renderBugClientTypeValue } from '@/components/advanced-entity/entityPropertyCells';
import { useCallback, useEffect, useMemo, useState, type MouseEvent, type ReactNode } from 'react';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import layoutStyles from '../ProjectSpaceManagementRenewal.module.css';
import { useDebounce } from 'ahooks';
import { Button, Select as GateSelect, Tooltip as GateTooltip } from '@gate/gate-ui';
import {
    DataTable,
    DataTablePagination,
    SearchInput,
    type DataTableColumnDef,
} from '@/ui';
import { BUG_LIST_REFRESH_EVENT, useBugEnumsQuery, type BugEnumItem } from '@/api/bugApi';
import type { LegacyEntityViewState } from '@/components/advanced-entity/LegacyEntityViewToolbar';
import { ColumnConfigPopover } from '@/components/advanced-entity/ColumnConfigPopover';
import {
    MANAGEMENT_DATA_TABLE_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
} from '@/components/advanced-entity/managementListStyles';
import type { TableColumnResizeHandler } from '@/components/advanced-entity/ResizableTableHeaderCell';
import { useAgentOverlayStore } from '@/views/codrive-agent/store/agentOverlayStore';
import { RequirementDetailPreviewDrawer } from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';
import {
    mergeRequirementDrawerShareSearchParams,
    resolveRequirementDetailPreviewAction,
} from '@/views/requirement-lifecycle/requirementDetailPreview';
import {
    createDefaultEntityViewConfig,
    normalizeEntityGroupBy,
    normalizeEntityViewConfig,
} from '@/components/advanced-entity/advancedEntityModel';
import { EntityGroupContent, EntityGroupHeader, EntityGroupLoadStatus } from '@/components/advanced-entity/EntityGroupRows';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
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
    EntityViewConfig,
} from '@/components/advanced-entity/advancedEntityTypes';
import {
    queryViewColumnMatches,
    readMappedQueryViewColumn,
    type QueryViewSchemaColumn,
} from '@/components/advanced-entity/queryViewPageModel';
import {
    buildBugWorkspaceEntityConfig,
    queryEntityGroups,
    queryBugsByEntityView,
    type BugWorkspaceAdvancedFilters,
    withEntitySortFallback,
} from '@/views/project-space/legacyEntityQueryAdapter';
import {
    type BugGroupField,
    type BugListItem,
    type BugSeverity,
    type BugSortField,
    type BugStatus,
    type AssigneeInfo,
} from '@/types/bug';
import { EmptyState } from '@/ui/EmptyState';

function lookupEnumLabel(items: BugEnumItem[] | undefined, key: string | undefined | null): string {
    if (!key) return '-';
    const hit = items?.find((it) => it.key === key);
    return hit?.cnValue || key;
}

const DEFAULT_PAGE_SIZE = 20;

/** 客户端兜底排序键（后端不支持 sortBy=updatedAt 时仍按字符串排序合理） */
const SORT_FIELD_TO_BACKEND: Record<BugSortField, string> = {
    updatedAt: 'updated_at',
    createdAt: 'created_at',
    severity: 'severity',
    status: 'status',
    bugNo: 'bug_seq',
};

type AdvancedFilters = BugWorkspaceAdvancedFilters;

type BugListRow = BugListItem & {
    queryColumnValues?: Record<string, string>;
    queryBusinessValues?: Record<string, RequirementDisplayValue[]>;
};

type BugTableRow = EntityGroupedDisplayRow<BugListRow>;

function stripRichText(value?: string | null): string {
    const html = (value ?? '').trim();
    if (!html) return '';
    if (typeof window === 'undefined') return html.replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim();
    const container = window.document.createElement('div');
    container.innerHTML = html;
    return (container.textContent || container.innerText || '').replace(/\s+/g, ' ').trim();
}

const BUG_COLUMN_PRESETS: EntityColumnDef<BugListRow>[] = [
    { key: 'title', label: '标题', width: 320, minWidth: 240, maxWidth: 640 },
    { key: 'bugNo', label: 'BUG 编号', width: 110, minWidth: 110, maxWidth: 220 },
    { key: 'status', label: '状态', width: 220, minWidth: 180, maxWidth: 320 },
    { key: 'severity', label: '严重程度', width: 100, minWidth: 88, maxWidth: 220 },
    { key: 'assigneeName', label: '经办人', width: 180, minWidth: 120, maxWidth: 420 },
    { key: 'requirementNo', label: '关联需求', width: 140, minWidth: 110, maxWidth: 320 },
    { key: 'clientType', label: '所属端', width: 140, minWidth: 100, maxWidth: 320 },
    { key: 'note', label: '缺陷根因', width: 200, minWidth: 100, maxWidth: 400 },
    { key: 'updatedAt', label: '更新时间', width: 150, minWidth: 130, maxWidth: 280 },
];
// 与 Figma「列表页-增加BUG ID」稿保持一致：ID 位于标题之前；用户保存的 order 仍由列配置拖拽决定。
const BUG_COLUMN_DISPLAY_ORDER = ['bugNo', 'title', 'requirementNo', 'status', 'severity', 'clientType', 'assigneeName', 'note', 'updatedAt'];
const BUG_DEFAULT_HIDDEN_COLUMNS = new Set(['note']);

/** 列宽 localStorage 兜底用的默认 Tab id。 */
export const BUG_DEFAULT_LIST_VIEW_ID = 'bug_system_all';

/** BUG 管理页 4 个内置 Tab（全部 / 我创建的 / 我参与的 / 我关注的），不含视图管理自定义视图。 */
export function isBugBuiltinListView(view?: Pick<EntityView, 'isSystem' | 'entity'> | null): boolean {
    return view?.isSystem === true && view.entity === 'bugs';
}

const BUG_REQUIRED_SCHEMA_COLUMNS: QueryViewSchemaColumn[] = [
    { key: 'updated_at', label: '更新时间', jsonPath: '$.updatedAt' },
];

function mergeBugSchemaColumns(schemaColumns: QueryViewSchemaColumn[]): QueryViewSchemaColumn[] {
    const merged = [...schemaColumns];
    const hasUpdatedAt = merged.some((column) => resolveBugColumnPresetKey(column) === 'updatedAt');
    if (!hasUpdatedAt) {
        merged.push(BUG_REQUIRED_SCHEMA_COLUMNS[0]);
    }
    return merged;
}

export function resolveBugListSchemaColumns(
    schemaColumns: QueryViewSchemaColumn[],
    view?: Pick<EntityView, 'isSystem' | 'entity'> | null,
): QueryViewSchemaColumn[] {
    if (!isBugBuiltinListView(view)) {
        return schemaColumns;
    }
    return mergeBugSchemaColumns(schemaColumns);
}

function ensureBugUpdatedAtColumnVisible(config: EntityColumnConfig): EntityColumnConfig {
    const key = 'updated_at';
    const order = config.order.includes(key) ? config.order : [...config.order, key];
    const visible = config.visible.includes(key) ? config.visible : [...config.visible, key];
    return { ...config, order, visible };
}

const EMPTY_BUG_COLUMN_CONFIG: EntityColumnConfig = {
    visible: [],
    order: [],
    widths: {},
};

export function createBugSchemaColumnDefs(
    schemaColumns: QueryViewSchemaColumn[],
): EntityColumnDef<BugListRow>[] {
    const presetByKey = new Map(BUG_COLUMN_PRESETS.map((column) => [column.key, column]));
    return schemaColumns.map((column, index) => {
        const presetKey = resolveBugColumnPresetKey(column);
        const preset = presetKey ? presetByKey.get(presetKey) : undefined;
        return {
            definition: {
                ...preset,
                key: column.key,
                label: preset?.label ?? column.label,
                width: preset?.width ?? 180,
                minWidth: preset?.minWidth ?? 100,
                maxWidth: preset?.maxWidth ?? 480,
                defaultVisible: Boolean(preset) && !BUG_DEFAULT_HIDDEN_COLUMNS.has(presetKey ?? ''),
            },
            orderIndex: presetKey ? BUG_COLUMN_DISPLAY_ORDER.indexOf(presetKey) : -1,
            fallbackIndex: index,
        };
    }).sort((a, b) => {
        const aOrder = a.orderIndex >= 0 ? a.orderIndex : BUG_COLUMN_DISPLAY_ORDER.length + a.fallbackIndex;
        const bOrder = b.orderIndex >= 0 ? b.orderIndex : BUG_COLUMN_DISPLAY_ORDER.length + b.fallbackIndex;
        return aOrder - bOrder;
    }).map((item) => item.definition);
}


function resolveBugAssigneeDisplay(record: BugListRow, columnKey: string): AssigneeInfo[] {
    if (record.assignees?.length) {
        return record.assignees;
    }
    const display = readMappedQueryViewColumn(record, columnKey);
    if (!display || display === '-') {
        return [];
    }
    return display
        .split('、')
        .map((name) => name.trim())
        .filter(Boolean)
        .map((userName, index) => ({
            userId: `${columnKey}-${index}-${userName}`,
            userName,
        }));
}

function renderBugAssigneeCell(record: BugListRow, columnKey: string) {
    const assignees = resolveBugAssigneeDisplay(record, columnKey);
    return <RequirementPeopleCell roleKey="经办人" detailLabel="查看 BUG 详情" items={assignees.map(user => ({ id: user.userId, name: user.userName || user.userId, avatarUrl: user.avatarUrl || undefined }))} />;
}

function renderBugClientTypeCell(types: string[], clientTypeItems?: BugEnumItem[]) {
    return renderBugClientTypeValue(types, types.map(type => lookupEnumLabel(clientTypeItems, type)), '缺陷所属端');
}

function BugDataTableHeader({
    label,
    direction,
    columnKey,
    width,
    minWidth = 80,
    maxWidth = 640,
    align = 'left',
    onColumnResize,
}: {
    label: string;
    direction?: 'asc' | 'desc';
    columnKey: string;
    width: number;
    minWidth?: number;
    maxWidth?: number;
    align?: 'left' | 'right';
    onColumnResize: TableColumnResizeHandler;
}) {
    const handleResizeStart = (event: MouseEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();

        const startX = event.clientX;
        const startWidth = width;
        const previousCursor = document.body.style.cursor;
        const previousUserSelect = document.body.style.userSelect;

        const handleMouseMove = (moveEvent: globalThis.MouseEvent) => {
            const nextWidth = Math.min(
                maxWidth,
                Math.max(minWidth, Math.round(startWidth + moveEvent.clientX - startX)),
            );
            onColumnResize(columnKey, nextWidth);
        };
        const cleanup = () => {
            window.removeEventListener('mousemove', handleMouseMove);
            window.removeEventListener('mouseup', cleanup);
            document.body.style.cursor = previousCursor;
            document.body.style.userSelect = previousUserSelect;
        };

        document.body.style.cursor = 'col-resize';
        document.body.style.userSelect = 'none';
        window.addEventListener('mousemove', handleMouseMove);
        window.addEventListener('mouseup', cleanup);
    };

    return (
        <span className={`relative flex h-[28px] w-full min-w-0 items-center pr-2 ${align === 'right' ? 'justify-end' : ''}`}>
            <ManagementColumnTitle label={label} direction={direction}>{label}</ManagementColumnTitle>
            <button
                type="button"
                aria-label={`调整${String(label)}列宽`}
                className="management-column-resize-handle border-0 absolute bottom-0 right-[-4px] top-0 z-10 w-2 cursor-col-resize bg-transparent p-0 after:absolute after:right-[3px] after:top-0 after:h-full after:w-px after:bg-transparent after:transition-colors after:content-[''] hover:after:bg-[var(--color-brand-primary,var(--app-accent))]"
                onClick={(event) => event.stopPropagation()}
                onMouseDown={handleResizeStart}
            />
        </span>
    );
}

export type BugsWorkspaceProps = {
    /** 仅用于项目下拉范围；后端 /api/bugs 不接受 spaceId 过滤。 */
    spaceId?: string | null;
    entityViewState?: LegacyEntityViewState | null;
    entityViewLoading?: boolean;
    currentUserId?: string;
    agentDetailOpen?: boolean;
    /** 递增即重新拉取列表（静默，不显示 loading）。用于关闭详情抽屉后同步他人改动。 */
    refreshKey?: number;
    /** 当前在详情抽屉里打开的 BUG，列表里给它和 hover 一样的底色 */
    activeBugId?: string | null;
    onVisibleBugIdsChange?: (bugIds: string[]) => void;
    viewToolbar?: (options: {
        leadingActions: ReactNode;
        trailingActions: ReactNode;
        saveConfigPatch: Partial<EntityViewConfig>;
        queryFeedback: { pending: boolean; failed: boolean; onRetry: () => void };
    }) => ReactNode;
};

export function BugsWorkspace({
    spaceId,
    entityViewState,
    entityViewLoading = false,
    currentUserId,
    agentDetailOpen = false,
    refreshKey,
    activeBugId,
    onVisibleBugIdsChange,
    viewToolbar,
}: BugsWorkspaceProps) {
    const [searchParams, setSearchParams] = useSearchParams();
    const navigate = useNavigate();
    const location = useLocation();
    const [previewRequirementId, setPreviewRequirementId] = useState<string | null>(null);
    const collapseToDrawerIfHalfOpen = useAgentOverlayStore((state) => state.collapseToDrawerIfHalfOpen);
    const setDetailOpen = useAgentOverlayStore((state) => state.setDetailOpen);
    const requestedPageSizeParam = searchParams.get('pageSize');

    useEffect(() => {
        setDetailOpen(previewRequirementId !== null || agentDetailOpen);
    }, [agentDetailOpen, previewRequirementId, setDetailOpen]);

    // 与父级 BUG 页面一致：状态切换时只同步真实值，避免依赖变化的 cleanup
    // 把刚打开的 BUG / 关联需求详情覆盖回 false；仅组件卸载时清理。
    useEffect(() => () => {
        setDetailOpen(false);
    }, [setDetailOpen]);

    const openBugDetail = (id: string) => {
        useAgentOverlayStore.getState().setDetailOpen(true);
        useAgentOverlayStore.getState().collapseToDrawerIfHalfOpen();
        const params = mergeRequirementDrawerShareSearchParams(new URLSearchParams(location.search), {
            previewRequirementId: null,
            workItemId: null,
        });
        if (spaceId && !params.has('spaceId')) params.set('spaceId', spaceId);
        const qs = params.toString();
        navigate(`/project-space/bugs/${encodeURIComponent(id)}${qs ? `?${qs}` : ''}`);
    };

    const initial = useMemo(() => {
        const get = (k: string) => searchParams.get(k)?.trim() || undefined;
        return {
            keyword: get('q') ?? '',
            page: Number(searchParams.get('page')) > 0 ? Number(searchParams.get('page')) : 1,
            pageSize:
                Number(searchParams.get('pageSize')) > 0 ? Number(searchParams.get('pageSize')) : DEFAULT_PAGE_SIZE,
            sortField: (get('sortField') as BugSortField | undefined) ?? 'updatedAt',
            sortOrder: (get('sortOrder') as 'asc' | 'desc' | undefined) ?? 'desc',
            groupField: (get('group') as BugGroupField | undefined) ?? 'none',
            advanced: {
                projectId: get('projectId'),
                assigneeId: get('assigneeId'),
                discovererId: get('discovererId'),
                status: get('status') as BugStatus | undefined,
                noInStatus: get('noInStatus'),
                severity: get('severity') as BugSeverity | undefined,
                bugType: get('bugType'),
                clientType: get('clientType')?.split(',').filter(Boolean),
                discoveryMethod: get('discoveryMethod'),
                discoveryPhase: get('discoveryPhase'),
                primaryBusinessId: get('primaryBusinessId'),
                mine: searchParams.get('mine') === 'true',
            } satisfies AdvancedFilters,
        };
    }, [searchParams]);

    const [keyword, setKeyword] = useState(initial.keyword);
    const debouncedKeyword = useDebounce(keyword, { wait: 300 });
    const [page, setPage] = useState(initial.page);
    const [pageSize, setPageSize] = useState(initial.pageSize);
    const [sortField] = useState<BugSortField>(initial.sortField);
    const [sortOrder] = useState<'asc' | 'desc'>(initial.sortOrder);
    const [groupField] = useState<BugGroupField>(initial.groupField);
    const [advanced] = useState<AdvancedFilters>(initial.advanced);
    const [bugColumnConfig, setBugColumnConfig] = useState<EntityColumnConfig>(
        EMPTY_BUG_COLUMN_CONFIG,
    );
    const activeBugListView = entityViewState?.view;
    const isBugBuiltinListViewActive = isBugBuiltinListView(activeBugListView);
    const bugListSchemaColumns = useMemo(
        () => resolveBugListSchemaColumns(entityViewState?.columns ?? [], activeBugListView),
        [entityViewState?.columns, activeBugListView],
    );
    const bugColumnDefs = useMemo(
        () => createBugSchemaColumnDefs(bugListSchemaColumns),
        [bugListSchemaColumns],
    );
    const bugDefaultColumnConfig = useMemo(
        () => createDefaultEntityViewConfig(bugColumnDefs).columns ?? EMPTY_BUG_COLUMN_CONFIG,
        [bugColumnDefs],
    );
    const bugColumnWidthStorageKey = useMemo(
        () => buildEntityColumnWidthStorageKey(
            'bugs',
            spaceId,
            entityViewState?.view.id ?? BUG_DEFAULT_LIST_VIEW_ID,
        ),
        [entityViewState?.view.id, spaceId],
    );
    const bugListPreferenceContext = useMemo<EntityListPreferenceContext | undefined>(() => (
        entityViewState ? {
            entity: 'bugs',
            spaceId,
            currentUserId,
            viewId: entityViewState.view.id,
        } : undefined
    ), [currentUserId, entityViewState?.view.id, spaceId]);

    useEffect(() => {
        if (bugColumnDefs.length === 0) {
            setBugColumnConfig(EMPTY_BUG_COLUMN_CONFIG);
            return;
        }
        const preferences = bugListPreferenceContext
            ? loadEntityListPreferences(bugListPreferenceContext, {
                fields: entityViewState?.fields ?? [],
                columns: bugColumnDefs,
            })
            : undefined;
        const normalized = normalizeEntityViewConfig({
            columns: preferences?.columns
                ?? entityViewState?.config.columns
                ?? bugDefaultColumnConfig,
        }, bugColumnDefs).columns ?? bugDefaultColumnConfig;
        const compatibleColumns = isBugBuiltinListViewActive && bugColumnDefs.some((column) => column.key === 'updated_at')
            ? ensureBugUpdatedAtColumnVisible(normalized)
            : normalized;
        setBugColumnConfig({
            ...compatibleColumns,
            widths: {
                ...compatibleColumns.widths,
                ...loadEntityColumnWidths(bugColumnWidthStorageKey),
            },
        });
        const requestedPageSize = Number(requestedPageSizeParam);
        setPageSize(
            Number.isInteger(requestedPageSize) && requestedPageSize >= 1 && requestedPageSize <= 100
                ? requestedPageSize
                : preferences?.pageSize ?? entityViewState?.config.pageSize ?? DEFAULT_PAGE_SIZE,
        );
        setPage(1);
    }, [
        bugColumnDefs,
        bugColumnWidthStorageKey,
        bugDefaultColumnConfig,
        bugListPreferenceContext,
        entityViewState?.config.columns,
        entityViewState?.config.pageSize,
        entityViewState?.fields,
        isBugBuiltinListViewActive,
        requestedPageSizeParam,
    ]);

    const handleBugColumnConfigChange = useCallback((columns: EntityColumnConfig) => {
        setBugColumnConfig(columns);
        saveEntityColumnWidths(bugColumnWidthStorageKey, columns.widths);
        if (bugListPreferenceContext) {
            saveEntityListPreferences(bugListPreferenceContext, { columns });
        }
    }, [bugColumnWidthStorageKey, bugListPreferenceContext]);

    const handleBugColumnResize = useCallback((key: string, width: number) => {
        setBugColumnConfig((current) => {
            const next = {
                ...current,
                widths: { ...current.widths, [key]: width },
            };
            saveEntityColumnWidths(bugColumnWidthStorageKey, next.widths);
            if (bugListPreferenceContext) {
                saveEntityListPreferences(bugListPreferenceContext, { columns: next });
            }
            return next;
        });
    }, [bugColumnWidthStorageKey, bugListPreferenceContext]);

    const syncUrl = (next: {
        keyword: string;
        page: number;
        pageSize: number;
        sortField: BugSortField;
        sortOrder: 'asc' | 'desc';
        groupField: BugGroupField;
        advanced: AdvancedFilters;
    }) => {
        setSearchParams(
            (prev) => {
                const sp = new URLSearchParams(prev);
                const setOrDel = (k: string, v?: string) => {
                    if (v && v.trim()) sp.set(k, v.trim());
                    else sp.delete(k);
                };
                sp.delete('quick');
                setOrDel('q', next.keyword);
                setOrDel('projectId', next.advanced.projectId);
                setOrDel('assigneeId', next.advanced.assigneeId);
                setOrDel('discovererId', next.advanced.discovererId);
                setOrDel('status', next.advanced.status);
                setOrDel('noInStatus', next.advanced.noInStatus);
                setOrDel('severity', next.advanced.severity);
                setOrDel('bugType', next.advanced.bugType);
                setOrDel('clientType', next.advanced.clientType?.length ? next.advanced.clientType.join(',') : undefined);
                setOrDel('discoveryMethod', next.advanced.discoveryMethod);
                setOrDel('discoveryPhase', next.advanced.discoveryPhase);
                setOrDel('primaryBusinessId', next.advanced.primaryBusinessId);
                if (next.advanced.mine) sp.set('mine', 'true');
                else sp.delete('mine');
                if (next.sortField === 'updatedAt') sp.delete('sortField');
                else sp.set('sortField', next.sortField);
                if (next.sortOrder === 'desc') sp.delete('sortOrder');
                else sp.set('sortOrder', next.sortOrder);
                if (next.groupField === 'none') sp.delete('group');
                else sp.set('group', next.groupField);
                if (next.page > 1) sp.set('page', String(next.page));
                else sp.delete('page');
                if (next.pageSize !== DEFAULT_PAGE_SIZE) sp.set('pageSize', String(next.pageSize));
                else sp.delete('pageSize');
                return sp;
            },
            { replace: true },
        );
    };

    const { data: enumsData } = useBugEnumsQuery();
    const severityItems = enumsData?.severity;
    const clientTypeItems = enumsData?.clientType;

    const entityListConfig = useMemo(() => {
        if (!entityViewState) return undefined;
        const merged = buildBugWorkspaceEntityConfig(
            entityViewState.config,
            entityViewState.fields,
            { quick: 'all', keyword: debouncedKeyword, advanced, currentUserId },
        );
        return withEntitySortFallback(
            merged,
            entityViewState.fields,
            [SORT_FIELD_TO_BACKEND[sortField], sortField],
            sortOrder,
        );
    }, [advanced, currentUserId, debouncedKeyword, entityViewState, sortField, sortOrder]);
    usePublishPageSnapshot({ viewId: entityViewState?.view.id, filters: entityListConfig && {
        keyword: entityListConfig.keyword, filter: entityListConfig.filter, baseView: entityListConfig.baseView },
        read: entityListConfig ? listRead('bugs', entityListConfig, spaceId) : { unavailable: 'Bug 视图条件尚未加载' },
    });
    // 分组列表的数据不在 TanStack 缓存里，invalidateQueries 命中不到，
    // 靠 bugApi 派发的事件通知它静默重载。非分组路径已由 invalidate 覆盖，
    // 所以这个计数只喂给分组的 silentRefreshKey，避免同一次改动刷两遍。
    const [groupedRefreshTick, setGroupedRefreshTick] = useState(0);
    useEffect(() => {
        const handler = () => setGroupedRefreshTick((tick) => tick + 1);
        window.addEventListener(BUG_LIST_REFRESH_EVENT, handler);
        return () => window.removeEventListener(BUG_LIST_REFRESH_EVENT, handler);
    }, []);

    const bugGroupBy = useMemo(
        () => normalizeEntityGroupBy(entityListConfig?.groupBy, entityViewState?.fields ?? []) ?? [],
        [entityListConfig?.groupBy, entityViewState?.fields],
    );
    const listQuery = useQuery({
        queryKey: [
            'bugs',
            'query-platform-view',
            spaceId,
            currentUserId,
            entityViewState?.view.id,
            entityViewState?.columns,
            entityListConfig,
            page,
            pageSize,
            refreshKey,
        ],
        queryFn: () => queryBugsByEntityView({
            fields: entityViewState!.fields,
            config: entityListConfig!,
            spaceId,
            currentUserId,
            page,
            pageSize,
            columns: entityViewState!.columns,
        }),
        enabled: Boolean(
            !entityViewLoading
            && entityViewState
            && entityViewState.columns.length > 0
            && entityListConfig
            && bugGroupBy.length === 0
        ),
        placeholderData: (previous) => previous,
    });
    const loadBugRows = useCallback(async (path: EntityGroupPathSegment[], cursor?: string) => {
        if (!entityViewState || !entityListConfig) throw new Error('当前视图尚未就绪');
        const response = await queryBugsByEntityView({
            fields: entityViewState.fields,
            config: entityListConfig,
            spaceId,
            currentUserId,
            pageSize: ENTITY_GROUP_LEAF_PAGE_SIZE,
            cursor,
            groupMode: 'combination',
            groupPath: path,
            columns: entityViewState.columns,
        });
        return {
            rows: response.list,
            total: response.pagination.total,
            pageSize: response.pagination.pageSize,
            hasMore: response.pagination.hasMore,
            nextCursor: response.pagination.nextCursor,
            dicts: response.dicts,
        };
    }, [currentUserId, entityListConfig, entityViewState, spaceId]);
    const loadBugGroups = useCallback(async () => {
        if (!entityViewState || !entityListConfig) throw new Error('当前视图尚未就绪');
        return queryEntityGroups('bug', entityViewState.fields, {
            groupMode: 'combination',
            config: entityListConfig,
            spaceId,
            currentUserId,
        });
    }, [currentUserId, entityListConfig, entityViewState, spaceId]);
    const bugCursorList = useEntityCursorGrouping<BugListRow>({
        enabled: Boolean(
            !entityViewLoading
            && entityViewState
            && entityViewState.columns.length > 0
            && entityListConfig
            && bugGroupBy.length > 0
        ),
        groupBy: bugGroupBy,
        fields: entityViewState?.fields ?? [],
        // 结构性标识不含 refreshKey：刷新走 silentRefreshKey，不清空分组、不收起展开项
        resetKey: JSON.stringify([
            spaceId,
            currentUserId,
            entityViewState?.view.id,
            entityViewState?.columns,
            entityListConfig,
            pageSize,
        ]),
        silentRefreshKey: `${refreshKey ?? ''}:${groupedRefreshTick}`,
        getRowId: (row) => row.id,
        loadGroups: loadBugGroups,
        loadRows: loadBugRows,
    });


    const rows: BugTableRow[] = bugCursorList.grouped
        ? bugCursorList.groupedRows
        : (listQuery.data?.list ?? []).map((row) => ({
            kind: 'entity',
            id: `entity:ungrouped:${row.id}`,
            row,
            leafId: '__ungrouped__',
        }));

    useEffect(() => {
        onVisibleBugIdsChange?.(
            rows.flatMap((row) => row.kind === 'entity' ? [row.row.id] : []),
        );
    }, [onVisibleBugIdsChange, rows]);
    const total = bugCursorList.grouped
        ? bugCursorList.groupTree.reduce((sum, group) => sum + group.count, 0)
        : listQuery.data?.pagination.total ?? 0;
    const bugPageCount = Math.max(1, Math.ceil(total / pageSize));
    const safeBugPage = Math.min(page, bugPageCount);
    const pageSizeOptions = ['10', '20', '50', '100'].map((value) => ({
        value,
        label: `${value} 条/页`,
    }));
    // 只有首屏（视图未就绪或还没有任何数据）才显示 loading；
    // 详情改动后的重拉走静默刷新，旧数据留在原地，避免整表闪遮罩
    const isFetching = entityViewLoading
        || !entityViewState
        || entityViewState.columns.length === 0
        || (bugCursorList.grouped ? bugCursorList.groupsLoading : listQuery.isLoading);
    const handleApplyKeyword = (next: string) => {
        const trimmed = next.trim();
        setKeyword(trimmed);
        setPage(1);
        syncUrl({ keyword: trimmed, page: 1, pageSize, sortField, sortOrder, groupField, advanced });
    };

    const visibleBugIds = useMemo(
        () => rows.flatMap((row) => row.kind === 'entity' ? [row.row.id] : []),
        [bugCursorList.grouped, bugCursorList.groupedRows, listQuery.data?.list],
    );

    useEffect(() => {
        onVisibleBugIdsChange?.(visibleBugIds);
    }, [onVisibleBugIdsChange, visibleBugIds]);

    const openRequirement = (requirementId: string) => {
        collapseToDrawerIfHalfOpen();
        resolveRequirementDetailPreviewAction({
            requirementId,
            navigate,
            openDrawer: () => setPreviewRequirementId(requirementId),
        });
    };

    const closeRequirementPreview = () => {
        setPreviewRequirementId(null);
    };

    type BugSemanticColumn = {
        key: string;
        width: number;
        minWidth?: number;
        maxWidth?: number;
        sticky?: 'left';
        cell: (record: BugListRow) => ReactNode;
    };

    const baseColumns: BugSemanticColumn[] = [
        {
            key: 'bugNo',
            width: 100,
            // 编号列位置跟随用户配置；复制与行级详情隔离。
            cell: (record) => (
                <ListNumberCell value={record.bugNo} entityLabel="BUG" />
            ),
        },
        {
            key: 'title',
            width: 320,
            minWidth: 240,
            maxWidth: 640,
            sticky: 'left',
            cell: (record) => <ListTitleCell title={record.title} entityLabel="BUG"
                href={`/project-space/bugs/${encodeURIComponent(record.id)}${spaceId ? `?spaceId=${encodeURIComponent(spaceId)}` : ''}`}
                icon={<SidebarMenuItemIcon itemKey="/project-space/bugs" fallback={null} />} />,
        },
        {
            key: 'severity',
            width: 100,
            cell: (record) => renderBugSeverityValue(record.severity, severityItems?.find(item => item.key === record.severity)?.cnValue),
        },
        {
            key: 'status',
            width: 220,
            cell: (record) => <EntityStatusDuration entity={record} kind="bug" status={record.status}>{renderBugStatusValue(record.status)}</EntityStatusDuration>,
        },
        {
            key: 'requirementNo',
            width: 140,
            cell: (record) => {
                if (!record.requirementId || !record.requirementNo) {
                    return <span className="text-[12px] text-[var(--app-text-muted)]">-</span>;
                }
                return <RequirementRelationCell value={record.requirementNo} icon={<RequirementDocumentIcon />}
                    openLabel={`打开关联需求：${record.requirementNo}`} onOpen={() => openRequirement(record.requirementId!)} />;
            },
        },
        {
            key: 'clientType',
            width: 140,
            cell: (record) => renderBugClientTypeCell(record.clientType ?? [], clientTypeItems),
        },
        {
            key: 'updatedAt',
            width: 150,
            cell: (record) => <RequirementListTimeCell value={record.updatedAt} includeTime enhanced />,
        },
        {
            key: 'note',
            width: 200,
            cell: (record) => {
                const note = stripRichText(record.note);
                return (
                    <GateTooltip label={note} disabled={!note} multiline>
                        <span className="block min-w-0 truncate text-[13px] text-[var(--app-text)]">
                            {note || '-'}
                        </span>
                    </GateTooltip>
                );
            },
        },
    ];
    const baseBugColumnByKey = new Map(
        baseColumns.flatMap((column) => (
            typeof column.key === 'string' ? [[column.key, column] as const] : []
        )),
    );
    const bugSchemaColumnByKey = new Map(
        bugListSchemaColumns.map((column) => [column.key, column]),
    );
    const bugColumnDefByKey = new Map(bugColumnDefs.map((column) => [column.key, column]));
    const bugColumnSemanticKeyByKey = new Map(
        bugListSchemaColumns.flatMap((column) => {
            const semanticKey = resolveBugColumnPresetKey(column);
            return semanticKey ? [[column.key, semanticKey] as const] : [];
        }),
    );
    const bugColumnKeyBySemanticKey = new Map(
        Array.from(bugColumnSemanticKeyByKey.entries()).map(([key, semanticKey]) => [semanticKey, key]),
    );
    const visibleBugColumnKeys = (() => {
        const visibleKeys = new Set(
            bugColumnConfig.order.filter((key) => bugColumnConfig.visible.includes(key)),
        );
        const titleKey = bugColumnKeyBySemanticKey.get('title');
        if (titleKey) visibleKeys.add(titleKey);
        return bugColumnConfig.order
            .filter((key) => visibleKeys.has(key));
    })();
    const visibleBugColumnCount = visibleBugColumnKeys.length;
    const columns: DataTableColumnDef<BugTableRow>[] = visibleBugColumnKeys.flatMap((key, columnIndex) => {
        const schemaColumn = bugSchemaColumnByKey.get(key);
        const semanticKey = schemaColumn ? resolveBugColumnPresetKey(schemaColumn) : undefined;
        const baseColumn = semanticKey ? baseBugColumnByKey.get(semanticKey) : undefined;
        const definition = bugColumnDefByKey.get(key);
        if (!schemaColumn || !definition) return [];
        const isAssigneeColumn = semanticKey === 'assigneeName';
        // 最后一列贴右边缘。只有一列时不生效，否则分组行那条跨列合并的 td 也会被顶到右边
        const isLastColumn = visibleBugColumnCount > 1 && columnIndex === visibleBugColumnCount - 1;
        const width = Math.max(definition.minWidth ?? 0, bugColumnConfig.widths[key] ?? definition.width ?? 160);
        const minWidth = definition?.minWidth;
        const maxWidth = definition?.maxWidth;
        return [{
            id: key,
            header: () => (
                <BugDataTableHeader
                    label={definition.label}
                    direction={!(bugCursorList.grouped ? bugCursorList.groupsLoading || bugCursorList.groupsError : listQuery.isFetching || listQuery.isError) ? entityViewState?.config.sort?.find(rule => rule.field === key)?.order : undefined}
                    columnKey={key}
                    width={width}
                    minWidth={minWidth}
                    maxWidth={maxWidth}
                    align={isLastColumn ? 'right' : 'left'}
                    onColumnResize={handleBugColumnResize}
                />
            ),
            enableSorting: false,
            cell: ({ row }) => {
                const record = row.original;
                if (record.kind === 'group') {
                    return columnIndex === 0 ? (
                        <EntityGroupHeader
                            node={record.node}
                            expanded={record.expanded}
                            stickyOffset={8}
                            onToggle={() => bugCursorList.toggleGroup(record.node)}
                        />
                    ) : null;
                }
                if (record.kind === 'status') {
                    return columnIndex === 0 ? (
                        <EntityGroupLoadStatus
                            state={record.state}
                            depth={record.depth}
                            path={record.path}
                            onLoadMore={() => bugCursorList.loadMore(record.leafId, record.path)}
                            onRetry={() => bugCursorList.retryLeaf(record.leafId, record.path)}
                        />
                    ) : null;
                }
                const bug = record.row;
                let content: ReactNode;
                if (isListBusinessColumn(schemaColumn)) {
                    content = <ListBusinessLineCell values={bug.queryBusinessValues?.[key]} label={definition.label} />;
                } else if (key === 'created_at' || key === 'updated_at') {
                    content = <RequirementListTimeCell value={key === 'created_at' ? bug.createdAt : bug.updatedAt} includeTime enhanced />;
                } else if (key === 'created_by') {
                    content = <RequirementPeopleCell roleKey="创建人" detailLabel="查看 BUG 详情" items={bug.createdById ? [{ id: bug.createdById, name: bug.createdByName || '未知用户', avatarUrl: bug.createdByAvatarUrl }] : []} />;
                } else if (queryViewColumnMatches(schemaColumn, ['project', 'project_id', 'iteration', 'iteration_id'])) {
                    content = <RequirementRelationCell value={readMappedQueryViewColumn(bug, key)} />;
                } else if (semanticKey === 'assigneeName') {
                    content = renderBugAssigneeCell(bug, key);
                } else if (semanticKey === 'clientType') {
                    content = renderBugClientTypeCell(bug.clientType ?? [], clientTypeItems);
                } else if (baseColumn) {
                    content = baseColumn.cell(bug);
                } else {
                    const value = readMappedQueryViewColumn(bug, key);
                    content = (
                        <span
                            className="block min-w-0 truncate text-[13px] text-[var(--app-text)]"
                            title={value}
                        >
                            {value}
                        </span>
                    );
                }
                if (bugGroupBy.length === 0 || columnIndex > 0) return content;
                return (
                    <EntityGroupContent depth={bugGroupBy.length}>
                        {content}
                    </EntityGroupContent>
                );
            },
            meta: {
                columnKey: key,
                align: isLastColumn ? 'right' : undefined,
                width,
                minWidth,
                maxWidth,
                sticky: baseColumn?.sticky,
                nowrap: true,
                headerClassName: '!h-[28px] !border-b-0 !bg-[var(--color-bg-secondary,var(--app-surface-alt))] !px-2 !py-0 !text-[12px] !font-normal !text-[var(--color-text-text-secondary,var(--app-text-secondary))]',
                cellClassName: ({ row }) => (
                    row.original.kind !== 'entity'
                        ? '!h-8 !bg-[var(--color-bg-secondary,var(--app-surface-alt))] !py-1'
                        : isAssigneeColumn
                            ? '!h-[44px] !overflow-visible !border-b-0 !px-2 !py-0 !bg-[var(--project-space-content-bg)]'
                            : '!h-[44px] !border-b-0 !px-2 !py-0 !bg-[var(--project-space-content-bg)]'
                ),
                colSpan: ({ row }) => {
                    if (row.original.kind === 'entity' || columnIndex !== 0) return 1;
                    return Math.max(visibleBugColumnCount, 1);
                },
            },
        }];
    });
    const bugTableScrollX = Math.max(
        720,
        columns.reduce((sum, column) => sum + Number(column.meta?.width ?? 160), 0),
    );
    return (
        <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-3">
            {viewToolbar?.({
                queryFeedback: { pending: bugCursorList.grouped ? bugCursorList.groupsLoading : listQuery.isFetching, failed: bugCursorList.grouped ? Boolean(bugCursorList.groupsError) : listQuery.isError, onRetry: () => { if (bugCursorList.grouped) bugCursorList.retryGroups(); else void listQuery.refetch(); } },
                leadingActions: bugColumnDefs.length > 0 ? (
                    <SearchInput
                        className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                        styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                        iconVariant="management-list"
                        size="xs"
                        h={32}
                        placeholder="按标题或 ID 查找"
                        aria-label="搜索 BUG 标题或编号"
                        value={keyword}
                        onChange={(event) => handleApplyKeyword(event.target.value)}
                        onClear={() => handleApplyKeyword('')}
                    />
                ) : null,
                trailingActions: bugColumnDefs.length > 0 ? (
                    <div className="ms-auto flex shrink-0 items-center">
                        <ColumnConfigPopover
                            size="small"
                            variant="renewal"
                            iconOnly
                            columns={bugColumnDefs}
                            fields={entityViewState?.fields ?? []}
                            defaultValue={entityViewState?.view.config.columns ?? bugDefaultColumnConfig}
                            requiredKeys={bugColumnKeyBySemanticKey.get('title') ? [bugColumnKeyBySemanticKey.get('title')!] : []}
                            value={bugColumnConfig}
                            onChange={handleBugColumnConfigChange}
                        />
                    </div>
                ) : null,
                saveConfigPatch: {
                    columns: bugColumnConfig,
                    pageSize,
                },
            })}

            <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
                <div className="min-h-0 min-w-0 flex-1 overflow-hidden">
                    <DataTable
                        data={rows}
                        columns={columns}
                        getRowId={(record) => record.id}
                        loading={isFetching}
                        loadingVariant="skeleton"
                        empty={<EmptyState label="暂无 BUG" className="py-12" />}
                        stickyHeader
                        bordered
                        surface={false}
                        hoverable={false}
                        minTableWidth={bugTableScrollX}
                        rowClassName={(row) => {
                            if (row.original.kind !== 'entity') {
                                return '!bg-[var(--color-bg-secondary,var(--app-surface-alt))]';
                            }
                            // 详情抽屉打开的那一行，底色与 hover 一致
                            const active = Boolean(activeBugId) && row.original.row.id === activeBugId;
                            return `bug-list-data-row cursor-pointer${
                                active ? ' bug-list-data-row-active' : ''
                            }`;
                        }}
                        onRowClick={({ row }) => {
                            if (row.original.kind === 'entity') openBugDetail(row.original.row.id);
                        }}
                        className="bug-list-table !flex !h-full !min-h-0 !flex-1 !flex-col !rounded-none !border-0 [--color-bg-card:transparent]"
                        bodyClassName="!min-h-0 !flex-1 !overflow-auto"
                        tableClassName={`${MANAGEMENT_DATA_TABLE_CLASS_NAME} ${tableHeaderStyles.table}`}
                    />
                </div>
                {!bugCursorList.grouped && total > 0 ? (
                    <DataTablePagination
                        bordered={false}
                        className={layoutStyles.pagination}
                        start={<span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">共 {total} 条 BUG</span>}
                        end={(
                            <GateSelect
                                data={pageSizeOptions}
                                value={String(pageSize)}
                                allowDeselect={false}
                                size="sm"
                                className="w-[104px]"
                                classNames={{
                                    wrapper: '!w-[104px]',
                                    input: '!h-8 !rounded-[8px] !border-0 !bg-[var(--color-bg-secondary,var(--app-surface-alt))] !px-3 !text-[12px] !font-medium !text-[var(--color-text-text-primary,var(--app-text))]',
                                }}
                                onChange={(value: string | null) => {
                                    const nextPageSize = Number(value) || DEFAULT_PAGE_SIZE;
                                    setPage(1);
                                    setPageSize(nextPageSize);
                                    if (bugListPreferenceContext) {
                                        saveEntityListPreferences(bugListPreferenceContext, {
                                            pageSize: nextPageSize,
                                        });
                                    }
                                    syncUrl({
                                        keyword,
                                        page: 1,
                                        pageSize: nextPageSize,
                                        sortField,
                                        sortOrder,
                                        groupField,
                                        advanced,
                                    });
                                }}
                            />
                        )}
                        pagination={{
                            total: bugPageCount,
                            value: safeBugPage,
                            size: 'sm',
                            className: 'bug-list-pagination',
                            classNames: {
                                root: '!flex !items-center !gap-1',
                                control: '!flex !h-8 !min-w-8 !items-center !justify-center !rounded-full !px-0 !text-[14px] !font-medium !leading-none data-[active=true]:!bg-[var(--color-bg-secondary,var(--app-surface-alt))] data-[active=true]:!text-[var(--color-text-text-primary,var(--app-text))]',
                                dots: '!flex !h-8 !min-w-8 !items-center !justify-center !px-0 !text-[14px] !leading-none',
                            },
                            onChange: (nextPage) => {
                                setPage(nextPage);
                                syncUrl({ keyword, page: nextPage, pageSize, sortField, sortOrder, groupField, advanced });
                            },
                        }}
                    />
                ) : null}
                {bugCursorList.groupsError ? (
                    <div className="shrink-0 px-3 py-2 text-[12px] text-[var(--color-text-text-error,var(--app-danger))]">
                        {bugCursorList.groupsError}
                        <Button type="text" size="xs" onClick={bugCursorList.retryGroups}>重试</Button>
                    </div>
                ) : null}
            </div>

            <RequirementDetailPreviewDrawer
                open={previewRequirementId !== null}
                requirementId={previewRequirementId}
                onOpenChange={(open) => {
                    if (!open) closeRequirementPreview();
                }}
                onClosePreview={closeRequirementPreview}
                showNavigation={false}
            />
        </div>
    );
}
