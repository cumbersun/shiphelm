import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Tag } from './Tag';

describe('Tag', () => {
    it('renders status tag with success tone classes and children', () => {
        render(
            <Tag variant="status" tone="success">
                进行中
            </Tag>,
        );
        const el = screen.getByText('进行中').parentElement;
        expect(el).toBeTruthy();
        expect(el!.className).toMatch(/bg-tag-status-success-bg/);
        expect(el!.className).toMatch(/text-tag-status-success-fg/);
        expect(el!.className).toMatch(/h-tag-default/);
    });

    it('renders priority tones', () => {
        const { rerender } = render(
            <Tag variant="priority" tone="p0">
                P0
            </Tag>,
        );
        expect(screen.getByText('P0').parentElement!.className).toMatch(/bg-tag-priority-p0-bg/);

        rerender(
            <Tag variant="priority" tone="p3">
                P3
            </Tag>,
        );
        expect(screen.getByText('P3').parentElement!.className).toMatch(/bg-tag-priority-p3-bg/);
    });

    it('renders category, mono and icon variants', () => {
        const { rerender } = render(
            <Tag variant="category" tone="cyan">
                类目
            </Tag>,
        );
        expect(screen.getByText('类目').parentElement!.className).toMatch(/bg-tag-category-cyan-bg/);

        rerender(
            <Tag variant="mono" tone="brand">
                Brand
            </Tag>,
        );
        expect(screen.getByText('Brand').parentElement!.className).toMatch(/bg-tag-mono-brand-bg/);

        rerender(
            <Tag variant="icon" tone="department">
                部门
            </Tag>,
        );
        const className = screen.getByText('部门').parentElement!.className;
        expect(className).toMatch(/bg-tag-icon-department-bg/);
        expect(className).toMatch(/h-tag-icon/);
    });

    it('statusAction adds border style classes', () => {
        render(
            <Tag variant="statusAction" tone="warning">
                警告
            </Tag>,
        );
        const className = screen.getByText('警告').parentElement!.className;
        expect(className).toMatch(/border-tag-status-warning-border/);
        expect(className).toMatch(/border/);
    });

    it('merges className and renders leading/trailing icons', () => {
        render(
            <Tag
                variant="status"
                tone="muted"
                className="extra-class"
                leadingIcon={<span data-testid="lead">L</span>}
                trailingIcon={<span data-testid="trail">T</span>}
            >
                标签
            </Tag>,
        );
        expect(screen.getByText('标签').parentElement!.className).toMatch(/extra-class/);
        expect(screen.getByTestId('lead')).toBeTruthy();
        expect(screen.getByTestId('trail')).toBeTruthy();
    });

    it('renders nothing without content', () => {
        const { container, rerender } = render(
            <Tag variant="category" tone="slate" />,
        );
        expect(container.innerHTML).toBe('');

        rerender(
            <Tag variant="category" tone="slate">{null}</Tag>,
        );
        expect(container.innerHTML).toBe('');
    });

    it('throws on unsupported tone for variant', () => {
        // Call as a plain function to avoid React dev error-boundary console noise
        expect(() =>
            Tag({
                variant: 'status',
                // p0 已是受支持的状态色，使用确实非法的组合检查防护。
                // @ts-expect-error 故意模拟绕过类型检查的非法输入。
                tone: 'not-a-tone',
                children: 'bad',
            }),
        ).toThrow(/Unsupported tag tone/);
    });
});
