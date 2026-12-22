import assert from 'node:assert/strict';
import test from 'node:test';
import {
    isAllowedRequirementAttachmentFile,
    REQUIREMENT_ATTACHMENT_ACCEPT,
    REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION,
    REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES,
    resolveRequirementAttachmentKind,
    supportsRequirementAttachmentInlinePreview,
} from './requirementAttachmentModel';

function file(name: string, type = ''): File {
    return new File(['content'], name, { type });
}

test('accepts MP4 and HTML alongside the published attachment formats', () => {
    assert.match(REQUIREMENT_ATTACHMENT_ACCEPT, /\.pdf/);
    assert.match(REQUIREMENT_ATTACHMENT_ACCEPT, /\.docx/);
    assert.match(REQUIREMENT_ATTACHMENT_ACCEPT, /\.xlsx/);
    assert.match(REQUIREMENT_ATTACHMENT_ACCEPT, /\.pptx/);
    assert.match(REQUIREMENT_ATTACHMENT_ACCEPT, /\.csv/);
    assert.match(REQUIREMENT_ATTACHMENT_ACCEPT, /\.mp4/);
    assert.match(REQUIREMENT_ATTACHMENT_ACCEPT, /video\/\*/);
    assert.match(REQUIREMENT_ATTACHMENT_ACCEPT, /\.html/);
    for (const extension of ['.zip', '.rar', '.7z']) assert.ok(REQUIREMENT_ATTACHMENT_ACCEPT.split(',').includes(extension), extension);
    assert.match(REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION, /压缩包（ZIP\/RAR\/7Z）/);

    for (const candidate of [
        file('image.png', 'image/png'), file('spec.pdf'), file('plan.docx'), file('table.xlsx'),
        file('slides.ppt'), file('progress.md'), file('records.csv'), file('demo.mp4', 'video/mp4'), file('report.html', 'text/html'),
        file('bundle.html.zip', 'application/zip'), file('logs.rar'), file('assets.7z'),
    ]) {
        assert.equal(isAllowedRequirementAttachmentFile(candidate), true, candidate.name);
    }
});

test('archives are downloadable attachments up to the 50 MiB backend limit', () => {
    assert.equal(REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES, 50 * 1024 * 1024);
    assert.equal(resolveRequirementAttachmentKind('https://cdn.example.com/a/最新 BTC 分析.html.zip'), 'archive');
    assert.equal(supportsRequirementAttachmentInlinePreview('bundle.zip'), false);
    assert.equal(isAllowedRequirementAttachmentFile(file('setup.exe')), false);
});
