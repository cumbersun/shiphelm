import { beforeEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import { mapQuerySchemaToFields } from '../requirementManagementQueryAdapter';
import { mapQuerySchemaToColumns, frontendEntityToQueryEntity, queryEntityToFrontendEntity } from '@/components/advanced-entity/queryViewPageModel';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi';
import { queryFeedbackRows, queryFeedbackGroups, queryFeedbackStateCounts } from './feedbackQuery';

vi.mock('@/utils/request', () => ({ request: { post: vi.fn(), get: vi.fn() } }));

export const schema: QueryPlatformSchema = {
    entity: 'feedback',
    fieldGroups: [{ dataType: 'mixed', displayName: '反馈', fields: [
        ...['title', 'feedback_no'].map((key) => ({ key, label: key === 'title' ? '名称' : '编号', dataType: 'text',
            capability: { filterable: true, filterUIVisible: true, sortable: true, columnable: true, operators: [{ operator: 'contains' }, { operator: 'equals' }] },
            columnDisplay: { jsonPath: key === 'title' ? '$.title' : '$.feedbackNo' } })),
        ...['feedback_type', 'list_state'].map((key) => ({ key, label: key === 'list_state' ? '状态' : '单据类型', dataType: 'enum',
            capability: { filterable: true, filterUIVisible: true, sortable: true, groupable: true, columnable: true, operators: [{ operator: 'equals' }, { operator: 'in' }] },
            columnDisplay: { jsonPath: key === 'list_state' ? '$.listState' : '$.feedbackType', dictKey: key } })),
        { key: 'stage', label: '当前阶段', dataType: 'enum',
            capability: { filterable: true, filterUIVisible: true, sortable: true, groupable: true, columnable: true, operators: [{ operator: 'equals' }, { operator: 'in' }] },
            columnDisplay: { jsonPath: '$.stage', dictKey: 'stage' } },
        { key: 'closed_at', label: '关闭时间', dataType: 'timestamptz', capability: { columnable: true }, columnDisplay: { jsonPath: '$.closedAt' } },
    ] }],
};
const fields = mapQuerySchemaToFields(schema);
const columns = mapQuerySchemaToColumns(schema);
const config = {
    baseView: 'all', keyword: '流水',
    filter: { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: 'feedback_type', op: 'eq' as const, value: 'issue' }] },
    sort: [{ field: 'feedback_no', order: 'asc' as const }, { field: 'title', order: 'desc' as const }],
};
const leaves = (node: { children?: unknown[]; field?: string }): unknown[] => node.children ? node.children.flatMap((child) => leaves(child as typeof node)) : [node];

beforeEach(() => vi.resetAllMocks());

it.each([
    { kind: 'suggestion', stage: 'processing', label: '受理中' },
    { kind: 'issue', stage: 'pending_confirmation', label: '确认中' },
])('keeps $kind suspended phase $label separate from the displayed state', async ({ kind, stage, label }) => {
    vi.mocked(request.post).mockResolvedValue({ data: { entity: 'feedback',
        items: [{ id: 'fb-1', feedbackType: kind, stage, listState: 'suspended' }],
        dicts: { stage: { [stage]: label }, list_state: { suspended: '已挂起' } },
        pagination: { total: 1, pageSize: 20, hasMore: false } } });
    const response = await queryFeedbackRows({ fields, columns, pageSize: 20, state: 'suspended', config: {
        filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'stage', op: 'eq', value: stage }] },
    } });
    expect(response.rows[0].queryColumnValues).toMatchObject({ stage: label, list_state: '已挂起' });
    const body = vi.mocked(request.post).mock.calls[0][1] as { filter: object };
    expect(leaves(body.filter)).toContainEqual({ field: 'stage', operator: 'equals', value: stage });
    expect(leaves(body.filter)).toContainEqual({ field: 'list_state', operator: 'equals', value: 'suspended' });
});

