import { editComposer, appendComposerText } from './composerTestUtils';
import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { ThemeProvider } from '@/ui/compat';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ExecutionWorkspace, type WorkflowConversationScope } from './ExecutionWorkspace';
import { taskWorkspaceMemoryKey } from './useTaskWorkspace';

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn() }));
vi.mock('@/ui/compat', async (original) => ({ ...await original<typeof import('@/ui/compat')>(), showNotification: vi.fn() }));
// Fake the platform boundary, including its combined history/sync contract.
// Existing scenario fixtures still control messages and runs independently.
vi.mock('@/utils/request', () => {
    const history = async (id: string) => {
        const [messages, runs] = await Promise.all([api.get(`/api/execution/conversations/${id}/messages?page=1`, {}), api.get(`/api/execution/conversations/${id}/runs?page=1`, {})]);
        return { data: { messages: messages.data.items ?? [], runs: runs.data.items ?? [], older_cursor: '', latest_cursor: '', has_more: false, queue_paused: false } };
    };
    return { request: {
        get: (url: string, ...args: unknown[]) => {
            const match = url.match(/\/conversations\/([^/]+)\/history\?/);
            return match ? history(match[1]) : api.get(url, ...args);
        },
        post: (url: string, ...args: unknown[]) => {
            const match = url.match(/\/conversations\/([^/]+)\/sync$/);
            return match ? history(match[1]) : api.post(url, ...args);
        },
        patch: (...args: unknown[]) => api.patch(...args),
    } };
});
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: Object.assign((selector: (value: object) => unknown) => selector({ user: { userId: 'test-user' } }), { getState: () => ({ user: { userId: 'test-user' } }) }) }));
beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    let storageAvailable = false;
    try { storageAvailable = typeof globalThis.localStorage?.getItem === 'function'; } catch { /* Node can expose an unusable storage getter. */ }
    if (!storageAvailable) {
        const values = new Map<string, string>();
        vi.stubGlobal('localStorage', {
            getItem: (key: string) => values.get(key) ?? null,
            setItem: (key: string, value: string) => { values.set(key, String(value)); },
            removeItem: (key: string) => { values.delete(key); },
            clear: () => { values.clear(); },
        });
    }
});
afterEach(() => { cleanup(); localStorage.clear(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
const conversation = { id: 'c', title: '测试会话', work_item_id: 'task', provider: 'codex', status: 'active', workspace_ref: null, last_model: null };
function LocationProbe() { return <output data-testid="location">{useLocation().search}</output>; }
function mount(selected = true, workItemID = 'task', workflow?: WorkflowConversationScope) {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ThemeProvider><MemoryRouter initialEntries={[`/?task_tab=execution${selected ? `&${workflow ? `workflow_conversation_${workflow.stepId}` : 'execution_conversation'}=c` : ''}`]}><LocationProbe /><ExecutionWorkspace workflow={workflow} requirementID="req" workItemID={workItemID} taskTitle="开发" requirementNo="REQ-1" /></MemoryRouter></ThemeProvider></QueryClientProvider>);
}

test('unbound user with a confirmed stale conversation gets welcome and binding guidance', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    api.get.mockImplementation(async (url: string) => {
        if (url.endsWith('/conversations/c')) throw Object.assign(new Error('conversation not found'), { executionCode: 'conversation_not_found', httpStatus: 404 });
        return { data: url.endsWith('/local-gateway/status') ? { online: false, provider_capabilities: [] } : { items: [] } };
    });
    mount();
    await screen.findByRole('heading', { name: '你想从哪里开始？' });
    await screen.findByText('首次使用，请配置这台电脑的执行环境。');
    expect(screen.queryByText('conversation not found')).toBeNull();
    expect(screen.getByTestId('location').textContent).toBe('?task_tab=execution');
    fireEvent.click(screen.getAllByRole('button', { name: '配置环境' })[0]);
    await screen.findByRole('region', { name: '安装本机服务' });
    expect(api.post).not.toHaveBeenCalled();
});

test('late missing response cannot clear a newly selected valid conversation', async () => {
    let rejectMissing!: (error: Error) => void;
    const missing = new Promise((_, reject) => { rejectMissing = reject; });
    const next = { ...conversation, id: 'next', title: '另一会话' };
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    api.get.mockImplementation(async (url: string) => {
        if (url.endsWith('/conversations/c')) return missing;
        if (url.endsWith('/conversations/next')) return { data: next };
        return { data: url.endsWith('/local-gateway/status') ? { online: false, provider_capabilities: [] }
            : { items: url.includes('/conversations?') ? [conversation, next] : [] } };
    });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '另一会话' }));
    await waitFor(() => expect(screen.getByTestId('location').textContent).toContain('execution_conversation=next'));
    await act(async () => { rejectMissing(Object.assign(new Error('conversation not found'), { executionCode: 'conversation_not_found', httpStatus: 404 })); });
    expect(screen.getByTestId('location').textContent).toContain('execution_conversation=next');
    expect(screen.queryByText('conversation not found')).toBeNull();
});

test.each([
    new Error('network error'),
    Object.assign(new Error('server error'), { httpStatus: 500 }),
    Object.assign(new Error('forbidden'), { httpStatus: 403 }),
    Object.assign(new Error('endpoint not found'), { httpStatus: 404 }),
    new Error('conversation not found'),
])('real detail error remains retryable and does not clear selection: %s', async (error) => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    api.get.mockImplementation(async (url: string) => {
        if (url.endsWith('/conversations/c')) throw error;
        return { data: url.endsWith('/local-gateway/status') ? { online: false, provider_capabilities: [] } : { items: [] } };
    });
    mount();
    await screen.findByText(error.message);
    expect(screen.getByRole('button', { name: '重新加载会话' })).toBeTruthy();
    expect(screen.getByTestId('location').textContent).toContain('execution_conversation=c');
    await screen.findByText('首次使用，请配置这台电脑的执行环境。');
    expect(screen.queryByRole('heading', { name: '你想从哪里开始？' })).toBeNull();
});

test('Git info waits for the selected conversation workspace and clears the previous footer immediately', async () => {
    const next = { ...conversation, id: 'next', title: '新工程会话', workspace_ref: 'next-ref' };
    let resolveDirectory!: (value: unknown) => void;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
        if (url.includes('/workspaces/resolve?') && url.includes('conversation_id=next')) return new Promise((resolve) => { resolveDirectory = resolve; });
        const data = url.includes('/git/info?') ? { repository_name: 'project', web_url: '', branch: url.includes('workspace_ref=next-ref') ? 'next-branch' : 'old-branch', detached: false, commit: null }
            : url.includes('/git/changes?') ? { files: [], truncated: false }
            : { workspace_ref: 'old-ref', display_name: 'project', path: '/project' };
        return { ok: true, json: async () => ({ data }) };
    }));
    api.get.mockImplementation(async (url: string) => ({ data: url.includes('/local-gateway/status') ? healthyGateway
        : url.endsWith('/conversations/c') ? conversation : url.endsWith('/conversations/next') ? next
        : { items: url.includes('/conversations?') ? [conversation, next] : [] } }));
    mount();
    await screen.findByRole('button', { name: /工作目录：project/ }, { timeout: 5000 });
    fireEvent.click(screen.getByRole('button', { name: '展开文件面板' }));
    fireEvent.click(screen.getByRole('tab', { name: '改动' }));
    await screen.findByText('old-branch');
    fireEvent.click(screen.getByRole('button', { name: '新工程会话' }));
    await waitFor(() => expect(resolveDirectory).toBeTruthy());
    expect(screen.queryByText('old-branch')).toBeNull();
    expect(screen.queryByLabelText('Git 信息')).toBeNull();
    expect(screen.getByRole('status', { name: '正在加载工作目录' })).toBeTruthy();
    expect(screen.queryByText(/本机目录暂不可用/)).toBeNull();
    await act(async () => { resolveDirectory({ ok: true, json: async () => ({ data: { workspace_ref: 'next-ref', display_name: 'next', path: '/next' } }) }); });
    await screen.findByText('next-branch');
});

test('offline history remains readable; archive and restore do not send a Run', async () => {
    let status = 'active';
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    api.get.mockImplementation(async (url: string) => {
        if (url.endsWith('/local-gateway/status')) return { data: { online: false, provider_capabilities: [] } };
        if (url.includes('/messages')) return { data: { items: [{ id: 'm', role: 'assistant', content: '已保存的离线回复' }] } };
        if (url.includes('/runs')) return { data: { items: [] } };
        if (url.endsWith('/conversations/c')) return { data: { ...conversation, status } };
        return { data: { items: [{ ...conversation, status }, { ...conversation, id: 'other', title: '另一任务私有会话', work_item_id: 'other' }] } };
    });
    api.post.mockImplementation(async (url: string) => { status = url.endsWith('/archive') ? 'archived' : 'active'; return { data: {} }; });
    mount();
    await screen.findByText('已保存的离线回复');
    expect(screen.queryByText('另一任务私有会话')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '测试会话的更多操作' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '归档会话' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '归档会话' }));
    await waitFor(() => expect(screen.queryByRole('button', { name: '测试会话的更多操作' })).toBeNull());
    fireEvent.click(screen.getByRole('button', { name: '已归档会话' }));
    expect(screen.getByRole('button', { name: '归档记录，返回会话记录' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '新建会话' })).toBeNull();
    expect(screen.queryByRole('button', { name: '已归档会话' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '搜索会话' }));
    expect(screen.getByRole('searchbox', { name: '搜索会话标题' })).toBeTruthy();
    fireEvent.keyDown(screen.getByRole('searchbox', { name: '搜索会话标题' }), { key: 'Escape' });
    expect(screen.getByText('归档记录')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '新建会话' })).toBeNull();
    fireEvent.click(screen.getByText('归档记录'));
    expect(screen.getByText('会话记录')).toBeTruthy();
    expect(screen.getByRole('button', { name: '新建会话' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '已归档会话' }));
    fireEvent.click(await screen.findByRole('button', { name: '测试会话的更多操作' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '恢复会话' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '恢复会话' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2));
    expect(api.post.mock.calls.map(([url]) => url)).toEqual(['/api/execution/conversations/c/archive', '/api/execution/conversations/c/restore']);
});

test('new conversation is a draft and does not write even while offline', async () => {
    environmentFixture({ ...healthyGateway, online: false });
    mount();
    await screen.findByText('Codrive CLI 本机服务可访问，但尚未连接平台，请检查网络和平台地址', {}, { timeout: 6500 });
    fireEvent.click(screen.getByRole('button', { name: '新建会话' }));
    await screen.findByRole('heading', { name: '你想从哪里开始？' });
    expect(api.post).not.toHaveBeenCalled();
});

test('directory tree and UTF-8 preview use only localhost HTTP, including HTML as text', async () => {
    const fetchLocal = vi.fn(async (url: string) => ({ ok: true, json: async () => ({ data: url.includes('/files/content') ? { content: '<h1>只读 UTF-8 文件正文</h1>' } : url.includes('/files?') ? { entries: [{ name: 'readme.html', path: 'readme.html', type: 'file', size: 20 }], truncated: false } : { workspace_ref: 'local-ref', display_name: 'project', path: '/local/project' } }) }));
    vi.stubGlobal('fetch', fetchLocal);
    api.get.mockImplementation(async (url: string) => ({ data: url.includes('/local-gateway/status') ? { online: true, supports_conversation_ws_v1: true, provider_capabilities: [{ provider: 'codex', installed: true, available: true, models: [] }] } : url.endsWith('/conversations/c') ? conversation : { items: [] } }));
    mount();
    expect(screen.queryByRole('button', { name: '浏览本地文件' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '展开文件面板' }));
    expect(screen.queryByRole('button', { name: '关闭文件面板' })).toBeNull();
    expect(screen.getByRole('tab', { name: '产物' }).getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('tab', { name: '改动' }).getAttribute('aria-selected')).toBe('false');
    fireEvent.click(screen.getByRole('tab', { name: '目录' }));
    fireEvent.click(await screen.findByRole('button', { name: 'readme.html' }));
    await screen.findByText('<h1>只读 UTF-8 文件正文</h1>');
    fireEvent.click(screen.getByRole('button', { name: '折叠文件面板' }));
    expect(screen.queryByRole('region', { name: 'readme.html 源代码' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '展开文件面板' }));
    expect(screen.getByRole('region', { name: 'readme.html 源代码' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '折叠会话列表' }));
    expect(screen.queryByRole('button', { name: '新建会话' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '展开会话列表' }));
    expect(screen.getByRole('button', { name: '新建会话' })).toBeTruthy();
    expect(document.querySelector('iframe')).toBeNull();
    expect(fetchLocal.mock.calls.every(([url]) => url.startsWith('http://127.0.0.1:18082/api/execution/v1/') || url === 'http://127.0.0.1:18082/api/gateway/status')).toBe(true);
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
});

const healthyGateway = { gateway_id: 'device', online: true, supports_conversation_ws_v1: true, upgrade_required: false, provider_capabilities: [{ provider: 'codex', installed: true, available: true, models: [] }] };
test.each(['success', 'denied', 'outside'] as const)('HTML reply preview preserves file-read authorization: %s', async (result) => {
    const doc = document.implementation.createHTMLDocument();
    const close = vi.fn();
    const popup = vi.spyOn(window, 'open').mockReturnValue({ document: doc, closed: false, close } as unknown as Window);
    const href = result === 'outside' ? '/other/a.html' : '/local/project/a.html';
    const fetchLocal = vi.fn(async (url: string) => {
        if (url.includes('/files/content') && result === 'denied') throw new Error('path_outside_workspace');
        return { ok: true, json: async () => ({ data: url.includes('/files/content') ? { content: '<button onclick="this.textContent=42">计算</button>' } : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) };
    });
    vi.stubGlobal('fetch', fetchLocal);
    api.get.mockImplementation(async (url: string) => ({ data: url.includes('/local-gateway/status') ? healthyGateway : url.endsWith('/conversations/c') ? conversation : { items: url.includes('/messages') ? [{ id: 'html', role: 'assistant', content: `[查看效果](${href})` }] : [] } }));
    mount();
    await screen.findByRole('button', { name: /工作目录：project/ });
    fireEvent.click(await screen.findByRole('button', { name: '查看效果' }));
    expect(popup).toHaveBeenCalledWith('about:blank', '_blank');
    if (result === 'success') {
        await waitFor(() => expect(doc.querySelector('iframe')?.srcdoc).toContain('计算'));
        expect(fetchLocal).toHaveBeenCalledWith(expect.stringContaining('/files/content?workspace_ref=ref&path=a.html'), expect.anything());
        expect(screen.queryByLabelText('本地文件查看器')).toBeNull();
    } else {
        await waitFor(() => expect(close).toHaveBeenCalled());
        expect(doc.querySelector('iframe')).toBeNull();
        if (result === 'outside') expect(fetchLocal.mock.calls.some(([url]) => url.includes('/files/content'))).toBe(false);
    }
    expect(api.post).not.toHaveBeenCalled();
    popup.mockRestore();
});

function environmentFixture(gateway: object | Error = healthyGateway, provider: string | null = 'codex') {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => ({ data: { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) }));
    api.get.mockImplementation(async (url: string) => {
        if (url.endsWith('/local-gateway/status')) {
            if (gateway instanceof Error) throw gateway;
            return { data: gateway };
        }
        return { data: url.endsWith('/conversations/c') ? { ...conversation, provider } : { items: [] } };
    });
}

test('pasted image-only first send retains the same reference on retry and clears after success', async () => {
    environmentFixture();
    URL.createObjectURL = vi.fn(() => 'blob:paste'); URL.revokeObjectURL = vi.fn();
    const reference = { id: 'a'.repeat(64), gateway_id: 'device', name: 'paste.png', mime_type: 'image/png', size_bytes: 3 };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => ({ data: url.endsWith('/attachments/images') ? reference : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) })));
    api.post.mockRejectedValueOnce(new Error('lost response')).mockResolvedValue({ data: conversation });
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    fireEvent.paste(screen.getByRole('textbox', { name: '消息' }), { clipboardData: { items: [{ kind: 'file', type: 'image/png', getAsFile: () => new File(['png'], 'paste.png', { type: 'image/png' }) }], getData: () => '' } });
    await waitFor(() => expect(screen.getByRole('button', { name: '发送' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByText(/发送结果尚未确认，草稿已保留/);
    expect(screen.getAllByAltText('paste.png').length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole('button', { name: '确认并重试' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2));
    expect(api.post.mock.calls[0][1]).toMatchObject({ initial_content: '', images: [reference] });
    expect(api.post.mock.calls[1][1]).toEqual(api.post.mock.calls[0][1]);
    await waitFor(() => expect(screen.queryByAltText('paste.png')).toBeNull());
});

test('selected Hub skill is sent as an ID on first message, not client supplied instructions', async () => {
    environmentFixture();
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string) => url === '/api/execution/skills' ? { data: { list: [{ id: 'skill-one', name: '技术方案' }] } } : url === '/api/execution/skills/skill-one/package' ? { data: { available: true } } : read(url));
    api.post.mockResolvedValue({ data: conversation });
    mount(false); await screen.findByRole('button', { name: '发送' });
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    fireEvent.click(screen.getByRole('button', { name: /Skills.*从 Skills Hub/ }));
    fireEvent.click(await screen.findByRole('button', { name: '技术方案' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '技术方案' }).getAttribute('aria-pressed')).toBe('true'));
    fireEvent.click(screen.getByRole('button', { name: '完成' }));
    await appendComposerText(screen.getByRole('textbox', { name: '消息' }), '请写技术方案');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledOnce());
    expect(api.post.mock.calls[0][1]).toMatchObject({ initial_content: '请写技术方案', skill_ids: ['skill-one'] });
    expect(api.post.mock.calls[0][1]).not.toHaveProperty('agent_snapshot');
});

