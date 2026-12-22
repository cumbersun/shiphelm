import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import { request, type ApiRequestError } from '@/utils/request';

export interface ProjectCollaborationRole { roleKey: string; users: string[]; userDetails?: Array<{ userId: string; name: string; avatarUrl?: string }> }
export interface ProjectCollaborationBusiness { businessId: string; businessNameSnapshot?: string; canEdit: boolean; roles: ProjectCollaborationRole[] }
export interface ProjectCollaborationResponse { businesses: ProjectCollaborationBusiness[]; availableBusinesses: Array<{ id: string; name: string; path?: string; level?: number; spaceName?: string }>; canManageBusinesses: boolean; canAnalyzeStakeholders?: boolean }

export function getAvailableCollaborationBusinesses(options: ProjectCollaborationResponse['availableBusinesses'], selectedIds: string[], keyword: string) {
    const alreadyAdded = new Set(selectedIds);
    return options.filter((option) => !alreadyAdded.has(option.id)).map((option) => ({ value: option.id, label: option.path || option.name, level: option.level || undefined, ...(option.spaceName ? { spaceName: option.spaceName } : {}) }))
        .filter((option) => `${option.label} ${option.spaceName ?? ''}`.toLowerCase().includes(keyword.trim().toLowerCase()));
}

export function sortCollaborationBusinessOptions<T extends { value: string; level?: number }>(options: T[], selectedIds: string[]): T[] {
    const selected = new Set(selectedIds);
    return [...options].sort((a, b) => Number(selected.has(b.value)) - Number(selected.has(a.value)) || (a.level ?? Number.MAX_SAFE_INTEGER) - (b.level ?? Number.MAX_SAFE_INTEGER));
}
export interface CollaborationCandidates {
    roles: Array<{ key: string; label: string }>;
    people: Array<{ userId: string; name: string; avatarUrl?: string; roleKey: string }>;
}
export function collaborationRoleIdentity(roleKey: string) {
    const key = roleKey.toUpperCase();
    return ({ DEV: 'RD', UI: 'DESIGN', PDO: 'PD', QCO: 'QC', PM: 'PMO' } as Record<string, string>)[key] ?? key;
}

export function sortCollaborationRoles(roles: ProjectCollaborationRole[]): ProjectCollaborationRole[] {
    return [...roles.filter((role) => collaborationRoleIdentity(role.roleKey.trim()) === 'PMO'), ...roles.filter((role) => collaborationRoleIdentity(role.roleKey.trim()) !== 'PMO')];
}

export function getCollaborationRolePeople(candidates: CollaborationCandidates | undefined, roleKey: string, keyword: string) {
    const role = collaborationRoleIdentity(roleKey);
    const search = keyword.trim().toLowerCase();
    return (candidates?.people ?? []).filter((person) => person.roleKey === role && (!search || person.name.toLowerCase().includes(search)));
}

export function useCollaborationCandidates(projectId: string, lines: ProjectCollaborationBusiness[], enabled: boolean) {
    return useQueries({ queries: lines.map((line) => ({
        queryKey: ['project-collaboration-candidates', projectId, line.businessId],
        enabled: enabled && line.canEdit,
        queryFn: async () => (await request.get<CollaborationCandidates>(`/api/projects/${projectId}/collaboration-businesses/${encodeURIComponent(line.businessId)}/candidates`)).data,
    })) });
}

export function useProjectCollaboration(projectId: string, enabled: boolean) {
    return useQuery({
        queryKey: ['project-collaboration', projectId],
        enabled: Boolean(projectId) && enabled,
        queryFn: async () => (await request.get<ProjectCollaborationResponse>(`/api/projects/${projectId}/collaboration-businesses`)).data,
    });
}

