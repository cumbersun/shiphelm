import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>() }));
import type { CardDetail, Requirement, WorkItem } from '@/types/requirementWorkflow';
import { RequirementStatusPreview, PeopleTimeline, fetchStatusPreviewWorkItems } from './RequirementStatusPreview';
import { buildStatusPreviewNodes, buildPreviewPeople, previewTimeAxis, previewDateLabel, previewRangeTiming, previewPersonTiming, invalidPreviewRange, previewTimelineSegments } from './requirementStatusPreviewModel';
import { request } from '@/utils/request';
vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));
vi.mock('@/api/requirementDeletion', () => ({ useIsRequirementDeleting: () => false, useBlockRequirementRead: () => false }));
const req = { id: 'r', status: 'in_progress', cards: {}, participants: {}, phases: [0, 1, 2, 3, 4, 5].map(i => ({
    phaseCode: `phase-${i}`, phaseName: `阶段${i}`, phaseOrder: i,
    cards: [{ cardId: `c${i}`, nodeCode: `c${i}`, requirementNodeId: `n${i}`, title: `节点${i}`, status: i < 2 ? 'done' : i === 2 ? 'active' : 'pending', visible: true, participantUserIds: ['a', 'b'] }],
})), members: [{ roleKey: 'DEV', users: [{ userId: 'a', username: '甲' }, { userId: 'b', username: '乙' }] }] } as unknown as Requirement;
const detail = { assignee: null, schedules: [], memberProgress: { members: [] } } as unknown as CardDetail;
const task = (overrides = {}): WorkItem => ({ id: 't', requirementId: 'r', requirementNodeId: 'n2', nodeCode: 'c2', nodeTitle: '节点2', workItemType: 'requirement', title: '开发', assigneeUserId: 'a', assigneeName: '甲', status: 'in_progress', plannedStartAt: '2026-10-24', plannedEndAt: '2026-10-30', ...overrides });
beforeEach(() => { vi.stubGlobal('matchMedia', (media: string) => ({ matches: false, media, addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })); vi.mocked(request.get).mockImplementation(async (url) => ({ data: url === '/api/work-items' ? { items: [task()], total: 1 } : url.includes('/cards/') ? detail : req }) as never); });
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.useRealTimers(); vi.unstubAllGlobals(); });
function mount(onOpenNode = vi.fn()) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<ThemeProvider><QueryClientProvider client={client}><RequirementStatusPreview requirementId="r" label="开发中" onOpenNode={onOpenNode}><span>开发中</span></RequirementStatusPreview></QueryClientProvider></ThemeProvider>);
    return { onOpenNode, client };
}

describe('节点与排期数据', () => {
    it('limits the window to previous/current/next two and respects hidden/terminal nodes', () => {
        const model = buildStatusPreviewNodes(req, []);
        expect(model.nodes.map(node => node.key)).toEqual(['c1', 'c2', 'c3', 'c4']);
        expect(model.currentKey).toBe('c2');
        const terminal = buildStatusPreviewNodes({ ...req, status: 'completed' }, []);
        expect(terminal.nodes.map(node => node.key)).toEqual(['c4', 'c5']);
        const hidden = structuredClone(req);
        Object.assign(hidden.phases![2].cards![0], { visible: false });
        expect(buildStatusPreviewNodes(hidden, []).currentKey).toBe('c3');
    });
    it('keeps a pending review after its completed anchor as the current blocking node', () => {
        const reviewReq = { ...req, phases: [{ phaseCode: 'p', phaseName: '设计', phaseOrder: 1, cards: [{ ...req.phases![0].cards![0], nodeCode: 'start_1' }, { ...req.phases![2].cards![0] }] }] };
        const result = buildStatusPreviewNodes(reviewReq, [task({ workItemType: 'review', status: 'pending', nodeCode: 'start_1', review: { reviewType: 'REQUIREMENT_INFO_REVIEW', displayInFlow: true } })]);
        expect(result.currentKey).toBe('__requirement_info_review__');
    });
    it('keeps per-person gaps and unscheduled tasks without applying node dates to everyone', () => {
        const node = buildStatusPreviewNodes(req, []).nodes[1];
        const result = buildPreviewPeople(req, node, { ...detail, plannedStartAt: 1792771200, plannedEndAt: 1793289600 }, [task(), task({ id: 't2', plannedStartAt: null, plannedEndAt: null })]);
        expect(result.people).toHaveLength(2);
        expect(result.people[0].ranges).toHaveLength(2);
        expect(previewDateLabel(result.people[0].ranges)).toContain('含未排期');
        expect(previewDateLabel(result.people[1].ranges)).toBe('未排期');
        expect(result.nodeRange).toBeDefined();
    });
    it('uses a shared date scale, inclusive one-day spans, cross-year dates and single endpoints', () => {
        expect(previewDateLabel([{ start: '2026-12-31', end: '2027-01-02' }])).toBe('2026-12-31—2027-01-02');
        expect(previewDateLabel([{ end: '2026-10-30' }])).toBe('截止 10/30');
        const people = [{ id: 'a', name: '甲', ranges: [{ start: '2026-10-24', end: '2026-10-24' }] }];
        const axis = previewTimeAxis(people, Date.parse('2026-10-24T03:00:00Z'))!;
        expect(axis.position('2026-10-24')).toBe(0); expect(axis.endPosition('2026-10-24')).toBe(100);
        expect(axis.today).toBe(50); expect(previewTimeAxis(people, Date.parse('2026-10-30'))!.today).toBeUndefined();
        expect(previewTimeAxis([{ ...people[0], ranges: [] }])).toBeUndefined();
    });
    it('fetches all pages and refuses to disguise incomplete responses as unscheduled', async () => {
        vi.mocked(request.get).mockResolvedValueOnce({ data: { items: [task()], total: 2 } } as never)
            .mockResolvedValueOnce({ data: { items: [task({ id: 'second' })], total: 2 } } as never);
        expect(await fetchStatusPreviewWorkItems('r')).toHaveLength(2);
        expect(request.get).toHaveBeenLastCalledWith('/api/work-items', expect.objectContaining({ params: expect.objectContaining({ offset: 1 }) }));
        vi.mocked(request.get).mockResolvedValueOnce({ data: { items: [], total: 2 } } as never);
        await expect(fetchStatusPreviewWorkItems('r')).rejects.toThrow('未完整返回');
    });
});

