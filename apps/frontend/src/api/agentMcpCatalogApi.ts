import { useQuery } from '@tanstack/react-query';
import { request } from '@/utils/request';

/**
 * MCP 连接信息与工具目录都由后端下发：
 * - Endpoint 各环境不同，且不等于页面域名（页面域名挂 SSO 网关，MCP 请求会被 302），
 *   所以前端不做任何 hostname 推导；
 * - 工具目录来自 agent-mcp 真实注册表，前端不留静态副本，各环境数量本来就不一样。
 */
export interface AgentMcpConnection {
    endpoint: string;
    /** Cursor 兼容端点：Cursor 的工具名校验器不接受 codrive.bug.save 里的点号。 */
    cursor_endpoint: string;
    transport: string;
    server_name: string;
}

export type AgentMcpToolKind = 'read' | 'write';

export interface AgentMcpToolInput {
    name: string;
    type: string;
    required: boolean;
    description?: string;
}

export interface AgentMcpToolItem {
    name: string;
    title: string;
    description: string;
    domain?: string;
    kind: AgentMcpToolKind;
    requires_confirmation: boolean;
    logic?: string;
    inputs: AgentMcpToolInput[];
}

export interface AgentMcpToolCatalog {
    total: number;
    tools: AgentMcpToolItem[];
}

export async function fetchAgentMcpConnection(): Promise<AgentMcpConnection> {
    // Endpoint 缺失时页面只在该区块报错，不弹全局 toast，也不拼半份配置。
    const { data } = await request.get<AgentMcpConnection>('/api/agent/mcp-connection', { skipErrorToast: true });
    return data;
}

export async function fetchAgentMcpTools(): Promise<AgentMcpToolCatalog> {
    const { data } = await request.get<AgentMcpToolCatalog>('/api/agent/mcp-tools', { skipErrorToast: true });
    return { total: data.total ?? data.tools?.length ?? 0, tools: data.tools ?? [] };
}

export function useAgentMcpConnectionQuery() {
    return useQuery({
        queryKey: ['agent-mcp', 'connection'],
        queryFn: fetchAgentMcpConnection,
        staleTime: 5 * 60 * 1000,
        retry: 1,
    });
}

export function useAgentMcpToolsQuery() {
    return useQuery({
        queryKey: ['agent-mcp', 'tools'],
        queryFn: fetchAgentMcpTools,
        staleTime: 5 * 60 * 1000,
        retry: 1,
    });
}
