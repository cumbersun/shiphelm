
import { afterEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { DocumentPreview, UpstreamDocuments, WorkflowDocumentPreviewModal } from './WorkflowDocumentPreview';
import { request } from '@/utils/request';
import { readWorkflowFile } from './localDocuments';
vi.mock('./localDocuments', () => ({ readWorkflowFile: vi.fn(), readWorkflowLocalDocument: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
test('composer frozen reference is visible before sending and opens existing content preview', async () => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    vi.mocked(request.get).mockResolvedValue({ data: { content: '# 已采纳正文' } });
    render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><UpstreamDocuments compact url="/step" materials={[{ outputRecordId: 'out', materialId: 'm', contentVersion: 'v', outputId: 'prd', sourceType: 'RUN_INLINE', sourceRunId: 'r', type: 'MARKDOWN', title: '上一步文档', selected: true }]} /></ThemeProvider></QueryClientProvider>);
    fireEvent.click(screen.getByRole('button', { name: '预览引用文档 上一步文档' }));
    await screen.findByRole('heading', { name: '已采纳正文' });
    expect(request.get).toHaveBeenCalledWith('/step/documents/content', { params: { outputRecordId: 'out', materialId: 'm', contentVersion: 'v' } });
});


test('slow preview uses document skeleton, then exposes retry after failure', async () => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    let reject!: (reason: Error) => void;
    vi.mocked(request.get).mockImplementation(() => new Promise((_resolve, fail) => { reject = fail; }));
    render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><DocumentPreview url="/step" material={{ outputRecordId: 'out', materialId: 'slow', contentVersion: 'v', outputId: 'prd', sourceType: 'RUN_INLINE', sourceRunId: 'r', type: 'MARKDOWN', title: '方案', selected: true }} /></ThemeProvider></QueryClientProvider>);
    expect(await screen.findByRole('status', { name: '正在读取文档' })).toBeTruthy();
    reject(new Error('读取失败'));
    await screen.findByRole('button', { name: '重试' });
    expect(screen.queryByRole('status', { name: '正在读取文档' })).toBeNull();
    vi.mocked(request.get).mockResolvedValue({ data: { content: '# 恢复后的正文' } });
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByRole('heading', { name: '恢复后的正文' });
});

const material = { outputRecordId: 'out', materialId: 'm', contentVersion: 'v', outputId: 'prd', sourceType: 'RUN_INLINE' as const, sourceRunId: 'r', type: 'MARKDOWN' as const, title: '设计方案', selected: true };
function mountModal() {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    const onClose = vi.fn();
    render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><WorkflowDocumentPreviewModal url="/step" material={material} onClose={onClose} /></ThemeProvider></QueryClientProvider>);
    return onClose;
}
test('shared modal offers fullscreen, download and close and keeps retry inside the modal', async () => {
    let reject!: (reason: Error) => void;
    vi.mocked(request.get).mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail; }));
    const onClose = mountModal();
    expect(await screen.findByRole('status', { name: '正在读取文档' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '下载文件' }).hasAttribute('disabled')).toBe(true);
    await act(async () => reject(new Error('读取失败')));
    await screen.findByRole('alert');
    vi.mocked(request.get).mockResolvedValue({ data: { content: '# 方案内容' } });
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByRole('heading', { name: '方案内容' });
    expect(screen.getByRole('button', { name: '下载文件' }).hasAttribute('disabled')).toBe(false);
    expect(screen.queryByRole('button', { name: '编辑文档' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '全屏预览' }));
    expect(screen.getByRole('button', { name: '退出全屏' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '退出全屏' }));
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    await waitFor(() => expect(onClose).toHaveBeenCalledOnce());
});

test('local binary download uses the original file and does not send bytes to the platform', async () => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    const blob = new Blob(['original binary']);
    vi.mocked(readWorkflowFile).mockResolvedValue({ blob } as Awaited<ReturnType<typeof readWorkflowFile>>);
    const create = vi.fn(() => 'blob:download');
    vi.stubGlobal('URL', class extends URL { static createObjectURL = create; static revokeObjectURL = vi.fn(); });
    let downloadedName = '';
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { downloadedName = this.download; });
    render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><WorkflowDocumentPreviewModal url="/step" material={{ ...material, type: 'FILE', sourceType: 'LOCAL_FILE', localFileRef: { relativePath: 'docs/附件.zip', evidence: { kind: 'reply_link' } } }} onClose={vi.fn()} /></ThemeProvider></QueryClientProvider>);
    const download = await screen.findByRole('button', { name: '下载文件' });
    expect(download.hasAttribute('disabled')).toBe(false);
    fireEvent.click(download);
    await waitFor(() => expect(click).toHaveBeenCalledOnce());
    expect(create).toHaveBeenCalledWith(blob);
    expect(downloadedName).toBe('附件.zip');
    expect(request.get).not.toHaveBeenCalled();
    click.mockRestore();
});

test('local image preview uses the shared image viewer and releases its temporary URL', async () => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    vi.mocked(readWorkflowFile).mockResolvedValue({ blob: new Blob(['image'], { type: 'image/png' }) } as Awaited<ReturnType<typeof readWorkflowFile>>);
    const revoke = vi.fn();
    vi.stubGlobal('URL', class extends URL { static createObjectURL = vi.fn(() => 'blob:local-image'); static revokeObjectURL = revoke; });
    const view = render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><WorkflowDocumentPreviewModal url="/step" material={{ ...material, type: 'FILE', sourceType: 'LOCAL_FILE', localFileRef: { relativePath: 'docs/预览.png', evidence: { kind: 'reply_link' } } }} onClose={vi.fn()} /></ThemeProvider></QueryClientProvider>);
    const image = await screen.findByRole('img', { name: '预览.png' });
    expect(image.getAttribute('src')).toBe('blob:local-image');
    view.unmount();
    expect(revoke).toHaveBeenCalledWith('blob:local-image');
});
