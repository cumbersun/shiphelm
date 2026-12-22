import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
import { useWorkflowConversations } from './WorkflowConversations';
import { executionPreferenceKey } from '../local-conversation/conversationMemory';
import { WorkflowStepRow } from './WorkflowStepRow';
import { allPages, archiveConversation, createConversation, type Conversation } from '../local-conversation/api';
import type { RuntimeInstance, RuntimeNode } from './runtimeApi';
vi.mock('../local-conversation/api', () => ({ get: vi.fn().mockResolvedValue({ runs: [], messages: [] }), allPages: vi.fn(), archiveConversation: vi.fn(), createConversation: vi.fn(), localGet: vi.fn().mockRejectedValue(new Error('offline')), patchConversation: vi.fn(), conversationAPI: { runs: vi.fn().mockResolvedValue([]) } }));
vi.mock('@/utils/request', () => ({ request: { get: vi.fn().mockResolvedValue({ data: { step: { inputRevision: 1, stateVersion: 2 } } }) } }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (value: unknown) => unknown) => select({ user: { userId: 'u' } }) }));
let rows: Conversation[];
const first: Conversation = { id: 'c1', title: '竞品分析', status: 'active', workflow_step_id: 's', provider: 'codex', workspace_ref: 'workspace', last_model: null };
function Harness({ multiple = false, completed = false }) {
    const node = { id: 'n', name: '编写 PRD', type: 'agent', conversationPolicy: { allowMultiple: multiple } } as RuntimeNode;
    const chats = useWorkflowConversations({ taskId: 'task', requirementId: 'req', nodes: [node], instance: { id: 'i', steps: [{ id: 's', nodeKey: 'n', status: completed ? 'CONFIRMED' : 'READY' }] } as RuntimeInstance, onSelect: vi.fn(), canOperate: true });
    return <><button onClick={() => chats.context.start('s')}>启动节点会话</button><button onClick={chats.closePanel}>模拟节点确认完成</button><output>{useLocation().search}</output>{chats.panel ?? <WorkflowStepRow node={node} status={completed ? 'CONFIRMED' : 'READY'} selected onSelect={vi.fn()} {...chats.actions('s')} />}{chats.feedback}</>;
}
function mount(multiple = false, completed = false) { render(<ThemeProvider><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter initialEntries={['/?workflow_conversation_s=c1']}><Harness multiple={multiple} completed={completed} /></MemoryRouter></QueryClientProvider></ThemeProvider>); }
beforeEach(() => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
    rows = [{ ...first }];
    vi.mocked(allPages).mockImplementation(async () => rows);
    vi.mocked(archiveConversation).mockImplementation(async (id, archived) => { rows = rows.map(row => row.id === id ? { ...row, status: archived ? 'archived' : 'active' } : row); return { data: {} } as never; });
    vi.mocked(createConversation).mockImplementation(async input => { const row = { ...first, id: 'new', title: '新会话' }; if ((input as Record<string, unknown>).workflow_operation === 'restart') rows = rows.map(r => ({ ...r, status: 'archived' })); rows = [...rows, row]; return row; });
});
afterEach(() => { cleanup(); localStorage.clear(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
test('single mode hides create; restart confirms and selects an empty conversation without a message', async () => {
    mount(); fireEvent.click(await screen.findByRole('button', { name: '编写 PRD的更多操作' }));
    expect(screen.queryByRole('button', { name: '编写 PRD新建会话' })).toBeNull();
    fireEvent.click(await screen.findByRole('button', { name: '从头开始' }));
    const dialog = await screen.findByRole('dialog', { name: '从头开始' });
    expect(createConversation).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: '开启新对话' }));
    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('workflow_conversation_s=new'));
    expect(createConversation).toHaveBeenCalledWith(expect.objectContaining({ workflow_operation: 'restart', source_conversation_id: 'c1', workspace_ref: 'workspace' }));
    expect(vi.mocked(createConversation).mock.calls[0][0]).not.toHaveProperty('initial_content');
});
test('node create opens history without creating; only header create creates and selects a conversation', async () => {
    mount(true); fireEvent.click(await screen.findByRole('button', { name: '编写 PRD新建会话' }));
    await screen.findByRole('button', { name: /^竞品分析(?!的)/ });
    expect(createConversation).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '新会话' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '新建会话' }));
    await screen.findByRole('button', { name: '新会话' });
    expect(createConversation).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('status').textContent).toContain('workflow_conversation_s=new');
    fireEvent.click(screen.getByRole('button', { name: '返回流程列表' }));
    fireEvent.click(await screen.findByRole('button', { name: '编写 PRD的更多操作' }));
    expect(screen.queryByRole('button', { name: '返回流程列表' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '会话记录' }));
    fireEvent.click(await screen.findByRole('button', { name: /^竞品分析(?!的)/ }));
    expect(screen.getByRole('status').textContent).toContain('workflow_conversation_s=c1');
});
test('node menu has no archive action; single mode can view archives through history', async () => {
    rows.push({ ...first, id: 'archived', title: '旧会话', status: 'archived' });
    rows[0].pending_count = 2; mount(false, true);
    fireEvent.click(await screen.findByRole('button', { name: '编写 PRD的更多操作' }));
    expect(screen.queryByRole('button', { name: '编写 PRD新建会话' })).toBeNull();
    expect(screen.queryByRole('button', { name: '从头开始' })).toBeNull();
    expect(screen.queryByRole('button', { name: '归档当前会话' })).toBeNull();
    expect(screen.queryByRole('button', { name: '已归档会话' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '会话记录' }));
    fireEvent.click(await screen.findByRole('button', { name: '已归档会话' }));
    await screen.findByRole('button', { name: '旧会话' });
    expect(archiveConversation).not.toHaveBeenCalled();
});
test('multiple conversation dots open a menu without navigating or creating', async () => {
    rows.push({ ...first, id: 'c2', title: '编写方案' });
    mount(true);
    const entry = await screen.findByRole('button', { name: '编写 PRD的更多操作' });
    expect(screen.getAllByRole('button', { name: '编写 PRD的更多操作' })).toHaveLength(1);
    expect(entry.textContent).toBe('2');
    expect(entry.querySelector('svg.tabler-icon-dots-vertical')).toBeTruthy();
    expect(entry.querySelector('svg.tabler-icon-chevron-right')).toBeNull();
    fireEvent.click(entry);
    await screen.findByRole('button', { name: '会话记录' });
    expect(entry.getAttribute('aria-expanded')).toBe('true');
    expect(screen.queryByRole('button', { name: '返回流程列表' })).toBeNull();
    expect(screen.queryByRole('button', { name: '编写方案' })).toBeNull();
    expect(screen.getByRole('status').textContent).toContain('workflow_conversation_s=c1');
    expect(createConversation).not.toHaveBeenCalled();
});
test('unknown network failure retries the same empty creation request without duplicate sending', async () => {
    vi.mocked(createConversation).mockRejectedValueOnce(new Error('连接中断'));
    mount(true);
    fireEvent.click(await screen.findByRole('button', { name: '编写 PRD新建会话' }));
    fireEvent.click(await screen.findByRole('button', { name: '新建会话' }));
    await screen.findByRole('alert');
    const firstRequest = vi.mocked(createConversation).mock.calls[vi.mocked(createConversation).mock.calls.length - 1][0];
    fireEvent.click(screen.getByRole('button', { name: '新建会话' }));
    await screen.findByRole('button', { name: '返回流程列表' });
    expect(vi.mocked(createConversation).mock.calls[vi.mocked(createConversation).mock.calls.length - 1][0]).toEqual(firstRequest);
    expect(firstRequest).not.toHaveProperty('initial_content');
});


