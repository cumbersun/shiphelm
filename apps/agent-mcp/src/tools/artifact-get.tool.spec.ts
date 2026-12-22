import { describe, expect, it, vi } from 'vitest';
import { ArtifactGetTool } from './artifact-get.tool';

describe('ArtifactGetTool', () => {
    it('calls the Agent artifact endpoint with the default auto mode', async () => {
        const api = { request: vi.fn().mockResolvedValue(artifactResult()) };
        const tool = new ArtifactGetTool(api as never);

        const response = await tool.handle({ artifact_id: 'artifact-1' });

        expect(tool.name).toBe('codrive.artifact.get');
        expect(api.request).toHaveBeenCalledWith(
            'GET',
            '/api/agent/artifacts/artifact-1?content_mode=auto',
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { artifact_id: 'artifact-1', content: { text: '# PRD' } },
        });
    });

    it('forwards download mode and rejects unknown fields before calling backend', async () => {
        const api = { request: vi.fn().mockResolvedValue(artifactResult('a/b')) };
        const tool = new ArtifactGetTool(api as never);

        await tool.handle({ artifact_id: 'a/b', content_mode: 'download' });
        expect(api.request).toHaveBeenCalledWith(
            'GET',
            '/api/agent/artifacts/a%2Fb?content_mode=download',
        );

        const rejected = await tool.handle({ artifact_id: 'artifact-1', unknown: true });
        expect(JSON.parse(rejected.content[0].text)).toMatchObject({
            ok: false,
            error: { code: 'VALIDATION_FAILED' },
        });
        expect(api.request).toHaveBeenCalledTimes(1);
    });
});

function artifactResult(artifactId = 'artifact-1') {
    return {
        artifact_id: artifactId,
        artifact_kind: 'FILE',
        artifact_type: 'FINAL',
        work_item_id: 'work-1',
        title: 'PRD',
        file_name: 'prd.md',
        format: 'markdown',
        content_type: 'text/markdown',
        size_bytes: 5,
        content: { encoding: 'utf-8', text: '# PRD' },
        download: { url: 'https://objects.example/prd?signature=secret', expires_at: '2026-08-27T12:05:00Z' },
        created_by: 'user-1',
        created_at: '2026-08-27T12:00:00Z',
    };
}
