import { Button } from '@gate/gate-ui';
import { IconCopy as Copy } from '@/ui/icons';
import { SectionLoading } from '@/ui';
import { copyText } from './copyText';

/**
 * MCP Endpoint 独立成块：地址来自后端配置，前端不按 hostname 推导。
 * 加载失败时只报这一块，并且不渲染任何客户端配置——宁可什么都不给，
 * 也不能让用户复制走一份连不上的配置。
 */
export interface McpEndpointPanelProps {
    endpoint?: string;
    loading?: boolean;
    error?: boolean;
    onRetry?: () => void;
}

export function McpEndpointPanel({ endpoint, loading, error, onRetry }: McpEndpointPanelProps) {
    return (
        <section className="flex flex-col gap-3 rounded-[12px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4">
            <div className="flex items-center justify-between gap-2">
                <h2 className="text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">MCP Endpoint</h2>
                <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">用于下方所有客户端配置</span>
            </div>
            {loading ? <SectionLoading height={64} /> : null}
            {!loading && error ? (
                <div className="flex flex-wrap items-center gap-3 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-3">
                    <span className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        Endpoint 加载失败，暂时无法生成客户端配置。
                    </span>
                    {onRetry ? <Button type="secondary" size="sm" onClick={onRetry}>重新加载</Button> : null}
                </div>
            ) : null}
            {!loading && !error && endpoint ? (
                <div className="flex flex-wrap items-center gap-3 rounded-[8px] bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-3">
                    <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-[13px] text-[var(--color-text-text-primary,var(--app-text))]">
                        {endpoint}
                    </code>
                    <Button
                        type="secondary"
                        size="sm"
                        leftSection={<Copy size={14} stroke={1.5} />}
                        onClick={() => void copyText(endpoint, '已复制 Endpoint')}
                    >
                        复制
                    </Button>
                </div>
            ) : null}
        </section>
    );
}
