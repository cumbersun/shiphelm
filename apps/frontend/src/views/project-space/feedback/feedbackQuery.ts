import { queryGroupsPlatform, searchQueryPlatform } from '@/api/queryPlatformApi';
import type { QueryPlatformFilterNode } from '@/api/queryPlatformApi';
import type { EntityFieldDef, EntityGroupsRequest, EntityQueryRequest } from '@/components/advanced-entity/advancedEntityTypes';
import { mapQueryViewColumnValues, type QueryViewSchemaColumn } from '@/components/advanced-entity/queryViewPageModel';
import { buildQueryEntityGroupsRequest, buildQueryEntitySearchRequest } from '../requirementManagementQueryAdapter';

export const FEEDBACK_STATES = [
    { value: 'terminated', label: '已终止' },
    { value: 'pending_acceptance', label: '待受理' },
    { value: 'processing', label: '受理中' },
    { value: 'pending_confirmation', label: '确认中' },
    { value: 'pending_review', label: '审核中' },
    { value: 'suspended', label: '已挂起' },
    { value: 'closed', label: '已关闭' },
] as const;
export type FeedbackListState = typeof FEEDBACK_STATES[number]['value'];
export type FeedbackStateTab = FeedbackListState | 'all';
export type FeedbackRow = Record<string, unknown> & { id: string; queryColumnValues: Record<string, string> };
type FeedbackQueryContext = EntityGroupsRequest & { fields: EntityFieldDef[]; state?: FeedbackStateTab };

function withStateFilter<T extends { filter: QueryPlatformFilterNode }>(request: T, state: FeedbackStateTab | undefined, fields: EntityFieldDef[]): T {
    if (!state || state === 'all') return request;
    if (!FEEDBACK_STATES.some((item) => item.value === state) || !fields.some((field) => field.key === 'list_state' && field.operators.includes('eq'))) {
        throw new Error('当前 Schema 不支持该反馈状态');
    }
    return { ...request, filter: { logic: 'and', children: [request.filter, { field: 'list_state', operator: 'equals', value: state }] } };
}

function assertGrouping(keys: string[], fields: EntityFieldDef[]) {
    if (keys.length > 2 || new Set(keys).size !== keys.length || keys.some((key) => !fields.some((field) => field.key === key && field.groupable))) {
        throw new Error('当前 Schema 不支持该分组，最多支持两层');
    }
}

export async function queryFeedbackRows(input: EntityQueryRequest & { fields: EntityFieldDef[]; columns: QueryViewSchemaColumn[]; state?: FeedbackStateTab }) {
    assertGrouping((input.groupPath ?? []).map((segment) => segment.key), input.fields);
    const built = buildQueryEntitySearchRequest('feedback', input, input.fields);
    if (built.unsupportedBaseView) throw new Error('当前反馈视图条件不受支持');
    const response = await searchQueryPlatform(withStateFilter(built.request, input.state, input.fields));
    const rows: FeedbackRow[] = response.items.map((item) => {
        if (typeof item.id !== 'string' || !item.id) throw new Error('反馈列表数据缺少编号');
        return { ...item, id: item.id, queryColumnValues: mapQueryViewColumnValues(item, input.columns, response.dicts) };
    });
    return { rows, ...response.pagination, dicts: response.dicts, warnings: built.warnings };
}

export async function queryFeedbackGroups(input: FeedbackQueryContext) {
    assertGrouping(input.config.groupBy ?? [], input.fields);
    const built = buildQueryEntityGroupsRequest('feedback', input, input.fields);
    if (built.unsupportedBaseView) throw new Error('当前反馈视图条件不受支持');
    const response = await queryGroupsPlatform(withStateFilter(built.request, input.state, input.fields));
    return { ...response, warnings: built.warnings };
}

/** 状态标签不进入计数过滤，关键词、保存视图与高级筛选仍然保留。 */
export async function queryFeedbackStateCounts(input: Omit<FeedbackQueryContext, 'state'>): Promise<Record<FeedbackStateTab, number>> {
    const response = await queryFeedbackGroups({ ...input, config: { ...input.config, groupBy: ['list_state'] } });
    const counts: Record<FeedbackStateTab, number> = { terminated: 0, all: 0, pending_acceptance: 0, processing: 0, pending_confirmation: 0, pending_review: 0, suspended: 0, closed: 0 };
    for (const group of response.groups) {
        const state = FEEDBACK_STATES.find((item) => item.value === group.value)?.value;
        if (state) counts[state] += group.count;
    }
    counts.all = FEEDBACK_STATES.reduce((total, state) => total + counts[state.value], 0);
    return counts;
}
