import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { RequirementSortPopover } from './RequirementSortPopover';
import type { EntityFieldDef, EntitySortRule } from './advancedEntityTypes';
vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>(), showNotification: vi.fn() }));
vi.unmock('@gate/popover');
const fields: EntityFieldDef[] = [
    { key: 'created_at', label: '创建时间', type: 'date', operators: [], sortable: true },
    { key: 'title', label: '需求名称', type: 'text', operators: [], sortable: true },
    { key: 'priority', label: '优先级', type: 'enum', operators: [], sortable: true },
];
const applied = vi.fn();
const retry = vi.fn();
function Harness({ pending = false, failed = false }: { pending?: boolean; failed?: boolean }) {
    const [value, setValue] = useState<EntitySortRule[]>([{ field: 'created_at', order: 'desc' }]);
    const [open, setOpen] = useState(false);
    return <ThemeProvider><RequirementSortPopover fields={fields} value={value} onChange={(next) => { applied(next); setValue(next); }}
        open={open} onOpenChange={setOpen} queryFeedback={{ pending, failed, total: 10, onRetry: retry }} /><button>面板外</button></ThemeProvider>;
}
beforeEach(() => {
    applied.mockClear(); retry.mockClear();
    HTMLElement.prototype.scrollIntoView = vi.fn();
    class TestPointerEvent extends MouseEvent { pointerId = 1; isPrimary = true; }
    vi.stubGlobal('PointerEvent', TestPointerEvent);
    HTMLElement.prototype.setPointerCapture = vi.fn();
    HTMLElement.prototype.hasPointerCapture = vi.fn(() => true);
    HTMLElement.prototype.releasePointerCapture = vi.fn();
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        const siblings = this.parentElement ? Array.from(this.parentElement.children) : [];
        const top = this.hasAttribute('data-sort-row') ? siblings.indexOf(this) * 36 : 0;
        const height = this.classList.contains('requirement-sort-rules') ? this.children.length * 36 : 28;
        return { top, bottom: top + height, left: 0, right: 400, width: 400, height, x: 0, y: top, toJSON: () => ({}) };
    });
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

it('edits only draft, preserves applied count, applies once and closes immediately and cancels to latest applied value', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    expect(screen.getByRole('button', { name: '排序 (1)' })).toBeTruthy();
    expect(screen.getByText('未应用修改')).toBeTruthy();
    expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledWith([{ field: 'created_at', order: 'desc' }, { field: 'title', order: 'asc' }]);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '排序 (2)' }));
    await user.click(screen.getByRole('button', { name: '排序 (2)' }));
    expect(screen.getByText('已应用 · 共 10 条记录')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '排序 (2)' }));
    await user.click(screen.getByRole('button', { name: '删除第 1 级排序' }));
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(screen.getByRole('button', { name: '排序 (2)' }));
    expect(screen.getAllByRole('radiogroup')).toHaveLength(2);
    expect(applied).toHaveBeenCalledTimes(1);
});

it('supports tab, radio arrow keys, two-level Escape and focus return without applying', async () => {
    const user = userEvent.setup(); render(<Harness />);
    const trigger = screen.getByRole('button', { name: '排序 (1)' });
    await user.click(trigger);
    expect(document.activeElement).toBe(screen.getByRole('dialog'));
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '第 1 级排序字段' }));
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('radio', { name: '降序' }));
    await user.keyboard('{ArrowLeft}');
    expect(screen.getByRole('radio', { name: '升序' }).getAttribute('aria-checked')).toBe('true');
    await user.click(screen.getByRole('textbox', { name: '第 1 级排序字段' }));
    expect(await screen.findByRole('option', { name: '优先级' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('option', { name: '优先级' })).toBeNull());
    expect(screen.getByRole('dialog')).toBeTruthy();
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '第 1 级排序字段' })));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);
    expect(applied).not.toHaveBeenCalled();
});

it('reorders with keyboard and drag handle, excludes duplicates, and preserves focus after deleting the last rule', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    const handle = screen.getByRole('button', { name: '调整第 2 级排序优先级' });
    handle.focus(); await user.keyboard('{ArrowUp}');
    expect((screen.getByRole('textbox', { name: '第 1 级排序字段' }) as HTMLInputElement).value).toBe('需求名称');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '调整第 1 级排序优先级' })));
    fireEvent.pointerDown(handle, { clientX: 380, clientY: 14, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 380, clientY: 50 });
    fireEvent.pointerUp(handle, { clientX: 380, clientY: 50 });
    expect((screen.getByRole('textbox', { name: '第 1 级排序字段' }) as HTMLInputElement).value).toBe('创建时间');
    await user.click(screen.getByRole('textbox', { name: '第 2 级排序字段' }));
    expect(await screen.findByRole('option', { name: '优先级' })).toBeTruthy();
    expect(screen.queryByRole('option', { name: '创建时间' })).toBeNull();
    await user.keyboard('{Escape}');
    await user.click(screen.getByRole('button', { name: '删除第 2 级排序' }));
    await user.click(screen.getByRole('button', { name: '删除第 1 级排序' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '添加排序' })));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenLastCalledWith([]);
});

