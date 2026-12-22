import { describe, expect, it, vi } from 'vitest';
import { BusinessListTool, SpaceListTool, TemplateListTool } from './reference-list.tools';

describe('reference list tools', () => {
    it('lists published templates through the dedicated Agent endpoint', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 1, templates: [{
            id: 'template-1', template_key: 'standard', name: '标准研发', version: 2, is_default: true,
        }] }) };
        const tool = new TemplateListTool(api as never);

        const result = await tool.handle({
            keyword: ' 标准 ', template_id: ' template-1 ', space_id: ' space-1 ',
        });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/templates:search', {
            keyword: ' 标准 ', template_id: ' template-1 ', space_id: ' space-1 ',
        });
        expect(JSON.parse(result.content[0].text)).toMatchObject({
            ok: true, result: { total: 1, templates: [{ id: 'template-1' }] },
        });
    });

    it('lists visible spaces through the dedicated Agent endpoint', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            total: 1, spaces: [{ id: 'space-1', name: '研发空间', status: 'ACTIVE' }],
        }) };
        const tool = new SpaceListTool(api as never);

        await tool.handle({ keyword: ' 研发 ', space_id: ' space-1 ', status: 'ACTIVE' });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/spaces:search', {
            keyword: ' 研发 ', space_id: ' space-1 ', status: 'ACTIVE',
        });
    });

    it('lists visible businesses through the dedicated Agent endpoint', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            total: 1,
            businesses: [{
                id: 'business-1', name: '平台业务线', status: 'ACTIVE',
                space: { id: 'space-1', name: '研发空间' }, parent_business_id: null,
            }],
        }) };
        const tool = new BusinessListTool(api as never);

        await tool.handle({
            keyword: ' 平台 ', business_id: ' business-1 ', space_id: ' space-1 ',
            parent_business_id: ' parent-1 ', status: 'ACTIVE',
        });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/businesses:search', {
            keyword: ' 平台 ', business_id: ' business-1 ', space_id: ' space-1 ',
            parent_business_id: ' parent-1 ', status: 'ACTIVE',
        });
    });

    it('allows empty filters, rejects unknown fields, and delegates filter values', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, spaces: [] }) };
        const tool = new SpaceListTool(api as never);

        await tool.handle({});
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/spaces:search', {});
        api.request.mockClear();

        const unknown = await tool.handle({ page: 1 });
        expect(JSON.parse(unknown.content[0].text)).toMatchObject({
            ok: false, error: { code: 'VALIDATION_FAILED' },
        });
        expect(api.request).not.toHaveBeenCalled();

        for (const input of [
            { keyword: ' ' },
            { keyword: '空'.repeat(201) },
            { space_id: 's'.repeat(129) },
            { status: 'DELETED' },
        ]) {
            const result = await tool.handle(input);
            expect(result.isError).toBeUndefined();
        }
        expect(api.request).toHaveBeenCalledTimes(4);
    });
});
