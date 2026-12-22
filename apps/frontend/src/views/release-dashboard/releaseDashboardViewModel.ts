import type { ReleaseDashboardStatus } from '@/types/releaseDashboard';

const STATUS_LABELS: Record<ReleaseDashboardStatus, string> = {
    COMPLETED: '已完成',
    PENDING: '待发布',
    OVERDUE: '已逾期',
};

/** 业务发布分布使用品牌蓝的深浅阶梯，避免多色并列。 */
const RELEASE_DISTRIBUTION_RAMP = [
    'var(--codrive-v5-release-chart-1)',
    'color-mix(in srgb, var(--codrive-v5-release-chart-1) 74%, transparent)',
    'color-mix(in srgb, var(--codrive-v5-release-chart-1) 54%, transparent)',
    'color-mix(in srgb, var(--codrive-v5-release-chart-1) 38%, transparent)',
    'color-mix(in srgb, var(--codrive-v5-release-chart-1) 26%, transparent)',
    'color-mix(in srgb, var(--codrive-v5-release-chart-1) 18%, transparent)',
] as const;

/** 发布节奏左侧竖线的业务色，以青色主题色开头。 */
const RELEASE_BUSINESS_BAR_COLORS = [
    'var(--codrive-v5-release-chart-5)',
    'var(--codrive-v5-release-chart-2)',
    'var(--codrive-v5-release-chart-3)',
    'var(--codrive-v5-release-chart-4)',
    'var(--codrive-v5-release-chart-7)',
    'var(--codrive-v5-release-chart-6)',
    'var(--codrive-v5-release-chart-1)',
] as const;
/** 所属端构成环图按 reui 饼图做多色区分，取项目已有的图表色变量；蓝、青、紫在前，红色放最后避免误读为异常。 */
const RELEASE_CLIENT_COLORS = [
    'var(--codrive-v5-release-chart-1)',
    'var(--codrive-v5-release-chart-2)',
    'var(--codrive-v5-release-chart-7)',
    'var(--codrive-v5-release-chart-3)',
    'var(--codrive-v5-release-chart-5)',
    'var(--codrive-v5-release-chart-6)',
    'var(--codrive-v5-release-chart-4)',
] as const;

const RELEASE_CLIENT_LABELS: Record<string, string> = {
    BE: '服务端',
};

const RELEASE_WEEKDAY_LABELS = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];

export function getReleaseStatusLabel(status: ReleaseDashboardStatus): string {
    return STATUS_LABELS[status];
}

export function getReleaseClientLabel(clientType: string): string {
    return RELEASE_CLIENT_LABELS[clientType] ?? clientType;
}

export function formatReleaseDrawerTitle(value?: string): string {
    if (!value) return '';
    const [year, month, day] = value.split('-').map(Number);
    if (!year || !month || !day) return '';
    const weekday = RELEASE_WEEKDAY_LABELS[new Date(Date.UTC(year, month - 1, day)).getUTCDay()];
    return `${String(month).padStart(2, '0')}/${String(day).padStart(2, '0')} ${weekday}`;
}

export function getRemainingDayItemCount(total: number): number {
    return Math.max(0, total - 2);
}

export function buildReleaseItemBorderStyle(color?: string) {
    return {
        borderWidth: 0,
        borderLeftWidth: 2,
        borderLeftStyle: 'solid' as const,
        borderLeftColor: color ?? RELEASE_BUSINESS_BAR_COLORS[0],
    };
}

export function getReleaseDayCardHeight(_weekKey: string): number {
    return 132;
}

export function getHorizontalScrollAvailability(scrollLeft: number, clientWidth: number, scrollWidth: number) {
    const maxScrollLeft = Math.max(0, scrollWidth - clientWidth);
    return {
        canScrollLeft: scrollLeft > 1,
        canScrollRight: scrollLeft < maxScrollLeft - 1,
    };
}

export function formatReleaseRatio(ratio: number): string {
    return `${Math.round(Math.max(0, ratio) * 100)}%`;
}

export function getReleaseDistributionColor(index: number): string {
    return RELEASE_DISTRIBUTION_RAMP[index % RELEASE_DISTRIBUTION_RAMP.length];
}

export function getReleaseBusinessBarColor(index: number): string {
    return RELEASE_BUSINESS_BAR_COLORS[index % RELEASE_BUSINESS_BAR_COLORS.length];
}

export function buildReleaseBusinessColorMap(items: Array<{ businessId: string }>): Map<string, string> {
    const result = new Map<string, string>();
    for (const item of items) {
        if (!result.has(item.businessId)) result.set(item.businessId, getReleaseBusinessBarColor(result.size));
    }
    return result;
}

export function serializeReleaseScopePaths(paths: string[][]): string {
    return paths.map((path) => path.map(encodeURIComponent).join('/')).join(',');
}

export function parseReleaseScopePaths(value: string): string[][] {
    if (!value.trim()) return [];
    return value.split(',').map((entry) => {
        try {
            return entry.split('/').map(decodeURIComponent).filter(Boolean);
        } catch {
            return [];
        }
    }).filter((path) => path.length > 0);
}

export function getReleaseClientColor(index: number): string {
    return RELEASE_CLIENT_COLORS[index % RELEASE_CLIENT_COLORS.length];
}

export function getReleaseDistributionWidth(count: number, total: number): number {
    if (total <= 0 || count <= 0) return 0;
    return Math.min(100, (count / total) * 100);
}
