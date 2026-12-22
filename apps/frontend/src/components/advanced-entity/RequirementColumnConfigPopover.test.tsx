import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, afterEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { RequirementColumnConfigPopover } from './RequirementColumnConfigPopover';
import { ColumnConfigPopover } from './ColumnConfigPopover';
import type { EntityColumnConfig } from './advancedEntityTypes';
vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>(), showNotification: vi.fn() }));
vi.unmock('@gate/popover');
const columns = [{ key: 'title', label: '名称', dataType: 'text' }, { key: 'status', label: '状态', dataType: 'enum' }, { key: 'date', label: '创建时间', dataType: 'timestamptz' }];
const initial: EntityColumnConfig = { visible: ['title', 'status'], order: ['title', 'status', 'date'], widths: { title: 333 }, fixedLeft: [] };
const applied = vi.fn();
function Harness() {
    const [value, setValue] = useState(initial);
    const [open, setOpen] = useState(false);
    return <ThemeProvider><RequirementColumnConfigPopover columns={columns} fields={[]} value={value} defaultValue={initial}
        open={open} onOpenChange={setOpen} onChange={(next) => { applied(next); setValue(next); }} /><button>面板外</button></ThemeProvider>;
}
beforeEach(() => {
    applied.mockClear(); HTMLElement.prototype.scrollIntoView = vi.fn();
    class TestPointerEvent extends MouseEvent { pointerId = 1; isPrimary = true; }
    vi.stubGlobal('PointerEvent', TestPointerEvent);
    HTMLElement.prototype.setPointerCapture = vi.fn();
    HTMLElement.prototype.hasPointerCapture = vi.fn(() => true);
    HTMLElement.prototype.releasePointerCapture = vi.fn();
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        const siblings = this.parentElement ? Array.from(this.parentElement.children).filter((item) => item.hasAttribute('data-column-row')) : [];
        const top = this.hasAttribute('data-column-row') ? siblings.indexOf(this) * 32 : 0;
        const height = this.classList.contains('requirement-column-list') ? 96 : 32;
        return { top, bottom: top + height, left: 0, right: 300, width: 300, height, x: 0, y: top, toJSON: () => ({}) };
    });
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });
it('gives legacy lists the same draft flow, protects required columns and preserves unsupported pin settings and widths', async () => {
    const user = userEvent.setup();
    const value = { ...initial, fixedLeft: ['title'] };
    render(<ThemeProvider><ColumnConfigPopover columns={columns} fields={[]} value={value}
        defaultValue={initial} requiredKeys={['title']} onChange={applied} iconOnly /></ThemeProvider>);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    expect(document.activeElement).toBe(screen.getByRole('searchbox', { name: '搜索列' }));
    expect(screen.getByRole('checkbox', { name: '名称' }).hasAttribute('disabled')).toBe(true);
    expect(screen.queryByRole('button', { name: /固定到左侧/ })).toBeNull();
    await user.click(screen.getByRole('checkbox', { name: '创建时间' }));
    expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(screen.getByRole('button', { name: '列配置' }));
    expect((screen.getByRole('checkbox', { name: '创建时间' }) as HTMLInputElement).checked).toBe(false);
    await user.click(screen.getByRole('checkbox', { name: '创建时间' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith({ ...value, visible: ['title', 'status', 'date'] });
    expect(screen.queryByRole('dialog')).toBeNull();
});
it('keeps custom column triggers and discards draft changes with Escape', async () => {
    const user = userEvent.setup();
    render(<ThemeProvider><ColumnConfigPopover columns={columns} value={initial} onChange={applied}
        trigger={<button>关联需求列配置</button>} /></ThemeProvider>);
    await user.click(screen.getByRole('button', { name: '关联需求列配置' }));
    await user.click(screen.getByRole('checkbox', { name: '创建时间' }));
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(applied).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '关联需求列配置' }));
});
it('edits a draft, applies and closes immediately, and cancels later edits to the latest applied state', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    expect(document.activeElement).toBe(screen.getByRole('searchbox', { name: '搜索列' }));
    await user.click(screen.getByRole('checkbox', { name: '创建时间' }));
    expect(screen.getByText('已选 3 / 3 列 · 固定 0 列')).toBeTruthy(); expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith({ ...initial, visible: ['title', 'status', 'date'] });
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '列配置' }));
    await user.click(screen.getByRole('button', { name: '列配置' }));
    expect(screen.getByRole('button', { name: '列配置' }).hasAttribute('data-column-active')).toBe(true);
    await user.click(screen.getByRole('button', { name: '应用' })); expect(applied).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '列配置' }));
    await user.click(screen.getByRole('checkbox', { name: '状态' }));
    await user.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '列配置' })));
    await user.keyboard('{Enter}');
    expect((screen.getByRole('checkbox', { name: '状态' }) as HTMLInputElement).checked).toBe(true);
    await user.click(screen.getByRole('button', { name: '恢复默认' })); expect(applied).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole('button', { name: '应用' })); expect(applied).toHaveBeenLastCalledWith(initial);
});
it('prevents hiding the last column and keeps full draft counts during search', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    await user.click(screen.getByRole('checkbox', { name: '状态' }));
    expect(screen.getByRole('checkbox', { name: '名称' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByText('至少保留一列')).toBeTruthy();
    await user.type(screen.getByRole('searchbox'), '创建');
    expect(screen.getByText('已选 1 / 3 列 · 固定 0 列')).toBeTruthy();
    expect(screen.getByRole('button', { name: '调整创建时间顺序' }).hasAttribute('disabled')).toBe(true);
    await user.type(screen.getByRole('searchbox'), '不存在'); expect(screen.getByText('未找到匹配列')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '清空搜索' }));
    expect(screen.getAllByRole('checkbox').filter(item => item.closest('[data-column-row]'))).toHaveLength(3);
    expect(document.activeElement).toBe(screen.getByRole('searchbox'));
    await user.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(applied).not.toHaveBeenCalled();
});
it('supports handle keyboard reorder and drag without applying, and ignores IME Escape', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    fireEvent.keyDown(screen.getByRole('searchbox'), { key: 'Escape', isComposing: true });
    expect(screen.getByRole('dialog')).toBeTruthy();
    const handle = screen.getByRole('button', { name: '调整名称顺序' });
    handle.focus(); await user.keyboard('{ArrowDown}');
    await waitFor(() => expect(document.activeElement).toBe(handle));
    expect(screen.getAllByRole('checkbox').filter(item => item.closest('[data-column-row]')).map((item) => item.getAttribute('aria-label'))).toEqual(['状态', '名称', '创建时间']);
    expect(applied).not.toHaveBeenCalled();
    fireEvent.pointerDown(handle, { clientX: 20, clientY: 48, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 20, clientY: 80 });
    fireEvent.pointerUp(handle, { clientX: 20, clientY: 80 });
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenLastCalledWith({ ...initial, order: ['status', 'date', 'title'] });
    await user.click(screen.getByRole('button', { name: '列配置' }));
    await user.click(screen.getByRole('button', { name: '恢复默认' }));
    await user.click(screen.getByRole('button', { name: '面板外' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(applied).toHaveBeenCalledTimes(1);
});

it('offers working up/down controls, retains focus at boundaries and never applies automatically', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    expect(screen.getByRole('button', { name: '上移名称' }).getAttribute('aria-disabled')).toBe('true');
    await user.click(screen.getByRole('button', { name: '下移名称' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '下移名称' })));
    await user.keyboard('{ArrowDown}');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '下移名称' })));
    expect(screen.getByRole('button', { name: '下移名称' }).getAttribute('aria-disabled')).toBe('true');
    await user.click(screen.getByRole('button', { name: '下移名称' }));
    expect(screen.getAllByRole('checkbox').filter(item => item.closest('[data-column-row]')).map((item) => item.getAttribute('aria-label'))).toEqual(['状态', '创建时间', '名称']);
    expect(applied).not.toHaveBeenCalled();
    await user.type(screen.getByRole('searchbox'), '名称');
    expect(screen.getByRole('button', { name: '上移名称' }).getAttribute('aria-disabled')).toBe('true');
    await user.click(screen.getByRole('button', { name: '上移名称' }));
    await user.click(screen.getByRole('button', { name: '清空搜索' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenLastCalledWith({ ...initial, order: ['status', 'date', 'title'] });
});

it('shows a full-row drag preview, accurate insertion side, and discards a cancelled drag', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    const handle = screen.getByRole('button', { name: '调整名称顺序' });
    const row = handle.closest('[data-column-row]')!;
    const target = screen.getByRole('checkbox', { name: '创建时间' }).closest('[data-column-row]')!;
    fireEvent.pointerDown(handle, { clientX: 20, clientY: 16, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 20, clientY: 80 });
    expect(document.querySelector('.requirement-column-drag-preview')?.textContent).toBe('名称');
    expect(row.hasAttribute('data-drag-source')).toBe(true);
    expect(target.getAttribute('data-drag-over')).toBe('after');
    fireEvent.keyDown(handle, { key: 'Escape' });
    expect(screen.getByRole('dialog')).toBeTruthy();
    expect(row.hasAttribute('data-drag-source')).toBe(false);
    expect(document.querySelector('.requirement-column-drag-preview')).toBeNull();
    expect(screen.getAllByRole('checkbox').filter(item => item.closest('[data-column-row]')).map((item) => item.getAttribute('aria-label'))).toEqual(['名称', '状态', '创建时间']);
    expect(applied).not.toHaveBeenCalled();
});

