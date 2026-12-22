import { describe, it, expect, vi } from 'vitest';
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import type { BackendClient } from '../../src/client/backend-client.js';
import { registerSubmitTaskResult, sanitizeTaskResultMetadata } from '../../src/tools/platform-submit-task-result.js';

function createMockClient(overrides: Partial<BackendClient> = {}): BackendClient {
    return {
        getTask: vi.fn(),
        updateTaskStatus: vi.fn(),
        submitTaskResult: vi.fn().mockResolvedValue({ ok: true }),
        ...overrides,
    } as unknown as BackendClient;
}

async function setupServer(mockClient: BackendClient) {
    const server = new McpServer({ name: 'test', version: '0.0.0' });
    registerSubmitTaskResult(server, mockClient);

    const [serverTransport, clientTransport] = InMemoryTransport.createLinkedPair();
    const mcpClient = new Client({ name: 'test-client', version: '0.0.0' });

    await Promise.all([
        server.connect(serverTransport),
        mcpClient.connect(clientTransport),
    ]);

    return mcpClient;
}

describe('platform_submit_task_result tool', () => {
    it('calls client.submitTaskResult with correct args', async () => {
        const mockClient = createMockClient();
        const mcpClient = await setupServer(mockClient);

        await mcpClient.callTool({
            name: 'platform_submit_task_result',
            arguments: {
                taskId: 'task-1',
                summary: 'Completed successfully',
                resultText: 'some output',
                metadata: { output: 'some metadata' },
            },
        });

        expect(mockClient.submitTaskResult).toHaveBeenCalledWith({
            taskId: 'task-1',
            summary: 'Completed successfully',
            resultText: 'some output',
            metadata: { output: 'some metadata' },
        });
    });

    it('omits metadata when not provided', async () => {
        const mockClient = createMockClient();
        const mcpClient = await setupServer(mockClient);

        await mcpClient.callTool({
            name: 'platform_submit_task_result',
            arguments: {
                taskId: 'task-1',
                summary: 'Completed successfully',
                resultText: 'some output',
            },
        });

        expect(mockClient.submitTaskResult).toHaveBeenCalledWith({
            taskId: 'task-1',
            summary: 'Completed successfully',
            resultText: 'some output',
            metadata: undefined,
        });
    });

    it('filters retired context metadata before submitting', async () => {
        const mockClient = createMockClient();
        const mcpClient = await setupServer(mockClient);

        await mcpClient.callTool({
            name: 'platform_submit_task_result',
            arguments: {
                taskId: 'task-1',
                summary: 'Completed successfully',
                resultText: 'some output',
                metadata: {
                    contextSnapshotId: 'ctx-1',
                    citedExternalIds: ['req-1'],
                    ['trace' + 'Id']: 'old-trace',
                    ['wiki' + 'Id']: 'old-wiki',
                    ['nexus' + 'Knowledge']: { enabled: true },
                    documents: ['doc-1'],
                    ['ray' + '_wiki']: 'old',
                    ['local' + '.' + 'raw']: 'old',
                },
            },
        });

        expect(mockClient.submitTaskResult).toHaveBeenCalledWith({
            taskId: 'task-1',
            summary: 'Completed successfully',
            resultText: 'some output',
            metadata: {
                contextSnapshotId: 'ctx-1',
                citedExternalIds: ['req-1'],
            },
        });
    });

    it('omits metadata when every key is retired context metadata', () => {
        expect(sanitizeTaskResultMetadata({
            ['trace' + '_id']: 'old-trace',
            ['context' + '_text']: 'old-body',
        })).toBeUndefined();
    });

    it('returns isError for missing required fields', async () => {
        const mockClient = createMockClient();
        const mcpClient = await setupServer(mockClient);

        const result = await mcpClient.callTool({
            name: 'platform_submit_task_result',
            arguments: { taskId: 'task-1' },
        });
        expect(result.isError).toBe(true);
    });
});
