import { describe, expect, it } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { invalidateForSignal, invalidateForVersionDiff } from './useRealtime';

/**
 * 探针 / SSE 信号作废的 key 必须对得上页面**真正在用**的查询 key。
 *
 * 2026-09-10 test 实测：外部用 MCP 建了工作项，探针 30 秒内看到了 /version 变化，
 * 抽屉任务区却一动不动——因为作废的是 ['workbench','work-items'] / ['requirement', id]，
 * 而任务列表用的是 ['work-items', query]（api/workItemsApi.ts），两个前缀都碰不到它。
 * 这里把"真实 key"直接写进断言：谁改了 workItemsApi 的 key，这条就红。
 */
const REQ = '6aa07478-490c-4679-b47c-e7d46e3a5582';
const TASK_LIST_KEY = ['work-items', { requirement_id: REQ, work_item_type: 'requirement' }] as const;

function clientWithTaskList() {
    const qc = new QueryClient();
    qc.setQueryData(TASK_LIST_KEY, { items: [] });
    return qc;
}

describe('REQ-3774 C：作废的 key 必须命中抽屉任务列表', () => {
    it('探针发现 work_items 变化 → 任务列表被作废', () => {
        const qc = clientWithTaskList();
        invalidateForVersionDiff(qc, REQ,
            { artifacts: '', work_items: 'v1', activity: '', schedules: '', probe_interval_seconds: 30, sse_enabled: false },
            { artifacts: '', work_items: 'v2', activity: '', schedules: '', probe_interval_seconds: 30, sse_enabled: false });
        expect(qc.getQueryState(TASK_LIST_KEY)?.isInvalidated).toBe(true);
    });

    it('SSE 收到 work_item.* 信号 → 任务列表被作废', () => {
        const qc = clientWithTaskList();
        invalidateForSignal(qc, {
            event: 'work_item.created', object_type: 'requirement', object_id: REQ,
            changed_at: '2026-09-10T13:10:05Z', source: 'agent',
        });
        expect(qc.getQueryState(TASK_LIST_KEY)?.isInvalidated).toBe(true);
    });

    it('work_items 没变时不作废任务列表（别把探针变成 30 秒一次的全量刷新）', () => {
        const qc = clientWithTaskList();
        const same = { artifacts: '', work_items: 'v1', activity: 'a1', schedules: '', probe_interval_seconds: 30, sse_enabled: false };
        invalidateForVersionDiff(qc, REQ, same, { ...same, activity: 'a2' });
        expect(qc.getQueryState(TASK_LIST_KEY)?.isInvalidated).toBe(false);
    });
});
