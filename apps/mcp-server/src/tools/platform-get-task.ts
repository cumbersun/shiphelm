import { z } from 'zod';
import type { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import type { BackendClient } from '../client/backend-client.js';
import type { McpTaskPayload, TaskBusinessContext, TaskDetail, TaskNexusContext } from '../client/types.js';

const inputSchema = z.object({
    taskId: z.string().describe('The task ID to fetch, e.g. "task-req-123-1712345678"'),
});

function isNonEmpty(value: unknown): boolean {
    if (value === undefined || value === null || value === '') return false;
    if (Array.isArray(value)) return value.length > 0;
    if (typeof value === 'object') return Object.keys(value).length > 0;
    return true;
}

function setIfNonEmpty(target: Record<string, unknown>, key: string, value: unknown): void {
    if (isNonEmpty(value)) {
        target[key] = value;
    }
}

export function toMcpTaskPayload(task: TaskDetail): McpTaskPayload {
    const nexusContext = normalizeNexusContext(task);
    const businessContext = normalizeBusinessContext(task);
    const payload: Record<string, unknown> = {
        id: task.id,
        requirement_title: task.requirement_title,
        business_context: businessContext,
        nexus_context: nexusContext,
    };

    setIfNonEmpty(payload, 'requirement_id', task.requirement_id);
    setIfNonEmpty(payload, 'requirement_node_id', task.requirement_node_id);
    setIfNonEmpty(payload, 'work_item_id', task.work_item_id);
    setIfNonEmpty(payload, 'card_id', task.card_id);
    setIfNonEmpty(payload, 'skill_id', task.skill_id);
    setIfNonEmpty(payload, 'skill_key', task.skill_key);
    setIfNonEmpty(payload, 'skill_name', task.skill_name);
    setIfNonEmpty(payload, 'expected_output', task.expected_output);
    return payload as unknown as McpTaskPayload;
}

function normalizeBusinessContext(task: TaskDetail): TaskBusinessContext | null {
    if (!task.business_context?.object_id) {
        return null;
    }
    return task.business_context;
}

function normalizeNexusContext(task: TaskDetail): TaskNexusContext | null {
    if (task.nexus_context?.external_id) {
        return {
            provider: task.nexus_context.provider || 'Codrive',
            external_id: task.nexus_context.external_id,
            fallback_external_ids: task.nexus_context.fallback_external_ids,
            mode: task.nexus_context.mode || 'standard',
            query_hints: task.nexus_context.query_hints,
        };
    }
    return null;
}

export function registerGetTask(server: McpServer, client: BackendClient): void {
    server.tool(
        'platform_get_task',
        'Fetch task execution context from the platform.',
        inputSchema.shape,
        async ({ taskId }) => {
            const task = await client.getTask(taskId);
            const payload = toMcpTaskPayload(task);
            return {
                content: [
                    {
                        type: 'text' as const,
                        text: JSON.stringify(payload, null, 2),
                    },
                ],
            };
        },
    );
}
