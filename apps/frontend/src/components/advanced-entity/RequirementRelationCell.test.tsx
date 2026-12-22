import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { RequirementRelationCell } from './RequirementRelationCell';

it('related work items use an explicit open action without entering the host row', () => {
    const row = vi.fn(); const open = vi.fn();
    render(<ThemeProvider><div onClick={row}><RequirementRelationCell value="REQ-1" onOpen={open} openLabel="打开关联需求：REQ-1" /></div></ThemeProvider>);
    fireEvent.click(screen.getByText('REQ-1'));
    expect(open).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '打开关联需求：REQ-1' }));
    expect(open).toHaveBeenCalledTimes(1);
    expect(row).not.toHaveBeenCalled();
});

vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>() }));

beforeEach(() => {
    vi.stubGlobal('matchMedia', (media: string) => ({ matches: false, media, addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() }));
});
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it('opens the correct project in a new tab without opening the requirement, and reserves the arrow slot', async () => {
    const row = vi.fn(); const user = userEvent.setup();
    render(<ThemeProvider><div onClick={row}><RequirementRelationCell value="项目名称" projectId="project/1" project /></div></ThemeProvider>);
    const link = screen.getByRole('link', { name: '打开项目：项目名称（新标签页）' });
    expect(link.getAttribute('href')).toBe('/project-space/projects/project%2F1');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toContain('noopener');
    expect(link.className).toBe('requirement-project-open');
    await user.click(screen.getByText('项目名称'));
    await user.tab(); expect(document.activeElement).toBe(link);
    fireEvent.click(link);
    expect(row).not.toHaveBeenCalled();
});

it('only overflowing names get a keyboard tooltip; Escape stays on the label and column resizing rechecks overflow', async () => {
    let width = 80; let resize = () => {};
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(() => width);
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(180);
    vi.stubGlobal('ResizeObserver', class { constructor(private cb: () => void) {} observe(element: Element) { if (element.classList.contains('requirement-relation-name') && this.cb.length === 0) resize = this.cb; } unobserve() {} disconnect() {} });
    const escape = vi.fn(); const user = userEvent.setup();
    render(<ThemeProvider><div onKeyDown={escape}><RequirementRelationCell value="完整空间名称" /></div></ThemeProvider>);
    await user.tab();
    expect((await screen.findByRole('tooltip')).textContent).toBe('完整空间名称');
    const focus = document.activeElement;
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    expect(document.activeElement).toBe(focus); expect(escape).not.toHaveBeenCalled();
    act(() => { width = 300; resize(); });
    expect(screen.getByText('完整空间名称', { selector: '.requirement-relation-name' }).getAttribute('tabindex')).toBeNull();
});

it('empty projects do not offer a dead link or decorative icon', () => {
    const { container } = render(<ThemeProvider><RequirementRelationCell value="-" project /></ThemeProvider>);
    expect(screen.queryByRole('link')).toBeNull(); expect(container.querySelector('svg')).toBeNull();
    expect(container.querySelector('.requirement-relation-cell')?.textContent).toBe('-');
});

it('the query adapter preserves project identity and uses safe dictionary names for project, iteration and space', async () => {
    const { createRequirementManagementQueryAdapter } = await import('@/views/project-space/requirementManagementQueryAdapter');
    const query = createRequirementManagementQueryAdapter([], { search: async () => ({
        entity: 'requirement', items: [{ id: 'r', projectId: 'p', iterationId: 'i', spaceId: 's' }],
        dicts: { project: { p: '项目甲' }, iteration: { i: '迭代甲' } },
        pagination: { page: 1, pageSize: 20, total: 1, hasMore: false },
    }) }, [{ key: 'iteration', label: '所属迭代', jsonPath: '$.iterationId', dictKey: 'iteration' }, { key: 'space_id', label: '所属空间', jsonPath: '$.spaceId', dictKey: 'space_id' }]);
    const result = await query({ page: 1, pageSize: 20, config: {} });
    expect(result.list[0].projectId).toBe('p'); expect(result.list[0].projectName).toBe('项目甲');
    expect(result.list[0].queryColumnValues).toEqual({ iteration: '迭代甲', space_id: '空间名称未能加载' });
});
