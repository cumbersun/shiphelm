import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import ChartCard from './ChartCard';
import { SnapshotContext } from './MetricCard';
import { createCard } from './demoCharts';
import { overviewKinds } from './metricCatalog';
import { buildMetric, type Snapshot } from './metricData';

const base = { id: 'r', code: 'REQ-1', title: '需求', status: 'ACTIVE', created: '2026-11-01T00:00:00Z' };
const project: Snapshot = {
    today: '2026-11-24',
    space: 's',
    requirements: [
        { ...base, completed: null, plan: '2026-11-23', released: null, phase: '开发' },
        {
            ...base,
            id: 'done',
            status: 'DONE',
            completed: '2026-11-04T00:00:00Z',
            plan: null,
            released: null,
            phase: '',
        },
    ],
    tasks: ['2026-11-23', '2026-11-24', null].map((due, i) => ({
        ...base,
        id: String(i),
        requirement: 'r',
        status: 'pending',
        owner: 'u',
        name: '甲',
        due,
    })),
    bugs: [
        { ...base, id: 'b', status: 'resolved', severity: 'blocker', requirement: 'r', phase: 'smoke', linked: true },
        { ...base, id: 'closed', status: 'closed', severity: 'major', requirement: null, phase: null, linked: false },
    ],
    handlers: [
        { bug: 'b', owner: 'u', name: '甲' },
        { bug: 'b', owner: 'u', name: '甲' },
        { bug: 'b', owner: 'v', name: '乙' },
    ],
};
it('keeps drilldown counts consistent across schedule, due dates and shared bug owners', () => {
    const metric = (kind: Parameters<typeof buildMetric>[0]) => buildMetric(kind, project, 0);
    expect(metric('progress').total).toBe(2);
    expect(metric('assignment').groups[0].cells.map((c) => c.length)).toEqual([2, 1]);
    expect(metric('backlog').groups[0].cells.map((c) => c.length)).toEqual([1, 1, 1]);
    expect(metric('bugOwners').total).toBe(1);
    expect(metric('bugOwners').groups.map((g) => g.cells[0].length)).toEqual([1, 1]);
    expect(metric('bugRequirements').groups[0].cells[0][0].id).toBe('b');
    expect(metric('discovery').total).toBe(2);
    expect(metric('cycle').note).toContain('3.0 天');
    const short = buildMetric('releasePlan', project, 7);
    expect(short.total).toBe(0);
    expect(short.lists?.map((l) => l.rows.length)).toEqual([1, 0, 1]);
});

it('switches the open-bug ring to its status matrix using the view tabs', () => {
    render(
        <SnapshotContext.Provider value={project}>
            <ChartCard card={createCard('bugStatus', 0)} period={14} onDetail={vi.fn()} />
        </SnapshotContext.Provider>,
    );
    const tabs = within(screen.getByRole('tablist'));
    expect(tabs.getByRole('tab', { selected: true }).textContent).toBe('未关闭饼图');
    expect(screen.getByLabelText('共 1 个')).toBeTruthy();
    fireEvent.click(tabs.getByRole('tab', { name: '处理状态矩阵' }));
    const panel = screen.getByRole('tabpanel');
    expect(tabs.getByRole('tab', { selected: true }).textContent).toBe('处理状态矩阵');
    expect(within(panel).getByRole('table')).toBeTruthy();
});

it('counts ungraded open bugs within the neutral series once per handler', () => {
    const ungraded = { ...project.bugs[0], severity: null };
    const ordinary = { ...ungraded, id: 'ordinary', severity: 'minor' };
    const data = { ...project, bugs: [ungraded, ordinary], handlers: [...project.handlers, { ...project.handlers[0], bug: 'ordinary' }] };
    const chart = buildMetric('bugOwners', data, 0);
    expect(chart.series[1].tone).toBe('grey');
    expect(chart.groups.map(g => [g.cells[1].length, g.ungradedBugs])).toEqual([[2, 1], [1, 1]]);
});