test('first send atomically creates conversation with content and retries the same request', async () => {
    environmentFixture();
    api.post.mockRejectedValueOnce(new Error('lost response')).mockResolvedValue({ data: conversation });
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '第一句');
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByText(/发送结果尚未确认，草稿已保留/);
    expect(screen.getByRole('textbox', { name: '消息' }).textContent).toBe('第一句');
    const input = api.post.mock.calls[0][1];
    expect(input).toMatchObject({ requirement_id: 'req', work_item_id: 'task', provider: 'codex', initial_content: '第一句' });
    expect(input).not.toHaveProperty('title');
    expect(input).not.toHaveProperty('space_id');
    expect(input).not.toHaveProperty('path');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByRole('button', { name: '测试会话' });
    expect(api.post.mock.calls).toHaveLength(2);
    expect(api.post.mock.calls[1]).toEqual(api.post.mock.calls[0]);
});

test('Enter sends; Shift+Enter, IME confirmation and repeated keys do not send', async () => {
    environmentFixture();
    api.post.mockResolvedValue({ data: conversation });
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    const input = screen.getByRole('textbox', { name: '消息' });
    await editComposer(input, '回车发送验证');
    expect(fireEvent.keyDown(input, { key: 'Enter', shiftKey: true })).toBe(false);
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 229 });
    fireEvent.keyDown(input, { key: 'Enter', repeat: true });
    expect(api.post).not.toHaveBeenCalled();
    expect(fireEvent.keyDown(input, { key: 'Enter' })).toBe(false);
    await waitFor(() => expect(api.post).toHaveBeenCalledOnce());
    expect(api.post.mock.calls[0][1]).toMatchObject({ initial_content: '回车发送验证\n' });
    expect(document.querySelector('.cli-status')).toBeNull();
    expect(screen.queryByText('Enter 发送 · Shift+Enter 换行')).toBeNull();
});

test('existing conversation without a provider guides to a new conversation instead of unlocking the client', async () => {
    environmentFixture(healthyGateway, null);
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '新建会话选择客户端' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '选择执行工具' }).hasAttribute('disabled')).toBe(false));
    expect(screen.queryByRole('dialog')).toBeNull();
});

test('bound offline gateway offers command guidance without generating credentials', async () => {
    environmentFixture({ ...healthyGateway, online: false });
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    mount();
    await screen.findByText('Codrive CLI 已绑定，但当前离线，请启动本机服务');
    fireEvent.click(screen.getAllByRole('button', { name: '检查连接' })[0]);
    await screen.findByRole('region', { name: '安装本机服务' });
    expect(screen.queryByText('shiphelm-gateway start')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '查看常用命令' }));
    fireEvent.click(screen.getByRole('tab', { name: '启动' }));
    expect(screen.getByText('shiphelm-gateway start')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '返回连接配置' }));
    expect(screen.getByRole('region', { name: '安装本机服务' })).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(screen.queryByRole('region', { name: '安装本机服务' })).toBeNull();
});

test('check Codex really probes, disables duplicate checks and updates readiness', async () => {
    environmentFixture({ ...healthyGateway, provider_capabilities: [{ provider: 'codex', installed: false, available: false, models: [] }] });
    let finish!: (value: unknown) => void;
    const refresh = new Promise((resolve) => { finish = resolve; });
    const fetchLocal = vi.fn((url: string) => url.endsWith('/capabilities/codex/refresh') ? refresh : Promise.resolve({ ok: true, json: async () => ({ data: { workspace_ref: 'local', path: '/local', display_name: 'project' } }) }));
    vi.stubGlobal('fetch', fetchLocal);
    mount(false);
    fireEvent.click(await screen.findByRole('button', { name: '选择执行工具' }));
    fireEvent.click(screen.getByRole('button', { name: /Codex.*未检测到安装/ }));
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click((await screen.findAllByRole('button', { name: '检查安装' }))[0]);
    // Entering the tool step starts its probe automatically; do not queue a duplicate.
    await screen.findAllByRole('button', { name: /检测中/ });
    const checks = await screen.findAllByRole('button', { name: /检测中/ });
    checks.forEach((button) => expect(button.hasAttribute('disabled')).toBe(true));
    expect(fetchLocal.mock.calls.filter(([url]) => url.endsWith('/capabilities/codex/refresh'))).toHaveLength(1);
    expect(fetchLocal).toHaveBeenCalledWith('http://127.0.0.1:18082/api/execution/v1/capabilities/codex/refresh', expect.objectContaining({ method: 'POST', credentials: 'omit', body: '{}' }));
    finish({ ok: true, json: async () => ({ data: { provider_capabilities: healthyGateway.provider_capabilities } }) });
    await screen.findByText('Codex 已就绪，可以执行');
    expect(api.post).not.toHaveBeenCalled();
});

test('failed Codex refresh permits retry without blocking execution attempts', async () => {
    environmentFixture({ ...healthyGateway, provider_capabilities: [] });
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
        if (url.endsWith('/capabilities/codex/refresh')) throw new Error('offline');
        return { ok: true, json: async () => ({ data: { workspace_ref: 'local', path: '/local', display_name: 'project' } }) };
    }));
    mount(false);
    fireEvent.click(await screen.findByRole('button', { name: '选择执行工具' }));
    fireEvent.click(screen.getByRole('button', { name: /Codex.*未检测到安装/ }));
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click((await screen.findAllByRole('button', { name: '检查安装' }))[0]);
    fireEvent.click(await screen.findByRole('button', { name: '重新检测' }));
    await screen.findByText('重新检测失败，请检查 Codrive CLI 连接与版本后重试');
    expect(screen.queryByRole('button', { name: '发送' })).toBeNull();
    expect(screen.getByRole('button', { name: '重新检测' }).hasAttribute('disabled')).toBe(false);
});

test('confirmed unbound status with reachable local service opens account connection', async () => {
    environmentFixture({ ...healthyGateway, gateway_id: undefined, online: false });
    mount();
    await screen.findByText('首次使用，请配置这台电脑的执行环境。');
    fireEvent.click(screen.getAllByRole('button', { name: '配置环境' })[0]);
    await screen.findByRole('heading', { name: '连接账号' });
    expect(screen.queryByRole('button', { name: '生成绑定命令' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('其他操作'));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/local-gateway/install-token', {}));
});

test('failed status lookup is unknown, not unbound', async () => {
    environmentFixture(new Error('backend unavailable'));
    mount();
    await screen.findByText('无法获取 Codrive CLI 状态，请检查 服务连接');
    fireEvent.click(screen.getAllByRole('button', { name: '检查连接' })[0]);
    await screen.findByText('暂时无法确认账号连接');
    expect(screen.queryByRole('button', { name: '管理 Gateway 绑定' })).toBeNull();
    expect(screen.queryByRole('button', { name: '生成绑定命令' })).toBeNull();
});

test('initial check does not briefly offer installation', () => {
    environmentFixture();
    api.get.mockImplementation(() => new Promise(() => {}));
    mount(false);
    expect(screen.queryByText('正在检测执行环境')).toBeNull();
    expect(screen.getByRole('button', { name: '等待会话就绪' }).hasAttribute('disabled')).toBe(true);
    expect(screen.queryByText('首次使用，请配置这台电脑的执行环境。')).toBeNull();
});

test('localhost failure preserves binding and shows local connection guidance', async () => {
    environmentFixture();
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('local connection refused')));
    mount();
    await screen.findByText('Codrive CLI 已绑定，浏览器暂时无法访问本机工作目录');
    fireEvent.click(screen.getAllByRole('button', { name: '检查本机连接' })[0]);
    await screen.findByRole('region', { name: '安装本机服务' });
    expect(screen.getByRole('button', { name: '查看常用命令' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '生成绑定命令' })).toBeNull();
});

test('old gateway offers update without a standalone recheck or new credentials', async () => {
    environmentFixture({ ...healthyGateway, upgrade_required: true, supports_conversation_ws_v1: false });
    mount();
    await screen.findByText(/当前 Codrive CLI 版本不支持本地会话执行，请先更新。更新将保留/);
    expect(screen.queryByRole('button', { name: '重新检查' })).toBeNull();
    fireEvent.click(screen.getAllByRole('button', { name: '更新 Codrive CLI' })[0]);
    await screen.findByRole('heading', { name: '更新 ShipHelm Gateway' });
    expect(screen.queryByRole('button', { name: '生成绑定命令' })).toBeNull();
    expect(screen.queryByRole('button', { name: '管理 Gateway 绑定' })).toBeNull();
});

test.each([true, false])('legacy localhost gateway prompts upgrade before offline or binding (bound=%s)', async (bound) => {
    environmentFixture({ ...healthyGateway, gateway_id: bound ? 'device' : undefined, online: false });
    let upgraded = false;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => url.endsWith('/api/gateway/status')
        ? { ok: true, json: async () => ({ code: 200, data: { enabled: true, gateway_version: upgraded ? '0.4.2' : '0.3.9' } }) }
        : upgraded ? { ok: true, json: async () => ({ data: { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) }
            : { ok: false, status: 404, json: async () => { throw new Error('non-JSON legacy 404'); } }));
    mount();
    await screen.findByText(/当前 Codrive CLI 版本不支持本地会话执行，请先更新。更新将保留/);
    expect((screen.getByRole('textbox', { name: '消息' }).getAttribute('aria-disabled') === 'true')).toBe(true);
    expect(screen.queryByText('首次使用，请配置这台电脑的执行环境。')).toBeNull();
    api.get.mockImplementation(async (url: string) => ({ data: url === '/api/gateway/config' ? { install_command: 'nohup bash install.sh &', latest_version: '0.4.2' } : url.endsWith('/local-gateway/status') ? healthyGateway : url.endsWith('/conversations/c') ? conversation : { items: [] } }));
    fireEvent.click(screen.getAllByRole('button', { name: '更新 Codrive CLI' })[0]);
    await screen.findByText(/当前版本：0.3.9/);
    expect(screen.queryByRole('button', { name: '管理 Gateway 绑定' })).toBeNull();
    await screen.findByRole('button', { name: '复制更新提示词' });
    expect(screen.getByRole('navigation', { name: '配置进度' }).textContent).toContain('授权连接');
    expect(screen.getByText('环境配置', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    expect(screen.getByRole('button', { name: '更新说明' })).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
    upgraded = true;
    await expireAutomaticWindow();
    const recheckButtons = screen.getAllByRole('button', { name: '重新检测' });
    fireEvent.click(recheckButtons[recheckButtons.length - 1]);
    await screen.findByText(/选择你要使用的 AI 工具/);
    expect((screen.getByRole('textbox', { name: '消息' }).getAttribute('aria-disabled') === 'true')).toBe(false);
}, 20000);

test('fatal local version blocks even without latest version', async () => {
    environmentFixture(healthyGateway);
    vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => ({ code: 200, data: url.endsWith('/api/gateway/status') ? { enabled: true, gateway_version: '0.3.9', fatal_version: '0.3.9' } : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) })));
    mount();
    await screen.findByText(/当前 Codrive CLI 版本不支持本地会话执行，请先更新。更新将保留/);
    expect((screen.getByRole('textbox', { name: '消息' }).getAttribute('aria-disabled') === 'true')).toBe(true);
});

test.each(['0.4.6', '0.4.5'])('nonfatal upgrade detected during execution preserves the run and subsequent sends (warn=%s)', async (warnVersion) => {
    environmentFixture();
    let latestVersion = '0.4.6';
    let run = { id: 'running', status: 'running', persisted_through_seq: 0 };
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string) => url.endsWith('/runs/running') ? { data: run }
        : url.includes('/conversations/c/runs?') ? { data: { items: [run] } } : read(url));
    const localFetch = vi.fn(async (url: string) => ({ ok: true, json: async () => ({ code: 200, data: url.endsWith('/api/gateway/status')
        ? { enabled: true, gateway_version: '0.4.6', latest_version: latestVersion, fatal_version: '0.4.4', warn_version: warnVersion }
        : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) }));
    vi.stubGlobal('fetch', localFetch);
    const socketSend = vi.fn();
    const socketClose = vi.fn();
    vi.stubGlobal('WebSocket', class {
        onopen = null;
        onmessage = null;
        onerror = null;
        onclose = null;
        send = socketSend;
        close = socketClose;
    });
    api.post.mockResolvedValue({ data: { run: { id: 'next', status: 'queued', persisted_through_seq: 0 } } });
    mount();
    await screen.findByRole('button', { name: '停止当前执行' });
    await screen.findByRole('button', { name: /工作目录：project/ });
    expect(screen.queryByText('当前代理版本较低，建议升级')).toBeNull();
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '升级提示后继续');

    // Let the real environment polling observe a newly published optional release.
    latestVersion = '0.4.7';
    await screen.findByText('当前代理版本较低，建议升级', {}, { timeout: 7000 });
    expect(screen.getByRole('button', { name: '停止当前执行' }).hasAttribute('disabled')).toBe(false);
    expect(screen.getByRole('button', { name: '加入队列' }).hasAttribute('disabled')).toBe(false);
    expect(screen.getByRole('textbox', { name: '消息' }).textContent).toBe('升级提示后继续');
    expect(socketSend.mock.calls.some(([frame]) => JSON.parse(frame).type === 'run.stop')).toBe(false);
    expect(socketClose).not.toHaveBeenCalled();
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
    expect(localFetch.mock.calls.some(([url]) => /upgrade|maintenance/.test(url))).toBe(false);

    // The accepted run finishes normally; the same conversation can send again.
    run = { ...run, status: 'completed' };
    const send = await screen.findByRole('button', { name: '发送' }, { timeout: 5000 });
    expect(send.hasAttribute('disabled')).toBe(false);
    fireEvent.click(send);
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/conversations/c/messages', expect.objectContaining({ content: '升级提示后继续' }), expect.anything()));
    await waitFor(() => expect(screen.getByRole('textbox', { name: '消息' }).textContent).toBe(''));
    expect(screen.getByTestId('location').textContent).toContain('execution_conversation=c');
    expect(screen.getByText('当前代理版本较低，建议升级')).toBeTruthy();
}, 15000);

test('recommended upgrade does not block execution', async () => {
    environmentFixture(healthyGateway);
    vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => ({ code: 200, data: url.endsWith('/api/gateway/status') ? { enabled: true, gateway_version: '0.4.2', latest_version: '0.4.3' } : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) })));
    mount();
    await screen.findByText('当前代理版本较低，建议升级');
    expect((screen.getByRole('textbox', { name: '消息' }).getAttribute('aria-disabled') === 'true')).toBe(false);
});

test.each(['workspace_unavailable', 'unknown-version'])('local failures are not automatically old-version evidence: %s', async (reason) => {
    environmentFixture(healthyGateway);
    vi.stubGlobal('fetch', vi.fn(async (url: string) => url.endsWith('/api/gateway/status')
        ? { ok: true, json: async () => ({ code: 200, data: { enabled: true, gateway_version: reason === 'unknown-version' ? '' : '0.4.2' } }) }
        : { ok: false, status: 404, json: async () => ({ data: reason === 'workspace_unavailable' ? { error_code: reason } : undefined }) }));
    mount();
    await screen.findByText(reason === 'workspace_unavailable' ? '原工作目录不可用，请重新选择' : 'Codrive CLI 已绑定，浏览器暂时无法访问本机工作目录');
    expect(screen.queryByRole('button', { name: '更新 Codrive CLI' })).toBeNull();
});

test('history only lists current task conversations without a legacy history option', async () => {
    environmentFixture();
    const original = api.get.getMockImplementation()!;
    const items = [
        conversation,
        { ...conversation, id: 'archived', title: '当前任务归档会话', status: 'archived' },
        { ...conversation, id: 'legacy', title: '旧联调会话', work_item_id: undefined },
        { ...conversation, id: 'legacy-archived', title: '旧归档会话', work_item_id: undefined, status: 'archived' },
        { ...conversation, id: 'other', title: '其他任务', work_item_id: 'other' },
    ];
    api.get.mockImplementation(async (url: string) => url.includes('/conversations?page=') ? { data: { items } } : original(url));
    mount(false);
    await screen.findByRole('button', { name: '测试会话' });
    expect(screen.queryByRole('button', { name: '未关联任务的历史会话' })).toBeNull();
    expect(screen.queryByText('旧联调会话')).toBeNull();
    expect(screen.queryByText('其他任务')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '已归档会话' }));
    await screen.findByRole('button', { name: '当前任务归档会话' });
    expect(screen.queryByText('旧归档会话')).toBeNull();
    expect(api.patch).not.toHaveBeenCalled();
});

