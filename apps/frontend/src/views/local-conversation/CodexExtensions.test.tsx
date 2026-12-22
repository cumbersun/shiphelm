import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { CursorInteractionCard } from './CursorExtensions';
import { CodexExtensionRecord } from './CodexExtensions';
import { runProgress } from './runProgress';
import { timelineSteps } from './RunTimeline';
import type { RunEvent } from './session';
afterEach(cleanup);
function mount(child: React.ReactNode) {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {} }));
    return render(<ThemeProvider>{child}</ThemeProvider>);
}
test('Codex descriptions, other answers and secrets use structured responses', () => {
    const respond = vi.fn();
    mount(<CursorInteractionCard id="nonce" kind="codex/request_user_input" busy={false} onRespond={respond} details={{ questions: [
        { id: 'q', prompt: '环境', allowText: true, options: [{ id: '0', label: '测试', description: '运行回归检查' }] },
        { id: 'secret', prompt: '凭据', allowText: true, isSecret: true, options: [] },
    ] }} />);
    const submit = screen.getByRole('button', { name: '提交回答' });
    expect(submit.hasAttribute('disabled')).toBe(true);
    expect(screen.getByText('运行回归检查')).toBeTruthy();
    fireEvent.click(screen.getByRole('radio', { name: '测试' }));
    fireEvent.change(screen.getByLabelText('环境：填写回答'), { target: { value: '预发' } });
    expect((screen.getByRole('radio', { name: '测试' }) as HTMLInputElement).checked).toBe(false);
    const secret = screen.getByLabelText('凭据：填写回答');
    expect(secret.getAttribute('type')).toBe('password');
    fireEvent.change(secret, { target: { value: 'private' } });
    fireEvent.click(submit);
    expect(respond).toHaveBeenCalledWith({ outcome: 'answered', answers: [{ questionId: 'q', text: '预发' }, { questionId: 'secret', text: 'private' }] });
});
const event = (seq: number, details: Record<string, unknown>): RunEvent => ({ run_id: 'run', seq, name: 'codex.extension', data: { method: 'codex/plan_text', details } });
test('final plan replaces deltas and never grants execution permission', () => {
    const steps = timelineSteps([event(1, { itemId: 'p', delta: 'Draft ' }), event(2, { itemId: 'p', delta: 'plan' }), event(3, { itemId: 'p', plan: '最终方案', completed: true }), event(4, { itemId: 'p', delta: 'late' })], '');
    expect(steps).toHaveLength(1);
    expect(steps[0].extension?.details.plan).toBe('最终方案');
    mount(<CodexExtensionRecord extension={steps[0].extension!} runID="run" />);
    expect(screen.getByText('最终方案')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '批准计划' })).toBeNull();
});
test('subagent output and image preview retain run scope', () => {
    const open = vi.fn();
    mount(<><CodexExtensionRecord runID="run" extension={{ method: 'codex/task', details: { tool: 'spawnAgent', status: 'completed', receiverThreadIds: ['child'], agentsStates: { child: { status: 'completed', message: '检查完成' } } } }} /><CodexExtensionRecord runID="run" onOpenFile={open} extension={{ method: 'codex/generate_image', details: { status: 'completed', completed: true, savedPath: '/workspace/image.png' } }} /></>);
    expect(screen.getByText('检查完成')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '查看图片：/workspace/image.png' }));
    expect(open).toHaveBeenCalledWith('/workspace/image.png', 'run', undefined, false, true);
});

test('nonblocking input does not mark a running Codex turn as waiting', () => {
    const requested: RunEvent = { run_id: 'run', seq: 1, name: 'interaction.requested', data: { interaction_id: 'i', kind: 'codex/request_user_input', details: { isBlocking: false } } };
    expect(runProgress([requested]).label).not.toBe('等待你回答');
    expect(runProgress([{ ...requested, data: { ...requested.data, details: { isBlocking: true } } }]).label).toBe('等待你回答');
});
