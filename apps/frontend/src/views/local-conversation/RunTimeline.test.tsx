import { ReplyFooterContext } from './ReplyFooter';
import { createRef } from 'react';
import { ConversationMessageRail } from './ConversationMessageRail';
import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { timelineSteps, ConversationTurns, RunTimeline, createTimelineMemory, TimelineMemoryProvider } from './RunTimeline';
import type { Run, RunEvent, Snapshot } from './session';

const eventsAPI = vi.hoisted(() => vi.fn());
const copy = vi.hoisted(() => vi.fn());
const notify = vi.hoisted(() => vi.fn());
vi.mock('@/utils/clipboard', () => ({ copyText: copy }));
vi.mock('@gate/gate-ui', () => ({ Tooltip: ({ children }: { children: React.ReactNode }) => children, showNotification: notify }));
vi.mock('./api', () => ({ conversationAPI: { events: eventsAPI } }));
vi.mock('@/ui', () => ({ InlineLoading: () => <span>加载指示</span> }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });
const run: Run = { id: 'r', user_message_id: 'u', status: 'completed', persisted_through_seq: 10, started_at: '2026-10-09T00:00:00Z', finished_at: '2026-10-09T00:02:35Z', final_text: '最终回答' };
const event = (seq: number, name: string, data: RunEvent['data']): RunEvent => ({ run_id: 'r', seq, name, data });
const fixture = [
    event(1, 'run.started', { workspace_ref: 'secret-ref' }),
    event(2, 'adapter.unknown_event', { provider_event_type: 'remoteControl/status/changed' }),
    event(3, 'text.delta', { content: '我先检查文件。' }),
    event(4, 'thinking.delta', { content: '核对' }),
    event(5, 'thinking.delta', { content: '依赖关系。' }),
    event(6, 'tool_use.started', { call_id: 'cmd', tool_name: 'commandExecution', input: { command: 'cat README.md' } }),
    event(7, 'tool_result.completed', { call_id: 'cmd', tool_name: 'commandExecution', output: '文件正文', is_error: false }),
    event(8, 'text.delta', { content: '最终' }),
    event(9, 'text.delta', { content: '回答' }),
];
const state: Snapshot = { messages: [{ id: 'u', role: 'user', content: '检查项目' }, { id: 'a', role: 'assistant', content: '最终回答', run_id: 'r' }], runs: [run], busy: false, text: '', status: '', events: { r: fixture } };

test('connection recovery keeps completed commands visible and clears retry notice on progress', () => {
    const active = { ...run, status: 'running', finished_at: undefined, final_text: undefined };
    const tools = fixture.slice(0, 7);
    const snapshot = (events: RunEvent[]) => ({ ...state, events: { r: events } });
    const { rerender } = render(<RunTimeline run={active} state={snapshot(tools)} onCancel={vi.fn()} />);
    expect(screen.getByRole('button', { name: /等待模型回复 · 已运行/ })).toBeTruthy();
    const retry = [...tools, event(8, 'provider.connection.retrying', { reason: 'idle_timeout', attempt: 1 })];
    rerender(<RunTimeline run={active} state={snapshot(retry)} onCancel={vi.fn()} />);
    expect(screen.getByRole('button', { name: /连接异常，正在重试/ })).toBeTruthy();
    expect(screen.getByRole('status').textContent).toContain('请勿重复发送');
    expect(screen.getAllByRole('button', { name: '已运行 1 条命令' })).toHaveLength(1);
    rerender(<RunTimeline run={active} state={snapshot([...retry, event(9, 'text.delta', { content: '恢复后的回复' })])} onCancel={vi.fn()} />);
    expect(screen.queryByText(/请勿重复发送/)).toBeNull();
    expect(screen.getByRole('button', { name: /正在生成回复/ })).toBeTruthy();
});

test('stopping and terminal states take precedence over connection retry', async () => {
    eventsAPI.mockResolvedValue([]);
    const snapshot = { ...state, events: { r: [event(1, 'provider.connection.retrying', {})] } };
    const { rerender } = render(<RunTimeline run={{ ...run, status: 'stopping' }} state={snapshot} onCancel={vi.fn()} />);
    expect(screen.queryByText(/请勿重复发送/)).toBeNull();
    expect(screen.getByRole('button', { name: /停止中/ })).toBeTruthy();
    rerender(<RunTimeline run={run} state={snapshot} onCancel={vi.fn()} />);
    expect(screen.queryByText(/请勿重复发送/)).toBeNull();
    await waitFor(() => expect(screen.queryByText('加载过程记录')).toBeNull());
});

test('message actions show persisted times and copy only the corresponding message', async () => {
    eventsAPI.mockResolvedValue(fixture);
    copy.mockResolvedValue(true);
    const createdAt = '2026-10-09T00:00:00Z';
    const { container } = render(<ConversationTurns state={{ ...state, messages: state.messages.map((message) => ({ ...message, created_at: createdAt })) }} onCancel={vi.fn()} />);
    const times = container.querySelectorAll('time');
    expect(Array.from(times, (time) => time.dateTime)).toEqual([createdAt, run.finished_at]);
    expect(times[0].textContent).toBe(new Date(createdAt).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false }));
    fireEvent.click(screen.getByRole('button', { name: '复制消息' }));
    await waitFor(() => expect(copy).toHaveBeenLastCalledWith('检查项目'));
    fireEvent.click(screen.getByRole('button', { name: '复制回复' }));
    await waitFor(() => expect(copy).toHaveBeenLastCalledWith('最终回答'));
    expect(notify).toHaveBeenCalledWith({ type: 'success', message: '已复制' });
});

test('legacy replies retain copying without inventing missing times and report clipboard failures', async () => {
    copy.mockResolvedValue(false);
    const content = '**旧版回复**\n\n保留原文';
    const { container } = render(<ConversationTurns state={{ ...state, runs: [], messages: [{ id: 'legacy', role: 'assistant', content, created_at: 'invalid' }] }} onCancel={vi.fn()} />);
    expect(container.querySelector('time')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '复制回复' }));
    await waitFor(() => expect(notify).toHaveBeenCalledWith({ type: 'error', message: '复制失败' }));
    expect(copy).toHaveBeenCalledWith(content);
});

