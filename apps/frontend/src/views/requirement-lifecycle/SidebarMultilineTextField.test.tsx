import { forwardRef } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { SidebarMultilineTextField } from './SidebarMultilineTextField';
import { notifyRequirementDetailEditStart } from './requirementDetailEditSession';

vi.mock('@gate/gate-ui', () => ({
    Tooltip: ({ children }: any) => children,
    Textarea: forwardRef<HTMLTextAreaElement, any>(function Textarea({ autosize, minRows, maxRows, resize, classNames, ...props }, ref) {
        return <textarea {...props} ref={ref} />;
    }),
}));
afterEach(() => vi.restoreAllMocks());
const base = { label: '验收信息', value: '原内容', resetKey: 'r1', hint: '补充测试地址等', placeholder: '填写验收信息' };

it.each(['取消', 'Escape', '外部关闭', '切换字段'])('%s 丢弃草稿，失焦不提交', async action => {
    const user = userEvent.setup(); const save = vi.fn(); const outerEscape = vi.fn();
    render(<div onKeyDown={e => { if (e.key === 'Escape') outerEscape(); }}><button>其他字段</button><SidebarMultilineTextField {...base} onSave={save} /></div>);
    const trigger = screen.getByRole('button', { name: '编辑验收信息' });
    await user.click(trigger);
    const input = screen.getByRole('textbox', { name: '验收信息' });
    expect(document.activeElement).toBe(input);
    await user.clear(input); await user.type(input, '草稿');
    if (action === '取消') await user.click(screen.getByRole('button', { name: '取消' }));
    if (action === 'Escape') await user.keyboard('{Escape}');
    if (action === '外部关闭') await user.click(screen.getByRole('button', { name: '其他字段' }));
    if (action === '切换字段') act(() => notifyRequirementDetailEditStart());
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(save).not.toHaveBeenCalled();
    expect(trigger.textContent).toContain('原内容');
    if (action === 'Escape' || action === '取消') expect(document.activeElement).toBe(trigger);
    if (action === '外部关闭') expect(document.activeElement).toBe(screen.getByRole('button', { name: '其他字段' }));
    expect(outerEscape).not.toHaveBeenCalled();
    await user.click(trigger);
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('原内容');
});

