import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { SearchInput } from './SearchInput';

vi.unmock('@gate/gate-ui');

function Field({ loading = false, disabled = false, readOnly = false }) {
    const [value, setValue] = useState('Workflow');
    return <ThemeProvider><SearchInput aria-label="搜索需求标题" htmlType="search"
        value={value} onChange={(event) => setValue(event.target.value)}
        onClear={() => setValue('')} loading={loading} disabled={disabled} readOnly={readOnly} />
        <button>筛选</button></ThemeProvider>;
}

beforeEach(() => {
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({
        matches: false, media, onchange: null,
        addListener: vi.fn(), removeListener: vi.fn(),
        addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn(),
    })));
});
afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

describe('SearchInput with the installed Gate Input', () => {
    it('keeps the 14px search icon and exposes native search semantics', () => {
        const { container } = render(<Field />);
        expect(screen.getByRole('searchbox', { name: '搜索需求标题' })).toBeTruthy();
        const icon = container.querySelector('.tabler-icon-search');
        expect(icon?.getAttribute('width')).toBe('14');
        expect(icon?.getAttribute('stroke-width')).toBe('2');
    });
    it('supports tabbing to clear, keyboard activation, and focus return', async () => {
        const user = userEvent.setup();
        render(<Field />);
        const input = screen.getByRole('searchbox');
        await user.tab();
        expect(document.activeElement).toBe(input);
        await user.tab();
        expect(document.activeElement).toBe(screen.getByRole('button', { name: '清空搜索' }));
        await user.keyboard('{Enter}');
        expect((input as HTMLInputElement).value).toBe('');
        expect(document.activeElement).toBe(input);
        expect(screen.queryByRole('button', { name: '清空搜索' })).toBeNull();
    });
    it('keeps clear usable while loading and delays the indicator', () => {
        vi.useFakeTimers();
        const { rerender, container } = render(<Field loading />);
        expect(container.querySelector('.app-concentric-loading')).toBeNull();
        act(() => vi.advanceTimersByTime(150));
        expect(container.querySelector('.app-concentric-loading')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '清空搜索' }));
        expect((screen.getByRole('searchbox') as HTMLInputElement).value).toBe('');
        expect(document.activeElement).toBe(screen.getByRole('searchbox'));
        rerender(<Field loading={false} />);
        expect(container.querySelector('.app-concentric-loading')).toBeNull();
    });
    it.each([{ disabled: true }, { readOnly: true }])('does not offer clear when editing is unavailable: %o', (props) => {
        render(<Field {...props} />);
        expect(screen.queryByRole('button', { name: '清空搜索' })).toBeNull();
    });
});
