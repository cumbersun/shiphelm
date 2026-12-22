import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export interface MulticaConnection {
    configured: boolean;
    status?: 'valid' | 'invalid' | 'reauth_required' | 'revoked' | string;
    endpoint_profile: string;
    last_verified_at?: string;
}

export interface MulticaResource {
    id: string;
    slug?: string;
    name: string;
    title?: string;
    archived?: boolean;
    runtime_available?: boolean;
}

export interface MulticaResourceSnapshot {
    id: string;
    slug?: string;
    name: string;
}

export type MulticaTarget =
    | { type: 'work_item'; id: string }
    | { type: 'mission' | 'bug'; id: string };

function resolveTarget(target: MulticaTarget | string | undefined) {
    return typeof target === 'object' ? target : { type: 'work_item' as const, id: target?.trim() ?? '' };
}

export function multicaBindingKey(target: MulticaTarget | string | undefined) {
    const { type, id } = resolveTarget(target);
    return type === 'work_item' ? ['multica', 'binding', id] : ['multica', 'binding', type, id];
}

function multicaTargetPath(target: MulticaTarget | string | undefined) {
    const { type, id } = resolveTarget(target);
    return `/api/integrations/multica/${type === 'work_item' ? 'work-items' : type + 's'}/${encodeURIComponent(id)}`;
}

export interface MulticaBinding {
    id: string;
    work_item_id?: string | null;
    requirement_node_id?: string | null;
    bug_id?: string | null;
    mission_id?: string | null;
    workspace_id: string;
    workspace_slug: string;
    project_id?: string | null;
    agent_id: string;
    remote_issue_id?: string | null;
    remote_identifier?: string;
    remote_issue_url?: string;
    initial_status: 'backlog' | 'todo' | string;
    state: 'creating' | 'bound' | 'failed' | string;
    metadata: {
        version?: number;
        workspace?: MulticaResourceSnapshot;
        project?: MulticaResourceSnapshot | null;
        agent?: MulticaResourceSnapshot;
    };
    already_bound?: boolean;
}

export interface CreateMulticaIssuePayload {
    workspace_id: string;
    workspace_slug: string;
    agent_id: string;
    project_id: string | null;
    start_immediately: boolean;
}

const connectionKey = ['multica', 'connection'] as const;
const resourcesKey = ['multica', 'resources'] as const;

export function useMulticaConnectionQuery(enabled = true) {
    return useQuery({
        queryKey: connectionKey,
        queryFn: async () => {
            const { data } = await request.get<MulticaConnection>(
                '/api/integrations/multica/connection',
                { skipErrorToast: true },
            );
            return data;
        },
        enabled,
        staleTime: 30_000,
    });
}

export function useMulticaBindingQuery(target: MulticaTarget | string | undefined, enabled = true) {
    const { id } = resolveTarget(target);
    return useQuery({
        queryKey: multicaBindingKey(target),
        queryFn: async () => {
            const { data } = await request.get<MulticaBinding | null>(
                `${multicaTargetPath(target)}/binding`,
                { skipErrorToast: true },
            );
            return data;
        },
        enabled: Boolean(id) && enabled,
        refetchInterval: (query) => query.state.data?.state === 'creating' ? 3000 : false,
    });
}

export function useMulticaWorkspacesQuery(enabled = true) {
    return useQuery({
        queryKey: [...resourcesKey, 'workspaces'],
        queryFn: async () => {
            const { data } = await request.get<MulticaResource[]>(
                '/api/integrations/multica/workspaces',
                { skipErrorToast: true },
            );
            return data;
        },
        enabled,
        staleTime: 30_000,
    });
}

export function useMulticaProjectsQuery(workspaceId: string | undefined, enabled = true) {
    const id = workspaceId?.trim() ?? '';
    return useQuery({
        queryKey: [...resourcesKey, 'projects', id],
        queryFn: async () => {
            const { data } = await request.get<MulticaResource[]>(
                `/api/integrations/multica/workspaces/${encodeURIComponent(id)}/projects`,
                { skipErrorToast: true },
            );
            return data;
        },
        enabled: Boolean(id) && enabled,
        staleTime: 30_000,
    });
}

export function useMulticaAgentsQuery(workspaceId: string | undefined, enabled = true) {
    const id = workspaceId?.trim() ?? '';
    return useQuery({
        queryKey: [...resourcesKey, 'agents', id],
        queryFn: async () => {
            const { data } = await request.get<MulticaResource[]>(
                `/api/integrations/multica/workspaces/${encodeURIComponent(id)}/agents`,
                { skipErrorToast: true },
            );
            return data;
        },
        enabled: Boolean(id) && enabled,
        staleTime: 30_000,
    });
}

export function useSaveMulticaCredentialMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (token: string) => {
            const { data } = await request.put<MulticaConnection>(
                '/api/integrations/multica/credential',
                { token },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (connection) => {
            queryClient.setQueryData(connectionKey, connection);
            void queryClient.invalidateQueries({ queryKey: resourcesKey });
        },
    });
}

export function useDeleteMulticaCredentialMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async () => {
            await request.delete('/api/integrations/multica/credential', {
                skipErrorToast: true,
            });
        },
        onSuccess: () => {
            queryClient.setQueryData<MulticaConnection | undefined>(connectionKey, (current) => ({
                configured: false,
                status: 'revoked',
                endpoint_profile: current?.endpoint_profile ?? '',
            }));
            void queryClient.removeQueries({ queryKey: resourcesKey });
        },
    });
}

export function useCreateMulticaIssueMutation(target: MulticaTarget | string | undefined) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (payload: CreateMulticaIssuePayload) => {
            const { data } = await request.post<MulticaBinding>(
                `${multicaTargetPath(target)}/issues`,
                payload,
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (binding) => {
            queryClient.setQueryData(multicaBindingKey(target), binding);
            void queryClient.invalidateQueries({ queryKey: ['work-items'] });
        },
    });
}
