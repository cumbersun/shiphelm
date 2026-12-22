import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ReleaseDashboardRequirement } from '@/types/releaseDashboard';
import { RequirementDrawerList, TodayRequirementRow } from './ReleaseDashboardPage';

vi.mock('@/ui/RightDrawer', () => ({ RightDrawer: () => null }));

const item: ReleaseDashboardRequirement = {
    id: 'requirement-1',
    requirementNo: 'RDASH-T01',
    title: '现货策略单盈亏分析',
    priority: 'P0',
    clientTypes: ['APP', 'WEB'],
    status: 'COMPLETED',
    business: { id: 'business-1', name: '现货交易' },
    productManagers: [{ userId: 'user-1', username: 'Abee-FE-RDJ', avatarUrl: '' }],
    releasedDate: '2026-09-03',
    plannedReleaseAt: 1788364800,
};

describe('release dashboard day drawer', () => {
    it('opens requirement details from the complete requirement row', () => {
        const onOpenRequirement = vi.fn();
        render(<RequirementDrawerList items={[item]} onOpenRequirement={onOpenRequirement} />);

        const row = screen.getByRole('button', { name: '查看需求 RDASH-T01 现货策略单盈亏分析' });
        expect(row.tagName).toBe('BUTTON');
        expect(row.textContent).toContain('现货策略单盈亏分析');
        expect(row.textContent).toContain('现货交易');
        expect(row.textContent).toContain('Abee-FE-RDJ');
        expect(row.className).toContain('px-2');
        expect(row.className).toContain('grid-cols-[minmax(240px,32fr)_minmax(130px,18fr)_minmax(56px,8fr)_minmax(112px,14fr)_minmax(120px,16fr)_minmax(96px,12fr)]');
        expect(row.className).toContain('hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))]');

        fireEvent.click(row);
        expect(onOpenRequirement).toHaveBeenCalledWith('requirement-1');
    });
});

describe('release dashboard today list', () => {
    it('uses the same delayed native title tooltip as the release rhythm list', () => {
        render(<TodayRequirementRow item={item} onOpen={vi.fn()} />);

        const title = screen.getByText('现货策略单盈亏分析');
        expect(title.getAttribute('title')).toBe('RDASH-T01 · 现货策略单盈亏分析');

        fireEvent.mouseEnter(title);
        expect(screen.queryByRole('tooltip')).toBeNull();
    });

    it('opens requirement details from the whole row', () => {
        const onOpen = vi.fn();
        render(<TodayRequirementRow item={item} onOpen={onOpen} />);

        const row = screen.getByRole('button', { name: '查看需求 RDASH-T01 现货策略单盈亏分析' });
        expect(row.tagName).toBe('BUTTON');
        expect(row.closest('[data-release-today-row]')?.className).toContain('px-2');
        fireEvent.click(screen.getByText('现货交易'));
        expect(onOpen).toHaveBeenLastCalledWith('requirement-1');

        fireEvent.click(row);
        expect(onOpen).toHaveBeenCalledTimes(2);
    });
});
