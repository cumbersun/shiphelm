import { describe, it, expect, vi } from 'vitest';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { createServer } from '../../src/server.js';
import { loadConfig, type Config } from '../../src/config.js';

const testConfig: Config = {
    backendUrl: 'http://localhost:9090',
    backendTimeoutMs: 5000,
    serverName: 'shiphelm-mcp',
    serverVersion: '0.1.0',
};

async function setupIntegration(config: Config = testConfig) {
    const server = createServer(config);
    const [serverTransport, clientTransport] = InMemoryTransport.createLinkedPair();
    const mcpClient = new Client({ name: 'integration-test', version: '0.0.0' });

    await Promise.all([
        server.connect(serverTransport),
        mcpClient.connect(clientTransport),
    ]);

    return mcpClient;
}

describe('MCP Server integration', () => {
    it('reports shiphelm-mcp server info on initialize', async () => {
        const mcpClient = await setupIntegration(loadConfig());

        expect(mcpClient.getServerVersion()).toEqual({
            name: 'shiphelm-mcp',
            version: '0.1.0',
        });
    });

    it('lists all platform tools including platform_get_skill', async () => {
        const mcpClient = await setupIntegration();
        const { tools } = await mcpClient.listTools();

        const names = tools.map((t) => t.name);
        expect(names).toContain('platform_get_task');
        expect(names).toContain('platform_update_task_status');
        expect(names).toContain('platform_submit_task_result');
        expect(names).toContain('platform_get_skill');
        expect(tools).toHaveLength(4);
    });

    it('platform_get_task returns isError when backend is unavailable', async () => {
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('ECONNREFUSED')));

        const mcpClient = await setupIntegration();

        const result = await mcpClient.callTool({
            name: 'platform_get_task',
            arguments: { taskId: 'task-1' },
        });
        expect(result.isError).toBe(true);
        expect((result.content[0] as { type: string; text: string }).text).toContain('unavailable');
    });

    it('platform_get_task returns compact task data from inner API envelope', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            json: () => Promise.resolve({
                code: 200,
                message: 'success',
                data: {
                    id: 'task-1',
                    work_item_id: 'wi-1',
                    requirement_title: 'Test Task',
                    requirement_description: 'Description',
                    skill_id: 'skill-1',
                    skill_ids: [],
                    skills: [],
                    skill_key: 'test-skill',
                    skill_name: 'Test Skill',
                    skill_display_name: 'Test Skill',
                    prompt_template: '',
                    expected_output: '',
                    status: 'pending',
                    status_note: '',
                    result_text: '',
                    summary: '',
                    created_at: 0,
                    updated_at: 0,
                    opened_at: 0,
                    started_at: 0,
                    completed_at: 0,
                    failed_at: 0,
                    metadata: {},
                    attachments: [],
                    workspace_hint: '',
                    business_context: {
                        object_type: 'task',
                        object_id: 'task-1',
                        primary_object_type: 'work_item',
                        primary_object_id: 'wi-1',
                        work_item_id: 'wi-1',
                        bug_id: 'bug-1',
                        space_id: 'space-1',
                    },
                },
            }),
        }));

        const mcpClient = await setupIntegration();

        const result = await mcpClient.callTool({
            name: 'platform_get_task',
            arguments: { taskId: 'task-1' },
        });

        expect(result.isError).toBeFalsy();
        const text = (result.content[0] as { type: string; text: string }).text;
        expect(JSON.parse(text)).toEqual({
            id: 'task-1',
            work_item_id: 'wi-1',
            requirement_title: 'Test Task',
            skill_id: 'skill-1',
            skill_key: 'test-skill',
            skill_name: 'Test Skill',
            business_context: {
                object_type: 'task',
                object_id: 'task-1',
                primary_object_type: 'work_item',
                primary_object_id: 'wi-1',
                work_item_id: 'wi-1',
                bug_id: 'bug-1',
                space_id: 'space-1',
            },
            nexus_context: null,
        });
    });

    it('platform_update_task_status succeeds with mocked backend', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            json: () => Promise.resolve({ code: 200, message: 'success', data: { task_id: 'task-1', status: 'running' } }),
        }));

        const mcpClient = await setupIntegration();

        const result = await mcpClient.callTool({
            name: 'platform_update_task_status',
            arguments: { taskId: 'task-1', status: 'running' },
        });

        expect(result.isError).toBeFalsy();
        expect((result.content[0] as { type: string; text: string }).text).toContain('"task_id":"task-1"');
    });

    it('platform_submit_task_result succeeds with mocked backend', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            json: () => Promise.resolve({ code: 200, message: 'success', data: { task_id: 'task-1', status: 'completed' } }),
        }));

        const mcpClient = await setupIntegration();

        const result = await mcpClient.callTool({
            name: 'platform_submit_task_result',
            arguments: {
                taskId: 'task-1',
                resultText: 'review completed',
                summary: 'found 2 issues',
                metadata: { issuesFound: 2 },
            },
        });

        expect(result.isError).toBeFalsy();
        expect((result.content[0] as { type: string; text: string }).text).toContain('"status":"completed"');
    });
});