it('filters the release timeline by a selected past day and keeps follow-up counts independent', () => {
    const plan = buildMetric('releasePlan', project, 0, false, ['2026-11-23', '2026-11-23']);
    expect(plan.total).toBe(1);
    expect(plan.groups[0].cells[0][0].code).toBe('REQ-1');
    expect(plan.lists?.[0].rows.length).toBe(1);
    const invalid = { ...project, requirements: project.requirements.map((r) => ({ ...r, completed: null })) };
    const cycle = buildMetric('cycle', invalid, 30);
    expect(cycle.total).toBe(0);
    expect(cycle.lists?.[0].rows.length).toBe(1);
});

it.each(overviewKinds)('%s shows the value for the hovered mark and drills into the same records', (kind) => {
    const onDetail = vi.fn();
    render(
        <SnapshotContext.Provider value={project}>
            <ChartCard card={{ ...createCard(kind, 0), view: 0 }} period={14} onDetail={onDetail} />
        </SnapshotContext.Provider>,
    );
    const model = buildMetric(kind, project, kind === 'releasePlan' ? 0 : 30);
    const group = model.groups.find((item) => item.cells.some((rows) => rows.length))!;
    const index = group.cells.findIndex((rows) => rows.length > 0);
    const rows = group.cells[index];
    const series = model.series[index].label;
    const mark = screen.getByRole('button', { name: group.label + ' · ' + series + '，' + rows.length });
    fireEvent.mouseEnter(mark);
    const tooltip = screen.getByRole('tooltip').textContent;
    expect(tooltip).toContain(group.label);
    expect(tooltip).toContain(series + ' · ' + rows.length + ' ' + model.unit);
    if (kind === 'backlog') expect(tooltip).toContain('分组合计 · 3 项');
    fireEvent.mouseLeave(mark);
    expect(screen.queryByRole('tooltip')).toBeNull();
    fireEvent.click(mark);
    expect(onDetail.mock.calls[0][0].rows).toEqual(rows);
});

it('aligns requirement state bars and their tooltips with the lifecycle colors', () => {
    const requirements = ['ACTIVE', 'DONE', 'SUSPENDED', 'TERMINATED'].map((status) => ({
        ...project.requirements[0], id: status, status,
    }));
    render(
        <SnapshotContext.Provider value={{ ...project, requirements }}>
            <ChartCard card={createCard('progress', 0)} period={14} onDetail={vi.fn()} />
        </SnapshotContext.Provider>,
    );
    for (const [label, tone] of [['进行中', 'green'], ['已完成', 'green-secondary'], ['挂起', 'yellow'], ['已终止', 'grey']]) {
        const mark = screen.getByRole('button', { name: label + ' · 数量，1' });
        expect(mark.style.background).toBe(`var(--stat-${tone})`);
        fireEvent.mouseOver(mark);
        expect(screen.getByRole('tooltip').querySelector('i')?.style.background).toBe(mark.style.background);
    }
});

it('uses the secondary fill for a mid-density cell and its tooltip', () => {
    render(
        <SnapshotContext.Provider value={project}>
            <ChartCard card={createCard('assignment', 0)} period={14} onDetail={vi.fn()} />
        </SnapshotContext.Provider>,
    );
    const cell = screen.getByRole('button', { name: '有经办人 · 无排期，1' });
    expect(cell.dataset.density).toBe('medium');
    expect(cell.style.getPropertyValue('--mark-fill')).toBe('var(--stat-yellow-secondary)');
    fireEvent.mouseOver(cell);
    expect(screen.getByRole('tooltip').querySelector('i')?.style.background).toBe('var(--stat-yellow-secondary)');
});

it('shows zero on focus without opening a drilldown for an empty matrix cell', () => {
    const onDetail = vi.fn();
    render(
        <SnapshotContext.Provider value={project}>
            <ChartCard card={createCard('assignment', 0)} period={14} onDetail={onDetail} />
        </SnapshotContext.Provider>,
    );
    const empty = screen.getByRole('button', { name: '无经办人 · 无排期，0' });
    fireEvent.focus(empty);
    expect(screen.getByRole('tooltip').textContent).toContain('无排期 · 0 项');
    fireEvent.click(empty);
    expect(onDetail).not.toHaveBeenCalled();
});

