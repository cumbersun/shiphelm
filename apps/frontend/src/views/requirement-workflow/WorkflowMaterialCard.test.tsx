import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { MaterialCard, downloadMaterial } from './WorkflowMaterialCard';
import type { Material } from './model';
const document: Material = { id: 'notes', nodeId: 'solution', name: '验证说明.md', version: 2, body: '# 正文', format: 'markdown', group: 'output', origin: 'generated', read: 'ready' };
beforeEach(() => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks(); });
test('document menu exposes capabilities, edits the clicked document and preview never selects it', () => {
    const preview = vi.fn(); const edit = vi.fn(); const select = vi.fn(); const versions = vi.fn();
    render(<ThemeProvider><MaterialCard material={document} onPreview={preview} onEdit={edit} onVersions={versions} onSelect={select} selected={false} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '预览 验证说明.md v2' })); expect(preview).toHaveBeenCalledWith(document); expect(select).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '验证说明.md 更多操作' }));
    expect(screen.getByRole('button', { name: '下载文件' })).toBeTruthy(); expect(screen.getByRole('button', { name: '版本记录' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '编辑文档' })); expect(edit).toHaveBeenCalledWith(document); expect(select).not.toHaveBeenCalled();
});
test('retrieved originals cannot be edited and failed documents offer retry rather than fake downloads', () => {
    const retry = vi.fn(); const exclude = vi.fn();
    render(<ThemeProvider><MaterialCard material={{ ...document, origin: 'search', group: 'reference', read: 'failed' }} onPreview={() => {}} onEdit={vi.fn()} onRetry={retry} onExclude={exclude} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '重试' })); expect(retry).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: '验证说明.md 更多操作' }));
    expect(screen.queryByRole('button', { name: '编辑文档' })).toBeNull(); expect(screen.queryByRole('button', { name: '下载文件' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '排除资料' })); expect(exclude).toHaveBeenCalledTimes(1);
});
test('selection stays separate from preview and a disabled selection still permits reading', () => {
    const preview = vi.fn(); const select = vi.fn();
    const view = render(<ThemeProvider><MaterialCard material={document} onPreview={preview} onSelect={select} selected /></ThemeProvider>);
    fireEvent.click(screen.getByRole('checkbox'));
    expect(select).toHaveBeenCalledTimes(1);
    expect(preview).not.toHaveBeenCalled();
    view.rerender(<ThemeProvider><MaterialCard material={document} onPreview={preview} onSelect={select} selected disabled /></ThemeProvider>);
    expect((screen.getByRole('checkbox') as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole('checkbox') as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '预览 验证说明.md v2' }));
    expect(preview).toHaveBeenCalledWith(document);
    expect(select).toHaveBeenCalledTimes(1);
});
test('running documents show disabled edit but keep read-only operations', () => {
    const edit = vi.fn();
    render(<ThemeProvider><MaterialCard material={document} onPreview={() => {}} onEdit={edit} disabled /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '验证说明.md 更多操作' }));
    const button = screen.getByRole('button', { name: '编辑文档' }); expect(button.hasAttribute('disabled')).toBe(true); fireEvent.click(button); expect(edit).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '下载文件' }).hasAttribute('disabled')).toBe(false);
});
test('download uses the exact local file or generated text without fetching a URL', async () => {
    const createURL = vi.fn((_blob: Blob) => 'blob:test'); const revoke = vi.fn();
    vi.stubGlobal('URL', class extends URL { static createObjectURL = createURL; static revokeObjectURL = revoke; });
    const names: string[] = []; vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { names.push(this.download); });
    downloadMaterial(document);
    const text = await new Promise<string>((resolve) => { const reader = new FileReader(); reader.onload = () => resolve(String(reader.result)); reader.readAsText(createURL.mock.calls[0][0]); });
    expect(text).toBe('# 正文'); expect(names).toEqual(['验证说明.md']); expect(revoke).toHaveBeenCalledWith('blob:test');
    const blob = new Blob(['file']); downloadMaterial({ ...document, blob }); expect(createURL.mock.calls[1][0]).toBe(blob);
    downloadMaterial({ ...document, read: 'failed' }); expect(createURL).toHaveBeenCalledTimes(2);
});

