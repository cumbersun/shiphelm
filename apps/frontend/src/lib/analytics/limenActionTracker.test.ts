import { expect, it, vi } from 'vitest';
import type { Message } from '@langchain/langgraph-sdk';
import { createLimenActionTracker } from './limenActionTracker';
const tool = (id: string, status: 'success' | 'error' = 'success', content = '完成'): Message => ({
    id, type: 'tool', tool_call_id: id, status, content,
});
it('历史不补报，主动提交后每个工具只记录一次成败，结束后不扫描新历史', () => {
    const emit = vi.fn(); const tracker = createLimenActionTracker(emit);
    tracker.observe([tool('old')], false); expect(emit).not.toHaveBeenCalled();
    tracker.start([tool('old')]);
    const messages: Message[] = [tool('old'), { type: 'ai', content: '', tool_calls: [{ id: 'new', name: 'codrive.requirement.save', args: {} }] }, tool('new'), tool('failed', 'error')];
    tracker.observe(messages, true); tracker.observe(messages, false);
    expect(emit).toHaveBeenCalledTimes(2);
    expect(emit).toHaveBeenCalledWith(expect.objectContaining({ action_id: 'new', target: 'codrive.requirement.save', result: 'success' }));
    expect(emit).toHaveBeenCalledWith(expect.objectContaining({ action_id: 'failed', result: 'fail' }));
    tracker.observe([...messages, tool('history')], false); expect(emit).toHaveBeenCalledTimes(2);
    expect(JSON.stringify(emit.mock.calls)).not.toContain('完成');
});
it('待确认不当作结果，最终工具结果到达再记录', () => {
    const emit = vi.fn(); const tracker = createLimenActionTracker(emit); tracker.start([]);
    const pending = JSON.stringify({ error: { code: 'CONFIRM_REQUIRED', details: { confirm_token: 'secret', tool: 'codrive.requirement.save' } } });
    // 使用真实确认信封的最小字段，确认门禁判断由公共解析函数负责。
    tracker.observe([tool('new', 'error', pending)], true);
    expect(emit).not.toHaveBeenCalled();
    tracker.start([tool('new', 'error', pending)]);
    tracker.observe([tool('new')], true);
    tracker.observe([tool('new')], false);
    expect(emit).toHaveBeenLastCalledWith(expect.objectContaining({ result: 'success' }));
});
it('下一次主动发送开始时排除已有结果', () => {
    const emit = vi.fn(); const tracker = createLimenActionTracker(emit);
    tracker.start([]); tracker.observe([tool('first')], true); tracker.observe([tool('first')], false);
    tracker.start([tool('first')]); tracker.observe([tool('first'), tool('second')], true);
    expect(emit).toHaveBeenCalledTimes(2);
});

it('已有会话切换后不把另一会话历史算作执行结果', () => {
    const emit = vi.fn(); const tracker = createLimenActionTracker(emit);
    tracker.start([], 'thread-a'); tracker.observe([], true, 'thread-a');
    tracker.observe([tool('history-from-b')], false, 'thread-b');
    expect(emit).not.toHaveBeenCalled();
});
