import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import {
    buildReleaseBusinessColorMap,
    buildReleaseItemBorderStyle,
    parseReleaseScopePaths,
    serializeReleaseScopePaths,
    formatReleaseRatio,
    formatReleaseDrawerTitle,
    getReleaseBusinessBarColor,
    getReleaseDistributionColor,
    getReleaseClientColor,
    getReleaseClientLabel,
    getReleaseDayCardHeight,
    getReleaseDistributionWidth,
    getHorizontalScrollAvailability,
    getReleaseStatusLabel,
    getRemainingDayItemCount,
} from './releaseDashboardViewModel';
import { getPageTitle, getVisibleSidebarNav } from '@/views/navigation';

const releaseDashboardPageSource = readFileSync('src/views/release-dashboard/ReleaseDashboardPage.tsx', 'utf8');
const releaseDashboardApiSource = readFileSync('src/api/releaseDashboardApi.ts', 'utf8');
const navigationSource = readFileSync('src/views/navigation.tsx', 'utf8');

describe('release dashboard view model', () => {
    it('uses confirmed release status labels', () => {
        expect(getReleaseStatusLabel('COMPLETED')).toBe('已完成');
        expect(getReleaseStatusLabel('PENDING')).toBe('待发布');
        expect(getReleaseStatusLabel('OVERDUE')).toBe('已逾期');
    });

    it('displays the BE client type as server side', () => {
        expect(getReleaseClientLabel('BE')).toBe('服务端');
        expect(getReleaseClientLabel('APP')).toBe('APP');
        expect(releaseDashboardPageSource).toContain("{ value: 'BE', label: '服务端' }");
    });

    it('shows remaining items after the two previews', () => {
        expect(getRemainingDayItemCount(4)).toBe(2);
        expect(getRemainingDayItemCount(2)).toBe(0);
    });

    it('formats the server ratio without recalculating it', () => {
        expect(formatReleaseRatio(0.125)).toBe('13%');
        expect(formatReleaseRatio(0)).toBe('0%');
    });

    it('keeps the business distribution on a brand-blue ramp, independent of rhythm border colors', () => {
        const ramp = Array.from({ length: 7 }, (_, index) => getReleaseDistributionColor(index));
        expect(ramp[0]).toBe('var(--codrive-v5-release-chart-1)');
        expect(new Set(ramp.slice(0, 6)).size).toBe(6);
        expect(ramp[6]).toBe(ramp[0]);
    });

    it('uses the shared chart palette for rhythm borders, starting with the cyan theme color', () => {
        expect(Array.from({ length: 9 }, (_, index) => getReleaseBusinessBarColor(index))).toEqual([
            'var(--codrive-v5-release-chart-5)',
            'var(--codrive-v5-release-chart-2)',
            'var(--codrive-v5-release-chart-3)',
            'var(--codrive-v5-release-chart-4)',
            'var(--codrive-v5-release-chart-7)',
            'var(--codrive-v5-release-chart-6)',
            'var(--codrive-v5-release-chart-1)',
            'var(--codrive-v5-release-chart-5)',
            'var(--codrive-v5-release-chart-2)',
        ]);
    });

    it('uses the seven theme chart colors for the client pie and cycles them', () => {
        expect(Array.from({ length: 8 }, (_, index) => getReleaseClientColor(index))).toEqual([
            'var(--codrive-v5-release-chart-1)',
            'var(--codrive-v5-release-chart-2)',
            'var(--codrive-v5-release-chart-7)',
            'var(--codrive-v5-release-chart-3)',
            'var(--codrive-v5-release-chart-5)',
            'var(--codrive-v5-release-chart-6)',
            'var(--codrive-v5-release-chart-4)',
            'var(--codrive-v5-release-chart-1)',
        ]);
    });

    it('assigns one theme color to the same business in the rhythm and distribution sections', () => {
        const colors = buildReleaseBusinessColorMap([
            { businessId: 'growth' },
            { businessId: 'spot' },
            { businessId: 'growth' },
        ]);
        expect(colors.get('growth')).toBe(getReleaseBusinessBarColor(0));
        expect(colors.get('spot')).toBe(getReleaseBusinessBarColor(1));
    });

    it('round trips dashboard-only multi-level scope paths', () => {
        const paths = [['space-a', 'parent-a', 'business-a'], ['space-b', 'business-b']];
        expect(parseReleaseScopePaths(serializeReleaseScopePaths(paths))).toEqual(paths);
        expect(parseReleaseScopePaths('')).toEqual([]);
        expect(parseReleaseScopePaths('%E0%A4%A')).toEqual([]);
    });

    it('sizes business bars by their share of the two-week distribution', () => {
        expect(getReleaseDistributionWidth(5, 20)).toBe(25);
        expect(getReleaseDistributionWidth(3, 20)).toBe(15);
        expect(getReleaseDistributionWidth(1, 0)).toBe(0);
    });

    it('keeps release item decoration to a two-pixel semantic left edge', () => {
        expect(buildReleaseItemBorderStyle('business-1')).toMatchObject({
            borderWidth: 0,
            borderLeftWidth: 2,
            borderLeftStyle: 'solid',
        });
        expect(buildReleaseItemBorderStyle('var(--codrive-v5-release-chart-3)').borderLeftColor).toBe('var(--codrive-v5-release-chart-3)');
    });

    it('uses equal compact week row card heights', () => {
        expect(getReleaseDayCardHeight('CURRENT')).toBe(132);
        expect(getReleaseDayCardHeight('NEXT')).toBe(132);
    });

    it('shows horizontal rhythm controls only in directions with more content', () => {
        expect(getHorizontalScrollAvailability(0, 600, 1200)).toEqual({ canScrollLeft: false, canScrollRight: true });
        expect(getHorizontalScrollAvailability(300, 600, 1200)).toEqual({ canScrollLeft: true, canScrollRight: true });
        expect(getHorizontalScrollAvailability(600, 600, 1200)).toEqual({ canScrollLeft: true, canScrollRight: false });
        expect(getHorizontalScrollAvailability(0, 1200, 1200)).toEqual({ canScrollLeft: false, canScrollRight: false });
    });

    it('uses equal responsive widths for all seven day cards', () => {
        expect(releaseDashboardPageSource).toContain('min-w-[112px] flex-1 basis-[112px]');
        expect(releaseDashboardPageSource).not.toContain("weekKey === 'CURRENT' && index === 0 ? 184 : 200");
    });

    it('formats the day drawer title like the Figma header', () => {
        expect(formatReleaseDrawerTitle('2026-09-03')).toBe('09/03 周四');
        expect(formatReleaseDrawerTitle(undefined)).toBe('');
    });
});