it('loads lazily, switches nodes with the keyboard, navigates to the selected node and restores focus on Esc', async () => {
    const user = userEvent.setup(); const { onOpenNode } = mount();
    expect(request.get).not.toHaveBeenCalled();
    await user.tab();
    const trigger = screen.getByRole('button', { name: '开发中，查看节点排期' });
    await screen.findByRole('list', { name: '人员排期' });
    expect(screen.getByRole('listitem', { name: /乙，未排期/ })).toBeTruthy();
    await user.keyboard('{Enter}');
    await waitFor(() => expect(document.activeElement?.getAttribute('role')).toBe('tab'));
    await user.keyboard('{ArrowRight}');
    expect(screen.getByRole('tab', { name: /节点3/ }).getAttribute('aria-selected')).toBe('true');
    expect(screen.getAllByRole('tab')).toHaveLength(4);
    await user.click(screen.getByRole('button', { name: '查看当前节点详情' }));
    expect(onOpenNode).toHaveBeenCalledWith('c3');
    await user.click(trigger); await screen.findByRole('tablist');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);
});

it('hover opens after a delay, allows entering the card and closes after leaving', async () => {
    mount(); const trigger = screen.getByRole('button', { name: '开发中，查看节点排期' });
    fireEvent.mouseEnter(trigger); expect(screen.queryByRole('dialog')).toBeNull();
    const dialog = await screen.findByRole('dialog');
    fireEvent.mouseLeave(trigger); fireEvent.mouseEnter(dialog);
    await screen.findByRole('list');
    expect(screen.getByRole('dialog')).toBeTruthy();
    fireEvent.mouseLeave(dialog);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('shows retry on failure instead of an unscheduled list', async () => {
    vi.mocked(request.get).mockRejectedValueOnce(new Error('offline'));
    const user = userEvent.setup(); mount();
    await user.click(screen.getByRole('button', { name: '开发中，查看节点排期' }));
    expect((await screen.findByRole('alert')).textContent).toContain('加载失败');
    expect(screen.queryByRole('list')).toBeNull();
    await user.click(screen.getByRole('button', { name: '重试' }));
    expect(await screen.findByRole('list')).toBeTruthy();
});

it('uses an explicit permission state and no retry loop for 403', async () => {
    vi.mocked(request.get).mockRejectedValue({ response: { status: 403 } });
    const user = userEvent.setup(); mount();
    await user.click(screen.getByRole('button', { name: '开发中，查看节点排期' }));
    expect((await screen.findByRole('alert')).textContent).toContain('暂无查看权限');
    expect(screen.queryByRole('button', { name: '重试' })).toBeNull();
});

it('brief hover makes no request and reopening uses the short-lived cache', async () => {
    mount(); const trigger = screen.getByRole('button', { name: '开发中，查看节点排期' });
    fireEvent.mouseEnter(trigger); fireEvent.mouseLeave(trigger);
    await new Promise(resolve => setTimeout(resolve, 330));
    expect(request.get).not.toHaveBeenCalled();
    fireEvent.mouseEnter(trigger); await screen.findByRole('list');
    fireEvent.mouseLeave(trigger); await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const count = vi.mocked(request.get).mock.calls.length;
    fireEvent.mouseEnter(trigger); await screen.findByRole('list');
    expect(request.get).toHaveBeenCalledTimes(count);
});

it('node detail failure retries in place while the selected window remains stable', async () => {
    const base = vi.mocked(request.get).getMockImplementation()!;
    let fail = true;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        if (args[0].includes('/cards/') && fail) throw new Error('offline');
        return base(...args);
    });
    const user = userEvent.setup(); mount(); await user.tab();
    await screen.findByRole('alert'); expect(screen.getAllByRole('tab')).toHaveLength(4);
    expect(screen.queryByText('未排期')).toBeNull();
    fail = false; await user.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByRole('list');
    expect(screen.getByRole('tab', { name: /节点2/ }).getAttribute('aria-selected')).toBe('true');
});

