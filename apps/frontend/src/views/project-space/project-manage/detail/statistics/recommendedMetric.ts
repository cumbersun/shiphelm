import { isCompleted, localDay, severities, shift, taskEstimateDays, week } from './metricValues';
import type { Snapshot, DetailRow, MetricModel, MetricGroup, Series } from './metricData';
import type { MetricKind } from './metricCatalog';

type Req = Snapshot['requirements'][number];
type Task = Snapshot['tasks'][number];
type Bug = Snapshot['bugs'][number];
type Rows = {
    requirementRow: (r: Req, note: string) => DetailRow;
    taskRow: (t: Task) => DetailRow;
    bugRow: (b: Bug, note: string) => DetailRow;
};
const daysBetween = (a: string, b: string) => Math.round((Date.parse(a) - Date.parse(b)) / 86400000);
const pending = (t: Task) => t.status === 'pending' || t.status === 'in_progress';
const severe = (b: Bug) => ['blocker', 'critical'].includes(b.severity || '');
const taskStates: Record<string, string> = {
    pending: '待处理',
    in_progress: '进行中',
    completed: '已完成',
    skipped: '已跳过',
};
const bugStates: Record<string, string> = {
    new: '新建',
    handling: '处理中',
    resolved: '已解决',
    closed: '已关闭',
    reopened: '重开',
    suspended: '挂起',
};
const tones: Record<string, Series['tone']> = {
    P0: 'red',
    P1: 'orange',
    P2: 'yellow',
    P3: 'blue',
    P4: 'grey',
    已完成: 'green',
    按时完成: 'green',
    迟完: 'yellow',
    仍未完成: 'red',
    已跳过: 'grey',
    待处理: 'grey',
    未设置: 'grey',
    未定级: 'grey',
    完成时间待核实: 'grey',
};
const series = (label: string): Series => ({ label, tone: tones[label] || 'blue' });
const dateSpan = (start: string, count: number) => Array.from({ length: count }, (_, i) => shift(start, i));