describe('release dashboard navigation', () => {
    it('is visible only to dashboard-capable administrators', () => {
        const ordinary = getVisibleSidebarNav(false, { showReleaseDashboard: false });
        const spaceAdmin = getVisibleSidebarNav(false, { showReleaseDashboard: true });
        expect(ordinary.some((item) => item.key === 'group:admin-cockpit')).toBe(false);
        expect(spaceAdmin.some((item) => item.key === 'group:admin-cockpit')).toBe(true);
        expect(spaceAdmin.find((item) => item.key === 'group:admin-cockpit')?.label).toBe('管理驾驶舱');
        expect(getPageTitle('/release-dashboard')).toBe('发布看板');
    });

    it('places task metrics under the cockpit for super admins only', () => {
        const childKeys = (nav: ReturnType<typeof getVisibleSidebarNav>, group: string) =>
            nav.find((item) => item.key === group)?.children?.map((child) => child.key) ?? [];
        const superAdmin = getVisibleSidebarNav(true);
        const spaceAdmin = getVisibleSidebarNav(false, { showReleaseDashboard: true });
        expect(childKeys(superAdmin, 'group:admin-cockpit')).toEqual(['/release-dashboard', '/metrics/tasks']);
        expect(childKeys(superAdmin, 'group:system')).not.toContain('/metrics/tasks');
        expect(childKeys(spaceAdmin, 'group:admin-cockpit')).toEqual(['/release-dashboard']);
        expect(getPageTitle('/metrics/tasks')).toBe('任务度量');
    });

    it('uses the supplied work icon and keeps it theme aware', () => {
        expect(navigationSource).toContain('data-release-dashboard-nav-icon');
        // 内联为 currentColor 路径，侧栏尺寸与选中态渐变与其他菜单一致。
        expect(navigationSource).toMatch(/data-release-dashboard-nav-icon>\s*<path d="M9\.9935 1\.89618[^"]*" fill="currentColor" \/>/);
        expect(navigationSource).toContain("{ key: '/release-dashboard', label: '发布看板', icon: iconReleaseDashboard");
        expect(navigationSource).not.toContain('UserRoundCog');
    });
});