it('保存失败保留草稿并支持重试，成功后关闭', async () => {
    const user = userEvent.setup(); const save = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined);
    render(<SidebarMultilineTextField {...base} onSave={save} />);
    await user.click(screen.getByRole('button', { name: '编辑验收信息' }));
    await user.clear(screen.getByRole('textbox')); await user.type(screen.getByRole('textbox'), '新内容');
    await user.click(screen.getByRole('button', { name: '保存' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('新内容');
    await user.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(save).toHaveBeenCalledTimes(2); expect(save).toHaveBeenLastCalledWith('新内容');
});

it('保存中防重复请求及关闭，空字符串可明确保存', async () => {
    const user = userEvent.setup(); let resolve!: () => void;
    const save = vi.fn(() => new Promise<void>(done => { resolve = done; }));
    render(<SidebarMultilineTextField {...base} onSave={save} />);
    await user.click(screen.getByRole('button', { name: '编辑验收信息' }));
    await user.clear(screen.getByRole('textbox'));
    await user.dblClick(screen.getByRole('button', { name: '保存' }));
    expect(save).toHaveBeenCalledExactlyOnceWith('');
    expect((screen.getByRole('button', { name: '取消' }) as HTMLButtonElement).disabled).toBe(true);
    await user.keyboard('{Escape}'); expect(screen.getByRole('dialog')).toBeTruthy();
    await act(async () => resolve());
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('Enter 换行、输入法确认不提交，输入法 Esc 不关闭浮层', async () => {
    const user = userEvent.setup(); const save = vi.fn();
    render(<SidebarMultilineTextField {...base} onSave={save} />);
    await user.click(screen.getByRole('button', { name: '编辑验收信息' }));
    const input = screen.getByRole('textbox');
    await user.clear(input); await user.type(input, '第一行{Enter}第二行');
    expect((input as HTMLTextAreaElement).value).toBe('第一行\n第二行');
    fireEvent.compositionStart(input);
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
    fireEvent.keyDown(input, { key: 'Escape', isComposing: true });
    expect(screen.getByRole('dialog')).toBeTruthy(); expect(save).not.toHaveBeenCalled();
    fireEvent.compositionEnd(input);
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('未变更不提交，空值使用共享占位，只读不可进入编辑', async () => {
    const user = userEvent.setup(); const save = vi.fn();
    const { rerender } = render(<SidebarMultilineTextField {...base} onSave={save} />);
    await user.click(screen.getByRole('button', { name: '编辑验收信息' }));
    await user.click(screen.getByRole('button', { name: '保存' }));
    expect(save).not.toHaveBeenCalled();
    rerender(<SidebarMultilineTextField {...base} value="" readOnly onSave={save} />);
    expect(screen.getByText('未设置验收信息')).toBeTruthy();
    const trigger = screen.getByRole('button', { name: '编辑验收信息' });
    expect((trigger as HTMLButtonElement).disabled).toBe(true);
    await user.click(trigger); expect(screen.queryByRole('dialog')).toBeNull();
});

it('长文本展开独立于编辑，只读仍可展开，切换需求重置', async () => {
    vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockReturnValue(120);
    const user = userEvent.setup(); const save = vi.fn();
    const { rerender } = render(<SidebarMultilineTextField {...base} readOnly onSave={save} />);
    await user.click(screen.getByRole('button', { name: '展开' }));
    expect(screen.getByRole('button', { name: '收起' }).getAttribute('aria-expanded')).toBe('true');
    expect(screen.queryByRole('dialog')).toBeNull(); expect(save).not.toHaveBeenCalled();
    rerender(<SidebarMultilineTextField {...base} resetKey="r2" value="另一个需求" onSave={save} />);
    expect(screen.getByRole('button', { name: '展开' }).getAttribute('aria-expanded')).toBe('false');
});

it('切换需求后旧请求的失败不会影响新草稿', async () => {
    const user = userEvent.setup(); let reject!: (reason: Error) => void;
    const save = vi.fn(() => new Promise<void>((_, fail) => { reject = fail; }));
    const { rerender } = render(<SidebarMultilineTextField {...base} onSave={save} />);
    await user.click(screen.getByRole('button', { name: '编辑验收信息' }));
    await user.type(screen.getByRole('textbox'), '修改');
    await user.click(screen.getByRole('button', { name: '保存' }));
    rerender(<SidebarMultilineTextField {...base} resetKey="r2" value="另一个需求" onSave={save} />);
    await user.click(screen.getByRole('button', { name: '编辑验收信息' }));
    await act(async () => reject(new Error('offline')));
    expect(screen.queryByRole('alert')).toBeNull();
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('另一个需求');
    expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(false);
});


it('项目多行字段保留外部失焦保存，失败保留草稿，Esc 仍取消', async () => {
    const user = userEvent.setup();
    const save = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined);
    render(<><button>其他属性</button><SidebarMultilineTextField {...base} saveOnDismiss onSave={save} /></>);
    await user.click(screen.getByRole('button', { name: '编辑验收信息' }));
    await user.clear(screen.getByRole('textbox')); await user.type(screen.getByRole('textbox'), '项目草稿');
    await user.click(screen.getByRole('button', { name: '其他属性' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(save).toHaveBeenCalledExactlyOnceWith('项目草稿');
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('项目草稿');
    await user.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '编辑验收信息' }));
    await user.type(screen.getByRole('textbox'), '不提交');
    await user.keyboard('{Escape}');
    expect(save).toHaveBeenCalledTimes(2);
});
