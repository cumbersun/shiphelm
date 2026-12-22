import assert from 'node:assert/strict';
import test from 'node:test';
import { getArtifactPreviewKind } from './artifactMarkdown.js';

test('detects image artifact previews by file extension, mime type and format', () => {
    assert.equal(getArtifactPreviewKind('creative_1770600745243.png'), 'image');
    assert.equal(getArtifactPreviewKind('screenshot.bin', { mimeType: 'image/png' }), 'image');
    assert.equal(getArtifactPreviewKind('artifact', { format: 'jpeg' }), 'image');
});

test('keeps markdown and html preview detection unchanged', () => {
    assert.equal(getArtifactPreviewKind('自动安装prompt.md'), 'markdown');
    assert.equal(getArtifactPreviewKind('preview.html'), 'html');
    assert.equal(getArtifactPreviewKind('result.txt'), 'plain');
});
