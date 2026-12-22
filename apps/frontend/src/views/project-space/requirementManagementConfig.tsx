import { REQUIREMENT_DEFAULT_VISIBLE_COLUMN_KEYS } from '@/components/advanced-entity/queryListColumnDefaults';
import type { ReactNode } from 'react';
import { Tag } from '@/ui/Tag';
import { EntityStatusDuration } from '@/components/advanced-entity/EntityStatusDuration';
import { RequirementRelationCell } from '@/components/advanced-entity/RequirementRelationCell';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { REQUIREMENT_MULTI_VALUE_FIELDS } from '@/components/advanced-entity/requirementMultiValueModel';
import { requirementTimeKind } from '@/components/advanced-entity/requirementListPresentation';
import { IconFlag, IconClipboardCheck } from '@/ui/icons';
import { RequirementDocumentIcon } from '@/views/requirement-lifecycle/RequirementDocumentIcon';
import type { EntityFieldDef, EntityListConfig } from '@/components/advanced-entity/advancedEntityTypes';
import {
    RequirementScheduleCell,
    RequirementScheduleHeader,
} from '@/components/advanced-entity/RequirementScheduleCell';
import {
    buildCapabilityDrivenSystemViews,
    isRequirementScheduleColumn,
    mapQuerySchemaToColumns,
    queryViewColumnMatches,
    readMappedQueryViewColumn,
    type QueryViewSchemaColumn,
} from '@/components/advanced-entity/queryViewPageModel';
import {
    getRequirementTableRoleUsers,
    type RequirementTableRoleUser,
} from '@/views/dashboard/requirementTableConfig';
import { PRIORITY_MAP, REQUIREMENT_STATUS_MAP } from '@/views/requirement-lifecycle/constants';
import { RequirementBusinessLineCell, RequirementListPeopleCell, RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import { ListPeopleCell } from '@/components/advanced-entity/ListPeopleCell';
import { RequirementNumberCell } from '@/components/advanced-entity/RequirementNumberCell';
import { RequirementStatusValue, RequirementPriorityValue } from '@/views/requirement-lifecycle/RequirementFieldValue';
import { resolveRequirementNodeStatusMeta } from '@/components/advanced-entity/entityListTagModel';
import { RequirementSummaryCell } from '@/components/advanced-entity/RequirementSummaryCell';
import { REQUIREMENT_ALL_VIEW_ID } from './requirementManagementLegacyAdapter';
import {
    createRequirementManagementQueryAdapter,
    createRequirementManagementGroupsAdapter,
    createRequirementViewStore,
    requirementViewStore,
    resolveQueryUsers,
    searchQueryUsers,
    searchQueryViewCollaborators,
    type RequirementManagementMetadata,
} from './requirementManagementQueryAdapter';
import type { RequirementManagementRow } from './requirementManagementTypes';

const STATUS_OPTIONS = [
    { value: 'in_progress', label: '进行中' },
    { value: 'completed', label: '已完成' },
    { value: 'terminated', label: '已终止' },
];

const PRIORITY_OPTIONS = [
    { value: 'P0', label: 'P0' },
    { value: 'P1', label: 'P1' },
    { value: 'P2', label: 'P2' },
    { value: 'P3', label: 'P3' },
];

export { requirementViewStore };

const FALLBACK_FIELDS: EntityFieldDef[] = [
    { key: 'title', label: '需求名称', type: 'text', operators: ['contains', 'eq', 'neq'], sortable: true },
    { key: 'status', label: '状态', type: 'enum', operators: ['eq', 'neq', 'in'], options: STATUS_OPTIONS, sortable: true, groupable: true, colorable: true },
    { key: 'priority', label: '优先级', type: 'enum', operators: ['eq', 'neq', 'in'], options: PRIORITY_OPTIONS, sortable: true, groupable: true, colorable: true },
    { key: 'user', label: '参与人', type: 'user', operators: ['eq', 'in', 'notIn'] },
    { key: 'created_at', label: '创建时间', type: 'date', operators: ['eq', 'between', 'gte', 'lte'], sortable: true, groupable: true },
    { key: 'due_at', label: '截止时间', type: 'date', operators: ['eq', 'between', 'gte', 'lte'], sortable: true },
    { key: 'project', label: '所属项目', type: 'relation', operators: ['eq', 'neq', 'in'], sortable: true, groupable: true },
];

export function createRequirementManagementConfig(
    metadata?: RequirementManagementMetadata,
): EntityListConfig<RequirementManagementRow> {
    const fields = normalizeRequirementManagementFields(
        metadata?.fields.length ? metadata.fields : FALLBACK_FIELDS,
    );
    const views = metadata
        ? createRequirementViewStore(fields, metadata.collaboratorOptions)
        : requirementViewStore;
    const schemaColumns = metadata ? mapQuerySchemaToColumns(metadata.schema) : [];
    const queryRequirementManagement = createRequirementManagementQueryAdapter(
        fields,
        undefined,
        schemaColumns,
    );
    const queryRequirementGroups = createRequirementManagementGroupsAdapter(fields);
    const systemViews = buildCapabilityDrivenSystemViews([{
        id: REQUIREMENT_ALL_VIEW_ID,
        entity: 'requirements',
        name: '全部',
        visibility: 'space',
        isSystem: true,
        editable: false,
        config: {
            baseView: 'all',
            sort: [{ field: 'created_at', order: 'desc' }],
        },
    }], fields, metadata?.schema);

    return {
        entity: 'requirements',
        title: '需求管理',
        rowKey: 'id',
        defaultViewId: REQUIREMENT_ALL_VIEW_ID,
        fields,
        columns: createRequirementListColumns(schemaColumns, Boolean(metadata)).map(column => ({
            ...column,
            dataType: metadata?.schema.fieldGroups.flatMap(group => group.fields ?? [])
                .find(field => field.key === column.key)?.dataType,
        })),
        systemViews,
        views,
        viewCollaboratorOptions: metadata?.collaboratorOptions,
        viewCollaboratorSearch: searchQueryViewCollaborators,
        filterUserSearch: searchQueryUsers,
        filterUserResolve: resolveQueryUsers,
        loadFilterOptions: metadata?.loadFieldOptions,
        viewNavigationConfigurable: true,
        groupingConfigurable: true,
        coloringConfigurable: false,
        showSavedViewsInList: false,
        savedViewsReplaceSystemViews: false,
        persistTemporaryFilters: true,
        columnVisibilityMigration: {
            version: 'REQ-8254-complexity-v1',
            visible: ['info_review_complexity'],
        },
        columnWidthStorageVersion: 'renewal-v1',
        query: queryRequirementManagement,
        queryGroups: queryRequirementGroups,
        getDetailPath: (row, context) => {
            const returnTo = `${context.locationPath}${context.locationSearch}`;
            const params = new URLSearchParams({ returnTo });
            const requirementPath = row.requirementNo
                ? `/project-space/requirements/${row.id}/${row.requirementNo}`
                : `/project-space/requirements/${row.id}`;
            return `${requirementPath}?${params.toString()}`;
        },
    };
}

export type RequirementListColumnOption = {
    key: string;
    label: string;
    width: number;
    minWidth?: number;
};

export function getRequirementListColumnOptions(
    metadata?: RequirementManagementMetadata,
): { columns: RequirementListColumnOption[]; defaultVisibleKeys: string[] } {
    const schemaColumns = metadata ? mapQuerySchemaToColumns(metadata.schema) : [];
    const model = buildRequirementListColumnModel(schemaColumns, Boolean(metadata));
    return {
        columns: model.columns.map((column) => ({
            key: column.key,
            label: column.label,
            width: typeof column.width === 'number' ? column.width : 180,
            minWidth: column.minWidth,
        })),
        defaultVisibleKeys: model.defaultVisibleKeys,
    };
}

function buildRequirementListColumnModel(
    schemaColumns: QueryViewSchemaColumn[],
    schemaBacked: boolean,
): {
    columns: EntityListConfig<RequirementManagementRow>['columns'];
    defaultVisibleKeys: string[];
} {
    const legacyColumns: EntityListConfig<RequirementManagementRow>['columns'] = [
            {
                key: 'requirement_no',
                label: '需求编号',
                width: 140,
                minWidth: 110,
                maxWidth: 240,
                defaultVisible: false,
                render: (row) => <RequirementNumberCell value={row.requirementNo} />,
            },
            {
                key: 'title',
                label: '需求名称',
                width: 290,
                minWidth: 220,
                maxWidth: 640,
                fixed: 'left',
                render: (row) => (
                    <span
                        className="flex min-w-0 items-center gap-2 font-normal text-[var(--color-text-text-primary,var(--app-text))]"
                        title={row.title}
                    >
                        <RequirementDocumentIcon className="shrink-0 text-[var(--color-text-text-secondary)]" />
                        <span className="min-w-0 truncate">{row.title}</span>
                    </span>
                ),
            },
            {
                key: 'projectName',
                sortField: 'project',
                label: '所属项目',
                width: 280,
                minWidth: 120,
                render: (row) => <RequirementRelationCell value={row.projectName} projectId={row.projectId} project />,
            },
            {
                key: 'statusText',
                label: '需求状态',
                width: 240,
                minWidth: 180,
                render: renderRequirementNodeStatus,
            },
            {
                key: 'status',
                label: '状态',
                width: 220,
                minWidth: 180,
                defaultVisible: false,
                render: renderRequirementLifecycleStatus,
            },
            {
                key: 'priority',
                label: '优先级',
                width: 155,
                minWidth: 82,
                render: renderRequirementPriority,
            },
            {
                key: 'PM',
                label: 'PMO',
                width: 245,
                minWidth: 96,
                render: (row) => renderRequirementMembers(row, 'PM'),
            },
            {
                key: 'PD',
                label: 'PD',
                width: 240,
                minWidth: 96,
                render: (row) => renderRequirementMembers(row, 'PD'),
            },
            {
                key: 'nodeSchedules',
                label: '需求排期',
                header: <RequirementScheduleHeader />,
                width: 560,
                minWidth: 560,
                maxWidth: 960,
                defaultVisible: false,
                render: (row) => <RequirementScheduleCell schedules={row.nodeSchedules ?? []} />,
            },
            {
                key: 'DEV',
                label: 'Dev',
                width: 180,
                minWidth: 96,
                defaultVisible: false,
                render: (row) => renderRequirementMembers(row, 'DEV'),
            },
            {
                key: 'QC',
                label: 'QC',
                width: 140,
                minWidth: 96,
                defaultVisible: false,
                render: (row) => renderRequirementMembers(row, 'QC'),
            },
            {
                key: 'createdAt',
                sortField: 'created_at',
                label: '创建时间',
                width: 180,
                minWidth: 170,
                maxWidth: 320,
                defaultVisible: false,
                render: (row) => <RequirementListTimeCell value={row.createdAt} includeTime enhanced />,
            },
            {
                key: 'updatedAt',
                sortField: 'updated_at',
                label: '更新时间',
                width: 180,
                minWidth: 170,
                maxWidth: 320,
                render: (row) => <RequirementListTimeCell value={row.updatedAt} includeTime enhanced />,
            },
            {
                key: 'businessIds',
                label: '协作业务线',
                width: 200,
                minWidth: 120,
                defaultVisible: false,
                render: (row) => {
                    const fromQuery = row.queryColumnValues?.['collaborator_business'];
                    const value = fromQuery && fromQuery !== '-' ? fromQuery : row.businessIds?.join('、') || '-';
                    return <RequirementBusinessLineCell value={value} />;
                },
            },
            {
                key: 'summary',
                label: '摘要',
                width: 280,
                minWidth: 180,
                defaultVisible: false,
                render: (row) => (
                    <RequirementSummaryCell
                        value={row.summary || ''}
                        rowId={row.id}
                    />
                ),
            },
    ];
    if (!schemaBacked) {
        return {
            columns: legacyColumns,
            defaultVisibleKeys: [...REQUIREMENT_DEFAULT_VISIBLE_COLUMN_KEYS],
        };
    }

    const legacyByKey = new Map(legacyColumns.map((column) => [column.key, column]));
    const orderedSchemaColumns = orderRequirementSchemaColumns(schemaColumns);
    const summaryColumn = orderedSchemaColumns.find((column) => column.key === 'summary' && column.editable);
    const displaySchemaColumns = summaryColumn
        ? [...orderedSchemaColumns.filter((column) => column !== summaryColumn), summaryColumn]
        : orderedSchemaColumns;
    const mappedColumns = displaySchemaColumns.map((column) => {
        const legacyKey = resolveRequirementLegacyColumnKey(column);
        const legacyColumn = legacyKey ? legacyByKey.get(legacyKey) : undefined;
        const timeKind = requirementTimeKind(column.key);
        const timeWidth = timeKind === 'timestamp'
            ? { width: 180, minWidth: 170, maxWidth: 320 }
            : timeKind === 'date' ? { width: 160, minWidth: 140, maxWidth: 280 } : undefined;
        return {
            ...legacyColumn,
            key: column.key,
            sortField: column.key,
            label: legacyColumn?.label ?? column.label,
            header: isRequirementScheduleColumn(column)
                ? <RequirementScheduleHeader title={column.label} />
                : legacyColumn?.header,
            width: timeWidth?.width ?? legacyColumn?.width ?? 180,
            minWidth: timeWidth?.minWidth ?? legacyColumn?.minWidth ?? 100,
            maxWidth: timeWidth?.maxWidth ?? legacyColumn?.maxWidth ?? 480,
            defaultVisible: column.key === 'info_review_complexity' || column.key === 'workflow_template' ? true : legacyColumn ? legacyColumn.defaultVisible : false,
            render: column.key === 'workflow_template'
                ? (row: RequirementManagementRow) => {
                    const label = readMappedQueryViewColumn(row, column.key);
                    return label === '分站需求' ? <Tag variant="category" tone="amber">{label}</Tag> : label;
                }
                : column.key === 'watcher'
                ? (row: RequirementManagementRow) => <ListPeopleCell roleKey={column.label} items={row.queryPeopleValues?.watcher ?? []} />
                : ['ui', 'actual_proposer', 'requirement_creator'].includes(column.key)
                ? (row: RequirementManagementRow) => <RequirementListPeopleCell enhanced roleLabel={column.key === 'ui' ? 'UI' : column.key} items={row.queryPeopleValues?.[column.key] ?? []} />
                : requirementTimeKind(column.key)
                ? (row: RequirementManagementRow) => <RequirementListTimeCell enhanced includeTime={requirementTimeKind(column.key) === 'timestamp'} value={row.queryTimeValues?.[column.key] ?? (column.key === 'created_at' ? row.createdAt : column.key === 'updated_at' ? row.updatedAt : undefined)} />
                : REQUIREMENT_MULTI_VALUE_FIELDS.some(key => key === column.key)
                ? (row: RequirementManagementRow) => <RequirementMultiValueCell values={row.queryMultiValues?.[column.key] ?? []} label={column.label} tone={column.key === 'info_review_sites' ? 'endpoint' : column.key === 'tags' ? 'space' : 'neutral'} />
                : ['iteration', 'space_id'].includes(column.key)
                ? (row: RequirementManagementRow) => <RequirementRelationCell value={readMappedQueryViewColumn(row, column.key)} />
                : legacyColumn?.render ?? (column.key === 'summary' && column.editable
                ? (row) => (
                    <RequirementSummaryCell
                        value={row.summary || ''}
                        rowId={row.id}
                    />
                )
                : (row) => (
                    <span
                        className="block min-w-0 truncate text-[13px] text-[var(--color-text-text-primary)]"
                        title={readMappedQueryViewColumn(row, column.key)}
                    >
                        {readMappedQueryViewColumn(row, column.key)}
                    </span>
                )),
        };
    });
    const mappedByLegacyKey = new Map<string, (typeof mappedColumns)[number]>();
    orderRequirementSchemaColumns(schemaColumns).forEach((column, index) => {
        const legacyKey = resolveRequirementLegacyColumnKey(column);
        if (legacyKey && !mappedByLegacyKey.has(legacyKey)) {
            mappedByLegacyKey.set(legacyKey, mappedColumns[index]);
        }
    });
    const defaultColumns = REQUIREMENT_DEFAULT_VISIBLE_COLUMN_KEYS.flatMap((key) => {
        // Schema 是列展示能力的唯一来源，不能把 columnable=false 的旧字段重新注入列表。
        const column = mappedByLegacyKey.get(key);
        return column ? [column] : [];
    });
    const complexityColumn = mappedColumns.find((column) => column.key === 'info_review_complexity');
    if (complexityColumn) {
        const priorityIndex = defaultColumns.findIndex((column) => column.key === 'priority');
        defaultColumns.splice(priorityIndex + 1, 0, complexityColumn);
    }
    const defaultColumnKeys = new Set(defaultColumns.map((column) => column.key));
    return {
        columns: [
            ...defaultColumns,
            ...mappedColumns.filter((column) => !defaultColumnKeys.has(column.key)),
        ],
        defaultVisibleKeys: defaultColumns.map((column) => column.key),
    };
}

function createRequirementListColumns(
    schemaColumns: QueryViewSchemaColumn[],
    schemaBacked: boolean,
): EntityListConfig<RequirementManagementRow>['columns'] {
    return buildRequirementListColumnModel(schemaColumns, schemaBacked).columns;
}

/** 视图详情复用需求管理的列渲染，同一需求字段在两处展示与交互一致。 */
export function createRequirementListCellRenderers(schemaColumns: QueryViewSchemaColumn[]) {
    const renderers = new Map<string, (row: RequirementManagementRow) => ReactNode>();
    createRequirementListColumns(schemaColumns, true).forEach((column) => {
        if (column.render) renderers.set(column.key, (row) => column.render!(row));
    });
    return renderers;
}

const REQUIREMENT_COLUMN_ORDER = [
    'title',
    'requirement_no',
    'statusText',
    'priority',
    'projectName',
    'PD',
    'PM',
    'createdAt',
    'updatedAt',
    'status',
    'nodeSchedules',
    'DEV',
    'QC',
    'businessIds',
] as const;



function normalizeRequirementManagementFields(fields: EntityFieldDef[]): EntityFieldDef[] {
    return fields.map((field) => {
        if (field.key === 'priority') {
            return { ...field, filterIcon: <IconFlag size={14} stroke={1.5} />, renderFilterOption: (option) => (
                <RequirementPriorityValue priority={normalizePriority(option.value)} label={option.label} />
            ) };
        }
        if (['status', 'current_visible_node', 'status_text', 'statusText'].includes(field.key)) {
            return { ...field, label: field.key === 'status' ? '状态' : field.label,
                filterIcon: <IconClipboardCheck size={14} stroke={1.5} />,
                renderFilterOption: (option) => {
                    return <RequirementStatusValue status={option.value} label={option.label} />;
                },
            };
        }
        return field;
    });
}

function orderRequirementSchemaColumns(columns: QueryViewSchemaColumn[]) {
    const orderByKey = new Map<string, number>(REQUIREMENT_COLUMN_ORDER.map((key, index) => [key, index]));
    return columns
        .map((column, index) => ({ column, index, legacyKey: resolveRequirementLegacyColumnKey(column) }))
        .sort((left, right) => {
            const leftOrder = left.legacyKey ? orderByKey.get(left.legacyKey) : undefined;
            const rightOrder = right.legacyKey ? orderByKey.get(right.legacyKey) : undefined;
            if (leftOrder === undefined && rightOrder === undefined) return left.index - right.index;
            if (leftOrder === undefined) return 1;
            if (rightOrder === undefined) return -1;
            return leftOrder - rightOrder;
        })
        .map(({ column }) => column);
}

function resolveRequirementLegacyColumnKey(column: QueryViewSchemaColumn) {
    if (isRequirementScheduleColumn(column)) return 'nodeSchedules';
    const candidates: Array<[string, string[]]> = [
        ['requirement_no', ['requirement_no', 'requirementNo']],
        ['title', ['title', 'name', 'requirement_title']],
        ['projectName', ['project', 'project_name', 'projectName']],
        ['statusText', ['current_visible_node', 'status_text', 'statusText']],
        ['status', ['status', 'requirement_status']],
        ['workflow_template', ['workflow_template']],
        ['priority', ['priority']],
        ['PM', ['pmo', 'pm']],
        ['PD', ['pd']],
        ['DEV', ['dev']],
        ['QC', ['qc']],
        ['createdAt', ['created_at', 'createdAt']],
        ['updatedAt', ['updated_at', 'updatedAt']],
        ['businessIds', ['collaborator_business', 'collaboration_business', 'businessIds']],
    ];
    return candidates.find(([, aliases]) => queryViewColumnMatches(column, aliases))?.[0];
}

function renderRequirementNodeStatus(row: RequirementManagementRow) {
    const meta = resolveRequirementNodeStatusMeta(row.status, row.statusText);
    return <EntityStatusDuration entity={row} kind="requirement" status={row.status}><RequirementStatusValue status={row.status} label={meta.label} /></EntityStatusDuration>;
}

function renderRequirementLifecycleStatus(row: RequirementManagementRow) {
    const status = row.status === 'completed'
        ? REQUIREMENT_STATUS_MAP.completed
        : row.status === 'terminated'
            ? REQUIREMENT_STATUS_MAP.terminated
            : REQUIREMENT_STATUS_MAP.in_progress;

    return <EntityStatusDuration entity={row} kind="requirement" status={row.status}><RequirementStatusValue status={row.status} label={status.label} /></EntityStatusDuration>;
}

function normalizePriority(value: string): RequirementManagementRow['priority'] {
    const normalized = String(value ?? 'P3').toUpperCase();
    return normalized === 'P0' || normalized === 'P1' || normalized === 'P2' || normalized === 'P3' ? normalized : 'P3';
}

function renderRequirementPriority(row: RequirementManagementRow) {
    const priority = normalizePriority(row.priority);
    return <RequirementPriorityValue priority={priority} label={PRIORITY_MAP[priority].label} />;
}

function renderRequirementMembers(
    row: RequirementManagementRow,
    roleKey: 'PM' | 'PD' | 'DEV' | 'QC',
) {
    const memberUsers = getRequirementTableRoleUsers(row.members, roleKey);
    const fallbackNames = row[roleKey]
        .split('、')
        .map((name) => name.trim())
        .filter((name) => name && name !== '-');
    const users: RequirementTableRoleUser[] = memberUsers.length > 0
        ? memberUsers
        : fallbackNames.map((name) => ({ name }));
    return <RequirementListPeopleCell enhanced roleLabel={roleKey} items={users.map((user, index) => ({
        id: `${roleKey}-${user.name}-${index}`,
        name: user.name,
        avatarUrl: user.avatarUrl,
    }))} />;
}
