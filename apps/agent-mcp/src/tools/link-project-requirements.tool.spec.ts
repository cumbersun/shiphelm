import { describe, expect, it, vi } from 'vitest';
import { LinkProjectRequirementsTool } from './link-project-requirements.tool';

describe('LinkProjectRequirementsTool', () => {
    it('sends one Agent write request for the whole requirement batch', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const tool = new LinkProjectRequirementsTool(executor as never);

        const result = await tool.handle({
            project_id: 'project/1',
            requirement_ids: ['req/1', 'req-2'],
            requirement_versions: {
                'req/1': '2026-07-28T01:02:03.123Z',
                'req-2': '2026-07-28T01:02:04.456Z',
            },
        });

        expect(executor.execute).toHaveBeenCalledWith({
            tool: 'codrive.project.requirements.link',
            target: { type: 'project', id: 'project/1' },
            arguments: {
                project_id: 'project/1',
                requirement_ids: ['req/1', 'req-2'],
                requirement_versions: {
                    'req/1': '2026-07-28T01:02:03.123Z',
                    'req-2': '2026-07-28T01:02:04.456Z',
                },
            },
            method: 'POST',
            path: '/api/agent/projects/project%2F1/requirements:link',
        });
        expect(result).toBe(toolResult);
    });

    it.each([
        { project_id: 1, requirement_ids: ['req-1'] },
        { project_id: 'project-1', requirement_ids: 'req-1' },
        { project_id: 'project-1', requirement_ids: [1] },
        { project_id: 'project-1', requirement_ids: ['req-1'], patch: {} },
    ])('rejects structurally invalid input before backend execution', async (args) => {
        const executor = { execute: vi.fn() };
        const result = await new LinkProjectRequirementsTool(executor as never).handle(args);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it.each([
        { project_id: '', requirement_ids: ['req-1'] },
        { project_id: 'project-1', requirement_ids: [] },
        { project_id: 'project-1', requirement_ids: ['req-1', 'req-1'] },
        { project_id: 'project-1', requirement_ids: [' '] },
        { project_id: 'project-1', requirement_ids: Array.from({ length: 51 }, (_, index) => `req-${index}`) },
    ])('delegates business validation to the Agent backend', async (args) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await new LinkProjectRequirementsTool(executor as never).handle(args);

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({ arguments: args }));
    });

    // T55.1：allowed_keys 全量补齐——报错自带当层合法键，模型不用瞎猜重试。
    it('reports allowed_keys when an unknown field is passed', async () => {
        const executor = { execute: vi.fn() };

        const result = await new LinkProjectRequirementsTool(executor as never)
            .handle({ project_id: 'project-1', requirement_ids: ['req-1'], patch: {} });

        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const issue = (result.structuredContent as Envelope).error.details
            .find((item) => item.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(['project_id', 'requirement_ids', 'requirement_versions']);
        expect(executor.execute).not.toHaveBeenCalled();
    });
});