test('streaming replies expose actions only after completion and fall back to assistant creation time', async () => {
    eventsAPI.mockResolvedValue([]);
    const createdAt = '2026-10-09T00:02:35Z';
    const { rerender, container } = render(<RunTimeline run={{ ...run, status: 'running', finished_at: undefined }} state={state} onCancel={vi.fn()} />);
    expect(screen.queryByRole('button', { name: '复制回复' })).toBeNull();
    rerender(<RunTimeline run={{ ...run, finished_at: undefined }} answerCreatedAt={createdAt} state={state} onCancel={vi.fn()} />);
    expect(screen.getByRole('button', { name: '复制回复' })).toBeTruthy();
    expect(container.querySelector('time')?.dateTime).toBe(createdAt);
    await waitFor(() => expect(screen.queryByText('加载过程记录')).toBeNull());
});

test('file links carry the persisted Run workspace even when process is collapsed', async () => {
    eventsAPI.mockResolvedValue(fixture);
    const open = vi.fn();
    render(<RunTimeline run={{ ...run, workspace_ref: 'secret-ref', final_text: '[源文件](src/main.go:12) [预览](a.html)' }} state={{ ...state, events: {} }} onCancel={vi.fn()} onOpenFile={open} />);
    expect(eventsAPI).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByText('加载过程记录')).toBeNull());
    fireEvent.click(screen.getByRole('button', { name: '源文件' }));
    expect(open).toHaveBeenCalledWith('src/main.go:12', 'r', 'secret-ref');
    fireEvent.click(screen.getByRole('button', { name: '预览' }));
    expect(open).toHaveBeenCalledWith('a.html', 'r', 'secret-ref', true);
});

test('completed turn retains narrative and groups tools without duplicating the answer', async () => {
    eventsAPI.mockResolvedValue([...fixture, { ...event(10, 'text.delta', { content: '另一轮' }), run_id: 'other' }]);
    const { container } = render(<ConversationTurns state={state} onCancel={vi.fn()} />);
    expect(screen.getAllByText('最终回答')).toHaveLength(1);
    expect(eventsAPI).toHaveBeenCalledWith('r', 9);
    await waitFor(() => expect(eventsAPI).toHaveBeenCalledWith('r', 9));
    await waitFor(() => expect(screen.queryByText('加载过程记录')).toBeNull());
    expect(screen.getAllByText('我先检查文件。')).toHaveLength(1);
    expect(screen.getByText('核对依赖关系。')).toBeTruthy();
    expect(screen.getAllByText('最终回答')).toHaveLength(1);
    expect(container.textContent).not.toMatch(/secret-ref|adapter.unknown_event|remoteControl|run.started|另一轮/);
    fireEvent.click(screen.getByRole('button', { name: '已运行 1 条命令' }));
    fireEvent.click(screen.getByText('已运行命令 cat README.md'));
    expect(container.querySelector('.cli-tool-step')?.hasAttribute('open')).toBe(true);
    expect(screen.getByText(/文件正文/)).toBeTruthy();
});

test('live deltas render in order, terminal result replaces streamed final text', async () => {
    eventsAPI.mockResolvedValue([]);
    const active = { ...run, status: 'running', finished_at: undefined, final_text: null };
    const { rerender, container } = render(<RunTimeline run={active} state={state} onCancel={vi.fn()} />);
    expect(eventsAPI).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: /正在生成回复/ }).getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByText('最终回答')).toBeTruthy();
    rerender(<RunTimeline run={run} state={state} onCancel={vi.fn()} />);
    expect(screen.getByRole('button', { name: '用时 2 分钟 35 秒' }).getAttribute('aria-expanded')).toBe('true');
    expect(container.querySelector('.cli-process')?.hasAttribute('hidden')).toBe(false);
    expect(screen.getByRole('button', { name: '已运行 1 条命令' }).getAttribute('aria-expanded')).toBe('false');
    expect(screen.getAllByText('最终回答')).toHaveLength(1);
});

test('HTTP history failure leaves final answer readable and retry succeeds', async () => {
    eventsAPI.mockRejectedValueOnce(new Error('offline')).mockResolvedValue(fixture);
    render(<RunTimeline run={run} state={{ ...state, events: {} }} onCancel={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: /用时|执行失败|已停止|执行中断/ }));
    fireEvent.click(await screen.findByRole('button', { name: '重试' }));
    await screen.findByText('我先检查文件。');
    expect(screen.getAllByText('最终回答')).toHaveLength(1);
    expect(screen.queryByRole('button', { name: '重试' })).toBeNull();
});

test('queued cancel and failed reason remain visible without inventing successful tools', async () => {
    eventsAPI.mockResolvedValue([]);
    const cancel = vi.fn();
    const { rerender } = render(<RunTimeline run={{ ...run, status: 'queued', final_text: null }} state={state} onCancel={cancel} />);
    fireEvent.click(screen.getByRole('button', { name: '取消排队' }));
    expect(cancel).toHaveBeenCalledOnce();
    expect(eventsAPI).not.toHaveBeenCalled();
    rerender(<RunTimeline run={{ ...run, status: 'failed', final_text: null, status_reason_message: '认证失败' }} state={{ ...state, events: { r: fixture.slice(0, 6) } }} onCancel={cancel} />);
    expect(screen.getByRole('status').textContent).toContain('执行工具登录状态异常');
    await screen.findByText('命令未确认完成 cat README.md');
});

test('history paginates and legacy unpaired assistant messages are preserved', async () => {
    const first = Array.from({ length: 500 }, (_, index) => event(index + 1, 'run.started', {}));
    eventsAPI.mockImplementation(async (_id: string, after: number) => after === 0 ? first : [event(501, 'text.delta', { content: '保留进度' })]);
    render(<ConversationTurns state={{ ...state, events: {}, runs: [{ ...run, persisted_through_seq: 501 }], messages: [...state.messages, { id: 'legacy', role: 'assistant', content: '旧版回复' }] }} onCancel={vi.fn()} />);
    expect(eventsAPI).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '用时 2 分钟 35 秒' }));
    fireEvent.click(await screen.findByRole('button', { name: '查看更多执行过程' }));
    await screen.findByText('保留进度');
    expect(eventsAPI).toHaveBeenCalledWith('r', 500);
    expect(screen.getByText('旧版回复')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '查看更多执行过程' })).toBeNull();
});

