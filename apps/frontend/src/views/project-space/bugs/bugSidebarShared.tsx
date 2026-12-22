import { BUG_STATUS_LABELS, type BugStatusTagTone } from '@/components/advanced-entity/entityListTagModel';
import type { BugStatus } from '@/types/bug';
import { PROPERTY_NEUTRAL_ICON_CLASS, PROPERTY_OPTION_CLASS, PROPERTY_SEARCH_CLASS, propertyMenuProps } from '@/ui/propertyPresentation';
import { IconBug, IconCheck, IconDeviceMobile, IconEye, IconFileText, IconMinus, IconRefresh, IconTarget } from '@/ui/icons';
import { Avatar as GateAvatar } from '@gate/gate-ui';
import type { BugEnumItem } from '@/api/bugApi';
import type { BugReproducible, BugSeverity } from '@/types/bug';

/**
 * Bug 详情页与创建页右侧属性栏共用的图标、Select 配置与枚举辅助（REQ-4156 抽出，避免两处各写一份）。
 */

export const BUG_PROPERTY_SELECT_CLASS_NAMES = {
    input: '!h-[24px] !rounded-full !border-0 !bg-[var(--color-cmpt-button-soft,#f5f6f7)] !px-0 !text-[12px] !font-medium !leading-[16px] !text-[var(--detail-property-text)]',
    option: PROPERTY_OPTION_CLASS,
    dropdown: PROPERTY_SEARCH_CLASS,
} as const;
export const BUG_REQUIREMENT_SELECT_CLASS_NAMES = {
    ...BUG_PROPERTY_SELECT_CLASS_NAMES,
    input: `${BUG_PROPERTY_SELECT_CLASS_NAMES.input} !pr-14`,
} as const;
export const BUG_PROPERTY_SELECT_PROPS = {
    autoFocus: true,
    defaultDropdownOpened: true,
    size: 'xs' as const,
    h: 24,
    className: 'w-full',
    classNames: BUG_PROPERTY_SELECT_CLASS_NAMES,
    defaultArrowType: 'line' as const,
    ...propertyMenuProps('enum'),
    dropdownPosition: 'bottom-start' as const,
    withinPortal: true,
    zIndex: 1300,
} as const;

export const BUG_SEVERITY_BAR_CONFIG: Record<Exclude<BugSeverity, 'blocker'>, { activeCount: number; color: string }> = {
    critical: { activeCount: 3, color: 'var(--color-text-text-error, var(--app-danger))' },
    major: { activeCount: 2, color: 'var(--color-text-text-warning, var(--app-warning))' },
    minor: { activeCount: 1, color: 'var(--color-text-text-success, var(--app-success))' },
    trivial: { activeCount: 0, color: 'var(--color-line-divider-short-divider, var(--app-border))' },
};

export function BugSeverityIcon({ severity }: { severity: BugSeverity }) {
    if (severity === 'blocker') {
        return (
            <svg aria-hidden="true" className="size-4 text-[var(--color-text-text-error,var(--app-danger))]" viewBox="0 0 20 20" fill="none">
                <path d="M10 12.75a1.16 1.16 0 1 1 0 2.32 1.16 1.16 0 0 1 0-2.32Z" fill="currentColor" />
                <path d="M10.91 11.64H9.09V6.79h1.82v4.85Z" fill="currentColor" />
                <path d="M10 0c.33 0 .63.18.79.46l9.09 16.16a.91.91 0 0 1-.79 1.11H.91a.91.91 0 0 1-.79-1.11L9.21.46A.91.91 0 0 1 10 0ZM2.46 15.91h15.08L10 2.76 2.46 15.91Z" fill="currentColor" />
            </svg>
        );
    }

    const { activeCount, color } = BUG_SEVERITY_BAR_CONFIG[severity];
    const mutedColor = 'var(--color-line-divider-short-divider, var(--app-border))';
    const bars = [
        { left: '20%', height: '30%' },
        { left: '45%', height: '50%' },
        { left: '70%', height: '70%' },
    ];

    return (
        <span aria-hidden="true" className="relative block size-4 shrink-0">
            {bars.map((bar, index) => (
                <span
                    key={bar.left}
                    className="absolute bottom-[15%] w-[10%] rounded-full"
                    style={{
                        left: bar.left,
                        height: bar.height,
                        backgroundColor: index < activeCount ? color : mutedColor,
                    }}
                />
            ))}
        </span>
    );
}

