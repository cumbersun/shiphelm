import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import { TaskRowsSkeleton, RelatedBugRowsSkeleton, ActivitySkeleton, GanttSkeleton, MetricsOverviewSkeleton, ReleaseListSkeleton, KnowledgeCardsSkeleton } from './ContentSkeletons';
import { ProjectScheduleTab } from '@/views/project-space/project-manage/detail/gantt/projectGanttView';
import { flushSvarGanttLayout, stubSvarGanttDom } from '@/views/project-space/project-manage/detail/gantt/projectGanttTestEnv';
import type { Project, ProjectScheduleResponse } from '@/api/requirementApi';
import dayjs from 'dayjs';
import { ScheduleBoardGrid } from '@/views/project-space/resource-calendar/ScheduleBoardGrid';

const query = vi.hoisted(() => ({ data: undefined as ProjectScheduleResponse | undefined, isFetching: true }));
vi.mock('@/ui', async () => await import('./SectionHeaderTitle'));
vi.mock('@/api/requirementApi', () => ({ useProjectScheduleQuery: () => query }));

describe('Contextual first-load skeletons', () => {
    it('announces one loading region per scene without fake actions or values', () => {
        render(<><TaskRowsSkeleton /><RelatedBugRowsSkeleton /><ActivitySkeleton /><GanttSkeleton /><MetricsOverviewSkeleton /><ReleaseListSkeleton /><KnowledgeCardsSkeleton /></>);
        expect(screen.getAllByRole('status')).toHaveLength(7);
        expect(screen.queryByRole('button')).toBeNull();
        expect(screen.queryByText('暂无数据')).toBeNull();
        expect(document.querySelector('.app-concentric-loading')).toBeNull();
    });
    it('shows a project Gantt skeleton before data and keeps collapse available', () => {
        query.data = undefined;
        query.isFetching = true;
        render(<ProjectScheduleTab project={{ id: 'p1' } as Project} active onOpenRequirement={vi.fn()} />);
        expect(screen.getByRole('status', { name: '正在加载项目排期' })).toBeTruthy();
        expect(screen.queryByText('暂无关联需求，无法生成项目排期')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: /项目甘特图/ }));
        expect(screen.queryByRole('status', { name: '正在加载项目排期' })).toBeNull();
    });
    it('preserves cached requirements and navigation during a background Gantt refresh', async () => {
        stubSvarGanttDom();
        query.data = { requirements: [{ id: 'r1', title: '保留的需求', nodeSchedules: [] }] } as unknown as ProjectScheduleResponse;
        query.isFetching = true;
        const open = vi.fn();
        render(<ProjectScheduleTab project={{ id: 'p1' } as Project} active onOpenRequirement={open} />);
        await flushSvarGanttLayout();
        expect(screen.queryByRole('status', { name: '正在加载项目排期' })).toBeNull();
        fireEvent.click(screen.getByText('保留的需求'));
        expect(open).toHaveBeenCalledWith('r1', ['r1']);
        expect(screen.getByRole('status', { name: '正在刷新项目排期' })).toBeTruthy();
        vi.restoreAllMocks();
        vi.unstubAllGlobals();
    });
    it('shows the real empty result after loading finishes', () => {
        query.data = { requirements: [] } as unknown as ProjectScheduleResponse;
        query.isFetching = false;
        render(<ProjectScheduleTab project={{ id: 'p1' } as Project} active onOpenRequirement={vi.fn()} />);
        expect(screen.queryByRole('status')).toBeNull();
        expect(screen.getByText('暂无关联需求，无法生成项目排期')).toBeTruthy();
    });
});

describe('Resource calendar loading boundaries', () => {
    beforeEach(() => {
        vi.stubGlobal('matchMedia', vi.fn((media: string) => ({
            matches: false, media, onchange: null,
            addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn(),
        })));
    });
    afterEach(() => vi.unstubAllGlobals());
    const date = dayjs('2026-09-17');
    const props = {
        dates: [date], dateColumnWidth: 100, todayIndex: -1,
        rangeStart: date, rangeEnd: date, collapsedDemandKeys: new Set<string>(), scrollRef: null,
        onScroll: vi.fn(), onToggleDemand: vi.fn(), onDemandHover: vi.fn(),
        onDemandHoverMove: vi.fn(), onDemandHoverLeave: vi.fn(), onOpenRequirement: vi.fn(),
        onOpenBug: vi.fn(), onOpenMission: vi.fn(), onOpenUnscheduledPanel: vi.fn(), onOpenUnscheduledRequirement: vi.fn(),
    };
    it('keeps the date grid while initial people loading transitions to a real empty result', () => {
        const view = render(<ScheduleBoardGrid {...props} people={[]} loadingPeople />);
        expect(screen.getByText('人员')).toBeTruthy();
        expect(screen.getByRole('status', { name: '正在加载人员排期' })).toBeTruthy();
        expect(screen.queryByText('暂无人员排期')).toBeNull();
        view.rerender(<ScheduleBoardGrid {...props} people={[]} loadingPeople={false} />);
        expect(screen.queryByRole('status')).toBeNull();
        expect(screen.getByText('暂无人员排期')).toBeTruthy();
    });
    it('preserves available person rows when a request is pending', () => {
        render(<ScheduleBoardGrid {...props} people={[{ userId: 'u1', username: '排期用户', demands: [] }]} loadingPeople />);
        expect(screen.getByText('排期用户')).toBeTruthy();
        expect(screen.queryByRole('status')).toBeNull();
        expect(screen.queryByText('暂无人员排期')).toBeNull();
    });
});
