import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render as renderUI, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { resolveFileLink } from './fileLinks';
import { ConversationMarkdown } from './ConversationMarkdown';
import { changedFiles, ChangedFiles } from './ChangedFiles';
import { SourceFilePanel } from './SourceFilePanel';
import type { RunEvent } from './session';

const read = vi.hoisted(() => vi.fn());
vi.mock('./api', () => ({ localGet: read }));
vi.mock('@/ui', () => ({ InlineLoading: () => <span>读取中</span> }));
vi.mock('@/ui/EmptyState', () => ({ EmptyState: ({ label }: { label?: string }) => <span>{label || '暂无数据'}</span> }));
vi.mock('shiki', () => ({ codeToTokens: async (code: string) => ({ tokens: code.split('\n').map((content) => [{ content, color: 'blue' }]) }) }));
beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {} }));
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
const render = (ui: React.ReactNode) => renderUI(ui, { wrapper: ThemeProvider });

test('local paths normalize within root with line and encoded names', () => {
    expect(resolveFileLink('/repo/src/main.go:12:3', '/repo')).toEqual({ path: 'src/main.go', line: 12 });
    expect(resolveFileLink('file:///repo/a%20b.json#L2', '/repo')).toEqual({ path: 'a b.json', line: 2 });
    expect(resolveFileLink('./docs/说明.md', '/repo')).toEqual({ path: 'docs/说明.md' });
    for (const href of ['../secret', '/repository/secret', '%2e%2e/secret', 'file://remote/repo/a', 'javascript:alert(1)', '//evil/a']) {
        expect(() => resolveFileLink(href, '/repo')).toThrow();
    }
});

test('local Markdown links invoke file viewer, external links open safely, HTML never executes', () => {
    const open = vi.fn();
    const { container } = render(<ConversationMarkdown onOpenFile={open} runID="r">{'[源码](/repo/a.html) [文件](file:///repo/a.go) [网页](https://example.com) [危险](javascript:alert)\n<script>alert(1)</script>'}</ConversationMarkdown>);
    fireEvent.click(screen.getByRole('button', { name: '源码' }));
    expect(open).toHaveBeenCalledWith('/repo/a.html', 'r');
    fireEvent.click(screen.getByRole('button', { name: '文件' }));
    expect(open).toHaveBeenCalledWith('file:///repo/a.go', 'r');
    expect(screen.getByRole('link', { name: '网页' }).getAttribute('target')).toBe('_blank');
    expect(container.querySelector('script')).toBeNull();
    expect(screen.queryByRole('link', { name: '危险' })).toBeNull();
});

const fileEvent = (seq: number, path: string, extra = {}): RunEvent => ({ run_id: 'r', seq, name: 'tool_result.completed', data: { call_id: String(seq), tool_name: 'fileChange', output: JSON.stringify([{ path, diff: '@@ -1 +1 @@\n-old\n+new' }]), ...extra } });
test('file cards use completed events, deduplicate calls, expand and open files', () => {
    const events = [fileEvent(1, 'a.go'), fileEvent(1, 'a.go'), fileEvent(2, 'b.go'), fileEvent(3, 'c.go'), fileEvent(4, 'd.go'), fileEvent(5, 'failed.go', { is_error: true })];
    expect(changedFiles(events)).toHaveLength(4);
    expect(changedFiles(events)[0]).toEqual({ path: 'a.go', added: 1, removed: 1 });
    const open = vi.fn();
    render(<ChangedFiles events={events} runID="r" onOpenFile={open} />);
    expect(screen.queryByText('d.go')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /再显示 1/ }));
    fireEvent.click(screen.getByRole('button', { name: /d.go/ }));
    expect(open).toHaveBeenCalledWith('d.go', 'r');
});

