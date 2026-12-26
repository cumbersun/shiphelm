import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export type AgentMcpCredentialStatus = 'active' | 'revoked' | 'expired';
export type AgentMcpCredentialExpiryDays = 30 | 90 | 180;

export const AGENT_MCP_CREDENTIAL_EXPIRY_OPTIONS: AgentMcpCredentialExpiryDays[] = [30, 90, 180];
export const AGENT_MCP_CREDENTIAL_DEFAULT_EXPIRY_DAYS: AgentMcpCredentialExpiryDays = 90;
/** 与后端 mcptoken.MaxActivePerUser 一致；前端仅用于提示，真正门禁在后端事务中。 */
export const AGENT_MCP_CREDENTIAL_LIMIT = 20;
export const MCP_PERSONAL_TOKEN_MAX_NAME_LENGTH = 64;

const MCP_TOKEN_REDACT_PATTERN = /shmcp_[A-Za-z0-9_-]+/g;

export function redactMcpTokenText(text: string): string {
    if (!text || !text.includes('shmcp_')) return text;
    return text.replace(MCP_TOKEN_REDACT_PATTERN, '[redacted-mcp-token]');
}

interface RawMcpPersonalTokenItem {
    id: string;
    user_id?: string;
    name: string;
    token_prefix: string;
    space_ids?: string[] | null;
    status: string;
    rotated_from_id?: string;
    expires_at?: string | null;
    revoked_at?: string | null;
    last_used_at?: string | null;
    created_at: string;
    updated_at: string;
}

export interface AgentMcpCredentialItem {
    id: string;
    user_id?: string;
    name: string;
    token_prefix: string;
    /** 兼容旧字段别名，与 token_prefix 保持一致，永远只存脱敏前缀。 */
    secret_prefix: string;
    space_ids: string[];
    status: AgentMcpCredentialStatus;
    rotated_from_id?: string;
    expires_at?: string | null;
    revoked_at?: string | null;
    last_used_at?: string | null;
    created_at: string;
    updated_at: string;
}

export interface AgentMcpCredentialListResponse {
    items: AgentMcpCredentialItem[];
    total: number;
}

interface RawMcpPersonalTokenSecretResponse {
    item: RawMcpPersonalTokenItem;
    token: string;
    revoked_token_id?: string;
}

export interface AgentMcpCredentialSecretResponse {
    item: AgentMcpCredentialItem;
    token: string;
    revoked_token_id?: string;
    /** 兼容旧字段别名 */
    credential: AgentMcpCredentialItem;
    secret: string;
}

export interface AgentMcpCredentialRevokeResponse {
    id: string;
    status: AgentMcpCredentialStatus;
    revoked_at?: string | null;
}

export interface CreateAgentMcpCredentialInput {
    name: string;
    space_ids?: string[];
    expires_in_days?: number;
}

export interface RotateAgentMcpCredentialInput {
    id: string;
    expires_in_days?: number;
}

const AGENT_MCP_CREDENTIALS_QUERY_KEY = ['shiphelm-mcp', 'personal-tokens'] as const;

function tokenPath(id: string, suffix = '') {
    return `/api/mcp/tokens/${encodeURIComponent(id)}${suffix}`;
}

function normalizeStatus(status: string): AgentMcpCredentialStatus {
    if (status === 'revoked') return 'revoked';
    if (status === 'expired') return 'expired';
    return 'active';
}

export function normalizeMcpPersonalTokenItem(raw: RawMcpPersonalTokenItem): AgentMcpCredentialItem {
    const prefix = raw.token_prefix ?? '';
    return {
        id: raw.id,
        user_id: raw.user_id,
        name: raw.name,
        token_prefix: prefix,
        secret_prefix: prefix,
        space_ids: Array.isArray(raw.space_ids) ? raw.space_ids : [],
        status: normalizeStatus(raw.status),
        rotated_from_id: raw.rotated_from_id,
        expires_at: raw.expires_at ?? null,
        revoked_at: raw.revoked_at ?? null,
        last_used_at: raw.last_used_at ?? null,
        created_at: raw.created_at,
        updated_at: raw.updated_at,
    };
}

function normalizeSecretResponse(raw: RawMcpPersonalTokenSecretResponse): AgentMcpCredentialSecretResponse {
    const item = normalizeMcpPersonalTokenItem(raw.item);
    return {
        item,
        token: raw.token,
        revoked_token_id: raw.revoked_token_id,
        credential: item,
        secret: raw.token,
    };
}

export async function fetchAgentMcpCredentials(): Promise<AgentMcpCredentialListResponse> {
    const { data } = await request.get<{ items?: RawMcpPersonalTokenItem[]; total?: number }>('/api/mcp/tokens');
    const items = (data?.items ?? []).map(normalizeMcpPersonalTokenItem);
    return {
        items,
        total: data?.total ?? items.length,
    };
}

export async function createAgentMcpCredential(
    body: CreateAgentMcpCredentialInput,
): Promise<AgentMcpCredentialSecretResponse> {
    const payload: Record<string, unknown> = { name: body.name };
    if (body.space_ids && body.space_ids.length > 0) {
        payload.space_ids = body.space_ids;
    }
    if (body.expires_in_days !== undefined) {
        payload.expires_in_days = body.expires_in_days;
    }
    const { data } = await request.post<RawMcpPersonalTokenSecretResponse>('/api/mcp/tokens', payload, {
        skipErrorToast: true,
    });
    return normalizeSecretResponse(data);
}

export async function rotateAgentMcpCredential(
    input: RotateAgentMcpCredentialInput,
): Promise<AgentMcpCredentialSecretResponse> {
    const payload: Record<string, unknown> = {};
    if (input.expires_in_days !== undefined) {
        payload.expires_in_days = input.expires_in_days;
    }
    const { data } = await request.post<RawMcpPersonalTokenSecretResponse>(
        tokenPath(input.id, '/rotate'),
        payload,
        { skipErrorToast: true },
    );
    return normalizeSecretResponse(data);
}

export async function revokeAgentMcpCredential(id: string): Promise<AgentMcpCredentialRevokeResponse> {
    const { data } = await request.post<{ id: string; status: string; revoked_at?: string | null }>(
        tokenPath(id, '/revoke'),
        {},
        { skipErrorToast: true },
    );
    return {
        id: data.id,
        status: normalizeStatus(data.status),
        revoked_at: data.revoked_at ?? null,
    };
}

export function useAgentMcpCredentialsQuery() {
    return useQuery({
        queryKey: AGENT_MCP_CREDENTIALS_QUERY_KEY,
        queryFn: fetchAgentMcpCredentials,
    });
}

function useTokenMutation<TInput, TResult>(mutationFn: (input: TInput) => Promise<TResult>) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn,
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: AGENT_MCP_CREDENTIALS_QUERY_KEY });
        },
    });
}

export function useCreateAgentMcpCredentialMutation() {
    return useTokenMutation(createAgentMcpCredential);
}

export function useRotateAgentMcpCredentialMutation() {
    return useTokenMutation(rotateAgentMcpCredential);
}

export function useRevokeAgentMcpCredentialMutation() {
    return useTokenMutation(revokeAgentMcpCredential);
}