it.each([
    ['progress', '挂起合计，0', '进行中合计，1'],
    ['cycle', '不足 1 天合计，0', '3–<7 天合计，1'],
] as const)('keeps empty %s totals readable while only opening recorded groups', (kind, emptyLabel, recordedLabel) => {
    const onDetail = vi.fn();
    render(
        <SnapshotContext.Provider value={project}>
            <ChartCard card={createCard(kind, 0)} period={14} onDetail={onDetail} />
        </SnapshotContext.Provider>,
    );
    const empty = screen.getByRole('button', { name: emptyLabel });
    expect(empty.getAttribute('aria-disabled')).toBe('true');
    fireEvent.focus(empty);
    expect(screen.getByRole('tooltip').textContent).toContain('0 项');
    fireEvent.click(empty);
    if (kind === 'progress') fireEvent.click(screen.getByRole('button', { name: /^挂起$/ }));
    expect(onDetail).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: recordedLabel }));
    expect(onDetail).toHaveBeenCalledWith(expect.objectContaining({ rows: [expect.anything()] }));
});

it('allows the zero-hour workload total to open the underlying estimated task', () => {
    const onDetail = vi.fn();
    const data: Snapshot = { ...project, tasks: [{ ...project.tasks[0], estimate: '0.0' }], otherTasks: [] };
    render(
        <SnapshotContext.Provider value={data}>
            <ChartCard card={createCard('taskEffort', 0)} period={14} onDetail={onDetail} />
        </SnapshotContext.Provider>,
    );
    fireEvent.change(screen.getByRole('combobox', { name: '任务量与预估工作量范围' }), { target: { value: '1' } });
    const recorded = screen.getByRole('button', { name: '未填写主导业务线合计，0' });
    expect(recorded.getAttribute('aria-disabled')).toBe('false');
    fireEvent.click(recorded);
    expect(onDetail).toHaveBeenCalledWith(expect.objectContaining({ rows: [expect.anything()] }));
});

it('keeps a single tooltip while moving from a stacked segment to the unfilled band and the next column', () => {
    const { container } = render(
        <SnapshotContext.Provider value={project}>
            <ChartCard card={createCard('cycle', 0)} period={14} onDetail={vi.fn()} />
        </SnapshotContext.Provider>,
    );
    const columns = container.querySelectorAll('.metric-column');
    fireEvent.mouseOver(columns[2].querySelector('[data-series]')!);
    const tooltip = screen.getByRole('tooltip');
    expect(tooltip.hasAttribute('data-moving')).toBe(false);
    expect(tooltip.textContent).toContain('3–<7 天');
    fireEvent.mouseOver(columns[1].querySelector('.metric-column-track')!, { relatedTarget: columns[2] });
    expect(screen.getByRole('tooltip')).toBe(tooltip);
    expect(tooltip.hasAttribute('data-moving')).toBe(true);
    expect(tooltip.textContent).toContain('1–<3 天');
    expect(tooltip.textContent).toContain('0 项');
    fireEvent.mouseLeave(columns[1]);
    fireEvent.mouseOver(columns[2]);
    expect(screen.getByRole('tooltip').hasAttribute('data-moving')).toBe(false);
});

it('preserves avatar identity and all assignees in the records behind a per-person Bug bar', () => {
    const data = { ...project, handlers: project.handlers.map(h => ({ ...h, avatar: '/' + h.owner + '.png' })) };
    const g = buildMetric('bugOwners', data, 0).groups[0];
    expect(g.member).toMatchObject({ userId: 'u', label: '甲', avatarUrl: '/u.png' });
    expect(g.cells[0][0].members?.map(p => p.userId)).toEqual(['u', 'v']);
});