export function recommendedMetric(
    kind: MetricKind,
    data: Snapshot,
    view: number,
    filter: number,
    branch: string,
    row: Rows,
): MetricModel | undefined {
    if (
        ['assignment', 'backlog', 'bugOwners', 'bugRequirements', 'cycle'].includes(kind) ||
        (!view && ['discovery', 'releasePlan', 'progress'].includes(kind))
    )
        return;
    const { requirements, bugs, today } = data;
    const tasks = ['weeklyFlow', 'taskVolume', 'punctuality'].includes(kind)
        ? [...data.tasks, ...(data.otherTasks ?? [])]
        : data.tasks;
    const model: MetricModel = { total: 0, unit: '项', groups: [], series: [series('数量')], form: 'bars' };
    const map = new Map<string, MetricGroup>();
    function group(key: string, label = key) {
        let g = map.get(key);
        if (!g) {
            g = { key, label, cells: model.series.map(() => []) };
            map.set(key, g);
        }
        return g;
    }
    const lists = (label: string, rows: DetailRow[]) => {
        (model.lists ??= []).push({ label, rows });
    };
    function personGroup(id: string | null | undefined, name: string | null | undefined, avatar?: string | null) {
        const label = id ? name || '成员 ' + id.slice(0, 8) : '未分配';
        const g = group(id || 'none', label);
        if (id) g.member = { userId: id, label, avatarUrl: avatar };
        return g;
    }
    function calendar(records: { date: string; item: DetailRow }[]) {
        model.form = 'calendar';
        const dates = dateSpan(shift(week(today), -84), daysBetween(today, shift(week(today), -84)) + 1);
        for (const d of dates) group(d);
        for (const { date, item } of records) {
            if (map.has(date)) {
                group(date).cells[0].push(item);
                model.total++;
            }
        }
        model.note = dates[0] + ' 至 ' + today;
    }
    switch (kind) {
        case 'weeklyFlow': {
            model.form = view ? 'columns' : 'line';
            model.series = view ? [series('完成任务')] : [series('新增需求'), { label: '完成需求', tone: 'green' }];
            const start = shift(week(today), -35);
            for (let i = 0; i < 6; i++) group(shift(start, i * 7));
            const seen = new Set<string>();
            function add(date: string | null | undefined, item: DetailRow, column: number) {
                if (!date) return;
                const day = localDay(date);
                if (day < start || day > today) return;
                group(week(day)).cells[column].push(item);
                seen.add(item.id);
            }
            if (view) {
                for (const t of tasks) if (t.status === 'completed') add(t.completed, row.taskRow(t), 0);
                const missing = tasks.filter((t) => t.status === 'completed' && !t.completed);
                if (missing.length) lists('缺完成日', missing.map(row.taskRow));
            } else
                for (const r of requirements) {
                    const item = row.requirementRow(r, r.phase);
                    add(r.created, item, 0);
                    if (isCompleted(r.status)) add(r.completed, item, 1);
                }
            model.total = seen.size;
            model.note = '近 6 周涉及的' + (view ? '任务' : '需求') + ' · 本周截至 ' + today;
            break;
        }
        case 'composition':
        case 'participation': {
            model.form = kind === 'composition' ? 'ring' : 'bars';
            model.total = requirements.length;
            for (const r of requirements) {
                const item = row.requirementRow(r, r.phase);
                if (kind === 'composition') {
                    const label = (view ? r.template : r.priority) || '未设置';
                    group(view ? r.templateId || label : label, label).cells[0].push(item);
                } else {
                    const labels = view ? r.clients : r.roles;
                    for (const label of new Set(labels?.length ? labels : ['未填写'])) group(label).cells[0].push(item);
                }
            }
            model.note =
                kind === 'participation'
                    ? '每组按需求去重，一条需求可覆盖多组'
                    : view
                      ? '按流程模板分组'
                      : '占本项目可见需求';
            break;
        }
        case 'progress': {
            if (!view) return;
            model.form = 'columns';
            const labels = ['≤7 天', '8–14 天', '15–30 天', '31–60 天', '>60 天'];
            labels.forEach((l) => group(l));
            for (const r of requirements) {
                if (!(view === 2 ? r.status === 'SUSPENDED' : ['ACTIVE', 'IN_PROGRESS'].includes(r.status))) continue;
                const days = daysBetween(today, localDay(r.created));
                if (days < 0) continue;
                group(labels[[7, 14, 30, 60, Infinity].findIndex((n) => days <= n)]).cells[0].push(
                    row.requirementRow(r, '积压 ' + days + ' 天'),
                );
                model.total++;
            }
            model.note = '创建至今天的自然日';
            break;
        }
        case 'releasePlan':
            if (!view) return;
            calendar(
                requirements
                    .filter((r) => r.released)
                    .map((r) => ({
                        date: localDay(r.released!),
                        item: row.requirementRow(r, '登记发布 ' + localDay(r.released!)),
                    })),
            );
            break;
        case 'taskVolume': {
            model.total = tasks.length;
            const state = (t: Task) => taskStates[t.status] || t.status || '未设置';
            const labels = [...new Set([...Object.values(taskStates), ...tasks.map(state)])];
            if (view === 2) {
                model.form = 'ring';
                for (const t of tasks) group(state(t)).cells[0].push(row.taskRow(t));
                break;
            }
            model.series = labels.map(series);
            for (const t of tasks) {
                const g = view ? group(t.phase || '未设置阶段') : personGroup(t.owner, t.name, t.avatar);
                g.cells[labels.indexOf(state(t))].push(row.taskRow(t));
            }
            break;
        }
        case 'schedule': {
            const dates = dateSpan(shift(today, filter ? -7 : 0), 7);
            model.form = 'matrix';
            model.series = dates.map(series);
            const missing: DetailRow[] = [];
            for (const t of tasks.filter(pending)) {
                const item = row.taskRow(t);
                if (!t.due) {
                    missing.push(item);
                    continue;
                }
                let counted = false;
                dates.forEach((date, i) => {
                    if (view ? date >= (t.start || t.due!) && date <= t.due! : date === t.due) {
                        personGroup(t.owner, t.name, t.avatar).cells[i].push(item);
                        counted = true;
                    }
                });
                if (counted) model.total++;
            }
            if (missing.length) lists('缺截止日', missing);
            model.note = view ? '按计划起止日展开，仅有截止日计一天' : '按计划截止日';
            break;
        }
        case 'punctuality': {
            const period = filter ? 7 : 28;
            if (view) {
                model.form = 'duration';
                model.valueUnit = '天';
                const late = tasks
                    .filter((t) => pending(t) && t.due && t.due < today)
                    .sort((a, b) => a.due!.localeCompare(b.due!));
                for (const t of late) {
                    const days = daysBetween(today, t.due!);
                    const g = group(t.id, t.code + ' · ' + t.title);
                    g.value = days;
                    g.cells[0].push({ ...row.taskRow(t), note: '逾期 ' + days + ' 天' });
                }
                model.total = late.length;
                model.note = '全部未完成逾期任务 · 按逾期天数排序';
                break;
            }
            model.form = 'strip';
            const labels = ['按时完成', '迟完', '仍未完成', '完成时间待核实'];
            labels.forEach((l) => group(l));
            let days = 0;
            for (const t of tasks
                .filter((t) => t.status !== 'skipped' && t.due && t.due < today && t.due >= shift(today, -period))
                .sort((a, b) => a.due!.localeCompare(b.due!))) {
                const label =
                    t.status === 'completed'
                        ? t.completed
                            ? localDay(t.completed) <= t.due!
                                ? labels[0]
                                : labels[1]
                            : labels[3]
                        : labels[2];
                const age = daysBetween(today, t.due!);
                group(label).cells[0].push({
                    ...row.taskRow(t),
                    note: label === labels[2] ? '逾期 ' + age + ' 天' : label,
                });
                model.total++;
                if (label === labels[2]) days += age;
            }
            const onTime = group(labels[0]).cells[0].length;
            model.note =
                '按时率 ' +
                (model.total ? Math.round((100 * onTime) / model.total) + '%' : '—') +
                '（' +
                onTime +
                '/' +
                model.total +
                '） · 累计逾期 ' +
                days +
                ' 任务天';
            break;
        }
        case 'estimate': {
            model.form = 'columns';
            const labels = ['≤1 人天', '>1 至 3', '>3 至 5', '>5 人天', '未估'];
            labels.forEach((l) => group(l));
            for (const t of tasks.filter(pending)) {
                const e = taskEstimateDays(t.estimate);
                group(labels[e == null ? 4 : e <= 1 ? 0 : e <= 3 ? 1 : e <= 5 ? 2 : 3]).cells[0].push({
                    ...row.taskRow(t),
                    note: e == null ? '未估' : e + ' 人天',
                });
                model.total++;
            }
            model.note = '已估 ' + (model.total - group('未估').cells[0].length) + ' / ' + model.total + ' 项';
            break;
        }
        case 'bugStatus': {
            model.unit = '个';
            model.form = view ? 'matrix' : 'ring';
            const source = bugs.filter((b) => (view && filter) || b.status !== 'closed');
            const labels = [...new Set(source.map((b) => bugStates[b.status] || b.status))];
            if (view) model.series = labels.map(series);
            for (const b of source)
                group(severities[b.severity || ''] || '未定级').cells[
                    view ? labels.indexOf(bugStates[b.status] || b.status) : 0
                ].push(row.bugRow(b, ''));
            model.total = source.length;
            break;
        }
        case 'bugFinders': {
            model.unit = '个';
            model.note = '近 30 天登记 · 按发现人';
            for (const b of bugs) {
                const day = localDay(b.created);
                if (day < shift(today, -29) || day > today || (filter && !severe(b))) continue;
                const g = b.finder
                    ? personGroup(b.finder, b.finderName, b.finderAvatar)
                    : group('none', '未登记发现人');
                g.cells[0].push(row.bugRow(b, '发现人 · ' + g.label));
                model.total++;
            }
            break;
        }
        case 'bugTypes': {
            model.form = view ? 'tree' : 'bars';
            model.unit = '个';
            for (const b of bugs) {
                if ((filter && b.status === 'closed') || (filter === 2 && !severe(b))) continue;
                const key = b.businessId || 'none',
                    label = b.business || (b.businessId ? '业务线 ' + b.businessId.slice(0, 8) : '未填业务线');
                if (view && branch && branch !== key) continue;
                if (view && branch) model.note = '主导业务线 · ' + label;
                const g = view && !branch ? group(key, label) : group(b.type || '未设置');
                g.cells[0].push(row.bugRow(b, label + ' · ' + (b.type || '未设置')));
                model.total++;
            }
            if (view && !branch) model.note = '点击业务线展开缺陷类型';
            break;
        }
        case 'discovery':
            if (!view) return;
            model.unit = '个';
            calendar(
                bugs
                    .filter((b) => b.phase === 'prod' && (!filter || severe(b)))
                    .map((b) => ({ date: localDay(b.created), item: row.bugRow(b, '生产阶段登记') })),
            );
            break;
        default:
            return;
    }
    model.groups = [...map.values()];
    model.groups.forEach((g) => (g.tone = tones[g.label]));
    if (model.form === 'bars' || model.form === 'tree')
        model.groups.sort(
            (a, b) => b.cells.flat().length - a.cells.flat().length || a.label.localeCompare(b.label, 'zh'),
        );
    if (kind === 'bugStatus' || (kind === 'composition' && !view))
        model.groups.sort((a, b) => a.label.localeCompare(b.label));
    return model;
}
