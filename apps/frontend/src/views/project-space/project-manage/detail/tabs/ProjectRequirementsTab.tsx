import '@/ui/detailSectionActionButton.css';
import { QueryViewDataTableHeader } from '../../../QueryViewDataTableHeader';
/**
 * @file src/views/project-space/project-manage/detail/tabs/ProjectRequirementsTab.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情关联需求 Tab
 * @owner miquel-fe
 */
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button as GateButton, Checkbox as GateCheckbox, Skeleton, showNotification } from '@gate/gate-ui';
import { Link2, Plus } from 'lucide-react';
import { useDebounce } from 'ahooks';
import { fetchDashboardRequirements } from '@/api/dashboardApi';
import { useLinkRequirementsToProjectMutation } from '@/api/requirementApi';
import { CreateRequirementPage } from '@/views/requirement-create/CreateRequirementPage';
import {
    AvatarStack,
    DataTable,
    Dialog,
    Pagination,
    PopupMenu,
    RightDrawer,
    SearchInput,
    Tag,
    type DataTableColumnDef,
    type TagPriorityTone,
    type TagStatusTone,
} from '@/ui';
import {
    ManagementColumnConfigIcon,
    ManagementGroupIcon,
} from '@/components/advanced-entity/ManagementToolbarIcons';
import { normalizeEntityGroupBy } from '@/components/advanced-entity/advancedEntityModel';
import { buildEntityListPreferenceStorageKey } from '@/components/advanced-entity/entityListPreferenceStorage';
import { EntityGroupPopover } from '@/components/advanced-entity/EntityGroupPopover';
import { ColumnConfigPopover } from '@/components/advanced-entity/ColumnConfigPopover';
import { useLocalListColumns } from '@/components/advanced-entity/useLocalListColumns';
import type {
    EntityColumnConfig,
    EntityColumnDef,
    EntityFieldDef,
    EntityGroupPathSegment,
} from '@/components/advanced-entity/advancedEntityTypes';
import { ENTITY_GROUP_LEAF_PAGE_SIZE } from '@/components/advanced-entity/entityGroupModel';
import { EntityGroupContent, EntityGroupHeader, EntityGroupLoadStatus } from '@/components/advanced-entity/EntityGroupRows';
import {
    useEntityCursorGrouping,
    type EntityLeafState,
} from '@/components/advanced-entity/useEntityCursorGrouping';
import {
    isRequirementScheduleColumn,
    mapQuerySchemaToColumns,
    readMappedQueryViewColumn,
} from '@/components/advanced-entity/queryViewPageModel';
import { RequirementScheduleCell } from '@/components/advanced-entity/RequirementScheduleCell';
import type { ResolvedEntityGroupNode } from '@/components/advanced-entity/entityGroupModel';
import {
    getRequirementTableRoleUsers,
    type RequirementTableColumnKey,
} from '@/views/dashboard/requirementTableConfig';
import { PRIORITY_MAP, REQUIREMENT_STATUS_MAP } from '@/views/requirement-lifecycle/constants';
import {
    createRequirementManagementGroupsAdapter,
    createRequirementManagementQueryAdapter,
    loadRequirementManagementMetadata,
} from '@/views/project-space/requirementManagementQueryAdapter';
import { getRequirementListColumnOptions } from '@/views/project-space/requirementManagementConfig';
import type { RequirementManagementRow } from '@/views/project-space/requirementManagementTypes';
import type { Requirement } from '@/types/requirementWorkflow';
import { showErrorToast } from '@/utils/errorToast';
import {
    applyProjectRelatedRequirementsColumnWidths,
    buildProjectRelatedRequirementsConfig,
    buildProjectRelatedRequirementsListPreferenceContext,
    loadProjectRelatedRequirementsGroupBy,
    mapRequirementManagementRowToRequirement,
    matchesProjectRelatedRequirementLegacyColumn,
    resolveProjectRelatedRequirementsColumnLayout,
    saveProjectRelatedRequirementsGroupBy,
} from '../projectRelatedRequirementsQuery';
import { DetailSectionTitle, EmptyPanel } from '../components/detailUi';
import { formatDateTime } from '../detailFormModel';
import { ProjectRelatedProjectsSection } from './ProjectRelatedProjectsSection';

type RequirementTableRow =
    | { kind: 'group'; id: string; node: ResolvedEntityGroupNode; expanded: boolean }
    | { kind: 'entity'; id: string; row: Requirement; leafId: string }
    | {
        kind: 'status';
        id: string;
        leafId: string;
        depth: number;
        path: EntityGroupPathSegment[];
        state: EntityLeafState<RequirementManagementRow>;
    };

