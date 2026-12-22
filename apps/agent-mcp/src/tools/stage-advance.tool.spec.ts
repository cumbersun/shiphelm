import { describe, expect, it, vi } from 'vitest';
import { StageAdvanceTool } from './stage-advance.tool';

const ARGS = {
    requirement_id: 'req-1',
    phase_code: 'DESIGN',
    node_id: 'node-1',
};

type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };

describe('StageAdvanceTool', () => {
    it('delegates a stage advance through the confirmed write executor', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const tool = new StageAdvanceTool(executor as never);

        const result = await tool.handle(ARGS);

        expect(executor.execute).toHaveBeenCalledWith({
            tool: 'codrive.stage.advance',
            target: { type: 'requirement', id: 'req-1' },
            arguments: ARGS,
            method: 'POST',
            path: '/api/agent/requirements/req-1/stages:advance',
        });
        expect(result).toBe(toolResult);
    });

    // T55.1：allowed_keys 全量补齐——报错自带当层合法键，模型不用瞎猜重试。
    it('reports allowed_keys when an unknown field is passed', async () => {
        const executor = { execute: vi.fn() };
        const tool = new StageAdvanceTool(executor as never);

        const result = await tool.handle({ ...ARGS, force: true });

        expect(result.isError).toBe(true);
        const issue = (result.structuredContent as Envelope).error.details
            .find((item) => item.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(['requirement_id', 'phase_code', 'node_id', 'completion_note']);
        expect(executor.execute).not.toHaveBeenCalled();
    });
});