test('double submission while creating a draft sends one request', async () => {
    environmentFixture();
    api.post.mockImplementation(() => new Promise(() => {}));
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '只发一次');
    const form = screen.getByRole('button', { name: '发送' }).closest('form')!;
    fireEvent.submit(form); fireEvent.submit(form);
    expect(api.post).toHaveBeenCalledTimes(1);
});

test('draft model and directory remain local until the first send', async () => {
    environmentFixture({ ...healthyGateway, provider_capabilities: [{ provider: 'codex', installed: true, available: true, models: [{ id: 'model-a', label: 'Model A' }] }] });
    api.post.mockResolvedValue({ data: conversation });
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    fireEvent.click(screen.getByRole('button', { name: '模型：默认模型' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Model A' }));
    await waitFor(() => expect(screen.getByRole('button', { name: /工作目录/ }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: /工作目录/ }));
    await screen.findByRole('textbox', { name: '选择本机工作目录' });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(screen.queryByRole('button', { name: '确认' })).toBeNull());
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '使用草稿配置');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/conversations', expect.objectContaining({ model: 'model-a', workspace_ref: 'ref', initial_content: '使用草稿配置' }), expect.objectContaining({ skipErrorToast: true })));
});

test.each(['selected', 'cancelled', 'unsupported'] as const)('native directory selection: %s, only confirmation binds', async (outcome) => {
    environmentFixture();
    const initial = { workspace_ref: 'ref', display_name: 'project', path: '/local/project' };
    const chosen = { workspace_ref: 'new-ref', display_name: '新目录', path: '/local/新目录 with spaces' };
    const fetchLocal = vi.fn(async (url: string) => {
        if (url.endsWith('/workspaces/pick-directory')) return { ok: outcome !== 'unsupported', status: outcome === 'unsupported' ? 405 : 200, json: async () => ({ data: { path: outcome === 'selected' ? chosen.path : '', cancelled: outcome === 'cancelled' } }) };
        return { ok: true, json: async () => ({ data: url.endsWith('/workspaces/bind') ? chosen : initial }) };
    });
    vi.stubGlobal('fetch', fetchLocal);
    api.patch.mockResolvedValue({ data: { ...conversation, workspace_ref: chosen.workspace_ref } });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: /工作目录：project/ }));
    const field = await screen.findByRole('textbox', { name: '选择本机工作目录' }) as HTMLInputElement;
    expect(field.readOnly).toBe(true);
    fireEvent.keyDown(field, { key: 'Enter' });
    await waitFor(() => expect(field.disabled).toBe(false));
    if (outcome === 'unsupported') await screen.findByRole('alert');
    await waitFor(() => expect(field.value).toBe(outcome === 'selected' ? chosen.path : initial.path));
    expect(fetchLocal.mock.calls.filter(([url]) => url.endsWith('/workspaces/bind'))).toHaveLength(0);
    expect(api.patch).not.toHaveBeenCalled();
    expect(fetchLocal).toHaveBeenCalledWith(expect.stringContaining('/workspaces/pick-directory'), expect.objectContaining({ method: 'POST', credentials: 'omit', body: '{}' }));
    if (outcome === 'selected') {
        fireEvent.click(screen.getByRole('button', { name: '确认' }));
        await waitFor(() => expect(api.patch).toHaveBeenCalledWith('/api/execution/conversations/c', { workspace_ref: chosen.workspace_ref }));
        expect(fetchLocal).toHaveBeenCalledWith(expect.stringContaining('/workspaces/bind'), expect.objectContaining({ body: JSON.stringify({ path: chosen.path }) }));
    } else if (outcome === 'unsupported') {
        expect(screen.getByRole('alert').textContent).toContain('请更新并重启 Gateway');
    }
});

test('pending picker rejects repeated clicks and closing dropdown aborts without changing directory', async () => {
    environmentFixture();
    let finish: ((value: unknown) => void) | undefined;
    let pickerSignal: AbortSignal | undefined;
    const fetchLocal = vi.fn((url: string, init?: RequestInit) => {
        if (url.endsWith('/workspaces/pick-directory')) {
            pickerSignal = init?.signal as AbortSignal;
            return new Promise((resolve) => { finish = resolve; });
        }
        return Promise.resolve({ ok: true, json: async () => ({ data: { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) });
    });
    vi.stubGlobal('fetch', fetchLocal);
    mount();
    fireEvent.click(await screen.findByRole('button', { name: /工作目录：project/ }));
    const field = await screen.findByRole('textbox', { name: '选择本机工作目录' });
    fireEvent.click(field); fireEvent.click(field);
    expect(fetchLocal.mock.calls.filter(([url]) => url.endsWith('/workspaces/pick-directory'))).toHaveLength(1);
    expect(screen.getByRole('button', { name: '确认' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() => expect(pickerSignal?.aborted).toBe(true));
    finish?.({ ok: true, json: async () => ({ data: { path: '/late/result', cancelled: false } }) });
    fireEvent.click(screen.getByRole('button', { name: /工作目录：project/ }));
    await waitFor(() => expect((screen.getByRole('textbox', { name: '选择本机工作目录' }) as HTMLInputElement).value).toBe('/local/project'));
    expect(api.patch).not.toHaveBeenCalled();
});

test.each(['Escape', 'outside', 'trigger'] as const)('directory dropdown closes on %s without changing the workspace', async (method) => {
    environmentFixture();
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ data: { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) })));
    mount();
    const trigger = await screen.findByRole('button', { name: /工作目录：project/ });
    fireEvent.click(trigger);
    const popup = await screen.findByRole('dialog', { name: '选择工作目录' });
    expect(popup.getAttribute('aria-modal')).not.toBe('true');
    expect(popup.className).toContain('cli-directory-popup');
    expect(trigger.getAttribute('aria-expanded')).toBe('true');
    await waitFor(() => expect(popup.contains(document.activeElement)).toBe(true));
    if (method === 'Escape') fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
    else if (method === 'trigger') fireEvent.click(trigger);
    else {
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
        fireEvent.pointerDown(document.body, { pointerType: 'mouse' });
        fireEvent.click(document.body);
    }
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '选择工作目录' })).toBeNull());
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
    if (method !== 'outside') await waitFor(() => expect(document.activeElement).toBe(trigger));
    expect(api.patch).not.toHaveBeenCalled();
    expect(api.post).not.toHaveBeenCalled();
});


test.each(['Escape', 'close button'])('history search takes the full row, filters locally and %s restores the toolbar', async (exit) => {
    environmentFixture(healthyGateway);
    const baseGet = api.get.getMockImplementation()!;
    api.get.mockImplementation((url: string) => url.includes('/conversations?') ? Promise.resolve({ data: { items: [conversation] } }) : baseGet(url));
    mount();
    await screen.findByRole('button', { name: '测试会话' });
    const heading = screen.getByText('会话记录', { selector: 'strong' });
    const group = heading.parentElement!;
    expect(Array.from(group.querySelectorAll('button')).map((button) => button.getAttribute('aria-label'))).toEqual(['搜索会话', '新建会话']);
    fireEvent.click(screen.getByRole('button', { name: '搜索会话' }));
    const input = screen.getByRole('searchbox', { name: '搜索会话标题' });
    expect(group.contains(input)).toBe(true);
    expect(document.activeElement).toBe(input);
    expect(screen.queryByText('会话记录', { selector: 'strong' })).toBeNull();
    expect(screen.queryByRole('button', { name: '新建会话' })).toBeNull();
    expect(Array.from(group.querySelectorAll('button')).map((button) => button.getAttribute('aria-label'))).toEqual(['关闭会话搜索']);
    fireEvent.change(input, { target: { value: '没有这个会话' } });
    expect(screen.queryByRole('button', { name: '测试会话' })).toBeNull();
    if (exit === 'Escape') fireEvent.keyDown(input, { key: 'Escape' });
    else fireEvent.click(screen.getByRole('button', { name: '关闭会话搜索' }));
    expect(screen.queryByRole('searchbox', { name: '搜索会话标题' })).toBeNull();
    expect(screen.getByRole('button', { name: '测试会话' })).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '搜索会话' }));
    expect(screen.getByRole('button', { name: '新建会话' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '搜索会话' }));
    expect((screen.getByRole('searchbox', { name: '搜索会话标题' }) as HTMLInputElement).value).toBe('');
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
});


test('running composer keeps stop visible with a draft and uses shared loading for sending', async () => {
    environmentFixture();
    const run = { id: 'running', status: 'running', persisted_through_seq: 0 };
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string) => url.endsWith('/runs/running') ? { data: run } : url.includes('/conversations/c/runs?') ? { data: { items: [run] } } : read(url));
    const socketSend = vi.fn();
    let socket!: { onopen: (() => void) | null; onclose: (() => void) | null };
    vi.stubGlobal('WebSocket', class {
        onopen = null;
        onmessage = null;
        onerror = null;
        onclose = null;
        send = socketSend;
        close() {}
        constructor() { socket = this; }
    });
    api.post.mockResolvedValue({ data: { run: { id: 'queued', status: 'queued', persisted_through_seq: 0 } } });
    mount();
    const stop = await screen.findByRole('button', { name: '停止当前执行' });
    await waitFor(() => expect(socket?.onopen).toBeTypeOf('function'));
    expect(stop.hasAttribute('disabled')).toBe(false);
    act(() => socket.onopen?.());
    expect(stop.hasAttribute('disabled')).toBe(false);
    expect(stop.textContent).toBe('停止');
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '接着检查');
    expect(screen.getByRole('button', { name: '停止当前执行' })).toBe(stop);
    expect(screen.getByRole('button', { name: '加入队列' }).querySelector('.app-concentric-loading')).toBeTruthy();
    expect(document.querySelectorAll('.cli-composer-tools > .cli-round')).toHaveLength(1);
    expect(stop.querySelector('svg')).toBeNull();
    const subscriptionSocket = socket;
    fireEvent.click(stop);
    expect(stop.hasAttribute('disabled')).toBe(true);
    expect(stop.textContent).toContain('停止中');
    await waitFor(() => expect(socket).not.toBe(subscriptionSocket));
    act(() => socket.onopen?.());
    expect(api.patch).toHaveBeenCalledWith('/api/execution/conversations/c/queue', { paused: true }, expect.anything());
    expect(socketSend.mock.calls.map(([frame]) => JSON.parse(frame).type)).toContain('run.stop');
    expect(api.post).not.toHaveBeenCalled();
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '接着检查');
    const queue = screen.getByRole('button', { name: '加入队列' });
    expect(queue.querySelector('.app-concentric-loading')).toBeTruthy();
    fireEvent.click(queue);
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/conversations/c/messages', expect.objectContaining({ content: '接着检查' }), expect.anything()));
    await screen.findByRole('button', { name: '停止当前执行' });
    act(() => socket.onclose?.());
    expect(screen.getByRole('button', { name: '停止当前执行' }).hasAttribute('disabled')).toBe(false);
    expect(screen.getByRole('alert').textContent).toContain('停止连接中断');
});

test('completed execution restores the send arrow', async () => {
    environmentFixture();
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string) => url.includes('/conversations/c/runs?') ? { data: { items: [{ id: 'done', status: 'completed', persisted_through_seq: 0 }] } } : read(url));
    mount();
    const send = await screen.findByRole('button', { name: '发送' });
    expect(screen.queryByRole('button', { name: '停止当前执行' })).toBeNull();
    expect(send.querySelector('.app-concentric-loading')).toBeNull();
    expect(send.querySelector('svg')).toBeTruthy();
});


test('offline startup guide copies the existing binary command and rechecks both connections', async () => {
    environmentFixture({ ...healthyGateway, online: false });
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    const copy = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: copy } });
    vi.stubGlobal('isSecureContext', true);
    mount();
    await screen.findByText('Codrive CLI 已绑定，但当前离线，请启动本机服务');
    expect((screen.getByRole('textbox', { name: '消息' }).getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.click(screen.getAllByRole('button', { name: '检查连接' })[0]);
    fireEvent.click(await screen.findByRole('button', { name: '查看常用命令' }));
    fireEvent.click(screen.getByRole('tab', { name: '启动' }));
    fireEvent.click(screen.getByRole('button', { name: '复制启动命令' }));
    await waitFor(() => expect(copy).toHaveBeenCalledWith('shiphelm-gateway start'));
    fireEvent.click(screen.getByRole('button', { name: '返回连接配置' }));
    expect(screen.queryByRole('button', { name: '生成绑定命令' })).toBeNull();
    environmentFixture();
    fireEvent.click(await screen.findByRole('button', { name: '完成' }, { timeout: 6500 }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '本机连接配置' })).toBeNull());
    expect((screen.getByRole('textbox', { name: '消息' }).getAttribute('aria-disabled') === 'true')).toBe(false);
    expect(api.get).toHaveBeenCalledWith('/api/execution/local-gateway/status', expect.anything());
    expect(fetch).toHaveBeenCalledWith(expect.stringContaining('/workspaces/resolve?'), expect.anything());
    // The binding command may request a token, but opening/rechecking never sends a Run.
    expect(api.post.mock.calls.filter(([url]) => !url.endsWith('/local-gateway/install-token'))).toHaveLength(0);
}, 20000);

test('reachable local gateway with platform offline gives network guidance instead of duplicate startup', async () => {
    environmentFixture({ ...healthyGateway, online: false });
    mount();
    await screen.findByText('Codrive CLI 本机服务可访问，但尚未连接平台，请检查网络和平台地址', {}, { timeout: 6500 });
    fireEvent.click(screen.getAllByRole('button', { name: '检查连接' })[0]);
    await screen.findByText('本机服务尚未连接平台');
    expect(screen.queryByText('shiphelm-gateway start')).toBeNull();
    expect((screen.getByRole('textbox', { name: '消息' }).getAttribute('aria-disabled') === 'true')).toBe(true);
    // The binding command may request a token, but opening/rechecking never sends a Run.
    expect(api.post.mock.calls.filter(([url]) => !url.endsWith('/local-gateway/install-token'))).toHaveLength(0);
});

test('going offline locks input without losing the draft and reconnecting restores it', async () => {
    environmentFixture();
    mount();
    const input = screen.getByRole('textbox', { name: '消息' });
    await waitFor(() => expect((input.getAttribute('aria-disabled') === 'true')).toBe(false));
    await editComposer(input, '保留这段草稿');
    environmentFixture({ ...healthyGateway, online: false });
    await waitFor(() => expect((input.getAttribute('aria-disabled') === 'true')).toBe(true), { timeout: 6500 });
    expect(input.textContent).toBe('保留这段草稿');
    fireEvent.click(screen.getAllByRole('button', { name: '检查连接' })[0]);
    environmentFixture();
    fireEvent.click(await screen.findByRole('button', { name: '重新检测' }));
    await waitFor(() => expect((input.getAttribute('aria-disabled') === 'true')).toBe(false));
    expect(input.textContent).toBe('保留这段草稿');
    // The binding command may request a token, but opening/rechecking never sends a Run.
    expect(api.post.mock.calls.filter(([url]) => !url.endsWith('/local-gateway/install-token'))).toHaveLength(0);
}, 10000);


test('first send shows local Codex title asynchronously without re-sending the message', async () => {
    environmentFixture();
    const originalGet = api.get.getMockImplementation()!;
    const originalFetch = fetch;
    let resolveTitle!: (value: unknown) => void;
    const pendingTitle = new Promise((resolve) => { resolveTitle = resolve; });
    vi.stubGlobal('fetch', vi.fn((url: string, options?: RequestInit) => url.endsWith('/conversation-title') ? pendingTitle : originalFetch(url, options)));
    const row = { ...conversation, title: '新会话', state_version: 1 };
    api.get.mockImplementation(async (url: string) => url.endsWith('/conversations/c') ? { data: row } : originalGet(url));
    api.post.mockImplementation(async (url: string) => ({ data: url.endsWith('/title') ? { ...row, title: '新增 Git 信息栏', state_version: 2 } : row }));
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '请在右侧代码改动面板底部增加 Git 分支和仓库信息');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByRole('button', { name: '新会话' });
    expect(api.post).toHaveBeenCalledTimes(1);
    resolveTitle({ ok: true, json: async () => ({ data: { title: '新增 Git 信息栏' } }) });
    await screen.findByRole('button', { name: '新增 Git 信息栏' });
    expect(api.post.mock.calls.filter(([url]) => url.endsWith('/conversations'))).toHaveLength(1);
    expect(api.post.mock.calls[0][1]).not.toHaveProperty('title');
    expect(api.post).toHaveBeenLastCalledWith('/api/execution/conversations/c/title', { title: '新增 Git 信息栏', state_version: 1 }, expect.anything());
    expect(api.patch).not.toHaveBeenCalled();
});

const taskDirectoryKey = taskWorkspaceMemoryKey(encodeURIComponent(JSON.stringify(['test-user', 'req', 'task'])), 'device')!;
const projectA = { workspace_ref: 'wsref_a', display_name: '工程 A', path: '/projects/a' };
const projectB = { workspace_ref: 'wsref_b', display_name: '工程 B', path: '/projects/b' };
function directoryFixture() {
    environmentFixture();
    vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => ({ data:
        url.endsWith('/workspaces/pick-directory') ? { path: projectB.path, cancelled: false }
        : url.endsWith('/workspaces/bind') || url.includes('workspace_ref=wsref_b') ? projectB : projectA,
    }) })));
}

