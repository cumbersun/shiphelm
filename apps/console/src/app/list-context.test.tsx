import { afterEach, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom';
import { App } from './index';

function HistoryControls() {
    const navigate = useNavigate();
    const { search } = useLocation();
    return (
        <>
            <output aria-label="当前查询">{search}</output>
            <button onClick={() => navigate(-1)}>后退</button>
            <button onClick={() => navigate(1)}>前进</button>
        </>
    );
}
function mount(entry: string) {
    vi.stubGlobal(
        'fetch',
        vi.fn((url: string) =>
            Promise.resolve(
                new Response(
                    JSON.stringify({
                        data: url.endsWith('/me')
                            ? {
                                  user: {
                                      id: 'admin',
                                      name: '管理员',
                                      accountLabel: 'admin',
                                  },
                                  role: 'admin',
                                  moduleKeys: [],
                                  membershipVersion: 1,
                              }
                            : { items: [], total: 60, pageSize: 20 },
                    }),
                    { headers: { 'content-type': 'application/json' } },
                ),
            ),
        ),
    );
    render(
        <MemoryRouter initialEntries={[entry]}>
            <HistoryControls />
            <App />
        </MemoryRouter>,
    );
}
afterEach(() => vi.unstubAllGlobals());
it('restores member filter and page from links and browser history', async () => {
    mount('/access?q=alice&role=member&page=2');
    const search = await screen.findByRole('textbox', { name: '搜索成员' });
    expect((search as HTMLInputElement).value).toBe('alice');
    expect(
        screen.getByRole('combobox', { name: '后台身份筛选' }).textContent,
    ).toBe('普通成员');
    await screen.findByText('2 / 3');
    await userEvent.click(screen.getByRole('button', { name: '清除' }));
    await waitFor(() =>
        expect(screen.getByLabelText('当前查询').textContent).toBe(''),
    );
    await userEvent.click(screen.getByRole('button', { name: '后退' }));
    await waitFor(() =>
        expect((search as HTMLInputElement).value).toBe('alice'),
    );
    await screen.findByText('2 / 3');
    await userEvent.click(screen.getByRole('button', { name: '前进' }));
    await waitFor(() => expect((search as HTMLInputElement).value).toBe(''));
});
it('restores audit filter fields and resets both form and URL on clear', async () => {
    mount('/audit?actorId=actor-1&from=2026-11-01T00%3A00%3A00.000Z&page=2');
    await screen.findByLabelText('操作人 ID');
    expect((screen.getByLabelText('操作人 ID') as HTMLInputElement).value).toBe(
        'actor-1',
    );
    expect(
        screen.getByLabelText('开始时间').textContent,
    ).toContain('2026-11-01 08:00');
    const apply = screen.getByRole('button', { name: '筛选' });
    expect(apply.matches(':disabled')).toBe(true);
    await userEvent.click(screen.getByRole('button', { name: '清除' }));
    await waitFor(() =>
        expect(
            (screen.getByLabelText('操作人 ID') as HTMLInputElement).value,
        ).toBe(''),
    );
    await userEvent.click(screen.getByRole('button', { name: '后退' }));
    await waitFor(() =>
        expect(
            (screen.getByLabelText('操作人 ID') as HTMLInputElement).value,
        ).toBe('actor-1'),
    );
});

it('recovers an out-of-range linked page after reading the result count', async () => {
    mount('/access?page=99');
    await screen.findByText('3 / 3');
    expect(screen.getByLabelText('当前查询').textContent).toContain('page=3');
});

it('clears unapplied member search text without removing the clear action', async () => {
    mount('/access');
    const search = await screen.findByRole('textbox', { name: '搜索成员' });
    const clear = screen.getByRole('button', { name: '清除' });
    expect(clear.matches(':disabled')).toBe(true);
    await userEvent.type(search, 'draft');
    expect(clear.matches(':disabled')).toBe(false);
    await userEvent.click(clear);
    expect((search as HTMLInputElement).value).toBe('');
    expect(screen.getByRole('button', { name: '清除' })).toBe(clear);
    expect(clear.matches(':disabled')).toBe(true);
});
it('allows clearing audit drafts before applying them', async () => {
    mount('/audit');
    await userEvent.click(await screen.findByRole('button', { name: '更多筛选' }));
    await userEvent.click(screen.getByText('按 ID 精确查询'));
    const actor = screen.getByLabelText('操作人 ID');
    const clear = screen.getByRole('button', { name: '清除' });
    expect(clear.matches(':disabled')).toBe(true);
    await userEvent.type(actor, 'draft');
    expect(clear.matches(':disabled')).toBe(false);
    await userEvent.click(clear);
    expect((actor as HTMLInputElement).value).toBe('');
    expect(clear.matches(':disabled')).toBe(true);
});

it('applies member text, identity and status together only on explicit submission', async () => {
    mount('/access');
    const search = await screen.findByRole('textbox', { name: '搜索成员' });
    await userEvent.type(search, 'alice');
    await userEvent.click(screen.getByRole('combobox', { name: '后台身份筛选' }));
    await userEvent.click(screen.getByRole('option', { name: '普通成员' }));
    await userEvent.click(screen.getByRole('combobox', { name: '访问状态筛选' }));
    await userEvent.click(screen.getByRole('option', { name: '已停用' }));
    expect(screen.getByLabelText('当前查询').textContent).toBe('');
    await userEvent.click(screen.getByRole('button', { name: '筛选' }));
    await waitFor(() => expect(screen.getByLabelText('当前查询').textContent).toBe('?q=alice&role=member&status=disabled'));
});