it('discards outside-click edits, ignores composing Escape and keeps failed rules available for retry', async () => {
    const user = userEvent.setup(); render(<Harness failed />);
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '重试排序查询' }));
    expect(retry).toHaveBeenCalledTimes(1);
    fireEvent.keyDown(document.activeElement!, { key: 'Escape', isComposing: true });
    expect(screen.getByRole('dialog')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    await user.click(screen.getByRole('button', { name: '面板外' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    expect(screen.getAllByRole('radiogroup')).toHaveLength(1);
    expect(applied).not.toHaveBeenCalled();
});

it('blocks repeated application while querying but retains editable draft and cancellation', async () => {
    const user = userEvent.setup(); render(<Harness pending />);
    const trigger = screen.getByRole('button', { name: '排序 (1)' });
    expect(trigger.getAttribute('aria-busy')).toBe('true');
    expect(trigger.querySelector('.app-concentric-loading')).toBeTruthy();
    await user.hover(trigger);
    const summary = await screen.findByRole('tooltip');
    expect(summary.textContent).toContain('创建时间');
    expect(summary.textContent).not.toContain('排序更新中');
    await user.click(trigger);
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    const apply = screen.getByRole('button', { name: '更新中…' });
    expect(apply.getAttribute('aria-disabled')).toBe('true');
    await user.click(apply); expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});


it('shows an unnumbered applied summary on hover/focus and dismisses it while editing', async () => {
    const user = userEvent.setup(); render(<Harness />);
    const trigger = screen.getByRole('button', { name: '排序 (1)' });
    await user.hover(trigger);
    const summary = await screen.findByRole('tooltip');
    expect(summary.textContent).toContain('创建时间');
    expect(summary.textContent).toContain('降序');
    expect(summary.textContent).not.toMatch(/[0-9]/);
    await user.click(trigger);
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.unhover(trigger);
    await user.tab(); await user.tab({ shift: true });
    const focusedSummary = await screen.findByRole('tooltip');
    expect(focusedSummary.textContent).toContain('创建时间');
    expect(focusedSummary.textContent).not.toContain('需求名称');
    await user.click(trigger);
    await user.click(screen.getByRole('button', { name: '删除第 1 级排序' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.hover(trigger);
    expect((await screen.findByRole('tooltip')).textContent).toContain('未设置排序');
});

it('offers arrow buttons with boundary and focus feedback while retaining each rule direction', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    expect(screen.getByRole('button', { name: '上移第 1 级排序' }).getAttribute('aria-disabled')).toBe('true');
    const down = screen.getByRole('button', { name: '下移第 1 级排序' });
    await user.click(down);
    await waitFor(() => expect(document.activeElement).toBe(down));
    expect(down.getAttribute('aria-disabled')).toBe('true');
    await user.click(down);
    expect((screen.getByRole('textbox', { name: '第 1 级排序字段' }) as HTMLInputElement).value).toBe('需求名称');
    expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith([{ field: 'title', order: 'asc' }, { field: 'created_at', order: 'desc' }]);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '排序 (2)' }));
    await user.click(screen.getByRole('button', { name: '上移第 2 级排序' }));
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(screen.getByRole('button', { name: '排序 (2)' }));
    expect((screen.getByRole('textbox', { name: '第 1 级排序字段' }) as HTMLInputElement).value).toBe('需求名称');
});

it('previews the field and direction, marks the insertion side and cancels only dragging on Escape', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    const handle = screen.getByRole('button', { name: '调整第 1 级排序优先级' });
    const target = screen.getByRole('textbox', { name: '第 2 级排序字段' }).closest('[data-sort-row]')!;
    fireEvent.pointerDown(handle, { clientX: 380, clientY: 14, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 380, clientY: 50 });
    expect(document.querySelector('.requirement-sort-drag-preview')?.textContent).toBe('创建时间 · 降序');
    expect(handle.closest('[data-sort-row]')?.getAttribute('data-drag-source')).toBe('true');
    expect(target.getAttribute('data-drag-over')).toBe('after');
    await user.keyboard('{Escape}');
    expect(screen.getByRole('dialog')).toBeTruthy();
    expect(document.querySelector('.requirement-sort-drag-preview')).toBeNull();
    expect((screen.getByRole('textbox', { name: '第 1 级排序字段' }) as HTMLInputElement).value).toBe('创建时间');
    expect(applied).not.toHaveBeenCalled();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '排序 (1)' }));
});