test('new conversation inherits the actual directory of a null-ref conversation and submits the same explicit reference', async () => {
    directoryFixture();
    localStorage.setItem(taskDirectoryKey, JSON.stringify(projectB.workspace_ref));
    api.post.mockResolvedValue({ data: { ...conversation, id: 'new', workspace_ref: projectA.workspace_ref } });
    mount();
    await screen.findByRole('button', { name: '工作目录：工程 A' });
    fireEvent.click(screen.getByRole('button', { name: '新建会话' }));
    await screen.findByText('已沿用上一会话的工作目录');
    expect(screen.getByRole('tooltip').textContent).toBe('已沿用上一会话的工作目录');
    expect(document.querySelector('.cli-work-location')!.contains(screen.getByRole('tooltip'))).toBe(false);
    expect(JSON.parse(localStorage.getItem(taskDirectoryKey)!)).toBe(projectB.workspace_ref);
    expect(api.post).not.toHaveBeenCalled();
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '继续开发');
    fireEvent.click(await screen.findByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/conversations', expect.objectContaining({ workspace_ref: projectA.workspace_ref }), expect.objectContaining({ skipErrorToast: true })));
    expect(api.post.mock.calls[0][1]).not.toHaveProperty('path');
});

test('manual directory confirmation is remembered across refresh without creating a conversation', async () => {
    directoryFixture();
    mount(false);
    fireEvent.click(await screen.findByRole('button', { name: '工作目录：工程 A' }));
    fireEvent.click(await screen.findByRole('textbox', { name: '选择本机工作目录' }));
    await waitFor(() => expect((screen.getByRole('textbox', { name: '选择本机工作目录' }) as HTMLInputElement).value).toBe(projectB.path));
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await screen.findByRole('button', { name: '工作目录：工程 B' });
    expect(JSON.parse(localStorage.getItem(taskDirectoryKey)!)).toBe(projectB.workspace_ref);
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
    cleanup(); mount(false);
    await screen.findByRole('button', { name: '工作目录：工程 B' });
});

test.each(['queued', 'completed'])('first execution only updates directory memory after starting: %s', async (status) => {
    directoryFixture();
    const created = { ...conversation, id: 'new', workspace_ref: projectA.workspace_ref };
    api.post.mockResolvedValue({ data: created });
    const base = api.get.getMockImplementation()!;
    api.get.mockImplementation((url: string) => url.endsWith('/conversations/new') ? Promise.resolve({ data: created })
        : url.includes('/conversations/new/runs?') ? Promise.resolve({ data: { items: [{ id: 'run', status, persisted_through_seq: 0 }] } }) : base(url));
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '开发');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.get).toHaveBeenCalledWith(expect.stringContaining('/api/execution/conversations/new/runs?'), expect.anything()));
    if (status === 'completed') await waitFor(() => expect(JSON.parse(localStorage.getItem(taskDirectoryKey)!)).toBe(projectA.workspace_ref));
    else expect(localStorage.getItem(taskDirectoryKey)).toBeNull();
});

test('unavailable remembered directory blocks sending and can be replaced directly', async () => {
    directoryFixture();
    localStorage.setItem(taskDirectoryKey, JSON.stringify(projectA.workspace_ref));
    const baseFetch = vi.mocked(fetch).getMockImplementation()!;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => url.includes('workspace_ref=wsref_a')
        ? { ok: false, status: 404, json: async () => ({ data: { error_code: 'workspace_unavailable' } }) }
        : baseFetch(url, init)));
    mount(false);
    await screen.findByText('原工作目录不可用，请重新选择');
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '开发');
    fireEvent.submit(screen.getByRole('textbox', { name: '消息' }).closest('form')!);
    expect(api.post).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '发送' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重新选择工作目录' }));
    fireEvent.click(await screen.findByRole('textbox', { name: '选择本机工作目录' }));
    await waitFor(() => expect((screen.getByRole('textbox', { name: '选择本机工作目录' }) as HTMLInputElement).value).toBe(projectB.path));
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await screen.findByRole('button', { name: '工作目录：工程 B' });
    expect(JSON.parse(localStorage.getItem(taskDirectoryKey)!)).toBe(projectB.workspace_ref);
    expect(screen.getByRole('button', { name: '发送' })).toBeTruthy();
});

test('manual directory selection wins over a slow remembered-directory response', async () => {
    directoryFixture();
    localStorage.setItem(taskDirectoryKey, JSON.stringify(projectA.workspace_ref));
    const baseFetch = vi.mocked(fetch).getMockImplementation()!;
    let restore!: (value: unknown) => void;
    vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => url.includes('workspace_ref=wsref_a')
        ? new Promise((resolve) => { restore = resolve; }) : baseFetch(url, init)));
    mount(false);
    await waitFor(() => expect(restore).toBeTruthy());
    fireEvent.click(screen.getByRole('button', { name: '工作目录：—' }));
    fireEvent.click(await screen.findByRole('textbox', { name: '选择本机工作目录' }));
    await waitFor(() => expect((screen.getByRole('textbox', { name: '选择本机工作目录' }) as HTMLInputElement).value).toBe(projectB.path));
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await screen.findByRole('button', { name: '工作目录：工程 B' });
    await act(async () => restore({ ok: true, json: async () => ({ data: projectA }) }));
    expect(screen.getByRole('button', { name: '工作目录：工程 B' })).toBeTruthy();
    expect(JSON.parse(localStorage.getItem(taskDirectoryKey)!)).toBe(projectB.workspace_ref);
});


test('switching a draft directory also switches the open file panel to that workspace', async () => {
    directoryFixture();
    mount(false);
    await screen.findByRole('button', { name: '工作目录：工程 A' });
    fireEvent.click(screen.getByRole('button', { name: '展开文件面板' }));
    await waitFor(() => expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/files?workspace_ref=wsref_a'))).toBe(true));
    fireEvent.click(screen.getByRole('button', { name: '工作目录：工程 A' }));
    fireEvent.click(await screen.findByRole('textbox', { name: '选择本机工作目录' }));
    await waitFor(() => expect((screen.getByRole('textbox', { name: '选择本机工作目录' }) as HTMLInputElement).value).toBe(projectB.path));
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await screen.findByRole('button', { name: '工作目录：工程 B' });
    await waitFor(() => expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/files?workspace_ref=wsref_b'))).toBe(true));
});


test('inherited directory tooltip closes automatically, preserves path hover and focus, and hides when choosing a directory', async () => {
    directoryFixture();
    mount();
    const directory = await screen.findByRole('button', { name: '工作目录：工程 A' });
    fireEvent.click(screen.getByRole('button', { name: '新建会话' }));
    expect((await screen.findByRole('tooltip')).textContent).toBe('已沿用上一会话的工作目录');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull(), { timeout: 5000 });
    fireEvent.mouseEnter(directory);
    expect((await screen.findByRole('tooltip')).textContent).toBe(projectA.path);
    fireEvent.mouseLeave(directory);
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    fireEvent.focus(directory);
    expect((await screen.findByRole('tooltip')).textContent).toBe(projectA.path);
    fireEvent.click(directory);
    await screen.findByRole('textbox', { name: '选择本机工作目录' });
    expect(screen.queryByRole('tooltip')).toBeNull();
}, 10000);


const modelGateway = { ...healthyGateway, provider_capabilities: [{ provider: 'codex', installed: true, available: true, models: [{ id: 'model-a', label: 'Model A' }] }] };

test('new conversation inherits the global model without a reminder and submits it on first send', async () => {
    localStorage.setItem('execution-preference:v1:test-user', JSON.stringify({ provider: 'codex', model: 'model-a', permissionMode: 'ask' }));
    environmentFixture(modelGateway);
    api.get.mockImplementation(async (url: string) => ({ data: url.includes('/local-gateway/status') ? modelGateway : url.endsWith('/conversations/c') ? { ...conversation, last_model: 'model-a' } : { items: [] } }));
    api.post.mockResolvedValue({ data: { ...conversation, id: 'new', last_model: 'model-a' } });
    mount();
    await screen.findByRole('button', { name: '模型：Model A' });
    fireEvent.click(screen.getByRole('button', { name: '新建会话' }));
    expect(screen.getByRole('button', { name: '模型：Model A' })).toBeTruthy();
    expect(screen.queryByText(/已沿用.*模型/)).toBeNull();
    expect(api.patch).not.toHaveBeenCalled();
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '沿用模型');
    fireEvent.click(await screen.findByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/conversations', expect.objectContaining({ model: 'model-a' }), expect.objectContaining({ skipErrorToast: true })));
});

test('draft model choice survives new conversation and remount, is shared across tasks, and remembers explicit default', async () => {
    environmentFixture(modelGateway);
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    fireEvent.click(screen.getByRole('button', { name: '模型：默认模型' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Model A' }));
    await screen.findByRole('button', { name: '模型：Model A' });
    fireEvent.click(screen.getByRole('button', { name: '新建会话' }));
    expect(screen.getByRole('button', { name: '模型：Model A' })).toBeTruthy();
    cleanup();
    mount(false, 'other-task');
    await screen.findByRole('button', { name: '发送' });
    expect(screen.getByRole('button', { name: '模型：Model A' })).toBeTruthy();
    cleanup();
    mount(false);
    fireEvent.click(await screen.findByRole('button', { name: '模型：Model A' }));
    fireEvent.click(await screen.findByRole('button', { name: '默认' }));
    await screen.findByRole('button', { name: '模型：默认模型' });
    cleanup();
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    expect(screen.getByRole('button', { name: '模型：默认模型' })).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
});

test.each([true, false])('existing conversation remembers a model change only after successful save: %s', async (success) => {
    environmentFixture(modelGateway);
    if (success) api.patch.mockResolvedValue({ data: { ...conversation, last_model: 'model-a' } });
    else api.patch.mockRejectedValue(new Error('model update failed'));
    mount();
    await screen.findByRole('button', { name: '发送' });
    fireEvent.click(screen.getByRole('button', { name: '模型：默认模型' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Model A' }));
    if (success) await screen.findByRole('button', { name: '模型：Model A' });
    else await screen.findByText('model update failed');
    cleanup();
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    expect(screen.getByRole('button', { name: success ? '模型：Model A' : '模型：默认模型' })).toBeTruthy();
});

function pending<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((ok, fail) => { resolve = ok; reject = fail; });
    return { promise, resolve, reject };
}
function switchFixture() {
    environmentFixture();
    const rows = [conversation, { ...conversation, id: 'b', title: '会话 B' }, { ...conversation, id: 'd', title: '会话 D' }];
    const normal = async (url: string) => ({ data: url.endsWith('/local-gateway/status') ? healthyGateway
        : rows.find((row) => url.endsWith(`/conversations/${row.id}`))
        ?? { items: url.includes('/conversations?') ? rows : url.includes('/messages') ? [{ id: `m-${url}`, role: 'assistant', content: url.includes('/c/') ? '内容 A' : url.includes('/b/') ? '内容 B' : '内容 D' }] : [] } });
    api.get.mockImplementation(normal);
    return { rows, normal };
}
const expectNoTransientHints = () => {
    expect(screen.queryByText('正在检测执行环境')).toBeNull();
    expect(screen.queryByRole('heading', { name: '你想从哪里开始？' })).toBeNull();
    expect(screen.queryByRole('button', { name: '停止当前执行' })).toBeNull();
    expect(document.querySelector('.cli-connection')).toBeNull();
};

test('slow history and directory loading keep the composer node and round action, with no false empty or environment hints', async () => {
    const { normal } = switchFixture();
    const history = pending<unknown>(); const directory = pending<unknown>();
    api.get.mockImplementation((url: string) => url.includes('/b/messages') ? history.promise : normal(url));
    const local = vi.mocked(fetch).getMockImplementation()!;
    vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => url.includes('conversation_id=b') ? directory.promise : local(url, init)));
    mount(); await screen.findByText('内容 A'); await screen.findByRole('button', { name: '发送' });
    const input = screen.getByRole('textbox', { name: '消息' });
    fireEvent.click(screen.getByRole('button', { name: '会话 B' }));
    expect(screen.queryByText('内容 A')).toBeNull();
    expectNoTransientHints();
    expect(screen.queryByRole('status', { name: '正在加载会话' })).toBeNull();
    await screen.findByRole('status', { name: '正在加载会话' });
    expect(screen.getByRole('textbox', { name: '消息' })).toBe(input);
    expect((input.getAttribute('aria-disabled') === 'true')).toBe(false);
    const action = screen.getByRole('button', { name: '等待会话就绪' });
    expect(action.classList.contains('cli-round')).toBe(true);
    await editComposer(input, 'B 的草稿'); fireEvent.submit(input.closest('form')!);
    expect(api.post).not.toHaveBeenCalled();
    await act(async () => { history.resolve({ data: { items: [{ id: 'b-msg', role: 'assistant', content: '慢网络内容 B' }] } }); });
    await screen.findByText('慢网络内容 B'); expectNoTransientHints();
    expect(screen.getByRole('button', { name: '等待会话就绪' })).toBe(action);
    await act(async () => { directory.resolve({ ok: true, json: async () => ({ data: { workspace_ref: 'ref-b', display_name: 'B', path: '/B' } }) }); });
    await waitFor(() => expect(screen.getByRole('button', { name: '发送' }).hasAttribute('disabled')).toBe(false));
    expect(input.textContent).toBe('B 的草稿');
    expect(screen.getByRole('button', { name: '发送' })).toBe(action);
});

test('rapid A-B-D switching ignores the late B response and restores cached A immediately during refresh', async () => {
    const { normal } = switchFixture(); const slowB = pending<unknown>(); const refreshA = pending<unknown>();
    let returning = false;
    api.get.mockImplementation((url: string) => url.endsWith('/conversations/b') ? slowB.promise : returning && url.includes('/c/messages') ? refreshA.promise : normal(url));
    mount(); await screen.findByText('内容 A');
    await editComposer(screen.getByRole('textbox', { name: '消息' }), 'A 的草稿');
    fireEvent.click(screen.getByRole('button', { name: '会话 B' }));
    fireEvent.click(screen.getByRole('button', { name: '会话 D' }));
    await screen.findByText('内容 D');
    await act(async () => { slowB.resolve({ data: { ...conversation, id: 'b', title: '会话 B' } }); });
    expect(screen.queryByText('内容 B')).toBeNull();
    expect(screen.getByText('内容 D')).toBeTruthy();
    returning = true;
    fireEvent.click(screen.getByRole('button', { name: '测试会话' }));
    expect(screen.getByText('内容 A')).toBeTruthy(); expectNoTransientHints();
    expect(screen.getByRole('textbox', { name: '消息' }).textContent).toBe('A 的草稿');
    await act(async () => { refreshA.resolve({ data: { items: [{ id: 'fresh-a', role: 'assistant', content: '更新内容 A' }] } }); });
    await screen.findByText('更新内容 A');
});

test('a stale running list is reconciled before showing execution controls or history', async () => {
    const { normal } = switchFixture(); const latest = pending<unknown>();
    const run = { id: 'r-b', user_message_id: 'b-user', status: 'running', persisted_through_seq: 0 };
    api.get.mockImplementation((url: string) => url.includes('/b/runs') ? Promise.resolve({ data: { items: [run] } })
        : url.endsWith('/runs/r-b') ? latest.promise
        : url.includes('/b/messages') ? Promise.resolve({ data: { items: [{ id: 'b-user', role: 'user', content: '已完成的请求' }] } }) : normal(url));
    mount(); await screen.findByText('内容 A');
    fireEvent.click(screen.getByRole('button', { name: '会话 B' }));
    await screen.findByRole('status', { name: '正在加载会话' }); expectNoTransientHints();
    expect(screen.queryByText('已完成的请求')).toBeNull();
    await act(async () => { latest.resolve({ data: { ...run, status: 'completed', final_text: '已完成的结果' } }); });
    await screen.findByText('已完成的结果');
    expectNoTransientHints();
});

test('history failure is retryable and never becomes welcome suggestions', async () => {
    const { normal } = switchFixture(); let fail = true;
    api.get.mockImplementation((url: string) => url.includes('/b/messages') && fail ? Promise.reject(new Error('timeout')) : normal(url));
    mount(); await screen.findByText('内容 A'); fireEvent.click(screen.getByRole('button', { name: '会话 B' }));
    await screen.findByText('会话加载失败，请重试');
    expect(screen.queryByRole('heading', { name: '你想从哪里开始？' })).toBeNull();
    fail = false; fireEvent.click(screen.getByRole('button', { name: '重新加载会话' }));
    await screen.findByText('内容 B');
});

test('history shares one sliding hover surface across rows and more controls, then resets it on search', async () => {
    environmentFixture(healthyGateway);
    const baseGet = api.get.getMockImplementation()!;
    api.get.mockImplementation((url: string) => url.includes('/conversations?') ? Promise.resolve({ data: { items: [conversation, { ...conversation, id: 'next', title: '另一会话' }] } }) : baseGet(url));
    mount();
    const first = await screen.findByRole('button', { name: '测试会话' });
    const second = screen.getByRole('button', { name: '另一会话' });
    const list = first.closest('.cli-history-list') as HTMLElement;
    const firstRow = first.closest('.cli-conversation-row') as HTMLElement;
    const secondRow = second.closest('.cli-conversation-row') as HTMLElement;
    const layer = list.querySelector('[data-sidebar-glide-layer]') as HTMLElement;
    vi.spyOn(list, 'getBoundingClientRect').mockReturnValue({ left: 10, top: 20 } as DOMRect);
    vi.spyOn(firstRow, 'getBoundingClientRect').mockReturnValue({ left: 10, top: 20, width: 180, height: 32 } as DOMRect);
    vi.spyOn(secondRow, 'getBoundingClientRect').mockReturnValue({ left: 10, top: 60, width: 180, height: 32 } as DOMRect);
    fireEvent.pointerOver(first, { pointerType: 'mouse' });
    expect(layer.style.opacity).toBe('1');
    expect(layer.dataset.travel).toBe('false');
    fireEvent.pointerOver(second, { pointerType: 'mouse' });
    expect(layer.style.transform).toBe('translate(0px, 40px)');
    expect(layer.dataset.travel).toBe('true');
    fireEvent.pointerOver(screen.getByRole('button', { name: '另一会话的更多操作' }), { pointerType: 'mouse' });
    expect(list.querySelector('[data-sidebar-glide-layer]')).toBe(layer);
    expect(layer.style.transform).toBe('translate(0px, 40px)');
    expect(firstRow.classList.contains('selected')).toBe(true);
    expect(secondRow.classList.contains('selected')).toBe(false);
    fireEvent.pointerLeave(list);
    expect(layer.style.opacity).toBe('0');
    fireEvent.focus(first);
    expect(layer.style.opacity).toBe('1');
    fireEvent.scroll(list);
    expect(layer.style.opacity).toBe('0');
    fireEvent.pointerMove(second, { pointerType: 'mouse' });
    expect(layer.style.opacity).toBe('1');
    fireEvent.click(screen.getByRole('button', { name: '搜索会话' }));
    fireEvent.change(screen.getByRole('searchbox', { name: '搜索会话标题' }), { target: { value: '测试' } });
    expect(screen.queryByRole('button', { name: '另一会话' })).toBeNull();
    expect(document.querySelector<HTMLElement>('.cli-history-list [data-sidebar-glide-layer]')?.style.opacity).toBe('0');
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
});

test('initial conversation list shows a skeleton until titles arrive, without a false empty state', async () => {
    environmentFixture(healthyGateway);
    const baseGet = api.get.getMockImplementation()!;
    let finish!: (value: unknown) => void;
    api.get.mockImplementation((url: string) => url.includes('/conversations?') ? new Promise((resolve) => { finish = resolve; }) : baseGet(url));
    mount(false);
    const loading = screen.getByRole('status', { name: '正在加载会话记录' });
    expect(loading.getAttribute('aria-busy')).toBe('true');
    expect(loading.querySelector('button')).toBeNull();
    expect(screen.queryByText('暂无数据')).toBeNull();
    expect(screen.queryByRole('button', { name: '测试会话' })).toBeNull();
    await act(async () => finish({ data: { items: [conversation] } }));
    expect(await screen.findByRole('button', { name: '测试会话' })).toBeTruthy();
    expect(screen.queryByRole('status', { name: '正在加载会话记录' })).toBeNull();
});

test('existing conversations lock the client even without provider_locked_at; new drafts can choose', async () => {
    environmentFixture(healthyGateway);
    mount();
    await screen.findByRole('button', { name: '发送' });
    const trigger = screen.getByRole('button', { name: '选择执行工具' });
    expect(trigger.hasAttribute('disabled')).toBe(true);
    fireEvent.click(trigger);
    expect(screen.queryByRole('button', { name: /Cursor/ })).toBeNull();
    expect(api.patch).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '新建会话' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '选择执行工具' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    expect(screen.getByRole('button', { name: /Cursor/ })).toBeTruthy();
});

test('Cursor-only environment can select Cursor and send with its own model and ask policy', async () => {
    const gateway = { ...healthyGateway, supports_auto_review: true, provider_capabilities: [{ provider: 'cursor', installed: true, available: true, models: [{ id: 'cursor-model', label: 'Cursor Model' }] }] };
    environmentFixture(gateway);
    api.post.mockResolvedValue({ data: { ...conversation, id: 'new-cursor', provider: 'cursor' } });
    mount(false);
    await screen.findByRole('button', { name: '选择执行工具' });
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    fireEvent.click(screen.getByRole('button', { name: /Cursor.*已安装/ }));
    await screen.findByRole('button', { name: '发送' });
    expect(screen.getByRole('button', { name: '添加到本次请求' }).hasAttribute('disabled')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '执行权限：请求批准' }));
    expect(screen.getByRole('button', { name: /帮我批准/ }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: /完全访问/ }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: /请求批准.*CLI 权限规则/ }));
    await editComposer(screen.getByRole('textbox', { name: '消息' }), 'Cursor P1 test');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/conversations', expect.objectContaining({ provider: 'cursor', model: '', permission_mode: 'ask', initial_content: 'Cursor P1 test' }), expect.objectContaining({ skipErrorToast: true })));
});


