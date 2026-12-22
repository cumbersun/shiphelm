import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import dayjs from 'dayjs';
import type { InputHTMLAttributes, PropsWithChildren } from 'react';
import { beforeEach, expect, test, vi } from 'vitest';
import type { LifecycleUser } from '@/api/requirementApi';
import type { SchedulePerson, ScheduleView } from '@/api/scheduleCalendarApi';
import { ResourceCalendarBoard } from './ResourceCalendarBoard';
import { BOARD_PERSON_COLUMN_WIDTH } from './types';

const fixture = vi.hoisted(() => ({
    people: [] as SchedulePerson[],
    users: [] as LifecycleUser[],
    view: {
        id: 'calendar', name: '风控产研排期', entity: 'schedule', scope: 'space', visibility: 'all',
        filter: { scopeGroupIds: ['risk'], timeRangeStart: '2026-09-29', timeRangeEnd: '2026-10-31' },
    } as ScheduleView,
    groups: [{ id: 'risk', name: 'DRDT-RISK', memberCount: 2 }],
    scheduleQuery: vi.fn(),
    usersQuery: vi.fn(),
}));

// Keep the board and its real PeopleGroupSelect; isolate API and unrelated panels.
vi.mock('@gate/gate-ui', () => ({
    Avatar: () => null,
    Button: ({ children, onClick }: PropsWithChildren<{ onClick?: () => void }>) => <button onClick={onClick}>{children}</button>,
    Checkbox: ({ checked, onChange }: InputHTMLAttributes<HTMLInputElement>) => <input type="checkbox" checked={checked} onChange={onChange} />,
    Skeleton: () => null,
    Tooltip: ({ children }: PropsWithChildren) => <>{children}</>,
    showNotification: vi.fn(),
}));
vi.mock('@/ui', () => ({
    SearchInput: ({ value, onChange, placeholder }: InputHTMLAttributes<HTMLInputElement>) => <input value={value} onChange={onChange} placeholder={placeholder} />,
    InlineLoading: () => <span>加载中</span>,
}));
vi.mock('@/api/scheduleCalendarApi', async (importOriginal) => ({
    ...await importOriginal<typeof import('@/api/scheduleCalendarApi')>(),
    useScheduleViewQuery: () => ({ data: fixture.view }),
    useUpdateScheduleViewMutation: () => ({ isPending: false }),
    useScheduleDataQuery: (query: unknown) => {
        fixture.scheduleQuery(query);
        return { data: { people: fixture.people }, isLoading: false };
    },
}));
vi.mock('@/api/requirementApi', () => ({
    useUsersQuery: (query: unknown) => {
        fixture.usersQuery(query);
        return { data: { list: fixture.users }, isFetching: false };
    },
}));
vi.mock('@/api/userGroupApi', () => ({
    useUserGroupsQuery: () => ({ data: { list: fixture.groups }, isFetching: false }),
}));
vi.mock('../task-management/taskManagementRuntime', () => ({
    taskMockEnabled: false,
    useTaskContext: () => ({}),
    useIndependentTasks: () => ({ data: [] }),
    useTaskOptions: () => ({ data: { users: [] } }),
}));
vi.mock('../task-management/IndependentScheduleRows', () => ({ IndependentScheduleRows: () => null }));
vi.mock('@/views/project-space/bugs/BugDetailPreviewDrawer', () => ({ BugDetailPreviewDrawer: () => null }));
vi.mock('@/views/requirement-lifecycle/RequirementDetailPreviewDrawer', () => ({ RequirementDetailPreviewDrawer: () => null }));
vi.mock('./BoardDateRangeFilter', () => ({
    BoardDateRangeFilter: ({ value, onChange }: { value: [dayjs.Dayjs, dayjs.Dayjs] | null; onChange: (value: [dayjs.Dayjs, dayjs.Dayjs]) => void }) => (
        <button aria-label="编辑日期筛选" onClick={() => onChange([dayjs('2026-11-01'), dayjs('2026-11-30')])}>{value ? `${value[0].format('YYYY-MM-DD')} 至 ${value[1].format('YYYY-MM-DD')}` : '选择日期范围'}</button>
    ),
}));
vi.mock('./BugDrawer', () => ({ BugDrawer: () => null }));
vi.mock('./UnscheduledDemandsModal', () => ({ UnscheduledDemandsModal: () => null }));
vi.mock('./ScheduleDemandHover', () => ({ ScheduleDemandHoverFloating: () => null }));

