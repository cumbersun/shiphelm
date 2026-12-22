import type { CardDetail, Requirement, WorkflowCardState, WorkItem } from '@/types/requirementWorkflow';
import { buildRequirementActiveRoleKeys, isTranslationFlowCard, shouldShowRequirementFlowCard } from '@/views/requirement-lifecycle/flowVisibility';
import { buildRequirementReviewFlowNodes, filterWorkItemsForFlowSelection } from '@/views/requirement-lifecycle/requirementReviewFlow';
import { formatRequirementListTime } from './requirementListPresentation';

export type PreviewNode = WorkflowCardState & { key: string; phase: string; reviewType?: string };
/** 启动阶段创建即流转、不生成任务，预览不展示人员排期。 */
export const isStartPreviewNode = (node: PreviewNode) => !node.reviewType && node.phase === 'START';
const finished = (status: string) => ['done', 'completed', 'skipped', 'terminated'].includes(status);

/** Same visible-node order as the status projection; reviews can keep a completed anchor blocking. */
export function buildStatusPreviewNodes(requirement: Requirement, items: WorkItem[]) {
    const roles = buildRequirementActiveRoleKeys(requirement);
    const cards: PreviewNode[] = (requirement.phases?.length
        ? requirement.phases.flatMap(phase => (phase.cards ?? []).map(card => ({
            ...requirement.cards[card.cardId || card.nodeCode || ''], ...card,
            phaseOrder: phase.phaseOrder, phase: phase.phaseCode,
            key: card.cardId || card.nodeCode || card.requirementNodeId || card.nodeId || card.id || '',
        })))
        : Object.entries(requirement.cards).map(([key, card]) => ({ ...card, key, phase: card.phaseCode || '' })))
        .filter(card => card.key && !isTranslationFlowCard(card) && shouldShowRequirementFlowCard(card, roles))
        .sort((a, b) => (a.phaseOrder ?? 0) - (b.phaseOrder ?? 0) || (a.sortOrder ?? 0) - (b.sortOrder ?? 0)
            || (a.requirementNodeId || a.key).localeCompare(b.requirementNodeId || b.key));
    const reviews = buildRequirementReviewFlowNodes(items, Object.fromEntries(cards.map(card => [card.nodeCode || card.key, card.status])));
    const nodes = cards.flatMap(card => [card, ...reviews.filter(review => review.anchorNodeCode === (card.nodeCode || card.key)).map(review => ({
        ...card, key: review.id, title: review.title, status: review.status, reviewType: review.reviewType,
    }))]);
    // A terminal requirement has no currently executing node: show its last relevant position without inventing activity.
    const currentIndex = requirement.status === 'completed' ? nodes.length - 1
        : requirement.status === 'terminated' ? Math.max(0, nodes.findIndex(node => node.status === 'terminated'))
        : nodes.findIndex(node => !finished(node.status));
    const index = currentIndex < 0 ? Math.max(0, nodes.length - 1) : currentIndex;
    return { nodes: nodes.slice(Math.max(0, index - 1), index + 3), currentKey: nodes[index]?.key };
}