test('first send retry after remount keeps the original request identity and payload', async () => {
    environmentFixture();
    api.post.mockRejectedValueOnce(new Error('lost response')).mockResolvedValue({ data: conversation });
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '刷新后确认原请求');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByText(/发送结果尚未确认，草稿已保留/);
    const first = api.post.mock.calls[0][1];
    cleanup(); mount(false);
    const retry = await screen.findByRole('button', { name: '重试发送' });
    await waitFor(() => expect(screen.getByRole('button', { name: '发送' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(retry);
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2));
    expect(api.post.mock.calls[1][1]).toEqual(first);
    await waitFor(() => expect(screen.queryByRole('button', { name: '重试发送' })).toBeNull());
});


test('switching providers resets to the local current model and ask, including switching back', async () => {
    const gateway = { ...healthyGateway, provider_capabilities: [
        { provider: 'codex', installed: true, available: true, models: [{ id: 'astra', label: 'Astra', is_default: true }] },
        { provider: 'cursor', installed: true, available: true, permission_modes: ['ask', 'auto', 'full'], models: [{ id: 'cursor-current', label: 'Cursor Current', is_default: true }] },
    ] };
    environmentFixture(gateway);
    localStorage.setItem('execution-preference:v1:test-user', JSON.stringify({ provider: 'codex', model: 'other-model', permissionMode: 'full' }));
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    await screen.findByRole('button', { name: '执行权限：完全访问' });
    for (const [client, model] of [['Cursor', 'Cursor Current'], ['Codex', 'Astra']]) {
        await waitFor(() => expect(screen.getByRole('button', { name: '选择执行工具' }).hasAttribute('disabled')).toBe(false));
        fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
        fireEvent.click(await screen.findByRole('button', { name: new RegExp(`${client}.*已安装`) }));
        await screen.findByRole('button', { name: `模型：${model}` });
        await screen.findByRole('button', { name: '执行权限：请求批准' });
        expect(JSON.parse(localStorage.getItem('execution-preference:v1:test-user')!)).toEqual({ provider: client.toLowerCase(), model: '', permissionMode: 'ask' });
        fireEvent.click(screen.getByRole('button', { name: '执行权限：请求批准' }));
        fireEvent.click(screen.getByRole('button', { name: /^完全访问/ }));
    }
});

test('resource directory distinguishes pending from unavailable and recovers on explicit retry', async () => {
    environmentFixture();
    const baseFetch = vi.mocked(fetch).getMockImplementation()!;
    let finish!: (value: unknown) => void;
    vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => url.includes('/workspaces/resolve?')
        ? new Promise((resolve) => { finish = resolve; }) : baseFetch(url, init)));
    mount();
    fireEvent.click(screen.getByRole('button', { name: '展开文件面板' }));
    fireEvent.click(screen.getByRole('tab', { name: '改动' }));
    await waitFor(() => expect(finish).toBeTruthy());
    expect(screen.getByRole('status', { name: '正在加载工作目录' })).toBeTruthy();
    expect(screen.queryByText(/本机目录暂不可用/)).toBeNull();
    await act(async () => { finish({ ok: false, status: 400, json: async () => ({ data: { error_code: 'workspace_unavailable' } }) }); });
    await screen.findByText(/本机目录暂不可用/);
    expect(screen.queryByRole('status', { name: '正在加载工作目录' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重新加载工作目录' }));
    await act(async () => { finish({ ok: true, json: async () => ({ data: { workspace_ref: 'restored', path: '/restored', display_name: '恢复目录' } }) }); });
    await screen.findByRole('button', { name: '工作目录：恢复目录' });
    expect(screen.queryByText(/本机目录暂不可用/)).toBeNull();
});

test.each(['cursor', 'claude'])('unready %s can be selected and sent, surfacing execution errors', async (provider) => {
    environmentFixture({ ...healthyGateway, provider_capabilities: [{ provider, installed: true, available: false, models: [] }] });
    api.post.mockRejectedValueOnce(Object.assign(new Error('CLI 尚未登录'), { httpStatus: 400 }));
    mount(false);
    fireEvent.click(await screen.findByRole('button', { name: '选择执行工具' }));
    fireEvent.click(screen.getByRole('button', { name: provider === 'claude' ? /Claude Code.*已安装/ : /Cursor.*已安装/ }));
    await waitFor(() => expect((screen.getByRole('textbox', { name: '消息' }).getAttribute('aria-disabled') === 'true')).toBe(false));
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '测试登录错误');
    await waitFor(() => expect(screen.getByRole('button', { name: '发送' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByText(/CLI 尚未登录/);
    expect(api.post).toHaveBeenCalledWith('/api/execution/conversations', expect.objectContaining({ provider, initial_content: '测试登录错误', permission_mode: 'ask' }), expect.objectContaining({ skipErrorToast: true }));
});

test('checking Claude scopes detection to Claude instead of probing Cursor', async () => {
    environmentFixture({ ...healthyGateway, provider_capabilities: [...healthyGateway.provider_capabilities, { provider: 'claude', installed: false, available: false, models: [] }] });
    const localFetch = vi.fn(async (_url: string) => ({ ok: true, json: async () => ({ data: { provider_capabilities: healthyGateway.provider_capabilities } }) }));
    vi.stubGlobal('fetch', localFetch);
    mount(false);
    await screen.findByRole('button', { name: '选择执行工具' });
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    fireEvent.click(await screen.findByRole('button', { name: /Claude Code.*未检测到安装.*Beta/ }));
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click((await screen.findAllByRole('button', { name: '检查安装' }))[0]);
    fireEvent.click(await screen.findByRole('button', { name: '重新检测' }));
    await waitFor(() => expect(localFetch).toHaveBeenCalledWith('http://127.0.0.1:18082/api/execution/v1/capabilities/claude/refresh', expect.objectContaining({ method: 'POST' })));
    expect(localFetch.mock.calls.some(([url]) => String(url).endsWith('/capabilities/refresh'))).toBe(false);
});

test.each([404, 405])('old Gateway (%s) prompts upgrade without falling back to all providers', async (status) => {
    environmentFixture({ ...healthyGateway, provider_capabilities: [...healthyGateway.provider_capabilities, { provider: 'claude', installed: false, available: false, models: [] }] });
    const baseFetch = vi.mocked(fetch).getMockImplementation()!;
    const localFetch = vi.fn(async (url: string) => url.includes('/capabilities/') ? { ok: false, status, json: async () => ({ data: { error_code: 'not_found' } }) } : baseFetch(url));
    vi.stubGlobal('fetch', localFetch);
    mount(false);
    fireEvent.click(await screen.findByRole('button', { name: '选择执行工具' }));
    fireEvent.click(await screen.findByRole('button', { name: /Claude Code.*未检测到安装.*Beta/ }));
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click((await screen.findAllByRole('button', { name: '检查安装' }))[0]);
    fireEvent.click(await screen.findByRole('button', { name: '重新检测' }));
    await screen.findByText('当前 Codrive CLI 不支持按工具检查，请更新 Codrive CLI 后重启再试');
    expect(localFetch.mock.calls.some(([url]) => url.endsWith('/capabilities/refresh'))).toBe(false);
    expect(localFetch.mock.calls.filter(([url]) => url.includes('/capabilities/'))).toHaveLength(2); // Automatic check, then explicit retry.
});

test('empty conversation never offers latest-message navigation even when welcome content overflows; suggestions only fill the draft', async () => {
    environmentFixture();
    mount(false);
    await screen.findByRole('heading', { name: '你想从哪里开始？' });
    const node = screen.getByRole('region', { name: '对话消息' });
    Object.defineProperty(node, 'clientHeight', { configurable: true, value: 200 });
    Object.defineProperty(node, 'scrollHeight', { configurable: true, value: 1000 });
    fireEvent.wheel(node, { deltaY: -100 });
    node.scrollTop = 200; fireEvent.scroll(node);
    expect(screen.queryByRole('button', { name: '回到最新消息' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '起草 PRD' }));
    expect(screen.getByRole('textbox', { name: '消息' }).textContent).toBe('帮我整理这次需求的 PRD。');
    expect(api.post).not.toHaveBeenCalled();
});

test('sending from history resumes following before the response arrives', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ data: { workspace_ref: 'ref', display_name: 'project', path: '/project' } }) })));
    api.get.mockImplementation(async (url: string) => ({ data: url.includes('/local-gateway/status') ? healthyGateway : url.endsWith('/conversations/c') ? conversation : { items: url.includes('/messages') ? [{ id: 'old', role: 'assistant', content: '旧回复' }] : [] } }));
    api.post.mockImplementation(() => new Promise(() => {}));
    mount();
    await screen.findByText('旧回复');
    const node = screen.getByRole('region', { name: '对话消息' });
    node.getBoundingClientRect = () => ({ top: 0, bottom: 200 } as DOMRect);
    node.querySelector<HTMLElement>('[data-reading-anchor="old"]')!.getBoundingClientRect = () => ({ top: -node.scrollTop, bottom: 900 - node.scrollTop } as DOMRect);
    Object.defineProperty(node, 'clientHeight', { configurable: true, value: 200 });
    Object.defineProperty(node, 'scrollHeight', { configurable: true, value: 1000 });
    fireEvent.wheel(node, { deltaY: -100 });
    node.scrollTop = 200; fireEvent.scroll(node);
    expect(screen.getByRole('button', { name: '回到最新消息' })).toBeTruthy();
    await editComposer(screen.getByLabelText('消息'), '新问题');
    await waitFor(() => expect(screen.getByRole('button', { name: '发送' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    expect(screen.queryByRole('button', { name: '回到最新消息' })).toBeNull();
    expect(node.scrollTop).toBe(1000);
});

test.each(['device', undefined])('expired history binding is explained before sending; current device=%s', async gatewayID => {
    environmentFixture({ ...healthyGateway, gateway_id: gatewayID });
    const base = api.get.getMockImplementation()!;
    const old = { ...conversation, gateway_id: 'old-device', workspace_ref: 'old-workspace' };
    api.get.mockImplementation(async (url: string) => url.endsWith('/conversations/c') ? { data: old }
        : url.includes('/messages') ? { data: { items: [{ id: 'saved', role: 'assistant', content: '历史回复仍可阅读' }] } } : base(url));
    mount();
    const notice = await screen.findByRole('status', { name: '会话绑定已失效' });
    await screen.findByText('历史回复仍可阅读');
    expect(notice.textContent).toContain('历史记录仍可查看，请新建会话继续。');
    expect(screen.queryByRole('textbox', { name: '消息' })).toBeNull();
    expect(screen.queryByRole('button', { name: '发送' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.click(notice.querySelector('button')!);
    await waitFor(() => expect(screen.getByTestId('location').textContent).not.toContain('execution_conversation'));
    expect(screen.queryByRole('status', { name: '会话绑定已失效' })).toBeNull();
    expect(screen.getByRole('textbox', { name: '消息' })).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
    const requests = (fetch as ReturnType<typeof vi.fn>).mock.calls.map(([url]) => String(url)).filter(url => url.includes('/workspaces/resolve'));
    expect(requests[requests.length - 1]).not.toContain('old-workspace');
    expect(requests[requests.length - 1]).not.toContain('conversation_id=c');
});

test.each(['offline', 'error', 'unassigned'] as const)('does not confuse %s with an expired historical binding', async scenario => {
    environmentFixture(scenario === 'error' ? new Error('network failed') : { ...healthyGateway, online: scenario !== 'offline' });
    const base = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string) => url.endsWith('/conversations/c') ? { data: { ...conversation, gateway_id: scenario === 'unassigned' ? null : 'device' } } : base(url));
    mount();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/api/execution/local-gateway/status', expect.anything()));
    await screen.findByRole('button', { name: /工作目录：project/ });
    expect(screen.queryByRole('status', { name: '会话绑定已失效' })).toBeNull();
    expect(screen.getByRole('textbox', { name: '消息' })).toBeTruthy();
});

test('slow binding check and switching away never show an expired notice for another conversation', async () => {
    environmentFixture();
    const base = api.get.getMockImplementation()!;
    let resolveStatus!: (value: unknown) => void;
    const status = new Promise(resolve => { resolveStatus = resolve; });
    const next = { ...conversation, id: 'next', title: '有效会话', gateway_id: 'device' };
    api.get.mockImplementation(async (url: string) => url.endsWith('/local-gateway/status') ? status
        : url.endsWith('/conversations/c') ? { data: { ...conversation, gateway_id: 'old-device' } }
        : url.endsWith('/conversations/next') ? { data: next }
        : url.includes('/conversations?') ? { data: { items: [conversation, next] } } : base(url));
    mount();
    const nextButton = await screen.findByRole('button', { name: '有效会话' });
    expect(screen.queryByRole('status', { name: '会话绑定已失效' })).toBeNull();
    fireEvent.click(nextButton);
    await waitFor(() => expect(screen.getByTestId('location').textContent).toContain('execution_conversation=next'));
    await act(async () => resolveStatus({ data: healthyGateway }));
    await screen.findByRole('button', { name: '发送' });
    expect(screen.queryByRole('status', { name: '会话绑定已失效' })).toBeNull();
});


test.each([false, true])('missing Claude feedback stays in its setup, including late replies (%s)', async late => {
    const capabilities = [...healthyGateway.provider_capabilities, { provider: 'claude', installed: false, available: false, models: [] }];
    environmentFixture({ ...healthyGateway, provider_capabilities: capabilities });
    const baseFetch = vi.mocked(fetch).getMockImplementation()!;
    let finish!: (value: unknown) => void;
    const pending = new Promise(resolve => { finish = resolve; });
    vi.stubGlobal('fetch', vi.fn((url: string) => url.endsWith('/capabilities/claude/refresh') ? pending : baseFetch(url)));
    mount(false);
    fireEvent.click(await screen.findByRole('button', { name: '选择执行工具' }));
    fireEvent.click(await screen.findByRole('button', { name: /Claude Code.*未检测到/ }));
    fireEvent.click((await screen.findAllByRole('button', { name: '检查安装' }))[0]);
    // Entering the tool step starts its probe automatically; do not queue a duplicate.
    await screen.findAllByRole('button', { name: /检测中/ });
    const complete = () => act(async () => { finish({ ok: true, json: async () => ({ data: { provider_capabilities: capabilities } }) }); });
    if (!late) await complete();
    if (!late) expect(screen.getAllByText(/未检测到 Claude Code CLI/)).toHaveLength(1);
    fireEvent.keyDown(document.body, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByText(/未检测到 Claude Code CLI/)).toBeNull());
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    fireEvent.click(await screen.findByRole('button', { name: /Claude Code.*未检测到/ }));
    expect(screen.queryByRole('dialog')).toBeNull();
    if (late) {
        await complete();
        await screen.findAllByRole('button', { name: '检查安装' });
    } else {
        fireEvent.click((await screen.findAllByRole('button', { name: '检查安装' }))[0]);
        expect(screen.queryByRole('radio')).toBeNull();
        const dialog = await screen.findByRole('dialog');
        await screen.findByText(/未检测到 Claude Code CLI/);
        dialog.focus();
        fireEvent.keyDown(dialog, { key: 'Escape' });
    }
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.queryByText(/未检测到 Claude Code CLI/)).toBeNull();
    expect(screen.queryByRole('button', { name: '完成' })).toBeNull();
    expect(screen.getByRole('button', { name: '选择执行工具' })).toBeTruthy();
});

test('a deep-linked conversation from another task still fails the ownership check', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    api.get.mockImplementation(async (url: string) => {
        if (url.endsWith('/conversations/c')) return { data: conversation };
        return { data: url.endsWith('/local-gateway/status') ? { online: false, provider_capabilities: [] } : { items: [] } };
    });
    mount(true, 'other-task');
    await screen.findByText('该会话不属于当前任务');
    expect(screen.getByTestId('location').textContent).toContain('execution_conversation=c');
    expect(api.get.mock.calls.some(([url]) => String(url).includes('/conversations/c/messages'))).toBe(false);
});


