import { z } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { entityRefMatches } from './entity-ref';
import { stableId } from './input-schema';
import { buildConfirmSummary } from './confirmation/confirm-summary';
import { fromAgentApiError, fromValidationError, internalFailure, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';

export const deleteOperation = z.literal('delete').optional().describe('明确要求删除已有对象时使用，只传 id 和 operation。');
const input = z.object({ id: stableId, operation: z.literal('delete') }).strict();
const preview = z.object({
    id: z.string().uuid(), number: z.string(), title: z.string(), version: z.string().length(64),
    children: z.number().int().nonnegative(), wiki_id: z.string().optional(), wiki_name: z.string().optional(),
});

export async function deletePageObject(kind: 'bug' | 'project', raw: Record<string, unknown>, api: AgentApiClient | undefined, executor: AgentWriteExecutor) {
    const parsed = input.safeParse(raw);
    if (!parsed.success) return toToolResult(fromValidationError(parsed.error, input, raw));
    if (!api) return toToolResult(internalFailure());
    const collection = kind === 'bug' ? 'bugs' : 'projects';
    try {
        const path = `/api/agent/${collection}/${encodeURIComponent(parsed.data.id)}/delete-preview`;
        const plan = preview.safeParse(await api.request('GET', path));
        if (!plan.success || !entityRefMatches(parsed.data.id, plan.data.id, plan.data.number)) return toToolResult(internalFailure());
        const p = plan.data;
        const fields: Record<string, string> = { target: [p.number,p.title].filter(Boolean).join(' '), children: String(p.children) };
        if (p.wiki_id) fields.wiki = `${p.wiki_name ?? ''} (${p.wiki_id})`;
        const label = kind === 'bug' ? 'Bug' : '项目';
        return executor.execute({
            tool: `codrive.${kind}.delete`, target: { type: kind, id: p.id }, method: 'DELETE',
            path: `/api/agent/${collection}/${p.id}`, arguments: { id: p.id, expected_version: p.version, ...(p.wiki_id ? {wiki_id:p.wiki_id}: {}) },
            confirmSummary: buildConfirmSummary(`删除${label}`, fields, [
                ['target',label], ['children',kind === 'bug' ? '同时删除的工作项数':'同时移除的成员和关联记录数'], ['wiki','同时删除的项目知识库'],
            ]),
        });
    } catch(e) {
        if (e instanceof AgentApiError) return toToolResult(fromAgentApiError(e));
        throw e;
    }
}
