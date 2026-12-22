import { beforeEach, expect, test, vi } from 'vitest';
import { get, localGet } from '../local-conversation/api';
import { readWorkflowLocalDocument, checkWorkflowDocuments } from './localDocuments';
import type { DocumentMaterial } from './runtimeApi';
vi.mock('../local-conversation/api', () => ({ get: vi.fn(), localGet: vi.fn() }));
const material: DocumentMaterial = { outputRecordId: 'o', materialId: 'm', contentVersion: 'v', sourceType: 'LOCAL_FILE', sourceRunId: 'run', outputId: 'prd', type: 'MARKDOWN', title: '方案', selected: true, gatewayId: 'gateway', workspaceRef: 'workspace', conversationId: 'conversation', localFileRef: { relativePath: 'docs/plan.md', evidence: { kind: 'reply_link' } } };
beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(get).mockResolvedValue({ online: true, gateway_id: 'gateway' });
    vi.mocked(localGet).mockImplementation(async (url) => url.startsWith('/workspaces/resolve') ? { workspace_ref: 'workspace', path: '/project' } : url.startsWith('/files/stat') ? { type: 'file' } : { content: '# 本地方案' });
});
test('reads actual file from producing Run workspace without binding or upload', async () => {
    expect(await readWorkflowLocalDocument(material)).toEqual({ content: '# 本地方案', root: '/project', workspaceRef: 'workspace', path: 'docs/plan.md' });
    expect(localGet).toHaveBeenCalledWith('/workspaces/resolve?workspace_ref=workspace&conversation_id=conversation&run_id=run');
    expect(localGet).toHaveBeenCalledWith('/files/content?workspace_ref=workspace&path=docs%2Fplan.md');
    expect(vi.mocked(localGet).mock.calls.every((call) => call.length === 1)).toBe(true);
});
test('changed Gateway can read the original persisted workspace and file', async () => {
    vi.mocked(get).mockResolvedValue({ online: true, gateway_id: 'other' });
    expect(await readWorkflowLocalDocument({ ...material, filePath: '/project/docs/plan.md' })).toMatchObject({ content: '# 本地方案', workspaceRef: 'workspace', path: 'docs/plan.md' });
    expect(localGet).toHaveBeenCalledWith('/workspaces/resolve?workspace_ref=workspace&conversation_id=conversation&run_id=run');
});
test.each(['workspace_unavailable', 'file_unavailable', 'path_outside_workspace'])('changed Gateway asks to reselect on %s', async (error) => {
    vi.mocked(get).mockResolvedValue({ online: true, gateway_id: 'other' });
    vi.mocked(localGet).mockImplementation(async url => {
        if (error === 'workspace_unavailable' || url.startsWith('/files/stat')) throw new Error(error);
        return { workspace_ref: 'workspace', path: '/project' };
    });
    await expect(readWorkflowLocalDocument(material)).rejects.toThrow('请重新选择文档');
    expect(vi.mocked(localGet).mock.calls.some(([url]) => url.startsWith('/files/content'))).toBe(false);
});
test.each([
    { workspace_ref: 'different', path: '/project' },
    { workspace_ref: 'workspace', path: '/different' },
])('changed Gateway rejects a different workspace even with a matching filename', async directory => {
    vi.mocked(get).mockResolvedValue({ online: true, gateway_id: 'other' });
    vi.mocked(localGet).mockResolvedValue(directory);
    await expect(readWorkflowLocalDocument({ ...material, filePath: '/project/docs/plan.md' }, true)).rejects.toThrow('请重新选择文档');
    expect(localGet).toHaveBeenCalledTimes(1);
});
test('changed Gateway rejects non-files before downloading or writing', async () => {
    vi.mocked(get).mockResolvedValue({ online: true, gateway_id: 'other' });
    vi.mocked(localGet).mockImplementation(async url => url.startsWith('/workspaces/resolve') ? { workspace_ref: 'workspace', path: '/project' } : { type: 'directory' });
    const { overwriteWorkflowDocument } = await import('./localDocuments');
    await expect(overwriteWorkflowDocument(material, 'edited', 'hash')).rejects.toThrow('请重新选择文档');
    expect(vi.mocked(localGet).mock.calls.some(([url]) => url === '/files/write')).toBe(false);
});
test('changed Gateway permits metadata and saving after verifying the original binding', async () => {
    vi.mocked(get).mockResolvedValue({ online: true, gateway_id: 'other' });
    const { overwriteWorkflowDocument } = await import('./localDocuments');
    await overwriteWorkflowDocument(material, 'edited', 'old-hash');
    expect(localGet).toHaveBeenLastCalledWith('/files/write', { workspace_ref: 'workspace', path: 'docs/plan.md', content: 'edited', expected_sha256: 'old-hash' });
});
test('missing or moved file blocks downstream preflight', async () => {
    await expect(readWorkflowLocalDocument({ ...material, filePath: '/other/docs/plan.md' })).rejects.toThrow('工作目录已变化');
    vi.mocked(localGet).mockRejectedValue(new Error('文件已删除'));
    await expect(checkWorkflowDocuments([material])).rejects.toThrow('文件已删除');
});


test.each([
    ['file_unavailable', '确认文件仍在原目录'],
    ['workspace_unavailable', '工作目录'],
    ['path_outside_workspace', '授权'],
    ['file_too_large', '2 MB'],
    ['Failed to fetch', '本地工具正在运行'],
])('local failure %s has actionable copy', async (code, expected) => {
    vi.mocked(localGet).mockRejectedValue(new Error(code));
    await expect(readWorkflowLocalDocument(material)).rejects.toThrow(expected);
});

test('offline Gateway requests connection and does not attempt filesystem access', async () => {
    vi.mocked(get).mockResolvedValue({ online: false, gateway_id: 'gateway' });
    await expect(readWorkflowLocalDocument(material, true)).rejects.toThrow('本地工具（Gateway）离线，请连接后重试');
    expect(localGet).not.toHaveBeenCalled();
});

test('overwrite resolves the original workspace and posts only to the local Gateway', async () => {
    const { overwriteWorkflowDocument } = await import('./localDocuments');
    await overwriteWorkflowDocument(material, '# edited', 'old-hash');
    expect(localGet).toHaveBeenLastCalledWith('/files/write', { workspace_ref: 'workspace', path: 'docs/plan.md', content: '# edited', expected_sha256: 'old-hash' });
    expect(get).toHaveBeenCalledExactlyOnceWith('/local-gateway/status');
});
