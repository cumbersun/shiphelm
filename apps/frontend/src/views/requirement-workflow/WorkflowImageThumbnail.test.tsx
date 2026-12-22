import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
import type { ReactNode } from 'react';
import { WorkflowImageThumbnail } from './WorkflowImageThumbnail';
import { MaterialCard } from './WorkflowMaterialCard';
import { readWorkflowFile } from './localDocuments';
import type { DocumentMaterial } from './runtimeApi';
vi.mock('./localDocuments', () => ({ readWorkflowFile: vi.fn() }));
const material: DocumentMaterial = { outputRecordId: 'o', materialId: 'm', contentVersion: 'v', sourceType: 'EXTERNAL_RESEARCH', sourceRunId: '', outputId: 'evidence-images', type: 'FILE', title: '截图.jpg', selected: true, externalResearch: { outputId: 'evidence-images', sourceMaterialId: 'r', title: '截图', mime: 'image/jpeg', size: 5, sha256: 'hash', gatewayId: 'gateway', workspaceRef: 'workspace', relativePath: 'images/one.jpg' } };
let intersect: (entries: { isIntersecting: boolean }[]) => void;
let client: QueryClient;
const revoke = vi.fn();
beforeEach(() => {
    vi.resetAllMocks();
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    vi.stubGlobal('IntersectionObserver', class { constructor(callback: typeof intersect) { intersect = callback; } observe() {} disconnect() {} });
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    vi.stubGlobal('URL', { createObjectURL: vi.fn().mockReturnValue('blob:thumbnail'), revokeObjectURL: revoke });
    vi.mocked(readWorkflowFile).mockResolvedValue({ blob: new Blob(['image'], { type: 'image/jpeg' }), root: '/research', content: '' });
});
afterEach(() => { cleanup(); client.clear(); vi.unstubAllGlobals(); });
const wrap = (node: ReactNode) => <QueryClientProvider client={client}><ThemeProvider>{node}</ThemeProvider></QueryClientProvider>;
function mount(value = material) { return render(wrap(<WorkflowImageThumbnail material={value} url="/step" fallback={<span>文件图标</span>} />)); }
async function enter() { await act(async () => { intersect([{ isIntersecting: true }]); }); }
test('loads only when visible, shares preview cache and releases its object URL', async () => {
    const view = mount();
    expect(readWorkflowFile).not.toHaveBeenCalled();
    expect(screen.getByText('文件图标')).toBeTruthy();
    await enter();
    await waitFor(() => expect(view.container.querySelector('img')?.getAttribute('src')).toBe('blob:thumbnail'));
    expect(readWorkflowFile).toHaveBeenCalledWith(material);
    expect(client.getQueryData(['workflow-document', '/step', 'm', 'v'])).toBeInstanceOf(Blob);
    view.unmount();
    expect(revoke).toHaveBeenCalledWith('blob:thumbnail');
});
test.each(['read', 'decode'])('%s failure preserves the original icon', async mode => {
    if (mode === 'read') vi.mocked(readWorkflowFile).mockRejectedValue(new Error('offline'));
    const view = mount(); await enter();
    if (mode === 'decode') {
        await waitFor(() => expect(view.container.querySelector('img')).toBeTruthy());
        fireEvent.error(view.container.querySelector('img')!);
    }
    await waitFor(() => expect(screen.getByText('文件图标')).toBeTruthy());
    expect(view.container.querySelector('img')).toBeNull();
});
test('non-images and non-Cosignal materials keep their icon without reading files', () => {
    mount({ ...material, externalResearch: { ...material.externalResearch!, relativePath: 'report.html', mime: 'text/html' } });
    mount({ ...material, externalResearch: undefined });
    expect(screen.getAllByText('文件图标')).toHaveLength(2);
    expect(readWorkflowFile).not.toHaveBeenCalled();
});
test('a new version discards the old thumbnail and reads the new version', async () => {
    const view = mount(); await enter();
    await waitFor(() => expect(view.container.querySelector('img')).toBeTruthy());
    const next = { ...material, contentVersion: 'v2' };
    view.rerender(wrap(<WorkflowImageThumbnail material={next} url="/step" fallback={<span>文件图标</span>} />));
    expect(view.container.querySelector('img')).toBeNull();
    expect(revoke).toHaveBeenCalledWith('blob:thumbnail');
    await enter();
    await waitFor(() => expect(readWorkflowFile).toHaveBeenLastCalledWith(next));
});
test('thumbnail clicks preserve the card preview interaction', async () => {
    const preview = vi.fn();
    const view = render(wrap(<MaterialCard imagePreview={{ material, url: '/step' }} material={{ id: 'm', name: '截图.jpg', version: 1, body: '', format: 'file', group: 'output', origin: 'generated', read: 'ready' }} listStyle="documents" onPreview={preview} />));
    await enter();
    await waitFor(() => expect(view.container.querySelector('img')).toBeTruthy());
    fireEvent.click(view.container.querySelector('img')!);
    expect(preview).toHaveBeenCalledOnce();
});
