import { describe, expect, it } from 'vitest';
import type { BoardCard, BoardColumn } from '@/api/workbenchApi';
import type { BoardBugProgress } from '@/api/bugProgressTypes';
import { filterWorkbenchFocusColumns } from './workbenchViewModel';

const now = Date.parse('2026-11-20T10:00:00+08:00');
const task: BoardCard = { id: 'task', kind: 'task', title: '任务', status: 'pending', priority: 'P2', hasMaterials: false, assignee: { id: 'u', name: '用户' }, updatedAt: 'v1' };
function filter(cards: BoardCard[], at = now) {
    const columns: BoardColumn[] = [{ status: 'pending', count: cards.length, groups: [{ requirementId: 'r', requirementTitle: '需求', cards }] }];
    return filterWorkbenchFocusColumns(columns, at)[0];
}
function bug(deadlineAt?: string, props: Partial<BoardCard> = {}, state = 'VALID'): BoardCard {
    return { ...task, kind: 'bug', ...props, bugProgress: { calculationState: state, deadlineAt } as BoardBugProgress };
}

describe('工作台默认聚焦逾期和今天', () => {
    it.each([
        ['跨日排期', { scheduleStart: '2026-11-19', scheduleEnd: '2026-11-21' }, true],
        ['当天起止', { scheduleStart: '2026-11-20', scheduleEnd: '2026-11-20' }, true],
        ['UTC 转上海日期', { scheduleStart: '2026-11-19T16:00:00Z', scheduleEnd: '2026-11-20T15:59:59Z' }, true],
        ['未来排期', { scheduleStart: '2026-11-21', scheduleEnd: '2026-11-22' }, false],
        ['未排期', {}, false],
        ['仅今天开始', { scheduleStart: '2026-11-20' }, false],
        ['仅今天截止', { scheduleEnd: '2026-11-20', taskKind: 'operation' }, false],
        ['逾期截止', { scheduleEnd: '2026-11-19' }, true],
        ['现有开始日逾期口径', { scheduleStart: '2026-11-19' }, true],
        ['服务端标记逾期', { overdueHint: true }, true],
        ['已完成不再逾期', { status: 'completed', scheduleEnd: '2026-11-19', overdueHint: true }, false],
        ['已完成且排期覆盖今天', { status: 'completed', scheduleStart: '2026-11-20', scheduleEnd: '2026-11-21' }, true],
        ['独立任务', { source: 'independent', scheduleStart: '2026-11-20', scheduleEnd: '2026-11-21' }, true],
        ['无效排期', { scheduleStart: 'invalid', scheduleEnd: 'invalid' }, false],
    ] as const)('%s', (_label, props, expected) => {
        expect(filter([{ ...task, ...props }]).count).toBe(expected ? 1 : 0);
    });
    it('Bug 使用修复截止，失效判断与已完成 Bug 不纳入', () => {
        expect(filter([bug('2026-11-20T22:00:00+08:00')]).count).toBe(1);
        expect(filter([bug('2026-11-19T22:00:00+08:00')]).count).toBe(1);
        expect(filter([bug('2026-11-21T22:00:00+08:00')]).count).toBe(0);
        expect(filter([bug(undefined, { scheduleStart: '2026-11-19', scheduleEnd: '2026-11-20' })]).count).toBe(0);
        expect(filter([bug('invalid')]).count).toBe(0);
        expect(filter([bug('2026-11-19T22:00:00+08:00', { status: 'completed' })]).count).toBe(0);
        for (const state of ['UPDATING', 'DATA_ERROR', 'REMOVED']) expect(filter([bug('2026-11-19T22:00:00+08:00', {}, state)]).count).toBe(0);
    });
    it('次日零点截止属于当天 24:00，跨上海自然日重新计算', () => {
        expect(filter([bug('2026-11-21T00:00:00+08:00')]).count).toBe(1);
        const scheduled = { ...task, scheduleStart: '2026-11-21', scheduleEnd: '2026-11-21' };
        expect(filter([scheduled], Date.parse('2026-11-20T15:59:59Z')).count).toBe(0);
        expect(filter([scheduled], Date.parse('2026-11-20T16:00:00Z')).count).toBe(1);
    });
    it('去除空分组、重算数量，保留顺序且不修改原数据', () => {
        const a = { ...task, id: 'a', overdueHint: true };
        const b = { ...a, id: 'b' };
        const columns: BoardColumn[] = [{ status: 'pending', count: 3, groups: [
            { requirementId: 'empty', requirementTitle: '空', cards: [task] },
            { requirementId: 'keep', requirementTitle: '保留', cards: [b, a] },
        ] }];
        const original = JSON.stringify(columns);
        const result = filterWorkbenchFocusColumns(columns, now);
        expect(result[0].count).toBe(2);
        expect(result[0].groups.map(group => group.requirementId)).toEqual(['keep']);
        expect(result[0].groups[0].cards.map(card => card.id)).toEqual(['b', 'a']);
        expect(JSON.stringify(columns)).toBe(original);
    });
});