test('cached pagination keeps the same control while loading, retries the failed cursor and preserves records', async () => {
    const memory = createTimelineMemory();
    memory.expanded.set('r:process', true);
    memory.history.set('r', { events: [event(1, 'text.delta', { content: '已读取的过程' })], status: 'completed' });
    let rejectPage!: (reason: Error) => void;
    let resolveRetry!: (events: RunEvent[]) => void;
    eventsAPI.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectPage = reject; }))
        .mockImplementationOnce(() => new Promise(resolve => { resolveRetry = resolve; }))
        .mockResolvedValueOnce([event(3, 'thinking.delta', { content: '最后一页' })]);
    render(<TimelineMemoryProvider value={memory}><RunTimeline run={{ ...run, persisted_through_seq: 3 }} state={{ ...state, events: {} }} onCancel={vi.fn()} /></TimelineMemoryProvider>);
    const button = screen.getByRole('button', { name: '查看更多执行过程' });
    expect(button.querySelector('svg')).toBeTruthy();
    fireEvent.click(button);
    expect(screen.getByRole('button', { name: '加载中…' })).toBe(button);
    expect((button as HTMLButtonElement).disabled).toBe(true);
    expect(button.getAttribute('aria-busy')).toBe('true');
    fireEvent.click(button);
    expect(eventsAPI).toHaveBeenCalledTimes(1);
    expect(eventsAPI).toHaveBeenLastCalledWith('r', 1);
    expect(screen.getByText('已读取的过程')).toBeTruthy();
    expect(screen.getByText('最终回答')).toBeTruthy();
    rejectPage(new Error('offline'));
    expect(await screen.findByRole('button', { name: '重试加载' })).toBe(button);
    expect(screen.getByRole('status').textContent).toBe('加载失败，已有记录仍可查看');
    fireEvent.click(button);
    expect(screen.getByRole('button', { name: '加载中…' })).toBe(button);
    expect(screen.queryByText('加载失败，已有记录仍可查看')).toBeNull();
    expect(eventsAPI).toHaveBeenLastCalledWith('r', 1);
    resolveRetry([event(2, 'thinking.delta', { content: '第二页' })]);
    await screen.findByText('第二页最后一页');
    expect(eventsAPI).toHaveBeenLastCalledWith('r', 2);
    expect(eventsAPI).toHaveBeenCalledTimes(3);
    expect(screen.queryByRole('button', { name: /查看更多执行过程|加载中…|重试加载/ })).toBeNull();
    expect(screen.getByText('已读取的过程')).toBeTruthy();
});

test('an empty next page removes the pagination control without discarding loaded records', async () => {
    eventsAPI.mockResolvedValueOnce([event(1, 'text.delta', { content: '已有过程' })]).mockResolvedValueOnce([]);
    render(<RunTimeline run={run} state={{ ...state, events: {} }} onCancel={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: '用时 2 分钟 35 秒' }));
    await screen.findByText('已有过程');
    await waitFor(() => expect(screen.queryByRole('button', { name: /查看更多执行过程|加载中…|重试加载/ })).toBeNull());
    expect(screen.getByText('已有过程')).toBeTruthy();
    expect(screen.getByText('最终回答')).toBeTruthy();
});

test('unconfirmed status and file failures remain explicit', async () => {
    eventsAPI.mockResolvedValue([]);
    const fileEvents = [event(1, 'tool_use.started', { call_id: 'file', tool_name: 'fileChange', input: { changes: [{ path: 'src/main.ts' }] } }), event(2, 'tool_result.completed', { call_id: 'file', tool_name: 'fileChange', output: '权限不足', is_error: true, truncated: true })];
    render(<RunTimeline run={{ ...run, status: 'running_unconfirmed', final_text: null }} state={{ ...state, events: { r: fileEvents } }} onCancel={vi.fn()} />);
    expect(screen.getByRole('button', { name: /执行状态待确认/ })).toBeTruthy();
    fireEvent.click(screen.getByText('文件修改失败 src/main.ts'));
    expect(screen.getByText(/权限不足/).textContent).toContain('输出已截断');
    await waitFor(() => expect(screen.queryByText('加载过程记录')).toBeNull());
});

test('empty active process waits for progress instead of claiming expired history', async () => {
    eventsAPI.mockResolvedValue([]);
    render(<RunTimeline run={{ ...run, status: 'running', final_text: null }} state={{ ...state, events: {} }} onCancel={vi.fn()} />);
    await screen.findByText('等待执行进度…');
    expect(screen.queryByText(/历史过程也可能已过保留期/)).toBeNull();
});

test('successful answer without readable process has no duration, divider or empty-process note', async () => {
    eventsAPI.mockResolvedValue([event(1, 'run.started', {}), event(2, 'adapter.unknown_event', {}), event(3, 'text.delta', { content: '最终回答' })]);
    const { container } = render(<RunTimeline run={{ ...run, persisted_through_seq: 3 }} state={{ ...state, events: {} }} onCancel={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: /用时|执行失败|已停止|执行中断/ }));
    await waitFor(() => expect(container.querySelector('.cli-run-heading')).toBeNull());
    expect(container.querySelector('.cli-process')).toBeNull();
    expect(screen.queryByText(/未提供可读过程/)).toBeNull();
    expect(screen.getByText('最终回答')).toBeTruthy();
});

test('empty completed history cannot hide a failure to load process records', async () => {
    eventsAPI.mockRejectedValueOnce(new Error('offline')).mockResolvedValue([]);
    const { container } = render(<RunTimeline run={run} state={{ ...state, events: {} }} onCancel={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: /用时|执行失败|已停止|执行中断/ }));
    await waitFor(() => expect(eventsAPI).toHaveBeenCalled());
    expect(container.querySelector('.cli-run-heading')).toBeTruthy();
    // A failed fetch is not an empty process; explicit retry may establish one.
    fireEvent.click(await screen.findByRole('button', { name: '重试' }));
    await waitFor(() => expect(container.querySelector('.cli-run-heading')).toBeNull());
    expect(screen.getByText('最终回答')).toBeTruthy();
});

