import { useState } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { SaveEntityViewModal } from './SaveEntityViewModal';
vi.mock('@gate/gate-ui', async (original) => ({ ...await original<object>(), showNotification: vi.fn() }));
vi.unmock('@gate/popover');
const submit = vi.fn();
const people = [{ value: 'editor', label: '协作者甲' }, { value: 'viewer', label: '成员乙' }];
function Harness() {
    const [client] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }));
    const [open, setOpen] = useState(false);
    const [error, setError] = useState<string>();
    return <ThemeProvider><QueryClientProvider client={client}>
        <SaveEntityViewModal presentation="popover" open={open} onOpenChange={setOpen} error={error}
            trigger={<button>存为视图</button>} collaboratorOptions={people}
            onCancel={() => { setOpen(false); setError(undefined); }}
            onSubmit={async (payload) => {
                setError(undefined);
                try { await submit(payload); setOpen(false); return true; }
                catch { setError('保存失败，请重试'); return false; }
            }} />
        <button>面板外</button>
    </QueryClientProvider></ThemeProvider>;
}
beforeEach(() => {
    submit.mockReset(); HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal('CSS', { escape: (value: string) => value.replace(/[^a-zA-Z0-9_-]/g, '\\$&') });
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => vi.unstubAllGlobals());
it('focuses the name, preserves collapsed drafts, and explicitly cancels without saving', async () => {
    const user = userEvent.setup(); render(<Harness />);
    const trigger = screen.getByRole('button', { name: '存为视图' });
    await user.click(trigger);
    const input = screen.getByRole('textbox', { name: '视图名称' });
    await waitFor(() => expect(document.activeElement).toBe(input));
    await user.type(input, '我的草稿'); await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger); await user.keyboard('{Enter}');
    expect(screen.getByDisplayValue('我的草稿')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '面板外' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(trigger); expect(screen.getByDisplayValue('我的草稿')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() => expect(document.activeElement).toBe(trigger)); await user.keyboard('{Enter}');
    expect((screen.getByRole('textbox', { name: '视图名称' }) as HTMLInputElement).value).toBe('');
    expect(screen.getByRole('button', { name: '保存' }).hasAttribute('disabled')).toBe(true);
    expect(submit).not.toHaveBeenCalled();
});
it('closes the people menu one layer at a time and supports keyboard navigation cards', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '存为视图' }));
    const peopleTrigger = screen.getByRole('combobox', { name: '协作者' });
    await user.click(peopleTrigger); await user.type((await screen.findAllByPlaceholderText('搜索人员'))[0], '甲');
    await user.keyboard('{Escape}');
    expect(screen.getByRole('dialog', { name: '存为视图' })).toBeTruthy();
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('combobox', { name: '协作者' })));
    const nav = screen.getByRole('radio', { name: /个人\s*添加到个人导航/ });
    nav.focus(); await user.keyboard('{ArrowRight}');
    expect((screen.getByRole('radio', { name: /空间\s*添加到空间导航/ }) as HTMLInputElement).checked).toBe(true);
    fireEvent.keyDown(nav, { key: 'Escape', isComposing: true });
    expect(screen.getByRole('dialog', { name: '存为视图' })).toBeTruthy();
    await user.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});
it('retains permission roles, removes tags without opening, and saves chosen navigation', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '存为视图' }));
    await user.type(screen.getByRole('textbox', { name: '视图名称' }), '  团队视图  ');
    await user.click(screen.getByRole('radio', { name: /指定成员/ }));
    expect(screen.getByRole('button', { name: '保存' }).hasAttribute('disabled')).toBe(true);
    await user.click(screen.getByRole('combobox', { name: '协作者' }));
    await user.click(await screen.findByRole('option', { name: '协作者甲' })); await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('option', { name: '协作者甲' })).toBeNull());
    await user.click(screen.getByRole('combobox', { name: '成员' }));
    expect((await screen.findByRole('option', { name: '协作者甲' })).hasAttribute('data-combobox-disabled')).toBe(true);
    await user.click(screen.getByRole('option', { name: '成员乙' })); await user.keyboard('{Escape}');
    screen.getByRole('button', { name: '移除成员 成员乙' }).focus(); await user.keyboard('{Enter}');
    expect(screen.queryByRole('button', { name: '移除成员 成员乙' })).toBeNull();
    expect(screen.getByRole('combobox', { name: '成员' }).getAttribute('aria-expanded')).toBe('false');
    expect(submit).not.toHaveBeenCalled();
    await user.click(screen.getByRole('radio', { name: /空间\s*添加到空间导航/ }));
    await user.click(screen.getByRole('button', { name: '保存' }));
    expect(submit).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
        name: '团队视图', visibility: 'specified', nav: { pinned: true, scope: 'space' },
        collaborators: [{ id: 'editor', type: 'user', name: '协作者甲', role: 'editor' }],
    }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});
it('locks pending submissions and preserves all inputs for retry after failure', async () => {
    let reject!: (reason: Error) => void;
    submit.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail; }));
    const user = userEvent.setup(); render(<Harness />);
    const trigger = screen.getByRole('button', { name: '存为视图' });
    await user.click(trigger); await user.type(screen.getByRole('textbox', { name: '视图名称' }), '失败重试');
    await user.click(screen.getByRole('button', { name: '保存' }));
    expect(screen.getByRole('button', { name: '保存中…' }).textContent).toContain('保存中…');
    expect(screen.getByRole('button', { name: '保存中…' }).getAttribute('aria-busy')).toBe('true');
    expect(screen.getByRole('textbox', { name: '视图名称' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '取消' }).hasAttribute('disabled')).toBe(true);
    await user.keyboard('{Escape}'); await user.click(screen.getByRole('button', { name: '面板外' }));
    expect(screen.getByRole('dialog', { name: '存为视图' })).toBeTruthy(); expect(submit).toHaveBeenCalledTimes(1);
    await act(async () => reject(new Error('offline')));
    expect(await screen.findByRole('alert')).toBeTruthy(); expect(screen.getByDisplayValue('失败重试')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull()); expect(submit).toHaveBeenCalledTimes(2);
    expect(document.activeElement).toBe(trigger); await user.click(trigger);
    expect((screen.getByRole('textbox', { name: '视图名称' }) as HTMLInputElement).value).toBe('');
});

it('supports keyboard search, option selection, layered Escape and tag removal', async () => {
    const user = userEvent.setup(); render(<Harness />);
    await user.click(screen.getByRole('button', { name: '存为视图' }));
    const trigger = screen.getByRole('combobox', { name: '协作者' });
    trigger.focus(); await user.keyboard('{Enter}');
    const search = (await screen.findAllByPlaceholderText('搜索人员'))[0];
    await user.type(search, '甲'); await user.keyboard('{ArrowDown}{Enter}');
    expect(await screen.findByRole('button', { name: '移除协作者 协作者甲' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(document.activeElement).toBe(trigger));
    await user.keyboard('{Tab}{Enter}');
    await waitFor(() => expect(screen.queryByRole('button', { name: '移除协作者 协作者甲' })).toBeNull());
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
    expect(submit).not.toHaveBeenCalled();
});
