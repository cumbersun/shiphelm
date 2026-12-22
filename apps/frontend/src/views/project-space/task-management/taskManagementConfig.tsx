import { ListBusinessLineCell } from '@/components/advanced-entity/ListBusinessLineCell';
import { RequirementPeopleCell } from '@/components/advanced-entity/RequirementPeopleCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import { RequirementRelationCell } from '@/components/advanced-entity/RequirementRelationCell';
import { TaskStatusValue, TaskPriorityValue } from './TaskPropertyValues';
import type { EntityListConfig, EntityQueryGroup, EntityView, EntityViewConfig } from '@/components/advanced-entity/advancedEntityTypes';
import { AvatarStack } from '@/ui/AvatarStack';
import { TASK_STATUS_OPTIONS, TASK_TYPES, ACCEPTANCE_RESULTS, acceptanceResultLabel, queryTasks, type IndependentTask, type TaskContext, type TaskOptions } from './taskManagementModel';
import type { TaskGateway } from './taskManagementGateway';
import { resolveBusinessLineOptionSelection } from '@/api/parentBusinessApi';
export function createTaskManagementConfig(gateway: TaskGateway, context: TaskContext, options: TaskOptions): EntityListConfig<IndependentTask> {
    const labels: Record<string, string> = { title: '任务名称', taskType:'任务类型',acceptanceResult:'验收结果',status: '状态', priority: '优先级', businessLineId: '主导业务线', iterationId: '所属迭代', assigneeId: '经办人', estimate: '预估工时（人天）', schedule: '排期', creatorId: '创建人', createdAt: '创建时间' };
    const dictionaries = { taskType:Object.entries(TASK_TYPES).map(([value,label])=>({value,label})), acceptanceResult:Object.entries(ACCEPTANCE_RESULTS).map(([value,label])=>({value,label})),status: Object.entries(TASK_STATUS_OPTIONS).map(([value, label]) => ({ value, label })), priority: ['P0', 'P1', 'P2', 'P3'].map(value => ({ value, label: value })), businessLineId: options.businessLines, iterationId: options.iterations, assigneeId: options.users, creatorId: options.users };
    const label = (key: string, value: unknown) => key === 'businessLineId'
        ? resolveBusinessLineOptionSelection(options.businessLines, String(value ?? ''))?.label ?? String(value ?? '--')
        : dictionaries[key as keyof typeof dictionaries]?.find(option => option.value === value)?.label ?? String(value ?? '--');
    const renderPerson = (row: IndependentTask, key: 'creatorId' | 'assigneeId') => {
        const id = row[key];
        if (key === 'creatorId' && row.taskType === 'acceptance' && !id) return <AvatarStack className="align-middle" items={[{ id: 'codrive-system', name: 'Codrive', avatarUrl: '/logo-favicon.png' }]} size={20} overlap />;
        const user = options.users.find(option => option.value === id);
        const name = (key === 'creatorId' ? row.creatorName : row.assigneeName) || user?.label || '未知用户';
        const avatarUrl = (key === 'creatorId' ? row.creatorAvatarUrl : row.assigneeAvatarUrl) || user?.avatarUrl;
        return <RequirementPeopleCell items={id ? [{ id, name, avatarUrl }] : []} roleKey={key === "creatorId" ? "创建人" : "经办人"} detailLabel="查看任务详情" />;
    };
    const system = (id: string, name: string, config: EntityViewConfig): EntityView => ({ id, name, entity: 'tasks', visibility: 'private', isSystem: true, config });
    const baseColumns = Object.keys(labels);
    const base: EntityViewConfig = { columns: { visible: baseColumns.filter(key => !['taskType', 'acceptanceResult'].includes(key)), order: baseColumns, widths: {} }, pageSize: 20 };
    const fieldValue = (row: IndependentTask, key: string) => key === 'taskType' ? row.taskType ?? 'normal' : key === 'acceptanceResult' && row.taskType === 'acceptance' ? row.acceptance?.result ?? row.acceptanceResult ?? 'unselected' : row[key as keyof IndependentTask] ?? null;
    const query = async (config: EntityViewConfig) => queryTasks(await gateway.list(context), context, config);
    return {
        entity: 'tasks', title: '任务管理', allowSaveSystemViews: true, searchPlaceholder: '搜索任务名称', rowKey: 'id', defaultViewId: 'all',
        systemViews: [system('all', '全部', { ...base, baseView: 'all' }), system('created', '我创建的', { ...base, baseView: 'created' }), system('participating', '我参与的', { ...base, baseView: 'participating' }), system('following', '我关注的', { ...base, baseView: 'following' })],
        fields: Object.entries(labels).filter(([key]) => key !== 'schedule').map(([key, name]) => ({ key, label: name, type: key === 'createdAt' ? 'date' : key === 'estimate' ? 'number' : key === 'title' ? 'text' : 'enum', operators: key === 'title' ? ['contains', 'eq'] : key === 'createdAt' || key === 'estimate' ? ['between', 'gte', 'lte', 'empty'] : ['in', 'eq', 'neq', 'empty'], options: dictionaries[key as keyof typeof dictionaries], sortable: true, groupable: key in dictionaries })),
        columns: Object.entries(labels).map(([key, name]) => ({ key, label: name, defaultVisible: !['taskType', 'acceptanceResult'].includes(key), width: key === 'title' ? 260 : key === 'schedule' ? 210 : 130, sortable: key !== 'schedule', groupable: key in dictionaries, render: row => key === 'acceptanceResult' ? acceptanceResultLabel(row) : key === 'taskType' ? TASK_TYPES[row.taskType ?? 'normal'] : key === 'creatorId' || key === 'assigneeId' ? renderPerson(row, key) : key === 'status' ? <TaskStatusValue value={row.status} /> : key === 'priority' ? <TaskPriorityValue value={row.priority} /> : key === 'schedule' ? row.startDate ? `${row.startDate} — ${row.endDate}` : '未排期' : key === 'businessLineId' ? <ListBusinessLineCell label={name} values={row.businessLineId ? [{ id: row.businessLineId, label: label(key, row.businessLineId) }] : []} /> : key === 'iterationId' ? <RequirementRelationCell value={row.iterationId ? label(key, row.iterationId) : '-'} /> : key === 'createdAt' ? <RequirementListTimeCell enhanced includeTime value={row.createdAt} /> : label(key, row[key as keyof IndependentTask]) })),
        groupingConfigurable: true, coloringConfigurable: false, showSavedViewsInList: true,
        viewCollaboratorOptions: options.users,
        views: {
            fetch: () => gateway.views(context),
            create: payload => gateway.saveView(context, { ...payload, id: crypto.randomUUID(), entity: 'tasks', spaceId: context.spaceId, ownerUserId: context.userId }),
            update: async (id, payload) => { const view = (await gateway.views(context)).find(item => item.id === id); if (!view) throw new Error('视图不存在'); return gateway.saveView(context, { ...view, ...payload, spaceId: context.spaceId }); },
            delete: id => gateway.removeView(context, id),
        },
        query: async request => {
            let rows = await query(request.config);
            for (const segment of request.groupPath ?? []) rows = rows.filter(row => fieldValue(row, segment.key) === segment.value);
            const page = request.page ?? 1;
            const offset = request.cursor && /^\d+$/.test(request.cursor) ? Number(request.cursor) : (page - 1) * request.pageSize;
            const hasMore = offset + request.pageSize < rows.length;
            return { list: rows.slice(offset, offset + request.pageSize), total: rows.length, page, pageSize: request.pageSize, hasMore, nextCursor: hasMore ? String(offset + request.pageSize) : undefined };
        },
        queryGroups: async request => {
            const rows = await query(request.config);
            function group(items: IndependentTask[], level: number): EntityQueryGroup[] {
                const key = request.config.groupBy?.[level]; if (!key) return [];
                const values = [...new Set(items.map(row => fieldValue(row,key)))];
                return values.map(value => { const selected = items.filter(row => fieldValue(row,key) === value); return { key, value, count: selected.length, children: group(selected, level + 1) }; });
            }
            return { groups: group(rows, 0), dicts: Object.fromEntries(Object.entries(dictionaries).map(([key, values]) => [key, Object.fromEntries(values.map(option => [option.value, option.label]))])) };
        },
        getDetailPath: row => `/project-space/tasks?spaceId=${encodeURIComponent(context.spaceId)}&independentTask=${encodeURIComponent(row.id)}`,
    };
}
