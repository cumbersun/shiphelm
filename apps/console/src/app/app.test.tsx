import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { App } from './index';
import type { Me, Member } from '@/lib/types';
const me: Me = {
    user: { id: 'admin', name: '管理员', accountLabel: 'admin' },
    role: 'admin',
    moduleKeys: ['help'],
    membershipVersion: 1,
};
const member: Member = {
    user: { id: 'member', name: '测试成员', accountLabel: 'tester' },
    role: 'member',
    status: 'active',
    moduleKeys: ['help'],
    version: 1,
    accountAvailable: true,
    createdAt: '2026-11-12T00:00:00Z',
    updatedAt: '2026-11-12T00:00:00Z',
};
function response(data: unknown, status = 200) {
    return new Response(
        JSON.stringify({
            data,
            message: status === 200 ? 'success' : '权限已被修改',
        }),
        { status, headers: { 'content-type': 'application/json' } },
    );
}
function mount(path = '/') {
    return render(
        <MemoryRouter initialEntries={[path]}>
            <App />
        </MemoryRouter>,
    );
}
afterEach(() => vi.unstubAllGlobals());
describe('console user journeys', () => {
    it('renders only authorized module links and guards direct administrator routes', async () => {
        vi.stubGlobal(
            'fetch',
            vi.fn().mockImplementation(() =>
                Promise.resolve(
                    response({
                        ...me,
                        role: 'member',
                        moduleKeys: ['help'],
                    }),
                ),
            ),
        );
        const view = mount('/');
        await screen.findByRole('heading', { name: '帮助中心' });
        expect(screen.queryByRole('link', { name: /人员权限/ })).toBeNull();
        expect(screen.queryByRole('link', { name: /通知公告/ })).toBeNull();
        view.unmount();
        mount('/access');
        await screen.findByRole('heading', { name: '暂无访问权限' });
        expect(screen.queryByRole('button', { name: '添加成员' })).toBeNull();
    });
    it('zero-module members get a useful home without fake metrics', async () => {
        vi.stubGlobal(
            'fetch',
            vi
                .fn()
                .mockImplementation(() =>
                    Promise.resolve(
                        response({ ...me, role: 'member', moduleKeys: [] }),
                    ),
                ),
        );
        mount();
        await screen.findByText('尚未分配业务模块');
        expect(screen.queryByText('操作记录')).toBeNull();
    });
    it('authorized placeholder has no unavailable publishing action', async () => {
        vi.stubGlobal(
            'fetch',
            vi.fn().mockImplementation(() => Promise.resolve(response(me))),
        );
        mount('/help');
        await screen.findByText('功能建设中');
        expect(screen.getByRole('link', { name: /返回后台首页/ })).toBeTruthy();
        expect(screen.queryByRole('button', { name: /发布/ })).toBeNull();
    });
    it('renders errors as retryable errors instead of empty or denied states', async () => {
        const fetch = vi
            .fn()
            .mockImplementation(() => Promise.resolve(response(null, 500)));
        vi.stubGlobal('fetch', fetch);
        mount();
        await screen.findByRole('alert');
        expect(screen.queryByText('暂无数据')).toBeNull();
        fetch.mockImplementation(() => Promise.resolve(response({ ...me, role: 'member', moduleKeys: ['help'] })));
        await userEvent.click(screen.getByRole('button', { name: '重试' }));
        await screen.findByRole('heading', { name: '帮助中心' });
    });
    it('401 preserves the requested deep link without a redirect loop', async () => {
        vi.stubGlobal(
            'fetch',
            vi
                .fn()
                .mockImplementation(() => Promise.resolve(response(null, 401))),
        );
        mount('/help?tab=guide');
        const link = await screen.findByRole('link', { name: '前往登录' });
        expect(link.getAttribute('href')).toBe(
            '/login?redirect=%2Fconsole%2Fhelp%3Ftab%3Dguide',
        );
    });
    it('edits all permissions in one versioned request and keeps conflicted input', async () => {
        const fetch = vi
            .fn()
            .mockImplementation((url: string, options?: RequestInit) => {
                if (url.endsWith('/me')) return Promise.resolve(response(me));
                if (options?.method === 'PUT')
                    return Promise.resolve(
                        response({ reason: 'VERSION_CONFLICT' }, 409),
                    );
                return Promise.resolve(
                    response({
                        items: [member],
                        total: 1,
                        page: 1,
                        pageSize: 20,
                    }),
                );
            });
        vi.stubGlobal('fetch', fetch);
        mount('/access');
        await userEvent.click(
            await screen.findByRole('button', { name: '编辑权限' }),
        );
        await chooseRole('admin');
        await userEvent.click(screen.getByRole('button', { name: '保存' }));
        await screen.findByText('权限已被修改');
        const call = fetch.mock.calls.find(
            ([, options]) => options?.method === 'PUT',
        );
        expect(JSON.parse(call![1].body)).toEqual({
            role: 'admin',
            status: 'active',
            moduleKeys: ['help'],
            expectedVersion: 1,
        });
        expect(screen.getByLabelText('后台身份').textContent).toBe(
            '后台管理员',
        );
        expect(
            (screen.getByRole('button', { name: '保存' }) as HTMLButtonElement)
                .disabled,
        ).toBe(true);
    });
    it('revocation requires confirmation then sends the retained module set', async () => {
        const fetch = vi
            .fn()
            .mockImplementation((url: string, options?: RequestInit) =>
                Promise.resolve(
                    response(
                        url.endsWith('/me')
                            ? me
                            : options?.method === 'PUT'
                              ? member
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
        mount('/access');
        await userEvent.click(
            await screen.findByRole('button', { name: '撤销访问' }),
        );
        expect(
            fetch.mock.calls.some(([, options]) => options?.method === 'PUT'),
        ).toBe(false);
        await userEvent.click(screen.getByRole('button', { name: '确认撤销' }));
        await waitFor(() =>
            expect(
                fetch.mock.calls.some(
                    ([, options]) => options?.method === 'PUT',
                ),
            ).toBe(true),
        );
        const call = fetch.mock.calls.find(
            ([, options]) => options?.method === 'PUT',
        );
        expect(JSON.parse(call![1].body).status).toBe('disabled');
    });
    it('shows immutable audit before and after snapshots', async () => {
        const audit = {
            id: 'a1',
            actorLabel: '原管理员姓名',
            targetLabel: '原成员姓名',
            action: 'member.updated',
            summary: '调整后台权限',
            source: 'web',
            createdAt: member.updatedAt,
            beforeState: {
                role: 'member',
                status: 'active',
                moduleKeys: [],
                version: 1,
            },
            afterState: {
                role: 'member',
                status: 'active',
                moduleKeys: ['help'],
                version: 2,
            },
        };
        vi.stubGlobal(
            'fetch',
            vi.fn().mockImplementation((url: string) =>
                Promise.resolve(
                    response(
                        url.endsWith('/me')
                            ? me
                            : url.endsWith('/a1')
                              ? audit
                              : {
                                    items: [audit],
                                    total: 1,
                                    page: 1,
                                    pageSize: 20,
                                },
                    ),
                ),
            ),
        );
        mount('/audit');
        await userEvent.click(
            await screen.findByRole('button', { name: '查看详情' }),
        );
        const changes = await screen.findByRole('region', { name: '权限变更' });
        expect(changes.textContent).toContain('变更前');
        expect(changes.textContent).toContain('变更后');
        expect(changes.textContent).toContain('帮助中心');
        expect(screen.getByRole('dialog').textContent).toContain('原管理员姓名');
        expect(screen.queryByRole('button', { name: '删除' })).toBeNull();
    });
});

it('creates a selected existing account with only explicit module grants', async () => {
    const fetch = vi
        .fn()
        .mockImplementation((url: string, options?: RequestInit) => {
            if (url.endsWith('/me')) return Promise.resolve(response(me));
            if (url.includes('/users/search'))
                return Promise.resolve(
                    response({ items: [member.user], total: 1 }),
                );
            if (options?.method === 'POST')
                return Promise.resolve(response(member));
            return Promise.resolve(
                response({ items: [], total: 0, page: 1, pageSize: 20 }),
            );
        });
    vi.stubGlobal('fetch', fetch);
    mount('/access');
    await userEvent.click(
        await screen.findByRole('button', { name: '添加成员' }),
    );
    await userEvent.type(screen.getByLabelText('选择已有用户'), 'tester');
    await userEvent.click(
        await screen.findByRole('option', { name: /测试成员 tester/ }),
    );
    await userEvent.click(screen.getByRole('checkbox', { name: /帮助中心/ }));
    await userEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() =>
        expect(
            fetch.mock.calls.some(([, options]) => options?.method === 'POST'),
        ).toBe(true),
    );
    expect(
        JSON.parse(
            fetch.mock.calls.find(
                ([, options]) => options?.method === 'POST',
            )![1].body,
        ),
    ).toEqual({ userId: 'member', role: 'member', moduleKeys: ['help'] });
});

it('existing users open their current record instead of creating a duplicate', async () => {
    const fetch = vi.fn().mockImplementation((url: string) =>
        Promise.resolve(
            response(
                url.endsWith('/me')
                    ? me
                    : url.includes('/users/search')
                      ? {
                            items: [
                                {
                                    ...member.user,
                                    membershipStatus: 'active',
                                },
                            ],
                            total: 1,
                        }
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
    mount('/access');
    await userEvent.click(
        await screen.findByRole('button', { name: '添加成员' }),
    );
    await userEvent.type(screen.getByLabelText('选择已有用户'), 'tester');
    await userEvent.click(
        await screen.findByRole('option', { name: /已有记录，编辑权限/ }),
    );
    await screen.findByRole('heading', { name: '编辑后台权限' });
    expect(
        (screen.getByRole('checkbox', { name: /帮助中心/ }) as HTMLInputElement)
            .checked,
    ).toBe(true);
    expect(
        fetch.mock.calls.some(([, options]) => options?.method === 'POST'),
    ).toBe(false);
});

it('self-demotion refreshes authority and removes management data', async () => {
    let current = me;
    const self = { ...member, user: me.user, role: 'admin', version: 1 };
    vi.stubGlobal(
        'fetch',
        vi.fn().mockImplementation((url: string, options?: RequestInit) => {
            if (options?.method === 'PUT') {
                current = { ...me, role: 'member', moduleKeys: [] };
                return Promise.resolve(response(self));
            }
            return Promise.resolve(
                response(
                    url.endsWith('/me')
                        ? current
                        : { items: [self], total: 1, page: 1, pageSize: 20 },
                ),
            );
        }),
    );
    mount('/access');
    await userEvent.click(
        await screen.findByRole('button', { name: '编辑权限' }),
    );
    await chooseRole('member');
    await userEvent.click(screen.getByRole('button', { name: '保存' }));
    await screen.findByRole('heading', { name: '暂无访问权限' });
    expect(screen.queryByRole('button', { name: '添加成员' })).toBeNull();
});

it('explains the shared session before signing out', async () => {
    const fetch = vi
        .fn()
        .mockImplementation((url: string) =>
            Promise.resolve(
                response(
                    url.endsWith('/me')
                        ? { reason: 'CONSOLE_ACCESS_DENIED' }
                        : null,
                    403,
                ),
            ),
        );
    vi.stubGlobal('fetch', fetch);
    mount('/');
    await userEvent.click(
        await screen.findByRole('button', { name: '退出并切换账号' }),
    );
    await screen.findByText(
        '后台与 Codrive 共用账号会话，退出后，同一浏览器中的 Codrive 也需要重新登录。',
    );
    await userEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(fetch.mock.calls.some(([url]) => url === '/api/auth/logout')).toBe(
        false,
    );
});

it('keeps the shell and selected theme while navigating to an audit page that is loading', async () => {
    const saved = new Map<string, string>();
    vi.stubGlobal('localStorage', {
        getItem: (key: string) => saved.get(key) ?? null,
        setItem: (key: string, value: string) => saved.set(key, value),
    });
    vi.stubGlobal(
        'fetch',
        vi
            .fn()
            .mockImplementation((url: string) =>
                url.endsWith('/me')
                    ? Promise.resolve(response(me))
                    : new Promise(() => {}),
            ),
    );
    mount('/');
    const account = await screen.findByRole('button', { name: /^账号：/ });
    await userEvent.click(account);
    await userEvent.click(
        await screen.findByRole('menuitem', { name: '切换到深色模式' }),
    );
    expect(document.documentElement.dataset.theme).toBe('dark');
    expect(localStorage.getItem('aicp-theme-mode')).toBe('dark');
    const auditLink = within(
        screen.getByRole('navigation', { name: '后台导航' }),
    ).getByRole('link', { name: /操作记录/ });
    await userEvent.click(auditLink);
    await screen.findByRole('status', { name: '正在加载' });
    expect(
        within(screen.getByRole('navigation', { name: '后台导航' })).getByRole(
            'link',
            { name: /操作记录/ },
        ),
    ).toBe(auditLink);
    expect(screen.getByRole('button', { name: /^账号：/ })).toBe(account);
    await userEvent.click(account);
    await userEvent.click(screen.getByRole('menuitem', { name: '切换到浅色模式' }));
    expect(document.documentElement.dataset.theme).toBe('light');
    expect(localStorage.getItem('aicp-theme-mode')).toBe('light');
});

async function chooseRole(value: 'admin' | 'member') {
    await userEvent.click(screen.getByLabelText('后台身份'));
    await userEvent.click(
        screen.getByRole('option', {
            name: value === 'admin' ? '后台管理员' : '普通成员',
        }),
    );
}
