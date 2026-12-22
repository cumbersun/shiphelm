import { useState } from 'react';
import { Button } from '@gate/gate-ui';
import type { ResourcePoolGroupDimension } from '@/api/resourcePoolApi';
import { EntityDraftGroupPopover } from '@/components/advanced-entity/EntityDraftGroupPopover';
import type { EntityFieldDef } from '@/components/advanced-entity/advancedEntityTypes';
import { IconRefresh } from '@/ui/icons';

export function formatResourcePoolSyncTime(value?: string | null) {
    if (!value) return '暂无';
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return '暂无';
    const parts = new Intl.DateTimeFormat('zh-CN', {
        timeZone: 'Asia/Shanghai',
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        hourCycle: 'h23',
    }).formatToParts(date);
    const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((item) => item.type === type)?.value ?? '';
    return `${part('year')}-${part('month')}-${part('day')} ${part('hour')}:${part('minute')}`;
}

/** 工具栏右侧的通讯录同步：说明同步来源与时间，按钮手动触发一次 Lark 通讯录同步。 */
export function ResourcePoolSyncAction({
    lastSyncAt,
    syncing,
    onSync,
}: {
    lastSyncAt?: string | null;
    syncing: boolean;
    onSync: () => void;
}) {
    return (
        <div className="flex shrink-0 items-center gap-3">
            <span className="text-[12px] text-[var(--color-text-text-tertiary)]">
                Lark 通讯录每晚 23:59 自动同步 · 上次同步：{formatResourcePoolSyncTime(lastSyncAt)}
            </span>
            <Button
                type="secondary"
                size="xs"
                h={32}
                px={12}
                radius={99}
                leftSection={syncing ? undefined : <IconRefresh size={14} stroke={1.5} aria-hidden />}
                loading={syncing ? true : undefined}
                disabled={syncing}
                onClick={onSync}
            >
                {syncing ? '同步中…' : '同步通讯录'}
            </Button>
        </div>
    );
}

const GROUP_FIELDS: EntityFieldDef[] = [
    { key: 'business', label: '业务线', type: 'enum', operators: [], groupable: true },
    { key: 'role', label: '角色', type: 'enum', operators: [], groupable: true },
];

/** 分组入口与需求管理一致：工具栏「分组」按钮 + 多级分组浮层（可选业务线、角色及其顺序）。 */
export function ResourcePoolGroupingControls({
    groupBy,
    onChange,
}: {
    groupBy: ResourcePoolGroupDimension[];
    onChange: (value: ResourcePoolGroupDimension[]) => void;
}) {
    const [open, setOpen] = useState(false);
    return (
        <EntityDraftGroupPopover
            fields={GROUP_FIELDS}
            value={groupBy}
            open={open}
            onOpenChange={setOpen}
            onChange={(next) => onChange(next.filter((item): item is ResourcePoolGroupDimension => item === 'business' || item === 'role'))}
        />
    );
}