it('keeps the selected filters and table view when expanding and restoring a chart', () => {
    render(
        <SnapshotContext.Provider value={project}>
            <ChartCard allowFocus card={createCard('releasePlan', 0)} period={14} onDetail={vi.fn()} />
        </SnapshotContext.Provider>,
    );
    const title = '项目内需求计划上线全景';
    expect(screen.getByRole('tab', { name: '发布日历' }).getAttribute('aria-selected')).toBe('true');
    fireEvent.click(screen.getByRole('tab', { name: '近期计划' }));
    fireEvent.click(screen.getByRole('button', { name: '仅看挂起' }));
    fireEvent.click(screen.getByRole('button', { name: title + '数据表' }));
    fireEvent.click(screen.getByRole('button', { name: '放大' + title }));
    const dialog = within(screen.getByRole('dialog'));
    expect(dialog.getByRole('button', { name: '仅看挂起' }).getAttribute('aria-pressed')).toBe('true');
    expect(dialog.getByRole('button', { name: title + '数据表' }).getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(dialog.getByRole('button', { name: '收起' + title }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('button', { name: '仅看挂起' }).getAttribute('aria-pressed')).toBe('true');
});

it.each([
    ['taskEffort', '任务量与预估工作量', '主导业务线', '涉及端', '预估人天'],
    ['schedule', '成员排期日历', '当天到期', '当天并行', '过去 7 天'],
] as const)('retains compatible range choices when switching %s views', (kind, title, firstView, secondView, filter) => {
    render(
        <SnapshotContext.Provider value={project}>
            <ChartCard card={createCard(kind, 0)} period={14} onDetail={vi.fn()} />
        </SnapshotContext.Provider>,
    );
    const range = screen.getByRole<HTMLSelectElement>('combobox', { name: title + '范围' });
    fireEvent.change(range, { target: { value: '1' } });
    for (const view of [secondView, firstView]) {
        fireEvent.click(screen.getByRole('tab', { name: view }));
        expect(range.selectedOptions[0].textContent).toBe(filter);
    }
});

it('does not apply the closed Bug filter to the unclosed view and restores it for the matrix', () => {
    render(
        <SnapshotContext.Provider value={project}>
            <ChartCard card={createCard('bugStatus', 0)} period={14} onDetail={vi.fn()} />
        </SnapshotContext.Provider>,
    );
    const selector = { name: '未关闭 Bug 与处理状态范围' };
    fireEvent.click(screen.getByRole('tab', { name: '处理状态矩阵' }));
    fireEvent.change(screen.getByRole('combobox', selector), { target: { value: '1' } });
    fireEvent.click(screen.getByRole('tab', { name: '未关闭饼图' }));
    expect(screen.queryByRole('combobox', selector)).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: '处理状态矩阵' }));
    expect(screen.getByRole<HTMLSelectElement>('combobox', selector).selectedOptions[0].textContent).toBe('全部 Bug');
});