const FALLBACK_GROUP_FIELDS: EntityFieldDef[] = [
    { key: 'status', label: '需求状态', type: 'enum', operators: ['eq'], groupable: true },
    { key: 'priority', label: '优先级', type: 'enum', operators: ['eq'], groupable: true },
    { key: 'projectName', label: '所属项目', type: 'relation', operators: ['eq'], groupable: true },
    { key: 'leadBusiness', label: '主导业务线', type: 'relation', operators: ['eq'], groupable: true },
    { key: 'PD', label: 'PD', type: 'user', operators: ['eq'], groupable: true },
    { key: 'PMO', label: 'PMO', type: 'user', operators: ['eq'], groupable: true },
    { key: 'DEV', label: 'Dev', type: 'user', operators: ['eq'], groupable: true },
    { key: 'QC', label: 'QC', type: 'user', operators: ['eq'], groupable: true },
    { key: 'expectedGoLive', label: '预计上线时间', type: 'date', operators: ['eq'], groupable: true },
    { key: 'iterationName', label: '迭代', type: 'relation', operators: ['eq'], groupable: true },
    { key: 'creatorName', label: '创建人', type: 'user', operators: ['eq'], groupable: true },
    { key: 'requiresTranslation', label: '是否涉及翻译', type: 'boolean', operators: ['eq'], groupable: true },
];

const TOOL_BUTTON_CLASS = 'detail-section-action-button';

function resolveRequirementNodeStatusText(requirement: Requirement) {
    const statusText = requirement.statusText?.trim();
    if (statusText) return statusText;
    const currentVisibleNodeStatusText = (
        requirement as Requirement & { currentVisibleNodeStatusText?: string }
    ).currentVisibleNodeStatusText?.trim();
    return currentVisibleNodeStatusText || undefined;
}

function getRequirementStatusLabel(requirement: Requirement) {
    if (requirement.status === 'completed' || requirement.status === 'terminated') {
        return REQUIREMENT_STATUS_MAP[requirement.status]?.label ?? requirement.statusText ?? '-';
    }
    return resolveRequirementNodeStatusText(requirement) || REQUIREMENT_STATUS_MAP.in_progress.label;
}

function renderStatus(requirement: Requirement) {
    const tone: TagStatusTone = requirement.status === 'in_progress' ? 'success' : 'muted';
    return <Tag variant="status" tone={tone}>{getRequirementStatusLabel(requirement)}</Tag>;
}

function renderLifecycleStatus(requirement: Requirement) {
    const tone: TagStatusTone = requirement.status === 'in_progress' ? 'success' : 'muted';
    const label = REQUIREMENT_STATUS_MAP[requirement.status]?.label ?? requirement.status;
    return <Tag variant="status" tone={tone}>{label}</Tag>;
}

function renderPriority(requirement: Requirement) {
    const priority = PRIORITY_MAP[requirement.priority] ?? PRIORITY_MAP.P3;
    const normalized = String(requirement.priority ?? 'P3').toLowerCase();
    const tone: TagPriorityTone = ['p0', 'p1', 'p2', 'p3'].includes(normalized)
        ? normalized as TagPriorityTone
        : 'p3';
    return <Tag variant="priority" tone={tone}>{priority.label}</Tag>;
}

