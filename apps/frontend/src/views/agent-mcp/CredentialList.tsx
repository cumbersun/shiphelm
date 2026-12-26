import type { ReactNode } from 'react';
import { Alert, Button, Skeleton } from '@/ui/compat';
import { ROW_TEXT_ACTION_BUTTON_PROPS, Tag } from '@/ui';
import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { IconAlertTriangle, IconCircleCheck, IconCircleMinus, IconCircleX } from '@/ui/icons';
import { EmptyState } from '@/ui/EmptyState';
import type { AgentMcpCredentialItem } from '@/api/agentMcpCredentialApi';
import {
    credentialActions,
    CREDENTIAL_STATUS_LABELS,
    formatExpiry,
    formatScopeSummary,
    resolveCredentialStatus,
    sortCredentials,
    type CredentialStatusKind,
} from './credentialStatus';

const STATUS_ICON: Record<CredentialStatusKind, ReactNode> = {
    active: <IconCircleCheck size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-success,var(--app-success))]" aria-hidden />,
    expiring: <IconAlertTriangle size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-warning,var(--app-warning))]" aria-hidden />,
    revoked: <IconCircleMinus size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-tertiary)]" aria-hidden />,
    expired: <IconCircleX size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-error,var(--app-danger))]" aria-hidden />,
};

export interface CredentialListProps {
    items: AgentMcpCredentialItem[];
    loading?: boolean;
    error?: boolean;
    onRetry?: () => void;
    now: number;
    canCreate: boolean;
    onCreate: () => void;
    onRotate: (item: AgentMcpCredentialItem) => void;
    onRevoke: (item: AgentMcpCredentialItem) => void;
}

function CredentialListSkeleton() {
    return (
        <div className="flex flex-col">
            {[0, 1, 2].map((row) => (
                <div key={row} className="flex items-center gap-4 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-1 py-3">
                    <div className="flex min-w-[200px] flex-1 items-center gap-2 overflow-hidden">
                        <Skeleton h={16} w={80} />
                        <Skeleton h={16} w={132} />
                    </div>
                    <Skeleton h={16} w={72} />
                    <Skeleton h={16} w={72} />
                    <Skeleton h={16} w={150} />
                </div>
            ))}
        </div>
    );
}

export function CredentialList(props: CredentialListProps) {
    const { items, loading, error, onRetry, now, canCreate, onCreate, onRotate, onRevoke } = props;

    if (loading) return <CredentialListSkeleton />;

    if (error) {
        return (
            <Alert type="error" title="Token 列表加载失败">
                <div className="flex flex-wrap items-center gap-3">
                    <span>请检查登录状态或网络连接后重试。</span>
                    {onRetry ? <Button type="secondary" size="sm" onClick={onRetry}>重试</Button> : null}
                </div>
            </Alert>
        );
    }

    if (items.length === 0) {
        return (
            <div className="flex flex-col items-center gap-3 rounded-[8px] border border-dashed border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-8">
                <EmptyState label="暂无 MCP 个人 Token" className="py-0" />
                <p className="m-0 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    Token 明文仅在创建或轮换成功时展示一次，请先准备好安全的保存位置。
                </p>
                <Button type="primary" size="sm" disabled={!canCreate} onClick={onCreate}>创建第一个 MCP Token</Button>
            </div>
        );
    }

    return (
        <div className="flex flex-col">
            {sortCredentials(items, now).map((item) => {
                const status = resolveCredentialStatus(item, now);
                const actions = credentialActions(status);
                const displayPrefix = item.token_prefix.endsWith('...') ? item.token_prefix : `${item.token_prefix}…`;
                return (
                    <div
                        key={item.id}
                        data-testid={`mcp-token-row-${item.id}`}
                        className="flex flex-wrap items-center gap-x-4 gap-y-1 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-1 py-3"
                    >
                        <div className="flex min-w-[200px] flex-1 items-center gap-2 overflow-hidden">
                            <span className="min-w-0 truncate text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">{item.name}</span>
                            <code className="min-w-0 flex-1 truncate font-mono text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{displayPrefix}</code>
                        </div>
                        <Tag variant="category" tone={item.space_ids.length > 0 ? 'amber' : 'slate'}>
                            {formatScopeSummary(item.space_ids)}
                        </Tag>
                        <span className="min-w-[76px]" data-status={status}>
                            <EntityPropertyValue icon={STATUS_ICON[status]}>{CREDENTIAL_STATUS_LABELS[status]}</EntityPropertyValue>
                        </span>
                        <span className="min-w-[150px] text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            到期：{formatExpiry(item)}
                        </span>
                        <div className="flex min-w-[104px] shrink-0 flex-nowrap items-center justify-end gap-1">
                            {actions.rotate ? (
                                <Button {...ROW_TEXT_ACTION_BUTTON_PROPS} aria-label={`轮换 ${item.name}`} onClick={() => onRotate(item)}>
                                    轮换
                                </Button>
                            ) : null}
                            {actions.revoke ? (
                                <Button {...ROW_TEXT_ACTION_BUTTON_PROPS} aria-label={`撤销 ${item.name}`} onClick={() => onRevoke(item)}>
                                    撤销
                                </Button>
                            ) : null}
                            {!actions.rotate && !actions.revoke ? (
                                <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">不可操作</span>
                            ) : null}
                        </div>
                    </div>
                );
            })}
        </div>
    );
}
