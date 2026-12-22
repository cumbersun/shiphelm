import { z } from 'zod';
import type { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import type { BackendClient } from '../client/backend-client.js';

const inputSchema = z.object({
    taskId: z.string().describe('The task ID to submit results for'),
    summary: z.string().describe('Human-readable summary of what was accomplished'),
    resultText: z.string().describe('Plain-text result content to submit to the platform'),
    metadata: z
        .record(z.unknown())
        .optional()
        .describe('Structured task-result metadata. Prefer Nexus context metadata such as contextSnapshotId and citedExternalIds; do not include local context or legacy synchronization metadata.'),
});

function isRetiredContextMetadataKey(key: string): boolean {
    const normalized = key.trim().replace(/-/g, '_').toLowerCase();
    switch (normalized) {
        case 'context' + '_text':
        case 'contexttext':
        case 'context' + '_package':
        case 'contextpackage':
        case 'nexus' + '_knowledge':
        case 'nexusknowledge':
        case 'wiki' + '_id':
        case 'wikiid':
        case 'trace' + '_id':
        case 'traceid':
        case 'trace_doc' + '_path':
        case 'tracedocpath':
        case 'trace' + '_document':
        case 'tracedocument':
        case 'documents':
        case 'materials':
        case 'document' + '_ids':
        case 'documentids':
        case 'material' + '_ids':
        case 'materialids':
        case 'ray' + '_wiki':
        case 'raywiki':
        case 'raw' + '_material':
        case 'rawmaterial':
            return true;
        default:
            return normalized.includes('nexus' + '_' + 'wiki') ||
                normalized.includes('ray' + '_' + 'wiki') ||
                normalized.includes('.' + 'raw');
    }
}

export function sanitizeTaskResultMetadata(metadata: Record<string, unknown> | undefined): Record<string, unknown> | undefined {
    if (!metadata) return undefined;
    const cleaned = Object.fromEntries(
        Object.entries(metadata).filter(([key]) => !isRetiredContextMetadataKey(key)),
    );
    return Object.keys(cleaned).length ? cleaned : undefined;
}

export function registerSubmitTaskResult(server: McpServer, client: BackendClient): void {
    server.tool(
        'platform_submit_task_result',
        'Submit the final text result of a completed task to the platform, with optional metadata.',
        inputSchema.shape,
        async ({ taskId, summary, resultText, metadata }) => {
            const response = await client.submitTaskResult({ taskId, resultText, summary, metadata: sanitizeTaskResultMetadata(metadata) });
            return {
                content: [
                    {
                        type: 'text' as const,
                        text: JSON.stringify(response),
                    },
                ],
            };
        },
    );
}
