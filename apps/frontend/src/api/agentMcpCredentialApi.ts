import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export type AgentMcpCredentialScope = 'codrive:read' | 'codrive:write';
export type AgentMcpCredentialStatus = 'active' | 'disabled' | 'revoked';
/** 个人凭证有效期：只有这三档，创建后不可修改，也没有续期。 */
export type AgentMcpCredentialExpiryDays = 30 | 90 | 180;

export const AGENT_MCP_CREDENTIAL_EXPIRY_OPTIONS: AgentMcpCredentialExpiryDays[] = [30, 90, 180];
export const AGENT_MCP_CREDENTIAL_DEFAULT_EXPIRY_DAYS: AgentMcpCredentialExpiryDays = 90;
/** 每人未删除的个人凭证上限，与服务端一致；前端只用于提示，真正的门禁在后端事务里。 */
export const AGENT_MCP_CREDENTIAL_LIMIT = 5;

export interface AgentMcpCredentialItem {
    id: string;
    name: string;
    secret_prefix: string;
    scopes: AgentMcpCredentialScope[];
    allowed_clients: string[];
    status: AgentMcpCredentialStatus;
    expires_at?: string | null;
    last_used_at?: string | null;
    created_by?: string;
    revoked_at?: string | null;
    created_at: string;
    updated_at: string;
}

export interface AgentMcpCredentialListResponse {
    items: AgentMcpCredentialItem[];
    total: number;
}

export interface AgentMcpCredentialSecretResponse {
    credential: AgentMcpCredentialItem;
    secret: string;
}

export interface AgentMcpCredentialMutationResponse {
    id: string;
    status: AgentMcpCredentialStatus;
}

export interface CreateAgentMcpCredentialInput {
    name: string;
    scopes?: AgentMcpCredentialScope[];
    expires_in_days?: AgentMcpCredentialExpiryDays;
}

const AGENT_MCP_CREDENTIALS_QUERY_KEY = ['agent-mcp', 'credentials'] as const;

function credentialPath(id: string, suffix = '') {
    return `/api/agent/api-credentials/${encodeURIComponent(id)}${suffix}`;
}

export async function fetchAgentMcpCredentials(): Promise<AgentMcpCredentialListResponse> {
    const { data } = await request.get<AgentMcpCredentialListResponse>('/api/agent/api-credentials');
    return {
        items: data.items ?? [],
        total: data.total ?? data.items?.length ?? 0,
    };
}

export async function createAgentMcpCredential(
    body: CreateAgentMcpCredentialInput,
): Promise<AgentMcpCredentialSecretResponse> {
    // 创建弹窗要按错误码做字段级提示（重名 / 超出上限），全局 toast 会盖掉这层语义。
    const { data } = await request.post<AgentMcpCredentialSecretResponse>('/api/agent/api-credentials', body, {
        skipErrorToast: true,
    });
    return data;
}

export async function renameAgentMcpCredential(id: string, name: string): Promise<AgentMcpCredentialItem> {
    const { data } = await request.patch<AgentMcpCredentialItem>(credentialPath(id, '/name'), { name }, {
        skipErrorToast: true,
    });
    return data;
}

export async function disableAgentMcpCredential(id: string): Promise<AgentMcpCredentialItem> {
    const { data } = await request.post<AgentMcpCredentialItem>(credentialPath(id, '/disable'));
    return data;
}

export async function enableAgentMcpCredential(id: string): Promise<AgentMcpCredentialItem> {
    const { data } = await request.post<AgentMcpCredentialItem>(credentialPath(id, '/enable'));
    return data;
}

export async function deleteAgentMcpCredential(id: string): Promise<AgentMcpCredentialMutationResponse> {
    const { data } = await request.delete<AgentMcpCredentialMutationResponse>(credentialPath(id));
    return data;
}

export function useAgentMcpCredentialsQuery() {
    return useQuery({
        queryKey: AGENT_MCP_CREDENTIALS_QUERY_KEY,
        queryFn: fetchAgentMcpCredentials,
    });
}

function useCredentialMutation<TInput, TResult>(mutationFn: (input: TInput) => Promise<TResult>) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn,
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: AGENT_MCP_CREDENTIALS_QUERY_KEY });
        },
    });
}

export function useCreateAgentMcpCredentialMutation() {
    return useCredentialMutation(createAgentMcpCredential);
}

export function useRenameAgentMcpCredentialMutation() {
    return useCredentialMutation(({ id, name }: { id: string; name: string }) => renameAgentMcpCredential(id, name));
}

export function useDisableAgentMcpCredentialMutation() {
    return useCredentialMutation(disableAgentMcpCredential);
}

export function useEnableAgentMcpCredentialMutation() {
    return useCredentialMutation(enableAgentMcpCredential);
}

export function useDeleteAgentMcpCredentialMutation() {
    return useCredentialMutation(deleteAgentMcpCredential);
}
