import type { DetailRow, MetricGroup, MetricModel, Snapshot } from './metricData';
import { dayMs, localDay, shift, taskEstimateDays } from './metricValues';

type Bug = Snapshot['bugs'][number];
type Task = Snapshot['tasks'][number];
type Rows = { bugRow: (b: Bug, note: string) => DetailRow; taskRow: (t: Task) => DetailRow };
const decimal = (n: number) => Number(n.toFixed(2));
const timeLabel = (time: string) =>
    new Date(Date.parse(time) + 8 * 60 * 60 * 1000).toISOString().slice(0, 19).replace('T', ' ');

export function reviewMetric(
    kind: 'bugCycle' | 'bugDaily' | 'taskEffort',
    data: Snapshot,
    window: number,
    view: number,
    filter: number,
    rows: Rows,
): MetricModel {
    if (kind === 'taskEffort') return taskEffort(data, view, filter, rows);
    if (kind === 'bugDaily') return bugDaily(data, window, view, rows);
    const labels = ['≤1 天', '>1–3 天', '>3–7 天', '>7 天'];
    const groups: MetricGroup[] = labels.map((label) => ({ key: label, label, cells: [[]] }));
    const missing: DetailRow[] = [],
        invalid: DetailRow[] = [],
        days: number[] = [];
    for (const b of data.bugs) {
        if (b.status !== 'resolved' && b.status !== 'closed') continue;
        if (!b.resolved || !Number.isFinite(Date.parse(b.resolved))) {
            missing.push(rows.bugRow(b, '无有效解决登记时间'));
            continue;
        }
        const day = localDay(b.resolved);
        if (day > data.today || (window > 0 && day < shift(data.today, 1 - window))) continue;
        const elapsed = (Date.parse(b.resolved) - Date.parse(b.created)) / dayMs;
        if (!Number.isFinite(elapsed) || elapsed < 0) {
            invalid.push(rows.bugRow(b, '登记时间缺失或晚于解决时间'));
            continue;
        }
        days.push(elapsed);
        const index = [1, 3, 7, Infinity].findIndex((limit) => elapsed <= limit);
        groups[index].cells[0].push(rows.bugRow(b, decimal(elapsed) + ' 天 · 解决于 ' + timeLabel(b.resolved)));
    }
    days.sort((a, b) => a - b);
    const n = days.length;
    return {
        groups,
        form: 'columns',
        total: n,
        unit: '个',
        series: [{ label: 'Bug 数', tone: 'blue' }],
        headline: n ? String(decimal((days[Math.floor((n - 1) / 2)] + days[Math.floor(n / 2)]) / 2)) : '—',
        headlineUnit: '天（中位数）',
        note: '按最近解决日期 · 有效样本 ' + n + ' 个',
        empty: '本期暂无有效解决样本',
        lists: [
            { label: '缺解决时间（全量）', rows: missing },
            { label: '起止时间异常', rows: invalid },
        ].filter((l) => l.rows.length),
    };
}

function bugDaily(data: Snapshot, window: number, view: number, rows: Rows): MetricModel {
    const count = window === 7 ? 7 : 30;
    const recent = view === 1;
    const available = Array.isArray(data.resolutionEvents);
    const series: MetricModel['series'] = [{ label: '新增 Bug', tone: 'blue', unit: '个' }];
    if (recent || available)
        series.push({
            label: recent ? '最近一次解决登记' : '已记录解决事件',
            tone: 'green',
            unit: recent ? '个' : '次',
        });
    const byDay = new Map<string, MetricGroup>();
    for (let i = 1 - count; i <= 0; i++) {
        const day = shift(data.today, i);
        byDay.set(day, { key: day, label: day, cells: series.map(() => []) });
    }
    const byBug = new Map(data.bugs.map((b) => [b.id, b]));
    const eventTimes = new Set<string>();
    for (const event of data.resolutionEvents ?? []) {
        const bug = byBug.get(event.bug);
        if (!bug || !Number.isFinite(Date.parse(event.at))) continue;
        eventTimes.add(bug.id + '/' + Date.parse(event.at));
        if (!recent)
            byDay.get(localDay(event.at))?.cells[1].push({
                ...rows.bugRow(bug, '解决事件 · ' + timeLabel(event.at)),
                rowKey: 'event/' + event.id,
            });
    }
    const missing: DetailRow[] = [];
    for (const b of data.bugs) {
        if (Number.isFinite(Date.parse(b.created)))
            byDay.get(localDay(b.created))?.cells[0].push({
                ...rows.bugRow(b, '新增 · ' + timeLabel(b.created)),
                rowKey: 'created/' + b.id,
            });
        if (!b.resolved) continue;
        const resolutionTime = Date.parse(b.resolved);
        if (!Number.isFinite(resolutionTime)) continue;
        const bucket = byDay.get(localDay(b.resolved));
        if (!bucket) continue;
        const row = { ...rows.bugRow(b, '最近解决登记 · ' + timeLabel(b.resolved)), rowKey: 'resolved/' + b.id };
        if (recent) bucket.cells[1].push(row);
        // BSON truncates timestamps to milliseconds; PostgreSQL rounds to microseconds.
        else if (available && ![0, -1, 1].some((delta) => eventTimes.has(b.id + '/' + (resolutionTime + delta))))
            missing.push(row);
    }
    const groups = [...byDay.values()];
    const added = groups.reduce((sum, g) => sum + g.cells[0].length, 0);
    const solved = groups.reduce((sum, g) => sum + (g.cells[1]?.length ?? 0), 0);
    const note = recent
        ? '最近解决登记 ' + solved + ' 个'
        : available
          ? '已记录解决 ' + solved + ' 次 · 历史可能缺失'
          : '解决事件暂不可用，可切换到最近登记';
    return {
        groups,
        series,
        form: 'line',
        total: added + solved,
        unit: '条',
        headline: String(added),
        headlineUnit: '个新增 Bug',
        note,
        empty: available || recent ? '本期暂无对应记录' : '本期无新增，解决事件暂不可用',
        lists: missing.length ? [{ label: '最近登记缺对应事件', rows: missing }] : [],
    };
}