test.each(['failed', 'stopped', 'interrupted'])('empty %s process keeps its status', async (status) => {
    eventsAPI.mockResolvedValue([]);
    const { container } = render(<RunTimeline run={{ ...run, status }} state={{ ...state, events: {} }} onCancel={vi.fn()} onOpenFile={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: /用时|执行失败|已停止|执行中断/ }));
    await waitFor(() => expect(eventsAPI).toHaveBeenCalled());
    expect(container.querySelector('.cli-run-heading')).toBeTruthy();
});

test('native automatic review updates one visible entry and retains rationale', async () => {
    const reviewEvents=[event(1,'approval.auto_review.started',{reviewId:'review',review:{status:'inProgress'}}),event(2,'approval.auto_review.completed',{reviewId:'review',review:{status:'approved',rationale:'Only writes the requested test file'},action:{type:'command',command:'printf test'}})];
    eventsAPI.mockResolvedValue(reviewEvents);
    render(<RunTimeline run={{...run,status:'running'}} state={{...state,events:{r:reviewEvents}}} onCancel={vi.fn()}/>);
    await screen.findByText('Codex 自动审查已允许');
    expect(screen.queryByText('Codex 正在自动审查')).toBeNull();
    expect(screen.getAllByText('Codex 自动审查已允许')).toHaveLength(1);
    expect(screen.getByText(/Only writes the requested test file/)).toBeTruthy();
});

test('denied command is described as rejected instead of a runtime failure', async () => {
    const approvalEvents=[event(1,'tool_use.started',{call_id:'cmd',tool_name:'commandExecution',input:{command:'printf test'}}),event(2,'approval.requested',{approval_id:'a',details:{itemId:'cmd'}}),event(3,'approval.resolved',{approval_id:'a',allowed:false}),event(4,'tool_result.completed',{call_id:'cmd',is_error:true})];
    eventsAPI.mockResolvedValue(approvalEvents);
    render(<RunTimeline run={{...run,status:'running'}} state={{...state,events:{r:approvalEvents}}} onCancel={vi.fn()}/>);
    await screen.findByText(/已拒绝操作/);
    expect(screen.queryByText(/工具执行失败/)).toBeNull();
});

const toolStart = (seq: number, id: string) => event(seq, 'tool_use.started', { call_id: id, tool_name: 'commandExecution', input: { command: `echo ${id}` } });
const toolEnd = (seq: number, id: string, failed = false) => event(seq, 'tool_result.completed', { call_id: id, output: `output ${id}`, is_error: failed });
const liveRun = { ...run, status: 'running', finished_at: undefined, final_text: null };
const liveState = (events: RunEvent[]): Snapshot => ({ ...state, messages: [], events: { r: events } });

test('parallel tools stay expanded until both finish and narrative closes the group', async () => {
    eventsAPI.mockResolvedValue([]);
    const events = [toolStart(1, 'a'), toolStart(2, 'b'), toolEnd(3, 'b')];
    const view = render(<RunTimeline run={liveRun} state={liveState(events)} onCancel={vi.fn()} />);
    expect(eventsAPI).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '执行中 · 已结束 1/2 项' }).getAttribute('aria-expanded')).toBe('true');
    // A text boundary alone must not hide an unfinished parallel command.
    const boundary = [...events, event(4, 'text.delta', { content: '检查完成，继续下一步。' })];
    view.rerender(<RunTimeline run={liveRun} state={liveState(boundary)} onCancel={vi.fn()} />);
    expect(view.container.querySelector('.cli-tool-group-toggle')?.getAttribute('aria-expanded')).toBe('true');
    view.rerender(<RunTimeline run={liveRun} state={liveState([...boundary, toolEnd(5, 'a'), toolStart(6, 'c')])} onCancel={vi.fn()} />);
    expect(screen.getByRole('button', { name: '已运行 2 条命令' }).getAttribute('aria-expanded')).toBe('false');
    expect(screen.getByRole('button', { name: '执行中 · 已结束 0/1 项' }).getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByText('检查完成，继续下一步。')).toBeTruthy();
    expect(view.container.querySelectorAll('.cli-tool-group')).toHaveLength(2);
});

test('finished last group waits for a boundary; terminal run collapses tools but keeps narrative', async () => {
    eventsAPI.mockResolvedValue([]);
    const events = [event(1, 'text.delta', { content: '开始检查。' }), toolStart(2, 'a'), toolEnd(3, 'a')];
    const view = render(<RunTimeline run={liveRun} state={liveState(events)} onCancel={vi.fn()} />);
    expect(eventsAPI).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '已运行 1 条命令' }).getAttribute('aria-expanded')).toBe('true');
    view.rerender(<RunTimeline run={run} state={liveState(events)} onCancel={vi.fn()} />);
    expect(screen.getByRole('button', { name: '已运行 1 条命令' }).getAttribute('aria-expanded')).toBe('false');
    expect(screen.getByText('开始检查。').closest('[hidden]')).toBeNull();
    expect(screen.getAllByText('最终回答')).toHaveLength(1);
});

test('manual expansion survives new output, terminal state and history replay', async () => {
    eventsAPI.mockResolvedValue([]);
    const events = [toolStart(1, 'a'), toolEnd(2, 'a'), event(3, 'text.delta', { content: '继续检查。' })];
    const view = render(<RunTimeline run={liveRun} state={liveState(events)} onCancel={vi.fn()} />);
    expect(eventsAPI).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '已运行 1 条命令' }));
    fireEvent.click(screen.getByText('已运行命令 echo a'));
    eventsAPI.mockResolvedValue(events);
    view.rerender(<RunTimeline run={run} state={liveState([...events, toolStart(4, 'b'), toolEnd(5, 'b')])} onCancel={vi.fn()} />);
    await waitFor(() => expect(screen.queryByText('加载过程记录')).toBeNull());
    const groups = view.container.querySelectorAll('.cli-tool-group-toggle');
    expect(groups[0].getAttribute('aria-expanded')).toBe('true');
    expect(groups[1].getAttribute('aria-expanded')).toBe('false');
    expect(view.container.querySelector('.cli-tool-step')?.hasAttribute('open')).toBe(true);
});

