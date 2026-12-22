import { describe, expect, it, vi } from 'vitest';
import { EntityResolveTool } from './entity-resolve.tool';

describe('EntityResolveTool', () => {
    it('uses the stable name and posts the exact snake_case request', async () => {
        const api = { request: vi.fn().mockResolvedValue({ resolution: 'not_found', candidates: [] }) };
        const tool = new EntityResolveTool(api as never);
        const input = {
            query: '开发',
            entity_types: ['node'] as const,
            requirement_id: 'req-1',
            project_id: 'project-1',
            space_id: 'space-1',
            limit: 10,
        };

        expect(tool.name).toBe('codrive.entity.resolve');
        await tool.handle(input);

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/entities:resolve', input);
    });

    it('strictly rejects unknown fields before calling the backend', async () => {
        const api = { request: vi.fn() };
        const tool = new EntityResolveTool(api as never);

        const response = await tool.handle({ query: '开发', entity_types: ['node'], guess: true });

        expect(api.request).not.toHaveBeenCalled();
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            error: { code: 'VALIDATION_FAILED' },
        });
    });

    it('delegates query length and duplicate entity-type rules to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ resolution: 'not_found', candidates: [] }) };
        const tool = new EntityResolveTool(api as never);

        expect((await tool.handle({ query: 'x'.repeat(201), entity_types: ['node'] })).isError).toBeUndefined();
        expect((await tool.handle({ query: '开发', entity_types: ['node', 'node'] })).isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledTimes(2);
    });

    it('delegates candidate limit rules to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ resolution: 'not_found', candidates: [] }) };
        const response = await new EntityResolveTool(api as never).handle({
            query: '开发', entity_types: ['node'], limit: 1,
        });

        expect(response.isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledOnce();
    });

    // 这条断言原先钉的是 "Requirements use title or stable internal ID only"——
    // 一句与后端不符的描述（requirements_model.buildWhere 一直支持 requirement_no）。
    // 描述把已有能力废掉，模型就不会拿 REQ-XXXX 来查，所以改成钉住编号可解析这个事实。
    it('documents that requirements and bugs resolve by their human-readable number', () => {
        const tool = new EntityResolveTool({} as never);

        expect(tool.inputSchema.query.description).toContain('REQ-XXXX number');
        expect(tool.inputSchema.query.description).toContain('BUG-XXXX number');
        expect(tool.inputSchema.query.description).not.toContain('stable internal ID only');
    });
});
