import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { request } from '@/utils/request';
import { RequirementSummaryCell } from './RequirementSummaryCell';

vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>(), showNotification: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { patch: vi.fn() } }));
const openRow = vi.fn();
const refresh = vi.fn();
function mount() {
    render(<ThemeProvider><div onClick={openRow}><RequirementSummaryCell value="原摘要" rowId="req-a" /></div><button>其他位置</button></ThemeProvider>);
}
beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(request.patch).mockResolvedValue({});
    window.addEventListener('aicp:list-refresh', refresh);
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => { window.removeEventListener('aicp:list-refresh', refresh); vi.unstubAllGlobals(); });

it('opens with keyboard, never saves on blur, and discards the draft on cancel', async () => {
    const user = userEvent.setup(); mount();
    await user.tab(); await user.keyboard('{Enter}');
    const input = screen.getByRole('textbox', { name: '编辑需求摘要' });
    expect(document.activeElement).toBe(input);
    await user.type(input, '修改');
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '取消编辑摘要' }));
    expect(request.patch).not.toHaveBeenCalled();
    await user.keyboard('{Enter}');
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '编辑摘要：原摘要' }));
    await user.keyboard(' ');
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('原摘要');
    expect(openRow).not.toHaveBeenCalled();
});

it('Escape cancels from the input and from action buttons without a request', async () => {
    const user = userEvent.setup(); mount();
    await user.click(screen.getByRole('button', { name: '编辑摘要：原摘要' }));
    await user.type(screen.getByRole('textbox'), '草稿'); await user.keyboard('{Escape}');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '编辑摘要：原摘要' }));
    await user.keyboard('{Enter}'); await user.tab(); await user.tab(); await user.keyboard('{Escape}');
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(request.patch).not.toHaveBeenCalled();
});

it('Enter adds a newline while IME composition prevents both save shortcuts and Escape', async () => {
    const user = userEvent.setup(); mount();
    await user.click(screen.getByRole('button', { name: '编辑摘要：原摘要' }));
    const input = screen.getByRole('textbox');
    await user.type(input, '{Enter}第二行');
    expect((input as HTMLTextAreaElement).value).toBe('原摘要\n第二行');
    expect(request.patch).not.toHaveBeenCalled();
    fireEvent.compositionStart(input);
    fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true });
    fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.getByRole('textbox')).toBe(input);
    fireEvent.compositionEnd(input);
    fireEvent.keyDown(input, { key: 'Enter', metaKey: true, isComposing: true });
    fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true, keyCode: 229 });
    expect(request.patch).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: 'Enter', metaKey: true });
    await waitFor(() => expect(request.patch).toHaveBeenCalledTimes(1));
    expect(request.patch).toHaveBeenCalledWith('/api/requirements/req-a', { summary: '原摘要\n第二行' });
});

it('skips unchanged saves and allows clearing an existing summary', async () => {
    const user = userEvent.setup(); mount();
    await user.click(screen.getByRole('button', { name: '编辑摘要：原摘要' }));
    await user.click(screen.getByRole('button', { name: '保存摘要' }));
    expect(request.patch).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '编辑摘要：原摘要' }));
    await user.clear(screen.getByRole('textbox'));
    await user.click(screen.getByRole('button', { name: '保存摘要' }));
    expect(request.patch).toHaveBeenCalledWith('/api/requirements/req-a', { summary: '' });
    expect(await screen.findByRole('button', { name: '编辑摘要：暂无' })).toBeTruthy();
    expect(refresh).toHaveBeenCalledTimes(1);
});

it('locks duplicate submission and keeps the latest saved value before list refresh', async () => {
    let resolve!: (value: object) => void;
    vi.mocked(request.patch).mockReturnValue(new Promise(r => { resolve = r; }));
    const user = userEvent.setup(); mount();
    await user.click(screen.getByRole('button', { name: '编辑摘要：原摘要' }));
    const input = screen.getByRole('textbox');
    await user.clear(input); await user.type(input, ' 新摘要 ');
    fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true });
    fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true });
    fireEvent.keyDown(input, { key: 'Escape' });
    expect(request.patch).toHaveBeenCalledTimes(1);
    expect((input as HTMLTextAreaElement).readOnly).toBe(true);
    expect(screen.getByRole('status').textContent).toBe('正在保存摘要');
    await act(async () => { resolve({}); });
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '编辑摘要：新摘要' }));
    await user.keyboard('{Enter}');
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('新摘要');
});

it('retains the draft and offers retry after failure', async () => {
    vi.mocked(request.patch).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({});
    const user = userEvent.setup(); mount();
    await user.click(screen.getByRole('button', { name: '编辑摘要：原摘要' }));
    await user.clear(screen.getByRole('textbox')); await user.type(screen.getByRole('textbox'), '保留草稿');
    await user.click(screen.getByRole('button', { name: '保存摘要' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('保留草稿');
    expect(document.activeElement).toBe(screen.getByRole('textbox'));
    expect(refresh).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '保存摘要' }));
    expect(await screen.findByRole('button', { name: '编辑摘要：保留草稿' })).toBeTruthy();
    expect(refresh).toHaveBeenCalledTimes(1);
});