beforeEach(() => {
    Object.defineProperty(HTMLElement.prototype, 'scrollTo', { configurable: true, value: vi.fn() });
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: (query: string) => ({
        matches: false, media: query, onchange: null,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn(),
    }) });
    localStorage.clear();
    fixture.view.filterData = undefined;
    vi.clearAllMocks();
    fixture.people = [
        { userId: 'scotte', username: 'Scotte-RiskDev-BE-DRDT', scheduledCount: 0, unscheduledCount: 2 },
        { userId: 'franklin', username: 'Franklin-RiskDev-BE-DRDT', scheduledCount: 1 },
    ];
    fixture.users = [{
        id: 'franklin', userKey: 'franklin', username: 'Franklin-RiskDev-BE-DRDT',
        status: 'ACTIVE', roles: [], createdAt: 0, updatedAt: 0,
    }];
});

async function openPeopleSearch() {
    const result = render(<MemoryRouter><ResourceCalendarBoard viewId="calendar" spaceId="space" onBack={() => {}} /></MemoryRouter>);
    fireEvent.click(screen.getByRole('button', { name: '编辑人员筛选' }));
    const input = await screen.findByPlaceholderText('搜索成员或群组');
    return { ...result, input };
}

test('resolves saved group names before opening the picker even outside the API first page', async () => {
    fixture.view.filterData = { scopeGroup: [{ id: 'saved-group', name: '风控研发组' }] };
    const originalFilter = fixture.view.filter;
    fixture.view.filter = { ...originalFilter, scopeGroupIds: ['saved-group'] };
    try {
        render(<MemoryRouter><ResourceCalendarBoard viewId="calendar" spaceId="space" onBack={() => {}} /></MemoryRouter>);
        const summary = screen.getByRole('group', { name: '已应用筛选条件' });
        await waitFor(() => expect(within(summary).getByText('群组：风控研发组')).toBeTruthy());
        expect(within(summary).getByText('2026-09-29 至 2026-10-31')).toBeTruthy();
        expect(within(summary).queryByText('saved-group')).toBeNull();
    } finally {
        fixture.view.filter = originalFilter;
    }
});

test('removing a person preserves other conditions and date changes update the summary and query', async () => {
    const { input } = await openPeopleSearch();
    fireEvent.change(input, { target: { value: 'scotte' } });
    fireEvent.click(await screen.findByRole('button', { name: /Scotte-RiskDev-BE-DRDT/ }));
    const summary = screen.getByRole('group', { name: '已应用筛选条件' });
    await waitFor(() => expect(within(summary).getByText('Scotte-RiskDev-BE-DRDT')).toBeTruthy());
    fireEvent.click(screen.getByRole('button', { name: /Scotte-RiskDev-BE-DRDT/ }));
    await waitFor(() => expect(fixture.scheduleQuery).toHaveBeenLastCalledWith(expect.objectContaining({
        userIds: [], groupIds: ['risk'], startDate: '2026-09-29', endDate: '2026-10-31',
    })));
    expect(within(summary).queryByText('Scotte-RiskDev-BE-DRDT')).toBeNull();
    expect(within(summary).getByText('群组：DRDT-RISK')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '编辑日期筛选' }));
    expect(within(summary).getByText('2026-11-01 至 2026-11-30')).toBeTruthy();
    expect(fixture.scheduleQuery).toHaveBeenLastCalledWith(expect.objectContaining({
        groupIds: ['risk'], startDate: '2026-11-01', endDate: '2026-11-30',
    }));
    fireEvent.click(screen.getByRole('button', { name: '群组' }));
    fireEvent.click(await screen.findByRole('button', { name: /DRDT-RISK/ }));
    expect(fixture.scheduleQuery).toHaveBeenLastCalledWith(expect.objectContaining({
        userIds: [], groupIds: [], startDate: '2026-11-01', endDate: '2026-11-30',
    }));
    expect(within(summary).queryByText('群组：DRDT-RISK')).toBeNull();
});