describe('release dashboard theme styles', () => {
    it('keeps multi-space dashboard filters isolated from the global sidebar space', () => {
        expect(releaseDashboardPageSource).toContain("searchParams.get('releaseScope')");
        expect(releaseDashboardPageSource).not.toContain("searchParams.get('spaceId')");
        expect(releaseDashboardApiSource).toContain("params.set('spaceIds', filters.spaceIds.join(','))");
        expect(releaseDashboardApiSource).toContain("params.set('businessIds', filters.businessIds.join(','))");
    });

    it('marks the selected day with a neutral border and a deeper gray background instead of brand blue', () => {
        expect(releaseDashboardPageSource).toContain('border-[var(--release-day-selected-border)] bg-[var(--release-day-selected-bg)]');
        expect(releaseDashboardPageSource).not.toContain('bg-[var(--color-cmpt-bluefunct-bg)]');
        expect(releaseDashboardPageSource).not.toContain('--color-bg-brand-subtle');
    });

    it('uses the compact today release list geometry shared by header and rows', () => {
        expect(releaseDashboardPageSource).toContain('grid h-10');
        expect(releaseDashboardPageSource).toContain('grid-cols-[minmax(0,1fr)_132px_56px_120px_140px_84px]');
        expect(releaseDashboardPageSource).toContain('min-w-[760px]');
        expect(releaseDashboardPageSource).toContain('<DashboardCardHeader title="今日发布"');
        expect(releaseDashboardPageSource).toContain('<DataTablePagination');
        expect(releaseDashboardPageSource).toContain('total: data.today.pagination.totalPages');
        expect(releaseDashboardPageSource).toContain("className: 'release-dashboard-today-pagination'");
    });

    it('uses the same dashboard pagination component for today and the day drawer', () => {
        expect(releaseDashboardPageSource.match(/<DataTablePagination/g)).toHaveLength(2);
        expect(releaseDashboardPageSource).toContain('total: dayQuery.data.pagination.totalPages');
        expect(releaseDashboardPageSource).toContain('value: dayQuery.data.pagination.page');
        expect(releaseDashboardPageSource).toContain("className: 'release-dashboard-today-pagination'");
        expect(releaseDashboardPageSource).not.toContain('<Pagination current={dayQuery.data.pagination.page}');
    });

    it('uses one card header component for every dashboard section', () => {
        expect(releaseDashboardPageSource.match(/<DashboardCardHeader /g)).toHaveLength(4);
        expect(releaseDashboardPageSource).not.toContain('<h2 className="m-0 mb-3 text-[16px]');
    });

    it('uses the confirmed dashboard hover, tag, separator, and scroll-edge tokens', () => {
        expect(releaseDashboardPageSource).toContain('bg-[var(--color-text-text-tips,#c4c7ca)]');
        expect(releaseDashboardPageSource).toContain('data-release-rhythm-title');
        expect(releaseDashboardPageSource).toContain('hover:text-[var(--color-text-text-brand,var(--app-accent))]');
        expect(releaseDashboardPageSource).toContain('data-release-rhythm-more');
        expect(releaseDashboardPageSource).toContain('hover:text-[var(--color-text-text-primary,var(--app-text))]');
        expect(releaseDashboardPageSource).toContain('data-release-rhythm-meta');
        expect(releaseDashboardPageSource).toContain('minHeight: getReleaseDayCardHeight(weekKey)');
        expect(releaseDashboardPageSource).toContain('data-release-scroll-mask="left"');
        expect(releaseDashboardPageSource).toContain('data-release-scroll-mask="right"');
        expect(releaseDashboardPageSource).toContain('data-release-scroll-arrow="left"');
        expect(releaseDashboardPageSource).toContain('data-release-scroll-arrow="right"');
    });

    it('renders every business line inside a fixed-height scroll region', () => {
        const chartSource = readFileSync('src/views/release-dashboard/components/ReleaseDistributionCharts.tsx', 'utf8');
        expect(chartSource).toContain('items.map((item, index) =>');
        expect(chartSource).not.toContain('items.slice(');
        expect(chartSource).toContain('data-release-business-distribution-scroll');
        expect(releaseDashboardPageSource).toContain('<ReleaseBusinessDistribution items={data.businessDistribution} total={businessDistributionTotal} />');
    });

    it('preserves the existing day drawer geometry', () => {
        expect(releaseDashboardPageSource).toContain('REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH');
        expect(releaseDashboardPageSource).toContain('width={REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH}');
        expect(releaseDashboardPageSource).not.toContain('width="min(720px, calc(100vw - 48px))"');
        expect(releaseDashboardPageSource).toContain('data-node-id="3464:429053"');
        expect(releaseDashboardPageSource).toContain('h-[50px]');
        expect(releaseDashboardPageSource).toContain('px-8 py-3');
        expect(releaseDashboardPageSource).toContain('overflow-auto px-6 py-6');
        expect(releaseDashboardPageSource).not.toContain('overflow-auto px-8 py-6');
        expect(releaseDashboardPageSource).toContain('dataNodeId="3464:429054"');
        expect(releaseDashboardPageSource).toContain('grid h-[44px] w-full grid-cols-[minmax(240px,32fr)_minmax(130px,18fr)_minmax(56px,8fr)_minmax(112px,14fr)_minmax(120px,16fr)_minmax(96px,12fr)]');
        expect(releaseDashboardPageSource).toContain('triggerNameMaxWidth={96}');
        expect(releaseDashboardPageSource).not.toContain('grid-cols-[minmax(0,1fr)_130px_40px_70px_80px_90px]');
    });

    it('keeps the day drawer open while requirement details are stacked above it', () => {
        expect(releaseDashboardPageSource).toContain('closeOnClickOutside={!requirementId}');
    });
});
