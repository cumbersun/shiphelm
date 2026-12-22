import type { MulticaResourceSnapshot, MulticaTarget } from '@/api/multicaApi';

export interface MulticaDraft {
    version: 2;
    workspace: MulticaResourceSnapshot | null;
    project: MulticaResourceSnapshot | null;
    agent: MulticaResourceSnapshot | null;
    start_immediately: boolean;
}

export const EMPTY_MULTICA_DRAFT: MulticaDraft = {
    version: 2,
    workspace: null,
    project: null,
    agent: null,
    start_immediately: false,
};

export function buildMulticaDraftStorageKey(userId: string, workItemId: string | MulticaTarget): string {
    if (typeof workItemId === 'object') {
        return workItemId.type === 'work_item'
            ? buildMulticaDraftStorageKey(userId, workItemId.id)
            : `codrive:${workItemId.type}:multica-draft:v2:${userId.trim()}:${workItemId.id.trim()}`;
    }
    return `codrive:requirement-test:multica-draft:v2:${userId.trim()}:${workItemId.trim()}`;
}

function parseSnapshot(value: unknown, requireSlug = false): MulticaResourceSnapshot | null {
    if (!value || typeof value !== 'object') return null;
    const candidate = value as Record<string, unknown>;
    const id = typeof candidate.id === 'string' ? candidate.id.trim() : '';
    const name = typeof candidate.name === 'string' ? candidate.name.trim() : '';
    const slug = typeof candidate.slug === 'string' ? candidate.slug.trim() : '';
    if (!id || !name || (requireSlug && !slug)) return null;
    return slug ? { id, name, slug } : { id, name };
}

export function parseMulticaDraft(raw: string | null): MulticaDraft | null {
    if (!raw) return null;
    try {
        const parsed = JSON.parse(raw) as Record<string, unknown>;
        if (parsed.version !== 2 || typeof parsed.start_immediately !== 'boolean') return null;
        const workspace = parsed.workspace == null ? null : parseSnapshot(parsed.workspace, true);
        const project = parsed.project == null ? null : parseSnapshot(parsed.project);
        const agent = parsed.agent == null ? null : parseSnapshot(parsed.agent);
        if (parsed.workspace != null && !workspace) return null;
        if (parsed.project != null && !project) return null;
        if (parsed.agent != null && !agent) return null;
        return {
            version: 2,
            workspace,
            project,
            agent,
            start_immediately: parsed.start_immediately,
        };
    } catch {
        return null;
    }
}

export function serializeMulticaDraft(draft: MulticaDraft): string {
    return JSON.stringify({
        version: 2,
        workspace: draft.workspace,
        project: draft.project,
        agent: draft.agent,
        start_immediately: draft.start_immediately,
    });
}
