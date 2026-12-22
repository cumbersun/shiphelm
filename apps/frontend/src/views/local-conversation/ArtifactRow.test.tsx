import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ArtifactRow, type ArtifactActions } from './ArtifactRow';
import type { ArtifactCandidate } from './artifactCandidates';
const api = vi.hoisted(() => ({ delete: vi.fn(), post: vi.fn(), get: vi.fn() }));
const clipboard = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ request: api }));
vi.mock('@/utils/clipboard', () => ({ copyText: clipboard }));
const file: ArtifactCandidate = { id: 'artifact', path: 'plan.md', absolutePath: '/project/docs/plan.md', change: '关联文件', status: 'unpublished' };
let actions: ArtifactActions;
let local: ReturnType<typeof vi.fn>;
beforeEach(() => {
    vi.stubGlobal('matchMedia', vi.fn().mockReturnValue({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn(), addListener: vi.fn(), removeListener: vi.fn() }));
    vi.clearAllMocks(); api.delete.mockResolvedValue({ data: { removed: true } }); clipboard.mockResolvedValue(true);
    actions = { context: { requirementID: 'req', workItemID: 'task', nodeID: 'node', taskTitle: '任务', canUpload: true }, resolve: vi.fn().mockResolvedValue({ directory: { workspace_ref: 'docs', path: '/project/docs', display_name: 'docs' }, path: 'plan.md' }), onChanged: vi.fn() };
    local = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ data: { cancelled: false, content: 'current content' } }) }); vi.stubGlobal('fetch', local);
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
async function mount(candidate = file) {
    const open = vi.fn();
    render(<ThemeProvider><QueryClientProvider client={new QueryClient({ defaultOptions: { mutations: { retry: false } } })}><ArtifactRow file={candidate} name="plan.md" actions={actions} onOpen={open} /></QueryClientProvider></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: 'plan.md的更多操作' }));
    await screen.findByRole('button', { name: candidate.status === 'published' ? '再次发布到任务文档' : '发布到任务文档' });
    expect(open).not.toHaveBeenCalled(); return open;
}
test('publication status and unavailable binding control menu actions', async () => {
    await mount({ ...file, status: 'published', unavailable: true });
    for (const name of ['再次发布到任务文档', '使用默认应用打开', '打开方式…', '另存为…', '复制文件内容', '在 Finder 中显示', '移到废纸篓']) expect(screen.getByRole('button', { name }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '删除产物记录' }).hasAttribute('disabled')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '复制路径' })); await waitFor(() => expect(clipboard).toHaveBeenCalledWith('/project/docs/plan.md')); expect(actions.resolve).not.toHaveBeenCalled();
});
test('copy content reads latest authorized file and binary content cannot be copied', async () => {
    await mount(); fireEvent.click(screen.getByRole('button', { name: '复制文件内容' }));
    await waitFor(() => expect(clipboard).toHaveBeenCalledWith('current content'));
    expect(local.mock.calls[0][0]).toContain('workspace_ref=docs&path=plan.md');
    cleanup(); await mount({ ...file, path: 'plan.pdf' }); expect(screen.getByRole('button', { name: '复制文件内容' }).hasAttribute('disabled')).toBe(true);
});
test('local reveal uses authorized reference; native cancellation leaves registration intact', async () => {
    await mount(); fireEvent.click(screen.getByRole('button', { name: '在 Finder 中显示' }));
    await waitFor(() => expect(local).toHaveBeenCalled());
    expect(JSON.parse(local.mock.calls[0][1].body)).toEqual({ action: 'reveal', workspace_ref: 'docs', path: 'plan.md' });
    await waitFor(() => expect(screen.getByRole('button', { name: 'plan.md的更多操作' }).closest('[aria-busy]')?.getAttribute('aria-busy')).toBe('false'));
    local.mockResolvedValue({ ok: true, json: async () => ({ data: { cancelled: true } }) });
    fireEvent.click(screen.getByRole('button', { name: 'plan.md的更多操作' })); fireEvent.click(await screen.findByRole('button', { name: '移到废纸篓' })); fireEvent.click(await screen.findByRole('button', { name: '确认' }));
    await waitFor(() => expect(local).toHaveBeenCalledTimes(2)); expect(api.delete).not.toHaveBeenCalled(); expect(actions.onChanged).not.toHaveBeenCalled();
});
test('delete confirmation preserves files and calls scoped record removal only', async () => {
    await mount(); fireEvent.click(screen.getByRole('button', { name: '删除产物记录' }));
    await screen.findByText('仅从会话产物列表移除此记录，本地文件和已发布的任务文档均保留。');
    fireEvent.click(screen.getByRole('button', { name: '取消' })); expect(api.delete).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'plan.md的更多操作' })); fireEvent.click(await screen.findByRole('button', { name: '删除产物记录' })); fireEvent.click(await screen.findByRole('button', { name: '确认' }));
    await waitFor(() => expect(actions.onChanged).toHaveBeenCalledOnce()); expect(api.delete).toHaveBeenCalledWith('/api/execution/work-items/task/artifacts/artifact'); expect(local).not.toHaveBeenCalled();
});
test('publish menu stages a fresh file and preserves the artifact association', async () => {
    local.mockResolvedValue({ ok: true, blob: async () => new Blob(['# Latest content'], { type: 'text/markdown' }) });
    api.post.mockResolvedValue({ data: {} });
    await mount(); fireEvent.click(screen.getByRole('button', { name: '发布到任务文档' }));
    await screen.findByRole('button', { name: '确认上传' });
    expect(api.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认上传' }));
    await waitFor(() => expect(actions.onChanged).toHaveBeenCalledOnce());
    const [url, form] = api.post.mock.calls[0];
    expect(url).toBe('/api/requirements/req/artifacts');
    expect(form.get('local_artifact_id')).toBe('artifact');
    expect(form.get('file').size).toBe(16);
});
test('trash failure never removes record; partial success retries removal without a second trash', async () => {
    await mount(); local.mockResolvedValueOnce({ ok: false, status: 503, json: async () => ({ data: { error_code: 'file_action_failed' } }) });
    fireEvent.click(screen.getByRole('button', { name: '移到废纸篓' })); fireEvent.click(await screen.findByRole('button', { name: '确认' }));
    await screen.findByRole('alert'); expect(api.delete).not.toHaveBeenCalled();
    api.delete.mockRejectedValueOnce(new Error('offline'));
    fireEvent.click(screen.getByRole('button', { name: '确认' })); await screen.findByText('文件已移到废纸篓，但记录移除失败，请重试删除产物记录');
    fireEvent.click(screen.getByRole('button', { name: '确认' })); await waitFor(() => expect(actions.onChanged).toHaveBeenCalledOnce()); expect(local).toHaveBeenCalledTimes(2); expect(api.delete).toHaveBeenCalledTimes(2);
});
