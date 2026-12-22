import { afterEach, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { api } from '@/lib/api';
import type { User } from '@/lib/types';
import { Dialog } from '@/components/ui/dialog';
import { UserPicker } from './UserPicker';

afterEach(() => vi.restoreAllMocks());
const candidate = { id: 'one', name: '测试用户', accountLabel: 'tester' };
const result = { items: [candidate], total: 1, page: 1, pageSize: 20 };
function Example() {
    const [query, setQuery] = useState('');
    const [value, setValue] = useState<User>();
    const [open, setOpen] = useState(true);
    return <Dialog title="用户表单" open={open} onOpenChange={setOpen}>
        <UserPicker query={query} onQueryChange={setQuery} value={value} onChange={setValue} />
        <input aria-label="下个字段" />
    </Dialog>;
}
it('keeps focus in search, closes only the picker with Escape, and tabs to the next form field', async () => {
    vi.spyOn(api, 'users').mockResolvedValue(result);
    const user = userEvent.setup();
    render(<Example />);
    const input = screen.getByLabelText('选择已有用户');
    await user.type(input, 'test');
    await screen.findByRole('option');
    expect(document.activeElement).toBe(input);
    await user.keyboard('{Escape}');
    expect(screen.getByRole('dialog', { name: '用户表单' })).toBeTruthy();
    expect(input.getAttribute('aria-expanded')).toBe('false');
    await user.keyboard('{ArrowDown}');
    expect(input.getAttribute('aria-expanded')).toBe('true');
    await user.tab();
    expect(document.activeElement).toBe(screen.getByLabelText('下个字段'));
    expect(input.getAttribute('aria-expanded')).toBe('false');
});
it('supports failure recovery and keyboard selection without losing the query', async () => {
    vi.spyOn(api, 'users').mockRejectedValueOnce(new Error('搜索失败'))
        .mockRejectedValueOnce(new Error('仍未连接')).mockResolvedValue(result);
    const user = userEvent.setup();
    render(<Example />);
    const input = screen.getByLabelText('选择已有用户');
    await user.type(input, 'test');
    await screen.findByRole('alert');
    expect((input as HTMLInputElement).value).toBe('test');
    expect(document.getElementById(input.getAttribute('aria-describedby')!)?.textContent).toContain('可按 Enter 重试');
    await user.keyboard('{Enter}');
    await screen.findByText(/仍未连接/);
    await user.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByRole('option');
    await user.keyboard('{ArrowDown}{Enter}');
    expect(screen.getByText('已选择：测试用户')).toBeTruthy();
    expect(document.activeElement).toBe(input);
    expect(input.getAttribute('aria-expanded')).toBe('false');
});
it('ignores a late response and does not allow the previous query results to be selected', async () => {
    let resolveOld!: (value: typeof result) => void;
    const search = vi.spyOn(api, 'users').mockImplementationOnce(() => new Promise((resolve) => { resolveOld = resolve; }))
        .mockResolvedValue({ ...result, items: [{ ...candidate, id: 'two', name: '新结果' }] });
    const user = userEvent.setup();
    render(<Example />);
    const input = screen.getByLabelText('选择已有用户');
    await user.type(input, 'old');
    await waitFor(() => expect(search).toHaveBeenCalledOnce());
    await user.clear(input);
    await user.type(input, 'new');
    await screen.findByRole('option', { name: /新结果/ });
    await act(async () => resolveOld(result));
    expect(screen.queryByRole('option', { name: /测试用户/ })).toBeNull();
    await user.keyboard('{ArrowDown}{Enter}');
    expect(screen.getByText('已选择：新结果')).toBeTruthy();
});
it('does not search or select during Chinese input composition', async () => {
    const search = vi.spyOn(api, 'users').mockResolvedValue(result);
    render(<Example />);
    const input = screen.getByLabelText('选择已有用户');
    fireEvent.compositionStart(input);
    fireEvent.change(input, { target: { value: '测' } });
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 300)); });
    expect(search).not.toHaveBeenCalled();
    fireEvent.compositionEnd(input);
    await screen.findByRole('option');
    expect(search).toHaveBeenCalledOnce();
    expect(screen.queryByText('已选择：测试用户')).toBeNull();
});
