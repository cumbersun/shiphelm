import { describe, expect, it, vi } from 'vitest';
import { RemindBugTool } from './remind-bug.tool';

describe('RemindBugTool', () => {
    it('delegates one Bug reminder through the confirmed write executor', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const tool = new RemindBugTool(executor as never);
        const argumentsPayload = { bug_id: 'bug/1', note: '请尽快处理' };

        const result = await tool.handle(argumentsPayload);

        expect(executor.execute).toHaveBeenCalledWith({
            tool: 'codrive.bug.remind',
            target: { type: 'bug', id: 'bug/1' },
            arguments: argumentsPayload,
            method: 'POST',
            path: '/api/agent/bugs/bug%2F1/remind',
        });
        expect(result).toBe(toolResult);
    });

    it.each([
        ['missing Bug', { note: '请处理' }],
        ['blank Bug', { bug_id: '   ' }],
        ['custom recipients', { bug_id: 'bug-1', recipient_user_ids: ['user-1'] }],
    ])('rejects %s before calling backend', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new RemindBugTool(executor as never).handle(input);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T55.1：allowed_keys 全量补齐——报错自带当层合法键，模型不用瞎猜重试。
    it('reports allowed_keys when an unknown field is passed', async () => {
        const executor = { execute: vi.fn() };

        const result = await new RemindBugTool(executor as never).handle({ bug_id: 'bug-1', recipient_user_ids: ['user-1'] });

        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const issue = (result.structuredContent as Envelope).error.details
            .find((item) => item.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(['bug_id', 'note']);
    });
});
