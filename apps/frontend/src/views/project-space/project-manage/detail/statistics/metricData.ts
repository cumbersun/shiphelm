import { dayMs, isCompleted, localDay, severities, shift, week } from './metricValues';
import { reviewMetric } from './reviewMetric';
import { recommendedMetric } from './recommendedMetric';
import { bugDiscoveryPhaseLabel } from '@/views/workbench/board/workbenchBugPresentation';
import type { PropertyMember } from '@/ui/PropertyMembersList';
import type { MetricKind } from './metricCatalog';

interface Entity {
    id: string;
    code: string | null;
    title: string;
    status: string;
}
interface Requirement extends Entity {
    leadBusinessId?: string | null; leadBusiness?: string | null;
    priority?: string | null;
    phase: string;
    created: string;
    completed: string | null;
    plan: string | null;
    released: string | null;
    templateId?: string | null; template?: string | null; clients?: string[] | null; roles?: string[] | null;
}
interface Task extends Entity {
    started?: string | null;
    requirement: string;
    owner: string | null;
    name: string | null;
    due: string | null;
    phase?: string | null; estimate?: number | string | null; completed?: string | null; start?: string | null;
    avatar?: string | null;
}
interface Bug extends Entity {
    resolved?: string | null;
    created: string;
    severity: string | null;
    phase: string | null;
    requirement: string | null;
    linked: boolean;
    type?: string | null; business?: string | null; businessId?: string | null; finder?: string | null; finderName?: string | null; finderAvatar?: string | null;
}
export interface Snapshot {
    resolutionEvents?: { id: string; bug: string; at: string }[] | null;
    today: string;
    space: string;
    requirements: Requirement[];
    tasks: Task[];
    otherTasks?: Task[];
    bugs: Bug[];
    handlers: { bug: string; owner: string; name: string | null; avatar?: string | null }[];
}
export interface DetailRow {
    rowKey?: string;
    id: string;
    code: string;
    title: string;
    state: string;
    href?: string;
    note?: string;
    type?: 'requirement' | 'task' | 'bug';
    status?: string;
    phase?: string;
    date?: string | null;
    priority?: string | null;
    severity?: string | null;
    requirement?: string | null;
    requirementTitle?: string;
    members?: PropertyMember[];
}
type Tone = 'grey' | 'purple' | 'blue' | 'green' | 'yellow' | 'orange' | 'pink' | 'red';
const statusTones: Record<string, Tone> = { 进行中: 'green', 已挂起: 'yellow', 挂起: 'yellow', 已完成: 'green' };
export function requirementStatusTone(label: string): Tone {
    return statusTones[label] ?? 'grey';
}
export function requirementStatusFill(label: string) {
    return label === '已完成' ? 'var(--stat-green-secondary)' : `var(--stat-${requirementStatusTone(label)})`;
}

