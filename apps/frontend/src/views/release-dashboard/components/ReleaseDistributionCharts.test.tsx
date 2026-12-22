import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as GateUI from '@gate/gate-ui';
import { ReleaseBusinessDistribution, ReleaseClientDonut } from './ReleaseDistributionCharts';

beforeEach(() => {
    vi.spyOn(GateUI, 'Tooltip').mockImplementation(({ children, label, opened }) => <>{children}{opened ? <div role="tooltip">{label}</div> : null}</>);
});

describe('release dashboard chart inspection', () => {
    beforeEach(() => {
        vi.spyOn(GateUI, 'Tooltip').mockImplementation(({ children, label, opened }) => <>{children}{opened ? <div role="tooltip">{label}</div> : null}</>);
    });
    const items = [
        { clientType: 'BE', count: 3, ratio: 0.75 },
        { clientType: 'WEB', count: 1, ratio: 0.25 },
    ];

    it('shows the exact series count and ratio on hover without changing the total', async () => {
        render(<ReleaseClientDonut items={items} total={4} />);
        fireEvent.mouseEnter(screen.getByRole('img', { name: '服务端：3 项，占比 75%' }));
        const tooltip = await screen.findByRole('tooltip');
        expect(tooltip.textContent).toContain('服务端');
        expect(tooltip.textContent).toContain('3');
        expect(tooltip.textContent).toContain('75%');
        fireEvent.mouseLeave(screen.getByRole('img', { name: '服务端：3 项，占比 75%' }));
        expect(screen.queryByRole('tooltip')).toBeNull();
        expect(screen.getByLabelText('所属端总计 4').textContent).toContain('4');
    });

    it('exposes chart values on keyboard focus, handles Escape and excludes zero segments', async () => {
        render(<ReleaseClientDonut items={[...items, { clientType: 'APP', count: 0, ratio: 0 }]} total={4} />);
        const segment = screen.getByRole('img', { name: 'WEB：1 项，占比 25%' });
        expect(segment.getAttribute('tabindex')).toBe('0');
        expect(screen.queryByRole('img', { name: 'APP：0 项，占比 0%' })).toBeNull();
        fireEvent.focus(segment);
        expect((await screen.findByRole('tooltip')).textContent).toContain('25%');
        fireEvent.keyDown(segment, { key: 'Escape' });
        expect(screen.queryByRole('tooltip')).toBeNull();
        expect(screen.getByLabelText('所属端总计 4').textContent).toContain('4');
    });
});


it('links the exact legend values to their segment inspection and keeps all series visible', async () => {
    vi.spyOn(GateUI, 'Tooltip').mockImplementation(({ children, label, opened }) => <>{children}{opened ? <div role="tooltip">{label}</div> : null}</>);
    render(<ReleaseClientDonut items={[{ clientType: 'BE', count: 3, ratio: 0.75 }, { clientType: 'WEB', count: 1, ratio: 0.25 }]} total={4} showLegend />);
    const legend = screen.getByLabelText('所属端明细');
    fireEvent.focus(legend.querySelector('[aria-label="WEB：1 项，占比 25%"]')!);
    expect((await screen.findByRole('tooltip')).textContent).toContain('25%');
    expect(screen.getAllByRole('img')).toHaveLength(2);
    expect(screen.getByLabelText('所属端总计 4').textContent).toContain('4');
});


it('preserves all four supplied series and total while inspecting each rounded segment', async () => {
    const items = [
        { clientType: 'WEB', count: 120, ratio: 0.28 },
        { clientType: 'APP', count: 170, ratio: 0.4 },
        { clientType: 'H5', count: 34, ratio: 0.08 },
        { clientType: 'BE', count: 102, ratio: 0.24 },
    ];
    render(<ReleaseClientDonut items={items} total={426} showLegend />);
    const segments = screen.getAllByRole('img');
    expect(segments).toHaveLength(4);
    for (const segment of segments) {
        expect(segment.querySelector('path')?.getAttribute('d')).toBeTruthy();
        expect(segment.querySelector('path')?.getAttribute('d')).not.toMatch(/NaN|undefined|Infinity/);
        fireEvent.focus(segment);
        expect(await screen.findByRole('tooltip')).toBeTruthy();
        fireEvent.blur(segment);
    }
    expect(screen.getByLabelText('所属端总计 426').textContent).toBe('426总计');
});

it('handles a single full ring, a tiny positive series and zero without creating invalid SVG', () => {
    const view = render(<ReleaseClientDonut items={[{ clientType: 'BE', count: 1000, ratio: 1 }]} total={1000} />);
    expect(screen.getByLabelText('所属端总计 1000').textContent).toBe('1,000总计');
    expect(screen.getAllByRole('img')).toHaveLength(1);
    view.rerender(<ReleaseClientDonut items={[{ clientType: 'BE', count: 999, ratio: 0.999 }, { clientType: 'WEB', count: 1, ratio: 0.001 }]} total={1000} />);
    expect(screen.getAllByRole('img')).toHaveLength(2);
    for (const segment of screen.getAllByRole('img')) expect(segment.querySelector('path')?.getAttribute('d')).not.toMatch(/NaN|undefined|Infinity/);
    view.rerender(<ReleaseClientDonut items={[]} total={0} />);
    expect(screen.queryAllByRole('img')).toHaveLength(0);
    expect(screen.getByLabelText('所属端总计 0').textContent).toBe('0总计');
});

it('shows business distribution details when hovering a bar segment or its legend row, dimming the others', async () => {
    const businesses = [
        { businessId: 'a', businessName: '业务线0010', count: 2 },
        { businessId: 'b', businessName: 'RDJ_TEST', count: 1 },
        { businessId: 'c', businessName: '烈空坐', count: 1 },
    ];
    const { container } = render(<ReleaseBusinessDistribution items={businesses} total={4} />);
    const segment = screen.getByRole('img', { name: '业务线0010：2 项，占比 50%' });
    fireEvent.mouseEnter(segment);
    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip.textContent).toContain('业务线0010');
    expect(tooltip.textContent).toContain('50%');
    expect(segment.hasAttribute('data-active')).toBe(true);
    expect(container.querySelectorAll('[data-release-business-segment][data-dimmed]').length).toBe(2);
    fireEvent.mouseLeave(segment);
    expect(screen.queryByRole('tooltip')).toBeNull();

    const legendRow = screen.getAllByLabelText('RDJ_TEST：1 项，占比 25%').find((element) => element.tagName === 'DIV')!;
    fireEvent.mouseEnter(legendRow);
    expect((await screen.findByRole('tooltip')).textContent).toContain('RDJ_TEST');
    expect(screen.getByRole('img', { name: 'RDJ_TEST：1 项，占比 25%' }).hasAttribute('data-active')).toBe(true);
    fireEvent.keyDown(legendRow, { key: 'Escape' });
    expect(screen.queryByRole('tooltip')).toBeNull();
});
