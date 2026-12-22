import { describe, expect, it, vi } from 'vitest';
import { IterationListTool, RequirementArtifactsTool } from './reference-extra.tools';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

describe('IterationListTool', () => {
    it('is registered as a read-only tool', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.iteration.list');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain('codrive.iteration.list');
    });

    it('lists iterations and forwards filters', async () => {
        const api = { request: vi.fn().mockResolvedValue(iterations()) };

        const response = await new IterationListTool(api as never)
            .handle({ year: 2026, iteration_type: 'biweek' });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/iterations:search', {
            year: 2026, iteration_type: 'biweek',
        });
        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text).result.iterations[0].name).toBe('2026-S1');
        expect(JSON.parse(response.content[0].text).result.iterations[0].phases[0].is_manual).toBe(false);
    });

    it('works with no filter at all', async () => {
        const api = { request: vi.fn().mockResolvedValue(iterations()) };
        const response = await new IterationListTool(api as never).handle({});
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/iterations:search', {});
        expect(response.isError).toBeUndefined();
    });

    // 枚举取自 internal/iteration.NormalizeType（week / biweek）。起初我照想象写了
    // normal/hotfix，实测传 normal 会换来后端 PLATFORM_5XX——这条钉住真实取值。
    it('rejects iteration types the platform does not have', async () => {
        for (const bad of ['weekly', 'normal', 'hotfix']) {
            const api = { request: vi.fn() };
            const response = await new IterationListTool(api as never).handle({ iteration_type: bad });
            expect(response.isError, bad).toBe(true);
            expect(api.request).not.toHaveBeenCalled();
        }
    });

    it('accepts both real iteration types', async () => {
        for (const good of ['week', 'biweek']) {
            const api = { request: vi.fn().mockResolvedValue(iterations()) };
            const response = await new IterationListTool(api as never).handle({ iteration_type: good });
            expect(response.isError, good).toBeUndefined();
        }
    });

    it('tells the model to resolve iteration ids here rather than guess', () => {
        expect(new IterationListTool({} as never).description).toContain('不要猜');
    });
});

describe('RequirementArtifactsTool', () => {
    it('is registered as a read-only tool', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.requirement.artifacts');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain('codrive.requirement.artifacts');
    });

    it('lists artifacts by requirement number', async () => {
        const api = { request: vi.fn().mockResolvedValue(artifacts()) };

        const response = await new RequirementArtifactsTool(api as never)
            .handle({ requirement_id: 'REQ-2065' });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/requirement-artifacts:search', {
            requirement_id: 'REQ-2065',
        });
        expect(response.isError).toBeUndefined();
        const parsed = JSON.parse(response.content[0].text);
        expect(parsed.result.artifacts[0].name).toBe('方案稿');
    });

    // 产物正文可能很大，列表带正文会撑爆响应预算，所以后端投影里就没有 body 字段
    // （AgentRequirementArtifact，Go 侧类型保证）。
    // 注意 MCP 这层**不做字段剥离**：toBackendReadToolResult 校验通过后返回的是后端原始值，
    // schema 只当契约校验用。所以"不下发正文"这件事只能由后端投影负责，
    // 这里断言的是正常响应里确实没有正文，而不是 MCP 会把它过滤掉。
    it('surfaces no artifact body in a normal response', async () => {
        const api = { request: vi.fn().mockResolvedValue(artifacts()) };

        const response = await new RequirementArtifactsTool(api as never).handle({ requirement_id: 'REQ-2065' });

        const parsed = JSON.parse(response.content[0].text);
        expect(parsed.ok).toBe(true);
        expect(parsed.result.artifacts[0]).not.toHaveProperty('body');
        expect(Object.keys(parsed.result.artifacts[0])).toContain('size_bytes');
    });

    it('rejects unknown top-level fields', async () => {
        const api = { request: vi.fn() };
        const response = await new RequirementArtifactsTool(api as never)
            .handle({ requirement_id: 'REQ-2065', include_body: true });
        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('steers the model away from guessing via context.search', () => {
        const d = new RequirementArtifactsTool({} as never).description;
        expect(d).toContain('codrive.artifact.get');
        expect(d).toContain('撞运气');
    });
});

function iterations() {
    return {
        total: 1,
        iterations: [{
            id: 'it-1', name: '2026-S1', display_name: '2026 第一迭代',
            year: 2026, sequence: 1, iteration_type: 'biweek',
            start_date: '2026-01-01', end_date: '2026-01-14',
            phases: [{ key: 'execution', start_date: '2026-01-01', end_date: '2026-01-14', is_manual: false }],
        }],
    };
}

function artifacts() {
    return {
        requirement_id: 'uuid-2065', total: 1,
        artifacts: [{
            id: 'a-1', name: '方案稿', file_name: 'plan.md',
            artifact_type: 'design', format: 'markdown', size_bytes: 1024,
            producer_name: 'Jory', created_at: '2026-09-02T00:00:00Z',
        }],
    };
}