test('compact resource panel shares space with editable chat and restores draft', async () => {
    environmentFixture(healthyGateway);
    let width = 556;
    const original = HTMLElement.prototype.getBoundingClientRect;
    const measure = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        return this.classList.contains('cli-execution') ? { width, height: 600, x: 0, y: 0, top: 0, left: 0, right: width, bottom: 600, toJSON() {} } : original.call(this);
    });
    try {
        mount(false);
        await screen.findByRole('heading', { name: '你想从哪里开始？' });
        const composer = screen.getByRole('textbox', { name: '消息' });
        await editComposer(composer, '保留的草稿');
        const toggle = screen.getByRole('button', { name: '展开文件面板' });
        toggle.focus(); fireEvent.click(screen.getByRole('button', { name: '展开文件面板' }));
        const panel = screen.getByRole('complementary', { name: '会话资源' });
        expect(panel.getAttribute('data-bottom-panel')).toBe('true');
        expect(panel.closest('.cli-execution')?.getAttribute('data-compact')).toBe('true');
        expect(document.activeElement).toBe(screen.getByRole('button', { name: '折叠文件面板' }));
        expect(document.querySelector('.cli-chat')?.hasAttribute('inert')).toBe(false);
        await editComposer(composer, '继续编辑保留的草稿');
        expect(composer.textContent).toContain('继续编辑');
        fireEvent.keyDown(panel, { key: 'Escape' });
        expect(screen.queryByRole('dialog', { name: '会话资源' })).toBeNull();
        expect(document.activeElement).toBe(screen.getByRole('button', { name: '展开文件面板' }));
        expect(document.querySelector('.cli-chat')?.hasAttribute('inert')).toBe(false);
        expect(composer.textContent).toContain('保留的草稿');
        fireEvent.click(screen.getByRole('button', { name: '展开文件面板' }));
        fireEvent.click(screen.getByRole('tab', { name: '目录' }));
        fireEvent.click(screen.getByRole('button', { name: '折叠文件面板' }));
        fireEvent.click(screen.getByRole('button', { name: '展开文件面板' }));
        expect(screen.getByRole('tab', { name: '目录' }).getAttribute('aria-selected')).toBe('true');
        width = 1200; fireEvent(window, new Event('resize'));
        await waitFor(() => expect(document.querySelector('.cli-execution')?.hasAttribute('data-compact')).toBe(false));
        expect(screen.getByRole('separator', { name: '调整资源面板宽度' })).toBeTruthy();
        expect(document.querySelector('.cli-chat')?.hasAttribute('inert')).toBe(false);
    } finally { measure.mockRestore(); }
});

test('Workflow first send binds the step and versions without manual resource overrides', async () => {
    environmentFixture();
    const changed = vi.fn();
    api.post.mockResolvedValue({ data: { ...conversation, workflow_step_id: 'step' } });
    mount(false, 'task', { stepId: 'step', inputRevision: 3, stepVersion: 7, editable: true, onChanged: changed });
    await screen.findByRole('button', { name: '发送' });
    expect(screen.queryByRole('button', { name: '新建会话' })).toBeNull();
    expect(screen.queryByRole('button', { name: '展开文件面板' })).toBeNull();
    expect(screen.queryByLabelText('节点对话操作')).toBeNull();
    const reference = screen.getByRole('button', { name: '本对话引用过的文件' });
    const add = screen.getByRole('button', { name: '添加到本次请求' });
    expect(reference.closest('.cli-composer-tools')).toBe(add.closest('.cli-composer-tools'));
    expect(add.closest('.cli-composer-control')?.nextElementSibling?.contains(reference)).toBe(true);
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '请给出字段建议');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalled());
    expect(api.post.mock.calls[0][1]).toMatchObject({ workflow_step_id: 'step', expected_workflow_input_revision: 3, expected_workflow_step_version: 7, initial_content: '请给出字段建议' });
    expect(api.post.mock.calls[0][1]).not.toHaveProperty('skill_ids');
    expect(api.post.mock.calls[0][1]).not.toHaveProperty('agent_id');
    await waitFor(() => expect(changed).toHaveBeenCalled());
});

test('Workflow definite first-send rejection releases editing and retries with refreshed versions', async () => {
    environmentFixture();
    const scope: WorkflowConversationScope = { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: () => { scope.stepVersion = 2; } };
    api.post.mockRejectedValueOnce(Object.assign(new Error('步骤状态已变化'), { httpStatus: 409, executionCode: 'STATE_VERSION_CONFLICT' })).mockResolvedValue({ data: { ...conversation, workflow_step_id: 'step' } });
    mount(false, 'task', scope);
    await screen.findByRole('button', { name: '发送' });
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '原始问题');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByText(/步骤状态已变化/);
    await waitFor(() => expect(screen.getByRole('textbox', { name: '消息' }).getAttribute('contenteditable')).toBe('true'));
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '修改问题');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2));
    expect(api.post.mock.calls[1][1]).toMatchObject({ expected_workflow_step_version: 2, initial_content: '修改问题' });
    expect(api.post.mock.calls[1][1].client_request_id).not.toBe(api.post.mock.calls[0][1].client_request_id);
});

test('Workflow unknown first-send outcome keeps the original idempotency key', async () => {
    environmentFixture();
    api.post.mockRejectedValueOnce(new Error('network lost')).mockResolvedValue({ data: { ...conversation, workflow_step_id: 'step' } });
    mount(false, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn() });
    await screen.findByRole('button', { name: '发送' });
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '问题');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认并重试' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2));
    expect(api.post.mock.calls[1][1]).toEqual(api.post.mock.calls[0][1]);
});

test('Workflow process loads prompt and configured resources into the composer without sending', async () => {
    environmentFixture();
    const original = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => url.endsWith('/skills') ? { data: { list: [{ id: 'skill', name: '需求设计' }] } } : original(url, ...args));
    mount(false, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), config: { name: '核对信息', instruction: '请核对需求信息', outputSchema: { title: '表单' }, stepGate: {}, capabilities: { agents: [{ id: 'agent', name: '信息审查 Agent' }], skills: [{ skillId: 'skill' }] } } });
    const editor = await screen.findByRole('textbox', { name: '消息' });
    await waitFor(() => expect(editor.getAttribute('aria-disabled')).toBe('false'));
    await editComposer(editor, '补充说明');
    fireEvent.click(screen.getByRole('button', { name: '开始处理' }));
    await waitFor(() => expect(editor.textContent).toContain('请核对需求信息'));
    expect(editor.textContent).toContain('补充说明');
    await screen.findByRole('button', { name: '查看已选资源 @ 信息审查 Agent' });
    await screen.findByText('需求设计');
    expect(api.post).not.toHaveBeenCalled();
    expect(screen.queryByText('会话记录')).toBeNull();
    expect(screen.queryByRole('button', { name: '开始处理' })).toBeNull();
    api.post.mockResolvedValue({ data: { ...conversation, workflow_step_id: 'step' } });
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalled());
    expect(api.post.mock.calls[0][1]).toMatchObject({ initial_content: '请核对需求信息\n\n补充说明', workflow_step_id: 'step' });
    expect(api.post.mock.calls[0][1]).not.toHaveProperty('skill_ids');
});
test('Workflow start processing refreshes library Agent Skills added after the page was opened', async () => {
    environmentFixture();
    const original = api.get.getMockImplementation()!;
    const oldSkills = [{ id: 'first', name: '旧技能一' }, { id: 'second', name: '旧技能二' }];
    let liveSkills = oldSkills;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/agents/source/context')) return { data: { skills: liveSkills } };
        if (url.endsWith('/skills')) return { data: { list: liveSkills } };
        return original(url, ...args);
    });
    const config = { name: '节点', instruction: '执行', outputSchema: { title: '表单' }, stepGate: {}, capabilities: { agents: [{ id: 'member', sourceAgentId: 'source', name: '库 Agent', capabilities: { skills: oldSkills.map(skill => ({ skillId: skill.id })) } }], skills: [] } };
    mount(false, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), config });
    await screen.findByRole('textbox', { name: '消息' });
    liveSkills = [...oldSkills, { id: 'third', name: '新增技能三' }];
    fireEvent.click(screen.getByRole('button', { name: '开始处理' }));
    fireEvent.click(await screen.findByRole('button', { name: '+1' }));
    await screen.findByText('新增技能三');
    expect(screen.getByText('旧技能一')).toBeTruthy();
    expect(screen.getByText('旧技能二')).toBeTruthy();
    expect(api.get).toHaveBeenCalledWith('/api/execution/agents/source/context', expect.anything());
    expect(api.post).not.toHaveBeenCalled();
});

test('Workflow start processing removes obsolete library bindings and preserves node and inline Skills', async () => {
    environmentFixture();
    const original = api.get.getMockImplementation()!;
    const catalog = [{ id: 'old', name: '已解绑技能' }, { id: 'direct', name: '节点技能' }, { id: 'inline', name: '内嵌技能' }];
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/agents/source/context')) return { data: { skills: [] } };
        if (url.endsWith('/skills')) return { data: { list: catalog } };
        return original(url, ...args);
    });
    const config = { name: '节点', instruction: '执行', outputSchema: { title: '表单' }, stepGate: {}, capabilities: {
        agents: [{ id: 'member', sourceAgentId: 'source', name: '库 Agent', capabilities: { skills: [{ skillId: 'old' }] } }, { id: 'inline-agent', name: '内嵌 Agent', capabilities: { skills: [{ skillId: 'inline' }] } }],
        skills: [{ skillId: 'direct' }],
    } };
    mount(false, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), config });
    fireEvent.click(await screen.findByRole('button', { name: '开始处理' }));
    await screen.findByText('节点技能');
    expect(screen.getByText('内嵌技能')).toBeTruthy();
    expect(screen.queryByText('已解绑技能')).toBeNull();
    expect(api.get.mock.calls.some(([url]) => String(url).includes('/agents/inline-agent/context'))).toBe(false);
});

test('Workflow start processing keeps the draft on library lookup failure and loads latest bindings on retry', async () => {
    environmentFixture();
    const original = api.get.getMockImplementation()!;
    let failed = true;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/agents/source/context')) {
            if (failed) throw new Error('Agent 关联加载失败');
            return { data: { skills: [{ id: 'new', name: '最新技能' }] } };
        }
        if (url.endsWith('/skills')) return { data: { list: [{ id: 'new', name: '最新技能' }] } };
        return original(url, ...args);
    });
    const config = { name: '节点', instruction: '执行', outputSchema: { title: '表单' }, stepGate: {}, capabilities: { agents: [{ id: 'member', sourceAgentId: 'source', name: '库 Agent', capabilities: { skills: [{ skillId: 'old' }] } }], skills: [] } };
    mount(false, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), config });
    const editor = await screen.findByRole('textbox', { name: '消息' });
    await waitFor(() => expect(editor.getAttribute('aria-disabled')).toBe('false'));
    await editComposer(editor, '保留草稿');
    fireEvent.click(screen.getByRole('button', { name: '开始处理' }));
    await screen.findByText('Agent 关联加载失败');
    expect(editor.textContent).toContain('保留草稿');
    expect(screen.queryByRole('button', { name: '移除 Skill old' })).toBeNull();
    failed = false;
    fireEvent.click(screen.getByRole('button', { name: '开始处理' }));
    await screen.findByText('最新技能');
    expect(editor.textContent).toContain('保留草稿');
    expect(api.post).not.toHaveBeenCalled();
});

test('Workflow manual Agent is appended to pinned capabilities and sent with the first message', async () => {
    environmentFixture();
    const original = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/agents')) return { data: { list: [{ id: 'manual', name: '手选 Agent' }] } };
        if (url.endsWith('/agents/manual/context')) return { data: { skills: [] } };
        return original(url, ...args);
    });
    mount(false, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), config: { name: '节点', instruction: '执行', outputSchema: { title: '文档' }, stepGate: {}, capabilities: { agents: [{ id: 'pinned', name: '配置 Agent' }], skills: [] } } });
    const editor = await screen.findByRole('textbox', { name: '消息' });
    await waitFor(() => expect(editor.getAttribute('aria-disabled')).toBe('false'));
    fireEvent.click(screen.getByRole('button', { name: '开始处理' }));
    await screen.findByRole('button', { name: '查看已选资源 @ 配置 Agent' });
    await editComposer(editor, '@');
    fireEvent.click(await screen.findByRole('option', { name: '手选 Agent' }));
    await screen.findByRole('button', { name: '移除 Agent 手选 Agent' });
    expect(screen.getByRole('button', { name: '查看已选资源 @ 配置 Agent' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '移除 Agent 配置 Agent' })).toBeTruthy();
    await editComposer(editor, '执行');
    api.post.mockResolvedValue({ data: { ...conversation, workflow_step_id: 'step' } });
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalled());
    expect(api.post.mock.calls[0][1]).toMatchObject({ agent_id: 'manual', workflow_step_id: 'step' });
});


