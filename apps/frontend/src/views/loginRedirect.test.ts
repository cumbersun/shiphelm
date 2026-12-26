import assert from 'node:assert/strict';
import { test } from 'node:test';
import { isConsoleRedirect, normalizeLoginRedirect } from './loginRedirect';
const origin = 'https://codrive.example';
test('console deep links remain full same-origin paths', () => {
    for (const path of ['/console', '/console/access?tab=all#edit', '/project-space/requirements?id=1']) assert.equal(normalizeLoginRedirect(path, origin), path);
    assert.equal(isConsoleRedirect('/console/access?tab=all'), true);
    assert.equal(isConsoleRedirect('/console-other'), false);
    assert.equal(isConsoleRedirect('/project-space'), false);
});
test('external and encoded unsafe redirects are rejected', () => {
    for (const path of ['https://evil.example', '//evil.example', '/\\evil.example', '/%5cevil.example', '/%2fevil.example', '/console%0a', '/%ZZ']) assert.equal(normalizeLoginRedirect(path, origin), '/', path);
    assert.equal(normalizeLoginRedirect('/console/../project-space', origin), '/project-space');
    assert.equal(normalizeLoginRedirect('/login?redirect=/project-space', origin), '/');
});
