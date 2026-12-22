import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, afterEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { EntityGroupPopover } from './EntityGroupPopover';
import { RequirementGroupPopover } from './RequirementGroupPopover';
import type { EntityFieldDef } from './advancedEntityTypes';
vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>(), showNotification: vi.fn() }));
vi.unmock('@gate/popover');
const fields: EntityFieldDef[] = [
    { key: 'status', label: '需求状态', type: 'enum', groupable: true, operators: [] },
    { key: 'priority', label: '优先级', type: 'enum', groupable: true, operators: [] },
    { key: 'regional_collaboration_team', label: '协作团队', type: 'text', groupable: true, operators: ['eq'] },
    { key: 'created', label: '创建时间', type: 'date', groupable: true, operators: [] },
];
const applied = vi.fn();
const retry = vi.fn();
function Harness({ initial = ['status'], pending = false, failed = false }: { initial?: string[]; pending?: boolean; failed?: boolean }) {
    const [value, setValue] = useState(initial);
    const [open, setOpen] = useState(false);
    return <ThemeProvider><RequirementGroupPopover fields={fields} value={value} open={open} onOpenChange={setOpen}
        onChange={(next) => { applied(next); setValue(next); }} queryFeedback={{ pending, failed, onRetry: retry }} />
        <button>面板外</button></ThemeProvider>;
}
beforeEach(() => {
    applied.mockClear(); retry.mockClear();
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => vi.unstubAllGlobals());

it('clears only the draft, cancels without applying, then applies once and closes immediately', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '分组 (1)' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '第 1 级分组字段' })));
    await user.click(screen.getByRole('button', { name: '清空全部条件' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '添加分组' })));
    expect(screen.getByRole('button', { name: '分组 (1)' })).toBeTruthy();
    expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '分组 (1)' })));
    await user.keyboard('{Enter}');
    expect(screen.getByDisplayValue('需求状态')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '清空全部条件' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith([]);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '分组' }));
    await user.click(screen.getByRole('button', { name: '分组' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledTimes(1);
});

it('keeps selected labels through category search and handles Escape one layer at a time', async () => {
    const user = userEvent.setup(); render(<Harness initial={['status', 'priority']} />);
    const trigger = screen.getByRole('button', { name: '分组 (2)' });
    await user.click(trigger);
    const field = screen.getByRole('textbox', { name: '第 1 级分组字段' });
    await waitFor(() => expect(document.activeElement).toBe(field));
    await user.click(field);
    await user.click(await screen.findByRole('tab', { name: '时间' }));
    expect(screen.queryByRole('tab', { name: '关系' })).toBeNull();
    expect(screen.getByRole('option', { name: '创建时间' })).toBeTruthy();
    expect(screen.queryByRole('option', { name: '需求状态' })).toBeNull();
    expect(screen.getByDisplayValue('需求状态')).toBeTruthy();
    expect(screen.getByDisplayValue('优先级')).toBeTruthy();
    await user.type(screen.getAllByPlaceholderText('搜索字段')[0], '不匹配');
    expect(screen.getByText('未找到匹配字段')).toBeTruthy();
    await user.keyboard('{Escape}');
    expect(screen.getByRole('dialog', { name: '设置分组' })).toBeTruthy();
    await waitFor(() => expect(document.activeElement).toBe(field));
    expect(screen.getByDisplayValue('需求状态')).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);
    await user.keyboard('{Enter}');
    expect(screen.getByDisplayValue('需求状态')).toBeTruthy();
    expect(screen.getByDisplayValue('优先级')).toBeTruthy();
    expect(applied).not.toHaveBeenCalled();
});

it('validates empty added fields, excludes duplicates, keeps the expanded grouping capacity and focuses edits', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '分组 (1)' }));
    await user.click(screen.getByRole('button', { name: '添加分组' }));
    const second = screen.getByRole('textbox', { name: '第 2 级分组字段' });
    await waitFor(() => expect(document.activeElement).toBe(second));
    expect(screen.getByRole('button', { name: '添加分组' }).hasAttribute('disabled')).toBe(false);
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).not.toHaveBeenCalled();
    await waitFor(() => expect(document.activeElement).toBe(second));
    expect(second.getAttribute('aria-invalid')).toBe('true');
    await user.click(second);
    expect(screen.queryByRole('option', { name: '需求状态' })).toBeNull();
    await user.click(await screen.findByRole('option', { name: '优先级' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith(['status', 'priority']);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '分组 (2)' }));
    await user.click(screen.getByRole('button', { name: '删除第 2 级分组' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '第 1 级分组字段' })));
});

