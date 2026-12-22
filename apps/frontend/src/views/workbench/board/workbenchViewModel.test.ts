import { describe, expect, it } from 'vitest';
import type { BoardCard } from '@/api/workbenchApi';
import { canSchedule, calendarDatesOf, datesOf, dragDates, layoutWeek, layoutWeekPreview, periodWeeks } from './workbenchViewModel';

const card: BoardCard = { id: 'a', kind: 'task', title: '交付', status: 'pending', priority: 'P2', hasMaterials: false, assignee: { id: 'u', name: '人' }, updatedAt: 'v1' };
const days = periodWeeks('2026-11-11', false)[0];

describe('日历使用看板顺序和业务日期', () => {
    const items = [
        { card, start: days[1], end: days[1] },
        { card: { ...card, id: 'b' }, start: '2026-11-01', end: '2026-11-18' },
        { card: { ...card, id: 'c' }, start: '', end: days[1] },
        { card: { ...card, id: 'd', priority: 'P0' }, start: days[0], end: days[4] },
    ];
    it.each([true, false])('跨周、单日及仅截止日按原始顺序放入重叠日期（month=%s）', month => {
        const result = layoutWeek(items, days, month);
        for (let i = 0; i < 7; i++) {
            const expected = i === 1 ? ['a','b','c','d'] : i <= 4 ? ['b','d'] : ['b'];
            expect(result.byDay[i].map(item => item.card.id)).toEqual(expected);
            expect(result.segments.filter(s => s.from <= i && s.to >= i).sort((a,b) => a.lane-b.lane).map(s => s.item.card.id))
                .toEqual(month ? expected.slice(0,3) : expected);
        }
    });
    it('生成完整的跨年周和月，按上海日期移动，保留缺失边界与持续时长', () => {
        expect(periodWeeks('2026-11-01', true).flat()).toHaveLength(42);
        expect(periodWeeks('2027-01-01', false)[0][0]).toBe('2026-12-28');
        const item = { ...card, scheduleStart: '2026-11-10T16:00:00Z', scheduleEnd: '2026-11-13T15:59:59Z' };
        expect(dragDates(item,'move',days[3],days[5])).toEqual({start:'2026-11-13',end:'2026-11-15'});
        expect(dragDates(item,'start',days[2],days[6])).toEqual({start:days[4],end:days[4]});
        expect(dragDates({ ...card, scheduleStart: days[1] },'move',days[1],days[3])).toEqual({start:days[3],end:''});
        expect(dragDates(card,'schedule','',days[0])).toEqual({start:days[0],end:days[0]});
        expect(dragDates({ ...card, taskKind:'operation' },'schedule','',days[0])).toEqual({start:'',end:days[0]});
        expect(datesOf({ ...item,taskKind:'operation' }).start).toBe('');
    });
    it('按实际类型、状态和权限决定可排期性', () => {
        for(const props of [{ kind:'bug' }, { workItemType:'review' }, { status:'completed' }, { source:'independent',canEdit:false }] as const)
            expect(canSchedule({...card,...props})).toBe(false);
        expect(canSchedule({...card,source:'independent',status:'completed',canEdit:true})).toBe(true);
    });
});


describe('日历拖动让位', () => {
    const items = [
        { card, start: days[1], end: days[2] },
        { card: { ...card, id: 'b' }, start: days[3], end: days[4] },
        { card: { ...card, id: 'c' }, start: days[3], end: days[4] },
        { card: { ...card, id: 'd' }, start: days[3], end: days[4] },
    ];
    it.each([false, true])('预览扩展占用相邻日期，其他任务依次下移且排期不变（month=%s）', month => {
        const original = JSON.stringify(items);
        const layout = layoutWeekPreview(items, days, month, { card, dates: { start: days[1], end: days[4] } });
        expect(layout.segments.find(s => s.item.card.id === 'a')?.lane).toBe(0);
        expect(layout.segments.filter(s => s.item.card.id !== 'a').map(s => s.lane)).toEqual([1, 2, 3]);
        expect(layout.lanes).toBe(4);
        for (const a of layout.segments) for (const b of layout.segments) {
            if (a === b || a.lane !== b.lane) continue;
            expect(a.to < b.from || b.to < a.from).toBe(true);
        }
        expect(JSON.stringify(items)).toBe(original);
        const restored = layoutWeekPreview(items, days, month);
        expect(restored.segments.filter(s => s.item.card.id === 'b').every(s => s.lane === 0)).toBe(true);
    });
    it('整条移动和从未排期拖入，同样预留位置，不改邻居日期', () => {
        const result = layoutWeekPreview(items, days, false, { card: { ...card, id: 'new' }, dates: { start: days[3], end: days[4] } });
        expect(result.segments.find(s => s.item.card.id === 'new')?.lane).toBe(0);
        expect(result.segments.find(s => s.item.card.id === 'b')?.lane).toBe(1);
        expect(result.segments.find(s => s.item.card.id === 'b')?.item.start).toBe(days[3]);
    });
});

it('BUG 创建日按业务时区转换为单日，不使用排期或更新日期代替创建时间', () => {
    const bug: BoardCard = { ...card, kind: 'bug', createdAt: '2026-11-10T16:30:00Z', scheduleStart: '2026-11-01', scheduleEnd: '2026-11-20' };
    expect(calendarDatesOf(bug)).toEqual({ start: '2026-11-11', end: '2026-11-11' });
    expect(calendarDatesOf({ ...bug, createdAt: undefined })).toEqual({ start: '', end: '' });
    expect(calendarDatesOf({ ...bug, createdAt: 'invalid' })).toEqual({ start: '', end: '' });
    expect(calendarDatesOf({ ...card, scheduleEnd: '2026-11-11' })).toEqual({ start: '', end: '2026-11-11' });
});