it('animates reordered rows and respects reduced motion without blocking the reorder', async () => {
    const user = userEvent.setup();
    const animate = vi.fn(() => ({ cancel: vi.fn() }));
    const original = HTMLElement.prototype.animate;
    HTMLElement.prototype.animate = animate as unknown as typeof original;
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        const siblings = this.parentElement ? Array.from(this.parentElement.children).filter((item) => item.hasAttribute('data-column-row')) : [];
        const top = this.hasAttribute('data-column-row') ? siblings.indexOf(this) * 32 : 0;
        return { top, bottom: top + 32, left: 0, right: 300, width: 300, height: 32, x: 0, y: top, toJSON: () => ({}) };
    });
    try {
        render(<Harness />); await user.click(screen.getByRole('button', { name: '列配置' }));
        await user.click(screen.getByRole('button', { name: '下移名称' }));
        expect(animate).toHaveBeenCalled();
        animate.mockClear();
        vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true })));
        await user.click(screen.getByRole('button', { name: '上移名称' }));
        expect(animate).not.toHaveBeenCalled();
        expect(screen.getAllByRole('checkbox').filter(item => item.closest('[data-column-row]'))[0].getAttribute('aria-label')).toBe('名称');
    } finally { rect.mockRestore(); HTMLElement.prototype.animate = original; }
});

