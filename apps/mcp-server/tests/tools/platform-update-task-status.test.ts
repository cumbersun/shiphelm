import { describe, it, expect, vi } from 'vitest';
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import type { BackendClient } from '../../src/client/backend-client.js';
import { registerUpdateTaskStatus } from '../../src/tools/platform-update-task-status.js';

function createMockClient(overrides: Partial<BackendClient> = {}): BackendClient {
    return {
        getTask: vi.fn(),
        updateTaskStatus: vi.fn().mockResolvedValue({ ok: true }),
        submitTaskResult: vi.fn(),
        ...overrides,
    } as unknown as BackendClient;
}

async function setupServer(mockClient: BackendClient) {
    const server = new McpServer({ name: 'test', version: '0.0.0' });
    registerUpdateTaskStatus(server, mockClient);

    const [serverTransport, clientTransport] = InMemoryTransport.createLinkedPair();
    const mcpClient = new Client({ name: 'test-client', version: '0.0.0' });

    await Promise.all([
        server.connect(serverTransport),
        mcpClient.connect(clientTransport),
    ]);

    return mcpClient;
}

describe('platform_update_task_status tool', () => {
    it('calls client.updateTaskStatus with correct args', async () => {
        const mockClient = createMockClient();
        const mcpClient = await setupServer(mockClient);

        await mcpClient.callTool({
            name: 'platform_update_task_status',
            arguments: { taskId: 'task-1', status: 'running' },
        });

        expect(mockClient.updateTaskStatus).toHaveBeenCalledWith({
            taskId: 'task-1',
            status: 'running',
            note: undefined,
        });
    });

    it('accepts optional note field', async () => {
        const mockClient = createMockClient();
        const mcpClient = await setupServer(mockClient);

        await mcpClient.callTool({
            name: 'platform_update_task_status',
            arguments: { taskId: 'task-1', status: 'failed', note: 'timeout' },
        });

        expect(mockClient.updateTaskStatus).toHaveBeenCalledWith({
            taskId: 'task-1',
            status: 'failed',
            note: 'timeout',
        });
    });

    it('returns isError for invalid status value', async () => {
        const mockClient = createMockClient();
        const mcpClient = await setupServer(mockClient);

        const result = await mcpClient.callTool({
            name: 'platform_update_task_status',
            arguments: { taskId: 'task-1', status: 'invalid' },
        });
        expect(result.isError).toBe(true);
    });
});
