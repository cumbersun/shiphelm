import { useMemo, useState } from 'react';
import type { SortingState } from '@tanstack/react-table';
import { Button, Select } from '@gate/gate-ui';
import { IconCircleCheck, IconCircleDashed, IconCircleMinus, IconLayoutGrid, IconSitemap, IconStack2 } from '@/ui/icons';

import { managementFilterSelectClassNames } from '@/components/advanced-entity/managementListStyles';
import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { HubInitialEmpty, HubListHeader, HubListTable, hubColumns } from '@/components/hub/HubList';
import { EmptyState } from '@/ui/EmptyState';
import { ROW_TEXT_ACTION_BUTTON_PROPS } from '@/ui/ListActionButtons';
import type { TagCategoryTone } from '@/ui/Tag';
import { HubCategoryTag } from '@/components/HubScopeTag';
import { ColumnConfigPopover } from '@/components/advanced-entity/ColumnConfigPopover';
import type { EntityColumnConfig } from '@/components/advanced-entity/advancedEntityTypes';
import { WORKFLOW_SCOPE_OPTIONS } from './workflowScope';
import { WORKFLOW_COLUMNS, loadWorkflowColumns, normalizeWorkflowColumns, saveWorkflowColumns } from './workflowListColumns';
import { DEFAULT_WORKFLOW_LIST_QUERY, type WorkflowListQuery, type WorkflowSort } from './workflowListQuery';

export interface WorkflowSummary {
    id: string;
    name: string;
    description: string;
    scene: string;
    scopeType: 'PERSONAL' | 'ORGANIZATION';
    owner: string;
    ownerAvatarUrl?: string;
    nodeCount: number;
    callCount: number;
    favoriteCount: number;
    currentVersion?: string;
    binding?: string;
    status: 'DRAFT' | 'PUBLISHED' | 'ARCHIVED';
    isOwned: boolean;
    isFavorited: boolean;
    updatedAt: string;
}

interface WorkflowHubListProps {
    workflows: WorkflowSummary[];
    /** Per-user key for the persisted column configuration. */
    preferenceKey?: string;
    loading?: boolean;
    fetching?: boolean;
    /** Controlled query: the server already filtered, sorted and paged `workflows`. */
    query?: WorkflowListQuery;
    onQueryChange?: (query: WorkflowListQuery) => void;
    total?: number;
    error?: boolean;
    onRetry?: () => void;
    onOpen: (workflowId: string) => void;
    onCreate: () => void;
    onToggleFavorite?: (workflowId: string, favorite: boolean) => void;
}

function workflowUpdatedAt(value: string) {
    return Date.parse(value.replace(' ', 'T')) || 0;
}

const SCENES = ['需求设计', '质量测试', '研发效能', '运维发布', '项目管理', '其他'];
const SCENE_TONES: Record<string, TagCategoryTone> = {
    需求设计: 'green',
    质量测试: 'teal',
    研发效能: 'amber',
    运维发布: 'indigo',
    项目管理: 'purple',
    其他: 'slate',
};

/** 与需求列表状态列一致：图标 + 12px 次级色文字，替代彩色胶囊。 */
function StatusValue({ status }: { status: WorkflowSummary['status'] }) {
    if (status === 'PUBLISHED') return <EntityPropertyValue icon={<IconCircleCheck size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-success,var(--app-success))]" aria-hidden />}>已发布</EntityPropertyValue>;
    if (status === 'ARCHIVED') return <EntityPropertyValue icon={<IconCircleMinus size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-tertiary)]" aria-hidden />}>已归档</EntityPropertyValue>;
    return <EntityPropertyValue icon={<IconCircleDashed size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-warning,var(--app-warning))]" aria-hidden />}>草稿</EntityPropertyValue>;
}

const SORT_FIELDS: ReadonlyArray<WorkflowSort['field']> = ['updatedAt', 'callCount', 'favoriteCount'];