test('manual collapse stays collapsed while more tools arrive', async () => {
    eventsAPI.mockResolvedValue([]);
    const view = render(<RunTimeline run={liveRun} state={liveState([toolStart(1, 'a')])} onCancel={vi.fn()} />);
    expect(eventsAPI).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '执行中 · 已结束 0/1 项' }));
    view.rerender(<RunTimeline run={liveRun} state={liveState([toolStart(1, 'a'), toolEnd(2, 'a'), toolStart(3, 'b')])} onCancel={vi.fn()} />);
    expect(screen.getByRole('button', { name: '执行中 · 已结束 1/2 项' }).getAttribute('aria-expanded')).toBe('false');
});

test('failed group stays open by default and retains failure count after manual collapse', async () => {
    eventsAPI.mockResolvedValue([]);
    const events = [toolStart(1, 'a'), toolEnd(2, 'a', true), event(3, 'text.delta', { content: '将修复这个错误。' })];
    render(<RunTimeline run={{ ...run, status: 'failed' }} state={liveState(events)} onCancel={vi.fn()} />);
    await waitFor(() => expect(eventsAPI).toHaveBeenCalled());
    const button = screen.getByRole('button', { name: '已结束 1 项操作 · 1 项失败' });
    expect(button.getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(button);
    expect(button.getAttribute('aria-expanded')).toBe('false');
    expect(screen.getByText('· 1 项失败').closest('[hidden]')).toBeNull();
});

test.each(['stopped', 'interrupted', 'running_unconfirmed'])('unfinished %s tools do not claim success', async (status) => {
    eventsAPI.mockResolvedValue([]);
    const view = render(<RunTimeline run={{ ...run, status }} state={liveState([toolStart(1, 'a')])} onCancel={vi.fn()} />);
    if (status === 'running_unconfirmed') expect(eventsAPI).not.toHaveBeenCalled();
    else await waitFor(() => expect(eventsAPI).toHaveBeenCalled());
    expect(view.container.querySelector('.cli-tool-group-toggle')?.getAttribute('aria-expanded')).toBe('true');
    expect(view.container.querySelector('.cli-tool-group-toggle')?.textContent).toMatch(/未确认完成|待确认/);
    expect(screen.queryByText('已运行命令 echo a')).toBeNull();
});

test('waiting approval is revealed even in a manually collapsed tool group', async () => {
    eventsAPI.mockResolvedValue([]);
    const start = [toolStart(1, 'a')];
    const view = render(<RunTimeline run={liveRun} state={liveState(start)} onCancel={vi.fn()} />);
    expect(eventsAPI).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '执行中 · 已结束 0/1 项' }));
    view.rerender(<RunTimeline run={liveRun} state={liveState([...start, event(2, 'approval.requested', { approval_id: 'review', details: { itemId: 'a' } })])} onCancel={vi.fn()} />);
    expect(screen.getByRole('button', { name: '等待你批准 · 1 项操作' }).getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByText('等待你批准 echo a').closest('[hidden]')).toBeNull();
});

test('switching back restores manual process and tool expansion from scoped memory without reloading cached events', async () => {
    eventsAPI.mockResolvedValue([...fixture, event(10, 'run.completed', {})]);
    const memory = createTimelineMemory();
    const view = () => <TimelineMemoryProvider value={memory}><RunTimeline run={run} state={{ ...state, events: {} }} onCancel={vi.fn()} /></TimelineMemoryProvider>;
    const first = render(view());
    fireEvent.click(screen.getByRole('button', { name: '用时 2 分钟 35 秒' }));
    const group = await screen.findByRole('button', { name: '已运行 1 条命令' });
    fireEvent.click(group);
    expect(group.getAttribute('aria-expanded')).toBe('true');
    first.unmount();
    eventsAPI.mockImplementation(() => new Promise(() => {}));
    render(view());
    expect(screen.getByRole('button', { name: '用时 2 分钟 35 秒' }).getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByRole('button', { name: '已运行 1 条命令' }).getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByText('已运行命令 cat README.md')).toBeTruthy();
    expect(screen.queryByText('加载过程记录')).toBeNull();
    expect(eventsAPI).toHaveBeenCalledTimes(1);
});

test('navigation represents each turn once across streaming, tools and final messages', async () => {
    eventsAPI.mockResolvedValue(fixture);
    const view = render(<ConversationTurns state={state} onCancel={() => {}} />);
    await waitFor(() => expect(screen.getByText('我先检查文件。')).toBeTruthy());
    const targets = view.container.querySelectorAll<HTMLElement>('[data-message-nav]');
    expect(Array.from(targets, (node) => [node.dataset.readingAnchor, node.dataset.messageNav])).toEqual([['u', '检查项目']]);
    view.rerender(<ConversationTurns state={{ ...state, messages: [state.messages[0]], runs: [{ ...run, status: 'running', final_text: undefined }] }} onCancel={() => {}} />);
    expect(view.container.querySelector('[data-message-nav]')).toBe(targets[0]);
    expect(view.container.querySelectorAll('[data-message-nav]')).toHaveLength(1);
    expect(targets[0].dataset.messageStatus).toBe('执行中');
});

test('image-only navigation has a readable label', () => {
    const view = render(<ConversationTurns state={{ ...state, runs: [], messages: [{ id: 'image', role: 'user', content: '', content_meta: { images: [{ id: 'img', gateway_id: 'g', name: 'test.png', mime_type: 'image/png', size_bytes: 1 }] } }] }} onCancel={() => {}} />);
    expect(view.container.querySelector<HTMLElement>('[data-message-nav]')?.dataset.messageNav).toBe('图片消息');
});


test('interrupted runs retain answers without diagnostic actions', () => {
    copy.mockResolvedValue(true);
    const check = vi.fn();
    const failed = { ...run, status: 'failed' as const, status_reason_message: 'signal: terminated', final_text: '已生成的部分回复' };
    const { container } = render(<RunTimeline run={failed} state={{ ...state, events: {} }} onCancel={vi.fn()} onCheck={check} />);
    expect(screen.getByRole('button', { name: /执行中断/ })).toBeTruthy();
    expect(container.querySelector('[data-message-status="执行中断"]')).toBeTruthy();
    expect(screen.getByText('已生成的部分回复')).toBeTruthy();
    expect(screen.queryByText(/signal: terminated/)).toBeNull();
    expect(screen.queryByRole('button', { name: '检查连接' })).toBeNull();
    expect(screen.queryByRole('button', { name: '技术详情' })).toBeNull();
});

