import { fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { Project, ProjectScheduleRequirement } from '@/api/requirementApi';
import { ProjectScheduleTab } from './projectGanttView';
import { flushSvarGanttLayout, stubSvarGanttDom } from './projectGanttTestEnv';

const schedule = vi.hoisted(() => ({ requirements: [] as ProjectScheduleRequirement[] }));
vi.mock('@/api/requirementApi', () => ({
    useProjectScheduleQuery: () => ({ data: schedule, isFetching: false }),
}));
vi.mock('@/ui', async () => import('@/ui/SectionHeaderTitle'));

beforeEach(() => {
    stubSvarGanttDom();
    schedule.requirements = Array.from({ length: 20 }, (_, index) => ({
        id: `req-${index}`,
        title: `需求 ${index}`,
        plannedStartAt: '2026-10-01',
        plannedEndAt: '2026-10-20',
        nodeSchedules: [{ nodeId: `node-${index}`, nodeTitle: `开发节点 ${index}` }],
    }));
});

afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
});

it('keeps the header and all rows in one keyboard-accessible chart scroll region', async () => {
    render(<ProjectScheduleTab project={{ id: 'project-1' } as Project} active onOpenRequirement={vi.fn()} />);
    await flushSvarGanttLayout();
    const chart = screen.getByRole('region', { name: '项目甘特图' });
    expect(screen.queryByText('项目甘特图', { exact: true })).toBeNull();
    expect(chart.tabIndex).toBe(0);
    expect(within(chart).getByText('需求/节点')).toBeTruthy();
    expect(within(chart).getByText('第40周 9/28 - 10/4')).toBeTruthy();
    expect(within(chart).getByRole('button', { name: '需求 19' })).toBeTruthy();

    fireEvent.click(within(chart).getByRole('button', { name: '收起需求排期节点' }));
    await flushSvarGanttLayout();
    expect(within(chart).queryByText('开发节点 0')).toBeNull();
    fireEvent.click(within(chart).getAllByRole('button', { name: '展开需求排期节点' })[0]);
    await flushSvarGanttLayout();
    expect(within(chart).getByText('开发节点 0')).toBeTruthy();
    expect(screen.getByRole('region', { name: '项目甘特图' })).toBe(chart);
    expect(within(chart).getByText('需求/节点')).toBeTruthy();
});

it('retains requirement navigation and the existing empty state', async () => {
    const onOpen = vi.fn();
    const { rerender } = render(<ProjectScheduleTab project={{ id: 'project-1' } as Project} active onOpenRequirement={onOpen} />);
    await flushSvarGanttLayout();
    fireEvent.click(screen.getByRole('button', { name: '需求 19' }));
    expect(onOpen).toHaveBeenCalledWith('req-19', schedule.requirements.map(item => item.id));

    schedule.requirements = [];
    rerender(<ProjectScheduleTab project={{ id: 'project-1' } as Project} active onOpenRequirement={onOpen} />);
    expect(screen.queryByRole('region', { name: '项目甘特图' })).toBeNull();
    expect(screen.getByText('暂无关联需求，无法生成项目排期')).toBeTruthy();
});

it('renders schedule ranges, unscheduled nodes, weekends and the today marker on the SVAR timeline', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date(2026, 9, 1));
    render(<ProjectScheduleTab project={{ id: 'project-1' } as Project} active onOpenRequirement={vi.fn()} />);
    await flushSvarGanttLayout();
    const chart = screen.getByRole('region', { name: '项目甘特图' });
    expect(within(chart).getAllByText('10.1-10.20').length).toBeGreaterThan(0);
    expect(within(chart).getByText('未排期')).toBeTruthy();
    expect(chart.querySelector('.wx-scale .project-gantt-today')?.textContent).toBe('1 四');
    expect(chart.querySelector('.wx-gantt-holidays .project-gantt-weekend')).toBeTruthy();
});
