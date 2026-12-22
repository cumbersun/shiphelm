import { useEffect, useState } from 'react';
import { request } from '@/lib/api';
import { useResource } from '@/lib/useResource';
import { formatDate } from '@/lib/utils';

export type Row = Record<string, string | number | boolean | null | Record<string, unknown>[]>;
export type Filters = Record<string, string>;
export type Open = (spec: { title: string; view: string; filters?: Filters }) => void;
export function useReport(view: string, filters: Filters, page = 1, size = 100) {
    const key = new URLSearchParams({ ...filters, view, page: String(page), size: String(size) }).toString();
    return useResource(() => request<{ items: Row[]; total: number }>(`/mcp-statistics?${key}`), key);
}
export function useDebounced(value: string) {
    const [settled, setSettled] = useState(value);
    useEffect(() => {
        const timer = setTimeout(() => setSettled(value), 300);
        return () => clearTimeout(timer);
    }, [value]);
    return settled;
}
export const labels: Record<string, string> = {
    calls: '工具调用次数',
    users: '调用用户数',
    affected: '遇到失败的用户数',
    objects: '实际变更对象数',
    changes: '变更次数',
    actors: '参与人数',
    available: '可用工具数',
    tools: '使用工具数',
    failures: '失败次数',
    successes: '成功次数',
    samples: '有效样本数',
    timed: '耗时样本数',
    p50: 'P50 耗时',
    p95: 'P95 耗时',
    days: '活跃天数',
    members: '当前成员数',
    usage: '成员使用率',
    rate: '失败率',
    average: '人均调用',
    name: '名称',
    day: '日期',
    actor: '操作者',
    domain: '业务领域',
    tool_key: '工具标识',
    tool_title: '工具名称',
    client_kind: '客户端',
    outcome: '结果',
    error_code: '失败原因',
    duration_ms: '服务端耗时',
    total_duration_ms: '累计调用耗时',
    started_at: '调用时间',
    first_call_at: '首次调用',
    last_call_at: '最近调用',
    changed_at: '生效时间',
    created_at: '创建时间',
    latest: '最近发生',
    operation: '动作',
    object_type: '对象类型',
    number: '编号',
    field_changes: '字段变化',
    access_kind: '工具类型',
    use_state: '使用情况',
};
const words: Record<string, string> = {
    success: '成功',
    failed: '失败',
    pending: '待确认／补充',
    unknown: '未知',
    cursor: 'Cursor',
    codex: 'Codex',
    'claude-code': 'Claude Code',
    vscode: 'VS Code',
    'gemini-cli': 'Gemini CLI',
    other: '其他',
    rest: '其余合计',
    tie: '并列主用',
    edit: '编辑',
    create: '创建',
    delete: '删除',
    archive: '归档',
    transition: '流转',
    read: '读取',
    write: '写入',
    MISSION: '独立任务',
    PROJECT: '项目',
    FEEDBACK: '用户反馈',
    WORK_ITEM: '工作项',
    ITERATION: '迭代',
    ARTIFACT: '业务文档',
    LARK_CHAT: '飞书群',
    NODE: '节点',
    TOPIC: '话题',
    KNOWLEDGE: '知识',
    REQUIREMENT: '需求',
    BUG: 'Bug',
};
// A zero needs proof of complete collection. Recorded calls already prove zeros derived from them.
export function unverifiedZero(row: Row, key: string): boolean {
    if (row[key] !== 0) return false;
    if (['objects', 'changes', 'actors'].includes(key))
        return row.objects_complete !== undefined && !row.objects_complete;
    return (
        ['calls', 'days', 'users', 'failures', 'tools', 'affected', 'successes'].includes(key) &&
        row.complete !== undefined &&
        !row.complete &&
        !Number(row.calls)
    );
}
const domains: Record<string, string> = {
    abee: 'Abee', action: '操作', activity: '动态', artifact: '业务文档', audit: '审计', bug: 'Bug',
    business: '业务线', case_field_rule: '用例字段规则', case_markdown: '用例 Markdown', case_review: '用例评审',
    case_set: '用例集', case_write_request: '用例写请求', code_link: '代码关联', context: '上下文',
    discussion: '讨论', entity: '实体', enum: '枚举', feedback: '用户反馈', gate: '门禁', image: '图片',
    iter_plan: '迭代计划', iteration: '迭代', lark: '飞书', lark_chat: '飞书群', mission: '独立任务', node: '节点',
    project: '项目', release: '发布', requirement: '需求', requirement_node: '需求节点', review: '评审',
    schedule: '排期', space: '空间', stage: '阶段', task: '任务', template: '模板', topic: '话题', user: '用户',
    view: '视图', work_item: '工作项', workbench: '工作台', workload: '工时', unknown: '未知',
};
export const domainName = (key: string) => domains[key] ?? key;
// Keep a donut readable: the largest groups stay separate and the rest are added together.
export function topGroups(rows: Row[], field: string, limit = 7): Row[] {
    if (rows.length <= limit + 1) return rows;
    const rest = rows.slice(limit);
    return [...rows.slice(0, limit), { name: 'rest', [field]: rest.reduce((n, r) => n + Number(r[field]), 0) }];
}
export function display(row: Row, key: string): string {
    if (key === 'total_duration_ms') {
        if (row.total_duration_ms == null) return row.calls === 0 && row.complete === true ? '0 秒' : '—';
        const ms = Number(row.total_duration_ms);
        const prefix = Number(row.timed) < Number(row.calls) ? '≥ ' : '';
        if (ms === 0) return prefix + '0 秒';
        if (ms < 1000) return prefix + ms + ' 毫秒';
        if (ms < 60000) return prefix + (Math.floor(ms / 10) / 100) + ' 秒';
        const seconds = Math.floor(ms / 1000);
        const minutes = Math.floor(seconds / 60);
        if (minutes < 60) return prefix + minutes + ' 分 ' + seconds % 60 + ' 秒';
        return prefix + Math.floor(minutes / 60) + ' 小时 ' + minutes % 60 + ' 分';
    }
    if (key === 'rate' || key === 'usage') {
        const total = Number(row[key === 'rate' ? 'samples' : 'members']);
        return total ? ((100 * Number(row[key === 'rate' ? 'failures' : 'users'])) / total).toFixed(1) + '%' : '—';
    }
    const v = row[key];
    if (unverifiedZero(row, key)) return '—';
    if (v == null || v === '') return '—';
    if (key.endsWith('_at') || key === 'latest') return formatDate(String(v));
    if (key === 'domain') return domainName(String(v));
    if (Array.isArray(v))
        return (
            v
                .map((item) => {
                    const field = String(item.field).split('.').at(-1) ?? '';
                    const names: Record<string, string> = {
                        title: '标题',
                        description: '描述',
                        status: '状态',
                        priority: '优先级',
                        assignee_id: '负责人',
                        severity: '严重程度',
                        stage: '阶段',
                    };
                    const name = names[field] ?? field;
                    if (item.before == null && item.after == null) return name + '已更新';
                    return name + '：' + (item.before ?? '（未记录）') + ' → ' + (item.after ?? '（未记录）');
                })
                .join('、') || '—'
        );
    if (['duration_ms', 'p50', 'p95'].includes(key)) return Number(v).toLocaleString() + ' ms';
    return typeof v === 'number' ? v.toLocaleString() : (words[String(v)] ?? String(v));
}
export const hints: Record<string, string> = {
    calls: '按外部调用明细计数。用来看使用量，重试一次另计一次。',
    users: '按调用明细中的账号去重。一个人调用十次仍计一人。',
    affected: '用失败调用衡量影响范围。同一账号失败三次，计为 1 人。',
    objects: '按生效审计中的对象去重，同一 Bug 改三次计一个。',
    changes: '按已生效动作和对象计数，一次保存改三个字段计一次。',
    actors: '按生效审计中的操作者去重。两个人修改同一需求，计为 2 人。',
    available: '来自已发布工具目录。某工具期间只上线一天，也计 1 个。',
    tools: '调用明细中不同的已识别工具数，重复使用同一工具计一个。',
    samples: '成功和明确失败的调用之和。8 次成功、2 次失败，失败率的分母为 10。',
    days: '按 UTC+08 调用日期去重，同一天调用十次计一天。',
    usage: '当前业务线中使用过 MCP 的成员占比。例如 10 人中 2 人调用过，为 20%。',
    rate: '失败次数 ÷ 成功与明确失败次数。待确认不影响失败率。',
    members: '来自查询时的业务线名单，用作使用率分母。已调离的成员不计入。',
    p95: '从有耗时的调用计算。P95 为 800 ms，表示约 95% 的调用在 800 ms 内结束。',
    p50: '从有耗时的调用计算。P50 为 100 ms，表示约一半调用在 100 ms 内结束。',
    total_duration_ms: '累加有计时的 MCP 服务端调用，用于看时间花在哪里。并行两次各 3 秒计 6 秒；≥ 表示有调用没有计时。',
    timed: '用来判断分位数的样本量。10 次调用中有 8 次记录了耗时，样本数为 8。',
    average: '该客户端已知账号的调用量除以人数。例如 2 人调用 10 次，人均 5 次。',
    failures: '按调用记录统计明确失败。同一人重试两次都失败，计 2 次。',
    successes: '按服务端返回的成功结果计数。一个人连续成功两次，计 2 次。',
    duration_ms: '从服务端收到调用到响应结束的用时。例如 0.2 秒显示为 200 ms。',
};
export const columns: Record<string, string[]> = {
    users: ['name', 'days', 'calls', 'total_duration_ms', 'tools', 'failures', 'last_call_at'],
    active: ['name', 'calls'],
    tools: ['tool_title', 'name', 'domain', 'access_kind', 'use_state', 'users', 'calls', 'days', 'rate'],
    clients: ['name', 'users', 'calls', 'average', 'tools', 'failures', 'samples', 'rate', 'p95'],
    business: ['name', 'usage', 'users', 'members', 'days', 'calls'],
    objects: ['number', 'name', 'object_type', 'changes', 'actors', 'latest'],
    changes: ['changed_at', 'actor', 'operation', 'field_changes'],
    errors: ['tool_title', 'name', 'error_code', 'affected', 'failures', 'calls', 'latest'],
    performance: ['tool_title', 'name', 'p50', 'p95', 'timed', 'calls'],
    calls: ['started_at', 'actor', 'tool_title', 'tool_key', 'client_kind', 'outcome', 'error_code', 'duration_ms'],
    credentials: ['created_at'],
    daily: ['day', 'calls', 'tools', 'failures'],
    domains: ['name', 'calls'],
    types: ['name', 'objects'],
};
columns.slow = columns.calls;
columns.actors = ['name', 'changes'];
columns['active-days'] = columns.daily;

columns['primary-users'] = columns.active;