it('ignores tiny pointer movements and cancels releases outside the list or interrupted gestures', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    const handle = screen.getByRole('button', { name: '调整名称顺序' });
    fireEvent.pointerDown(handle, { clientX: 20, clientY: 16, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 21, clientY: 17 });
    expect(document.querySelector('.requirement-column-drag-preview')).toBeNull();
    fireEvent.pointerUp(handle, { clientX: 21, clientY: 17 });
    fireEvent.pointerDown(handle, { clientX: 20, clientY: 16, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 20, clientY: 80 });
    fireEvent.pointerUp(handle, { clientX: 400, clientY: 80 });
    expect(document.querySelector('.requirement-column-drag-preview')).toBeNull();
    expect(screen.getAllByRole('checkbox').filter(item => item.closest('[data-column-row]'))[0].getAttribute('aria-label')).toBe('名称');
    fireEvent.pointerDown(handle, { clientX: 20, clientY: 16, button: 0 });
    fireEvent.pointerMove(handle, { clientX: 20, clientY: 80 });
    fireEvent.pointerCancel(handle);
    expect(document.querySelector('.requirement-column-drag-preview')).toBeNull();
    expect(screen.getAllByRole('checkbox').filter(item => item.closest('[data-column-row]'))[0].getAttribute('aria-label')).toBe('名称');
    expect(applied).not.toHaveBeenCalled();
});


