import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { ListNumberCell } from '@/components/advanced-entity/ListNumberCell';
import { ListBusinessLineCell } from '@/components/advanced-entity/ListBusinessLineCell';
import { isListBusinessColumn, mapListBusinessValues } from '@/components/advanced-entity/listBusinessValues';
import { RequirementPeopleCell } from '@/components/advanced-entity/RequirementPeopleCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import { RequirementRelationCell } from '@/components/advanced-entity/RequirementRelationCell';
import type { RequirementDisplayValue } from '@/components/advanced-entity/requirementMultiValueModel';
import { Tag } from '@/ui/Tag';
import { TaskStatusValue, TaskPriorityValue } from './TaskPropertyValues';
import { queryGroupsPlatform, searchQueryPlatform } from '@/api/queryPlatformApi';
import type { MissionData } from '@/api/taskMissionApi';
import type { EntityListConfig, EntityViewConfig } from '@/components/advanced-entity/advancedEntityTypes';
import { buildCapabilityDrivenSystemViews, mapQuerySchemaToColumns, mapQueryViewColumnValues, readSafeJsonPath, queryViewColumnMatches } from '@/components/advanced-entity/queryViewPageModel';
import { RequirementDocumentIcon } from '@/views/requirement-lifecycle/RequirementDocumentIcon';
import { buildQueryEntityGroupsRequest, buildQueryEntitySearchRequest, createQueryEntityViewStore, loadQueryEntityMetadata, resolveQueryUsers, searchQueryUsers, searchQueryViewCollaborators, type QueryEntityMetadata } from '../requirementManagementQueryAdapter';
import { missionToTask } from './missionTaskGateway';
import { TASK_TYPES, acceptanceResultLabel, type IndependentTask, type TaskContext } from './taskManagementModel';

const QUERY_ENTITY = 'mission';
export type TaskQueryRow = IndependentTask & { queryTimeValues?: Record<string, unknown>; queryBusinessValues?: Record<string, RequirementDisplayValue[]>; queryColumnValues?: Record<string, string> };

export async function loadTaskQueryConfig(context: TaskContext): Promise<EntityListConfig<TaskQueryRow>> {
    return createTaskQueryConfig(await loadQueryEntityMetadata(QUERY_ENTITY, context.spaceId), context);
}