test('final delivery exposes title icons and adopts through upload, then shows adopted status', () => {
    const upload = vi.fn(); const preview = vi.fn(); const download = vi.fn();
    const props = { material: document, finalDelivery: true, onPreview: preview, onDownload: download, onUpload: upload };
    const view = render(<ThemeProvider><MaterialCard {...props} /></ThemeProvider>);
    expect(screen.queryByRole('button', { name: '验证说明.md 更多操作' })).toBeNull();
    expect(screen.queryByRole('button', { name: '上传到任务' })).toBeNull();
    expect(screen.queryByRole('button', { name: '预览文档' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '预览 验证说明.md v2' }));
    expect(preview).toHaveBeenCalledWith(document);
    expect(screen.queryByRole('button', { name: '下载文件' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '设为终稿' }));
    expect(upload).toHaveBeenCalledOnce();
    expect(screen.queryByText('已采纳')).toBeNull();
    view.rerender(<ThemeProvider><MaterialCard {...props} adopted /></ThemeProvider>);
    expect(screen.getByRole('button', { name: '取消采纳' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '下载文件' }));
    expect(download).toHaveBeenCalledOnce();
    expect(screen.queryByRole('button', { name: '设为终稿' })).toBeNull();
});

test('final delivery previews from card whitespace, icon and metadata exactly once', () => {
    const preview = vi.fn();
    render(<ThemeProvider><MaterialCard material={document} finalDelivery onPreview={preview} /></ThemeProvider>);
    const card = screen.getByRole('article');
    for (const target of [card, card.querySelector('.wf-material-row')!, card.querySelector('.wf-material-type-icon')!, card.querySelector('.wf-material-meta')!, screen.getByRole('button', { name: '预览 验证说明.md v2' })]) {
        preview.mockClear();
        fireEvent.click(target);
        expect(preview).toHaveBeenCalledExactlyOnceWith(document);
    }
});

test('final delivery controls, disabled controls and embedded links never trigger preview', () => {
    const preview = vi.fn(); const reveal = vi.fn(); const upload = vi.fn(); const revoke = vi.fn(); const download = vi.fn();
    const props = { material: document, finalDelivery: true, onPreview: preview, onReveal: reveal, onUpload: upload, onRevoke: revoke, onDownload: download, details: <a href="#source">来源</a> };
    const view = render(<ThemeProvider><MaterialCard {...props} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '在 Finder 中显示' }).querySelector('svg')!);
    fireEvent.click(screen.getByRole('button', { name: '设为终稿' }));
    fireEvent.click(screen.getByRole('link', { name: '来源' }));
    expect(reveal).toHaveBeenCalledOnce(); expect(upload).toHaveBeenCalledOnce(); expect(preview).not.toHaveBeenCalled();
    view.rerender(<ThemeProvider><MaterialCard {...props} adopted /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '取消采纳' }));
    fireEvent.click(screen.getByRole('button', { name: '下载文件' }));
    expect(revoke).toHaveBeenCalledOnce(); expect(download).toHaveBeenCalledOnce(); expect(preview).not.toHaveBeenCalled();
    view.rerender(<ThemeProvider><MaterialCard {...props} disabled /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '设为终稿' }));
    fireEvent.click(screen.getByRole('button', { name: '在 Finder 中显示' }).querySelector('svg')!);
    expect(upload).toHaveBeenCalledOnce(); expect(reveal).toHaveBeenCalledOnce(); expect(preview).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('article'));
    expect(preview).toHaveBeenCalledExactlyOnceWith(document);
});

test('ZIP card keeps Finder available and exposes no preview action', () => {
    const preview = vi.fn(); const reveal = vi.fn();
    render(<ThemeProvider><MaterialCard material={{ ...document, name: '截图.zip', format: 'file' }} previewEnabled={false} onPreview={preview} onReveal={reveal} /></ThemeProvider>);
    fireEvent.click(screen.getByText('截图.zip'));
    expect(screen.queryByRole('button', { name: /预览/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '截图.zip 更多操作' }));
    expect(screen.queryByRole('button', { name: '预览文档' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '在 Finder 中显示' }));
    expect(reveal).toHaveBeenCalledOnce(); expect(preview).not.toHaveBeenCalled();
});