vi.mock('../requirement-workflow/localDocuments', () => ({ checkWorkflowDocuments: vi.fn(async () => {}) }));
import { checkWorkflowDocuments } from '../requirement-workflow/localDocuments';
test('Workflow file preflight blocks sending, preserves draft and retries without creating a failed run', async () => {
    environmentFixture();
    vi.mocked(checkWorkflowDocuments).mockRejectedValueOnce(new Error('上一步文档已删除')).mockResolvedValue(undefined);
    const material = { sourceType: 'LOCAL_FILE' as const, materialId: 'material', outputRecordId: 'output', contentVersion: 'v', sourceRunId: 'run', outputId: 'prd', type: 'MARKDOWN' as const, title: '方案', selected: true };
    api.post.mockResolvedValue({ data: { ...conversation, workflow_step_id: 'step' } });
    mount(false, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 2, editable: true, onChanged: vi.fn(), upstreamDocuments: [material] });
    const editor = await screen.findByRole('textbox', { name: '消息' });
    await waitFor(() => expect(editor.getAttribute('aria-disabled')).toBe('false'));
    await editComposer(editor, '阅读上一步方案');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByText(/上一步文档已删除/);
    expect(api.post).not.toHaveBeenCalled();
    expect(editor.textContent).toContain('阅读上一步方案');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(1));
});

for (const remount of [false, true]) {
    test(`existing Workflow conversation replays an uncertain send without file preflight (remount=${remount})`, async () => {
        environmentFixture();
        const original = api.get.getMockImplementation()!;
        const row = { ...conversation, workflow_step_id: 'step' };
        api.get.mockImplementation(async (url: string, ...args: unknown[]) => url.endsWith('/conversations/c') ? { data: row } : original(url, ...args));
        const material = { sourceType: 'LOCAL_FILE' as const, materialId: 'm', outputRecordId: 'o', contentVersion: 'v', sourceRunId: 'r', outputId: 'prd', type: 'MARKDOWN' as const, title: '方案', selected: true };
        const scope: WorkflowConversationScope = { stepId: 'step', inputRevision: 1, stepVersion: 2, editable: true, onChanged: vi.fn(), upstreamDocuments: [material] };
        vi.mocked(checkWorkflowDocuments).mockResolvedValue(undefined);
        api.post.mockRejectedValueOnce(new Error('response lost')).mockResolvedValue({ data: { run: { id: 'run', status: 'completed', persisted_through_seq: 0 } } });
        mount(true, 'task', scope);
        let editor = await screen.findByRole('textbox', { name: '消息' });
        await waitFor(() => expect(editor.getAttribute('aria-disabled')).toBe('false'));
        await editComposer(editor, '读取已采纳方案');
        fireEvent.click(screen.getByRole('button', { name: '发送' }));
        await waitFor(() => expect(api.post).toHaveBeenCalledTimes(1));
        await waitFor(() => expect(screen.getByRole('button', { name: '发送' }).hasAttribute('disabled')).toBe(false));
        expect(checkWorkflowDocuments).toHaveBeenCalledTimes(1);
        vi.mocked(checkWorkflowDocuments).mockRejectedValue(new Error('文件已删除'));
        if (remount) {
            cleanup(); mount(true, 'task', scope);
            editor = await screen.findByRole('textbox', { name: '消息' });
            await waitFor(() => expect(editor.getAttribute('aria-disabled')).toBe('false'));
        }
        fireEvent.click(screen.getByRole('button', { name: '发送' }));
        await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2));
        expect(api.post.mock.calls[1]).toEqual(api.post.mock.calls[0]);
        expect(checkWorkflowDocuments).toHaveBeenCalledTimes(1);
        await waitFor(() => expect(editor.textContent).not.toContain('读取已采纳方案'));
        await editComposer(editor, '新的消息');
        fireEvent.click(screen.getByRole('button', { name: '发送' }));
        await waitFor(() => expect(api.post).toHaveBeenCalledTimes(3));
        expect(checkWorkflowDocuments).toHaveBeenCalledTimes(1);
        expect(screen.queryByRole('button', { name: '查看已选资源 方案' })).toBeNull();
    });
}


test('human check process loads checkInstruction without sending or requiring outputs', async () => {
    environmentFixture();
    mount(false, 'task', { stepId: 'check', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), config: { type: 'human-check', name: '人工检查', checkInstruction: '审查文件，并且上传', instruction: '不应加载', outputSchema: { title: '' }, stepGate: {} } });
    const editor = await screen.findByRole('textbox', { name: '消息' });
    await waitFor(() => expect(editor.getAttribute('aria-disabled')).toBe('false'));
    const start = screen.getByRole('button', { name: '开始处理' });
    expect(start.closest('.workspace-conversation-welcome')).not.toBeNull();
    expect(screen.getByRole('button', { name: '本对话引用过的文件' })).toBeTruthy();
    expect(screen.queryByText('等待确认')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '开始处理' }));
    await waitFor(() => expect(editor.textContent).toContain('审查文件，并且上传'));
    expect(editor.textContent).not.toContain('不应加载');
    expect(screen.queryByRole('button', { name: '开始处理' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});

test('completed Workflow history immediately refreshes the right-side results', async () => {
    environmentFixture();
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/conversations/c')) return { data: { ...conversation, workflow_step_id: 'step' } };
        if (url.includes('/conversations/c/runs?')) return { data: { items: [{ id: 'done', status: 'completed', persisted_through_seq: 0 }] } };
        return read(url, ...args);
    });
    const onChanged = vi.fn(async () => {});
    mount(true, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged });
    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1));
});

test('Workflow registered document fills reply file list and uses the existing material preview', async () => {
    environmentFixture();
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/conversations/c')) return { data: { ...conversation, workflow_step_id: 'step' } };
        if (url.includes('/conversations/c/messages?')) return { data: { items: [{ id: 'u', role: 'user', content: '生成方案' }] } };
        if (url.includes('/conversations/c/runs?')) return { data: { items: [{ id: 'done', user_message_id: 'u', status: 'completed', final_text: '请核对方案。', persisted_through_seq: 0 }] } };
        return read(url, ...args);
    });
    const open = vi.fn(() => true);
    mount(true, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), onOpenDocument: open, replyDocuments: [{
        materialId: 'doc', outputRecordId: 'out', contentVersion: 'v', sourceRunId: 'done', sourceType: 'LOCAL_FILE', artifactId: 'a',
        outputId: 'plan', type: 'MARKDOWN', title: '方案', selected: false, localFileRef: { relativePath: 'docs/plan.md', evidence: { kind: 'reply_link' } },
    }] });
    fireEvent.click(await screen.findByRole('button', { name: 'docs/plan.md' }));
    expect(open).toHaveBeenCalledWith('workflow-document:doc', 'done');
    expect(screen.getByText('请核对方案。')).toBeTruthy();
});


test('read-only Workflow does not offer start processing', async () => {
    environmentFixture();
    mount(false, 'task', { stepId: 'done', inputRevision: 1, stepVersion: 1, editable: false, onChanged: vi.fn(), config: { name: '已完成步骤', outputSchema: { title: '' }, stepGate: {} } });
    await screen.findByText('当前步骤只读，可查看已有对话和右侧内容。');
    expect(screen.queryByRole('button', { name: '开始处理' })).toBeNull();
});

test('Workflow configured Agent and Skill can be removed only from the outgoing request', async () => {
    environmentFixture();
    const original = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => url.endsWith('/skills') ? { data: { list: [{ id: 'skill', name: '配置 Skill' }, { id: 'inherited', name: '关联 Skill' }] } } : original(url, ...args));
    const config = { name: '节点', instruction: '执行节点', outputSchema: { title: '文档' }, stepGate: {}, capabilities: { agents: [{ id: 'agent', name: '配置 Agent', capabilities: { skills: [{ skillId: 'inherited' }] } }], skills: [{ skillId: 'skill' }] } };
    const snapshot = JSON.stringify(config);
    mount(false, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), config });
    const editor = await screen.findByRole('textbox', { name: '消息' });
    await waitFor(() => expect(editor.getAttribute('aria-disabled')).toBe('false'));
    fireEvent.click(screen.getByRole('button', { name: '开始处理' }));
    fireEvent.click(await screen.findByRole('button', { name: '移除 Skill 配置 Skill' }));
    expect(screen.queryByRole('button', { name: '查看已选资源 配置 Skill' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '移除 Agent 配置 Agent' }));
    expect(screen.queryByRole('button', { name: '查看已选资源 @ 配置 Agent' })).toBeNull();
    expect(screen.queryByText('关联 Skill')).toBeNull();
    expect(editor.textContent).toBe('执行节点');
    expect(JSON.stringify(config)).toBe(snapshot);
    api.post.mockResolvedValue({ data: { ...conversation, workflow_step_id: 'step' } });
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalled());
    expect(api.post.mock.calls[0][1]).toMatchObject({ initial_content: '执行节点', excluded_workflow_agent_ids: ['agent'], excluded_workflow_skill_ids: ['skill'] });
    expect(api.patch).not.toHaveBeenCalled();
});


test.each([false, true])('Workflow persisted empty chat can choose a tool only before first send, locked=%s', async locked => {
    environmentFixture(healthyGateway);
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/conversations/c')) return { data: { ...conversation, workflow_step_id: 'step', provider_locked_at: locked ? '2026-10-23' : null } };
        if (url.includes('/conversations/c/messages?') || url.includes('/conversations/c/runs?')) return { data: { items: [] } };
        return read(url, ...args);
    });
    mount(true, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn() });
    await screen.findByRole('button', { name: '发送' });
    await waitFor(() => expect(screen.getByRole('button', { name: '选择执行工具' }).hasAttribute('disabled')).toBe(locked));
});

test.each([
    ['添加到本次请求', '添加资料'],
    ['模型：Model A', '选择模型'],
    ['选择执行工具', '切换客户端'],
])('composer explains the %s control on hover', async (name, hint) => {
    environmentFixture({ ...modelGateway, provider_capabilities: [{ ...modelGateway.provider_capabilities[0], models: [{ id: 'model-a', label: 'Model A', is_default: true }] }] });
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    const control = await screen.findByRole('button', { name });
    fireEvent.mouseEnter(control);
    expect((await screen.findByRole('tooltip')).textContent).toBe(hint);
    fireEvent.mouseLeave(control);
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});

test('composer places directory and client below input and displays the reported default without patching settings', async () => {
    environmentFixture({ ...modelGateway, provider_capabilities: [{ ...modelGateway.provider_capabilities[0], models: [{ id: 'model-a', label: 'Model A', is_default: true }] }] });
    mount(false);
    await screen.findByRole('button', { name: '模型：Model A' });
    const input = screen.getByRole('textbox', { name: '消息' });
    const directory = await screen.findByRole('button', { name: /工作目录：project/ });
    const client = screen.getByRole('button', { name: '选择执行工具' });
    expect(input.compareDocumentPosition(directory) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(input.compareDocumentPosition(client) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(directory);
    const path = await screen.findByRole('textbox', { name: '选择本机工作目录' });
    expect(document.activeElement).not.toBe(path);
    expect(screen.getByRole('button', { name: '确认' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(client);
    await screen.findByRole('button', { name: /Cursor.*未检测到安装/ });
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
});

test('new conversation inherits the last permission choice and first send uses it', async () => {
    environmentFixture(modelGateway);
    api.post.mockResolvedValue({ data: { ...conversation, id: 'new' } });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '执行权限：请求批准' }));
    fireEvent.click(await screen.findByRole('button', { name: /^完全访问/ }));
    fireEvent.click(screen.getByRole('button', { name: '新建会话' }));
    expect(screen.getByRole('button', { name: '执行权限：完全访问' })).toBeTruthy();
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '沿用权限');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/conversations', expect.objectContaining({ permission_mode: 'full' }), expect.objectContaining({ skipErrorToast: true })));
});

test.each(['codex', 'cursor'])('empty persisted Workflow conversation inherits only supported permissions for %s', async (provider) => {
    const workflow = { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn() };
    localStorage.setItem('execution-preference:v1:test-user', JSON.stringify({ provider: 'codex', model: '', permissionMode: 'full' }));
    environmentFixture(modelGateway);
    api.get.mockImplementation(async (url: string) => ({ data: url.includes('/local-gateway/status') ? modelGateway : url.endsWith('/conversations/c') ? { ...conversation, provider, workflow_step_id: 'step' } : { items: [] } }));
    mount(true, 'task', workflow);
    await screen.findByRole('button', { name: `执行权限：${provider === 'codex' ? '完全访问' : '请求批准'}` });
    expect(api.post).not.toHaveBeenCalled();
    expect(api.patch).not.toHaveBeenCalled();
    expect(JSON.parse(localStorage.getItem('execution-preference:v1:test-user')!).permissionMode).toBe('full');
});


test('compact panel controls preserve the draft without adding a conversation toolbar', async () => {
    environmentFixture();
    mount(false);
    const input = await screen.findByRole('textbox', { name: '消息' });
    await editComposer(input, '保留草稿');
    expect(screen.getByRole('button', { name: '折叠会话列表' }).parentElement?.classList.contains('workspace-panel-controls')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '展开文件面板' }));
    expect(screen.getByRole('button', { name: '折叠文件面板' }).parentElement?.classList.contains('workspace-panel-controls')).toBe(true);
    expect(document.querySelector('.workspace-panel-restore')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '折叠会话列表' }));
    fireEvent.click(screen.getByRole('button', { name: '折叠文件面板' }));
    for (const name of ['展开会话列表', '展开文件面板']) {
        expect(screen.getByRole('button', { name }).closest('.workspace-panel-controls')).not.toBeNull();
        fireEvent.click(screen.getByRole('button', { name }));
    }
    expect(screen.getByRole('textbox', { name: '消息' }).textContent).toContain('保留草稿');
    expect(document.querySelector('.workspace-panel-restore')).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
});

test('first send shows pending immediately and renders receipt while history is delayed', async () => {
    environmentFixture();
    const original = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => url.includes('/conversations/c/messages') || url.includes('/conversations/c/runs') ? new Promise(() => {}) : original(url, ...args));
    let accept!: (value: unknown) => void;
    api.post.mockImplementation(() => new Promise(resolve => { accept = resolve; }));
    mount(false);
    await screen.findByRole('button', { name: '发送' });
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '慢请求也能看见');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await screen.findByText('正在发送');
    expect(document.querySelector('.cli-user-message')?.textContent).toContain('慢请求也能看见');
    expect(screen.getByRole('textbox', { name: '消息' }).textContent).toBe('慢请求也能看见');
    await act(async () => { accept({ data: { ...conversation, send_receipt: { message: { id: 'm', role: 'user', content: '慢请求也能看见', run_id: 'r' }, run: { id: 'r', user_message_id: 'm', status: 'queued', persisted_through_seq: 0 } } } }); });
    await screen.findByText('已发送，等待启动');
    expect(document.querySelectorAll('.cli-user-message')).toHaveLength(1);
    expect(screen.getByRole('textbox', { name: '消息' }).textContent).toBe('');
});

test.each(['success', 'denied', 'outside'] as const)('unregistered Workflow HTML preserves Gateway authorization: %s', async (result) => {
    const doc = document.implementation.createHTMLDocument();
    const close = vi.fn();
    const popup = vi.spyOn(window, 'open').mockReturnValue({ document: doc, closed: false, close } as unknown as Window);
    const href = result === 'outside' ? '/other/a.html' : '/local/project/a.html';
    const fetchLocal = vi.fn(async (url: string) => {
        if (url.includes('/files/content') && result === 'denied') throw new Error('path_outside_workspace');
        return { ok: true, json: async () => ({ data: url.includes('/files/content') ? { content: '<button onclick="this.textContent=42">计算</button>' } : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) };
    });
    vi.stubGlobal('fetch', fetchLocal);
    api.get.mockImplementation(async (url: string) => ({ data: url.includes('/local-gateway/status') ? healthyGateway : url.endsWith('/conversations/c') ? { ...conversation, workflow_step_id: 'step' } : { items: url.includes('/messages') ? [{ id: 'html', role: 'assistant', content: `[查看效果](${href})` }] : [] } }));
    mount(true, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), onOpenDocument: () => false });
    await screen.findByRole('button', { name: /工作目录：project/ });
    fireEvent.click(await screen.findByRole('button', { name: '查看效果' }));
    expect(popup).toHaveBeenCalledWith('about:blank', '_blank');
    if (result === 'success') {
        await waitFor(() => expect(doc.querySelector('iframe')?.srcdoc).toContain('计算'));
        expect(fetchLocal).toHaveBeenCalledWith(expect.stringContaining('/files/content?workspace_ref=ref&path=a.html'), expect.anything());
        expect(screen.queryByLabelText('本地文件查看器')).toBeNull();
    } else {
        await waitFor(() => expect(close).toHaveBeenCalled());
        expect(doc.querySelector('iframe')).toBeNull();
        if (result === 'outside') expect(fetchLocal.mock.calls.some(([url]) => url.includes('/files/content'))).toBe(false);
    }
    expect(api.post).not.toHaveBeenCalled();
    popup.mockRestore();
});


