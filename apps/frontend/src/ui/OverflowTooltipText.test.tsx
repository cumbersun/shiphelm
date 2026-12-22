import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { OverflowTooltipText } from './OverflowTooltipText';

function mockTextWidth(scrollWidth: number, clientWidth: number) {
    const scroll = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'scrollWidth');
    const client = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'clientWidth');
    Object.defineProperty(HTMLElement.prototype, 'scrollWidth', { configurable: true, get: () => scrollWidth });
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', { configurable: true, get: () => clientWidth });
    return () => {
        if (scroll) Object.defineProperty(HTMLElement.prototype, 'scrollWidth', scroll);
        if (client) Object.defineProperty(HTMLElement.prototype, 'clientWidth', client);
    };
}

describe('OverflowTooltipText', () => {
    it('shows full text tooltip on hover when text is truncated', () => {
        const restore = mockTextWidth(300, 144);
        try {
            render(<OverflowTooltipText>【交易】CFD 能力升级专项</OverflowTooltipText>);
            fireEvent.mouseEnter(screen.getByText('【交易】CFD 能力升级专项'));
            expect(screen.getByRole('tooltip').textContent).toBe('【交易】CFD 能力升级专项');
        } finally {
            restore();
        }
    });

    it('does not show tooltip when text fits', () => {
        const restore = mockTextWidth(80, 144);
        try {
            render(<OverflowTooltipText>短项目</OverflowTooltipText>);
            fireEvent.mouseEnter(screen.getByText('短项目'));
            expect(screen.queryByRole('tooltip')).toBeNull();
        } finally {
            restore();
        }
    });

    it('applies caller typography class on the text node', () => {
        render(<OverflowTooltipText className="block truncate text-[13px]">项目</OverflowTooltipText>);
        expect(screen.getByText('项目').className).toBe('block truncate text-[13px]');
    });
});
