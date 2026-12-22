import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { type ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { CreativeTopicsStatisticsPage } from './CreativeTopicsStatisticsPage';

vi.mock('@gate/gate-ui', () => {
    const Avatar = Object.assign(
        ({ name }: { name?: string }) => <span>{name}</span>,
        { Group: ({ children }: { children?: ReactNode }) => <div>{children}</div> },
    );
    return { Avatar };
});

const { useVibeShareStatisticsQuery, useVibeShareTopicsQuery } = vi.hoisted(() => ({
    useVibeShareStatisticsQuery: vi.fn(),
    useVibeShareTopicsQuery: vi.fn(),
}));

vi.mock('@/api/vibeShareApi', () => ({
    FUNCTION_CATEGORY_TONE: { FE: 'cyan' },
    useVibeShareStatisticsQuery,
    useVibeShareTopicsQuery,
}));

describe('CreativeTopicsStatisticsPage', () => {
    beforeEach(() => {
        useVibeShareStatisticsQuery.mockReturnValue({
            data: {
                metrics: { submitted: 10, delivered: 5, codrive: 2 },
                rates: { delivered: 0.5, codrive: 0.2, conversion: 0.4 },
                functions: [{
                    functionKey: 'FE',
                    metrics: { submitted: 10, delivered: 5, codrive: 2 },
                    rates: { delivered: 0.5, codrive: 0.2, conversion: 0.4 },
                }],
                funnel: ['codrive', 'submitted', 'delivered'],
                details: [],
            },
            isError: false,
            isLoading: false,
        });
        useVibeShareTopicsQuery.mockReturnValue({
            data: {
                items: [{
                    id: 'topic-1',
                    title: 'AI Agent 分享',
                    function: 'FE',
                    durationMinutes: 20,
                    speakerIds: ['user-1'],
                    speakers: [{ id: 'user-1', name: 'Abee-FE-RDJ', sortOrder: 1 }],
                }],
                total: 1,
            },
            isError: false,
            isLoading: false,
        });
    });

    it('uses the server funnel order while preserving the matching metric values', () => {
        const { container } = render(
            <MemoryRouter initialEntries={['/creative/topics-statistics?spaceId=space-1']}>
                <CreativeTopicsStatisticsPage title="议题统计" />
            </MemoryRouter>,
        );

        expect(useVibeShareStatisticsQuery).toHaveBeenCalledWith({}, { enabled: true });
        expect([...container.querySelectorAll('em')].map((element) => element.textContent)).toEqual([
            '接入Codrive', '个',
            '议题提报', '个',
            '已落地', '个',
        ]);
        const funnelShape = container.querySelector<HTMLElement>('[data-funnel-layer="outer"]');
        expect(funnelShape?.style.clipPath).toContain('20% 40%');
        expect(funnelShape?.style.clipPath).toContain('40% 0%');
    });

    it('scales the funnel cross-sections from the current stage counts', () => {
        useVibeShareStatisticsQuery.mockReturnValueOnce({
            data: {
                metrics: { submitted: 3, delivered: 1, codrive: 1 },
                rates: { delivered: 1 / 3, codrive: 1 / 3, conversion: 1 },
                functions: [],
                funnel: ['submitted', 'delivered', 'codrive'],
                details: [],
            },
            isError: false,
            isLoading: false,
        });

        const { container } = render(
            <MemoryRouter initialEntries={['/creative/topics-statistics?spaceId=space-1']}>
                <CreativeTopicsStatisticsPage title="议题统计" />
            </MemoryRouter>,
        );

        const funnelShape = container.querySelector<HTMLElement>('[data-funnel-layer="outer"]');
        expect(funnelShape?.style.clipPath).toContain('40% 33.333%');
        expect(funnelShape?.style.clipPath).toContain('80% 33.333%');
        const funnelCanvas = container.querySelector('[class*="funnelCanvas"]');
        const funnelRates = Array.from(funnelCanvas?.querySelectorAll('b') ?? []).filter((element) => element.textContent === '33%');
        expect(funnelRates).toHaveLength(2);
    });

    it('shows a collapsed zero-rate funnel when there are no submitted topics', () => {
        useVibeShareStatisticsQuery.mockReturnValueOnce({
            data: {
                metrics: { submitted: 0, delivered: 0, codrive: 0 },
                rates: { delivered: 0, codrive: 0, conversion: 0 },
                functions: [],
                funnel: ['submitted', 'delivered', 'codrive'],
                details: [],
            },
            isError: false,
            isLoading: false,
        });

        const { container } = render(
            <MemoryRouter initialEntries={['/creative/topics-statistics?spaceId=space-1']}>
                <CreativeTopicsStatisticsPage title="议题统计" />
            </MemoryRouter>,
        );

        const funnelCanvas = container.querySelector('[class*="funnelCanvas"]');
        const funnelShape = container.querySelector<HTMLElement>('[data-funnel-layer="outer"]');
        const zeroRates = Array.from(funnelCanvas?.querySelectorAll('b') ?? []).filter((element) => element.textContent === '0%');
        expect(zeroRates).toHaveLength(3);
        expect(funnelShape?.style.clipPath).toContain('0% 50%');
        expect(funnelShape?.style.clipPath).not.toMatch(/NaN|Infinity/);
    });

    it('updates the funnel title and metrics for the selected function', () => {
        useVibeShareStatisticsQuery.mockReturnValue({
            data: {
                metrics: { submitted: 3, delivered: 1, codrive: 1 },
                rates: { delivered: 1 / 3, codrive: 1 / 3, conversion: 1 },
                functions: [{
                    functionKey: 'FE',
                    metrics: { submitted: 2, delivered: 1, codrive: 0 },
                    rates: { delivered: 0.5, codrive: 0, conversion: 0 },
                }],
                funnel: ['submitted', 'delivered', 'codrive'],
                details: [],
            },
            isError: false,
            isLoading: false,
        });

        const { container } = render(
            <MemoryRouter initialEntries={['/creative/topics-statistics?spaceId=space-1']}>
                <CreativeTopicsStatisticsPage title="议题统计" />
            </MemoryRouter>,
        );

        expect(screen.getByRole('heading', { name: '全部团队议题漏斗' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: 'FE 端提报情况' }));

        expect(screen.getByRole('heading', { name: 'FE团队议题漏斗' })).toBeTruthy();
        const funnelCanvas = container.querySelector('[class*="funnelCanvas"]');
        expect(Array.from(funnelCanvas?.querySelectorAll('b') ?? []).map((element) => element.textContent)).toEqual([
            '100%', '2', '50%', '1', '0%', '0',
        ]);
        const funnelShape = container.querySelector<HTMLElement>('[data-funnel-layer="outer"]');
        expect(funnelShape?.style.clipPath).toContain('40% 25%');
        expect(funnelShape?.style.clipPath).toContain('80% 50%');
    });

    it('loads a selected team’s topic list and names the detail section for that team', () => {
        render(
            <MemoryRouter initialEntries={['/creative/topics-statistics?spaceId=space-1']}>
                <CreativeTopicsStatisticsPage title="议题统计" />
            </MemoryRouter>,
        );

        expect(screen.getByRole('heading', { name: '全部议题明细' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: 'FE 端提报情况' }));

        expect(useVibeShareTopicsQuery).toHaveBeenLastCalledWith({
            functionKey: 'FE',
        }, { enabled: true });
        expect(screen.getByRole('heading', { name: 'FE 端议题明细' })).toBeTruthy();
        expect(screen.getByText('AI Agent 分享')).toBeTruthy();

        fireEvent.click(screen.getByRole('button', { name: '全部团队' }));

        expect(useVibeShareTopicsQuery).toHaveBeenLastCalledWith({
            functionKey: undefined,
        }, { enabled: true });
        expect(screen.getByRole('heading', { name: '全部议题明细' })).toBeTruthy();
    });
});
