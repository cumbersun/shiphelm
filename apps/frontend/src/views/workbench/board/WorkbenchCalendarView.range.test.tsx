import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { BoardCard } from '@/api/workbenchApi';
import { WorkbenchCalendarView } from './WorkbenchCalendarView';
import { rangeWeeks } from './workbenchViewModel';

beforeEach(() => { vi.useFakeTimers({ toFake: ['Date'] }); vi.setSystemTime(new Date('2026-11-11T04:00:00Z')); });
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });
const base: BoardCard = { id: 'overlap', kind: 'task', title: '跨范围任务', status: 'pending', priority: 'P2',
    hasMaterials: false, assignee: { id: 'u', name: '人' }, updatedAt: 'v1', scheduleStart: '2026-11-09', scheduleEnd: '2026-11-20' };
function setup() {
    const save = vi.fn();
    const cards: BoardCard[] = [base,
        { ...base, id: 'before', title: '范围之前', scheduleStart: '2026-11-09', scheduleEnd: '2026-11-09' },
        { ...base, id: 'after', title: '范围之后', scheduleStart: '2026-11-19', scheduleEnd: '2026-11-19' },
        { ...base, kind: 'bug', id: 'bug', title: '范围内 BUG', createdAt: '2026-11-10', scheduleStart: undefined, scheduleEnd: undefined },
    ];
    const view = render(<WorkbenchCalendarView scope="all" busy={false} save={save} onOpen={vi.fn()}
        columns={[{ status: 'pending', count: cards.length, groups: [{ requirementTitle: '需求', cards }] }]} />);
    return { ...view, save };
}
async function openPicker() {
    fireEvent.click(screen.getByRole('button', { name: /选择时间范围/ }));
    return within(within(await screen.findByRole('dialog')).getAllByRole('grid')[0]);
}
async function selectRange(start: string, end: string) {
    const calendar = await openPicker();
    fireEvent.click(calendar.getByRole('gridcell', { name: start }));
    fireEvent.click(calendar.getByRole('gridcell', { name: end }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
}
it('完整范围筛选日期与交叠事项，裁剪跨期任务，按相同天数翻页并可恢复周月', async () => {
    const { container, save } = setup();
    await selectRange('10', '18');
    expect(screen.getByRole('button', { name: /选择时间范围.*2026\/11\/10.*2026\/11\/18/ })).toBeTruthy();
    expect([...container.querySelectorAll<HTMLElement>('[data-date]')].map(n => n.dataset.date)).toEqual([
        '2026-11-10','2026-11-11','2026-11-12','2026-11-13','2026-11-14','2026-11-15','2026-11-16','2026-11-17','2026-11-18',
    ]);
    expect(screen.queryByRole('button', { name: /范围之前 ·/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /范围之后 ·/ })).toBeNull();
    expect(screen.getByRole('button', { name: /范围内 BUG.*创建于 2026-11-10/ })).toBeTruthy();
    const bars = screen.getAllByRole('button', { name: /跨范围任务 ·/ });
    expect(bars[0].style.gridColumn).toBe('2 / span 6');
    expect(bars[bars.length - 1].style.gridColumn).toBe('1 / span 3');
    expect(bars.every(bar => !bar.querySelector('.wbv-handle'))).toBe(true);
    expect(screen.getByRole('button', { name: '其他日期 · 2' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '下一时间段' }));
    expect(screen.getByRole('button', { name: /选择时间范围.*2026\/11\/19.*2026\/11\/27/ })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '上一时间段' }));
    fireEvent.click(screen.getByRole('button', { name: '月' }));
    expect(screen.getByRole('button', { name: '月' }).getAttribute('aria-pressed')).toBe('true');
    expect(container.querySelector('[data-range-start]')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '周' }));
    await selectRange('18', '20');
    fireEvent.click(screen.getByRole('button', { name: '今天' }));
    expect(screen.getByRole('button', { name: /选择时间范围.*9 日.*15 日/ })).toBeTruthy();
    expect(save).not.toHaveBeenCalled();
});
it('仅选开始日后 Esc 不应用，支持单日范围', async () => {
    const { container } = setup();
    const calendar = await openPicker();
    fireEvent.click(calendar.getByRole('gridcell', { name: '18' }));
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(container.querySelector('[data-range-start]')).toBeNull();
    await selectRange('10', '10');
    expect(container.querySelectorAll('[data-date]').length).toBe(1);
});
it('自定义范围空白格不能作为拖拽目标，不保存范围外排期', async () => {
    const { container, save } = setup();
    await selectRange('10', '12');
    class Pointer extends MouseEvent { pointerId = 1; isPrimary = true; }
    vi.stubGlobal('PointerEvent', Pointer);
    const row = container.querySelector<HTMLElement>('[data-wbv-week]')!;
    vi.spyOn(row, 'getBoundingClientRect').mockReturnValue({ left: 0, top: 0, width: 700, height: 300, right: 700, bottom: 300, x: 0, y: 0, toJSON() {} });
    Object.defineProperty(document, 'elementFromPoint', { configurable: true, value: vi.fn(() => row) });
    fireEvent.pointerDown(screen.getByRole('button', { name: /跨范围任务 ·/ }), { clientX: 150, clientY: 80, button: 0 });
    fireEvent.pointerMove(window, { clientX: 50, clientY: 80 });
    fireEvent.pointerUp(window, { clientX: 50, clientY: 80 });
    expect(save).not.toHaveBeenCalled();
    expect(container.querySelector('.wbv-ghost')).toBeNull();
});
it('跨年范围保持星期对齐且包含首尾日期', () => {
    const weeks = rangeWeeks({ start: '2026-12-30', end: '2027-01-05' });
    expect(weeks).toHaveLength(2);
    expect(weeks[0][0]).toBe('2026-12-28');
    expect(weeks[1][6]).toBe('2027-01-10');
});
