import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryViewToolbarActions } from './QueryViewToolbarActions';

beforeEach(() => vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
    addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() }))));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
vi.unmock('@gate/gate-ui');
vi.mock('./QueryViewSharePopover', () => ({ QueryViewSharePopover: () => <button>分享</button> }));

it('keeps save-as and column actions unique when both callers use the view id as their key', () => {
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
    const error = vi.spyOn(console, 'error');
    const renderToolbar = (dirty: boolean) => <ThemeProvider><QueryViewToolbarActions
        viewId="view-1" spaceId="space-1" visibility="个人可见" spaces="测试空间"
        dirty={dirty} canWrite saving={false} refreshing={false} deleting={false}
        onRefresh={vi.fn()} onSaveAs={vi.fn()} onSave={vi.fn()} onReset={vi.fn()} menu={[]}
        saveAsAction={<button key="view-1">另存为</button>}
        columns={<button key="view-1">列配置</button>} /></ThemeProvider>;
    try {
        const { rerender } = render(renderToolbar(false));
        for (const dirty of [true, false, true, false]) {
            rerender(renderToolbar(dirty));
            expect(screen.getAllByRole('button', { name: '另存为' })).toHaveLength(1);
            expect(screen.getAllByRole('button', { name: '列配置' })).toHaveLength(1);
        }
        expect(error.mock.calls.some((args) => args.some((arg) => String(arg).includes('same key')))).toBe(false);
    } finally {
        error.mockRestore();
        vi.unstubAllGlobals();
    }
});


it.each([true, false])('provides a tooltip for the custom save-as trigger (canCopy=%s)', async canCopy => {
    render(<ThemeProvider><QueryViewToolbarActions
        viewId="view-1" spaceId="space-1" visibility="个人可见" spaces="测试空间"
        dirty={false} canWrite canCopy={canCopy} saving={false} refreshing={false} deleting={false}
        onRefresh={vi.fn()} onSaveAs={vi.fn()} onSave={vi.fn()} onReset={vi.fn()} menu={[]}
        saveAsAction={<button aria-label="另存为" disabled={!canCopy}>保存图标</button>} /></ThemeProvider>);
    fireEvent.mouseEnter(screen.getByRole('button', { name: '另存为' }).parentElement!);
    expect((await screen.findByRole('tooltip')).textContent).toContain(canCopy ? '另存为' : '无创建副本权限');
});
