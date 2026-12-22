import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ThemeProvider, NotificationsProvider } from '@gate/gate-ui';
import { GitChanges } from './GitChanges';
import type { GitInfo } from './GitInfoFooter';

vi.mock('@/utils/request', () => ({ request: {} }));
const clipboard = vi.hoisted(() => vi.fn().mockResolvedValue(true));
vi.mock('@/utils/clipboard', () => ({ copyText: clipboard }));
beforeEach(() => { vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } })); });
afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.clearAllMocks(); });
const workspace = { workspace_ref: 'repo', path: '/project', display_name: 'project' };
const info: GitInfo = { repository_name: 'team/project', web_url: 'https://git.example.com/team/project', branch: 'feature/git-info', detached: false, commit: { hash: 'abc123456789', short_hash: 'abc1234', subject: '展示 Git 信息' } };
const reply = (data: unknown, ok = true) => ({ ok, status: ok ? 200 : 400, json: async () => ({ data }) });
function fixture(readInfo: () => Promise<unknown> = async () => reply(info)) {
    const fetch = vi.fn(async (url: string) => url.includes('/git/info?') ? readInfo() : reply({ files: [], truncated: false, base: 'HEAD' }));
    vi.stubGlobal('fetch', fetch);
    return fetch;
}
const ui = (props: Partial<React.ComponentProps<typeof GitChanges>> = {}) => <ThemeProvider><NotificationsProvider><section className="cli-execution"><GitChanges workspace={workspace} {...props} /></section></NotificationsProvider></ThemeProvider>;

test('clean repository retains a two-row footer with safe link and copy actions', async () => {
    const fetch = fixture();
    render(ui());
    await screen.findByText('暂无未提交改动');
    const footer = await screen.findByLabelText('Git 信息');
    expect(footer.children).toHaveLength(2);
    expect(footer.closest('.cli-resource-content')).toBeNull();
    const link = screen.getByRole('link', { name: '打开仓库 team/project' });
    expect(link.getAttribute('href')).toBe(info.web_url);
    expect(link.getAttribute('rel')).toContain('noopener');
    expect(screen.getByText('· 展示 Git 信息').getAttribute('title')).toBe('展示 Git 信息');
    fireEvent.click(screen.getByRole('button', { name: '复制分支名' }));
    await waitFor(() => expect(clipboard).toHaveBeenCalledWith('feature/git-info'));
    fireEvent.click(screen.getByRole('button', { name: '复制最近提交哈希' }));
    await waitFor(() => expect(clipboard).toHaveBeenCalledWith('abc123456789'));
    expect(fetch.mock.calls.every(([url]) => url.includes('workspace_ref=repo'))).toBe(true);
});

test('refresh updates repository info and changes; tab entry and completed run also reload', async () => {
    let current = info;
    const fetch = fixture(async () => reply(current));
    const view = render(ui({ visible: false }));
    expect(fetch).not.toHaveBeenCalled();
    view.rerender(ui());
    await screen.findByText('feature/git-info');
    current = { ...info, branch: 'feature/new' };
    fireEvent.click(screen.getByRole('button', { name: '刷新 Git 信息与代码改动' }));
    await screen.findByText('feature/new');
    for (const endpoint of ['/git/info?', '/git/changes?']) expect(fetch.mock.calls.filter(([url]) => url.includes(endpoint))).toHaveLength(2);
    current = { ...info, branch: 'after-run' };
    view.rerender(ui({ revision: 'run:completed' }));
    await screen.findByText('after-run');
    view.rerender(ui({ visible: false, revision: 'run:completed' }));
    view.rerender(ui({ revision: 'run:completed' }));
    await waitFor(() => expect(fetch.mock.calls.filter(([url]) => url.includes('/git/info?'))).toHaveLength(4));
});

test('non-repository has no footer; empty local repository has branch and no commit', async () => {
    fixture(async () => reply({ error_code: 'not_git_repository' }, false));
    const view = render(ui());
    await screen.findByText('暂无未提交改动');
    expect(screen.queryByLabelText('Git 信息')).toBeNull();
    fixture(async () => reply({ ...info, web_url: '', repository_name: 'local-project', commit: null }));
    view.rerender(ui({ workspace: { ...workspace, workspace_ref: 'empty' } }));
    await screen.findByText('暂无提交');
    expect(screen.getByText('local-project')).toBeTruthy();
    expect(screen.queryByRole('link')).toBeNull();
});

test('detached HEAD uses commit identity and unsafe remote is never a link', async () => {
    fixture(async () => reply({ ...info, detached: true, branch: '', web_url: 'javascript:alert(1)' }));
    render(ui());
    await screen.findByText('游离 HEAD · abc1234');
    expect(screen.queryByRole('link')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '复制提交哈希' }));
    await waitFor(() => expect(clipboard).toHaveBeenCalledWith('abc123456789'));
});

