import { afterEach, expect, it, vi } from 'vitest';
import {
    act,
    fireEvent,
    render,
    screen,
    waitFor,
    within,
} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { App } from './index';
const me = {
    user: { id: 'admin', name: '管理员', accountLabel: 'admin' },
    role: 'admin',
    moduleKeys: [],
    membershipVersion: 1,
};
const member = {
    user: { id: 'tester', name: '测试用户', accountLabel: 'tester' },
    role: 'member',
    status: 'active',
    moduleKeys: [],
    version: 2,
    accountAvailable: true,
};
const response = (data: unknown, status = 200) =>
    new Response(
        JSON.stringify({
            data,
            message: status === 200 ? 'success' : '请求失败',
        }),
        { status, headers: { 'content-type': 'application/json' } },
    );
function setup(
    handler?: (
        url: string,
        init?: RequestInit,
    ) => Promise<Response> | undefined,
) {
    const fetch = vi.fn(
        (url: string, init?: RequestInit) =>
            handler?.(url, init) ??
            Promise.resolve(
                response(
                    url.endsWith('/me')
                        ? me
                        : url.includes('/users/search')
                          ? { items: [member.user] }
                          : {
                                items: [member],
                                total: 1,
                                page: 1,
                                pageSize: 20,
                            },
                ),
            ),
    );
    vi.stubGlobal('fetch', fetch);
    render(
        <MemoryRouter initialEntries={['/access']}>
            <App />
        </MemoryRouter>,
    );
    return fetch;
}
async function openNew() {
    await userEvent.click(
        await screen.findByRole('button', { name: '添加成员' }),
    );
    return screen.getByLabelText('选择已有用户');
}
afterEach(() => vi.unstubAllGlobals());
it('focuses the first field, protects dirty input on Escape, close and cancel, and discards only explicitly', async () => {
    setup();
    const input = await openNew();
    expect(document.activeElement).toBe(input);
    await userEvent.type(input, 'draft');
    await chooseRole('admin');
    await userEvent.keyboard('{Escape}');
    await screen.findByRole('dialog', { name: '放弃未保存的修改？' });
    await userEvent.click(screen.getByRole('button', { name: '继续填写' }));
    expect((input as HTMLInputElement).value).toBe('draft');
    expect(screen.getByLabelText('后台身份').textContent).toBe('后台管理员');
    await userEvent.click(screen.getByRole('button', { name: '取消' }));
    await userEvent.keyboard('{Escape}');
    expect(screen.getByRole('dialog', { name: '添加后台成员' })).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: '关闭' }));
    await userEvent.click(screen.getByRole('button', { name: '放弃修改' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    await openNew();
    expect(
        (screen.getByLabelText('选择已有用户') as HTMLInputElement).value,
    ).toBe('');
});
it('warns before refresh while dirty and removes the warning after discarding', async () => {
    setup();
    await userEvent.type(await openNew(), 'draft');
    const event = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
    await userEvent.click(screen.getByRole('button', { name: '取消' }));
    await userEvent.click(screen.getByRole('button', { name: '放弃修改' }));
    const clean = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(clean);
    expect(clean.defaultPrevented).toBe(false);
});
it('does not submit while searching with Enter, supports keyboard selection and clearing selection', async () => {
    const fetch = setup();
    const input = await openNew();
    await userEvent.type(input, 'test');
    await screen.findByRole('option', { name: /测试用户 tester/ });
    await userEvent.keyboard('{ArrowDown}{Enter}');
    await screen.findByText('已选择：测试用户');
    await userEvent.type(input, 'another{Enter}');
    expect(fetch.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(
        false,
    );
    await screen.findByRole('option', { name: /测试用户 tester/ });
    await userEvent.keyboard('{ArrowDown}{Enter}');
    await userEvent.click(screen.getByRole('button', { name: '清除选择' }));
    expect(
        screen.getByRole('button', { name: '保存' }).matches(':disabled'),
    ).toBe(true);
    expect(document.activeElement).toBe(input);
});
it('locks fields and all closing actions during save and shows success afterwards', async () => {
    let resolve!: (value: Response) => void;
    setup((_, init) =>
        init?.method === 'PUT'
            ? new Promise((done) => {
                  resolve = done;
              })
            : undefined,
    );
    await userEvent.click(
        await screen.findByRole('button', { name: '编辑权限' }),
    );
    await chooseRole('admin');
    await userEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(screen.getByLabelText('后台身份').matches(':disabled')).toBe(true);
    expect(
        screen.getByRole('button', { name: '关闭' }).matches(':disabled'),
    ).toBe(true);
    expect(
        screen.getByRole('button', { name: '取消' }).matches(':disabled'),
    ).toBe(true);
    await userEvent.keyboard('{Escape}');
    expect(screen.getByRole('dialog', { name: '编辑后台权限' })).toBeTruthy();
    await act(async () => resolve(response(member)));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByText('权限设置已保存')).toBeTruthy();
});
it('preserves the form when background session refresh has a transient failure', async () => {
    let offline = false;
    setup((url) =>
        offline && url.endsWith('/me')
            ? Promise.reject(new Error('offline'))
            : undefined,
    );
    const input = await openNew();
    await userEvent.type(input, 'draft');
    offline = true;
    fireEvent(window, new Event('focus'));
    await screen.findByText('暂时无法刷新登录状态，当前填写内容已保留。');
    expect(
        (screen.getByLabelText('选择已有用户') as HTMLInputElement).value,
    ).toBe('draft');
});
it('requires confirmation before switching a configured new form to an existing member', async () => {
    setup((url) =>
        url.includes('/users/search')
            ? Promise.resolve(
                  response({
                      items: [{ ...member.user, membershipStatus: 'active' }],
                  }),
              )
            : undefined,
    );
    const input = await openNew();
    await chooseRole('admin');
    await userEvent.type(input, 'test');
    await userEvent.click(
        await screen.findByRole('option', { name: /已有记录，编辑权限/ }),
    );
    await screen.findByRole('dialog', { name: '放弃未保存的修改？' });
    await userEvent.click(screen.getByRole('button', { name: '继续填写' }));
    expect(screen.getByLabelText('后台身份').textContent).toBe('后台管理员');
});
it('recovers a create conflict by editing the existing member instead of creating again', async () => {
    const fetch = setup((_, init) =>
        init?.method === 'POST'
            ? Promise.resolve(response({ reason: 'VERSION_CONFLICT' }, 409))
            : init?.method === 'PUT'
              ? Promise.resolve(response(member))
              : undefined,
    );
    await userEvent.type(await openNew(), 'test');
    await userEvent.click(
        await screen.findByRole('option', { name: /测试用户 tester/ }),
    );
    await userEvent.click(screen.getByRole('button', { name: '保存' }));
    await userEvent.click(
        await screen.findByRole('button', { name: '查询最新记录' }),
    );
    await userEvent.click(
        await screen.findByRole('button', { name: '载入最新值重新编辑' }),
    );
    await screen.findByRole('dialog', { name: '编辑后台权限' });
    await userEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() =>
        expect(
            fetch.mock.calls.filter(([, init]) => init?.method === 'PUT'),
        ).toHaveLength(1),
    );
    expect(
        fetch.mock.calls.filter(([, init]) => init?.method === 'POST'),
    ).toHaveLength(1);
});
it('does not let cancel dismiss an in-flight revoke confirmation', async () => {
    let resolve!: (value: Response) => void;
    setup((_, init) =>
        init?.method === 'PUT'
            ? new Promise((done) => {
                  resolve = done;
              })
            : undefined,
    );
    await userEvent.click(
        await screen.findByRole('button', { name: '撤销访问' }),
    );
    await userEvent.click(screen.getByRole('button', { name: '确认撤销' }));
    const dialog = screen.getByRole('dialog');
    expect(
        within(dialog)
            .getByRole('button', { name: '取消' })
            .matches(':disabled'),
    ).toBe(true);
    await userEvent.keyboard('{Escape}');
    expect(screen.getByRole('dialog')).toBe(dialog);
    await act(async () => resolve(response(member)));
});

