import type { AgentMcpConnection } from '@/api/agentMcpCatalogApi';
import { AGENT_MCP_CREDENTIAL_LIMIT, type AgentMcpCredentialItem } from '@/api/agentMcpCredentialApi';
import { ClientConfigPanel } from './ClientConfigPanel';
import { CredentialList } from './CredentialList';
import type { McpClientId } from './clientPresets';

export interface ConfigTabProps {
    connection?: AgentMcpConnection | null;
    credentials: AgentMcpCredentialItem[];
    credentialsLoading?: boolean;
    credentialsError?: boolean;
    onRetryCredentials?: () => void;
    now: number;
    canCreate: boolean;
    onCreate: () => void;
    onRotate: (item: AgentMcpCredentialItem) => void;
    onRevoke: (item: AgentMcpCredentialItem) => void;
    client: McpClientId;
    onClientChange: (id: McpClientId) => void;
}

/** 接入配置顺序：个人 MCP Token 列表 → 各 IDE 客户端配置片段。 */
export function ConfigTab(props: ConfigTabProps) {
    return (
        <div className="flex flex-col gap-5">
            <section className="flex flex-col gap-3 rounded-[12px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <h2 className="m-0 text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">MCP 个人 Token</h2>
                    <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        仅展示脱敏前缀与状态；每人最多 {AGENT_MCP_CREDENTIAL_LIMIT} 个活跃 Token
                    </span>
                </div>
                <CredentialList
                    items={props.credentials}
                    loading={props.credentialsLoading}
                    error={props.credentialsError}
                    onRetry={props.onRetryCredentials}
                    now={props.now}
                    canCreate={props.canCreate}
                    onCreate={props.onCreate}
                    onRotate={props.onRotate}
                    onRevoke={props.onRevoke}
                />
            </section>

            <section className="flex flex-col gap-3 rounded-[12px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <h2 className="m-0 text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">IDE 客户端配置</h2>
                    <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        选择正在使用的 IDE，复制 ShipHelm MCP 配置并替换占位符为个人 Token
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