it('pins only in the draft, keeps section boundaries, and preserves explicit unpin-all', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    await user.click(screen.getByRole('button', { name: '固定到左侧状态' }));
    expect(applied).not.toHaveBeenCalled();
    expect(screen.getAllByRole('checkbox').filter(item => item.closest('[data-column-row]')).map((item) => item.getAttribute('aria-label'))).toEqual(['状态', '名称', '创建时间']);
    expect(screen.getByRole('button', { name: '下移状态' }).getAttribute('aria-disabled')).toBe('true');
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenLastCalledWith({ ...initial, order: ['status', 'title', 'date'], visible: ['title', 'status'], fixedLeft: ['status'] });
    await user.click(screen.getByRole('button', { name: '列配置' }));
    await user.click(screen.getByRole('button', { name: '取消固定状态' }));
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(screen.getByRole('button', { name: '列配置' }));
    expect(screen.getByRole('button', { name: '取消固定状态' })).toBeTruthy();
    await user.click(screen.getByRole('checkbox', { name: '状态' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied.mock.lastCall?.[0].fixedLeft).toEqual([]);
});

it('selects all columns globally and restores view defaults on deselect without applying until requested', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    await user.click(screen.getByRole('button', { name: '日期' }));
    await user.click(screen.getByRole('checkbox', { name: '全选显示列' }));
    expect(screen.getByText('已选 3 / 3 列 · 固定 0 列')).toBeTruthy();
    expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenLastCalledWith({ ...initial, visible: ['title', 'status', 'date'] });
    await user.click(screen.getByRole('button', { name: '列配置' }));
    await user.click(screen.getByRole('checkbox', { name: '全选显示列' }));
    expect(screen.getByText('已选 2 / 3 列 · 固定 0 列')).toBeTruthy();
    expect(applied).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(screen.getByRole('button', { name: '列配置' }));
    expect((screen.getByRole('checkbox', { name: '全选显示列' }) as HTMLInputElement).checked).toBe(true);
    await user.click(screen.getByRole('checkbox', { name: '全选显示列' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenLastCalledWith(initial);
});

it('combines type and text filtering, preserves selections and disables reorder with hidden fields', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '列配置' }));
    const dates = screen.getByRole('button', { name: '日期' });
    dates.focus(); await user.keyboard('{Enter}');
    expect(dates.getAttribute('aria-pressed')).toBe('true');
    expect(screen.queryByRole('checkbox', { name: '名称' })).toBeNull();
    expect(screen.getByRole('button', { name: '调整创建时间顺序' }).hasAttribute('disabled')).toBe(true);
    await user.click(screen.getByRole('checkbox', { name: '创建时间' }));
    await user.type(screen.getByRole('searchbox'), '名称');
    expect(screen.getByText('未找到匹配列')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '清空搜索' }));
    expect((screen.getByRole('checkbox', { name: '创建时间' }) as HTMLInputElement).checked).toBe(true);
    await user.click(dates);
    expect(screen.getByRole('button', { name: '全部' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getAllByRole('checkbox').filter(item => item.closest('[data-column-row]'))).toHaveLength(3);
    expect(applied).not.toHaveBeenCalled();
    await user.keyboard('{Escape}');
    await user.click(screen.getByRole('button', { name: '列配置' }));
    expect((screen.getByRole('checkbox', { name: '创建时间' }) as HTMLInputElement).checked).toBe(false);
});
