import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { WorkbenchCalendarView } from './WorkbenchCalendarView';
import { periodWeeks, today } from './workbenchViewModel';
import type { BoardCard } from '@/api/workbenchApi';

const days = periodWeeks(today(), false)[0];
const card: BoardCard = { id: 'resize', kind: 'task', title: '排期验证', status: 'pending', priority: 'P1',
    assignee: { id: 'u', name: '执行人' }, updatedAt: 'v1', hasMaterials: false, scheduleStart: days[1], scheduleEnd: days[3] };
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

function setup() {
    class TestPointerEvent extends MouseEvent {
        pointerId = 1;
        isPrimary = true;
    }
    vi.stubGlobal('PointerEvent', TestPointerEvent);
    const save = vi.fn().mockResolvedValue({ updatedAt: 'v2' });
    const view = render(<WorkbenchCalendarView scope="all" columns={[{ status: 'pending', count: 1,
        groups: [{ requirementTitle: '需求', cards: [card] }] }]} busy={false} save={save} onOpen={vi.fn()} />);
    const row = view.container.querySelector<HTMLElement>('[data-wbv-week]')!;
    vi.spyOn(row, 'getBoundingClientRect').mockReturnValue({ left: 0, top: 0, width: 700, height: 300, right: 700, bottom: 300, x: 0, y: 0, toJSON() {} });
    Object.defineProperty(document, 'elementFromPoint', { configurable: true, value: vi.fn(() => row) });
    return { ...view, save, bar: () => view.container.querySelector<HTMLElement>('.wbv-bar')! };
}
describe('日历拉伸预览', () => {
    it('结束边缘实时变宽，同一天内继续跟随指针，放手前不保存，Esc 恢复', () => {
        const { bar, save } = setup();
        fireEvent.pointerDown(bar().querySelector('.right')!, { clientX: 398, clientY: 80, button: 0 });
        fireEvent.pointerMove(window, { clientX: 525, clientY: 80 });
        expect(bar().style.gridColumn).toBe('2 / span 5');
        expect(bar().style.marginInlineEnd).toBe('79px');
        fireEvent.pointerMove(window, { clientX: 575, clientY: 80 });
        expect(bar().style.marginInlineEnd).toBe('29px');
        expect(save).not.toHaveBeenCalled();
        fireEvent.keyDown(window, { key: 'Escape' });
        expect(bar().style.gridColumn).toBe('2 / span 3');
        expect(bar().style.marginInlineEnd).toBe('');
        fireEvent.pointerUp(window, { clientX: 575, clientY: 80 });
        expect(save).not.toHaveBeenCalled();
    });
    it('开始边缘实时向前扩展，松手只保存一次并提供撤销', async () => {
        const { bar, save } = setup();
        fireEvent.pointerDown(bar().querySelector('.left')!, { clientX: 102, clientY: 80, button: 0 });
        fireEvent.pointerMove(window, { clientX: 20, clientY: 80 });
        expect(bar().style.gridColumn).toBe('1 / span 4');
        expect(bar().style.marginInlineStart).toBe('24px');
        expect(save).not.toHaveBeenCalled();
        fireEvent.pointerUp(window, { clientX: 20, clientY: 80 });
        await screen.findByText('排期已更新');
        expect(save).toHaveBeenCalledExactlyOnceWith(card, days[0] + 'T00:00:00+08:00', days[3] + 'T23:59:59+08:00');
        fireEvent.click(screen.getByRole('button', { name: '撤销' }));
        await waitFor(() => expect(save).toHaveBeenCalledTimes(2));
        expect(save).toHaveBeenLastCalledWith({ ...card, updatedAt: 'v2' }, card.scheduleStart, card.scheduleEnd);
    });
});