export type PreviewRange = { start?: string; end?: string; title?: string; status?: string; completedAt?: string; invalidDate?: boolean };
export type PreviewPerson = { id: string; name: string; avatarUrl?: string; ranges: PreviewRange[] };
// Calendar dates and timestamp instants share the list's explicit UTC+08:00 display contract.
const present = (value: unknown) => value != null && String(value).trim() !== '';
function normalizedDate(value: unknown) {
    if (typeof value === 'string') {
        const datePart = value.trim().match(/^(\d{4}-\d{2}-\d{2})(?:$|[T ])/);
        if (datePart && (!Number.isFinite(dayNumber(datePart[1])) || new Date(dayNumber(datePart[1]) * 86400000).toISOString().slice(0, 10) !== datePart[1])) return undefined;
    }
    return formatRequirementListTime(value);
}
const range = (start: unknown, end: unknown, title?: string, status?: string, completedAt?: unknown): PreviewRange => {
    const first = normalizedDate(start), last = normalizedDate(end);
    return { start: first, end: last, title, status, completedAt: formatRequirementListTime(completedAt, true),
        invalidDate: (present(start) && !first) || (present(end) && !last) || Boolean(first && last && first > last) };
};
export function buildPreviewPeople(requirement: Requirement, node: PreviewNode, detail: CardDetail | undefined, items: WorkItem[]) {
    const people = new Map<string, PreviewPerson>();
    const known = requirement.members?.flatMap(role => role.users) ?? [];
    const add = (id: string | undefined, name?: string, avatarUrl?: string) => {
        if (!id) return undefined;
        let person = people.get(id);
        if (!person) {
            const user = known.find(user => user.userId === id || user.id === id);
            person = { id, name: name || user?.username || '未命名成员', avatarUrl: avatarUrl || user?.avatarUrl, ranges: [] };
            people.set(id, person);
        } else {
            if (name) person.name = name;
            if (avatarUrl) person.avatarUrl = avatarUrl;
        }
        return person;
    };
    if (!node.reviewType) {
        for (const id of node.participantUserIds ?? []) add(id);
        if (detail?.assignee) add(detail.assignee.id, detail.assignee.username, detail.assignee.avatarUrl);
        for (const member of detail?.memberProgress?.members ?? []) add(member.userId, member.username);
        for (const schedule of detail?.schedules ?? []) {
            const member = detail?.memberProgress?.members.find(member => member.userId === schedule.assigneeUserId);
            add(schedule.assigneeUserId, schedule.assignee?.username, schedule.assignee?.avatarUrl)?.ranges.push(range(schedule.plannedStartAt, schedule.plannedEndAt, undefined, member?.partStatus, member?.completedAt));
        }
    }
    const tasks = node.reviewType ? filterWorkItemsForFlowSelection(items, undefined, node.reviewType)
        : items.filter(item => item.workItemType !== 'review' && (item.requirementNodeId === node.requirementNodeId || item.nodeCode === (node.nodeCode || node.key) || item.extra?.cardId === node.key));
    const taskOwners = new Set<string>();
    for (const task of tasks) {
        const person = add(task.assigneeUserId, task.assigneeName, task.assigneeAvatarUrl);
        if (!person) continue;
        // Work-item dates are authoritative; don't substitute node dates for an unscheduled personal task.
        if (!taskOwners.has(person.id)) { person.ranges = []; taskOwners.add(person.id); }
        person.ranges.push(range(task.plannedStartAt, task.plannedEndAt, task.title, task.status, task.completedAt));
    }
    const nodeRange = !node.reviewType && detail && (detail.plannedStartAt || detail.plannedEndAt)
        ? range(detail.plannedStartAt, detail.plannedEndAt, '节点排期') : undefined;
    return { people: [...people.values()], nodeRange };
}

export const dayNumber = (date: string) => Date.parse(`${date}T00:00:00Z`) / 86400000;
export function previewDateLabel(ranges: PreviewRange[], full = false) {
    if (ranges.some(invalidPreviewRange)) return '日期异常';
    const starts = ranges.flatMap(item => item.start ? [item.start] : []).sort();
    const ends = ranges.flatMap(item => item.end ? [item.end] : []).sort();
    const start = starts[0], end = ends[ends.length - 1];
    const short = (date: string) => full || (start && end && start.slice(0, 4) !== end.slice(0, 4)) ? date : date.slice(5).replace('-', '/');
    const label = start && end ? start === end ? short(start) : `${short(start)}—${short(end)}` : start ? `开始 ${short(start)} · 结束未定` : end ? `截止 ${short(end)}` : '未排期';
    return `${label}${(start || end) && ranges.some(item => !item.start && !item.end) ? ' · 含未排期' : ''}`;
}
export function previewTimeAxis(people: PreviewPerson[], now = Date.now(), mode: 'recent' | 'all' = 'all') {
    const dates = people.flatMap(person => person.ranges.filter(item => !invalidPreviewRange(item)).flatMap(item => [item.start, item.end].filter((date): date is string => Boolean(date)))).sort();
    if (!dates.length) return undefined;
    const today = dayNumber(formatRequirementListTime(now)!);
    const dateAt = (day: number) => new Date(day * 86400000).toISOString().slice(0, 10);
    const first = mode === 'recent' ? dateAt(today - 7) : dates[0];
    const last = mode === 'recent' ? dateAt(today + 21) : dates[dates.length - 1];
    const min = dayNumber(first), max = dayNumber(last) + 1;
    return { first, last, position: (date: string) => (dayNumber(date) - min) / (max - min) * 100,
        endPosition: (date: string) => (dayNumber(date) + 1 - min) / (max - min) * 100,
        todaySide: today < min ? 'before' as const : today >= max ? 'after' as const : undefined,
        todayDate: formatRequirementListTime(now)!,
        today: today >= min && today < max ? (today - min + 0.5) / (max - min) * 100 : undefined };
}