export function createTaskQueryConfig(metadata: QueryEntityMetadata, context: TaskContext): EntityListConfig<TaskQueryRow> {
    const fields = metadata.fields;
    const fieldByKey = new Map(fields.map(field => [field.key, field]));
    const schemaColumns = mapQuerySchemaToColumns(metadata.schema);
    const normalizeConfig = (config: EntityViewConfig): EntityViewConfig => ({
        ...config,
        // Preserve links to the old built-in views while using schema-backed predicates.
        baseView: config.baseView === 'following' ? 'mine_watching' : config.baseView,
    });
    const legacyViewIds: Record<string, string> = { mine_created: 'created', mine_participated: 'participating', mine_watching: 'following' };
    const systemViews = buildCapabilityDrivenSystemViews([{
        id: 'all', entity: 'tasks', name: '全部', visibility: 'space', isSystem: true,
        config: { baseView: 'all', pageSize: 20, sort: fieldByKey.get('created_at')?.sortable ? [{ field: 'created_at', order: 'desc' }] : [] },
    }], fields, metadata.schema).map(view => ({ ...view, id: legacyViewIds[view.config.baseView ?? ''] ?? view.id }));
    const columns: EntityListConfig<TaskQueryRow>['columns'] = schemaColumns.map(column => ({
        key: column.key,
        label: column.label,
        defaultVisible: !['task_type', 'acceptance_result'].includes(column.key),
        width: column.key === 'title' ? 260 : 150,
        sortable: Boolean(fieldByKey.get(column.key)?.sortable),
        groupable: Boolean(fieldByKey.get(column.key)?.groupable),
        render: row => {
            const text = row.queryColumnValues?.[column.key] || '-';
            if (isListBusinessColumn(column)) return <ListBusinessLineCell label={column.label} values={row.queryBusinessValues?.[column.key]} />;
            if (queryViewColumnMatches(column, ['created_at', 'updated_at'])) return <RequirementListTimeCell enhanced includeTime value={queryViewColumnMatches(column, ['created_at']) ? row.createdAt : row.updatedAt} />;
            if (queryViewColumnMatches(column, ['planned_start_at', 'planned_end_at'])) return <RequirementListTimeCell enhanced value={row.queryTimeValues?.[column.key]} />;
            if (queryViewColumnMatches(column, ['iteration', 'iteration_id', 'space_id'])) return <RequirementRelationCell value={text} />;
            if (column.key === 'created_by' || column.key === 'assignee_user') {
                const creator = column.key === 'created_by';
                const id = creator ? row.creatorId : row.assigneeId;
                if (creator && row.taskType === 'acceptance' && !id) return <span>系统</span>;
                const name = (creator ? row.creatorName : row.assigneeName) || (text !== id && text !== '-' ? text : '未知用户');
                const avatarUrl = creator ? row.creatorAvatarUrl : row.assigneeAvatarUrl;
                return <RequirementPeopleCell items={id ? [{ id, name, avatarUrl }] : []} roleKey={creator ? "创建人" : "经办人"} detailLabel="查看任务详情" />;
            }
            if (row.taskType === 'acceptance' && column.key === 'planned_start_at') return <span>{row.startDate || '-'}</span>;
            if (row.taskType === 'acceptance' && column.key === 'planned_end_at') return <span>{row.endDate || '-'}</span>;
            if (column.key === 'task_type') return <Tag variant="status" tone="muted">{TASK_TYPES[row.taskType ?? 'normal']}</Tag>;
            if (column.key === 'acceptance_result') return <span>{acceptanceResultLabel(row)}</span>;
            if (column.key === 'status') return <TaskStatusValue value={row.status} />;
            if (column.key === 'priority') return <TaskPriorityValue value={row.priority} />;
            if (column.key === 'title') return <ListTitleCell title={text} entityLabel="任务"
                href={`/project-space/tasks?spaceId=${encodeURIComponent(context.spaceId)}&independentTask=${encodeURIComponent(row.id)}`}
                icon={<RequirementDocumentIcon />} />;
            if (queryViewColumnMatches(column, ['mission_no'])) return <ListNumberCell value={text === '-' ? undefined : text} entityLabel="任务" />;
            return <span className="block min-w-0 truncate" title={text}>{text}</span>;
        },
    }));
    // Keep the fallback only for older schemas without an estimate column.
    if (!schemaColumns.some(column => queryViewColumnMatches(column, ['estimate', 'estimate_days']))) {
        columns.push({ key: 'estimate', label: '预估工时（人天）', width: 130, sortable: false, groupable: false, render: row => row.estimate ?? '--' });
    }
    return {
        entity: 'tasks', title: '任务管理', rowKey: 'id', defaultViewId: 'all', searchPlaceholder: '搜索任务名称或编号',
        fields, columns, systemViews,
        views: createQueryEntityViewStore(QUERY_ENTITY, 'tasks', fields, metadata.collaboratorOptions),
        filterUserSearch: searchQueryUsers,
        filterUserResolve: resolveQueryUsers,
        loadFilterOptions: metadata.loadFieldOptions,
        viewCollaboratorOptions: metadata.collaboratorOptions,
        viewCollaboratorSearch: searchQueryViewCollaborators,
        groupingConfigurable: true, coloringConfigurable: false, showSavedViewsInList: false,
        persistTemporaryFilters: true, columnWidthStorageVersion: 'mission-query-v1',
        query: async request => {
            const built = buildQueryEntitySearchRequest(QUERY_ENTITY, { ...request, config: normalizeConfig(request.config) }, fields, { keywordFieldCandidates: ['title'], keywordLabel: '任务名称或编号' });
            if (built.unsupportedBaseView) return { list: [], total: 0, page: request.page ?? 1, pageSize: request.pageSize, warnings: built.warnings };
            const response = await searchQueryPlatform(built.request);
            return {
                list: response.items.map(item => ({
                    ...missionToTask({ ...item, spaceId: item.spaceId || context.spaceId } as MissionData, context),
                    queryTimeValues: Object.fromEntries(schemaColumns.filter(column => queryViewColumnMatches(column, ['planned_start_at', 'planned_end_at'])).map(column => [column.key, readSafeJsonPath(item, column.jsonPath)])),
                    queryColumnValues: mapQueryViewColumnValues(item, schemaColumns, response.dicts),
                    queryBusinessValues: mapListBusinessValues(item, schemaColumns, response.dicts),
                })),
                ...response.pagination,
                page: response.pagination.page ?? request.page ?? 1,
                appliedConfig: request.config,
                warnings: built.warnings,
            };
        },
        queryGroups: async request => {
            const built = buildQueryEntityGroupsRequest(QUERY_ENTITY, { ...request, config: normalizeConfig(request.config) }, fields);
            if (built.unsupportedBaseView) return { groups: [], warnings: built.warnings };
            const response = await queryGroupsPlatform(built.request);
            return { groups: response.groups, dicts: response.dicts, warnings: built.warnings };
        },
        getDetailPath: row => `/project-space/tasks?spaceId=${encodeURIComponent(context.spaceId)}&independentTask=${encodeURIComponent(row.id)}`,
    };
}
