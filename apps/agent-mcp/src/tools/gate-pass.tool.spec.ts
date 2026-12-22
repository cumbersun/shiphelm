import { describe, expect, it, vi } from 'vitest';
import { GatePassTool } from './gate-pass.tool';

const ARGS = {
    requirement_id: 'req-1',
    node_id: 'node-1',
    decision: 'pass' as const,
};

type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };

describe('GatePassTool', () => {
    it('delegates a gate pass through the confirmed write executor', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const tool = new GatePassTool(executor as never);

        const result = await tool.handle(ARGS);

        expect(executor.execute).toHaveBeenCalledWith({
            tool: 'codrive.gate.pass',
            target: { type: 'node', id: 'node-1' },
            arguments: ARGS,
            method: 'POST',
            path: '/api/agent/requirements/req-1/gates/node-1:pass',
        });
        expect(result).toBe(toolResult);
    });

    // T55.1：allowed_keys 全量补齐——报错自带当层合法键，模型不用瞎猜重试。
    it('reports allowed_keys when an unknown field is passed', async () => {
        const executor = { execute: vi.fn() };
        const tool = new GatePassTool(executor as never);

        const result = await tool.handle({ ...ARGS, force: true });

        expect(result.isError).toBe(true);
        const issue = (result.structuredContent as Envelope).error.details
            .find((item) => item.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(['requirement_id', 'node_id', 'decision', 'note']);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T59：Layer 2 真实对话实测复现——用户说"打回去/不通过"时，模型会绕过"本工具不支持"
    // 直接改用 requirement.save 的 status=terminated 顶替。补一条守卫测试防止以后改描述
    // 时把这句反向护栏删掉。
    it('warns in its description that it has no reject capability and must not be substituted with another write', () => {
        const tool = new GatePassTool({ execute: vi.fn() } as never);

        expect(tool.description).toContain('没有驳回');
        expect(tool.description).toContain('不得改用');
    });
});