export interface Series {
    unit?: string;
    label: string;
    tone: Tone;
}
export interface MetricGroup {
    key: string;
    label: string;
    cells: DetailRow[][];
    member?: PropertyMember;
    ungradedBugs?: number;
    tone?: Tone;
    value?: number;
}
export interface MetricModel {
    total: number;
    unit: string;
    groups: MetricGroup[];
    series: Series[];
    form: 'bars' | 'matrix' | 'columns' | 'ring' | 'line' | 'calendar' | 'tree' | 'strip' | 'duration';
    headline?: string;
    headlineUnit?: string;
    valueUnit?: string;
    note?: string;
    empty?: string;
    lists?: { label: string; rows: DetailRow[] }[];
}
const states: Record<string, string> = {
    ACTIVE: '进行中',
    IN_PROGRESS: '进行中',
    SUSPENDED: '挂起',
    DONE: '已完成',
    COMPLETED: '已完成',
    TERMINATED: '已终止',
    completed: '已完成',
    skipped: '已跳过',
    pending: '待处理',
    in_progress: '进行中',
    new: '新建',
    handling: '处理中',
    resolved: '已解决',
    closed: '已关闭',
    reopened: '重新打开',
    suspended: '已挂起',
};
const series = (label: string, tone: Tone): Series => ({ label, tone });
export function buildMetric(
    kind: MetricKind,
    data: Snapshot,
    window: number,
    suspendedOnly = false,
    range?: [string, string],
    view = 0,
    filter = 0,
    branch = '',
): MetricModel {
    const { requirements, tasks, bugs, today, space } = data;
    const groups = new Map<string, MetricGroup>();
    const model: MetricModel = { form: 'bars', total: 0, unit: '项', groups: [], series: [series('数量', 'blue')] };
    const requirementsById = new Map(requirements.map((item) => [item.id, item]));
    const member = (id: string, name: string | null, avatar?: string | null): PropertyMember =>
        ({ userId: id, label: name || '成员 ' + id.slice(0, 8), avatarUrl: avatar });
    const handlers = new Map<string, Map<string, PropertyMember>>();
    for (const h of data.handlers) {
        const members = handlers.get(h.bug) ?? new Map<string, PropertyMember>();
        members.set(h.owner, member(h.owner, h.name, h.avatar));
        handlers.set(h.bug, members);
    }
    function group(key: string, label = key) {
        let g = groups.get(key);
        if (!g) {
            g = { key, label, cells: model.series.map(() => []) };
            groups.set(key, g);
        }
        return g;
    }
    function row(item: Entity, type: DetailRow['type'], note: string, params = new URLSearchParams({ spaceId: space })): DetailRow {
        let path = '/project-space/requirements-v2';
        if (type === 'bug') path = '/project-space/bugs/' + encodeURIComponent(item.id);
        if (type === 'requirement') params.set('requirementId', item.id);
        return {
            id: item.id, type, code: item.code || '—', title: item.title,
            status: item.status, state: states[item.status] ?? item.status, note, href: path + '?' + params,
        };
    }
    function requirementRow(item: Requirement, note: string): DetailRow {
        return { ...row(item, 'requirement', note), phase: item.phase, priority: item.priority, date: item.created };
    }
    function taskRow(item: Task): DetailRow {
        const params = new URLSearchParams({ spaceId: space, requirementId: item.requirement, workItemId: item.id });
        return {
            ...row(item, 'task', '', params),
            members: item.owner ? [member(item.owner, item.name, item.avatar)] : [],
            requirement: item.requirement, requirementTitle: requirementsById.get(item.requirement)?.title, date: item.due,
        };
    }
    function bugRow(item: Bug, note: string): DetailRow {
        return {
            ...row(item, 'bug', note), severity: item.severity, phase: bugDiscoveryPhaseLabel(item.phase || ''),
            date: item.created, members: Array.from(handlers.get(item.id)?.values() ?? []),
        };
    }
    if (kind === 'bugCycle' || kind === 'bugDaily' || kind === 'taskEffort')
        return reviewMetric(kind, data, window, view, filter, { taskRow, bugRow });
    const recommended = recommendedMetric(kind, data, view, filter, branch, { requirementRow, taskRow, bugRow });
    if (recommended) return recommended;
    const inPeriod = (date: string) => window === 0 || (date <= today && date >= shift(today, 1 - window));
    const taskSeries = [series('已逾期', 'red'), series('有截止日未逾期', 'blue'), series('缺截止日', 'yellow')];
    const ownerLabel = (owner: string | null, name: string | null) =>
        name || (owner ? '成员 ' + owner.slice(0, 8) : '无经办人');
    switch (kind) {
        case 'progress': {
            model.total = requirements.length;
            for (const label of ['进行中', '挂起', '已完成', '已终止']) group(label);
            for (const r of requirements)
                group(states[r.status] || r.status || '未设置').cells[0].push(requirementRow(r, r.phase));
            break;
        }
        case 'releasePlan': {
            model.form = 'columns';
            model.series = [series('待登记', 'blue'), series('已登记', 'green')];
            const late: DetailRow[] = [],
                missing: DetailRow[] = [],
                finished: DetailRow[] = [];
            const start = range?.[0] ?? today;
            const end = range?.[1] ?? shift(today, Math.max(window - 1, 0));
            const limited = !!range || window > 0;
            const daily = limited && Date.parse(end) - Date.parse(start) < 31 * dayMs;
            if (daily) for (let day = start; day <= end; day = shift(day, 1)) group(day, day.slice(5));
            for (const r of requirements) {
                if (suspendedOnly && r.status !== 'SUSPENDED') continue;
                const item = requirementRow(
                    r,
                    [r.plan || '未排期', r.released ? '已登记发布' : '无发布登记'].join(' · '),
                );
                if (isCompleted(r.status) || r.status === 'TERMINATED') finished.push(item);
                else if (!r.released) {
                    if (!r.plan) missing.push(item);
                    else if (r.plan < today) late.push(item);
                }
                if (!r.plan || (limited && (r.plan < start || r.plan > end))) continue;
                const date = daily ? r.plan : week(r.plan);
                group(date, daily ? date.slice(5) : date + ' 周').cells[Number(!!r.released)].push(item);
                model.total++;
            }
            model.lists = [
                { label: '已过计划日待确认', rows: late },
                { label: '待排期', rows: missing },
                { label: '已完成或终止', rows: finished },
            ];
            model.note = daily ? '按计划日统计' : '按计划周统计';
            model.empty = '窗口内暂无上线计划';
            break;
        }
        case 'assignment':
        case 'backlog': {
            const matrix = kind === 'assignment';
            model.form = matrix ? 'matrix' : 'bars';
            model.series = matrix ? [series('有排期', 'green'), series('无排期', 'yellow')] : taskSeries;
            const pending = tasks.filter(t => t.status === 'pending' || t.status === 'in_progress');
            model.total = pending.length;
            if (matrix) {
                group('有经办人');
                group('无经办人');
            }
            if (matrix) model.note = '按任务截止日判断排期';
            let dueToday = 0;
            for (const t of pending) {
                const g = matrix
                    ? group(t.owner ? '有经办人' : '无经办人')
                    : group(t.owner || 'none', ownerLabel(t.owner, t.name));
                if (!matrix && t.owner) g.member = member(t.owner, t.name, t.avatar);
                const index = matrix ? Number(!t.due) : !t.due ? 2 : t.due < today ? 0 : 1;
                g.cells[index].push(taskRow(t));
                if (t.due === today) dueToday++;
            }
            if (!matrix) model.note = '今天到期 ' + dueToday + ' 项';
            break;
        }
        case 'bugRequirements':
        case 'bugOwners': {
            const byOwner = kind === 'bugOwners';
            const open = bugs.filter((b) => b.status !== 'closed');
            model.total = open.length;
            model.unit = '个';
            if (byOwner) model.series = [series('高严重度（P0/P1）', 'red'), series('其他严重度', 'grey')];
            for (const b of open) {
                const item = bugRow(b, severities[b.severity ?? ''] || '未定级');
                if (byOwner) {
                    const people = item.members?.length ? item.members : [undefined];
                    for (const person of people) {
                        const g = group(person?.userId ?? 'none', person?.label ?? '无经办人');
                        g.member = person;
                        if (!severities[b.severity ?? '']) g.ungradedBugs = (g.ungradedBugs ?? 0) + 1;
                        g.cells[b.severity === 'blocker' || b.severity === 'critical' ? 0 : 1].push(item);
                    }
                } else {
                    const r = requirementsById.get(b.requirement || '');
                    group(
                        r?.id || (b.linked ? 'external' : 'none'),
                        r?.title || (b.linked ? '关联需求不在可见清单' : '未关联需求'),
                    ).cells[0].push(item);
                }
            }
            break;
        }
        case 'cycle': {
            model.form = 'columns';
            const labels = ['不足 1 天', '1–<3 天', '3–<7 天', '7–<14 天', '14–<30 天', '30 天及以上'];
            for (const label of labels) group(label);
            const durations: number[] = [],
                invalid: DetailRow[] = [];
            for (const r of requirements) {
                if (!isCompleted(r.status)) continue;
                if (r.completed && !inPeriod(localDay(r.completed))) continue;
                const days = (Date.parse(r.completed ?? '') - Date.parse(r.created)) / dayMs;
                if (!Number.isFinite(days) || days < 0) {
                    invalid.push(requirementRow(r, '缺少有效起止时间'));
                    continue;
                }
                const index = [1, 3, 7, 14, 30, Infinity].findIndex((n) => days < n);
                group(labels[index]).cells[0].push(requirementRow(r, days.toFixed(1) + ' 天'));
                durations.push(days);
            }
            durations.sort((a, b) => a - b);
            const n = durations.length;
            model.total = n;
            model.note = '按完成日期';
            if (n)
                model.note =
                    '中位数 ' +
                    ((durations[Math.floor((n - 1) / 2)] + durations[Math.floor(n / 2)]) / 2).toFixed(1) +
                    ' 天';
            if (invalid.length) model.lists = [{ label: '时间异常或缺失', rows: invalid }];
            model.empty = '本期暂无完成样本';
            break;
        }
        case 'discovery': {
            model.form = 'matrix';
            model.unit = '个';
            const selected = bugs.filter((b) => inPeriod(localDay(b.created)));
            const cols = Object.values(severities);
            if (selected.some((b) => !severities[b.severity ?? ''])) cols.push('其他／未设置');
            model.series = cols.map((s) => series(s, s === '其他／未设置' ? 'grey' : 'blue'));
            for (const b of selected) {
                const severity = severities[b.severity ?? ''] || '其他／未设置';
                const phase = bugDiscoveryPhaseLabel(b.phase ?? '');
                group(phase).cells[cols.indexOf(severity)].push(bugRow(b, phase + ' · ' + severity));
            }
            model.total = selected.length;
            model.empty = '本期暂无登记 Bug';
            break;
        }
    }
    model.groups = Array.from(groups.values());
    const count = (g: MetricGroup) => g.cells.reduce((n, c) => n + c.length, 0);
    if (['backlog', 'bugOwners', 'bugRequirements'].includes(kind))
        model.groups.sort((a, b) => count(b) - count(a) || a.label.localeCompare(b.label, 'zh'));
    if (kind === 'releasePlan') model.groups.sort((a, b) => a.key.localeCompare(b.key));
    return model;
}
