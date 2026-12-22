import type { ReactNode } from 'react';
import { Button, Skeleton } from '@gate/gate-ui';
import { DeleteButton, EditButton, ROW_TEXT_ACTION_BUTTON_PROPS, Tag } from '@/ui';
import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { IconAlertTriangle, IconCircleCheck, IconCircleMinus, IconCircleX } from '@/ui/icons';
import { EmptyState } from '@/ui/EmptyState';
import type { AgentMcpCredentialItem } from '@/api/agentMcpCredentialApi';
import {
    credentialActions,
    CREDENTIAL_STATUS_LABELS,
    formatExpiry,
    hasWriteScope,
    resolveCredentialStatus,
    sortCredentials,
    type CredentialStatusKind,
} from './credentialStatus';

// 与各列表状态列一致：图标 + 12px 次级色文字。
const STATUS_ICON: Record<CredentialStatusKind, ReactNode> = {
    active: <IconCircleCheck size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-success,var(--app-success))]" aria-hidden />,
    expiring: <IconAlertTriangle size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-warning,var(--app-warning))]" aria-hidden />,
    disabled: <IconCircleMinus size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-tertiary)]" aria-hidden />,
    expired: <IconCircleX size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-error,var(--app-danger))]" aria-hidden />,
};

export interface CredentialListProps {
    items: AgentMcpCredentialItem[];
    loading?: boolean;
    now: number;
    canCreate: boolean;
    onCreate: () => void;
    onRename: (item: AgentMcpCredentialItem) => void;
    onDisable: (item: AgentMcpCredentialItem) => void;
    onEnable: (item: AgentMcpCredentialItem) => void;
    onDelete: (item: AgentMcpCredentialItem) => void;
}

/** 首屏骨架屏与真实行结构一致：三行占位，高度和列宽都不跳。 */
function CredentialListSkeleton() {
    return (
        <div className="flex flex-col">
            {[0, 1, 2].map((row) => (
                <div key={row} className="flex items-center gap-4 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-1 py-3">
                    <div className="flex min-w-[200px] flex-1 items-center gap-2 overflow-hidden">
                        <Skeleton h={16} w={80} />
                        <Skeleton h={16} w={132} />
                    </div>
                    <Skeleton h={16} w={64} />
                    <Skeleton h={16} w={72} />
                    <Skeleton h={16} w={150} />
                </div>
            ))}
        </div>
    );
}

export function CredentialList(props: CredentialListProps) {
    const { items, loading, now, canCreate, onCreate, onRename, onDisable, onEnable, onDelete } = props;

    if (loading) return <CredentialListSkeleton />;

    if (items.length === 0) {
        return (
            <div className="flex flex-col items-center gap-3 rounded-[8px] border border-dashed border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-8">
                <EmptyState label="暂无访问凭证" className="py-0" />
                <p className="m-0 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    凭证创建后 Secret 只展示一次，请先准备好安全的保存位置。
                </p>
                <Button type="primary" size="sm" disabled={!canCreate} onClick={onCreate}>创建第一个访问凭证</Button>
            </div>
        );
    }

    return (
        <div className="flex flex-col">
            {sortCredentials(items, now).map((item) => {
                const status = resolveCredentialStatus(item, now);
                const actions = credentialActions(status);
                return (
                    <div
                        key={item.id}
                        className="flex flex-wrap items-center gap-x-4 gap-y-1 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-1 py-3"
                    >
                        <div className="flex min-w-[200px] flex-1 items-center gap-2 overflow-hidden">
                            <span className="min-w-0 truncate text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">{item.name}</span>
                            <code className="min-w-0 flex-1 truncate font-mono text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{item.secret_prefix}…</code>
                        </div>
                        <Tag variant="category" tone={hasWriteScope(item.scopes) ? 'amber' : 'slate'}>
                            {hasWriteScope(item.scopes) ? '读写' : '只读'}
                        </Tag>
                        <span className="min-w-[72px]"><EntityPropertyValue icon={STATUS_ICON[status]}>{CREDENTIAL_STATUS_LABELS[status]}</EntityPropertyValue></span>
                        <span className="min-w-[150px] text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            {formatExpiry(item)}
                        </span>
                        {/* 操作直接展示，不收进「…」菜单（与空间管理等列表一致）。 */}
                        <div className="flex shrink-0 flex-nowrap items-center gap-1">
                            <EditButton aria-label={`重命名 ${item.name}`} tooltip="重命名" onClick={() => onRename(item)} />
                            {actions.disable ? <Button {...ROW_TEXT_ACTION_BUTTON_PROPS} aria-label={`禁用 ${item.name}`} onClick={() => onDisable(item)}>禁用</Button> : null}
                            {actions.enable ? <Button {...ROW_TEXT_ACTION_BUTTON_PROPS} aria-label={`重新启用 ${item.name}`} onClick={() => onEnable(item)}>重新启用</Button> : null}
                            <DeleteButton iconOnly aria-label={`删除 ${item.name}`} tooltip="删除" onClick={() => onDelete(item)} />
                        </div>
                    </div>
                );
            })}
        </div>
    );
}