export function BugReproducibleIcon({ reproducible }: { reproducible: BugReproducible }) {
    const Icon = reproducible === 'occasional' ? IconMinus : IconCheck;
    const colorClassName = reproducible === 'occasional'
        ? 'text-[var(--color-text-text-warning,var(--app-warning))]'
        : 'text-[var(--color-function-success,var(--app-success))]';
    return <Icon size={16} stroke={1.5} className={`shrink-0 ${colorClassName}`} aria-hidden />;
}

export function BugClientTypeIcon({ muted = false }: { muted?: boolean } = {}) {
    return <IconDeviceMobile size={16} stroke={1.5} className={muted ? 'text-[var(--color-text-text-tertiary)]' : PROPERTY_NEUTRAL_ICON_CLASS} aria-hidden />;
}

export function BugReproducibleFieldIcon({ reproducible }: { reproducible?: BugReproducible }) {
    if (reproducible) return <BugReproducibleIcon reproducible={reproducible} />;
    return <IconCheck size={16} stroke={1.5} className={PROPERTY_NEUTRAL_ICON_CLASS} aria-hidden />;
}

/** muted：行无值时图标与占位文字同色（tertiary） */
export function BugAutoSourceIcon({ muted = false }: { muted?: boolean } = {}) {
    return <IconRefresh size={16} stroke={1.5} className={muted ? 'text-[var(--color-text-text-tertiary)]' : PROPERTY_NEUTRAL_ICON_CLASS} aria-hidden />;
}

export function BugRequirementIcon({ muted = false }: { muted?: boolean } = {}) {
    return <IconFileText size={16} stroke={1.5} className={muted ? 'text-[var(--color-text-text-tertiary)]' : PROPERTY_NEUTRAL_ICON_CLASS} aria-hidden />;
}

export function BugTypeIcon({ muted = false }: { muted?: boolean } = {}) {
    return <IconBug size={16} stroke={1.5} className={muted ? 'text-[var(--color-text-text-tertiary)]' : PROPERTY_NEUTRAL_ICON_CLASS} aria-hidden />;
}

export function BugDiscoveryMethodIcon() {
    return <IconTarget size={16} stroke={1.5} className={PROPERTY_NEUTRAL_ICON_CLASS} aria-hidden />;
}

export const LEGACY_BUG_TYPE_LABELS: Record<string, string> = {
    data: '数据问题',
    render: 'UI问题',
};

export function lookupEnumLabel(
    items: BugEnumItem[] | undefined,
    key: string | undefined | null,
    fallbackLabels?: Record<string, string>,
): string {
    if (!key) return '-';
    const hit = items?.find((it) => it.key === key);
    return hit?.cnValue || fallbackLabels?.[key] || key;
}

export function toEnumOptions(items?: BugEnumItem[]) {
    return (items ?? []).map((it) => ({ value: it.key, label: it.cnValue || it.key }));
}

export function BugDiscoveryPhaseIcon() {
    return <IconEye size={16} stroke={1.5} className={PROPERTY_NEUTRAL_ICON_CLASS} aria-hidden />;
}

export type BugAssigneeDisplayUser = {
    userId: string;
    label: string;
    avatarUrl?: string;
};

