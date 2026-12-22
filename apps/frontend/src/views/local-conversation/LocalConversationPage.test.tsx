import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import LocalConversationPage from './LocalConversationPage';

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
vi.mock('@gate/gate-ui', () => ({
    Button: ({ htmlType, children, ...props }: { htmlType?: 'submit'; children: React.ReactNode }) => <button type={htmlType} {...props}>{children}</button>,
    Empty: () => <span>暂无数据</span>,
}));
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });

test.each([undefined, 'workspace'])('creates Codex conversation and sends two messages with workspace %s', async (workspaceRef) => {
    history.replaceState(null, '', `/local-conversation?${workspaceRef ? `&workspace_ref=${workspaceRef}` : ''}`);
    const messages: Array<{ id: string; role: string; content: string }> = [];
    const historyPage = () => ({ messages: [...messages], runs: messages.length ? [{ id: 'run', status: 'completed', persisted_through_seq: 0 }] : [], has_more: false, older_cursor: '', latest_cursor: '', queue_paused: false });
    api.get.mockImplementation(async (url: string) => {
        if (url.includes('/history')) return { data: historyPage() };
        if (url.includes('/messages')) return { data: { items: [...messages] } };
        if (url.includes('/conversations/conversation/runs')) return { data: { items: [] } };
        if (url.includes('/runs/run')) return { data: { id: 'run', status: 'completed', persisted_through_seq: 0 } };
        return { data: { id: 'conversation' } };
    });
    api.post.mockImplementation(async (url: string, body: { content?: string }) => {
        if (url.endsWith('/sync')) return { data: historyPage() };
        if (url === '/api/execution/conversations') return { data: { id: 'conversation' } };
        messages.push({ id: String(messages.length), role: 'assistant', content: `回复：${body.content}` });
        return { data: { run: { id: 'run', status: 'queued', persisted_through_seq: 0 } } };
    });
    render(<LocalConversationPage />);
    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('就绪'));
    expect(api.post).toHaveBeenCalledWith('/api/execution/conversations', { provider: 'codex', title: 'Codex 对话', ...(workspaceRef ? { workspace_ref: workspaceRef } : {}) });
    for (const content of ['第一轮', '第二轮']) {
        fireEvent.change(screen.getByLabelText('消息'), { target: { value: content } });
        fireEvent.click(screen.getByRole('button', { name: '发送' }));
        await screen.findByText(`回复：${content}`);
    }
    expect(location.search).toContain('conversation_id=conversation');
    expect(api.post.mock.calls.filter(([url]) => url === '/api/execution/conversations/conversation/messages')).toHaveLength(2);
});

test('shows the actual workspace rejection instead of a generic Resume error', async () => {
    history.replaceState(null, '', '/local-conversation?conversation_id=existing');
    api.get.mockImplementation(async (url: string) => {
        if (url.includes('/history')) return { data: { messages: [], runs: [], has_more: false, older_cursor: '', latest_cursor: '' } };
        if (url.includes('/messages') || url.includes('/conversations/existing/runs')) return { data: { items: [] } };
        if (url.includes('/runs/failed')) return { data: { id: 'failed', status: 'failed', persisted_through_seq: 0, status_reason_code: 'workspace_unavailable', status_reason_message: 'workspace unavailable' } };
        return { data: { id: 'existing' } };
    });
    api.post.mockImplementation(async (url: string) => ({ data: url.endsWith('/sync') ? { messages: [], runs: [{ id: 'failed', status: 'failed', persisted_through_seq: 0 }], has_more: false, latest_cursor: '' } : { run: { id: 'failed' } } }));
    render(<LocalConversationPage />);
    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('就绪'));
    fireEvent.change(screen.getByLabelText('消息'), { target: { value: '你好' } });
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByText('执行结束：failed（workspace_unavailable：workspace unavailable）');
});

test('history failure is visible and does not create a replacement conversation', async () => {
    history.replaceState(null, '', '/local-conversation?conversation_id=existing');
    api.get.mockRejectedValue(new Error('Backend 历史加载失败'));
    render(<LocalConversationPage />);
    await screen.findByText('Backend 历史加载失败');
    expect(api.post).not.toHaveBeenCalled();
});

test('refresh displays Backend event_name history before subscribing to the active Run', async () => {
    history.replaceState(null, '', '/local-conversation?conversation_id=existing');
    vi.stubGlobal('WebSocket', class { send() {} close() {} });
    api.get.mockImplementation(async (url: string) => {
        if (url.includes('/history')) return { data: { messages: [], runs: [{ id: 'run', status: 'running', persisted_through_seq: 1 }], has_more: false, latest_cursor: '', older_cursor: '' } };
        if (url.includes('/messages')) return { data: { items: [] } };
        if (url.includes('/conversations/existing/runs')) return { data: { items: [{ id: 'run', status: 'running', persisted_through_seq: 1 }] } };
        if (url.includes('/events')) return { data: { items: [{ run_id: 'run', seq: 1, event_name: 'text.delta', data: { content: '刷新恢复的回复' } }] } };
        if (url.includes('/runs/run')) return { data: { id: 'run', status: 'running', persisted_through_seq: 1 } };
        return { data: { id: 'existing' } };
    });
    render(<LocalConversationPage />);
    await screen.findByText('刷新恢复的回复');
    expect(api.post).not.toHaveBeenCalled();
});