it('selects collaboration team as the second-level group after requirement status', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '分组 (1)' }));
    await user.click(screen.getByRole('button', { name: '添加分组' }));
    await user.click(screen.getByRole('textbox', { name: '第 2 级分组字段' }));
    await user.click(await screen.findByRole('tab', { name: '文本' }));
    await user.click(await screen.findByRole('option', { name: '协作团队' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith(['status', 'regional_collaboration_team']);
});

it('supports keyboard reorder and outside cancellation without publishing the draft', async () => {
    const user = userEvent.setup(); render(<Harness initial={['status', 'priority']} />);
    await user.click(screen.getByRole('button', { name: '分组 (2)' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '第 1 级分组字段' })));
    screen.getByRole('button', { name: '调整第 2 级分组层级' }).focus();
    await user.keyboard('{ArrowUp}');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '调整第 1 级分组层级' })));
    expect((screen.getByRole('textbox', { name: '第 1 级分组字段' }) as HTMLInputElement).value).toBe('优先级');
    expect(screen.getByText('已移至第 1 级，尚未应用')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '面板外' }));
    await user.click(screen.getByRole('button', { name: '分组 (2)' }));
    expect((screen.getByRole('textbox', { name: '第 1 级分组字段' }) as HTMLInputElement).value).toBe('需求状态');
    expect(applied).not.toHaveBeenCalled();
});

it('keeps the three-level limit and applies a dragged legacy grouping order only on confirmation', async () => {
    const user = userEvent.setup();
    render(<ThemeProvider><EntityGroupPopover fields={fields} value={['status', 'priority', 'created']}
        onChange={applied} trigger={<button>关联需求分组</button>} /></ThemeProvider>);
    await user.click(screen.getByRole('button', { name: '关联需求分组' }));
    expect((screen.getByRole('button', { name: '添加分组' }) as HTMLButtonElement).disabled).toBe(true);
    const handle = screen.getByRole('button', { name: '调整第 3 级分组层级' });
    const target = screen.getByRole('textbox', { name: '第 1 级分组字段' }).closest('.requirement-group-row')!;
    const dataTransfer = { effectAllowed: '', setData: vi.fn() };
    fireEvent.dragStart(handle, { dataTransfer });
    fireEvent.dragOver(target, { dataTransfer });
    fireEvent.drop(target, { dataTransfer });
    expect((screen.getByRole('textbox', { name: '第 1 级分组字段' }) as HTMLInputElement).value).toBe('创建时间');
    expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith(['created', 'status', 'priority']);
});

it('preserves applied counts through loading, blocks repeat apply and exposes retry on failure', async () => {
    const user = userEvent.setup(); const { rerender } = render(<Harness pending />);
    const trigger = screen.getByRole('button', { name: '分组 (1)' });
    expect(trigger.getAttribute('aria-busy')).toBe('true');
    await user.click(trigger);
    await user.click(screen.getByRole('button', { name: '清空全部条件' }));
    await user.click(screen.getByRole('button', { name: '更新中…' }));
    expect(applied).not.toHaveBeenCalled();
    rerender(<Harness failed />);
    expect(trigger.querySelector('.app-concentric-loading')).toBeNull();
    await user.click(screen.getByRole('button', { name: '重试分组查询' }));
    expect(retry).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('button', { name: '分组 (1)' })).toBeTruthy();
    rerender(<Harness />);
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith([]);
    rerender(<Harness pending />);
    expect(screen.getByRole('button', { name: '分组' }).getAttribute('aria-busy')).toBe('true');
});


it('preserves custom triggers, cancels legacy-entry drafts with Escape and supports disabled state', async () => {
    const user = userEvent.setup();
    const { rerender } = render(<ThemeProvider><EntityGroupPopover fields={fields} value={['status']} onChange={applied}
        trigger={<button>关联需求分组</button>} /></ThemeProvider>);
    const trigger = screen.getByRole('button', { name: '关联需求分组' });
    await user.click(trigger);
    await user.click(screen.getByRole('button', { name: '清空全部条件' }));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);
    expect(applied).not.toHaveBeenCalled();
    await user.click(trigger);
    expect(screen.getByDisplayValue('需求状态')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '清空全部条件' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledExactlyOnceWith([]);
    rerender(<ThemeProvider><EntityGroupPopover fields={fields} value={['status']} onChange={applied} disabled
        trigger={<button>关联需求分组</button>} /></ThemeProvider>);
    expect((trigger as HTMLButtonElement).disabled).toBe(true);
});
