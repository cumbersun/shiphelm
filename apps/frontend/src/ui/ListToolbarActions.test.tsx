import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { cleanup } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import type { ReactNode } from 'react';
vi.unmock('@gate/gate-ui');
import { CreateButton } from './ListToolbarActions';

Object.defineProperty(window, 'matchMedia', { configurable: true, value: (query: string) => ({
    matches: false, media: query, onchange: null,
    addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent: () => false,
}) });
afterEach(cleanup);
function renderCreate(ui: ReactNode) { return render(<ThemeProvider>{ui}</ThemeProvider>); }
for (const size of [14, 16] as const) {
    it(`preserves the ${size}px create icon, accessible action and click handler`, () => {
        const click = vi.fn();
        renderCreate(<CreateButton iconSize={size} aria-label="新建视图" onClick={click}>新建视图</CreateButton>);
        const button = screen.getByRole('button', { name: '新建视图' });
        const icon = button.querySelector('svg')!;
        expect(icon.getAttribute('width')).toBe(String(size));
        expect(icon.getAttribute('height')).toBe(String(size));
        expect(icon.getAttribute('aria-hidden')).toBe('true');
        fireEvent.click(button);
        expect(click).toHaveBeenCalledTimes(1);
    });
}
it('keeps disabled create actions inactive', () => {
    const click = vi.fn();
    renderCreate(<CreateButton disabled onClick={click}>新建视图</CreateButton>);
    const button = screen.getByRole('button', { name: '新建视图' }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    expect(click).not.toHaveBeenCalled();
});
