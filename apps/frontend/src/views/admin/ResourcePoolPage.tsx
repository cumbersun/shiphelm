import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useDebouncedResourcePoolSearchName } from './useDebouncedResourcePoolSearchName';
import { Alert, Button, SearchSelect, showNotification } from '@gate/gate-ui';
import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import { ListPeopleCell } from '@/components/advanced-entity/ListPeopleCell';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { EntityGroupHeader } from '@/components/advanced-entity/EntityGroupRows';
import type { ResolvedEntityGroupNode } from '@/components/advanced-entity/entityGroupModel';
import { ManagementFilterTrigger } from '@/components/advanced-entity/ManagementFilterTrigger';
import { managementFilterSelectClassNames, MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_STYLES, MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { IconSitemap, IconUsers } from '@/ui/icons';
import { AdminFormDialog } from './AdminFormDialog';
import { matchesResourcePoolOptionSearch, ResourcePoolTagPicker, type ResourcePoolTagOption } from './ResourcePoolTagPicker';
import { ResourcePoolModuleBusinessPrerequisite, ResourcePoolModulePicker } from './ResourcePoolModulePicker';
import { ResourcePoolOwnerPicker } from './ResourcePoolOwnerPicker';
import { DataTable, PageHeader, SearchInput, type DataTableColumnDef } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { MultiCascaderSelect } from '@/ui/MultiCascaderSelect';
import type { CascaderOption } from '@/ui/CascaderSelect';
import {
    fetchResourcePoolSyncRun, getResourcePoolErrorCode, startResourcePoolSync,
    usePatchResourcePoolPersonMutation, useResourcePoolLatestSyncRunQuery, useResourcePoolOptionsQuery, useResourcePoolPeopleQuery,
    type ResourcePoolBusinessOption, type ResourcePoolGroupDimension, type ResourcePoolModuleOption, type ResourcePoolRoleOption,
    type ResourcePoolPerson,
} from '@/api/resourcePoolApi';
import { ResourcePoolGroupingControls, ResourcePoolSyncAction } from './ResourcePoolPageControls';
import {
    buildResourcePoolBusinessCascaderOptions,
    buildResourcePoolModulePickerOptions,
    retainResourcePoolBusinessIdsHiddenFromOptions,
    buildResourcePoolRows,
    filterCollapsedResourcePoolRows,
    getCollapsedResourcePoolGroupKeys,
    toggleResourcePoolGroupExpansion,
    type ResourcePoolRow,
} from './resourcePoolPageModel';

const NO_BUSINESS_FILTER_VALUE = '__unassigned_business__';
const NO_ROLE_FILTER_VALUE = '__no_role__';
const RESOURCE_POOL_TABLE_VIRTUALIZATION = { estimatedRowHeight: 44, overscan: 4, threshold: 80 };
const EMPTY_MODULES: ResourcePoolModuleOption[] = [];
const EMPTY_ROLES: ResourcePoolRoleOption[] = [];
const EMPTY_BUSINESSES: ResourcePoolBusinessOption[] = [];
const GROUP_ROW_SPAN = 5;

type ResourcePoolPersonChange = {
    businessIds?: string[];
    isOwner?: boolean;
    moduleIds?: string[];
    roleOverride?: string | null;
};

type ResourcePoolPersonUpdate = (person: ResourcePoolPerson, change: ResourcePoolPersonChange) => Promise<boolean>;

function displayGroupName(name: string) {
    if (name === '无业务线') return '未分配业务线';
    if (name === '无角色') return '未设置角色';
    return name;
}

const getPoolRowId = (row: ResourcePoolRow) => row.key;

/** 与需求列表分组行一致：EntityGroupHeader（箭头 + 分组值标签 + 数量，按层级缩进）。 */
const ResourcePoolGroupCell = memo(function ResourcePoolGroupCell({
    group,
    collapsed,
    onToggle,
}: {
    group: Extract<ResourcePoolRow, { kind: 'group' }>;
    collapsed: boolean;
    onToggle: (groupKey: string) => void;
}) {
    const node = useMemo<ResolvedEntityGroupNode>(() => ({
        id: group.key, key: group.key, value: group.name, label: displayGroupName(group.name),
        count: group.count, depth: group.level, path: [],
    }), [group.count, group.key, group.level, group.name]);
    if (!group.collapsible) {
        return <span className="inline-flex items-center gap-2 px-2" style={{ paddingInlineStart: 30 + group.level * 16 }}>
            <span className="text-[13px]">{node.label}</span>
            <span className="text-[12px] text-[var(--color-text-text-tertiary)]">{group.count}</span>
        </span>;
    }
    return <EntityGroupHeader node={node} expanded={!collapsed} onToggle={() => onToggle(group.key)} stickyOffset={0} />;
});

/**
 * 与需求列表人员列一致：20px 头像 + 姓名，截断时悬停显示全名。
 * 分组展开时人员缩进到分组标签的起点，并在分组箭头下方画一根贯通的竖线（不弯折）表示层级。
 */
const ResourcePoolPersonNameCell = memo(function ResourcePoolPersonNameCell({ person, depth }: { person: ResourcePoolPerson; depth: number }) {
    const cell = <ListPeopleCell roleKey="人员" items={[{ id: person.userId, name: person.name, avatarUrl: person.avatarUrl }]} />;
    if (depth < 0) return cell;
    // EntityGroupHeader：箭头左侧 8 + depth×16，箭头 14px，标签再隔 8px。
    return <span className="relative flex h-[44px] min-w-0 items-center" style={{ paddingInlineStart: 30 + depth * 16 }}>
        <span aria-hidden className="pointer-events-none absolute inset-y-0 w-px bg-[var(--color-line-divider-strong,var(--app-border))]" style={{ insetInlineStart: 15 + depth * 16 }} />
        {cell}
    </span>;
});

/** 业务线与需求列表多值列同一组件：一行放不下收为 +N；点击打开业务线编辑。 */
const ResourcePoolBusinessCell = memo(function ResourcePoolBusinessCell({
    person,
    onEdit,
}: {
    person: ResourcePoolPerson;
    onEdit: (person: ResourcePoolPerson) => void;
}) {
    return (
        <RequirementMultiValueCell
            label={`${person.name}业务线`}
            tone="neutral"
            values={person.businesses.map((business) => ({ id: business.id, label: business.name }))}
            onEdit={() => onEdit(person)}
        />
    );
});

const ResourcePoolTagCell = memo(function ResourcePoolTagCell({
    person,
    kind,
    modules,
    businessOptions,
    roles,
    update,
    onEditBusiness,
}: {
    person: ResourcePoolPerson;
    kind: 'module' | 'role';
    modules: ResourcePoolModuleOption[];
    businessOptions: ResourcePoolBusinessOption[];
    roles: ResourcePoolRoleOption[];
    update: ResourcePoolPersonUpdate;
    onEditBusiness: (person: ResourcePoolPerson) => void;
}) {
    if (kind === 'module' && person.businesses.length === 0) {
        return (
            <ResourcePoolModuleBusinessPrerequisite
                ariaLabel={`${person.name}模块，选择业务线`}
                onSelectBusinessLine={() => onEditBusiness(person)}
            />
        );
    }

    if (kind === 'module') {
        const availableOptions = buildResourcePoolModulePickerOptions(modules, person.businesses, businessOptions);
        const assignedModules = person.modules ?? (person.module ? [person.module] : []);
        const availableIds = new Set(availableOptions.map((option) => option.value));
        const unavailableAssignedModules = assignedModules.filter((module) => !availableIds.has(module.id));
        const assignedBusinessRefs = [
            ...person.businesses,
            ...businessOptions
                .filter((business) => unavailableAssignedModules.some((module) => module.businessId === business.id))
                .filter((business) => !person.businesses.some((selected) => selected.id === business.id))
                .map((business) => ({ id: business.id, name: business.name, parentId: business.parentId, isOwner: false })),
        ];
        const assignedModuleOptions = buildResourcePoolModulePickerOptions(
            unavailableAssignedModules.map((module) => ({ ...module, status: 'inactive' })),
            assignedBusinessRefs,
            businessOptions,
        );
        const groupedAssignedIds = new Set(assignedModuleOptions.map((option) => option.value));
        const ungroupedAssignedOptions = unavailableAssignedModules
            .filter((module) => !groupedAssignedIds.has(module.id))
            .map((module) => ({ value: module.id, label: module.name }));
        const options = [...availableOptions, ...assignedModuleOptions, ...ungroupedAssignedOptions];
        const value = assignedModules.map((module) => module.id);

        return (
            <ResourcePoolModulePicker
                ariaLabel={`${person.name}模块`}
                options={options}
                value={value}
                onChange={(moduleIds) => update(person, { moduleIds })}
                emptyLabel="无"
            />
        );
    }

    const options = [
        { value: '', label: '未设置' },
        ...roles.map((option) => ({ value: option.roleKey, label: option.roleName, description: option.description })),
    ];
    const value = person.role ?? '';

    return (
        <ResourcePoolTagPicker
            ariaLabel={`${person.name}角色`}
            options={options}
            value={value}
            searchPlaceholder="搜索角色名或描述"
            onChange={(nextValue: string | null) => {
                void update(person, { roleOverride: nextValue || null });
            }}
            emptyLabel="未设置"
        />
    );
});

const ResourcePoolTable = memo(function ResourcePoolTable({
    data,
    columns,
    loading,
    error,
    onRetry,
}: {
    data: ResourcePoolRow[];
    columns: DataTableColumnDef<ResourcePoolRow>[];
    loading: boolean;
    error: boolean;
    onRetry: () => void;
}) {
    if (error) {
        return <Alert type="error" title="人员列表加载失败" rightSection={<Button type="secondary" size="xs" onClick={onRetry}>重试</Button>}>请稍后重试</Alert>;
    }
    return (
        <DataTable
            data={data}
            columns={columns}
            virtualizeRows={RESOURCE_POOL_TABLE_VIRTUALIZATION}
            getRowId={getPoolRowId}
            loading={loading}
            loadingVariant="skeleton"
            empty={<EmptyState label="暂无匹配人员" />}
            minTableWidth={980}
            // 表头固定在滚动区外，滚动条只在内容区（同需求管理）。
            fixedHeader
            hoverable={false}
            bordered={false}
            surface={false}
            rowClassName={() => styles.listRow}
            className="!flex !h-full !min-h-0 !flex-1 !flex-col !rounded-none !border-0 [--color-bg-card:transparent]"
            bodyClassName="!min-h-0 !flex-1 !overflow-auto"
            tableClassName={`${tableStyles.table} border-separate border-spacing-0`}
        />
    );
});


export function ResourcePoolPage() {
    const [name, setName] = useState('');
    const [businessIds, setBusinessIds] = useState<string[]>([]);
    const [role, setRole] = useState('');
    const [noBusiness, setNoBusiness] = useState(false);
    const [noRole, setNoRole] = useState(false);
    const [groupBy, setGroupBy] = useState<ResourcePoolGroupDimension[]>(['business']);
    const [expandedGroupKeys, setExpandedGroupKeys] = useState<Set<string>>(() => new Set());
    const [editPerson, setEditPerson] = useState<ResourcePoolPerson>();
    const [businessDraft, setBusinessDraft] = useState<string[]>([]);
    const [syncRunId, setSyncRunId] = useState<string>();
    const [syncing, setSyncing] = useState(false);
    const debouncedName = useDebouncedResourcePoolSearchName(name);
    const query = useMemo(() => ({ name: debouncedName, businessIds, role, noBusiness, noRole, groupBy }), [debouncedName, businessIds, role, noBusiness, noRole, groupBy]);
    const peopleQuery = useResourcePoolPeopleQuery(query);
    const optionsQuery = useResourcePoolOptionsQuery();
    const latestSyncRunQuery = useResourcePoolLatestSyncRunQuery();
    const patch = usePatchResourcePoolPersonMutation();
    const options = optionsQuery.data;

    useEffect(() => {
        if (!syncRunId) return;
        let disposed = false;
        const poll = async () => {
            try {
                const status = await fetchResourcePoolSyncRun(syncRunId);
                if (disposed) return;
                if (status.status === 'succeeded') {
                    setSyncing(false);
                    setSyncRunId(undefined);
                    void peopleQuery.refetch();
                    void latestSyncRunQuery.refetch();
                    const addedCount = status.addedCount ?? 0;
                    const removedCount = status.removedCount ?? 0;
                    showNotification({ type: 'success', message: addedCount === 0 && removedCount === 0 ? '同步完成' : `同步完成：新增 ${addedCount} 人，离职 ${removedCount} 人` });
                }
                if (status.status === 'failed') {
                    setSyncing(false);
                    setSyncRunId(undefined);
                    void latestSyncRunQuery.refetch();
                    showNotification({ type: 'error', message: '同步失败，请稍后重试（列表保持上次同步的数据）' });
                }
            } catch { if (!disposed) { setSyncing(false); setSyncRunId(undefined); showNotification({ type: 'error', message: '同步失败，请稍后重试（列表保持上次同步的数据）' }); } }
        };
        void poll();
        const timer = window.setInterval(() => void poll(), 1200);
        return () => { disposed = true; window.clearInterval(timer); };
    }, [syncRunId, peopleQuery.refetch, latestSyncRunQuery.refetch]);

    const update = useCallback(async (person: ResourcePoolPerson, change: ResourcePoolPersonChange) => {
        try {
            await patch.mutateAsync({ userId: person.userId, patch: { ...change, version: person.version } });
            return true;
        } catch (error) {
            const code = getResourcePoolErrorCode(error);
            showNotification({ type: 'error', message: code.includes('CONFLICT') ? '该人员信息已被修改，请刷新后重试' : code.includes('FORBIDDEN') ? '无权修改资源池信息' : '保存失败，已保留原值' });
            return false;
        }
    }, [patch.mutateAsync]);
    const sync = async () => {
        if (syncing) return;
        setSyncing(true);
        try { setSyncRunId((await startResourcePoolSync()).runId); }
        catch (error) { setSyncing(false); showNotification({ type: 'error', message: getResourcePoolErrorCode(error).includes('IN_PROGRESS') ? '正在同步，请稍候' : '同步失败，请稍后重试（列表保持上次同步的数据）' }); }
    };

    const businesses = options?.businesses ?? EMPTY_BUSINESSES;
    const cascader = useMemo(() => buildResourcePoolBusinessCascaderOptions(businesses), [businesses]);
    const businessFilterOptions = useMemo<CascaderOption[]>(() => [
        { value: NO_BUSINESS_FILTER_VALUE, label: '无（未分配业务线）' },
        ...cascader,
    ], [cascader]);
    const modules = options?.modules ?? EMPTY_MODULES;
    const roles = options?.roles ?? EMPTY_ROLES;
    const roleFilterOptions = useMemo<ResourcePoolTagOption[]>(() => [
        { value: '', label: '全部角色' },
        { value: NO_ROLE_FILTER_VALUE, label: '无' },
        ...roles.map((item) => ({ value: item.roleKey, label: item.roleName, description: item.description })),
    ], [roles]);
    const roleFilterOptionsByValue = useMemo(
        () => new Map(roleFilterOptions.map((option) => [option.value, option])),
        [roleFilterOptions],
    );

    const allTableRows = useMemo(() => buildResourcePoolRows(peopleQuery.data, groupBy), [groupBy, peopleQuery.data]);
    const collapsedGroupKeys = useMemo(
        () => getCollapsedResourcePoolGroupKeys(allTableRows, expandedGroupKeys),
        [allTableRows, expandedGroupKeys],
    );
    const collapsedGroupKeysRef = useRef(collapsedGroupKeys);
    collapsedGroupKeysRef.current = collapsedGroupKeys;
    const tableRows = useMemo(
        () => filterCollapsedResourcePoolRows(allTableRows, collapsedGroupKeys),
        [allTableRows, collapsedGroupKeys],
    );
    const toggleGroup = useCallback((groupKey: string) => {
        setExpandedGroupKeys((current) => toggleResourcePoolGroupExpansion(allTableRows, current, groupKey));
    }, [allTableRows]);
    const changeGroupBy = useCallback((value: ResourcePoolGroupDimension[]) => {
        setGroupBy(value);
        setExpandedGroupKeys(new Set());
    }, []);
    const editBusinessLines = useCallback((person: ResourcePoolPerson) => {
        setBusinessDraft(person.businesses.map((business) => business.id));
        setEditPerson(person);
    }, []);

    const columns = useMemo<DataTableColumnDef<ResourcePoolRow>[]>(() => [
        {
            id: 'person',
            header: '人员',
            cell: ({ row }) => {
                const item = row.original;
                if (item.kind === 'group') {
                    return (
                        <ResourcePoolGroupCell
                            group={item}
                            collapsed={collapsedGroupKeysRef.current.has(item.key)}
                            onToggle={toggleGroup}
                        />
                    );
                }
                return <ResourcePoolPersonNameCell person={item.person} depth={item.groupKeys.length - 1} />;
            },
            meta: {
                width: 220,
                cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME,
                colSpan: ({ row }) => (row.original.kind === 'group' ? GROUP_ROW_SPAN : 1),
            },
        },
        {
            id: 'business',
            header: '业务线',
            cell: ({ row }) => {
                const item = row.original;
                if (item.kind !== 'person') return null;
                return <ResourcePoolBusinessCell person={item.person} onEdit={editBusinessLines} />;
            },
            meta: { width: 260, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
        {
            id: 'module',
            header: '模块',
            cell: ({ row }) => {
                const item = row.original;
                if (item.kind !== 'person') return null;
                return <ResourcePoolTagCell person={item.person} kind="module" modules={modules} businessOptions={businesses} roles={roles} update={update} onEditBusiness={editBusinessLines} />;
            },
            meta: { width: 200, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
        {
            id: 'role',
            header: '角色',
            cell: ({ row }) => {
                const item = row.original;
                if (item.kind !== 'person') return null;
                return <ResourcePoolTagCell person={item.person} kind="role" modules={modules} businessOptions={businesses} roles={roles} update={update} onEditBusiness={editBusinessLines} />;
            },
            meta: { width: 180, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
        {
            id: 'owner',
            header: '是否 Owner',
            cell: ({ row }) => {
                const item = row.original;
                if (item.kind !== 'person') return null;
                return (
                    <ResourcePoolOwnerPicker
                        ariaLabel={`${item.person.name} Owner`}
                        businesses={item.person.businesses}
                        isOwner={item.person.isOwner}
                        onChange={(isOwner) => update(item.person, { isOwner })}
                    />
                );
            },
            meta: { minWidth: 120, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
    ], [businesses, editBusinessLines, modules, roles, toggleGroup, update]);

    const selectedBusinessLabels = useMemo(() => {
        const labels = new Map<string, string>();
        const walk = (items: CascaderOption[]) => items.forEach((item) => { labels.set(String(item.value), String(item.label)); if (item.children) walk(item.children); });
        walk(businessFilterOptions);
        return [...(noBusiness ? [NO_BUSINESS_FILTER_VALUE] : []), ...businessIds].map((id) => labels.get(id) ?? id);
    }, [businessFilterOptions, businessIds, noBusiness]);

    // 结构与需求管理一致：标题 → 工具栏（搜索、筛选、分组靠左；通讯录同步靠右）→ 表格。
    return <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`} data-testid="resource-pool-page">
        <div className={styles.surface}>
            <PageHeader title="资源池" showIcon={false} variant="management" className={styles.header} />
            <div className={`${styles.body} ${tableStyles.table}`}>
                <section className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden">
                    <div className="flex min-h-10 shrink-0 flex-wrap items-center justify-between gap-3">
                        <div className="flex min-w-0 flex-wrap items-center gap-1">
                            <SearchInput
                                iconVariant="management-list"
                                styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                                size="xs"
                                h={32}
                                aria-label="搜索姓名"
                                placeholder="搜索姓名"
                                value={name}
                                onChange={(event) => setName(event.target.value)}
                                onClear={() => setName('')}
                                className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                            />
                            <MultiCascaderSelect
                                options={businessFilterOptions}
                                value={noBusiness ? [NO_BUSINESS_FILTER_VALUE, ...businessIds] : businessIds}
                                onChange={(value: string[]) => {
                                    setNoBusiness(value.includes(NO_BUSINESS_FILTER_VALUE));
                                    setBusinessIds(value.filter((item) => item !== NO_BUSINESS_FILTER_VALUE));
                                }}
                                placeholder="全部业务线"
                                searchable
                                targetComponent={({ onClick, dropdownOpened }) => (
                                    <ManagementFilterTrigger
                                        icon={<IconSitemap size={14} stroke={2} />}
                                        ariaLabel="业务线筛选"
                                        placeholder="全部业务线"
                                        label={selectedBusinessLabels.length > 1 ? `${selectedBusinessLabels[0]} +${selectedBusinessLabels.length - 1}` : selectedBusinessLabels[0]}
                                        active={selectedBusinessLabels.length > 0}
                                        opened={dropdownOpened}
                                        onClick={onClick}
                                        onClear={() => {
                                            setNoBusiness(false);
                                            setBusinessIds([]);
                                        }}
                                    />
                                )}
                            />
                            <SearchSelect
                                aria-label="角色筛选"
                                data={roleFilterOptions}
                                value={noRole ? NO_ROLE_FILTER_VALUE : role}
                                withSearchBox
                                searchPlaceholder="搜索角色名或描述"
                                filter={(search, option) => {
                                    const value = typeof option === 'string' ? option : option.value;
                                    const label = typeof option === 'string' ? option : option.label ?? value;
                                    const roleOption = roleFilterOptionsByValue.get(value);
                                    return matchesResourcePoolOptionSearch(search, label, roleOption?.description);
                                }}
                                onChange={(value: string | null) => {
                                    if (value === NO_ROLE_FILTER_VALUE) {
                                        setRole('');
                                        setNoRole(true);
                                        return;
                                    }
                                    setRole(value ?? '');
                                    setNoRole(false);
                                }}
                                size="xs"
                                leftSection={<IconUsers size={14} stroke={2} aria-hidden />}
                                classNames={managementFilterSelectClassNames(Boolean(role) || noRole)}
                                className="!w-[160px] !shrink-0"
                                allowDeselect={false}
                            />
                            <ResourcePoolGroupingControls groupBy={groupBy} onChange={changeGroupBy} />
                        </div>
                        <ResourcePoolSyncAction lastSyncAt={latestSyncRunQuery.data?.completedAt} syncing={syncing} onSync={() => void sync()} />
                    </div>
                    <ResourcePoolTable data={tableRows} columns={columns} loading={peopleQuery.isPending} error={peopleQuery.isError && !peopleQuery.data} onRetry={() => void peopleQuery.refetch()} />
                </section>
            </div>
        </div>
        <AdminFormDialog
            open={Boolean(editPerson)}
            title="编辑业务线"
            width={480}
            submitText="保存"
            submitting={patch.isPending}
            onClose={() => setEditPerson(undefined)}
            onSubmit={() => {
                if (!editPerson) return;
                const businessIds = retainResourcePoolBusinessIdsHiddenFromOptions(
                    businessDraft,
                    cascader,
                    editPerson.businesses.map((business) => business.id),
                );
                void update(editPerson, { businessIds }).then((saved) => { if (saved) setEditPerson(undefined); });
            }}
        >
            <div className="flex flex-col gap-1 pb-2">
                <div className="text-[13px] leading-[1.3] text-[var(--color-text-text-primary)]">{editPerson ? `${editPerson.name} 的业务线` : '业务线'}</div>
                <MultiCascaderSelect options={cascader} value={businessDraft} onChange={(value) => setBusinessDraft(value)} placeholder="选择业务线" searchable captureEscape />
            </div>
        </AdminFormDialog>
    </div>;
}