const workspace = { workspace_ref: 'ref', path: '/repo', display_name: 'repo' };
test('root and nested directory skeletons do not replace parent entries and exit on error or retry', async () => {
    let finish!: (value: unknown) => void;
    let fail!: (error: Error) => void;
    read.mockImplementation(() => new Promise((resolve, reject) => { finish = resolve; fail = reject; }));
    render(<SourceFilePanel workspace={workspace} onClose={vi.fn()} />);
    expect(screen.getByRole('status', { name: '正在加载文件目录' })).toBeTruthy();
    await act(async () => { finish({ entries: [{ name: 'src', path: 'src', type: 'directory' }], truncated: false }); });
    const parent = screen.getByRole('button', { name: /src/ });
    fireEvent.click(parent);
    expect(screen.getByRole('status', { name: '正在加载子目录 src' })).toBeTruthy();
    expect(screen.queryByRole('status', { name: '正在加载文件目录' })).toBeNull();
    expect(screen.getByRole('button', { name: /src/ })).toBe(parent);
    await act(async () => { fail(new Error('directory_unavailable')); });
    expect(screen.queryByRole('status', { name: '正在加载子目录 src' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重试目录' }));
    expect(screen.getByRole('status', { name: '正在加载子目录 src' })).toBeTruthy();
    await act(async () => { finish({ entries: [], truncated: false }); });
    expect(screen.getByText('暂无数据')).toBeTruthy();
    expect(parent.getAttribute('aria-expanded')).toBe('true');
});
test('empty embedded viewer omits both bars and keeps tree control in the parent toolbar', async () => {
    read.mockImplementation(async (url: string) => url.startsWith('/files?') ? { entries: [], truncated: false } : { content: 'package main' });
    const toolbar = document.createElement('div'); document.body.appendChild(toolbar);
    const view = render(<SourceFilePanel workspace={workspace} toolbar={toolbar} hideClose onClose={vi.fn()} />);
    expect(view.container.querySelector('.cli-source-tabs')).toBeNull();
    expect(view.container.querySelector('.cli-source-breadcrumb')).toBeNull();
    const toggle = screen.getByRole('button', { name: '切换文件目录' });
    expect(toolbar.contains(toggle)).toBe(true);
    fireEvent.click(toggle); expect(toggle.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(toggle); expect(toggle.getAttribute('aria-expanded')).toBe('true');
    view.rerender(<SourceFilePanel workspace={workspace} toolbar={toolbar} hideClose request={{ path: 'a.go', requestID: 1 }} onClose={vi.fn()} />);
    await screen.findByRole('region', { name: 'a.go 源代码' });
    expect(view.container.querySelector('.cli-source-breadcrumb')?.textContent).toContain('a.go');
    fireEvent.click(screen.getByRole('button', { name: '关闭 a.go' }));
    expect(view.container.querySelector('.cli-source-tabs')).toBeNull();
    expect(view.container.querySelector('.cli-source-breadcrumb')).toBeNull();
    view.unmount(); toolbar.remove();
});
test('source panel reads via local API, preserves HTML as text, supports tabs and closing', async () => {
    read.mockImplementation(async (url: string) => url.startsWith('/files?') ? { entries: [], truncated: false } : { content: '<script>alert(1)</script>\n  原始缩进' });
    const { container, rerender } = render(<SourceFilePanel workspace={workspace} request={{ path: 'a.html', requestID: 1 }} onClose={vi.fn()} />);
    await screen.findByRole('region', { name: 'a.html 源代码' });
    expect(read).toHaveBeenCalledWith('/files/content?workspace_ref=ref&path=a.html');
    expect(container.querySelector('script')).toBeNull();
    expect(container.querySelector('iframe')).toBeNull();
    expect(container.textContent).toContain('<script>alert(1)</script>');
    expect(container.textContent).toContain('  原始缩进');
    rerender(<SourceFilePanel workspace={workspace} request={{ path: 'b.go', requestID: 2 }} onClose={vi.fn()} />);
    await screen.findByRole('region', { name: 'b.go 源代码' });
    expect(screen.getAllByRole('tab')).toHaveLength(2);
    fireEvent.click(screen.getByRole('button', { name: '关闭 b.go' }));
    await screen.findByRole('region', { name: 'a.html 源代码' });
});

test('late file responses cannot replace the active tab; read errors can retry', async () => {
    let finish: (value: { content: string }) => void = () => {};
    read.mockImplementation((url: string) => url.startsWith('/files?') ? Promise.resolve({ entries: [], truncated: false }) : url.includes('a.go') ? new Promise((resolve) => { finish = resolve; }) : Promise.reject(new Error('file_unavailable')));
    const { rerender } = render(<SourceFilePanel workspace={workspace} request={{ path: 'a.go', requestID: 1 }} onClose={vi.fn()} />);
    await waitFor(() => expect(read).toHaveBeenCalledWith('/files/content?workspace_ref=ref&path=a.go'));
    rerender(<SourceFilePanel workspace={workspace} request={{ path: 'b.go', requestID: 2 }} onClose={vi.fn()} />);
    await screen.findByRole('alert');
    finish({ content: '不应显示' });
    expect(screen.queryByText('不应显示')).toBeNull();
    read.mockResolvedValue({ content: 'package main' });
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByText('package main');
    expect(screen.getByRole('tab', { name: 'b.go' }).getAttribute('aria-selected')).toBe('true');
});

test('large text is paged with line navigation and no content editing', async () => {
    read.mockImplementation(async (url: string) => url.startsWith('/files?') ? { entries: [], truncated: false } : { content: Array.from({ length: 1001 }, (_, i) => `line-${i + 1}`).join('\n') });
    const { container } = render(<SourceFilePanel workspace={workspace} request={{ path: 'a.txt', line: 750, requestID: 1 }} onClose={vi.fn()} />);
    await screen.findByText('line-750');
    expect(container.querySelector('.cli-source-line.selected')?.textContent).toContain('line-750');
    expect(container.querySelectorAll('.cli-source-line')).toHaveLength(500);
    expect(container.querySelector('[contenteditable]')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '下一页' }));
    await screen.findByText('line-1001');
    expect(container.querySelectorAll('.cli-source-line')).toHaveLength(1);
});

test('search finds unopened paths, opens files and restores the expanded tree when cleared', async () => {
    read.mockImplementation(async (url: string) => {
        if (url.startsWith('/files/search?')) return { entries: [{ name: 'target.txt', path: 'deep/unopened/target.txt', type: 'file' }], truncated: false };
        if (url.startsWith('/files/content?')) return { content: 'searched content' };
        if (url.includes('path=src')) return { entries: [{ name: 'old.txt', path: 'src/old.txt', type: 'file' }], truncated: false };
        return { entries: [{ name: 'src', path: 'src', type: 'directory' }], truncated: false };
    });
    render(<SourceFilePanel workspace={workspace} onClose={vi.fn()} />);
    fireEvent.click(await screen.findByRole('button', { name: /src/ }));
    await screen.findByRole('button', { name: /old.txt/ });
    const search = screen.getByRole('textbox', { name: '搜索工作目录文件' });
    fireEvent.change(search, { target: { value: 'deep/unopened' } });
    fireEvent.click(await screen.findByRole('button', { name: 'deep/unopened/target.txt' }));
    await screen.findByText('searched content');
    expect(read).toHaveBeenCalledWith('/files/search?workspace_ref=ref&q=deep%2Funopened');
    expect(read).toHaveBeenCalledWith('/files/content?workspace_ref=ref&path=deep%2Funopened%2Ftarget.txt');
    fireEvent.change(search, { target: { value: '' } });
    expect(screen.queryByRole('list', { name: '文件搜索结果' })).toBeNull();
    expect(screen.getByRole('button', { name: /old.txt/ })).toBeTruthy();
});

test('search ignores stale results and supports retry after failure', async () => {
    let oldResult!: (data: unknown) => void;
    let fail = true;
    read.mockImplementation(async (url: string) => {
        if (url.includes('q=old')) return new Promise((resolve) => { oldResult = resolve; });
        if (url.includes('/files/search?')) {
            if (fail) throw new Error('offline');
            return { entries: [{ name: 'new.txt', path: 'docs/new.txt', type: 'file' }], truncated: true };
        }
        return { entries: [], truncated: false };
    });
    render(<SourceFilePanel workspace={workspace} onClose={vi.fn()} />);
    const search = screen.getByRole('textbox', { name: '搜索工作目录文件' });
    fireEvent.change(search, { target: { value: 'old' } });
    await waitFor(() => expect(oldResult).toBeTypeOf('function'));
    fireEvent.change(search, { target: { value: 'new' } });
    await screen.findByRole('button', { name: '重试搜索' });
    await act(async () => oldResult({ entries: [{ name: 'old.txt', path: 'old.txt', type: 'file' }], truncated: false }));
    expect(screen.queryByRole('button', { name: 'old.txt' })).toBeNull();
    fail = false;
    fireEvent.click(screen.getByRole('button', { name: '重试搜索' }));
    await screen.findByRole('button', { name: 'docs/new.txt' });
    expect(screen.getByText(/仅展示部分结果/)).toBeTruthy();
});

test('search results share parent folders and support collapse without loading unrelated files', async () => {
    read.mockImplementation(async (url: string) => url.startsWith('/files/search?')
        ? { entries: [
            { name: 'SKILL.md', path: '.cache/one/SKILL.md', type: 'file' },
            { name: 'SKILL.md', path: '.cache/two/SKILL.md', type: 'file' },
        ], truncated: false }
        : { entries: [], truncated: false });
    render(<SourceFilePanel workspace={workspace} onClose={vi.fn()} />);
    fireEvent.change(screen.getByRole('textbox', { name: '搜索工作目录文件' }), { target: { value: 'SKILL' } });
    const parent = await screen.findByRole('button', { name: '.cache' });
    expect(screen.getAllByRole('button', { name: '.cache' })).toHaveLength(1);
    const file = screen.getByRole('button', { name: '.cache/one/SKILL.md' });
    expect(file.textContent).toBe('SKILL.md');
    expect(file.closest('ul')?.parentElement?.querySelector('button')?.getAttribute('aria-label')).toBe('.cache/one');
    fireEvent.click(parent);
    expect(screen.queryByRole('button', { name: '.cache/one/SKILL.md' })).toBeNull();
    fireEvent.click(parent);
    expect(screen.getByRole('button', { name: '.cache/two/SKILL.md' })).toBeTruthy();
    expect(read.mock.calls.some(([url]) => String(url).includes('path=.cache'))).toBe(false);
});