test.each([0, 2])('finds and selects a displayed group member with no schedule and %i unscheduled items', async (unscheduledCount) => {
    fixture.people[0].unscheduledCount = unscheduledCount;
    const { container, input } = await openPeopleSearch();
    const scrollArea = container.querySelector<HTMLElement>('.resource-calendar-board-scroll')!;
    expect(within(scrollArea).getByText('Scotte-RiskDev-BE-DRDT')).toBeTruthy();
    fireEvent.change(input, { target: { value: 'scotte' } });
    const option = await screen.findByRole('button', { name: /Scotte-RiskDev-BE-DRDT/ });
    expect(screen.queryByRole('button', { name: /Franklin-RiskDev-BE-DRDT/ })).toBeNull();
    expect(fixture.usersQuery).toHaveBeenLastCalledWith(expect.objectContaining({
        type: 'has_scheduled', keyword: 'scotte', startDate: '2026-09-29', endDate: '2026-10-31',
    }));
    fireEvent.click(option);
    await waitFor(() => expect(fixture.scheduleQuery).toHaveBeenLastCalledWith(expect.objectContaining({
        userIds: ['scotte'], groupIds: ['risk'],
    })));
});

test('deduplicates displayed members returned by the scheduled-user API and allows deselection', async () => {
    const { input } = await openPeopleSearch();
    fireEvent.change(input, { target: { value: 'franklin' } });
    const option = await screen.findByRole('button', { name: /Franklin-RiskDev-BE-DRDT/ });
    expect(screen.getAllByRole('button', { name: /Franklin-RiskDev-BE-DRDT/ })).toHaveLength(1);
    fireEvent.click(option);
    await waitFor(() => expect(fixture.scheduleQuery).toHaveBeenLastCalledWith(expect.objectContaining({ userIds: ['franklin'] })));
    fireEvent.click(screen.getByRole('button', { name: /Franklin-RiskDev-BE-DRDT/ }));
    await waitFor(() => expect(fixture.scheduleQuery).toHaveBeenLastCalledWith(expect.objectContaining({ userIds: [], groupIds: ['risk'] })));
});

test('removes candidates no longer displayed after calendar data refresh', async () => {
    const { input, rerender } = await openPeopleSearch();
    fireEvent.change(input, { target: { value: 'scotte' } });
    await screen.findByRole('button', { name: /Scotte-RiskDev-BE-DRDT/ });
    fixture.people = fixture.people.filter(person => person.userId !== 'scotte');
    rerender(<MemoryRouter><ResourceCalendarBoard viewId="calendar" spaceId="space" onBack={() => {}} /></MemoryRouter>);
    await waitFor(() => expect(screen.queryByRole('button', { name: /Scotte-RiskDev-BE-DRDT/ })).toBeNull());
    expect(screen.getByText('暂无匹配结果')).toBeTruthy();
});