it('handles no assigned people and no visible nodes without inventing personnel', async () => {
    const cleanReq = structuredClone(req); cleanReq.phases!.forEach(phase => phase.cards!.forEach(card => { card.participantUserIds = []; }));
    vi.mocked(request.get).mockImplementation(async url => ({data: url === '/api/work-items' ? {items:[],total:0} : url.includes('/cards/') ? detail : cleanReq}) as never);
    const user = userEvent.setup(); mount(); await user.tab();
    expect(await screen.findByText('暂未分配人员')).toBeTruthy();
    expect(screen.queryByText('未排期')).toBeNull();
});

it('keyboard reveals full personnel dates and Escape dismisses the hint before the preview', async () => {
    const user = userEvent.setup(); mount(); await user.tab(); await screen.findByRole('list');
    screen.getByRole('list', {name:'人员排期'}).focus(); await user.tab();
    expect((await screen.findByRole('tooltip')).textContent).toContain('2026-10-24');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    expect(screen.getByRole('dialog')).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

describe('排期时间语义与可视化', () => {
    const now = Date.parse('2026-10-29T12:00:00+08:00');
    const old = { start: '2026-10-01', end: '2026-10-03' };
    it('keeps completed/skipped/cancelled tasks terminal instead of overdue', () => {
        expect(previewRangeTiming({ ...old, status: 'completed' }, now)).toEqual({ tone: 'completed', label: '已完成' });
        expect(previewRangeTiming({ ...old, status: 'skipped' }, now).label).toBe('已跳过');
        expect(previewRangeTiming({ ...old, status: 'terminated' }, now).label).toBe('已取消');
        expect(previewRangeTiming({ ...old, status: 'pending' }, now).label).toBe('逾期 26 天');
        expect(previewRangeTiming({ ...old, status: 'new-custom-status' }, now).tone).toBe('unknown');
    });
    it('does not infer execution from planned start and includes the whole UTC+08 deadline day', () => {
        const dates = { start: '2026-10-27', end: '2026-10-30' };
        expect(previewRangeTiming({ ...dates, status: 'pending' }, now).label).toBe('待开始 · 明天截止');
        expect(previewRangeTiming({ ...dates, status: 'in_progress' }, now).label).toBe('进行中 · 明天截止');
        expect(previewRangeTiming({ ...dates, status: 'pending' }, Date.parse('2026-10-30T15:59:59Z')).label).toBe('待开始 · 今天截止');
        expect(previewRangeTiming({ ...dates, status: 'pending' }, Date.parse('2026-10-30T16:00:00Z')).label).toBe('逾期 1 天');
        expect(previewRangeTiming({ start: '2026-11-10', end: '2026-11-13', status: 'pending' }, now).label).toBe('12 天后开始');
        expect(previewRangeTiming({ start: '2026-11-10', status: 'in_progress' }, now).tone).toBe('active');
    });
    it('handles partial, missing and invalid dates without inventing durations or progress', () => {
        expect(previewRangeTiming({ end: '2026-10-28', status: 'pending' }, now).label).toBe('逾期 1 天');
        expect(previewRangeTiming({ start: '2026-10-01', status: 'pending' }, now).tone).toBe('pending');
        expect(previewDateLabel([{ start: '2026-10-01' }])).toContain('结束未定');
        expect(previewDateLabel([])).toBe('未排期');
        for (const dates of [{ start: '2026-02-30' }, { start: 'wrong' }, { start: '2026-11-10', end: '2026-10-10' }]) {
            expect(invalidPreviewRange(dates)).toBe(true);
            expect(previewDateLabel([dates])).toBe('日期异常');
            expect(previewTimeAxis([{ id: 'p', name: '甲', ranges: [dates] }], now)).toBeUndefined();
        }
    });
    it('preserves task status and completion time, normalizes UTC and retains invalid-date evidence', () => {
        const node = buildStatusPreviewNodes(req, []).nodes[1];
        const { people } = buildPreviewPeople(req, node, detail, [task({ status: 'completed', plannedStartAt: '2026-09-30T16:00:00Z', plannedEndAt: '2026-10-03T15:59:59Z', completedAt: '2026-10-03T10:00:00Z' }), task({ id: 'invalid', assigneeUserId: 'b', plannedStartAt: '2026-02-30' })]);
        expect(people[0].ranges[0]).toMatchObject({ start: '2026-10-01', end: '2026-10-03', status: 'completed', completedAt: '2026-10-03 18:00:00' });
        expect(people[1].ranges[0].invalidDate).toBe(true);
        expect(previewTimeAxis(people, now)?.first).toBe('2026-10-01');
    });
    it('aggregates overdue counts without marking completed tasks overdue', () => {
        expect(previewPersonTiming([{ ...old, status: 'pending' }, { ...old, status: 'completed' }, { start: '2026-11-10', status: 'pending' }], now).label).toBe('1 项逾期');
        expect(previewPersonTiming([{ ...old, status: 'completed' }, { status: 'completed' }], now).label).toBe('已完成');
        expect(previewPersonTiming([], now).label).toBe('');
    });
    it('keeps the shared range and explicitly locates today outside it', () => {
        const people = [{ id: 'p', name: '甲', ranges: [old] }];
        expect(previewTimeAxis(people, now)).toMatchObject({ first: '2026-10-01', last: '2026-10-03', todaySide: 'after', todayDate: '2026-10-29' });
        expect(previewTimeAxis(people, Date.parse('2026-09-29T00:00:00Z'))?.todaySide).toBe('before');
    });
    it('renders distinct segment states and keyboard completion details', async () => {
        const clock = vi.spyOn(Date, 'now').mockReturnValue(now);
        try {
            const user = userEvent.setup();
            const people = [{ id: 'a', name: '甲', ranges: [{ ...old, status: 'completed', completedAt: '2026-10-03 18:00:00', title: '已交付任务' }] },
                { id: 'b', name: '乙', ranges: [{ ...old, status: 'pending' }, { start: '2026-11-10', end: '2026-11-13', status: 'pending' }] },
                { id: 'c', name: '丙', ranges: [{ start: '2026-10-29', end: '2026-10-30', status: 'in_progress' }] }, { id: 'd', name: '丁', ranges: [] }];
            const { container } = render(<ThemeProvider><PeopleTimeline people={people} /></ThemeProvider>);
            expect(screen.getByRole('listitem', { name: /乙.*1 项逾期/ })).toBeTruthy();
            for (const tone of ['completed', 'overdue', 'future', 'active']) expect(container.querySelectorAll(`.status-preview-bars > [data-tone="${tone}"]`)).toHaveLength(1);
            expect(screen.queryByRole('progressbar')).toBeNull();
            screen.getByRole('list', {name:'人员排期'}).focus(); await user.tab();
            expect((await screen.findByRole('tooltip')).textContent).toContain('完成于 2026-10-03 18:00:00');
            await user.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
        } finally { clock.mockRestore(); }
    });
});

describe('轻量时间窗口', () => {
    const now = Date.parse('2026-10-29T04:00:00Z');
    const people = [{ id: 'p', name: 'Snow-Codrive-BE', ranges: [{ start: '2026-10-01', end: '2026-10-03', status: 'pending' }] }];
    it('keeps the recent window stable even with extreme historical or future schedules', () => {
        const axis = previewTimeAxis(people, now, 'recent')!;
        expect(axis).toMatchObject({ first: '2026-10-22', last: '2026-11-19' });
        const segments = previewTimelineSegments([...people[0].ranges, { start: '2030-01-01', end: '2030-01-02', status: 'pending' }], axis, now);
        expect(segments).toMatchObject([{ point: true, outside: 'before', left: 0, tone: 'overdue' }, { point: true, outside: 'after', left: 100, tone: 'future' }]);
        expect(previewTimeAxis(people, now, 'all')!.first).toBe('2026-10-01');
    });
    it('clips intersecting ranges and preserves inclusive boundary dates and partial endpoints', () => {
        const axis = previewTimeAxis(people, now, 'recent')!;
        expect(previewTimelineSegments([{ start: '2026-01-01', end: '2027-01-01' }], axis, now)[0]).toMatchObject({ point: false, left: 0, right: 100, clippedStart: true, clippedEnd: true });
        for (const date of ['2026-10-22', '2026-11-19']) {
            const segment = previewTimelineSegments([{ start: date, end: date }], axis, now)[0];
            expect(segment.outside).toBeUndefined(); expect(segment.right).toBeGreaterThan(segment.left);
        }
        expect(previewTimelineSegments([{ start: '2026-10-29' }], axis, now)[0].point).toBe(true);
        expect(previewTimelineSegments([{ start: 'invalid' }, {}], axis, now)).toEqual([]);
    });
    it('merges overlaps and duplicate edge dots while retaining real gaps and the highest urgency', () => {
        const axis = previewTimeAxis(people, now, 'recent')!;
        const segments = previewTimelineSegments([
            ...people[0].ranges, ...people[0].ranges,
            { start: '2026-10-25', end: '2026-10-30', status: 'completed' },
            { start: '2026-10-27', end: '2026-10-31', status: 'in_progress' },
            { start: '2026-11-10', end: '2026-11-13', status: 'pending' },
        ], axis, now);
        expect(segments).toHaveLength(3);
        expect(segments[0]).toMatchObject({ outside: 'before', count: 2 });
        expect(segments[1]).toMatchObject({ count: 2, tone: 'active', right: axis.endPosition('2026-10-31') });
        expect(segments[2].left).toBeGreaterThan(segments[1].right);
    });
    it('only shows the recent window, keeps the compact name and exposes full dates on keyboard focus', async () => {
        const clock = vi.spyOn(Date, 'now').mockReturnValue(now);
        try {
            const user = userEvent.setup();
            const { container } = render(<ThemeProvider><PeopleTimeline people={people} /></ThemeProvider>);
            expect(screen.getByText('Snow')).toBeTruthy();
            expect(screen.queryByRole('group', { name: '时间范围' })).toBeNull();
            expect(screen.queryByRole('button', { name: '全范围' })).toBeNull();
            expect(container.querySelector('.status-preview-axis')?.getAttribute('aria-label')).toContain('2026-10-22 至 2026-11-19');
            expect(container.querySelector('[data-outside="before"]')).toBeTruthy();
            await user.tab(); await user.tab();
            expect((await screen.findByRole('tooltip')).textContent).toContain('左侧圆点：更早排期');
            expect(screen.getByRole('tooltip').textContent).toContain('2026-10-01—2026-10-03');
        } finally { clock.mockRestore(); }
    });
});

it('uses a non-interactive skeleton for initial loading and replaces it with real content', async () => {
    const base = vi.mocked(request.get).getMockImplementation()!;
    let release!: () => void;
    const pending = new Promise<void>(resolve => { release = resolve; });
    vi.mocked(request.get).mockImplementation(async (...args) => { await pending; return base(...args); });
    const user = userEvent.setup(); mount(); await user.tab();
    const loading = await screen.findByRole('status', { name: '正在加载节点排期' });
    expect(loading.getAttribute('aria-busy')).toBe('true');
    expect(loading.querySelector('.status-preview-skeleton-nodes')).toBeTruthy();
    expect(loading.querySelectorAll('.status-preview-person')).toHaveLength(2);
    expect(loading.querySelector('button')).toBeNull();
    expect(loading.querySelector('svg')).toBeNull();
    release();
    await screen.findByRole('list', { name: '人员排期' });
    expect(screen.queryByRole('status', { name: '正在加载节点排期' })).toBeNull();
});

it('keeps node navigation available while only the personnel panel is skeletonized', async () => {
    const base = vi.mocked(request.get).getMockImplementation()!;
    let release!: () => void;
    const pending = new Promise<void>(resolve => { release = resolve; });
    vi.mocked(request.get).mockImplementation(async (...args) => {
        if (args[0].endsWith('/cards/c3')) await pending;
        return base(...args);
    });
    const user = userEvent.setup(); mount(); await user.tab(); await screen.findByRole('list');
    await user.click(screen.getByRole('tab', { name: /节点3/ }));
    const loading = await screen.findByRole('status', { name: '正在加载节点排期' });
    expect(loading.querySelector('.status-preview-skeleton-nodes')).toBeNull();
    expect(loading.querySelectorAll('.status-preview-person')).toHaveLength(2);
    expect(screen.getAllByRole('tab')).toHaveLength(4);
    expect(screen.getByRole('tab', { name: /节点3/ }).getAttribute('aria-selected')).toBe('true');
    release(); await screen.findByRole('list');
});