function taskEffort(data: Snapshot, view: number, measure: number, rows: Rows): MetricModel {
    const tasks = [...data.tasks, ...(data.otherTasks ?? [])].filter((t) => t.status !== 'skipped');
    const reqs = new Map(data.requirements.map((r) => [r.id, r]));
    const groups = new Map<string, MetricGroup>();
    const missing: DetailRow[] = [],
        noDuration: DetailRow[] = [];
    let covered = 0,
        sum = 0;
    const unit = ['项', '人天', '天'][measure] ?? '项';
    for (const t of tasks) {
        const r = reqs.get(t.requirement);
        const estimate = taskEstimateDays(t.estimate);
        const elapsed = (Date.parse(t.completed ?? '') - Date.parse(t.started ?? '')) / dayMs;
        const duration = estimate === null && Number.isFinite(elapsed) && elapsed >= 0 ? elapsed : null;
        const note =
            estimate !== null
                ? '预估 ' + estimate + ' 人天'
                : duration !== null
                  ? '缺估时 · 实际起止相隔 ' + decimal(duration) + ' 天'
                  : '缺估时 · 无有效实际起止时间';
        const row = { ...rows.taskRow(t), note };
        if (estimate !== null) covered++;
        else {
            missing.push(row);
            if (duration === null) noDuration.push(row);
        }
        const value = measure === 1 ? estimate : measure === 2 ? duration : 1;
        const labels = [...new Set(r?.clients?.map((c) => c.trim()).filter(Boolean) ?? [])];
        const dimensions =
            view === 1
                ? labels.length
                    ? labels.map((l) => [l, l])
                    : [['', '未填写涉及端']]
                : [
                      [
                          r?.leadBusinessId ?? '',
                          r?.leadBusiness || (r?.leadBusinessId ? '业务线 ' + r.leadBusinessId : '未填写主导业务线'),
                      ],
                  ];
        for (const [key, label] of dimensions) {
            let g = groups.get(key);
            if (!g) {
                g = { key, label, cells: [[]] };
                groups.set(key, g);
            }
            if (value !== null) {
                g.cells[0].push(row);
                g.value = (g.value ?? 0) + value;
            }
        }
        sum += value ?? 0;
    }
    for (const g of groups.values()) if (g.value !== undefined) g.value = decimal(g.value);
    const label = ['任务数', '预估工作量', '缺估时任务历时'][measure] ?? '任务数';
    const samples = measure === 1 ? covered : measure === 2 ? missing.length - noDuration.length : tasks.length;
    return {
        groups: [...groups.values()].sort(
            (a, b) => (b.value ?? -1) - (a.value ?? -1) || a.label.localeCompare(b.label, 'zh'),
        ),
        series: [{ label, tone: 'blue' }],
        form: 'bars',
        total: tasks.length,
        unit: '项',
        valueUnit: unit,
        headline: samples ? String(decimal(sum)) : measure === 0 ? '0' : '—',
        headlineUnit: unit,
        note:
            '估时覆盖 ' +
            covered +
            '/' +
            tasks.length +
            ' 项' +
            (measure === 2 ? ' · 有效历时 ' + samples + ' 项' : '') +
            (view ? ' · 跨端可重复，合计去重' : ''),
        lists: [
            { label: '缺估时', rows: missing },
            { label: '缺估时且无有效历时', rows: noDuration },
        ].filter((l) => l.rows.length),
    };
}
