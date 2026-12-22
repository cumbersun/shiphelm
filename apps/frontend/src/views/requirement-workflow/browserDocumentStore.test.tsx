import { afterEach, expect, test, vi } from 'vitest';
import { webcrypto } from 'node:crypto';
import { browserDocumentStore, saveBrowserDocument, readBrowserDocument } from './browserDocumentStore';
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });
test('persists bytes locally and returns only metadata for registration; later reads validate checksum', async () => {
    vi.stubGlobal('crypto', webcrypto);
    const file = new File([new Uint8Array([1, 2, 3])], 'plan.pdf');
    Object.defineProperty(file, 'arrayBuffer', { value: async () => new Uint8Array([1, 2, 3]).buffer });
    vi.spyOn(browserDocumentStore, 'save').mockResolvedValue();
    vi.spyOn(browserDocumentStore, 'load').mockResolvedValue(file);
    const reference = await saveBrowserDocument(file);
    expect(Object.keys(reference).sort()).toEqual(['id', 'name', 'sha256', 'size']);
    expect(reference.sha256).toHaveLength(64);
    expect(browserDocumentStore.save).toHaveBeenCalledWith(reference.id, file);
    expect((await readBrowserDocument(reference)).name).toBe('plan.pdf');
    await expect(readBrowserDocument({ ...reference, sha256: '0'.repeat(64) })).rejects.toThrow('校验失败');
    vi.mocked(browserDocumentStore.load).mockResolvedValue(undefined);
    await expect(readBrowserDocument(reference)).rejects.toThrow('重新添加');
});
test('local persistence failure prevents registration metadata from being returned', async () => {
    vi.stubGlobal('crypto', webcrypto);
    const file = new File([''], 'empty.md');
    Object.defineProperty(file, 'arrayBuffer', { value: async () => new ArrayBuffer(0) });
    vi.spyOn(browserDocumentStore, 'save').mockRejectedValue(new Error('quota exceeded'));
    await expect(saveBrowserDocument(file)).rejects.toThrow('quota exceeded');
});
