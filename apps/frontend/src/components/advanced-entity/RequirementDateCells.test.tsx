import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { RequirementListTimeCell } from './RequirementListCells';
import { RequirementScheduleCell } from './RequirementScheduleCell';

vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>(), showNotification: vi.fn() }));
beforeEach(() => vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media, addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() }))));
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it('shows minutes and exposes seconds and timezone on keyboard focus, Escape closes only the tooltip', async () => {
    const user = userEvent.setup();
    const rowClick = vi.fn(); const parentEscape = vi.fn();
    render(<ThemeProvider><div onClick={rowClick} onKeyDown={parentEscape}>
        <RequirementListTimeCell value="2026-10-28T16:30:51Z" enhanced includeTime />
    </div><button>下一个</button></ThemeProvider>);
    const time = screen.getByText('2026-10-29 00:30');
    expect(time.getAttribute('datetime')).toBe('2026-10-29T00:30:51+08:00');
    await user.tab();
    expect(document.activeElement).toBe(time);
    expect((await screen.findByRole('tooltip')).textContent).toContain('2026-10-29 00:30:51 · UTC+08:00');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    expect(parentEscape).not.toHaveBeenCalled();
    await user.click(time);
    expect(rowClick).not.toHaveBeenCalled();
    await user.tab();
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});

it('pure dates and empty values do not invent a time or an extra keyboard stop', () => {
    render(<ThemeProvider><RequirementListTimeCell value="2026-11-02" enhanced /><RequirementListTimeCell value={null} enhanced includeTime /></ThemeProvider>);
    expect(screen.getByText('2026-11-02').hasAttribute('tabindex')).toBe(false);
    expect(screen.getByText('-')).toBeTruthy();
    expect(screen.queryByRole('tooltip')).toBeNull();
});

