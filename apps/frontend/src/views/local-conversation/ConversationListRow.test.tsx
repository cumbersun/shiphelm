import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { ConversationListRow } from './ConversationListRow';
const api = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
beforeEach(() => vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} })));
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
const row = { id: 'other', title: '另一个会话', status: 'active', provider: 'codex', workspace_ref: 'other-ref', last_model: null, updated_at: '2026-10-16T08:30:00Z' };
function mount(running = false) {
    const fetchLocal = vi.fn(async () => ({ ok: true, json: async () => ({ data: { path: '/other/project' } }) }));
    vi.stubGlobal('fetch', fetchLocal);
    api.get.mockResolvedValue({ data: { items: [] } });
    const changed = vi.fn().mockResolvedValue(undefined);
    const select = vi.fn();
    render(<ThemeProvider><ConversationListRow row={row} selected={false} running={running} disabled={false} onChanged={changed} onSelect={select} /></ThemeProvider>);
    return { changed, select, fetchLocal };
}
test('menu resolves its own workspace and renames without selecting or deleting', async () => {
    const { changed, select, fetchLocal } = mount();
    api.patch.mockResolvedValue({ data: { ...row, title: '新名称' } });
    fireEvent.click(screen.getByRole('button', { name: '另一个会话的更多操作' }));
    await screen.findByText('/other/project');
    expect(fetchLocal).toHaveBeenCalledWith(expect.stringContaining('conversation_id=other&workspace_ref=other-ref'), expect.anything());
    expect(screen.queryByText('删除会话')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重命名' }));
    fireEvent.change(await screen.findByRole('textbox', { name: '会话名称' }), { target: { value: ' 新名称 ' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(changed).toHaveBeenCalledWith(expect.objectContaining({ id: 'other', title: '新名称' })));
    expect(api.patch).toHaveBeenCalledWith('/api/execution/conversations/other', { title: '新名称' });
    expect(select).not.toHaveBeenCalled(); expect(api.post).not.toHaveBeenCalled();
});
test('running conversation cannot be archived', async () => {
    mount(true);
    fireEvent.click(screen.getByRole('button', { name: '另一个会话的更多操作' }));
    await screen.findByText('/other/project');
    expect(screen.getByRole('button', { name: '归档会话' }).hasAttribute('disabled')).toBe(true);
});

test('hover preview loads metadata only after dwelling, caches the directory, and never selects the conversation', async () => {
    const { fetchLocal, select } = mount();
    const trigger = screen.getByRole('button', { name: row.title });
    fireEvent.mouseEnter(trigger); fireEvent.mouseLeave(trigger);
    expect(fetchLocal).not.toHaveBeenCalled();
    expect(screen.queryByRole('tooltip')).toBeNull();
    fireEvent.mouseEnter(trigger);
    const card = await screen.findByRole('tooltip');
    await screen.findByText('工作目录：/other/project');
    expect(card.textContent).toContain('最后更新：');
    expect(card.querySelector('time')?.dateTime).toBe(row.updated_at);
    expect(card.textContent).toContain('CLI：Codex');
    expect(select).not.toHaveBeenCalled();
    expect(api.get).not.toHaveBeenCalled();
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    fireEvent.focus(trigger);
    await screen.findByRole('tooltip');
    expect(fetchLocal).toHaveBeenCalledTimes(1);
    fireEvent.mouseEnter(screen.getByRole('button', { name: '另一个会话的更多操作' }));
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    fireEvent.click(screen.getByRole('button', { name: '另一个会话的更多操作' }));
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});

test('directory failure remains distinct from loading and retries on the next preview', async () => {
    const { fetchLocal } = mount();
    fetchLocal.mockRejectedValueOnce(new Error('offline'));
    const trigger = screen.getByRole('button', { name: row.title });
    fireEvent.focus(trigger);
    await screen.findByText('工作目录：本机目录暂不可用');
    fireEvent.blur(trigger);
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    fireEvent.focus(trigger);
    await screen.findByText('工作目录：/other/project');
    expect(fetchLocal).toHaveBeenCalledTimes(2);
});

test('missing workspace and metadata never resolve to the current default directory', async () => {
    const fetchLocal = vi.fn(); vi.stubGlobal('fetch', fetchLocal);
    render(<ThemeProvider><ConversationListRow row={{ ...row, workspace_ref: null, updated_at: undefined, provider: null }} selected={false} running={false} disabled={false} onChanged={vi.fn()} onSelect={vi.fn()} /></ThemeProvider>);
    fireEvent.focus(screen.getByRole('button', { name: row.title }));
    const card = await screen.findByRole('tooltip');
    expect(card.textContent).toContain('未记录工作目录');
    expect(card.textContent).toContain('暂无记录');
    expect(card.textContent).toContain('未选择客户端');
    expect(fetchLocal).not.toHaveBeenCalled();
    fireEvent.scroll(window);
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});