test('confirmed completion does not expose obsolete failure reason', () => {
    render(<RunTimeline run={{ ...run, status_reason_message: 'signal: terminated' }} state={state} onCancel={vi.fn()} />);
    expect(screen.getByText('最终回答')).toBeTruthy();
    expect(screen.queryByText(/signal: terminated/)).toBeNull();
    expect(screen.queryByRole('button', { name: '技术详情' })).toBeNull();
});

test('user stop uses a neutral explanation and no connection repair action', () => {
    render(<RunTimeline run={{ ...run, status: 'stopped', final_text: undefined }} state={{ ...state, events: {} }} onCancel={vi.fn()} onCheck={vi.fn()} />);
    expect(screen.getByText('本轮执行已停止，已完成的修改不会撤销。')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '检查连接' })).toBeNull();
});

test('queued turns remain visible with an accepted status before dispatch and after reload', () => {
    eventsAPI.mockResolvedValue([]);
    const queued: Run = { id: 'q', user_message_id: 'qu', status: 'queued', persisted_through_seq: 0 };
    const messages: Snapshot['messages'] = [...state.messages, { id: 'qu', role: 'user', content: '排队问题', run_id: 'q' }];
    const snapshot = { ...state, messages, runs: [run, queued] };
    const view = render(<ConversationTurns state={snapshot} onCancel={vi.fn()} />);
    expect(screen.getByText('排队问题')).toBeTruthy();
    expect(screen.getByText('已发送，等待启动')).toBeTruthy();
    expect(screen.queryByText('排队中')).toBeNull();
    expect(view.container.querySelectorAll('[data-message-nav]')).toHaveLength(2);
    view.unmount();
    const reloaded = render(<ConversationTurns state={{ ...snapshot, runs: [run, { ...queued, user_message_id: 'legacy-id' }] }} onCancel={vi.fn()} />);
    expect(screen.getByText('排队问题')).toBeTruthy();
    expect(screen.getByText('已发送，等待启动')).toBeTruthy();
    reloaded.rerender(<ConversationTurns state={{ ...snapshot, runs: [run, { ...queued, status: 'dispatched' }] }} onCancel={vi.fn()} />);
    expect(screen.getAllByText('排队问题')).toHaveLength(1);
    expect(reloaded.container.querySelectorAll('[data-message-nav]')).toHaveLength(2);
    expect(reloaded.container.querySelector('[data-reading-anchor="qu"]')?.textContent).toContain('准备执行');
});


test('turn navigation previews the question and jumps to its start while reading the reply', () => {
    eventsAPI.mockResolvedValue([]);
    const scrollRef = createRef<HTMLDivElement>();
    const streamRef = createRef<HTMLDivElement>();
    const navigate = vi.fn();
    const snapshot: Snapshot = { ...state, messages: [...state.messages, { id: 'u2', role: 'user', content: '第二轮问题' }], runs: [run, { id: 'r2', user_message_id: 'u2', status: 'running', persisted_through_seq: 0 }] };
    const content = (ready: boolean) => <div ref={scrollRef}><div ref={streamRef}><ConversationTurns state={snapshot} onCancel={vi.fn()} /></div><ConversationMessageRail scrollRef={scrollRef} streamRef={streamRef} ready={ready} onNavigate={navigate} /></div>;
    const view = render(content(false));
    Object.defineProperties(scrollRef.current!, { clientHeight: { value: 400 }, scrollHeight: { value: 2400 }, scrollTop: { value: 600, writable: true } });
    scrollRef.current!.getBoundingClientRect = () => ({ top: 0, bottom: 400, height: 400 } as DOMRect);
    const first = view.container.querySelector<HTMLElement>('[data-reading-anchor="u"]')!;
    const second = view.container.querySelector<HTMLElement>('[data-reading-anchor="u2"]')!;
    first.getBoundingClientRect = () => ({ top: -600, bottom: 400, height: 1000 } as DOMRect);
    second.getBoundingClientRect = () => ({ top: 400, bottom: 1800, height: 1400 } as DOMRect);
    view.rerender(content(true));
    const button = screen.getByRole('button', { name: '跳转到第 1 轮对话：检查项目' });
    expect(view.container.querySelectorAll('.cli-message-rail button')).toHaveLength(2);
    expect(button.getAttribute('aria-current')).toBe('location');
    fireEvent.pointerEnter(button);
    expect(screen.getByRole('tooltip').textContent).toContain('检查项目');
    expect(screen.getByRole('tooltip').textContent).not.toContain('最终回答');
    fireEvent.click(button);
    expect(navigate).toHaveBeenCalledWith('u');
    fireEvent.click(screen.getByRole('button', { name: '用时 2 分钟 35 秒' }));
    expect(view.container.querySelectorAll('.cli-message-rail button')).toHaveLength(2);
});


test('authentication failure shows one plain notice without raw error output', () => {
    const error = 'Failed to authenticate: OAuth session expired and could not be refreshed';
    render(<RunTimeline run={{ ...run, provider: 'claude', status: 'failed', status_reason_code: 'provider_authentication_required', final_text: error }} state={{ ...state, events: { r: [event(1, 'text.delta', { content: error })] } }} onCancel={vi.fn()} />);
    expect(screen.getByText(/Claude Code 未登录/).tagName).toBe('STRONG');
    expect(screen.queryByText(error)).toBeNull();
    expect(screen.queryByRole('button', { name: '检查连接' })).toBeNull();
    expect(screen.queryByRole('button', { name: '技术详情' })).toBeNull();
});


test('Cursor login_required shows login guidance without empty process note', async () => {
    eventsAPI.mockResolvedValue([]);
    render(<RunTimeline run={{ ...run, provider: 'cursor', status: 'failed', final_text: undefined, status_reason_code: 'provider_failed', status_reason_message: 'Cursor 在恢复会话阶段失败（退出码 143）：Cursor environment check: login_required。请在本机检查 Cursor CLI 状态后重试。' }} state={{ ...state, events: {} }} onCancel={vi.fn()} />);
    expect(screen.getByText(/Cursor 未登录/).tagName).toBe('STRONG');
    expect(screen.getByText(/cursor-agent login/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /登录状态异常/ }));
    await waitFor(() => expect(eventsAPI).toHaveBeenCalled());
    expect(screen.queryByText(/未提供可读过程记录/)).toBeNull();
    expect(screen.queryByText(/本轮未能完成/)).toBeNull();
});