export function WorkflowHubList({ workflows, preferenceKey = 'anonymous', loading = false, fetching = false, query: controlledQuery, onQueryChange, total, error = false, onRetry, onOpen, onCreate, onToggleFavorite }: WorkflowHubListProps) {
    const [localQuery, setLocalQuery] = useState(DEFAULT_WORKFLOW_LIST_QUERY);
    const query = controlledQuery ?? localQuery;
    const setQuery = onQueryChange ?? setLocalQuery;
    const { view: tab, search, scene, scope } = query;
    const changeFilters = (patch: Partial<WorkflowListQuery>) => setQuery({ ...query, ...patch, page: 1 });
    const term = search.trim().toLocaleLowerCase();
    const [columnConfig, setColumnConfig] = useState(() => loadWorkflowColumns(preferenceKey));
    const updateColumns = (value: EntityColumnConfig) => {
        const next = normalizeWorkflowColumns(value);
        setColumnConfig(next);
        saveWorkflowColumns(preferenceKey, next);
    };

    // 受控时服务端已完成筛选、排序与分页；否则默认最近更新在前，表头排序在此基础上进行。
    const visibleRows = useMemo(() => controlledQuery ? workflows : workflows
        .filter((item) => tab === 'all' || (tab === 'mine' ? item.isOwned : item.isFavorited))
        .filter((item) => scene === 'all' || item.scene === scene)
        .filter((item) => scope === 'all' || item.scopeType === scope)
        .filter((item) => `${item.name} ${item.description}`.toLocaleLowerCase().includes(term))
        .sort((left, right) => workflowUpdatedAt(right.updatedAt) - workflowUpdatedAt(left.updatedAt) || left.id.localeCompare(right.id)),
    [controlledQuery, scene, scope, term, tab, workflows]);

    const initialEmpty = !loading && !error && workflows.length === 0 && tab === 'all' && !search && scene === 'all' && scope === 'all';

    const columns = useMemo(() => [
        hubColumns.name<WorkflowSummary>({ getName: (item) => item.name, icon: <IconSitemap size={16} stroke={1.5} /> }),
        hubColumns.description<WorkflowSummary>((item) => item.description, 160),
        hubColumns.custom<WorkflowSummary>('scene', '使用场景', 112, (item) => <HubCategoryTag tone={SCENE_TONES[item.scene] ?? 'slate'} label={item.scene || '其他'} />),
        { ...hubColumns.scope<WorkflowSummary>((item) => item.scopeType === 'ORGANIZATION'), id: 'scopeType' },
        hubColumns.custom<WorkflowSummary>('binding', '使用位置', 200, (item) => item.binding
            ? <span className="block min-w-0 truncate text-[13px]" title={item.binding}>{item.binding}</span>
            : <span className="text-[13px] text-[var(--color-text-text-tertiary)]">暂无模板使用</span>),
        hubColumns.custom<WorkflowSummary>('nodeCount', '节点数', 72, (item) => <span className="text-[13px] tabular-nums">{item.nodeCount}</span>),
        hubColumns.owner<WorkflowSummary>((item) => ({ name: item.owner, avatarUrl: item.ownerAvatarUrl })),
        { ...hubColumns.version<WorkflowSummary>((item) => item.currentVersion), id: 'currentVersion' },
        hubColumns.count<WorkflowSummary>('callCount', '调用次数', (item) => item.callCount),
        hubColumns.favorite<WorkflowSummary>({
            getCount: (item) => item.favoriteCount, isFavorited: (item) => item.isFavorited, getName: (item) => item.name,
            onToggle: (item) => onToggleFavorite?.(item.id, !item.isFavorited),
        }),
        hubColumns.updatedAt<WorkflowSummary>((item) => item.updatedAt),
        hubColumns.custom<WorkflowSummary>('status', '状态', 96, (item) => <StatusValue status={item.status} />),
        {
            ...hubColumns.custom<WorkflowSummary>('actions', '操作', 104, (item) => (
                <Button {...ROW_TEXT_ACTION_BUTTON_PROPS} aria-label={`${item.status === 'DRAFT' ? '继续编辑' : '查看详情'} ${item.name}`} onClick={(event) => { event.stopPropagation(); onOpen(item.id); }}>
                    {item.status === 'DRAFT' ? '继续编辑' : '查看详情'}
                </Button>
            ), true),
            meta: { width: 104, align: 'right' as const, headerAlign: 'right' as const, sticky: 'right' as const, stopRowClick: true, cellClassName: '!h-[44px] !border-b-0 !bg-[var(--project-space-content-bg,var(--color-bg-primary))] !py-0 !overflow-visible' },
        },
    ], [onOpen, onToggleFavorite]);
    const visibleColumns = useMemo(() => columnConfig.order.flatMap((key) => {
        const column = columns.find((item) => item.id === key);
        return column && columnConfig.visible.includes(key) ? [column] : [];
    }), [columnConfig, columns]);
    const sorting: SortingState = query.sort ? [{ id: query.sort.field, desc: query.sort.direction === 'desc' }] : [];

    return (
        <section className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden" aria-label="Workflow Hub">
            <HubListHeader
                tab={tab}
                onTabChange={(value) => changeFilters({ view: value as typeof tab })}
                createLabel="新建 Workflow"
                onCreate={onCreate}
                searchValue={search}
                onSearchChange={(value) => changeFilters({ search: value })}
                searchPlaceholder="搜索Workflow"
                filters={<>
                    <Select
                        leftSection={<IconLayoutGrid size={14} stroke={2} aria-hidden />}
                        aria-label="使用场景"
                        size="xs"
                        className="!w-[160px] !shrink-0"
                        classNames={managementFilterSelectClassNames(scene !== 'all')}
                        value={scene}
                        allowDeselect={false}
                        data={[{ value: 'all', label: '所有使用场景' }, ...SCENES.map((value) => ({ value, label: value }))]}
                        onChange={(value: string | null) => changeFilters({ scene: value || 'all' })}
                    />
                    <Select
                        leftSection={<IconStack2 size={14} stroke={2} aria-hidden />}
                        aria-label="级别"
                        size="xs"
                        className="!w-[160px] !shrink-0"
                        classNames={managementFilterSelectClassNames(scope !== 'all')}
                        value={scope}
                        allowDeselect={false}
                        data={[{ value: 'all', label: '所有级别' }, ...WORKFLOW_SCOPE_OPTIONS]}
                        onChange={(value: string | null) => changeFilters({ scope: value || 'all' })}
                    />
                    <ColumnConfigPopover columns={[...WORKFLOW_COLUMNS]} value={columnConfig} onChange={updateColumns} variant="renewal" iconOnly />
                </>}
            />
            {initialEmpty ? (
                <HubInitialEmpty label="还没有 Workflow" actionLabel="立即创建" onAction={onCreate} />
            ) : visibleColumns.length === 0 ? (
                <HubInitialEmpty label="请选择要显示的列" actionLabel="恢复默认列" onAction={() => updateColumns(normalizeWorkflowColumns())} />
            ) : (
                <HubListTable<WorkflowSummary>
                    rows={visibleRows}
                    columns={visibleColumns}
                    getRowId={(item) => item.id}
                    loading={loading || (fetching && visibleRows.length === 0)}
                    error={error ? 'Workflow 加载失败' : false}
                    onRetry={onRetry}
                    onRowClick={(item) => onOpen(item.id)}
                    empty={<EmptyState />}
                    entityUnit="个 Workflow"
                    minTableWidth={1680}
                    resetKey={`${tab}|${term}|${scene}|${scope}`}
                    remote={controlledQuery ? {
                        page: query.page,
                        pageSize: query.pageSize,
                        total: total ?? workflows.length,
                        sorting,
                        onSortingChange: (next) => {
                            const active = next[0];
                            const field = SORT_FIELDS.find((item) => item === active?.id);
                            changeFilters({ sort: field ? { field, direction: active?.desc ? 'desc' : 'asc' } : null });
                        },
                        onPageChange: (page) => setQuery({ ...query, page }),
                        onPageSizeChange: (pageSize) => changeFilters({ pageSize }),
                    } : undefined}
                />
            )}
        </section>
    );
}
