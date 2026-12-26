import type { CredentialSummary } from './credentialStatus';
import { AGENT_MCP_CREDENTIAL_LIMIT } from '@/api/agentMcpCredentialApi';

export interface McpOverviewSummaryProps {
    summary: CredentialSummary;
    /** 工具目录加载失败时传 null，显示 `--`，不影响其余统计。 */
    toolTotal: number | null;
    loading?: boolean;
}

function SummaryCell({ label, value, hint }: { label: string; value: string; hint?: string }) {
    return (
        <div className="flex min-w-0 flex-col gap-1 bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-3">
            <span className="truncate text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{label}</span>
            <span className="truncate text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{value}</span>
            {hint ? (
                <span className="truncate text-[12px] leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{hint}</span>
            ) : null}
        </div>
    );
}

export function McpOverviewSummary({ summary, toolTotal, loading }: McpOverviewSummaryProps) {
    const cells = [
        {
            label: '活跃 Token',
            value: loading ? '--' : String(summary.active),
            hint: loading ? undefined : `上限 ${summary.active} / ${AGENT_MCP_CREDENTIAL_LIMIT}`,
        },
        { label: '全部记录', value: loading ? '--' : String(summary.total) },
        { label: '已撤销', value: loading ? '--' : String(summary.revoked) },
        { label: '14 天内到期', value: loading ? '--' : String(summary.expiringSoon) },
        { label: 'MCP 工具', value: toolTotal === null ? '--' : String(toolTotal) },
    ];
    return (
        <div aria-label="运行概览" className="grid grid-cols-2 gap-px overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-line-divider-strong,var(--app-border))] md:grid-cols-3 lg:grid-cols-5">
            {cells.map((cell) => <SummaryCell key={cell.label} {...cell} />)}
        </div>
    );
}
