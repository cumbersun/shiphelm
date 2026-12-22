import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';
import type { SkillOverview } from './spaceSkillApi';

export interface AgentChangeLogItem {
    version: string;
    note: string;
    createdAt?: string | number;
}

export interface AgentUsageRecordItem {
    taskId: string;
    workItemId?: string;
    taskTitle?: string;
    userId: string;
    userName?: string;
    userAvatarUrl?: string;
    createdAt: string | number;
}

export interface AgentItemDTO {
    isOwned?: boolean;
    canDelete?: boolean;
    id: string;
    name: string;
    description: string;
    instruction: string;
    owner: string;
    ownerAvatarUrl?: string;
    readOnly?: boolean;
    scopeType?: 'PRIVATE' | 'PUBLIC';
    scene: string;
    version: string;
    callCount: number;
    favoriteCount: number;
    isFavorited: boolean;
    skills?: string[];
    changeLogs?: AgentChangeLogItem[];
    usageRecords?: AgentUsageRecordItem[];
    overview?: SkillOverview;
    createdAt: string;
    updatedAt: string;
}

export interface PlatformAgentItemDTO {
    canDelete?: boolean;
    id: string;
    name: string;
    description: string;
    instruction?: string;
    owner?: string;
    ownerAvatarUrl?: string;
    scopeType?: 'PRIVATE' | 'PUBLIC';
    scene: string;
    version: string;
    callCount: number;
    favoriteCount: number;
    isFavorited: boolean;
    skills?: string[];
    changeLogs?: AgentChangeLogItem[];
    usageRecords?: AgentUsageRecordItem[];
    overview?: SkillOverview;
    createdAt?: string;
    updatedAt?: string;
}

export interface AgentSkillOptionDTO {
    id: string;
    skillKey: string;
    name: string;
    displayName?: string;
}

export interface AgentSkillItemDTO {
    enabled?: boolean;
    agentId: string;
    skillId: string;
    skillKey: string;
    skillName: string;
    sortOrder: number;
}

export function useAgentsQuery() {
    return useQuery({
        queryKey: ['agents'],
        queryFn: async () => {
            const { data } = await request.get<{ list: AgentItemDTO[] }>('/api/agents');
            return data.list ?? [];
        },
    });
}

export function useAgentDetailQuery(agentId?: string) {
    return useQuery({
        queryKey: ['agents', agentId, 'detail'],
        enabled: Boolean(agentId),
        queryFn: async () => {
            const { data } = await request.get<AgentItemDTO>(`/api/agents/${agentId}`);
            return data;
        },
    });
}

export function usePlatformAgentsQuery(enabled = true) {
    return useQuery({
        queryKey: ['platform-agents'],
        enabled,
        queryFn: async () => {
            const { data } = await request.get<{ list: PlatformAgentItemDTO[] }>('/api/platform-agents');
            return data.list ?? [];
        },
    });
}

export function usePlatformAddedQuery() {
    return useQuery({
        queryKey: ['platform-agents', 'added'],
        queryFn: async () => {
            const { data } = await request.get<{ ids: string[] }>('/api/platform-agents/added');
            return new Set(data.ids ?? []);
        },
    });
}

export function useCreateAgentMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (body: { name: string; description: string; instruction: string; skillIds?: string[]; scopeType?: 'PRIVATE' | 'PUBLIC'; scene?: string; version?: string; overview?: SkillOverview }) => {
            const { data } = await request.post<AgentItemDTO>('/api/agents', body);
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['agents'] });
            void qc.invalidateQueries({ queryKey: ['platform-agents'] });
        },
    });
}