it('both node and range open the requested node without triggering the row, owners remain independent', async () => {
    const user = userEvent.setup(); const openNode = vi.fn(); const openRow = vi.fn();
    render(<ThemeProvider><div onClick={openRow}><RequirementScheduleCell onOpenNode={openNode} schedules={[{
        nodeTitle: '生产发布', requirementNodeId: 'release-node', plannedEndAt: '2026-11-02',
        users: [{ id: 'one', name: '负责人一' }, { id: 'two', name: '负责人二' }],
    }]} /></div></ThemeProvider>);
    await user.tab(); await user.keyboard('{Enter}');
    expect(openNode).toHaveBeenLastCalledWith('release-node');
    await user.click(screen.getByRole('button', { name: '查看生产发布排期：截止 2026-11-02' }));
    expect(openNode).toHaveBeenCalledTimes(2);
    const owners = screen.getByRole('button', { name: '查看生产发布负责人' });
    await user.click(owners);
    expect(screen.getByRole('list', { name: '查看生产发布负责人' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('list', { name: '查看生产发布负责人' })).toBeNull());
    expect(document.activeElement).toBe(owners);
    expect(owners.getAttribute('aria-expanded')).toBe('false');
    expect(openNode).toHaveBeenCalledTimes(2);
    expect(openRow).not.toHaveBeenCalled();
});


it('schema date columns retain raw timestamps through the adapter and render full time instead of losing precision', async () => {
    const { createRequirementManagementQueryAdapter } = await import('@/views/project-space/requirementManagementQueryAdapter');
    const { createRequirementManagementConfig } = await import('@/views/project-space/requirementManagementConfig');
    const raw = '2026-10-28T16:30:51Z';
    const query = createRequirementManagementQueryAdapter([], { search: async () => ({
        entity: 'requirement', items: [{ id: 'r1', title: '时间测试', releasedAt: raw, releasedDate: '2026-10-28' }],
        pagination: { page: 1, pageSize: 20, total: 1, hasMore: false },
    }) }, [{ key: 'released_at', label: '实际发布时间', jsonPath: '$.releasedAt' }, { key: 'released_date', label: '发布时间', jsonPath: '$.releasedDate' }]);
    const result = await query({ page: 1, pageSize: 20, config: {} });
    expect(result.list[0].queryTimeValues?.released_at).toBe(raw);
    const config = createRequirementManagementConfig({
        fields: [], collaboratorOptions: [], loadFieldOptions: async () => [],
        schema: { entity: 'requirement', fieldGroups: [{ dataType: 'date', displayName: '时间', fields: [
            { key: 'released_at', label: '实际发布时间', dataType: 'timestamptz', capability: { columnable: true }, columnDisplay: { jsonPath: '$.releasedAt' } },
            { key: 'released_date', label: '发布时间', dataType: 'date', capability: { columnable: true }, columnDisplay: { jsonPath: '$.releasedDate' } },
        ] }] },
    });
    render(<ThemeProvider>{config.columns.map(column => <div key={column.key}>{column.render?.(result.list[0])}</div>)}</ThemeProvider>);
    expect(screen.getByText('2026-10-29 00:30')).toBeTruthy();
    expect(screen.getByText('2026-10-28')).toBeTruthy();
});

it('truncated schedule text supports focus, Escape, resize and node navigation', async () => {
    const user = userEvent.setup();
    let availableWidth = 60;
    const observers: (() => void)[] = [];
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(240);
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(() => availableWidth);
    vi.stubGlobal('ResizeObserver', class {
        constructor(private callback: () => void) {}
        observe(target: Element) { if (target.classList.contains('truncate')) observers.push(this.callback); }
        unobserve() {} disconnect() {}
    });
    const openNode = vi.fn(); const outerKey = vi.fn();
    render(<ThemeProvider><div onKeyDown={outerKey}><RequirementScheduleCell onOpenNode={openNode} schedules={[{
        nodeTitle: '跨团队开发联调与验收', requirementNodeId: 'node-long',
        plannedStartAt: '2026-10-01', plannedEndAt: '2026-11-20', users: [],
    }]} /></div></ThemeProvider>);
    const node = screen.getByRole('button', { name: '查看跨团队开发联调与验收排期' });
    const range = screen.getByRole('button', { name: '查看跨团队开发联调与验收排期：2026-10-01 ～ 2026-11-20' });
    await user.tab();
    expect((await screen.findByRole('tooltip')).textContent).toBe('跨团队开发联调与验收');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    expect(document.activeElement).toBe(node);
    expect(outerKey).not.toHaveBeenCalled();
    await user.tab();
    expect((await screen.findByRole('tooltip')).textContent).toBe('2026-10-01 ～ 2026-11-20');
    expect(range.querySelector('[title]')).toBeNull();
    act(() => { availableWidth = 400; observers.forEach(callback => callback()); });
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    act(() => { availableWidth = 60; observers.forEach(callback => callback()); });
    expect(await screen.findByRole('tooltip')).toBeTruthy();
    await user.keyboard(' ');
    expect(openNode).toHaveBeenCalledExactlyOnceWith('node-long');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    await user.hover(node);
    expect((await screen.findByRole('tooltip')).textContent).toBe('跨团队开发联调与验收');
    await user.unhover(node);
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});

it('normalizes saved narrow date widths and keeps schedule resize bounds consistent', async () => {
    const { createRequirementManagementConfig } = await import('@/views/project-space/requirementManagementConfig');
    const { normalizeEntityViewConfig } = await import('./advancedEntityModel');
    const config = createRequirementManagementConfig({ fields: [], collaboratorOptions: [], loadFieldOptions: async () => [],
        schema: { entity: 'requirement', fieldGroups: [{ dataType: 'date', displayName: '时间', fields: [
            { key: 'created_at', label: '创建时间', dataType: 'timestamptz', capability: { columnable: true }, columnDisplay: { jsonPath: '$.createdAt' } },
            { key: 'released_date', label: '发布时间', dataType: 'date', capability: { columnable: true }, columnDisplay: { jsonPath: '$.releasedDate' } },
            { key: 'node_schedules', label: '需求排期', dataType: 'text', capability: { columnable: true }, columnDisplay: { jsonPath: '$.nodeSchedules' } },
        ] }] },
    });
    const layout = normalizeEntityViewConfig({ columns: { visible: [], order: [], widths: { created_at: 140, released_date: 100, node_schedules: 480 } } }, config.columns);
    expect(layout.columns?.widths).toMatchObject({ created_at: 170, released_date: 140, node_schedules: 560 });
    expect(config.columns.find(column => column.key === 'created_at')?.width).toBe(180);
    expect(config.columns.find(column => column.key === 'released_date')?.width).toBe(160);
    expect(config.columns.find(column => column.key === 'node_schedules')?.maxWidth).toBe(960);
});
