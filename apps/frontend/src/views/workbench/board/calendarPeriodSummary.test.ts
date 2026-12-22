import { describe, expect, it } from 'vitest';
import type { BoardCard } from '@/api/workbenchApi';
import { calendarPeriodSummary } from './calendarPeriodSummary';

const card: BoardCard = { id: 'a', kind: 'task', title: '排期', status: 'pending', priority: 'P2', hasMaterials: false, assignee: { id: 'u', name: '人' }, updatedAt: 'v1' };
const item = (id: string, start: string, end = start) => ({ card: { ...card, id }, start, end });
describe('其他周期统计', () => {
    it('按事项去重，排除无日期和当前周重叠事项，跨周分布可重复但总数不重复', () => {
        const result = calendarPeriodSummary([
            item('past', '2026-10-26', '2026-11-08'), item('past', '2026-10-26', '2026-11-08'),
            item('overlap', '2026-11-01', '2026-11-30'), item('undated', ''),
            item('future', '', '2026-11-30'), item('near', '2026-11-16'),
        ], '2026-11-11', false);
        expect(result.outsideCount).toBe(3);
        expect(result.visibleCount).toBe(1);
        expect(result.before.map(p => [p.start, p.count])).toEqual([['2026-11-02', 1], ['2026-10-26', 1]]);
        expect(result.after.map(p => p.start)).toEqual(['2026-11-16', '2026-11-30']);
    });
    it('月视图按实际网格范围排除已展示事项，跨年月份可跳转', () => {
        const result = calendarPeriodSummary([item('spill', '2026-12-06'), item('future', '2026-12-30', '2027-01-02')], '2026-11-11', true);
        expect(result.visibleCount).toBe(1);
        expect(result.outsideCount).toBe(1);
        expect(result.after.map(p => [p.start, p.count])).toEqual([['2026-12-01', 1], ['2027-01-01', 1]]);
    });
    it('仅开始日作为单日展示，不统计反向日期', () => {
        const result = calendarPeriodSummary([item('start', '2026-11-02', ''), item('bad', '2026-11-20', '2026-11-01')], '2026-11-11', false);
        expect(result.outsideCount).toBe(1);
        expect(result.before[0].start).toBe('2026-11-02');
    });
});
