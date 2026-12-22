import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { CollapsibleSectionBody } from './CollapsibleSectionBody';

const preference = vi.hoisted(() => ({ reduced: false }));
vi.mock('framer-motion', async (original) => ({
    ...await original<typeof import('framer-motion')>(),
    useReducedMotion: () => preference.reduced,
}));

function Section({ initiallyCollapsed = false }) {
    const [collapsed, setCollapsed] = useState(initiallyCollapsed);
    return <section className="requirement-collapsible-section">
        <button aria-expanded={!collapsed} onClick={() => setCollapsed(value => !value)}>标题</button>
        <CollapsibleSectionBody collapsed={collapsed}>
            <input aria-label="草稿" defaultValue="保留内容" />
        </CollapsibleSectionBody>
        <div role="dialog">独立弹窗</div>
    </section>;
}

describe('CollapsibleSectionBody', () => {
    it('starts expanded without an entrance animation and allows dynamic content and overlays', async () => {
        const { container, rerender } = render(<CollapsibleSectionBody collapsed={false}><p>内容</p></CollapsibleSectionBody>);
        const body = container.querySelector<HTMLElement>('[data-collapse-body]')!;
        expect(body.style.height).toBe('auto');
        expect(body.style.opacity).toBe('1');
        await waitFor(() => expect(body.style.overflow).toBe('visible'));
        rerender(<CollapsibleSectionBody collapsed={false}><p>追加的长内容</p><button>浮层入口</button></CollapsibleSectionBody>);
        expect(body.style.height).toBe('auto');
        expect(screen.getByRole('button', { name: '浮层入口' })).toBeTruthy();
    });

    it('keeps initially collapsed content unmounted', () => {
        render(<Section initiallyCollapsed />);
        expect(screen.queryByRole('textbox')).toBeNull();
        expect(screen.getByRole('dialog')).toBeTruthy();
    });

    it('disables exiting content and restores focus before delayed unmount', async () => {
        render(<Section />);
        const input = screen.getByRole('textbox');
        input.focus();
        fireEvent.click(screen.getByRole('button'));
        expect(screen.queryByRole('textbox')).toBeNull();
        expect(input.isConnected).toBe(true);
        expect(input.closest('[inert]')).toBeTruthy();
        expect(document.activeElement).toBe(screen.getByRole('button'));
        await waitFor(() => expect(input.isConnected).toBe(false));
        expect(screen.getByRole('dialog')).toBeTruthy();
    });

    it('reverses an interrupted collapse without remounting the draft', async () => {
        render(<Section />);
        const input = screen.getByRole('textbox') as HTMLInputElement;
        fireEvent.change(input, { target: { value: '未保存的草稿' } });
        fireEvent.click(screen.getByRole('button'));
        fireEvent.click(screen.getByRole('button'));
        expect(screen.getByRole('textbox')).toBe(input);
        expect(input.value).toBe('未保存的草稿');
        expect(input.closest('[inert]')).toBeNull();
        await waitFor(() => expect(input.closest('[data-collapse-body]')?.getAttribute('style')).toContain('overflow: visible'));
    });

    it('skips the transition duration when reduced motion is requested', async () => {
        preference.reduced = true;
        try {
            render(<Section />);
            const input = screen.getByRole('textbox');
            fireEvent.click(screen.getByRole('button'));
            await waitFor(() => expect(input.isConnected).toBe(false), { timeout: 150 });
        } finally {
            preference.reduced = false;
        }
    });
});
