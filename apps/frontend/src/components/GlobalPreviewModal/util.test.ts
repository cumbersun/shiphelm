import assert from 'node:assert/strict';
import test from 'node:test';
import { getPreviewKind } from './util';

test('uses the shared preview renderer for Markdown and HTML attachments', () => {
    assert.equal(getPreviewKind({ url: '/api/attachments/one/content', fileName: 'progress.md' }), 'markdown');
    assert.equal(getPreviewKind({ url: '/api/attachments/two/content', fileName: 'report.html' }), 'html');
    assert.equal(getPreviewKind({ url: '/api/attachments/three/content', fileName: 'report.htm' }), 'html');
});
