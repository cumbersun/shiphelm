import type { AgentMcpConnection } from '@/api/agentMcpCatalogApi';
import { AGENT_MCP_CREDENTIAL_LIMIT, type AgentMcpCredentialItem } from '@/api/agentMcpCredentialApi';
import { ClientConfigPanel } from './ClientConfigPanel';
import { CredentialList } from './CredentialList';
import { McpEndpointPanel } from './McpEndpointPanel';
import type { McpClientId } from './clientPresets';

export interface ConfigTabProps {
    connection?: AgentMcpConnection | null;
    connectionLoading?: boolean;
    connectionError?: boolean;
    onRetryConnection: () => void;
    credentials: AgentMcpCredentialItem[];
    credentialsLoading?: boolean;
    now: number;
    canCreate: boolean;
    onCreate: () => void;
    onRename: (item: AgentMcpCredentialItem) => void;
    onDisable: (item: AgentMcpCredentialItem) => void;
    onEnable: (item: AgentMcpCredentialItem) => void;
    onDelete: (item: AgentMcpCredentialItem) => void;
    client: McpClientId;
    onClientChange: (id: McpClientId) => void;
}

/** 接入配置的固定顺序：Endpoint → 访问凭证 → 各端接入配置。 */
export function ConfigTab(props: ConfigTabProps) {
    return (
        <div className="flex flex-col gap-5">
            <McpEndpointPanel
                endpoint={props.connection?.endpoint}
                loading={props.connectionLoading}
                error={props.connectionError}
                onRetry={props.onRetryConnection}
            />

            <section className="flex flex-col gap-3 rounded-[12px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <h2 className="m-0 text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">访问凭证</h2>
                    <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        一个凭证可以在多个客户端中共用；最多 {AGENT_MCP_CREDENTIAL_LIMIT} 个有到期时间的凭证
                    </span>
                </div>
                <CredentialList
                    items={props.credentials}
                    loading={props.credentialsLoading}
                    now={props.now}
                    canCreate={props.canCreate}
                    onCreate={props.onCreate}
                    onRename={props.onRename}
                    onDisable={props.onDisable}
                    onEnable={props.onEnable}
                    onDelete={props.onDelete}
                />
            </section>

            <section className="flex flex-col gap-3 rounded-[12px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <h2 className="m-0 text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">客户端配置</h2>
                    <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        选择正在使用的客户端，复制配置后替换 Secret
                    </span>
                </div>
                <ClientConfigPanel
                    connection={props.connection}
                    selected={props.client}
                    onSelect={props.onClientChange}
                />
            </section>
        </div>
    );
}
