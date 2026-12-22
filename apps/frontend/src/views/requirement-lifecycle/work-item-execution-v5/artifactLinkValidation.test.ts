import assert from 'node:assert/strict';
import test from 'node:test';
import { validateArtifactLinkURL } from './artifactLinkValidation';

test('rejects empty and non-link values with visible validation messages', () => {
    assert.deepEqual(validateArtifactLinkURL('   '), {
        ok: false,
        message: '请输入链接地址',
    });
    assert.deepEqual(validateArtifactLinkURL('这不是链接'), {
        ok: false,
        message: '请输入有效的链接地址',
    });
});

test('only accepts HTTP and HTTPS links', () => {
    assert.deepEqual(validateArtifactLinkURL('mailto:test@example.com'), {
        ok: false,
        message: '链接仅支持 HTTP 或 HTTPS',
    });
    assert.deepEqual(validateArtifactLinkURL('https://example.com/document'), {
        ok: true,
        url: 'https://example.com/document',
    });
});