it('ignores tiny gestures, outside releases and pointer cancellation, and cleans up on unmount', async () => {
    const user = userEvent.setup(); const { unmount } = render(<Harness />);
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    const handle = screen.getByRole('button', { name: '调整第 1 级排序优先级' });
    fireEvent.pointerDown(handle, { clientX: 380, clientY: 14, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 381, clientY: 15 });
    expect(document.querySelector('.requirement-sort-drag-preview')).toBeNull();
    fireEvent.pointerUp(handle, { clientX: 381, clientY: 15 });
    fireEvent.pointerDown(handle, { clientX: 380, clientY: 14, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 380, clientY: 50 });
    fireEvent.pointerUp(handle, { clientX: 450, clientY: 50 });
    expect(document.querySelector('.requirement-sort-drag-preview')).toBeNull();
    expect((screen.getByRole('textbox', { name: '第 1 级排序字段' }) as HTMLInputElement).value).toBe('创建时间');
    fireEvent.pointerDown(handle, { clientX: 380, clientY: 14, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 380, clientY: 50 });
    fireEvent.pointerCancel(handle);
    expect(document.querySelector('.requirement-sort-drag-preview')).toBeNull();
    fireEvent.pointerDown(handle, { clientX: 380, clientY: 14, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 380, clientY: 50 });
    unmount();
    expect(document.querySelector('.requirement-sort-drag-preview')).toBeNull();
    expect(applied).not.toHaveBeenCalled();
});

it('animates keyboard reordering and honors reduced motion without blocking priority changes', async () => {
    const user = userEvent.setup();
    const original = HTMLElement.prototype.animate;
    const animate = vi.fn(() => ({ cancel: vi.fn() }));
    HTMLElement.prototype.animate = animate as unknown as typeof original;
    try {
        render(<Harness />); await user.click(screen.getByRole('button', { name: '排序 (1)' }));
        await user.click(screen.getByRole('button', { name: '添加排序' }));
        await user.click(screen.getByRole('button', { name: '下移第 1 级排序' }));
        expect(animate).toHaveBeenCalled();
        animate.mockClear();
        vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true })));
        await user.keyboard('{ArrowUp}');
        expect(animate).not.toHaveBeenCalled();
        expect((screen.getByRole('textbox', { name: '第 1 级排序字段' }) as HTMLInputElement).value).toBe('创建时间');
        expect(applied).not.toHaveBeenCalled();
    } finally { HTMLElement.prototype.animate = original; }
});


it('restores creation time descending as a cancellable draft and only submits on apply', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    expect((screen.getByRole('button', { name: '恢复默认' }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByText('自上而下依次排序 · 拖动或点击箭头调序')).toBeNull();
    await user.click(screen.getByRole('radio', { name: '升序' }));
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    await user.click(screen.getByRole('button', { name: '排序 (2)' }));
    applied.mockClear();
    await user.click(screen.getByRole('button', { name: '恢复默认' }));
    expect(screen.getAllByRole('radiogroup')).toHaveLength(1);
    expect((screen.getByRole('textbox', { name: '第 1 级排序字段' }) as HTMLInputElement).value).toBe('创建时间');
    expect(screen.getByRole('radio', { name: '降序' }).getAttribute('aria-checked')).toBe('true');
    expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(screen.getByRole('button', { name: '排序 (2)' }));
    expect(screen.getAllByRole('radiogroup')).toHaveLength(2);
    await user.click(screen.getByRole('button', { name: '恢复默认' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith([{ field: 'created_at', order: 'desc' }]);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});


it('restores the caller default without forcing creation time or publishing until apply', async () => {
    const user = userEvent.setup();
    render(<ThemeProvider><RequirementSortPopover fields={fields} value={[{ field: 'created_at', order: 'desc' }]}
        defaultValue={[{ field: 'title', order: 'asc' }]} open onOpenChange={vi.fn()} onChange={applied} /></ThemeProvider>);
    await user.click(screen.getByRole('button', { name: '恢复默认' }));
    expect(applied).not.toHaveBeenCalled();
    expect(screen.getByDisplayValue('需求名称')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith([{ field: 'title', order: 'asc' }]);
});