export function useProjectCollaborationMutation(projectId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (input: { action: 'add' | 'delete' | 'role' | 'delete-role'; businessId: string; roleKey?: string; users?: string[] }) => {
            const base = `/api/projects/${projectId}/collaboration-businesses/${encodeURIComponent(input.businessId)}`;
            if (input.action === 'add') await request.post(base);
            else if (input.action === 'delete') await request.delete(base);
            else if (input.action === 'role') await request.put(`${base}/roles/${encodeURIComponent(input.roleKey ?? '')}`, { users: input.users ?? [] });
            else await request.delete(`${base}/roles/${encodeURIComponent(input.roleKey ?? '')}`);
        },
        onSettled: async (_data, error, input) => {
            await Promise.all([
                qc.invalidateQueries({ queryKey: ['project-collaboration', projectId] }),
                ...(!error && (input.action === 'add' || input.action === 'delete') ? [
                    qc.invalidateQueries({ queryKey: ['project-detail', projectId] }),
                    qc.invalidateQueries({ queryKey: ['projects'] }),
                ] : []),
            ]);
        },
    });
}

export interface ProjectStakeholderIssue {
    name: string;
    reason: string;
}

export interface ProjectStakeholderConclusion {
    completedAt: string;
    documents: number;
    readable: number;
    skipped: number;
    aiFailed: boolean;
    larkReadFailures?: number;
    suggested: number;
    existingBusinessesWithAdditions?: number;
    suggestions?: Array<{ name: string; roles: string[]; owners: number }>;
    skippedDocuments?: ProjectStakeholderIssue[];
    reviewItems?: ProjectStakeholderIssue[];
}

export interface ProjectStakeholderSuggestion {
    existingOnly?: boolean;
    path?: string;
    evidence?: Array<{ document: string; subject: string; quote: string }>;
    businessId: string;
    name: string;
    roles: ProjectCollaborationRole[];
    candidates?: CollaborationCandidates;
}

export interface ProjectStakeholderAnalysis extends ProjectStakeholderConclusion {
    existingRoleAdditions?: Record<string, ProjectCollaborationRole[]>;
    businesses: ProjectStakeholderSuggestion[];
}

function stakeholderPath(projectId: string) {
    return `/api/projects/${encodeURIComponent(projectId)}/stakeholder-analysis`;
}

export const fetchStakeholderConclusion = async (projectId: string) =>
    (await request.get<ProjectStakeholderConclusion | null>(stakeholderPath(projectId), { skipErrorToast: true })).data ?? null;

type ProjectStakeholderRun = {
    runId: string;
    status: 'running' | 'succeeded' | 'failed';
    result?: ProjectStakeholderAnalysis;
    message?: string;
};

export async function analyzeProjectStakeholders(projectId: string): Promise<ProjectStakeholderAnalysis> {
    const path = stakeholderPath(projectId);
    const options = { timeout: 10_000, skipErrorToast: true };
    const { data } = await request.post<ProjectStakeholderRun | ProjectStakeholderAnalysis>(`${path}?async=1`, undefined, options);
    if ('businesses' in data) return data;
    const deadline = Date.now() + 190_000;
    while (Date.now() < deadline) {
        await new Promise<void>((resolve) => setTimeout(resolve, 1_500));
        const remaining = deadline - Date.now();
        if (remaining <= 0) break;
        const response = await request.get<ProjectStakeholderRun>(`${path}?runId=${encodeURIComponent(data.runId)}`, {
            ...options,
            timeout: Math.min(options.timeout, remaining),
        }).catch((error: ApiRequestError) => {
            if (error.httpStatus !== undefined && ![408, 429, 500, 502, 503, 504].includes(error.httpStatus)) throw error;
            return null;
        });
        if (!response) continue;
        const run = response.data;
        if (run.status === 'succeeded' && run.result) return run.result;
        if (run.status !== 'running') throw new Error(run.message ?? '项目相关方分析失败，请重试。');
    }
    throw new Error('等待项目相关方分析结果超时，请重试。');
}

export async function applyProjectStakeholders(projectId: string, businesses: ProjectStakeholderSuggestion[]): Promise<void> {
    await request.post(`${stakeholderPath(projectId)}/apply`, { businesses }, { skipErrorToast: true });
}