test('a new Workflow node remembers the execution tool explicitly chosen in the previous node', async () => {
    environmentFixture({ ...healthyGateway, provider_capabilities: [
        { provider: 'codex', installed: true, available: true, models: [] },
        { provider: 'cursor', installed: true, available: true, models: [] },
    ] });
    const workflow: WorkflowConversationScope = { stepId: 'first-step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn() };
    mount(false, 'task', workflow);
    await screen.findByRole('button', { name: '选择执行工具' });
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    fireEvent.click(await screen.findByRole('button', { name: /Cursor.*已安装/ }));
    await waitFor(() => expect(screen.getByRole('button', { name: '选择执行工具' }).textContent).toContain('Cursor'));
    cleanup();
    mount(false, 'task', { ...workflow, stepId: 'second-step' });
    await waitFor(() => expect(screen.getByRole('button', { name: '选择执行工具' }).textContent).toContain('Cursor'));
    cleanup();
    mount(false, 'other-task', { ...workflow, stepId: 'third-step' });
    await waitFor(() => expect(screen.getByRole('button', { name: '选择执行工具' }).textContent).toContain('Cursor'));
});


test.each([false, true])('persisted Workflow tool preference updates only after successful save, failed=%s', async failed => {
    environmentFixture({ ...healthyGateway, provider_capabilities: [
        { provider: 'codex', installed: true, available: true, models: [] },
        { provider: 'cursor', installed: true, available: true, models: [] },
    ] });
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/conversations/c')) return { data: { ...conversation, workflow_step_id: 'step' } };
        if (url.includes('/conversations/c/messages?') || url.includes('/conversations/c/runs?')) return { data: { items: [] } };
        return read(url, ...args);
    });
    if (failed) api.patch.mockRejectedValueOnce(new Error('工具保存失败'));
    else api.patch.mockResolvedValueOnce({ data: { ...conversation, workflow_step_id: 'step', provider: 'cursor' } });
    mount(true, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn() });
    await screen.findByRole('button', { name: '发送' });
    fireEvent.click(screen.getByRole('button', { name: '选择执行工具' }));
    fireEvent.click(await screen.findByRole('button', { name: /Cursor.*已安装/ }));
    const key = 'execution-preference:v1:test-user';
    if (failed) {
        await screen.findByText('工具保存失败');
        expect(localStorage.getItem(key)).toBeNull();
    } else await waitFor(() => expect(JSON.parse(localStorage.getItem(key)!).provider).toBe('cursor'));
});

test.each(['auto', 'full'])('Cursor global %s preference is restored and frozen in the first request on another task', async mode => {
    const gateway = { ...healthyGateway, provider_capabilities: [
        { provider: 'cursor', installed: true, available: true, permission_modes: ['ask', 'auto', 'full'], models: [{ id: 'cursor-chosen', label: 'Cursor Chosen' }] },
    ] };
    environmentFixture(gateway);
    localStorage.setItem('execution-preference:v1:test-user', JSON.stringify({ provider: 'cursor', model: 'cursor-chosen', permissionMode: mode }));
    api.post.mockResolvedValue({ data: { ...conversation, provider: 'cursor', work_item_id: 'another-task' } });
    mount(false, 'another-task');
    await screen.findByRole('button', { name: '发送' });
    await screen.findByRole('button', { name: '模型：Cursor Chosen' });
    await screen.findByRole('button', { name: `执行权限：${mode === 'auto' ? '帮我批准' : '完全访问'}` });
    await editComposer(screen.getByRole('textbox', { name: '消息' }), '验证全局偏好');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/execution/conversations', expect.objectContaining({ provider: 'cursor', model: 'cursor-chosen', permission_mode: mode }), expect.anything()));
});

test('Workflow auto references clear after acceptance, stay cleared on remount, and can be manually selected', async () => {
    environmentFixture();
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/conversations/c')) return { data: { ...conversation, workflow_step_id: 'step' } };
        if (url.includes('/work-items/task/materials')) return { data: { items: [{ id: 'm', name: '上游方案' }] } };
        return read(url, ...args);
    });
    api.post.mockResolvedValue({ data: { run: { id: 'accepted', status: 'completed', persisted_through_seq: 0 } } });
    const scope: WorkflowConversationScope = { stepId: 'step', inputRevision: 1, stepVersion: 2, editable: true, onChanged: vi.fn(), upstreamDocuments: [{ sourceType: 'RUN_INLINE', sourceRunId: 'run', outputId: 'doc', materialId: 'm', outputRecordId: 'o', contentVersion: 'v', type: 'TEXT', title: '上游方案', selected: true }] };
    mount(true, 'task', scope);
    let editor = await screen.findByRole('textbox', { name: '消息' });
    await screen.findByRole('button', { name: '查看已选资源 上游方案' });
    await editComposer(editor, '第一次');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.queryByRole('button', { name: '查看已选资源 上游方案' })).toBeNull());
    cleanup(); mount(true, 'task', scope);
    editor = await screen.findByRole('textbox', { name: '消息' });
    await waitFor(() => expect(editor.getAttribute('aria-disabled')).toBe('false'));
    expect(screen.queryByRole('button', { name: '查看已选资源 上游方案' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '添加到本次请求' }));
    const choice = await screen.findByRole('button', { name: '选择 上游方案' });
    expect(choice.getAttribute('aria-pressed')).toBe('false');
    fireEvent.click(choice);
    expect(choice.getAttribute('aria-pressed')).toBe('true');
    await editComposer(editor, '手动再次引用');
    fireEvent.click(screen.getByRole('button', { name: '发送' }));
    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2));
    expect(api.post.mock.calls[1][1]).toMatchObject({ material_ids: ['m'] });
});

test('Workflow existing user history prevents auto references without local receipts', async () => {
    environmentFixture();
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => {
        if (url.endsWith('/conversations/c')) return { data: { ...conversation, workflow_step_id: 'step' } };
        if (url.includes('/conversations/c/messages?')) return { data: { items: [{ id: 'old-user', role: 'user', content: '已经发送' }] } };
        return read(url, ...args);
    });
    mount(true, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 2, editable: true, onChanged: vi.fn(), upstreamDocuments: [{ sourceType: 'RUN_INLINE', sourceRunId: 'run', outputId: 'doc', materialId: 'm', outputRecordId: 'o', contentVersion: 'v', type: 'TEXT', title: '不应自动出现', selected: true }] });
    await screen.findByText('已经发送');
    expect(screen.queryByRole('button', { name: '查看已选资源 不应自动出现' })).toBeNull();
});


test('environment mismatch shows one connection notice instead of an additional offline warning', async () => {
    environmentFixture({ ...healthyGateway, online: false });
    const read = api.get.getMockImplementation()!;
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: ['http://localhost:5173'] };
    api.get.mockImplementation(async (url: string) => url === '/api/gateway/config' ? { data: { environment: target } } : read(url));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: {
        protocol: 1, nonce: 'nonce', backend_url: 'http://gate-aicp.test.halftrust.xyz', target,
    } }))));
    mount(false, 'task', { stepId: 'step', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn() });
    const notice = await screen.findByText('请授权 Codrive 使用本机工具执行任务。');
    expect(notice.closest('.driver-active-element')).toBeTruthy();
    expect(screen.queryByText('Codrive CLI 已绑定，但当前离线，请启动本机服务')).toBeNull();
    expect(screen.queryByRole('button', { name: '检查连接' })).toBeNull();
    fireEvent.click(screen.getAllByRole('button', { name: '授权连接' })[0]);
    await screen.findByRole('region', { name: '授权连接' });
    expect(document.body.classList.contains('driver-active')).toBe(false);
});

test('first-time environment setup takes priority over recommended upgrade', async () => {
    environmentFixture({ online: false, provider_capabilities: [] });
    vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => ({ code: 200, data: url.endsWith('/api/gateway/status')
        ? { enabled: true, gateway_version: '0.4.2', latest_version: '0.4.3', warn_message: '当前版本即将不再支持，建议升级' }
        : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) })));
    mount(false);
    await screen.findByText('首次使用，请配置这台电脑的执行环境。');
    expect(screen.queryByText('当前版本即将不再支持，建议升级')).toBeNull();
    expect(screen.queryByRole('button', { name: '更新 Codrive CLI' })).toBeNull();
    expect(document.querySelectorAll('.cli-connection')).toHaveLength(1);
    fireEvent.click(screen.getAllByRole('button', { name: '配置环境' })[0]);
    await screen.findByRole('heading', { name: '连接账号' });
    expect(screen.getByText('有新版本可用 · 0.4.2 → 0.4.3')).toBeTruthy();
});

async function expireAutomaticWindow() {
    const now = vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 60_000);
    try {
        await screen.findByRole('button', { name: '重新检测' }, { timeout: 6500 });
    } finally { now.mockRestore(); }
}

test('workflow update detects a withdrawn latest version without closing its dialog', async () => {
    environmentFixture();
    let latest = '0.4.12';
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => url === '/api/gateway/config'
        ? { data: { install_command: 'install-demo', latest_version: latest } } : read(url, ...args));
    vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => ({ code: 200, data: url.endsWith('/api/gateway/status')
        ? { enabled: true, gateway_version: '0.4.11', latest_version: latest, warn_message: latest === '0.4.12' ? '建议升级' : '' }
        : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' } }) })));
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '更新 Codrive CLI' }));
    await screen.findByRole('button', { name: '复制更新提示词' });
    expect(screen.queryByRole('button', { name: '重新检测' })).toBeNull();
    latest = '0.4.11';
    await screen.findByText(/选择你要使用的 AI 工具/, {}, { timeout: 6500 });
    expect(screen.queryByRole('button', { name: '复制更新提示词' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
}, 10000);

test('workflow account step synchronizes recommendation appearance, withdrawal and completed update', async () => {
    environmentFixture({ online: false, provider_capabilities: [] });
    const read = api.get.getMockImplementation()!;
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    let latest = '0.4.11';
    let installed = '0.4.11';
    let cachedLatest = '0.4.11';
    api.get.mockImplementation(async (url: string) => url === '/api/gateway/config'
        ? { data: { environment: target, install_command: 'install-demo', latest_version: latest } } : url.endsWith('/local-gateway/status') ? { data: { online: false, provider_capabilities: [] } } : read(url));
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify({ code: 200, data:
        url.endsWith('/api/gateway/environment') ? { protocol: 1, nonce: 'nonce', backend_url: target.backend_url, target }
        : url.endsWith('/api/gateway/status') ? { enabled: true, gateway_version: installed, latest_version: cachedLatest, platforms: [{ name: 'codex', mode: 'cli', status: 'installed' }] }
        : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' }
    }))));
    mount(false);
    fireEvent.click((await screen.findAllByRole('button', { name: '配置环境' }))[0]);
    const bind = await screen.findByRole('button', { name: '授权连接' });
    expect(screen.queryByText(/有新版本可用/)).toBeNull();
    latest = '0.4.12';
    await screen.findByText('有新版本可用 · 0.4.11 → 0.4.12', {}, { timeout: 6500 });
    expect(bind.hasAttribute('disabled')).toBe(false);
    cachedLatest = '0.4.12';
    latest = '0.4.11';
    await waitFor(() => expect(screen.queryByText(/有新版本可用/)).toBeNull(), { timeout: 6500 });
    expect(screen.getByRole('button', { name: '授权连接' })).toBe(bind);
    latest = '0.4.12';
    await screen.findByText('有新版本可用 · 0.4.11 → 0.4.12', {}, { timeout: 6500 });
    fireEvent.click(document.querySelector('.gateway-update-suggestion button')!);
    await screen.findByRole('button', { name: '复制更新提示词' });
    installed = '0.4.12';
    await screen.findByRole('button', { name: '授权连接' }, { timeout: 6500 });
    expect(screen.queryByRole('button', { name: '复制更新提示词' })).toBeNull();
    expect(screen.queryByText(/有新版本可用/)).toBeNull();
    expect(screen.getByText('授权连接', { selector: '.gateway-step span' }).parentElement?.getAttribute('aria-current')).toBe('step');
    expect(api.post).not.toHaveBeenCalled();
}, 35000);

test.each([false, true])('connection notice priority with environment mismatch and upgrade; required=%s', async required => {
    environmentFixture({ ...healthyGateway, online: false });
    const read = api.get.getMockImplementation()!;
    const target = { id: 'local', name: '本地环境', backend_url: 'http://127.0.0.1:9580', origins: [] };
    api.get.mockImplementation(async (url: string) => url === '/api/gateway/config'
        ? { data: { environment: target, install_command: 'install-demo', latest_version: '0.4.12' } } : read(url));
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify({ code: 200, data:
        url.endsWith('/api/gateway/status')
            ? { enabled: true, gateway_version: '0.4.11', latest_version: '0.4.12', fatal_version: required ? '0.4.11' : '0.4.2', warn_message: '建议升级' }
            : url.endsWith('/api/gateway/environment')
                ? { protocol: 1, nonce: 'nonce', backend_url: 'http://gate-aicp.test.halftrust.xyz', target }
                : { workspace_ref: 'ref', display_name: 'project', path: '/local/project' }
    }))));
    mount(false);
    if (required) {
        await screen.findByText(/当前 Codrive CLI 版本不支持本地会话执行，请先更新/);
        expect(screen.queryByRole('button', { name: '授权连接' })).toBeNull();
        expect(screen.queryByRole('button', { name: '配置环境' })).toBeNull();
        fireEvent.click(screen.getAllByRole('button', { name: '更新 Codrive CLI' })[0]);
        await screen.findByRole('heading', { name: '更新 ShipHelm Gateway' });
    } else {
        await screen.findByText('请授权 Codrive 使用本机工具执行任务。');
        expect(screen.queryByRole('button', { name: '更新 Codrive CLI' })).toBeNull();
        expect(screen.queryByText('建议升级')).toBeNull();
        fireEvent.click(screen.getAllByRole('button', { name: '授权连接' })[0]);
        await screen.findByRole('region', { name: '授权连接' });
        expect(screen.getByRole('button', { name: '更新 Codrive CLI' })).toBeTruthy();
    }
    expect(document.querySelectorAll('.cli-connection')).toHaveLength(required ? 1 : 0);
    expect(api.post).not.toHaveBeenCalled();
});

test('workflow bound offline device offers reinstall and resumes detection without rebinding', async () => {
    environmentFixture({ ...healthyGateway, online: false });
    const read = api.get.getMockImplementation()!;
    api.get.mockImplementation(async (url: string, ...args: unknown[]) => url === '/api/gateway/config'
        ? { data: { install_command: 'install-demo', latest_version: '0.5.0' } } : read(url, ...args));
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('removed executable')));
    mount();
    await screen.findByText('Codrive CLI 已绑定，但当前离线，请启动本机服务');
    fireEvent.click(screen.getAllByRole('button', { name: '检查连接' })[0]);
    await screen.findByRole('region', { name: '安装本机服务' });
    fireEvent.click(screen.getByRole('button', { name: '查看常用命令' }));
    await screen.findByRole('heading', { name: '常用命令' });
    fireEvent.click(screen.getByRole('button', { name: '返回连接配置' }));
    await screen.findByRole('button', { name: '复制安装提示词' });
    expect(screen.getByRole('region', { name: '安装本机服务' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '复制更新提示词' })).toBeNull();
    expect(screen.getByRole('button', { name: '重新检测' }).hasAttribute('disabled')).toBe(false);
    expect(api.post).not.toHaveBeenCalled();
    environmentFixture();
    await screen.findByRole('button', { name: '完成' }, { timeout: 6500 });
    expect(screen.queryByRole('button', { name: '复制安装提示词' })).toBeNull();
    expect(api.post).not.toHaveBeenCalled();
}, 10000);

// External steps share the execution shell, but never enter the AI lifecycle.
test('external workflow entry reuses Gateway guidance without conversations or workspace preparation', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/local-gateway/status') ? { online: false, provider_capabilities: [] } : { items: [] } }));
    mount(true, 'task', { stepId: 'research', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), externalStart: <button>打开竞品调研应用</button> });
    await screen.findByText('首次使用，请配置这台电脑的执行环境。');
    expect(screen.getByRole('button', { name: '打开竞品调研应用' })).toBeTruthy();
    expect(screen.queryByRole('textbox', { name: '消息' })).toBeNull();
    expect(screen.queryByRole('button', { name: '开始处理' })).toBeNull();
    expect(api.get.mock.calls.some(([url]) => url.includes('/conversations'))).toBe(false);
    expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/workspaces/resolve'))).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '配置环境' }));
    await screen.findByRole('region', { name: '安装本机服务' });
    expect(api.post).not.toHaveBeenCalled();
});

test('external workflow entry detects Gateway disconnection and recovery without requiring an AI tool', async () => {
    let online = true;
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ code: 200, data: { enabled: true, gateway_version: '0.4.2' } }) })));
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/local-gateway/status') ? { gateway_id: 'g', online, supports_conversation_ws_v1: true, provider_capabilities: [] } : { items: [] } }));
    try {
        mount(false, 'task', { stepId: 'research', inputRevision: 1, stepVersion: 1, editable: true, onChanged: vi.fn(), externalStart: <button>打开竞品调研应用</button> });
        await waitFor(() => expect(api.get).toHaveBeenCalledWith('/api/execution/local-gateway/status', expect.anything()));
        expect(screen.queryByRole('button', { name: '检查安装' })).toBeNull();
        online = false;
        await screen.findByText('Codrive CLI 本机服务可访问，但尚未连接平台，请检查网络和平台地址', {}, { timeout: 6500 });
        expect(screen.getByRole('button', { name: '打开竞品调研应用' }).hasAttribute('disabled')).toBe(false);
        online = true;
        await waitFor(() => expect(screen.queryByText('Codrive CLI 本机服务可访问，但尚未连接平台，请检查网络和平台地址')).toBeNull(), { timeout: 6500 });
        expect(api.post).not.toHaveBeenCalled();
    } finally { cleanup(); }
}, 15000);
