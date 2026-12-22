import type { CredentialSummary } from './credentialStatus';
import { AGENT_MCP_CREDENTIAL_LIMIT } from '@/api/agentMcpCredentialApi';


/**
 * 五项全局统计：只表达凭证存量、风险和工具规模，不代表连接状态或调用活跃度，
 * 因此不可点击、不做筛选联动。工具数与完整目录同源，不随搜索和权限筛选变化。
 */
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
        // 总数含老的永久凭证；额度只管有到期时间的那部分，所以这里不写 n/5，避免出现 7/5 这种读起来矛盾的数字
        // 总数含永久凭证，额度只管有到期时间的那部分——两个数字必须分开写：
        // 合成 n/5 会出现 7/5 这种矛盾读数，完全不写用户又不知道还有上限这回事。
        {
            label: '全部凭证',
            value: loading ? '--' : String(summary.total),
            hint: loading ? undefined : `新建额度 ${summary.dated} / ${AGENT_MCP_CREDENTIAL_LIMIT}`,
        },
        { label: '启用中', value: loading ? '--' : String(summary.enabled) },
        { label: '读写权限', value: loading ? '--' : String(summary.readWrite) },
        { label: '14 天内到期', value: loading ? '--' : String(summary.expiringSoon) },
        { label: 'MCP 工具', value: toolTotal === null ? '--' : String(toolTotal) },
    ];
    return (
        <div aria-label="运行概览" className="grid grid-cols-2 gap-px overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-line-divider-strong,var(--app-border))] md:grid-cols-3 lg:grid-cols-5">
            {cells.map((cell) => <SummaryCell key={cell.label} {...cell} />)}
        </div>
    );
}