export function usePatchAgentMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, patch }: { id: string; patch: Partial<Pick<AgentItemDTO, 'name' | 'description' | 'instruction' | 'scene' | 'version' | 'overview' | 'scopeType'>> & { skillIds?: string[] } }) => {
            const { data } = await request.patch<AgentItemDTO>(`/api/agents/${id}`, patch);
            return data;
        },
        onSuccess: (agent) => {
            const mergeSavedConfig = (current?: AgentItemDTO): AgentItemDTO => current ? {
                ...current,
                name: agent.name,
                description: agent.description,
                instruction: agent.instruction,
                scene: agent.scene,
                scopeType: agent.scopeType,
                version: agent.version,
                changeLogs: agent.changeLogs,
                overview: agent.overview,
                updatedAt: agent.updatedAt,
            } : agent;
            qc.setQueryData<AgentItemDTO>(['agents', agent.id, 'detail'], mergeSavedConfig);
            qc.setQueryData<AgentItemDTO[]>(['agents'], (current) => current?.map((item) => item.id === agent.id ? mergeSavedConfig(item) : item));
            void qc.invalidateQueries({ queryKey: ['agents'] });
            void qc.invalidateQueries({ queryKey: ['agents', agent.id, 'detail'] });
            void qc.invalidateQueries({ queryKey: ['agents', agent.id, 'skills'] });
            void qc.invalidateQueries({ queryKey: ['platform-agents'] });
        },
    });
}

export function useDeleteAgentMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => {
            const { data } = await request.delete<{ id: string }>(`/api/agents/${id}`);
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['agents'] });
            void qc.invalidateQueries({ queryKey: ['platform-agents'] });
            void qc.invalidateQueries({ queryKey: ['platform-agents', 'added'] });
        },
    });
}

export function useAddPlatformAgentMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, name }: { id: string; name?: string }) => {
            const { data } = await request.post<AgentItemDTO>(`/api/platform-agents/${id}/add`, { name });
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['agents'] });
            void qc.invalidateQueries({ queryKey: ['platform-agents', 'added'] });
        },
    });
}

// Shared by hooks using the same cache: only requests for the same Agent wait.
const agentFavoriteQueues = new WeakMap<QueryClient, Map<string, Promise<void>>>();

async function acquireAgentFavoriteTurn(client: QueryClient, id: string) {
    let queues = agentFavoriteQueues.get(client);
    if (!queues) {
        queues = new Map();
        agentFavoriteQueues.set(client, queues);
    }
    const previous = queues.get(id);
    let resolve!: () => void;
    const current = new Promise<void>((done) => { resolve = done; });
    queues.set(id, current);
    await previous;
    return () => {
        if (queues.get(id) === current) queues.delete(id);
        resolve();
    };
}

