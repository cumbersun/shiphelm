import { describe, it, expect, vi } from 'vitest';
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import type { BackendClient } from '../../src/client/backend-client.js';
import { registerGetTask } from '../../src/tools/platform-get-task.js';

function createMockClient(overrides: Partial<BackendClient> = {}): BackendClient {
    return {
        getTask: vi.fn(),
        updateTaskStatus: vi.fn(),
        submitTaskResult: vi.fn(),
        ...overrides,
    } as unknown as BackendClient;
}

async function setupServer(mockClient: BackendClient) {
    const server = new McpServer({ name: 'test', version: '0.0.0' });
    registerGetTask(server, mockClient);

    const [serverTransport, clientTransport] = InMemoryTransport.createLinkedPair();
    const mcpClient = new Client({ name: 'test-client', version: '0.0.0' });

    await Promise.all([
        server.connect(serverTransport),
        mcpClient.connect(clientTransport),
    ]);

    return mcpClient;
}

describe('platform_get_task tool', () => {
    it('is listed in tools/list', async () => {
        const mockClient = createMockClient();
        const mcpClient = await setupServer(mockClient);

        const { tools } = await mcpClient.listTools();
        expect(tools.some((t) => t.name === 'platform_get_task')).toBe(true);
    });

    it('calls client.getTask and returns compact JSON result', async () => {
        const taskDetail = {
            id: 'task-1',
            requirement_id: 'req-1',
            requirement_node_id: 'node-1',
            work_item_id: 'wi-1',
            card_id: 'V3',
            requirement_title: 'Test',
            requirement_description: 'Desc',
            skill_id: 'skill-1',
            skill_ids: ['skill-1', 'skill-2'],
            skills: [
                { id: 'skill-1', name: 'Demo Skill', skill_key: 'demo-skill' },
                { id: 'skill-2', name: 'Review Skill', skill_key: 'review-skill' },
            ],
            skill_key: 'demo-skill',
            skill_name: 'Demo Skill',
            skill_display_name: 'Demo Skill',
            prompt_template: 'template',
            expected_output: 'output',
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
            metadata: { token_usage: 123 },
            attachments: [{ id: 'asset-1', name: 'debug.log' }],
            workspace_hint: '/repo',
            nexus_context: {
                provider: 'Codrive',
                external_id: 'task-1',
                fallback_external_ids: ['node-1', 'req-1'],
                mode: 'standard',
                query_hints: { requirementTitle: 'Test', skillKey: 'demo-skill' },
            },
            business_context: {
                object_type: 'task',
                object_id: 'task-1',
                primary_object_type: 'work_item',
                primary_object_id: 'wi-1',
                work_item_id: 'wi-1',
                bug_id: 'bug-1',
                requirement_id: 'req-1',
                requirement_node_id: 'node-1',
                project_id: 'project-1',
                space_id: 'space-1',
                relations: [
                    { source_type: 'work_item', source_id: 'wi-1', type: 'belongs_to', target_type: 'bug', target_id: 'bug-1' },
                ],
            },
        };
        const mockClient = createMockClient({
            getTask: vi.fn().mockResolvedValue(taskDetail),
        });
        const mcpClient = await setupServer(mockClient);

        const result = await mcpClient.callTool({
            name: 'platform_get_task',
            arguments: { taskId: 'task-1' },
        });

        expect(mockClient.getTask).toHaveBeenCalledWith('task-1');
        expect(result.content).toHaveLength(1);
        const text = (result.content[0] as { type: string; text: string }).text;
        const payload = JSON.parse(text);

        expect(payload).toMatchObject({
            id: 'task-1',
            requirement_id: 'req-1',
            requirement_node_id: 'node-1',
            work_item_id: 'wi-1',
            card_id: 'V3',
            requirement_title: 'Test',
            skill_id: 'skill-1',
            skill_key: 'demo-skill',
            skill_name: 'Demo Skill',
            expected_output: 'output',
            nexus_context: {
                provider: 'Codrive',
                external_id: 'task-1',
                fallback_external_ids: ['node-1', 'req-1'],
                mode: 'standard',
                query_hints: { requirementTitle: 'Test', skillKey: 'demo-skill' },
            },
            business_context: {
                object_type: 'task',
                object_id: 'task-1',
                primary_object_type: 'work_item',
                primary_object_id: 'wi-1',
                work_item_id: 'wi-1',
                bug_id: 'bug-1',
                requirement_id: 'req-1',
                requirement_node_id: 'node-1',
                project_id: 'project-1',
                space_id: 'space-1',
            },
        });
        expect(payload).not.toHaveProperty('skill_ids');
        expect(payload).not.toHaveProperty('skills');
        expect(payload).not.toHaveProperty('skill_display_name');
        expect(payload).not.toHaveProperty('requirement_description');
        expect(payload).not.toHaveProperty('prompt_template');
        expect(payload).not.toHaveProperty('workspace_hint');
        expect(payload).not.toHaveProperty('context_text');
        expect(payload).not.toHaveProperty('trace_id');
        expect(payload).not.toHaveProperty('trace_doc_path');
        expect(payload).not.toHaveProperty('trace_docs_branch');
        expect(payload).not.toHaveProperty('trace_status');
        expect(payload).not.toHaveProperty('trace_status_text');
        expect(payload).not.toHaveProperty('documents');
        expect(payload).not.toHaveProperty('status');
        expect(payload).not.toHaveProperty('status_note');
        expect(payload).not.toHaveProperty('result_text');
        expect(payload).not.toHaveProperty('summary');
        expect(payload).not.toHaveProperty('created_at');
        expect(payload).not.toHaveProperty('updated_at');
        expect(payload).not.toHaveProperty('opened_at');
        expect(payload).not.toHaveProperty('started_at');
        expect(payload).not.toHaveProperty('completed_at');
        expect(payload).not.toHaveProperty('failed_at');
        expect(payload).not.toHaveProperty('metadata');
        expect(payload).not.toHaveProperty('attachments');
    });

    it('omits empty allowlisted values while keeping core fields', async () => {
        const taskDetail = {
            id: 'task-1',
            requirement_title: '',
            requirement_description: '',
            skill_id: '',
            skill_ids: [],
            skills: [],
            skill_key: '',
            skill_name: '',
            skill_display_name: '',
            prompt_template: '',
            expected_output: '',
            status: '',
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
            nexus_context: null,
            business_context: null,
        };
        const mockClient = createMockClient({
            getTask: vi.fn().mockResolvedValue(taskDetail),
        });
        const mcpClient = await setupServer(mockClient);

        const result = await mcpClient.callTool({
            name: 'platform_get_task',
            arguments: { taskId: 'task-1' },
        });

        const text = (result.content[0] as { type: string; text: string }).text;
        const payload = JSON.parse(text);

        expect(payload).toEqual({
            id: 'task-1',
            requirement_title: '',
            business_context: null,
            nexus_context: null,
        });
    });

    it('handles tasks without nexus context', async () => {
        const taskDetail = {
            id: 'task-1',
            requirement_title: 'Test',
            requirement_description: 'Desc',
            skill_id: 'skill-1',
            skill_ids: [],
            skills: [],
            skill_key: 'demo-skill',
            skill_name: 'Demo Skill',
            skill_display_name: '',
            prompt_template: '',
            expected_output: '',
            status: '',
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
            nexus_context: null,
            business_context: null,
        };
        const mockClient = createMockClient({
            getTask: vi.fn().mockResolvedValue(taskDetail),
        });
        const mcpClient = await setupServer(mockClient);

        const result = await mcpClient.callTool({
            name: 'platform_get_task',
            arguments: { taskId: 'task-1' },
        });

        const text = (result.content[0] as { type: string; text: string }).text;
        const payload = JSON.parse(text);

        expect(payload).toMatchObject({
            id: 'task-1',
            requirement_title: 'Test',
            skill_id: 'skill-1',
            skill_key: 'demo-skill',
            skill_name: 'Demo Skill',
        });
        expect(payload).not.toHaveProperty('documents');
        expect(payload.business_context).toBeNull();
        expect(payload.nexus_context).toBeNull();
    });

    it('returns isError for missing taskId', async () => {
        const mockClient = createMockClient();
        const mcpClient = await setupServer(mockClient);

        const result = await mcpClient.callTool({ name: 'platform_get_task', arguments: {} });
        expect(result.isError).toBe(true);
    });
});
