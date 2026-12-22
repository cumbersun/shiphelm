import { createRuntimeUuid } from '@/utils/runtimeUuid';

import { metrics, overviewKinds } from './metricCatalog';
export const chartDefinitions = {
    ...metrics,
    status: {
        title: '需求状态分布',
        description: '比较各状态的需求数量，点击分组查看需求。',
        rule: '按示例需求的当前状态计数，每条需求只计一次。时间筛选使用创建日期。',
    },
    trend: {
        title: '新增与完成趋势',
        description: '按日对比新增与完成的需求，点击日期查看明细。',
        rule: '新增按创建日期计数，完成按完成日期计数。同一需求可以出现在不同日期的两条系列中。',
    },
    priority: {
        title: '需求优先级占比',
        description: '用环形图比较高优先级与其他需求的占比。',
        rule: '按创建日期统计，高优先级与其他需求互斥，占比以筛选后的需求总数为分母。',
    },
    heatmap: {
        title: '需求创建热力图',
        description: '按日查看需求创建量，颜色越深表示当天创建越多。',
        rule: '每格表示一天，颜色按当前时间范围内的单日最大创建量分级。点击日期可查看当天需求。',
    },
};
export type ChartKind = keyof typeof chartDefinitions;
export type Period = 7 | 14;
export type Scope = 'all' | 'priority';
export type Card = {
    id: string;
    kind: ChartKind;
    title: string;
    scope: Scope;
    view?: number;
    x: number;
    y: number;
    w: number;
    h: number;
};
export type Board = { id: string; name: string; revision: number; cards: Card[] };

export function createCard(kind: ChartKind, y: number): Card {
    return { id: createRuntimeUuid(), kind, title: '', scope: 'all', x: 0, y, w: 6, h: 7 };
}

export const demoBoard: Board = {
    id: 'demo',
    name: '演示看板',
    revision: 0,
    cards: (['status', 'trend'] as const).map((kind, index) => ({
        id: kind,
        kind,
        title: '',
        scope: 'all',
        x: index * 6,
        y: 0,
        w: 6,
        h: 7,
    })),
};
export const overview: Board = {
    id: 'overview', name: '概览', revision: 0,
    cards: overviewKinds.map((kind, index) => ({
        id: kind, kind, scope: 'all', title: '', x: (index % 2) * 6, y: Math.floor(index / 2) * 7, w: 6, h: 7,
    })),
};
export const states = ['待开始', '进行中', '已完成'] as const;
export const demoEnd = '2026-11-14';
const names = [
    '登录页体验优化',
    '项目成员搜索',
    '需求详情加载',
    '通知列表排序',
    '任务批量指派',
    '排期视图筛选',
    '导出项目清单',
    '迭代日期校验',
    '反馈列表分页',
    '看板筛选条件',
    '成员角色展示',
    '截止日期提醒',
    '项目归档确认',
    '项目选择器',
    '修复状态同步',
    '评论草稿恢复',
    '任务详情导航',
    '状态变更通知',
];
const toDate = (day: number) => '2026-11-' + String(day).padStart(2, '0');
export const records = names.map((title, index) => {
    const day = 1 + ((index * 5) % 14);
    const state = states[index % 5 === 0 ? 0 : index % 3 === 0 ? 2 : 1];
    return {
        id: 'DEMO-' + String(index + 1).padStart(2, '0'),
        title,
        state,
        priority: index % 3 === 0,
        created: toDate(day),
        completed: state === '已完成' ? toDate(Math.min(day + 2, 14)) : null,
    };
});
export type DemoRecord = (typeof records)[number];
export function chartData(period: Period, scope: Scope) {
    const start = 15 - period;
    const source = records.filter((row) => scope === 'all' || row.priority);
    const groups = states.map((state) => ({
        name: state,
        rows: source.filter((row) => row.created >= toDate(start) && row.state === state),
    }));
    const days = Array.from({ length: period }, (_, i) => {
        const date = toDate(start + i);
        const created = source.filter((row) => row.created === date);
        const completed = source.filter((row) => row.completed === date);
        return { date, label: date.slice(5), created, completed, opened: created.length, closed: completed.length };
    });
    const created = days.flatMap((d) => d.created);
    const priorities = [
        { name: '高优先级', rows: created.filter((row) => row.priority) },
        { name: '其他需求', rows: created.filter((row) => !row.priority) },
    ];
    return { groups, days, priorities };
}