it('uses full task history for throughput and volume while preserving pending-only views', () => {
    const t = project.tasks[0];
    const data: Snapshot = {...project, otherTasks: [
        {...t, id:'on', status:'completed', completed:'2026-11-23T08:00:00Z'},
        {...t, id:'late', status:'completed', completed:'2026-11-24T08:00:00Z'},
        {...t, id:'unknown', status:'completed'},
        {...t, id:'skip', status:'skipped'},
    ]};
    const view = (kind:Parameters<typeof buildMetric>[0], n=0) => buildMetric(kind,data,30,false,undefined,n);
    expect(view('taskVolume',2).total).toBe(7);
    expect(view('assignment').total).toBe(3);
    expect(view('weeklyFlow',1).total).toBe(2);
    expect(view('weeklyFlow',1).lists?.[0].rows[0].id).toBe('unknown');
    expect(view('punctuality').groups.map(g=>g.cells[0].length)).toEqual([1,1,1,1]);
    expect(view('punctuality',1).groups[0].value).toBe(1);
    expect(view('estimate').groups.find(g=>g.label==='未估')?.cells[0]).toHaveLength(3);
});
it('separates date buckets, multiple memberships, production registration and open defect severity', () => {
    const data:Snapshot={...project,requirements:project.requirements.map(r=>({...r,clients:['Web','Web','App'],roles:['研发','产品'],released:'2026-11-22T17:00:00Z'})),
        tasks:[{...project.tasks[0],start:'2026-11-24',due:'2026-11-26'}],
        bugs:[{...project.bugs[0],phase:'prod',businessId:'b',business:'交易',type:'数据',finder:'f',finderName:'发现人'},project.bugs[1]]};
    const view=(k:Parameters<typeof buildMetric>[0],n=0,f=0,b='')=>buildMetric(k,data,30,false,undefined,n,f,b);
    expect(view('participation',1).groups.map(g=>g.cells[0].length)).toEqual([2,2]);
    expect(view('releasePlan',1).groups.find(g=>g.label==='2026-11-23')?.cells[0]).toHaveLength(2);
    expect(view('schedule',1).groups[0].cells.flat()).toHaveLength(3);
    expect(view('schedule',0).groups[0].cells.flat()).toHaveLength(1);
    expect(view('discovery',1).total).toBe(1);
    expect(view('bugStatus').total).toBe(1);
    expect(view('bugStatus',1,1).total).toBe(2);
    expect(view('bugTypes',1,1,'b').groups[0].label).toBe('数据');
    expect(view('bugFinders',0,1).groups[0].member?.userId).toBe('f');
});

it('counts repeated solutions as events in UTC+8 and keeps latest registrations distinct', () => {
    const at = '2026-11-23T16:00:00Z';
    const b = { ...project.bugs[0], created: at, resolved: at, status: 'reopened' };
    const data = { ...project, bugs: [b], resolutionEvents: [
        { id: '1', bug: b.id, at: '2026-11-22T16:00:00Z' }, { id: '2', bug: b.id, at },
    ] };
    const daily = buildMetric('bugDaily', data, 7);
    expect(daily.groups.slice(-2).map(g => g.cells.map(c => c.length))).toEqual([[0,1],[1,1]]);
    expect(daily.groups[daily.groups.length - 1].cells.flat().map(r => r.rowKey)).toEqual(['created/b','event/2']);
    expect(daily.lists).toEqual([]);
    const latest = buildMetric('bugDaily', data, 7, false, undefined, 1);
    expect(latest.groups.slice(-2).map(g => g.cells[1].length)).toEqual([0,1]);
    expect(buildMetric('bugDaily', { ...data, resolutionEvents: null }, 7).series).toHaveLength(1);
    expect(buildMetric('bugDaily', { ...data, resolutionEvents: [] }, 7).lists?.[0].rows).toHaveLength(1);
});

it('buckets valid elapsed time at inclusive upper bounds and separates incomplete records', () => {
    const make = (id: string, resolved: string | null, status = 'closed') => ({ ...project.bugs[0], id, resolved, status });
    const data = { ...project, bugs: [
        make('1','2026-11-02T00:00:00Z'), make('3','2026-11-04T00:00:00Z'), make('7','2026-11-08T00:00:00Z'),
        make('8','2026-11-09T00:00:00Z'), make('direct',null), make('invalid','2026-10-31T00:00:00Z'),
        make('reopened','2026-11-23T00:00:00Z','reopened'),
    ] };
    const cycle = buildMetric('bugCycle', data, 30);
    expect(cycle.groups.map(g => g.cells[0].length)).toEqual([1,1,1,1]);
    expect(cycle.headline).toBe('5');
    expect(cycle.lists?.map(l => l.rows[0].id)).toEqual(['direct','invalid']);
    expect(buildMetric('bugCycle', data, 7).total).toBe(0);
});

