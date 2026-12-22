import { expect, test, vi } from 'vitest';
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), delete: vi.fn(), patch: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: http }));
import { getMissionArtifactContent, patchMissionArtifact, listMissionArtifacts, uploadMissionArtifact, createMissionArtifactLink, deleteMissionArtifact } from '@/api/taskMissionArtifactApi';
test('Mission 文档按真实路由提交 multipart 和链接，不传 task_id', async () => {
    http.get.mockResolvedValue({ data: { artifacts: [{ id: 'a', name: '文档' }] } });
    http.post.mockResolvedValue({ data: {} });
    http.delete.mockResolvedValue({});
    expect(await listMissionArtifacts('m/1')).toEqual([{ id: 'a', name: '文档' }]);
    const file = new File(['测试'], 'test.md', { type: 'text/markdown' });
    await uploadMissionArtifact('m/1', file);
    const form = http.post.mock.calls[0][1] as FormData;
    expect(form.get('file')).toBe(file);
    expect(form.get('artifact_type')).toBe('FINAL');
    expect(form.has('task_id')).toBe(false);
    expect(form.get('format')).toBe('markdown');
    const config = http.post.mock.calls[0][2];
    expect(config.timeout).toBe(120_000);
    const headers = { 'Content-Type': 'application/json' };
    expect(config.transformRequest[0](form, headers)).toBe(form);
    expect(headers).not.toHaveProperty('Content-Type');
    await createMissionArtifactLink('m/1', '链接', 'https://example.com');
    expect(http.post).toHaveBeenLastCalledWith('/api/missions/m%2F1/artifacts/links', { artifact_type: 'FINAL', title: '链接', url: 'https://example.com' });
    await deleteMissionArtifact('m/1', 'a/1');
    expect(http.delete).toHaveBeenCalledWith('/api/missions/m%2F1/artifacts/a%2F1');
});

test('上传前拦截不支持的格式和超大文件', async () => {
    const before = http.post.mock.calls.length;
    await expect(uploadMissionArtifact('m', new File(['x'], 'test.exe'))).rejects.toThrow('格式');
    const large = new File(['x'], 'large.md');
    Object.defineProperty(large, 'size', { value: 101 * 1024 * 1024 });
    await expect(uploadMissionArtifact('m', large)).rejects.toThrow('100 MiB');
    expect(http.post.mock.calls.length).toBe(before);
});

test('Mission 正文使用通用原文读取接口，保存仍归属 mission', async () => {
    http.get.mockResolvedValue({ data: '# 正文' });
    expect(await getMissionArtifactContent('a/1')).toBe('# 正文');
    expect(http.get).toHaveBeenLastCalledWith('/api/artifacts/a%2F1/content', { responseType: 'text', skipErrorToast: true });
    http.patch.mockResolvedValue({});
    const input = { title: '方案', content: '# 新版', format: 'markdown' };
    await patchMissionArtifact('m/1', 'a/1', input);
    expect(http.patch).toHaveBeenCalledWith('/api/missions/m%2F1/artifacts/a%2F1', input, { skipErrorToast: true });
});


test('验收任务正文使用任务归属接口，失败不回退通用路径', async () => {
    http.get.mockResolvedValueOnce({ data: '# 复核正文' });
    expect(await getMissionArtifactContent('a/1', 'm/1')).toBe('# 复核正文');
    expect(http.get).toHaveBeenLastCalledWith('/api/missions/m%2F1/artifacts/a%2F1/content', { responseType: 'text', skipErrorToast: true });
    http.get.mockClear().mockRejectedValueOnce(new Error('403'));
    await expect(getMissionArtifactContent('a/1', 'm/1')).rejects.toThrow('403');
    expect(http.get).toHaveBeenCalledTimes(1);
});