export function useSetAgentFavoriteMutation() {
    const qc = useQueryClient();
    const updateCachedAgent = (cached: AgentItemDTO[] | PlatformAgentItemDTO[] | undefined, state: { agentId: string; isFavorited: boolean; favoriteCount: number }) => (
        cached?.map((agent) => agent.id === state.agentId
            ? { ...agent, isFavorited: state.isFavorited, favoriteCount: state.favoriteCount }
            : agent)
    );
    return useMutation({
        mutationFn: async ({ id, favorite }: { id: string; favorite: boolean }) => {
            const response = favorite
                ? await request.put<{ agentId: string; isFavorited: boolean; favoriteCount: number }>(`/api/user/agent-favorites/${id}`)
                : await request.delete<{ agentId: string; isFavorited: boolean; favoriteCount: number }>(`/api/user/agent-favorites/${id}`);
            const { data } = response;
            return data;
        },
        onMutate: async ({ id, favorite }) => {
            const release = await acquireAgentFavoriteTurn(qc, id);
            try {
                await Promise.all([
                    qc.cancelQueries({ queryKey: ['agents'] }),
                    qc.cancelQueries({ queryKey: ['platform-agents'] }),
                ]);
                const agents = qc.getQueryData<AgentItemDTO[]>(['agents']);
                const platformAgents = qc.getQueryData<PlatformAgentItemDTO[]>(['platform-agents']);
                const detail = qc.getQueryData<AgentItemDTO>(['agents', id, 'detail']);
                const current = agents?.find((agent) => agent.id === id) ?? platformAgents?.find((agent) => agent.id === id) ?? detail;
                const optimistic = {
                    agentId: id,
                    isFavorited: favorite,
                    favoriteCount: Math.max(0, (current?.favoriteCount ?? 0) + (favorite ? 1 : -1)),
                };
                qc.setQueryData<AgentItemDTO[]>(['agents'], (cached) => updateCachedAgent(cached, optimistic) as AgentItemDTO[] | undefined);
                qc.setQueryData<PlatformAgentItemDTO[]>(['platform-agents'], (cached) => updateCachedAgent(cached, optimistic) as PlatformAgentItemDTO[] | undefined);
                qc.setQueryData<AgentItemDTO>(['agents', id, 'detail'], (cached) => cached ? { ...cached, isFavorited: optimistic.isFavorited, favoriteCount: optimistic.favoriteCount } : cached);
                return { agents, platformAgents, detail, release };
            } catch (error) {
                release();
                throw error;
            }
        },
        onError: (_error, variables, context) => {
            const restore = <T extends { id: string; isFavorited: boolean; favoriteCount: number }>(cached: T[] | undefined, snapshot: T[] | undefined) => {
                const previous = snapshot?.find((agent) => agent.id === variables.id);
                return previous ? cached?.map((agent) => agent.id === variables.id ? { ...agent, isFavorited: previous.isFavorited, favoriteCount: previous.favoriteCount } : agent) : cached;
            };
            qc.setQueryData<AgentItemDTO[]>(['agents'], (cached) => restore(cached, context?.agents));
            qc.setQueryData<PlatformAgentItemDTO[]>(['platform-agents'], (cached) => restore(cached, context?.platformAgents));
            qc.setQueryData<AgentItemDTO>(['agents', variables.id, 'detail'], (cached) => cached && context?.detail ? { ...cached, isFavorited: context.detail.isFavorited, favoriteCount: context.detail.favoriteCount } : cached);
        },
        onSettled: (_data, _error, _variables, context) => {
            context?.release();
        },
        onSuccess: (state) => {
            qc.setQueryData<AgentItemDTO>(['agents', state.agentId, 'detail'], (cached) => cached ? { ...cached, isFavorited: state.isFavorited, favoriteCount: state.favoriteCount } : cached);
            qc.setQueryData<AgentItemDTO[]>(['agents'], (cached) => updateCachedAgent(cached, state) as AgentItemDTO[] | undefined);
            qc.setQueryData<PlatformAgentItemDTO[]>(['platform-agents'], (cached) => updateCachedAgent(cached, state) as PlatformAgentItemDTO[] | undefined);
        },
    });
}

export function useAgentSkillsQuery(agentId?: string) {
    return useQuery({
        queryKey: ['agents', agentId, 'skills'],
        enabled: Boolean(agentId),
        queryFn: async () => {
            const { data } = await request.get<{ list: AgentSkillItemDTO[] }>(`/api/agents/${agentId}/skills`);
            return data.list ?? [];
        },
    });
}

export function usePutAgentSkillsMutation(agentId?: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (selection: string[] | { skillIds: string[]; disabledSkillIds: string[] }) => {
            if (!agentId) throw new Error('agentId is required');
            const { data } = await request.put<{ updated: boolean }>(`/api/agents/${agentId}/skills`, Array.isArray(selection) ? { skillIds: selection } : selection);
            return data;
        },
        onSuccess: () => {
            if (agentId) {
                void qc.invalidateQueries({ queryKey: ['agents'], exact: true });
                void qc.invalidateQueries({ queryKey: ['agents', agentId, 'skills'] });
                void qc.invalidateQueries({ queryKey: ['agents', agentId, 'detail'] });
            }
        },
    });
}

export function useAgentSkillOptionsQuery() {
    return useQuery({
        queryKey: ['agents', 'skill-options'],
        refetchOnWindowFocus: true,
        queryFn: async () => {
            const { data } = await request.get<{ list: AgentSkillOptionDTO[] }>('/api/agents/skill-options');
            return data.list ?? [];
        },
    });
}
