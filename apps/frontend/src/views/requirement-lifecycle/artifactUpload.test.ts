import assert from 'node:assert/strict';
import test from 'node:test';
import {
    ARTIFACT_UPLOAD_ACCEPT,
    ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION,
    getArtifactUploadFormat,
    isAllowedArtifactUploadFileName,
} from './artifactUpload.ts';

test('manual artifact upload accepts markdown, html and xmind files', () => {
    assert.ok(ARTIFACT_UPLOAD_ACCEPT.includes('.md'));
    assert.ok(ARTIFACT_UPLOAD_ACCEPT.includes('.markdown'));
    assert.ok(ARTIFACT_UPLOAD_ACCEPT.includes('.html'));
    assert.ok(ARTIFACT_UPLOAD_ACCEPT.includes('.htm'));
    assert.ok(ARTIFACT_UPLOAD_ACCEPT.includes('.xmind'));

    assert.equal(isAllowedArtifactUploadFileName('需求说明.md'), true);
    assert.equal(isAllowedArtifactUploadFileName('prototype.HTML'), true);
    assert.equal(isAllowedArtifactUploadFileName('flow.xmind'), true);
});

test('manual artifact upload rejects unrelated files and reports supported formats', () => {
    assert.equal(isAllowedArtifactUploadFileName('image.png'), false);
    assert.equal(isAllowedArtifactUploadFileName('document.docx'), false);
    assert.equal(isAllowedArtifactUploadFileName('no-extension'), false);
    assert.equal(ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION, '.md、.html、.xmind');
});

test('manual artifact upload passes explicit formats only for text artifacts', () => {
    assert.equal(getArtifactUploadFormat('需求说明.md'), 'markdown');
    assert.equal(getArtifactUploadFormat('prototype.htm'), 'html');
    assert.equal(getArtifactUploadFormat('mindmap.xmind'), undefined);
});