it('uses the common search outlet with keyword OR, tab/advanced/path AND and exclusive cursor pagination', async () => {
    vi.mocked(request.post).mockResolvedValue({ data: { entity: 'feedback', items: [{ id: 'fb-1', title: '流水导出', feedbackNo: 'FB-1', feedbackType: 'issue', listState: 'suspended', closedAt: null }],
        dicts: { list_state: { suspended: '已挂起' }, feedback_type: { issue: '问题单' } }, pagination: { total: 1, pageSize: 20, hasMore: false } } });
    const response = await queryFeedbackRows({ fields, columns, config, state: 'suspended', spaceId: 'space-1', page: 3, pageSize: 20, cursor: 'next', groupPath: [{ key: 'feedback_type', value: 'issue' }] });
    const [url, body] = vi.mocked(request.post).mock.calls[0];
    expect(url).toBe('/api/query/search');
    expect(body).toMatchObject({ entity: 'feedback', spaceId: 'space-1', cursor: 'next', pageSize: 20, sort: [{ key: 'feedback_no', direction: 'asc' }, { key: 'title', direction: 'desc' }] });
    expect(body).not.toHaveProperty('page');
    expect(leaves((body as { filter: object }).filter)).toContainEqual({ field: 'list_state', operator: 'equals', value: 'suspended' });
    expect(leaves((body as { filter: object }).filter)).toContainEqual({ field: 'feedback_no', operator: 'contains', value: '流水' });
    expect(response.rows[0]).toMatchObject({ id: 'fb-1', queryColumnValues: { list_state: '已挂起', feedback_type: '问题单', closed_at: '-' } });
});

it('counts states through groups on the base filter, retaining advanced state filters and filling zeros', async () => {
    vi.mocked(request.post).mockResolvedValue({ data: { groups: [{ key: 'list_state', value: 'suspended', count: 2 }, { key: 'list_state', value: 'processing', count: 3 }] } });
    const counts = await queryFeedbackStateCounts({ fields, config, spaceId: 'space-1' });
    const [url, body] = vi.mocked(request.post).mock.calls[0];
    expect(url).toBe('/api/query/groups');
    expect(body).toMatchObject({ entity: 'feedback', spaceId: 'space-1', groupBy: [{ key: 'list_state' }] });
    const { filter } = body as { filter: object };
    expect(leaves(filter)).not.toContainEqual(expect.objectContaining({ field: 'list_state' }));
    expect(counts).toMatchObject({ all: 5, suspended: 2, processing: 3, closed: 0, pending_confirmation: 0 });
    vi.mocked(request.post).mockClear();
    await queryFeedbackStateCounts({ fields, config: { ...config, filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'list_state', op: 'eq', value: 'processing' }] } } });
    expect(leaves((vi.mocked(request.post).mock.calls[0][1] as { filter: object }).filter)).toContainEqual({ field: 'list_state', operator: 'equals', value: 'processing' });
});

it('retains the selected state in two-level groups and rejects unsupported grouping without a broad query', async () => {
    vi.mocked(request.post).mockResolvedValue({ data: { groups: [] } });
    await queryFeedbackGroups({ fields, config: { ...config, groupBy: ['feedback_type', 'list_state'] }, state: 'processing' });
    const body = vi.mocked(request.post).mock.calls[0][1] as { filter: object; groupBy: unknown[] };
    expect(body.groupBy).toEqual([{ key: 'feedback_type' }, { key: 'list_state' }]);
    expect(leaves(body.filter)).toContainEqual({ field: 'list_state', operator: 'equals', value: 'processing' });
    vi.mocked(request.post).mockClear();
    await expect(queryFeedbackGroups({ fields, config: { groupBy: ['feedback_type', 'list_state', 'title'] } })).rejects.toThrow();
    expect(request.post).not.toHaveBeenCalled();
    await expect(queryFeedbackRows({ fields, columns, config, pageSize: 20, groupPath: [{ key: 'title', value: 'x' }] })).rejects.toThrow();
    expect(request.post).not.toHaveBeenCalled();
});

it('maps feedback view identity without borrowing requirement or Bug semantics', () => {
    expect(queryEntityToFrontendEntity('feedback')).toBe('feedbacks');
    expect(frontendEntityToQueryEntity('feedbacks' as never)).toBe('feedback');
});

it('queries rows, groups and state counts without an implicit participant filter', async () => {
    vi.mocked(request.post).mockResolvedValue({ data: { items: [], pagination: { total: 0, pageSize: 20 }, groups: [] } });
    await queryFeedbackRows({ fields, columns, config, state: 'processing', pageSize: 20 });
    await queryFeedbackGroups({ fields, config });
    await queryFeedbackStateCounts({ fields, config });
    for (const [, body] of vi.mocked(request.post).mock.calls) {
        expect(leaves((body as { filter: object }).filter)).not.toContainEqual(expect.objectContaining({ field: 'mine_following' }));
        expect(leaves((body as { filter: object }).filter)).toContainEqual({ field: 'feedback_type', operator: 'equals', value: 'issue' });
    }
});