async function chooseRole(value: 'admin' | 'member') {
    await userEvent.click(screen.getByLabelText('后台身份'));
    await userEvent.click(
        screen.getByRole('option', {
            name: value === 'admin' ? '后台管理员' : '普通成员',
        }),
    );
}

it('keeps the list mounted during refresh and provides recovery on background failure', async () => {
    let rejectRefresh: (reason: Error) => void = () => {};
    let requests = 0;
    setup((url) => {
        if (url.includes('/members?') && ++requests === 2)
            return new Promise((_, reject) => {
                rejectRefresh = reject;
            });
    });
    const rowAction = await screen.findByRole('button', { name: '编辑权限' });
    await userEvent.click(screen.getByRole('button', { name: '刷新' }));
    expect(screen.getByRole('button', { name: '编辑权限' })).toBe(rowAction);
    expect(
        screen.getByRole('button', { name: '刷新中…' }).matches(':disabled'),
    ).toBe(true);
    await act(async () => rejectRefresh(new Error('offline')));
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.getByRole('button', { name: '编辑权限' })).toBe(rowAction);
    await userEvent.click(screen.getByRole('button', { name: '重试' }));
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
});
it('distinguishes filtered empty results and clears the condition', async () => {
    setup((url) =>
        url.includes('q=missing')
            ? Promise.resolve(response({ items: [], total: 0 }))
            : undefined,
    );
    await screen.findByRole('button', { name: '编辑权限' });
    await userEvent.type(
        screen.getByRole('textbox', { name: '搜索成员' }),
        'missing',
    );
    await userEvent.click(
        screen.getByRole('button', { name: '筛选' }),
    );
    await screen.findByText('未找到匹配的成员，请调整或清除筛选');
    await userEvent.click(screen.getByRole('button', { name: '清除' }));
    await screen.findByRole('button', { name: '编辑权限' });
    expect(
        (screen.getByRole('textbox', { name: '搜索成员' }) as HTMLInputElement)
            .value,
    ).toBe('');
});
it('does not search or select while composing Chinese and supports combobox keyboard selection', async () => {
    const fetch = setup();
    const input = await openNew();
    fireEvent.compositionStart(input);
    fireEvent.change(input, { target: { value: '测试' } });
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 300));
    });
    expect(
        fetch.mock.calls.some(([url]) => url.includes('/users/search')),
    ).toBe(false);
    fireEvent.compositionEnd(input);
    await screen.findByRole('option', { name: /测试用户 tester/ });
    await userEvent.keyboard('{ArrowDown}');
    expect(input.getAttribute('aria-activedescendant')).toBe('user-option-0');
    expect(document.activeElement).toBe(input);
    await userEvent.keyboard('{Enter}');
    await screen.findByText('已选择：测试用户');
    expect(input.getAttribute('aria-expanded')).toBe('false');
});
it('restores focus to the opener after closing a sheet and handles Select with the keyboard', async () => {
    setup();
    const opener = await screen.findByRole('button', { name: '编辑权限' });
    await userEvent.click(opener);
    expect(document.activeElement).toBe(screen.getByLabelText('后台身份'));
    await userEvent.keyboard('{ArrowDown}');
    await screen.findByRole('listbox');
    await userEvent.keyboard('{End}{Enter}');
    expect(screen.getByLabelText('后台身份').textContent).toBe('后台管理员');
    await userEvent.keyboard('{Escape}');
    await userEvent.click(screen.getByRole('button', { name: '放弃修改' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() => expect(document.activeElement).toBe(opener));
});
it('prevents closing and duplicate logout requests while pending, retaining a retryable error', async () => {
    let complete: (result: Response) => void = () => {};
    const fetch = setup((url) =>
        url === '/api/auth/logout'
            ? new Promise((resolve) => {
                  complete = resolve;
              })
            : undefined,
    );
    await userEvent.click(
        await screen.findByRole('button', { name: '账号：管理员' }),
    );
    await userEvent.click(screen.getByRole('menuitem', { name: '退出登录' }));
    await userEvent.click(
        await screen.findByRole('button', { name: '确认退出' }),
    );
    await userEvent.keyboard('{Escape}');
    expect(
        screen.getByRole('button', { name: '关闭' }).matches(':disabled'),
    ).toBe(true);
    expect(
        screen.getByRole('button', { name: '取消' }).matches(':disabled'),
    ).toBe(true);
    await userEvent.click(screen.getByRole('button', { name: '正在退出…' }));
    expect(
        fetch.mock.calls.filter(([url]) => url === '/api/auth/logout'),
    ).toHaveLength(1);
    await act(async () => complete(response({}, 500)));
    await screen.findByText('退出失败，请重试');
    await userEvent.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() =>
        expect(document.activeElement).toBe(
            screen.getByRole('button', { name: '账号：管理员' }),
        ),
    );
});

it('retains grants while switching between the administrator disclosure and member choices', async () => {
    setup();
    await userEvent.click(await screen.findByRole('button', { name: '编辑权限' }));
    await userEvent.click(screen.getByRole('checkbox', { name: '帮助中心' }));
    await chooseRole('admin');
    expect(screen.queryByRole('checkbox', { name: '帮助中心' })).toBeNull();
    expect(screen.getByRole('button', { name: '降为普通成员后的模块（1）' }).getAttribute('aria-expanded')).toBe('false');
    await userEvent.click(screen.getByText('降为普通成员后的模块（1）'));
    expect((screen.getByRole('checkbox', { name: '帮助中心' }) as HTMLInputElement).checked).toBe(true);
    await chooseRole('member');
    expect((screen.getByRole('checkbox', { name: '帮助中心' }) as HTMLInputElement).checked).toBe(true);
    await userEvent.click(screen.getByRole('button', { name: '取消' }));
    await userEvent.click(screen.getByRole('button', { name: '放弃修改' }));
    expect(screen.queryByRole('dialog')).toBeNull();
});