export function BugAssigneeAvatarStack({ users, maxVisible = 4 }: { users: BugAssigneeDisplayUser[]; maxVisible?: number }) {
    const visibleUsers = users.slice(0, maxVisible);
    const hiddenCount = Math.max(0, users.length - visibleUsers.length);

    return (
        <span className="inline-flex min-w-0 items-center">
            {visibleUsers.map((user, index) => (
                <GateAvatar
                    key={user.userId}
                    size={16}
                    src={user.avatarUrl || null}
                    name={user.label}
                    rounded
                    autoContrast
                    className={`${index > 0 ? '!-ml-1.5' : ''} shrink-0 !border !border-solid !border-[var(--color-bg-primary,#fff)]`}
                >
                    {!user.avatarUrl && user.label.slice(0, 1)}
                </GateAvatar>
            ))}
            {hiddenCount > 0 ? (
                <span className="-ml-1.5 inline-flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full border border-solid border-[var(--color-bg-primary,#fff)] bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1 property-count">
                    +{hiddenCount}
                </span>
            ) : null}
        </span>
    );
}

/**
 * 状态图标配色与 Bug 列表标签共用同一份 tone 真源（entityListTagModel 的 BUG_STATUS_LABELS），
 * 走 --tag-status-*-fg token，避免详情页与列表页出现同状态不同色。
 */
const BUG_STATUS_ICON_TONE_CLASS: Record<BugStatusTagTone, string> = {
    success: 'text-tag-status-success-fg',
    warning: 'text-tag-status-warning-fg',
    muted: 'text-tag-status-muted-fg',
    p0: 'text-tag-priority-p0-fg',
};

export function BugStatusIcon({ status }: { status: BugStatus }) {
    const tone = BUG_STATUS_LABELS[status]?.tone ?? 'muted';
    const toneClass = BUG_STATUS_ICON_TONE_CLASS[tone];
    // 形状仍按「已解决 / 已关闭 = 勾选圆，其余 = 钟表」区分，仅颜色改为跟随 tone
    const completed = status === 'resolved' || status === 'closed';

    if (completed) {
        return (
            <span aria-hidden="true" className="flex size-5 shrink-0 items-center justify-center">
                <svg className={`size-[16px] ${toneClass}`} viewBox="0 0 16.6667 16.6667" fill="none">
                    <path d="M13.1291 6.32731L8.12012 11.3354C7.82724 11.6283 7.35182 11.6283 7.05892 11.3354L3.99984 8.27637L5.06104 7.21517L7.58952 9.74365L12.0679 5.26611L13.1291 6.32731Z" fill="currentColor" />
                    <path d="M8.33333 0C12.9357 0 16.6667 3.73096 16.6667 8.33333C16.6667 12.9357 12.9357 16.6667 8.33333 16.6667C3.73096 16.6667 0 12.9357 0 8.33333C0 3.73096 3.73096 0 8.33333 0ZM8.33333 1.49984C4.55939 1.49984 1.49984 4.55939 1.49984 8.33333C1.49984 12.1073 4.55939 15.1668 8.33333 15.1668C12.1073 15.1668 15.1668 12.1073 15.1668 8.33333C15.1668 4.55939 12.1073 1.49984 8.33333 1.49984Z" fill="currentColor" />
                </svg>
            </span>
        );
    }

    return (
        <span aria-hidden="true" className="flex size-5 shrink-0 items-center justify-center">
            <svg
                className={`size-[16px] ${toneClass}`}
                viewBox="0 0 16.6667 16.6667"
                fill="none"
            >
                <path d="M15.1668 8.33333C15.1667 4.55954 12.1072 1.50065 8.33333 1.50065C4.55965 1.50083 1.50083 4.55965 1.50065 8.33333C1.50065 12.1072 4.55954 15.1667 8.33333 15.1668C12.1073 15.1668 15.1668 12.1073 15.1668 8.33333ZM16.6667 8.33333C16.6667 12.9357 12.9357 16.6667 8.33333 16.6667C3.73111 16.6665 0 12.9356 0 8.33333C0.000176084 3.73122 3.73122 0.00017608 8.33333 0C12.9356 0 16.6665 3.73111 16.6667 8.33333Z" fill="currentColor" />
                <path d="M9.08366 4.79167V8.69792L11.6732 10.0041L10.9977 11.3436L7.99561 9.82992C7.74278 9.70242 7.58301 9.44331 7.58301 9.16016V4.79167H9.08366Z" fill="currentColor" />
            </svg>
        </span>
    );
}