function formatDateOnly(value: Requirement['expectedGoLive']) {
    if (!value) return '-';
    const date = new Date(typeof value === 'number' && value < 10_000_000_000 ? value * 1000 : value);
    if (Number.isNaN(date.getTime())) return String(value);
    return new Intl.DateTimeFormat('zh-CN', {
        timeZone: 'Asia/Shanghai',
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
    }).format(date).replace(/\//g, '-');
}

function renderRole(requirement: Requirement, roleKey: RequirementTableColumnKey) {
    const users = getRequirementTableRoleUsers(requirement.members, roleKey);
    if (users.length === 0) return <span className="text-[12px] text-[var(--color-text-text-tertiary,#afb3b7)]">-</span>;
    return (
        <AvatarStack
            className="align-middle"
            items={users.map((user, index) => ({
                id: `${roleKey}-${user.name}-${index}`,
                name: user.name,
                avatarUrl: user.avatarUrl,
            }))}
            maxVisible={3}
            size={20}
            overlap
            emptyText="-"
            ariaLabel={`查看 ${roleKey === 'PM' ? 'PMO' : roleKey} 成员`}
        />
    );
}

type RelatedRequirementRow = Requirement & {
    nodeSchedules?: RequirementManagementRow['nodeSchedules'];
    businessIds?: RequirementManagementRow['businessIds'];
    queryColumnValues?: RequirementManagementRow['queryColumnValues'];
};

function renderProjectLeadBusinessTag(label: string) {
    return (
        <div className="min-w-0 max-w-full overflow-hidden" title={label}>
            <Tag
                variant="mono"
                tone="brand"
                className="!inline-flex !max-w-full !min-w-0 overflow-hidden !text-[12px] [&>span]:min-w-0 [&>span]:truncate"
            >
                {label}
            </Tag>
        </div>
    );
}

function renderRelatedRequirementCell(requirement: RelatedRequirementRow, key: string, isSchedule: boolean): ReactNode {
    if (isSchedule) {
        return <RequirementScheduleCell schedules={requirement.nodeSchedules ?? []} />;
    }
    if (matchesProjectRelatedRequirementLegacyColumn(key, 'title')) {
        return (
            <span className="block min-w-0 truncate font-normal" title={requirement.title}>
                {requirement.title}
            </span>
        );
    }
    if (matchesProjectRelatedRequirementLegacyColumn(key, 'statusText')) return renderStatus(requirement);
    if (key === 'status') return renderLifecycleStatus(requirement);
    if (matchesProjectRelatedRequirementLegacyColumn(key, 'priority')) return renderPriority(requirement);
    if (matchesProjectRelatedRequirementLegacyColumn(key, 'expectedGoLive')) {
        const raw = requirement.expectedGoLive ?? readMappedQueryViewColumn(requirement, key);
        return formatDateOnly(raw as Requirement['expectedGoLive']);
    }
    if (matchesProjectRelatedRequirementLegacyColumn(key, 'leadBusiness')) {
        const text = requirement.businessName?.trim()
            || readMappedQueryViewColumn(requirement, key);
        if (!text || text === '-') {
            return <span className="text-[12px] text-[var(--color-text-text-tertiary,#afb3b7)]">-</span>;
        }
        return renderProjectLeadBusinessTag(text);
    }
    if (
        matchesProjectRelatedRequirementLegacyColumn(key, 'PM')
        || matchesProjectRelatedRequirementLegacyColumn(key, 'PD')
        || key === 'DEV'
        || key === 'QC'
    ) {
        const roleKey = matchesProjectRelatedRequirementLegacyColumn(key, 'PM') ? 'PM' : key;
        return renderRole(requirement, roleKey as RequirementTableColumnKey);
    }
    if (key === 'updatedAt') {
        return requirement.updatedAt ? formatDateTime(requirement.updatedAt) : '-';
    }
    if (key === 'businessIds') {
        const fromQuery = requirement.queryColumnValues?.collaborator_business
            ?? requirement.queryColumnValues?.businessIds;
        if (fromQuery && fromQuery !== '-') {
            return <span className="block truncate" title={fromQuery}>{fromQuery}</span>;
        }
        const ids = requirement.businessIds;
        if (!ids || ids.length === 0) return '-';
        const text = ids.join('、');
        return <span className="block truncate" title={text}>{text}</span>;
    }
    if (key === 'projectName') {
        const text = requirement.projectName?.trim() || requirement.projectId?.trim() || '-';
        return <span className="block truncate" title={text}>{text}</span>;
    }
    if (key === 'summary') {
        const text = requirement.summary?.trim() || '-';
        return <span className="block truncate" title={text}>{text}</span>;
    }
    const mapped = readMappedQueryViewColumn(requirement, key);
    if (mapped && mapped !== '-') {
        return <span className="block truncate" title={mapped}>{mapped}</span>;
    }
    return '-';
}

export function ProjectRequirementsTab({
    projectId,
    spaceId,
    active,
    onOpenRequirement,
    onOpenProject,
    canManageRelatedProjects = false,
    canAddRequirements,
}: {
    projectId?: string;
    spaceId?: string | null;
    active: boolean;
    onOpenRequirement: (requirementId: string, requirementIds: string[]) => void;
    onOpenProject?: (projectId: string) => void;
    canManageRelatedProjects?: boolean;
    canAddRequirements: boolean;
}) {
    const queryClient = useQueryClient();
    const currentUserId = useCurrentUserStore((state) => state.user?.userId);
    const userLoading = useCurrentUserStore((state) => state.loading);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(10);
    const [collapsed, setCollapsed] = useState(false);
    const [createDrawerOpen, setCreateDrawerOpen] = useState(false);
    const [linkModalOpen, setLinkModalOpen] = useState(false);
    useEffect(() => {
        if (canAddRequirements) return;
        setCreateDrawerOpen(false);
        setLinkModalOpen(false);
    }, [canAddRequirements]);
    const [groupBy, setGroupBy] = useState<string[]>([]);
    const [hydratedPreferenceKey, setHydratedPreferenceKey] = useState<string | null>(null);
    const skipNextGroupBySaveRef = useRef(false);
    const [listRefreshKey, setListRefreshKey] = useState(0);
    const unassignedPageSize = 10;
    const [unassignedTitleKeyword, setUnassignedTitleKeyword] = useState('');
    const debouncedUnassignedTitleKeyword = useDebounce(unassignedTitleKeyword, { wait: 300 });
    const [selectedRequirementIds, setSelectedRequirementIds] = useState<string[]>([]);

    const listPreferenceContext = useMemo(() => (
        buildProjectRelatedRequirementsListPreferenceContext(projectId ?? '', spaceId, currentUserId)
    ), [currentUserId, projectId, spaceId]);
    const preferenceKey = useMemo(
        () => buildEntityListPreferenceStorageKey(listPreferenceContext),
        [listPreferenceContext],
    );

    const canPersistGroupPreferences = !userLoading
        && Boolean(projectId?.trim())
        && Boolean(spaceId?.trim());

    useEffect(() => {
        setPage(1);
        if (!canPersistGroupPreferences) {
            if (!userLoading && !projectId?.trim()) {
                setGroupBy([]);
                setHydratedPreferenceKey(null);
            }
            return;
        }
        skipNextGroupBySaveRef.current = true;
        setGroupBy(loadProjectRelatedRequirementsGroupBy(listPreferenceContext));
        setHydratedPreferenceKey(preferenceKey);
    }, [canPersistGroupPreferences, listPreferenceContext, preferenceKey, projectId, userLoading]);

    useEffect(() => {
        if (hydratedPreferenceKey !== preferenceKey) return;
        if (skipNextGroupBySaveRef.current) {
            skipNextGroupBySaveRef.current = false;
            return;
        }
        saveProjectRelatedRequirementsGroupBy(listPreferenceContext, groupBy);
    }, [groupBy, hydratedPreferenceKey, listPreferenceContext, preferenceKey]);

    useEffect(() => {
        setPage(1);
    }, [groupBy]);

    const metadataQuery = useQuery({
        queryKey: ['requirement-management-metadata', spaceId],
        queryFn: () => loadRequirementManagementMetadata(spaceId),
        enabled: active,
        staleTime: 5 * 60_000,
    });

    const groupingFields = useMemo(() => {
        const groupable = metadataQuery.data?.fields.filter((field) => field.groupable);
        return groupable && groupable.length > 0 ? groupable : FALLBACK_GROUP_FIELDS;
    }, [metadataQuery.data?.fields]);

    const normalizedGroupBy = useMemo(
        () => normalizeEntityGroupBy(groupBy, groupingFields) ?? [],
        [groupBy, groupingFields],
    );

    const schemaColumns = useMemo(
        () => (metadataQuery.data ? mapQuerySchemaToColumns(metadataQuery.data.schema) : []),
        [metadataQuery.data],
    );

    const relatedRequirementsConfig = useMemo(() => {
        if (!projectId || !metadataQuery.data) return undefined;
        return buildProjectRelatedRequirementsConfig(projectId, metadataQuery.data.fields, normalizedGroupBy);
    }, [metadataQuery.data, normalizedGroupBy, projectId]);

    const queryAdapter = useMemo(() => {
        if (!metadataQuery.data) return null;
        return createRequirementManagementQueryAdapter(metadataQuery.data.fields, undefined, schemaColumns);
    }, [metadataQuery.data, schemaColumns]);

    const groupsAdapter = useMemo(() => {
        if (!metadataQuery.data) return null;
        return createRequirementManagementGroupsAdapter(metadataQuery.data.fields);
    }, [metadataQuery.data]);

    const requirementListColumnOptions = useMemo(() => {
        const options = getRequirementListColumnOptions(metadataQuery.data);
        return {
            ...options,
            columns: applyProjectRelatedRequirementsColumnWidths(options.columns),
        };
    }, [metadataQuery.data]);

    const defaultColumnLayout = useMemo(
        () => resolveProjectRelatedRequirementsColumnLayout(
            requirementListColumnOptions.columns,
            schemaColumns,
        ),
        [requirementListColumnOptions.columns, schemaColumns],
    );

    const configurableColumns = useMemo<EntityColumnDef<RequirementTableRow>[]>(
        () => requirementListColumnOptions.columns.map((column) => ({
            key: column.key,
            label: column.label,
            width: column.width,
            minWidth: column.minWidth ?? (column.key === 'title' ? 180 : 72),
        })),
        [requirementListColumnOptions.columns],
    );

    const defaultColumnConfig = useMemo<EntityColumnConfig>(
        () => ({ ...defaultColumnLayout, widths: {} }),
        [defaultColumnLayout],
    );
    const [columnConfig, setColumnConfig] = useLocalListColumns(
        listPreferenceContext,
        configurableColumns,
        defaultColumnConfig,
    );

    const { data: relatedRequirementsData, isFetching: isRelatedRequirementsFetching } = useQuery({
        queryKey: ['project-related-requirements', projectId, spaceId, page, pageSize, relatedRequirementsConfig, listRefreshKey],
        queryFn: () => queryAdapter!({
            config: relatedRequirementsConfig!,
            spaceId: spaceId ?? undefined,
            page,
            pageSize,
        }),
        enabled: active
            && Boolean(projectId)
            && Boolean(queryAdapter)
            && Boolean(relatedRequirementsConfig)
            && normalizedGroupBy.length === 0,
        placeholderData: (prev) => prev,
    });

    const loadRelatedRequirementRows = useCallback(async (path: EntityGroupPathSegment[], cursor?: string) => {
        if (!projectId || !queryAdapter || !relatedRequirementsConfig) {
            throw new Error('关联需求列表尚未就绪');
        }
        const mapped = await queryAdapter({
            config: relatedRequirementsConfig,
            spaceId: spaceId ?? undefined,
            pageSize: ENTITY_GROUP_LEAF_PAGE_SIZE,
            cursor,
            groupMode: 'combination',
            groupPath: path,
        });
        return {
            rows: mapped.list,
            total: mapped.total,
            pageSize: mapped.pageSize,
            hasMore: mapped.hasMore ?? false,
            nextCursor: mapped.nextCursor,
        };
    }, [projectId, queryAdapter, relatedRequirementsConfig, spaceId]);

    const loadRelatedRequirementGroups = useCallback(async () => {
        if (!projectId || !metadataQuery.data || !relatedRequirementsConfig || !groupsAdapter) {
            throw new Error('关联需求分组尚未就绪');
        }
        return groupsAdapter({
            groupMode: 'combination',
            config: relatedRequirementsConfig,
            spaceId: spaceId ?? undefined,
        });
    }, [groupsAdapter, metadataQuery.data, projectId, relatedRequirementsConfig, spaceId]);

    const relatedRequirementsCursorList = useEntityCursorGrouping<RequirementManagementRow>({
        enabled: active
            && Boolean(projectId)
            && Boolean(metadataQuery.data)
            && Boolean(relatedRequirementsConfig)
            && normalizedGroupBy.length > 0,
        groupBy: normalizedGroupBy,
        fields: metadataQuery.data?.fields ?? [],
        resetKey: JSON.stringify([
            projectId,
            spaceId,
            relatedRequirementsConfig,
            schemaColumns,
            listRefreshKey,
        ]),
        getRowId: (row) => row.id,
        loadGroups: loadRelatedRequirementGroups,
        loadRows: loadRelatedRequirementRows,
    });

    const {
        data: unassignedData,
        isFetching: isUnassignedFetching,
        isFetchingNextPage: isFetchingNextUnassignedPage,
        fetchNextPage: fetchNextUnassignedPage,
        hasNextPage: hasNextUnassignedPage,
    } = useInfiniteQuery({
        queryKey: ['project-available-requirements', projectId, unassignedPageSize, debouncedUnassignedTitleKeyword],
        initialPageParam: 1,
        queryFn: ({ pageParam = 1 }) => fetchDashboardRequirements({
            mine: false,
            availableForProject: projectId,
            spaceId: spaceId ?? undefined,
            title: debouncedUnassignedTitleKeyword.trim() || undefined,
            page: Number(pageParam),
            pageSize: unassignedPageSize,
        }),
        getNextPageParam: (lastPage, pages) => {
            const loaded = pages.reduce((sum, item) => sum + (item.list?.length ?? 0), 0);
            return loaded < (lastPage.total ?? 0) ? pages.length + 1 : undefined;
        },
        enabled: active && linkModalOpen && Boolean(projectId),
    });

    const rows = useMemo<RequirementTableRow[]>(() => {
        if (!projectId) return [];
        if (relatedRequirementsCursorList.grouped) {
            return relatedRequirementsCursorList.groupedRows.map((row) => (
                row.kind === 'entity'
                    ? {
                        ...row,
                        row: mapRequirementManagementRowToRequirement(row.row, projectId),
                    }
                    : row
            ));
        }
        return (relatedRequirementsData?.list ?? []).map((row) => ({
            kind: 'entity' as const,
            id: `entity:ungrouped:${row.id}`,
            row: mapRequirementManagementRowToRequirement(row, projectId),
            leafId: '__ungrouped__',
        }));
    }, [projectId, relatedRequirementsCursorList.grouped, relatedRequirementsCursorList.groupedRows, relatedRequirementsData?.list]);
    const total = relatedRequirementsCursorList.grouped
        ? relatedRequirementsCursorList.groupTree.reduce((sum, group) => sum + group.count, 0)
        : relatedRequirementsData?.total ?? 0;
    const isFetching = metadataQuery.isLoading
        || (relatedRequirementsCursorList.grouped
            ? relatedRequirementsCursorList.groupsLoading
            : isRelatedRequirementsFetching);
    const unassignedList = useMemo(() => unassignedData?.pages.flatMap((item) => item.list ?? []) ?? [], [unassignedData]);
    const unassignedTotal = unassignedData?.pages[0]?.total ?? 0;
    const linkRequirements = useLinkRequirementsToProjectMutation(projectId ?? '');

    const visibleColumnKeys = useMemo(
        () => columnConfig.order.filter((key) => columnConfig.visible.includes(key)),
        [columnConfig.order, columnConfig.visible],
    );
    const visibleColumnCount = visibleColumnKeys.length;

    const scheduleColumnKey = schemaColumns.find(isRequirementScheduleColumn)?.key;

    const allColumns = useMemo<Array<{ key: string; column: DataTableColumnDef<RequirementTableRow> }>>(() => (
        requirementListColumnOptions.columns.map((definition) => {
            const columnIndex = visibleColumnKeys.indexOf(definition.key);
            const isFirstVisibleColumn = columnIndex === 0;
            const width = columnConfig.widths[definition.key] ?? definition.width;
            const isSchedule = definition.key === scheduleColumnKey || definition.key === 'nodeSchedules';
            const column: DataTableColumnDef<RequirementTableRow> = {
                    id: definition.key,
                    header: () => (
                        <QueryViewDataTableHeader
                            label={definition.label}
                            columnKey={definition.key}
                            width={width}
                            minWidth={definition.minWidth ?? (definition.key === 'title' ? 180 : 72)}
                            maxWidth={Math.max(width, 1200)}
                            onColumnResize={(key, nextWidth) => setColumnConfig({
                                ...columnConfig,
                                widths: { ...columnConfig.widths, [key]: nextWidth },
                            })}
                        />
                    ),
                    cell: ({ row }): ReactNode => {
                        const record = row.original;
                        if (record.kind === 'group') {
                            return isFirstVisibleColumn ? (
                                <EntityGroupHeader
                                    node={record.node}
                                    expanded={record.expanded}
                                    stickyOffset={8}
                                    onToggle={() => relatedRequirementsCursorList.toggleGroup(record.node)}
                                />
                            ) : null;
                        }
                        if (record.kind === 'status') {
                            return isFirstVisibleColumn ? (
                                <EntityGroupLoadStatus
                                    skeletonLoading
                                    state={record.state}
                                    depth={record.depth}
                                    path={record.path}
                                    onLoadMore={() => relatedRequirementsCursorList.loadMore(record.leafId, record.path)}
                                    onRetry={() => relatedRequirementsCursorList.retryLeaf(record.leafId, record.path)}
                                />
                            ) : null;
                        }
                        const content = renderRelatedRequirementCell(record.row, definition.key, isSchedule);
                        if (normalizedGroupBy.length === 0 || !isFirstVisibleColumn) return content;
                        return (
                            <EntityGroupContent depth={normalizedGroupBy.length}>
                                {content}
                            </EntityGroupContent>
                        );
                    },
                    meta: {
                        width,
                        minWidth: definition.minWidth ?? (definition.key === 'title' ? 180 : 72),
                        ellipsis: !isSchedule && !['priority', 'status', 'statusText', 'PM', 'PD', 'DEV', 'QC'].includes(definition.key)
                            && !matchesProjectRelatedRequirementLegacyColumn(definition.key, 'leadBusiness'),
                        nowrap: definition.key === 'updatedAt',
                        cellClassName: ({ row }) => (
                            row.original.kind !== 'entity'
                                ? '!h-8 !bg-[var(--color-bg-secondary,#fafafa)] !py-1'
                                : ''
                        ),
                        colSpan: columnIndex >= 0
                            ? ({ row }) => (row.original.kind === 'entity' || !isFirstVisibleColumn ? 1 : Math.max(visibleColumnCount, 1))
                            : undefined,
                    },
                };
            return { key: definition.key, column };
        })
    ), [
        columnConfig,
        setColumnConfig,
        normalizedGroupBy.length,
        relatedRequirementsCursorList,
        requirementListColumnOptions.columns,
        scheduleColumnKey,
        visibleColumnCount,
        visibleColumnKeys,
    ]);

    const columns = useMemo(() => {
        const columnByKey = new Map(allColumns.map((item) => [item.key, item.column]));
        return columnConfig.order
            .filter((key) => columnConfig.visible.includes(key))
            .flatMap((key) => {
                const column = columnByKey.get(key);
                return column ? [column] : [];
            });
    }, [allColumns, columnConfig.order, columnConfig.visible]);

    const unassignedColumns = useMemo<DataTableColumnDef<Requirement>[]>(() => [
        {
            id: 'selected',
            header: () => (
                <GateCheckbox
                    aria-label="选择当前加载的全部需求"
                    checked={unassignedList.length > 0 && unassignedList.every((item) => selectedRequirementIds.includes(item.id))}
                    indeterminate={selectedRequirementIds.length > 0 && !unassignedList.every((item) => selectedRequirementIds.includes(item.id))}
                    onChange={(event) => setSelectedRequirementIds(event.currentTarget.checked ? unassignedList.map((item) => item.id) : [])}
                />
            ),
            cell: ({ row }) => (
                <GateCheckbox
                    aria-label={`选择需求 ${row.original.title}`}
                    checked={selectedRequirementIds.includes(row.original.id)}
                    onChange={(event) => {
                        const checked = event.currentTarget.checked;
                        setSelectedRequirementIds((current) => checked
                            ? [...new Set([...current, row.original.id])]
                            : current.filter((id) => id !== row.original.id));
                    }}
                    onClick={(event) => event.stopPropagation()}
                />
            ),
            meta: { width: 44, stopRowClick: true },
        },
        { id: 'title', header: '需求名称', cell: ({ row }) => <span className="block truncate" title={row.original.title}>{row.original.title}</span>, meta: { width: 360, minWidth: 220, ellipsis: true } },
        { id: 'statusText', header: '需求状态', cell: ({ row }) => renderStatus(row.original), meta: { width: 120 } },
        { id: 'priority', header: '优先级', cell: ({ row }) => renderPriority(row.original), meta: { width: 96 } },
        { id: 'updatedAt', header: '更新时间', cell: ({ row }) => <span className="text-[12px]">{formatDateTime(row.original.updatedAt)}</span>, meta: { width: 160, nowrap: true } },
    ], [selectedRequirementIds, unassignedList]);

    const handleLinkSelectedRequirements = async () => {
        if (!canAddRequirements || !projectId || selectedRequirementIds.length === 0) return;
        try {
            await linkRequirements.mutateAsync(selectedRequirementIds);
            showNotification({ type: 'success', message: `已关联 ${selectedRequirementIds.length} 条需求` });
            setSelectedRequirementIds([]);
            setLinkModalOpen(false);
            setListRefreshKey((current) => current + 1);
            void queryClient.invalidateQueries({ queryKey: ['project-related-requirements', projectId] });
            void queryClient.invalidateQueries({ queryKey: ['project-related-requirements-count', projectId] });
            void queryClient.invalidateQueries({ queryKey: ['project-schedule-requirements', projectId] });
        } catch (error: unknown) {
            showErrorToast(error, '关联需求失败，请重试');
        }
    };

    const handleRequirementCreated = () => {
        setCreateDrawerOpen(false);
        setListRefreshKey((current) => current + 1);
        void queryClient.invalidateQueries({ queryKey: ['project-related-requirements', projectId] });
        void queryClient.invalidateQueries({ queryKey: ['project-related-requirements-count', projectId] });
        void queryClient.invalidateQueries({ queryKey: ['project-schedule-requirements', projectId] });
    };

    const openLinkModal = () => {
        if (!canAddRequirements) return;
        setSelectedRequirementIds([]);
        setUnassignedTitleKeyword('');
        setLinkModalOpen(true);
    };

    return (
        <div className="flex flex-col gap-6">
            <section className="flex flex-col gap-4">
                <div className="flex h-8 items-center justify-between gap-4">
                    <DetailSectionTitle
                        collapsed={collapsed}
                        onToggleCollapse={() => setCollapsed((value) => !value)}
                        label="关联需求"
                    >
                        关联需求
                    </DetailSectionTitle>
                    <div className="flex items-center gap-2">
                        <PopupMenu disabled={!canAddRequirements}>
                            <PopupMenu.Trigger>
                                <GateButton type="secondary" aria-label="新增或关联需求" disabled={!canAddRequirements} title={canAddRequirements ? undefined : '已结项、已取消、已终止或已删除的项目不能新增关联需求'} className={TOOL_BUTTON_CLASS}><Plus size={20} strokeWidth={1.8} /></GateButton>
                            </PopupMenu.Trigger>
                            <PopupMenu.Content
                                align="end"
                                sideOffset={8}
                                size="sm"
                                classNames={{ icon: 'inline-flex size-4 shrink-0 items-center justify-center leading-none' }}
                                menu={[
                                    { key: 'create', label: '新建需求', icon: <Plus size={16} />, onClick: () => setCreateDrawerOpen(true) },
                                    { key: 'link', label: '关联已有需求', icon: <Link2 size={16} />, onClick: openLinkModal },
                                ]}
                            />
                        </PopupMenu>
                        <EntityGroupPopover
                            fields={groupingFields}
                            value={groupBy}
                            onChange={setGroupBy}
                            trigger={(
                                <GateButton type="secondary" aria-label="分组" className={TOOL_BUTTON_CLASS}>
                                    <ManagementGroupIcon className="size-4" />
                                </GateButton>
                            )}
                        />
                        <ColumnConfigPopover
                            key={preferenceKey}
                            columns={configurableColumns}
                            defaultValue={defaultColumnConfig}
                            value={columnConfig}
                            onChange={setColumnConfig}
                            trigger={(
                                <GateButton type="secondary" aria-label="列设置" disabled={userLoading || !projectId || !metadataQuery.data} className={TOOL_BUTTON_CLASS}>
                                    <ManagementColumnConfigIcon className="size-4" />
                                </GateButton>
                            )}
                        />
                    </div>
                </div>

                {!collapsed ? (
                    <div>
                        <DataTable<RequirementTableRow>
                            data={rows}
                            columns={columns}
                            getRowId={(row) => row.id}
                            loading={isFetching}
                            loadingVariant="skeleton"
                            skeletonRowCount={5}
                            empty={<EmptyPanel description="暂无关联需求" />}
                            bordered={false}
                            surface={false}
                            minTableWidth={columns.reduce((sum, column) => sum + Number(column.meta?.width ?? 120), 0)}
                            rowClassName={(row) => row.original.kind !== 'entity'
                                ? '[&>td]:!h-9 [&>td]:!bg-[var(--color-bg-secondary,#fafafa)]'
                                : undefined}
                            onRowClick={({ row }) => {
                                if (row.original.kind !== 'entity') return;
                                const requirementIds = rows.flatMap((item) => (
                                    item.kind === 'entity' ? [item.row.id] : []
                                ));
                                onOpenRequirement(row.original.row.id, requirementIds);
                            }}
                        />
                        {!relatedRequirementsCursorList.grouped && total > 0 ? (
                            <div className="mt-4 flex justify-end">
                                <Pagination
                                    current={page}
                                    pageSize={pageSize}
                                    total={total}
                                    showSizeChanger={false}
                                    hideOnSinglePage
                                    className="[--gui-pagination-size:24px] [--gui-pagination-r:999px] [&_button]:!size-6 [&_button]:!min-w-6"
                                    onChange={(nextPage, nextSize) => {
                                        setPage(nextPage);
                                        setPageSize(nextSize);
                                    }}
                                />
                            </div>
                        ) : null}
                    </div>
                ) : null}
            </section>

            <ProjectRelatedProjectsSection
                projectId={projectId}
                spaceId={spaceId}
                active={active}
                onOpenProject={onOpenProject}
                canManageRelatedProjects={canManageRelatedProjects}
            />

            <Dialog open={canAddRequirements && linkModalOpen} onOpenChange={(open) => {
                if (open || !linkRequirements.isPending) setLinkModalOpen(open);
            }}>
                <Dialog.Content
                    type="lg"
                    zIndex={1200}
                    styles={{ content: { width: 840, maxWidth: 'calc(100vw - 48px)', flex: '0 0 840px' } }}
                    withCloseButton
                    closeOnClickOutside={!linkRequirements.isPending}
                    closeOnEscape={!linkRequirements.isPending}
                >
                    <Dialog.Header className="flex w-full items-center px-6 pb-4 pt-6">
                        <h2 className="m-0 text-[18px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">关联已有需求</h2>
                    </Dialog.Header>
                    <div>
                        <div className="mb-3 flex items-center justify-between gap-3">
                            <SearchInput
                                className="max-w-[320px]"
                                styles={{ input: { height: 36, minHeight: 36 } }}
                                placeholder="搜索需求名称"
                                value={unassignedTitleKeyword}
                                onChange={(event) => setUnassignedTitleKeyword(event.currentTarget.value)}
                            />
                        </div>
                        <DataTable<Requirement>
                            data={unassignedList}
                            columns={unassignedColumns}
                            getRowId={(row) => row.id}
                            loading={isUnassignedFetching}
                            loadingVariant="skeleton"
                            empty={<EmptyPanel description="暂无可关联项目的需求" />}
                            maxBodyHeight="min(50vh, 480px)"
                            minTableWidth={780}
                        />
                        {unassignedTotal > 0 ? (
                            <div className="mt-3 flex items-center justify-between">
                                <span className="text-[12px] text-[var(--color-text-text-tertiary,#afb3b7)]">
                                    已选择 {selectedRequirementIds.length} 条，共 {unassignedTotal} 条可关联需求
                                </span>
                                {isFetchingNextUnassignedPage ? (
                                    <span role="status" aria-label="正在加载更多需求" aria-busy="true">
                                        <Skeleton w={72} h={20} />
                                    </span>
                                ) : hasNextUnassignedPage ? (
                                    <GateButton
                                        size="xs"
                                        type="secondary"
                                        onClick={() => void fetchNextUnassignedPage()}
                                    >
                                        加载更多
                                    </GateButton>
                                ) : (
                                    <span className="text-[12px] text-[var(--color-text-text-tertiary,#afb3b7)]">已加载全部</span>
                                )}
                            </div>
                        ) : null}
                    </div>
                    <Dialog.Footer className="flex w-full justify-end gap-3 px-6 pb-6 pt-4">
                        <Dialog.Close>
                            <GateButton type="secondary" className="!h-9 !min-h-9" disabled={linkRequirements.isPending}>取消</GateButton>
                        </Dialog.Close>
                        <GateButton
                            type="primary"
                            className="!h-9 !min-h-9"
                            loading={linkRequirements.isPending}
                            disabled={selectedRequirementIds.length === 0}
                            onClick={() => void handleLinkSelectedRequirements()}
                        >
                            关联到项目
                        </GateButton>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>

            <RightDrawer
                open={canAddRequirements && createDrawerOpen}
                onOpenChange={setCreateDrawerOpen}
                width="min(1248px, calc(100vw - 48px))"
                zIndex={1002}
                closeOnClickOutside={false}
            >
                {({ close }) => (
                    <CreateRequirementPage
                        embedded
                        spaceId={spaceId ?? undefined}
                        initialProjectId={projectId}
                        navigateAfterCreated={false}
                        onCancel={close}
                        onCreated={handleRequirementCreated}
                    />
                )}
            </RightDrawer>
        </div>
    );
}