it('keeps workload units, sample coverage and cross-client project totals independent', () => {
    const [t] = project.tasks;
    const data: Snapshot = { ...project, requirements: [{ ...project.requirements[0], clients: ['Web','Web','App'] }],
        tasks: [{ ...t, estimate: 0 }, { ...t, id: 'next', estimate: 1.25 }],
        otherTasks: [{ ...t, id: 'done', status: 'completed', started:'2026-11-01T00:00Z', completed:'2026-11-03T12:00Z' },
            { ...t, id: 'missing', requirement: 'unknown' }, { ...t, id: 'skip', status:'skipped', estimate: 20 }] };
    const effort = (filter: number) => buildMetric('taskEffort', data, 0, false, undefined, 1, filter);
    expect(effort(0).headline).toBe('4');
    expect(effort(1).headline).toBe('1.25');
    expect(effort(1).note).toContain('2/4');
    expect(effort(1).groups.map(g => [g.value,g.cells[0].length])).toEqual([[1.25,2],[1.25,2],[undefined,0]]);
    expect(effort(2).headline).toBe('2.5');
    expect(effort(2).lists?.map(l => l.rows.length)).toEqual([2,1]);
});

it('counts decimal strings from the statistics API as estimates and excludes them from elapsed fallback', () => {
    const [task] = project.tasks;
    const actualTimes = { started: '2026-11-01T00:00Z', completed: '2026-11-03T12:00Z' };
    const data: Snapshot = {
        ...project,
        tasks: [
            ...['2.0', '4.0', '6.0', '0.2'].map((estimate, index) => ({ ...task, id: `estimated-${index}`, estimate })),
            { ...task, id: 'blank-estimate', estimate: ' ' },
            { ...task, id: 'invalid-estimate', estimate: 'not a number' },
            { ...task, id: 'negative-estimate', estimate: '-2' },
        ],
        otherTasks: [
            { ...task, ...actualTimes, id: 'estimated-completed', status: 'completed', estimate: '0.5' },
            { ...task, ...actualTimes, id: 'zero-estimate', status: 'completed', estimate: '0.0' },
            { ...task, ...actualTimes, id: 'elapsed-only', status: 'completed', estimate: null },
            { ...task, id: 'skipped', status: 'skipped', estimate: '99.0' },
        ],
    };
    const estimated = buildMetric('taskEffort', data, 0, false, undefined, 0, 1);
    expect(estimated.headline).toBe('12.7');
    expect(estimated.note).toBe('估时覆盖 6/10 项');
    expect(estimated.lists?.map(l => l.rows.length)).toEqual([4, 3]);

    const elapsed = buildMetric('taskEffort', data, 0, false, undefined, 0, 2);
    expect(elapsed.headline).toBe('2.5');
    expect(elapsed.note).toContain('有效历时 1 项');
    expect(elapsed.groups.flatMap(g => g.cells[0].map(r => r.id))).toEqual(['elapsed-only']);

    const distribution = buildMetric('estimate', data, 0);
    expect(distribution.note).toBe('已估 4 / 7 项');
    expect(distribution.groups.map(g => g.cells[0].length)).toEqual([1, 1, 1, 1, 3]);
});

it('keeps the enlarged chart open when selecting a nonempty record group', () => {
    const onDetail = vi.fn();
    render(<SnapshotContext.Provider value={project}>
        <ChartCard card={createCard('assignment', 0)} allowFocus period={14} onDetail={onDetail} />
    </SnapshotContext.Provider>);
    fireEvent.click(screen.getByRole('button', { name: '放大任务分配与排期' }));
    const dialog = screen.getByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: '有经办人 · 无排期，1' }));
    expect(onDetail).toHaveBeenCalledOnce();
    expect(screen.getByRole('dialog')).toBe(dialog);
});

it.each(['assignment', 'status'] as const)('edits the %s title in its header', (kind) => {
    const onChange = vi.fn();
    render(<SnapshotContext.Provider value={project}>
        <ChartCard card={createCard(kind, 0)} editing period={14} onDetail={vi.fn()} onChange={onChange} />
    </SnapshotContext.Provider>);
    const title = screen.getByRole('textbox', { name: '卡片标题' });
    expect(title.closest('header')).toBeTruthy();
    expect(title.closest('section')?.querySelector('header h3')).toBeNull();
    fireEvent.change(title, { target: { value: '修改后的标题' } });
    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ kind, title: '修改后的标题' }));
});
