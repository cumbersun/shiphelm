import { z } from 'zod';
import type { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import type { BackendClient } from '../client/backend-client.js';

const inputSchema = z.object({
    taskId: z.string().describe('The task ID to update'),
    status: z
        .enum(['opened', 'running', 'failed'])
        .describe('New status to report'),
    note: z
        .string()
        .optional()
        .describe('Optional note to attach to the status update'),
});

export function registerUpdateTaskStatus(server: McpServer, client: BackendClient): void {
    server.tool(
        'platform_update_task_status',
        'Report task status changes (opened, running, failed) to the platform with an optional note.',
        inputSchema.shape,
        async ({ taskId, status, note }) => {
            const result = await client.updateTaskStatus({ taskId, status, note });
            return {
                content: [
                    {
                        type: 'text' as const,
                        text: JSON.stringify(result),
                    },
                ],
            };
        },
    );
}
