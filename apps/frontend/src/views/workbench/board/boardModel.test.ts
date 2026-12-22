import { describe, expect, it } from 'vitest';
import type { BoardCard } from '@/api/workbenchApi';
import { canMoveCard, formatSchedule, isWorkbenchCardOverdue, toDateInput } from './boardModel';

describe('workbench board transition model', () => {
    it('allows only the PRD manual transitions', () => {
        expect(canMoveCard('pending', 'in_progress')).toBe(true);
        expect(canMoveCard('pending', 'completed')).toBe(true);
        expect(canMoveCard('in_progress', 'completed')).toBe(true);
        expect(canMoveCard('pending_review', 'completed')).toBe(true);

        expect(canMoveCard('pending', 'pending_review')).toBe(false);
        expect(canMoveCard('in_progress', 'pending')).toBe(false);
        expect(canMoveCard('completed', 'in_progress')).toBe(false);
        expect(canMoveCard('completed', 'completed')).toBe(false);
    });

    it('formats schedule ranges and date input values', () => {
        expect(formatSchedule('2026-08-23T16:00:00Z', '2026-08-28T15:59:59Z')).toBe('08/24 - 08/28');
        expect(formatSchedule()).toBe('设置排期');
        expect(toDateInput('2026-08-24T00:00:00Z')).toBe('2026-08-24');
        expect(toDateInput('2026-08-23T16:00:00Z')).toBe('2026-08-24');
        expect(toDateInput('2026-08-24T00:00:00+08:00')).toBe('2026-08-24');
    });

    it('formats single-ended schedules with empty date inputs', () => {
        expect(formatSchedule('', '2026-10-14T15:59:59Z')).toBe('10/14');
        expect(formatSchedule(undefined, '2026-10-14T15:59:59Z')).toBe('10/14');
        expect(formatSchedule('2026-10-13T16:00:00Z', '')).toBe('10/14');
        expect(formatSchedule('', '')).toBe('设置排期');
    });

    it('marks active tasks overdue by hint or schedule day while excluding completed work', () => {
        const card: BoardCard = {
            id: 'work-1', kind: 'task', title: '任务', priority: 'P1', status: 'pending', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };

        expect(isWorkbenchCardOverdue({ ...card, scheduleEnd: '2026-08-30T15:59:59Z' }, '2026-08-31')).toBe(true);
        expect(isWorkbenchCardOverdue({ ...card, scheduleStart: '2026-08-31T00:00:00Z' }, '2026-08-31')).toBe(false);
        expect(isWorkbenchCardOverdue({ ...card, overdueHint: true }, '2026-08-31')).toBe(true);
        expect(isWorkbenchCardOverdue({ ...card, status: 'completed', overdueHint: true }, '2026-08-31')).toBe(false);
    });

    it('shows only the deadline for operation tasks without changing ordinary schedules', () => {
        const start = '2026-10-12T00:00:00Z';
        const end = '2026-10-18T15:59:59Z';
        expect(formatSchedule(start, '2026-10-17T16:00:00Z', 'operation')).toBe('10-18 完成');
        for (const value of [undefined, null, '', start]) {
            expect(formatSchedule(value, end, 'operation')).toBe('10-18 完成');
        }
        for (const value of [undefined, null, '']) {
            expect(formatSchedule(start, value, 'operation')).toBe('设置排期');
            expect(formatSchedule(undefined, value, 'operation')).toBe('设置排期');
        }
        expect(formatSchedule(start, end, 'delivery')).toBe('10/12 - 10/18');
        expect(formatSchedule(start, undefined)).toBe('10/12');
        expect(formatSchedule(undefined, end)).toBe('10/18');
    });

    it('only marks a bug overdue when the backend supplies an overdue hint', () => {
        const bug: BoardCard = {
            id: 'bug-1', kind: 'bug', title: '缺陷', priority: 'P1', status: 'pending', hasMaterials: false,
            scheduleEnd: '2026-08-01T23:59:59Z', updatedAt: '2026-08-24T00:00:00Z',
            assignee: { id: 'user-1', name: 'Hankin' },
        };

        expect(isWorkbenchCardOverdue(bug, '2026-08-31')).toBe(false);
        expect(isWorkbenchCardOverdue({ ...bug, overdueHint: true }, '2026-08-31')).toBe(true);
    });
});

describe('independent task status boundary', () => {
    it('allows manual transitions only when explicitly identified as independent', () => {
        expect(canMoveCard('in_progress', 'pending_review', 'independent')).toBe(false);
        expect(canMoveCard('in_progress', 'completed', 'independent')).toBe(true);
        expect(canMoveCard('completed', 'pending', 'independent')).toBe(false);
        expect(canMoveCard('in_progress', 'pending_review')).toBe(false);
    });
});

describe('operation task status boundary', () => {
    it('only allows moving an operation task to completed', () => {
        expect(canMoveCard('pending', 'completed', undefined, 'operation')).toBe(true);
        expect(canMoveCard('pending', 'in_progress', undefined, 'operation')).toBe(false);
        expect(canMoveCard('pending', 'pending_review', undefined, 'operation')).toBe(false);
        expect(canMoveCard('in_progress', 'completed', undefined, 'operation')).toBe(true);
    });
});