test.each(['codex', 'cursor', 'claude'].flatMap((provider) => [
    ['API Error: 429 insufficient_quota', '可用额度已耗尽'],
    ['credit balance is too low', '账户余额或点数不足'],
    ['API Error: 429 Too Many Requests', '请求触发限流'],
    ['model_not_found', '当前模型不存在'],
].map(([error, expected]) => ({ provider, error, expected }))))('$provider hides duplicate $error diagnostics', ({ provider, error, expected }) => {
    render(<RunTimeline run={{ ...run, provider, status: 'failed', status_reason_message: error, final_text: error }} state={{ ...state, events: { r: [event(1, 'text.delta', { content: error })] } }} onCancel={vi.fn()} />);
    expect(screen.getByText((text) => text.includes(expected)).tagName).toBe('STRONG');
    expect(screen.queryByText(error)).toBeNull();
    expect(screen.queryByText(/已生成的内容保留/)).toBeNull();
});

test('failed run preserves useful output that discusses limits', () => {
    const answer = 'I updated the rate limit configuration and added tests.';
    render(<RunTimeline run={{ ...run, provider: 'codex', status: 'failed', status_reason_message: '429 Too Many Requests', final_text: answer }} state={state} onCancel={vi.fn()} />);
    expect(screen.getByText(answer)).toBeTruthy();
    expect(screen.queryByText(/已生成的内容保留/)).toBeNull();
});

test('workflow reply hides protocol, opens document links and copies only visible reply without changing source', async () => {
    const { ReplyPresentationContext } = await import('./RunTimeline');
    const { workflowReply } = await import('../requirement-workflow/replyPresentation');
    const payload = JSON.stringify({ schemaVersion: 1, instanceId: 'i', stepId: 's', outputs: [] });
    const raw = '已生成 [方案](docs/plan.md)。\n\n```workflow-result\n' + payload + '\n```';
    const open = vi.fn(); copy.mockResolvedValue(true); eventsAPI.mockResolvedValue([]);
    const current = { ...run, workspace_ref: 'workspace', final_text: raw };
    const { container } = render(<ReplyPresentationContext.Provider value={workflowReply}><RunTimeline run={current} state={{ ...state, events: {} }} onOpenFile={open} onCancel={vi.fn()} /></ReplyPresentationContext.Provider>);
    expect(container.textContent).not.toContain('instanceId');
    fireEvent.click(screen.getByRole('button', { name: '方案' }));
    expect(open).toHaveBeenCalledWith('docs/plan.md', 'r', 'workspace');
    fireEvent.click(screen.getByRole('button', { name: '复制回复' }));
    await waitFor(() => expect(copy).toHaveBeenCalledWith('已生成 [方案](docs/plan.md)。'));
    expect(current.final_text).toBe(raw);
});

test('ordinary CLI replies retain JSON while workflow synthetic title links are clickable', async () => {
    const { ReplyPresentationContext } = await import('./RunTimeline');
    eventsAPI.mockResolvedValue([]);
    const { rerender, container } = render(<RunTimeline run={{ ...run, final_text: '{"instanceId":"shown"}' }} state={{ ...state, events: {} }} onCancel={vi.fn()} />);
    expect(container.textContent).toContain('instanceId');
    const open = vi.fn();
    rerender(<ReplyPresentationContext.Provider value={() => '[方案](workflow-document:m)'}><RunTimeline run={run} state={{ ...state, events: {} }} onOpenFile={open} onCancel={vi.fn()} /></ReplyPresentationContext.Provider>);
    fireEvent.click(screen.getByRole('button', { name: '方案' }));
    expect(open).toHaveBeenCalledWith('workflow-document:m', 'r', undefined);
});

test('FORM protocol-only reply displays and copies guidance while retaining the original result', async () => {
    const { ReplyPresentationContext } = await import('./RunTimeline');
    const { workflowReply } = await import('../requirement-workflow/replyPresentation');
    const raw = '```workflow-result\n' + JSON.stringify({ schemaVersion: 1, instanceId: 'i', stepId: 's', outputs: [{ type: 'FORM', suggestions: { priority: { value: 'P2', reason: '建议保留' } } }] }) + '\n```';
    eventsAPI.mockResolvedValue([]); copy.mockResolvedValue(true);
    const current = { ...run, final_text: raw };
    const { container } = render(<ReplyPresentationContext.Provider value={workflowReply}><RunTimeline run={current} state={{ ...state, events: {} }} onCancel={vi.fn()} /></ReplyPresentationContext.Provider>);
    expect(screen.getByText('请在右侧查看 AI 建议，按需采纳后确认。')).toBeTruthy();
    expect(container.textContent).not.toContain('instanceId');
    expect(container.textContent).not.toContain('workflow-result');
    fireEvent.click(screen.getByRole('button', { name: '复制回复' }));
    await waitFor(() => expect(copy).toHaveBeenCalledWith('请在右侧查看 AI 建议，按需采纳后确认。'));
    expect(current.final_text).toBe(raw);
});

test('capacity wait remains pending and dedicated result chunks are not shown twice', () => {
    const waiting = { id: 'r', status: 'dispatched', persisted_through_seq: 0, status_reason_code: 'no_capacity', status_reason_message: '本机执行容量暂满，等待自动重试' };
    render(<RunTimeline run={waiting} state={{ messages: [], text: '', busy: true, status: '', runs: [waiting], events: {} }} onCancel={vi.fn()} />);
    expect(screen.getByText('等待本机容量')).toBeTruthy();
    expect(screen.queryByText('执行失败')).toBeNull();
    expect(timelineSteps([event(1, 'result.chunk', { content: '完整答案', index: 0, sha256: 'digest' })], '完整答案')).toEqual([]);
});

