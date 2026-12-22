import { z } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { buildConfirmSummary } from './confirmation/confirm-summary';
import { entityRefMatches } from './entity-ref';
import { stableId } from './input-schema';
import { fromValidationError, internalFailure, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';

export const childKind = z.enum(['document', 'artifact', 'attachment']);
const ownerType = z.enum(['requirement', 'mission', 'bug', 'project']);
const supported = {
    requirement: ['document', 'artifact', 'attachment'],
    mission: ['artifact'], bug: ['document', 'attachment'], project: ['attachment'],
} satisfies Record<z.infer<typeof ownerType>, string[]>;
const input = z.object({
    operation: z.literal('delete'),
    target: z.object({ type: ownerType, id: stableId }).strict(),
    id: z.string().uuid(), child_kind: childKind, expected_version: z.string().length(64).optional(),
}).strict().refine(v => supported[v.target.type].includes(v.child_kind), '归属与文档类别不匹配');
const preview = z.object({
    owner_id: z.string().uuid(), owner_number: z.string(), owner_title: z.string(),
    child_id: z.string().uuid(), child_title: z.string(), version: z.string().length(64),
});

export async function removeChild(raw: Record<string, unknown>, api: AgentApiClient, executor: AgentWriteExecutor) {
    const parsed = input.safeParse(raw);
    if (!parsed.success) return toToolResult(fromValidationError(parsed.error, input, raw));
    const { target, id, child_kind, expected_version } = parsed.data;
    const path = (ref: string) => `/api/agent/${target.type}s/${encodeURIComponent(ref)}/${child_kind}s/${id}/remove`;
    const result = preview.safeParse(await api.request('GET', path(target.id) + '-preview'));
    if (!result.success || !entityRefMatches(target.id, result.data.owner_id, result.data.owner_number)
        || result.data.child_id !== id) return toToolResult(internalFailure());
    const p = result.data;
    if (expected_version && expected_version !== p.version) {
        return toToolResult({ ok: false, status: 'failed', result: null,
            error: { code: 'OBJECT_VERSION_CONFLICT', message: '文档已变更，请刷新后再确认。', details: null } });
    }
    const bound = { type: target.type, id: p.owner_id };
    const label = { document: '文档', artifact: '产物', attachment: '附件' }[child_kind];
    return executor.execute({
        tool: 'codrive.artifact.delete', method: 'POST', path: path(bound.id), target: bound,
        arguments: { target: bound, id, child_kind, expected_version: p.version },
        confirmSummary: buildConfirmSummary('移除' + label, {
            owner: [p.owner_number || p.owner_id, p.owner_title].filter(Boolean).join(' '),
            child: [p.child_title, id].filter(Boolean).join(' '),
        }, [['owner', '所属对象'], ['child', label]]),
    });
}