test('workspace changes immediately remove old info and ignore late responses', async () => {
    let release!: (value: unknown) => void;
    let delayed = false;
    fixture(() => delayed ? new Promise((resolve) => { release = resolve; }) : Promise.resolve(reply(info)));
    const view = render(ui());
    await screen.findByText('feature/git-info');
    delayed = true;
    fireEvent.click(screen.getByRole('button', { name: '刷新 Git 信息与代码改动' }));
    await waitFor(() => expect(release).toBeTruthy());
    const previous = release;
    view.rerender(ui({ workspace: { ...workspace, workspace_ref: 'other' } }));
    expect(screen.queryByText('feature/git-info')).toBeNull();
    await act(async () => { previous(reply(info)); });
    expect(screen.queryByText('feature/git-info')).toBeNull();
    await act(async () => { release(reply({ ...info, branch: 'other-branch' })); });
    await screen.findByText('other-branch');
});

test('metadata failure and old Gateway allow retry without blocking the changes list', async () => {
    let current = reply({ error_code: 'not_found' }, false);
    fixture(async () => current);
    render(ui());
    await screen.findByText('当前 Gateway 尚不支持 Git 信息，请更新并重启');
    expect(screen.getByText('暂无未提交改动')).toBeTruthy();
    current = reply({ error_code: 'git_read_failed_or_too_large' }, false);
    fireEvent.click(screen.getByRole('button', { name: '重试 Git 信息' }));
    await screen.findByText('Git 信息读取失败');
    current = reply(info);
    fireEvent.click(screen.getByRole('button', { name: '重试 Git 信息' }));
    await within(await screen.findByLabelText('Git 信息')).findByText('feature/git-info');
});

test('changes use a first-load skeleton and preserve rows and expanded diff through refresh failure and recovery', async () => {
    let finish!: (value: unknown) => void;
    let patch = '@@ -0,0 +1 @@\n+old content';
    vi.stubGlobal('fetch', vi.fn(async (url: string) => url.includes('/git/info?') ? reply(info)
        : url.includes('/git/diff?') ? reply({ patch }) : new Promise((resolve) => { finish = resolve; })));
    const view = render(ui());
    expect(screen.getByRole('status', { name: '正在加载代码改动' })).toBeTruthy();
    const files = [{ path: 'a.txt', status: 'tracked', added: 1, removed: 0 }];
    await act(async () => { finish(reply({ files, truncated: false })); });
    const row = screen.getByRole('button', { name: /a.txt/ });
    fireEvent.click(row); await screen.findByText('old content');
    fireEvent.click(screen.getByRole('button', { name: '刷新 Git 信息与代码改动' }));
    expect(screen.queryByRole('status', { name: '正在加载代码改动' })).toBeNull();
    expect(screen.getByRole('button', { name: /a.txt/ })).toBe(row);
    expect(row.getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByText('old content')).toBeTruthy();
    await act(async () => { finish(reply({ error_code: 'git_read_failed_or_too_large' }, false)); });
    expect(screen.getByRole('alert').textContent).toContain('刷新失败，显示上次结果');
    expect(screen.getByText('old content')).toBeTruthy();
    patch = '@@ -0,0 +1 @@\n+new content';
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await act(async () => { finish(reply({ files, truncated: false })); });
    await screen.findByText('new content');
    expect(screen.getByRole('button', { name: /a.txt/ })).toBe(row);
    expect(screen.queryByRole('alert')).toBeNull();
    // A different repository must not inherit the previous list or late refresh.
    view.rerender(ui({ revision: 'another-run' }));
    const oldRequest = finish;
    view.rerender(ui({ workspace: { ...workspace, workspace_ref: 'new-repo' } }));
    expect(screen.queryByText('a.txt')).toBeNull();
    await act(async () => { oldRequest(reply({ files, truncated: false })); });
    expect(screen.queryByText('a.txt')).toBeNull();
    await act(async () => { finish(reply({ files: [], truncated: false })); });
    expect(screen.getByText('暂无未提交改动')).toBeTruthy();
});

test('initial Git failure removes the skeleton and retry can resolve to an empty repository', async () => {
    let finish!: (value: unknown) => void;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => url.includes('/git/info?') ? reply(info) : new Promise((resolve) => { finish = resolve; })));
    render(ui());
    await act(async () => { finish(reply({ error_code: 'not_git_repository' }, false)); });
    expect(screen.queryByRole('status', { name: '正在加载代码改动' })).toBeNull();
    expect(screen.getByRole('alert').textContent).toContain('当前工作目录不是 Git 仓库');
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(screen.getByRole('status', { name: '正在加载代码改动' })).toBeTruthy();
    await act(async () => { finish(reply({ files: [], truncated: false })); });
    expect(screen.getByText('暂无未提交改动')).toBeTruthy();
});
