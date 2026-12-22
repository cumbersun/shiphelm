import { describe, expect, it, vi } from 'vitest';
import { DeleteWorkItemTool } from './delete-work-item.tool';

describe('DeleteWorkItemTool', () => {
    it('delegates a work-item-targeted DELETE through the confirmed write executor', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const tool = new DeleteWorkItemTool(executor as never);
        const argumentsPayload = { work_item_id: 'work/item-1' };

        const result = await tool.handle(argumentsPayload);

        expect(executor.execute).toHaveBeenCalledWith({
            tool: 'codrive.work_item.delete',
            target: { type: 'work_item', id: 'work/item-1' },
            arguments: argumentsPayload,
            method: 'DELETE',
            path: '/api/agent/work-items/work%2Fitem-1',
        });
        expect(result).toBe(toolResult);
    });

    it.each([
        ['missing id', {}],
        ['unknown field', { work_item_id: 'work-1', force: true }],
        ['camelCase', { workItemId: 'work-1' }],
    ])('rejects %s before calling backend', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new DeleteWorkItemTool(executor as never).handle(input);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('delegates empty-id validation to backend', async () => {
        const toolResult = { content: [] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };

        const result = await new DeleteWorkItemTool(executor as never).handle({ work_item_id: '   ' });

        expect(result).toBe(toolResult);
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    // T55.1：allowed_keys 全量补齐——报错自带当层合法键，模型不用瞎猜重试。
    it('reports allowed_keys when an unknown field is passed', async () => {
        const executor = { execute: vi.fn() };

        const result = await new DeleteWorkItemTool(executor as never).handle({ work_item_id: 'work-1', force: true });

        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const issue = (result.structuredContent as Envelope).error.details
            .find((item) => item.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(['work_item_id']);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T56-P1-3：删除类操作是所有写工具里最需要不可逆警示的，但之前的描述只字未提——
    // 补一条守卫测试防止以后改描述时又把这句删掉。
    it('warns in its description that deletion is irreversible', () => {
        const tool = new DeleteWorkItemTool({ execute: vi.fn() } as never);

        expect(tool.description).toContain('不可逆');
    });
});
