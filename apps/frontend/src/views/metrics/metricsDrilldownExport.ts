import type { DeliveryCycleDetailItem } from '@/api/metricsApi';
import { createTabularWorkbook } from './qualityReviewExport';

export async function collectDrilldownPages<T>(fetchPage: (page: { limit: number; offset: number }) => Promise<{ items: T[]; total: number; hasMore?: boolean }>): Promise<T[]> {
    const rows: T[] = [];
    let expected: number | undefined;
    while (true) {
        const page = await fetchPage({ limit: 500, offset: rows.length });
        expected ??= page.total;
        if (page.total !== expected) throw new Error('数据总量已变化，请重新导出');
        rows.push(...page.items);
        if (rows.length === expected) return rows;
        if (!page.items.length || page.hasMore === false || rows.length > expected) throw new Error('明细未完整加载，请重新导出');
    }
}

export function createDrilldownWorkbook(items: DeliveryCycleDetailItem[], mode: 'cycle' | 'throughput' = 'cycle'): Promise<Blob> {
    const fields: [string, keyof DeliveryCycleDetailItem][] = mode === 'throughput' ? [
        ['需求 ID', 'requirement_id'], ['需求编号', 'story_key'], ['需求名称', 'story_name'],
        ['项目', 'project_name'], ['业务线', 'business_name'], ['状态', 'status'],
        ['创建时间', 'create_at'], ['完成时间', 'finish_time'], ['需求链接', 'story_url'],
    ] : [
        ['需求 ID', 'requirement_id'], ['需求编号', 'story_key'], ['需求名称', 'story_name'],
        ['项目', 'project_name'], ['业务线', 'business_name'], ['状态', 'status'], ['分组', 'segment'],
        ['交付周期（天）', 'delivery_days'], ['交付起点', 'delivery_started_at'], ['创建时间', 'create_at'], ['完成时间', 'finish_time'],
        ['阶段', 'node_title'], ['阶段周期（天）', 'dwell_days'], ['等待（天）', 'waiting_days'], ['执行（天）', 'execution_days'],
        ['前置节点完成时间', 'previous_node_completed_at'], ['节点开始时间', 'node_started_at'], ['节点完成时间', 'node_completed_at'],
        ['异常/排除原因', 'reason'], ['需求链接', 'story_url'],
    ];
    return createTabularWorkbook([fields.map(([label]) => label), ...items.map(item => fields.map(([, key]) => String(item[key] ?? (key === 'requirement_id' ? item.story_id : '') ?? '')))]);
}