test('pages through the date columns and hides the shortcut at the right edge', () => {
    const { container } = render(<MemoryRouter><ResourceCalendarBoard viewId="calendar" spaceId="space" onBack={() => {}} /></MemoryRouter>);
    const scrollArea = container.querySelector<HTMLDivElement>('.resource-calendar-board-scroll')!;
    const button = () => screen.queryByRole('button', { name: '向右查看排期' });
    const visibleDatesWidth = 600;
    const viewportWidth = BOARD_PERSON_COLUMN_WIDTH + visibleDatesWidth;
    const scrollTo = vi.fn();
    Object.defineProperties(scrollArea, {
        clientWidth: { value: viewportWidth },
        scrollWidth: { value: viewportWidth + 650 },
        scrollTo: { value: scrollTo },
    });
    expect(button()).toBeNull();

    fireEvent.scroll(scrollArea);
    fireEvent.click(screen.getByRole('button', { name: '向右查看排期' }));
    expect(scrollTo).toHaveBeenLastCalledWith({ left: 400, behavior: 'smooth' });

    scrollArea.scrollLeft = 400;
    fireEvent.scroll(scrollArea);
    fireEvent.click(screen.getByRole('button', { name: '向右查看排期' }));
    expect(scrollTo).toHaveBeenLastCalledWith({ left: 650, behavior: 'smooth' });

    scrollArea.scrollLeft = 650;
    fireEvent.scroll(scrollArea);
    expect(button()).toBeNull();

    scrollArea.scrollLeft = 100;
    fireEvent.scroll(scrollArea);
    expect(button()).toBeTruthy();
});


test('keeps the people editor available after clearing every selected person and group', async () => {
    const filter = fixture.view.filter;
    fixture.view.filter = { ...filter, scopeGroupIds: [] };
    try {
        render(<MemoryRouter><ResourceCalendarBoard viewId="calendar" spaceId="space" onBack={() => {}} /></MemoryRouter>);
        const summary = screen.getByRole('group', { name: '已应用筛选条件' });
        expect(within(summary).getByRole('button', { name: '编辑日期筛选' })).toBeTruthy();
        expect(within(summary).getByText('全部人员')).toBeTruthy();
        expect(screen.queryByRole('button', { name: /人员筛选 ·/ })).toBeNull();
        fireEvent.click(within(summary).getByRole('button', { name: '编辑人员筛选' }));
        fireEvent.click(await screen.findByRole('button', { name: /Franklin-RiskDev-BE-DRDT/ }));
        await waitFor(() => expect(within(summary).getByText('Franklin-RiskDev-BE-DRDT')).toBeTruthy());
        expect(fixture.scheduleQuery).toHaveBeenLastCalledWith(expect.objectContaining({ userIds: ['franklin'] }));
    } finally {
        fixture.view.filter = filter;
    }
});

test('shows three selected people by default and expands without changing the applied filters', async () => {
    const filter = fixture.view.filter;
    fixture.view.filter = { ...filter, scopeGroupIds: [], scopePersonIds: ['one', 'two', 'three', 'four'] };
    fixture.view.filterData = { scopePerson: ['one', 'two', 'three', 'four'].map(id => ({ id, username: `人员-${id}` })) };
    try {
        render(<MemoryRouter><ResourceCalendarBoard viewId="calendar" spaceId="space" onBack={() => {}} /></MemoryRouter>);
        const summary = screen.getByRole('group', { name: '已应用筛选条件' });
        await waitFor(() => expect(within(summary).getByText('人员-one')).toBeTruthy());
        expect(within(summary).getByText('人员-three')).toBeTruthy();
        expect(within(summary).queryByText('人员-four')).toBeNull();
        fireEvent.click(within(summary).getByRole('button', { name: '展开其余1个已选项' }));
        expect(within(summary).getByText('人员-four')).toBeTruthy();
        expect(screen.queryByPlaceholderText('搜索成员或群组')).toBeNull();
        expect(fixture.scheduleQuery).toHaveBeenLastCalledWith(expect.objectContaining({ userIds: ['one', 'two', 'three', 'four'] }));
        fireEvent.click(within(summary).getByRole('button', { name: '收起已选人员' }));
        expect(within(summary).queryByText('人员-four')).toBeNull();
    } finally {
        fixture.view.filter = filter;
    }
});