test('confirming the node closes its conversation panel before entering the next step', async () => {
    mount(true);
    fireEvent.click(await screen.findByRole('button', { name: '编写 PRD新建会话' }));
    await screen.findByRole('button', { name: '返回流程列表' });
    fireEvent.click(screen.getByRole('button', { name: '模拟节点确认完成' }));
    expect(screen.queryByRole('button', { name: '返回流程列表' })).toBeNull();
    expect(screen.getByRole('button', { name: /待确认\s*编写 PRD/ })).toBeTruthy();
});

test('completed multi-chat node has one menu containing reprocess and conversation history', () => {
    const reprocess = vi.fn();
    const history = vi.fn();
    render(<ThemeProvider><WorkflowStepRow node={{ id: 'n', name: '编写 PRD' } as RuntimeNode} status="CONFIRMED" selected onSelect={vi.fn()} onReprocess={reprocess} onConversations={history} conversationCount={2} /></ThemeProvider>);
    const entry = screen.getByRole('button', { name: '编写 PRD的更多操作' });
    fireEvent.click(entry);
    expect(screen.getAllByRole('button', { name: '编写 PRD的更多操作' })).toHaveLength(1);
    expect(screen.getByRole('button', { name: '会话记录' })).toBeTruthy();
    expect(history).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '重命名会话' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重新处理此节点' }));
    expect(reprocess).toHaveBeenCalledTimes(1);
});

test('single node menu omits rename; conversation list still offers rename', async () => {
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '编写 PRD的更多操作' }));
    expect(screen.queryByRole('button', { name: '重命名会话' })).toBeNull();
    expect(screen.queryByRole('button', { name: '重命名' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '会话记录' }));
    fireEvent.click(await screen.findByRole('button', { name: '竞品分析的更多操作' }));
    fireEvent.click(await screen.findByRole('button', { name: /^重命名$/ }));
    await screen.findByRole('dialog', { name: '重命名会话' });
});


test('first conversation in another node uses remembered tool without inheriting other node data', async () => {
    localStorage.setItem(executionPreferenceKey('u')!, JSON.stringify({ provider: 'cursor', model: 'cursor-model', permissionMode: 'full' }));
    rows = [{ ...first, workflow_step_id: 'previous-step', provider: 'cursor' }];
    mount();
    fireEvent.click(screen.getByRole('button', { name: '启动节点会话' }));
    await waitFor(() => expect(createConversation).toHaveBeenCalled());
    expect(createConversation).toHaveBeenCalledWith(expect.objectContaining({ workflow_step_id: 's', provider: 'cursor' }));
    expect(vi.mocked(createConversation).mock.calls[0][0]).not.toHaveProperty('workspace_ref');
});

test('a new conversation uses global preferences while retaining the workspace', async () => {
    localStorage.setItem(executionPreferenceKey('u')!, JSON.stringify({ provider: 'cursor', model: 'cursor-model', permissionMode: 'full' }));
    mount(true);
    await screen.findByRole('button', { name: '编写 PRD新建会话' });
    fireEvent.click(screen.getByRole('button', { name: '编写 PRD新建会话' }));
    fireEvent.click(await screen.findByRole('button', { name: '新建会话' }));
    await waitFor(() => expect(createConversation).toHaveBeenCalled());
    expect(createConversation).toHaveBeenCalledWith(expect.objectContaining({ provider: 'cursor', model: 'cursor-model', workspace_ref: 'workspace' }));
});
