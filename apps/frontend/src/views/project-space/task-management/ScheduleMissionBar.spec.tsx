import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { ScheduleMissionBar } from '../resource-calendar/ScheduleMissionBar';

afterEach(() => vi.unstubAllGlobals());

test('临时任务条显示状态，悬停展示执行人与排期，点击打开详情', async () => {
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    const open = vi.fn();
    render(<ScheduleMissionBar mission={{ missionId: 'm1', title: '临时任务测试', status: 'pending', plannedStart: '2026-09-21', plannedEnd: '2026-09-30' }} person={{ userId: 'u1', username: '执行人名字' }} style={{ left: 0, width: 200 }} onOpen={open} />);
    const bar = screen.getByRole('button', { name: '临时任务测试' });
    expect(bar.textContent).toContain('待处理');
    expect(bar.className).toContain('resource-calendar-mission-bar');
    expect(bar.hasAttribute('title')).toBe(false);
    fireEvent.mouseEnter(bar);
    expect(await screen.findByText('执行人名字')).toBeTruthy();
    expect(screen.getByText('2026/09/21 - 2026/09/30')).toBeTruthy();
    fireEvent.click(bar);
    expect(open).toHaveBeenCalledWith('m1');
});