type PreviewSegment = { left: number; right: number; point: boolean; outside?: 'before' | 'after'; clippedStart: boolean; clippedEnd: boolean; tone: PreviewTiming['tone']; count: number };
/** Compact schedule coverage, not task completion: merge overlaps and keep off-window work as edge dots. */
export function previewTimelineSegments(ranges: PreviewRange[], axis: NonNullable<ReturnType<typeof previewTimeAxis>>, now = Date.now()) {
    const segments: PreviewSegment[] = ranges.filter(item => !invalidPreviewRange(item) && (item.start || item.end)).map(item => {
        const start = axis.position((item.start || item.end)!);
        const end = item.start && item.end ? axis.endPosition(item.end) : start;
        const outside = end <= 0 && start < 0 ? 'before' : start >= 100 ? 'after' : undefined;
        return { left: Math.max(0, Math.min(100, start)), right: Math.max(0, Math.min(100, end)),
            point: Boolean(outside || !item.start || !item.end), outside,
            clippedStart: !outside && start < 0, clippedEnd: !outside && end > 100,
            tone: previewRangeTiming(item, now).tone, count: 1 };
    });
    const rank: PreviewTiming['tone'][] = ['overdue', 'active', 'pending', 'future', 'unknown', 'completed', 'muted', 'invalid'];
    const result: PreviewSegment[] = [];
    for (const segment of segments.sort((a, b) => a.left - b.left || b.right - a.right)) {
        const previous = result[result.length - 1];
        if (previous && previous.outside === segment.outside && (segment.outside || segment.left < previous.right || (segment.point && previous.point && segment.left === previous.left))) {
            previous.right = Math.max(previous.right, segment.right);
            previous.point = previous.point && segment.point;
            previous.clippedStart ||= segment.clippedStart;
            previous.clippedEnd ||= segment.clippedEnd;
            previous.count += segment.count;
            if (rank.indexOf(segment.tone) < rank.indexOf(previous.tone)) previous.tone = segment.tone;
        } else result.push({ ...segment });
    }
    return result;
}

/** Invalid/missing dates never imply completion or overdue. End dates include the whole business day. */
export function invalidPreviewRange(item: PreviewRange) {
    const valid = (date: string) => /^\d{4}-\d{2}-\d{2}$/.test(date) && Number.isFinite(dayNumber(date))
        && new Date(dayNumber(date) * 86400000).toISOString().slice(0, 10) === date;
    return Boolean(item.invalidDate || (item.start && !valid(item.start)) || (item.end && !valid(item.end)) || (item.start && item.end && item.start > item.end));
}
export type PreviewTiming = { tone: 'completed' | 'muted' | 'overdue' | 'active' | 'pending' | 'future' | 'unknown' | 'invalid'; label: string };
export function previewRangeTiming(item: PreviewRange, now = Date.now()): PreviewTiming {
    if (item.status === 'completed' || item.status === 'done') return { tone: 'completed', label: '已完成' };
    if (['skipped', 'terminated', 'cancelled', 'canceled'].includes(item.status || '')) return { tone: 'muted', label: item.status === 'skipped' ? '已跳过' : '已取消' };
    if (invalidPreviewRange(item)) return { tone: 'invalid', label: '日期异常' };
    const active = ['in_progress', 'running', 'active'].includes(item.status || '');
    const known = active || item.status === 'pending';
    if (!known) return { tone: 'unknown', label: item.start || item.end ? '状态未知' : '' };
    const today = dayNumber(formatRequirementListTime(now)!);
    const untilEnd = item.end ? dayNumber(item.end) - today : undefined;
    if (untilEnd !== undefined && untilEnd < 0) return { tone: 'overdue', label: `逾期 ${-untilEnd} 天` };
    if (active) return { tone: 'active', label: untilEnd === 0 ? '进行中 · 今天截止' : untilEnd === 1 ? '进行中 · 明天截止' : '进行中' };
    if (item.start && dayNumber(item.start) > today) return { tone: 'future', label: `${dayNumber(item.start) - today} 天后开始` };
    return { tone: 'pending', label: untilEnd === 0 ? '待开始 · 今天截止' : untilEnd === 1 ? '待开始 · 明天截止' : '待开始' };
}
export function previewPersonTiming(ranges: PreviewRange[], now = Date.now()): PreviewTiming {
    const states = ranges.map(item => previewRangeTiming(item, now));
    if (states.length === 1) return states[0];
    const overdue = states.filter(state => state.tone === 'overdue').length;
    if (overdue) return { tone: 'overdue', label: `${overdue} 项逾期` };
    if (ranges.some(invalidPreviewRange)) return { tone: 'invalid', label: '日期异常' };
    if (states.length && states.every(state => state.tone === 'completed')) return { tone: 'completed', label: '已完成' };
    if (states.some(state => state.tone === 'active')) return { tone: 'active', label: '进行中' };
    if (states.length && states.every(state => state.tone === 'future')) return { tone: 'future', label: states.reduce((first, state) => parseInt(state.label) < parseInt(first.label) ? state : first).label };
    if (states.length && states.every(state => state.label === states[0].label)) return states[0];
    return { tone: 'unknown', label: states.length ? '多项任务' : '' };
}