test('progress respects active parallel tools and approvals until each is resolved', async () => {
    const { runProgress } = await import('./runProgress');
    const parallel = [event(1, 'tool_use.started', { call_id: 'a' }), event(2, 'tool_use.started', { call_id: 'b' }), event(3, 'tool_result.completed', { call_id: 'a' })];
    expect(runProgress(parallel).label).toBe('正在执行工具');
    const waiting = [...parallel, event(4, 'approval.requested', { approval_id: 'approve' })];
    expect(runProgress(waiting).label).toBe('等待你批准');
    expect(runProgress([...waiting, event(5, 'approval.resolved', { approval_id: 'approve' }), event(6, 'tool_result.completed', { call_id: 'b' })]).label).toBe('等待模型回复');
    expect(runProgress([event(1, 'adapter.unknown_event', {})]).retrying).toBe(false);
});


test('a final short history page does not offer an empty next page after remount', async () => {
    const memory = createTimelineMemory();
    eventsAPI.mockResolvedValueOnce(fixture).mockResolvedValue([]);
    const view = () => <TimelineMemoryProvider value={memory}><RunTimeline run={run} state={{ ...state, events: {} }} onCancel={vi.fn()} /></TimelineMemoryProvider>;
    const first = render(view());
    fireEvent.click(screen.getByRole('button', { name: '用时 2 分钟 35 秒' }));
    await screen.findByText('我先检查文件。');
    expect(screen.queryByRole('button', { name: '查看更多执行过程' })).toBeNull();
    first.unmount();
    render(view());
    expect(screen.queryByRole('button', { name: '查看更多执行过程' })).toBeNull();
    expect(eventsAPI).toHaveBeenCalledTimes(2);
});


test('short byte-limited history pages do not discard later readable events', async () => {
    eventsAPI.mockResolvedValueOnce([event(1, 'thinking.delta', { content: '第一段' })])
        .mockResolvedValueOnce([event(2, 'text.delta', { content: '后续进度' })])
        .mockResolvedValue([]);
    render(<RunTimeline run={run} state={{ ...state, events: {} }} onCancel={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: '用时 2 分钟 35 秒' }));
    await screen.findByText('后续进度');
    expect(screen.getByText('第一段')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '查看更多执行过程' })).toBeNull();
    expect(eventsAPI).toHaveBeenCalledWith('r', 2);
});


test('a full last page probes the end instead of showing an empty load-more button', async () => {
    eventsAPI.mockResolvedValueOnce(Array.from({ length: 500 }, (_, i) => event(i + 1, 'thinking.delta', { content: '进度' }))).mockResolvedValue([]);
    render(<RunTimeline run={{ ...run, persisted_through_seq: 501 }} state={{ ...state, events: {} }} onCancel={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: '用时 2 分钟 35 秒' }));
    await waitFor(() => expect(eventsAPI).toHaveBeenCalledWith('r', 500));
    await waitFor(() => expect(screen.queryByText('加载过程记录')).toBeNull());
    expect(screen.queryByRole('button', { name: '查看更多执行过程' })).toBeNull();
});

test('reply footer appears only after the matching completed answer and updates in place', () => {
    const view = (runId: string, content: string | null, currentRun = run) => <ReplyFooterContext.Provider value={{ runId, content: content && <p role="alert">{content}</p> }}><RunTimeline run={currentRun} state={state} onCancel={vi.fn()} loadRunEvents={async () => []} /></ReplyFooterContext.Provider>;
    const { rerender } = render(view('r', '登记失败'));
    const notice = screen.getByRole('alert');
    expect(screen.getByText('最终回答').compareDocumentPosition(notice) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    rerender(view('r', '正在修复'));
    expect(screen.queryByText('登记失败')).toBeNull();
    expect(screen.getAllByRole('alert')).toHaveLength(1);
    rerender(view('other', '别的执行'));
    expect(screen.queryByRole('alert')).toBeNull();
    rerender(view('r', '尚未结束', { ...run, status: 'running' }));
    expect(screen.queryByRole('alert')).toBeNull();
    rerender(view('r', null));
    expect(screen.queryByRole('alert')).toBeNull();
});

test('unpaired assistant history renders the footer only for its own run', () => {
    render(<ReplyFooterContext.Provider value={{ runId: 'r', content: <p>历史登记提示</p> }}><ConversationTurns state={{ ...state, runs: [], messages: [{ id: 'a', role: 'assistant', run_id: 'r', content: '历史回复' }, { id: 'b', role: 'assistant', run_id: 'other', content: '其他回复' }] }} onCancel={vi.fn()} /></ReplyFooterContext.Provider>);
    expect(screen.getAllByText('历史登记提示')).toHaveLength(1);
    expect(screen.getByText('历史回复').compareDocumentPosition(screen.getByText('历史登记提示')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

 test('only the final conversation message keeps actions visible as new turns arrive', async () => {
    eventsAPI.mockResolvedValue([]);
    const view = render(<ConversationTurns state={state} onCancel={vi.fn()} />);
    const persistent = () => view.container.querySelectorAll('.cli-message-actions[data-always-visible]');
    expect(persistent()).toHaveLength(1);
    expect(persistent()[0].querySelector('[aria-label="复制回复"]')).toBeTruthy();
    const next = { ...state, messages: [...state.messages, { id: 'next-user', role: 'user' as const, content: '继续' }] };
    view.rerender(<ConversationTurns state={next} onCancel={vi.fn()} />);
    expect(persistent()).toHaveLength(1);
    expect(persistent()[0].querySelector('[aria-label="复制消息"]')).toBeTruthy();
    const replied = { ...next, messages: [...next.messages, { id: 'legacy-last', role: 'assistant' as const, content: '后续回复' }] };
    view.rerender(<ConversationTurns state={replied} onCancel={vi.fn()} />);
    expect(persistent()).toHaveLength(1);
    expect(persistent()[0].querySelector('[aria-label="复制回复"]')).toBeTruthy();
    await waitFor(() => expect(screen.queryByText('加载过程记录')).toBeNull());
});

test('Cursor session rebuild is a process notice, preserving the final answer boundary', () => {
    const steps = timelineSteps([
        event(1, 'provider_session.rebuilding', { provider: 'cursor', history_restored: false, error_message: 'Session missing not found' }),
        event(2, 'text.delta', { content: '最终回答' }),
    ], '最终回答');
    expect(steps).toHaveLength(1);
    expect(steps[0].kind).toBe('notice');
    expect(steps[0].content).toContain('不继承原生历史上下文');
    expect(steps[0].content).not.toContain('Session missing');
});
