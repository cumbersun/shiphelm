import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { ApprovalPanel } from './Permissions';
import { CursorExtensionRecord } from './CursorExtensions';
import { timelineSteps } from './RunTimeline';
import { runProgress } from './runProgress';
import { cursorImagePreview } from './cursorImagePreview';
import type { RunEvent } from './session';
const api = vi.hoisted(() => ({ localGet: vi.fn(), localDocument: vi.fn() }));
vi.mock('./api', () => ({ ...api, conversationAPI: { events: vi.fn() } }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });
function mount(child: React.ReactNode) {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {} }));
    return render(<ThemeProvider>{child}</ThemeProvider>);
}
const questions = [
    { id: 'single', prompt: '选择环境', options: [{ id: 'test', label: '测试环境' }, { id: 'prod', label: '生产环境' }] },
    { id: 'multiple', prompt: '选择检查项', allowMultiple: true, options: [{ id: 'type', label: '类型检查' }, { id: 'build', label: '构建检查' }] },
];
const question = { id: 'nonce', run_id: 'run', kind: 'cursor/ask_question', details: { toolCallId: 'tool', title: '请确认执行范围', questions } };
const plan = { ...question, kind: 'cursor/create_plan', details: { toolCallId: 'tool', name: '实施方案', plan: '先验证，再实现。', todos: [{ id: 'a', content: '编写测试', status: 'pending' }] } };
test('questions require all answers, preserve single/multiple selections, submit once and retain input on failure', async () => {
    api.localGet.mockImplementation((_path: string, body?: unknown) => body ? Promise.reject(new Error('offline')) : Promise.resolve({ items: [question] }));
    mount(<ApprovalPanel runID="run" />);
    const submit = await screen.findByRole('button', { name: '提交回答' });
    expect(submit.hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('radio', { name: '测试环境' }));
    fireEvent.click(screen.getByRole('checkbox', { name: '类型检查' }));
    fireEvent.click(screen.getByRole('checkbox', { name: '构建检查' }));
    expect(submit.hasAttribute('disabled')).toBe(false);
    fireEvent.click(submit); fireEvent.click(submit);
    await screen.findByRole('alert');
    expect(api.localGet.mock.calls.filter(call => call[1])).toHaveLength(1);
    expect(api.localGet).toHaveBeenCalledWith('/approvals', { run_id: 'run', id: 'nonce', response: { outcome: 'answered', answers: [{ questionId: 'single', selectedOptionIds: ['test'] }, { questionId: 'multiple', selectedOptionIds: ['type', 'build'] }] } });
    expect((screen.getByRole('checkbox', { name: '类型检查' }) as HTMLInputElement).checked).toBe(true);
});
test.each([['跳过问题', 'skipped'], ['取消交互', 'cancelled']])('question %s sends explicit outcome', async (label, outcome) => {
    api.localGet.mockImplementation((_path: string, body?: unknown) => Promise.resolve(body ? {} : { items: [question] }));
    mount(<ApprovalPanel runID="run" />);
    fireEvent.click(await screen.findByRole('button', { name: label }));
    await waitFor(() => expect(api.localGet).toHaveBeenCalledWith('/approvals', { run_id: 'run', id: 'nonce', response: { outcome } }));
});
test.each([['批准计划', 'accepted'], ['拒绝计划', 'rejected'], ['取消交互', 'cancelled']])('plan %s remains separate from permission grants', async (label, outcome) => {
    api.localGet.mockImplementation((_path: string, body?: unknown) => Promise.resolve(body ? {} : { items: [plan] }));
    mount(<ApprovalPanel runID="run" />);
    await screen.findByText('编写测试', { exact: false });
    fireEvent.click(await screen.findByRole('button', { name: label }));
    await waitFor(() => expect(api.localGet).toHaveBeenCalledWith('/approvals', { run_id: 'run', id: 'nonce', response: { outcome } }));
});
const event = (seq: number, name: string, data: Record<string, unknown>): RunEvent => ({ run_id: 'run', seq, name, data });
test('todo replay merges by ID and replacement clears prior entries', () => {
    const update = (seq: number, merge: boolean, todos: unknown[]) => event(seq, 'cursor.extension', { method: 'cursor/update_todos', details: { merge, todos } });
    const steps = timelineSteps([update(1, false, [{ id: 'a', content: '读取', status: 'pending' }]), update(2, true, [{ id: 'a', content: '读取', status: 'completed' }, { id: 'b', content: '实现', status: 'in_progress' }]), update(3, false, [])], '');
    expect(steps[0].extension?.details.todos).toEqual([{ id: 'a', content: '读取', status: 'pending' }]);
    expect(steps[1].extension?.details.todos).toHaveLength(2);
    expect(steps[2].extension?.details.todos).toEqual([]);
});
test('history retains question answers and resolves waiting progress', () => {
    const requested = event(1, 'interaction.requested', { interaction_id: 'i', kind: question.kind, details: question.details });
    expect(runProgress([requested]).label).toBe('等待你回答');
    const resolved = event(2, 'interaction.resolved', { interaction_id: 'i', response: { outcome: 'answered', answers: [{ questionId: 'single', selectedOptionIds: ['test'] }] } });
    const step = timelineSteps([requested, resolved], '')[0];
    mount(<CursorExtensionRecord extension={step.extension!} settled runID="run" />);
    expect(screen.getByText('问题确认 · 已回答')).toBeTruthy();
    expect(screen.getByText('回答：测试环境')).toBeTruthy();
    expect(runProgress([requested, resolved]).label).not.toBe('等待你回答');
});
test('task and image records show useful information and image uses scoped file callback', () => {
    const open = vi.fn();
    mount(<><CursorExtensionRecord runID="run" settled extension={{ method: 'cursor/task', details: { description: '检查接口', prompt: '检查响应结构', durationMs: 1200 } }} /><CursorExtensionRecord runID="run" settled onOpenFile={open} extension={{ method: 'cursor/generate_image', details: { description: '架构图', filePath: '/workspace/diagram.png' } }} /></>);
    expect(screen.getByText('子任务：检查接口')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '查看图片：/workspace/diagram.png' }));
    expect(open).toHaveBeenCalledWith('/workspace/diagram.png', 'run', undefined, false, true);
});
test('image preview uses workspace-scoped bytes and rejects unsupported paths', async () => {
    api.localDocument.mockResolvedValue(new Blob(['image'], { type: 'application/octet-stream' }));
    expect(await cursorImagePreview('workspace-ref', 'diagram.png')).toMatch(/^data:image\/png;base64,/);
    expect(api.localDocument).toHaveBeenCalledWith('workspace-ref', 'diagram.png');
    await expect(cursorImagePreview('workspace-ref', 'unsafe.svg')).rejects.toThrow('此图片格式暂不支持预览');
});
