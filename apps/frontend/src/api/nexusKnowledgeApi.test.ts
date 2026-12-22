import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const nexusApiSource = readFileSync(new URL('./nexusKnowledgeApi.ts', import.meta.url), 'utf8');
const requestSource = readFileSync(new URL('../utils/request.ts', import.meta.url), 'utf8');

test('wiki context document query bypasses global auth redirect on 401', () => {
    assert.match(
        nexusApiSource,
        /useNexusWikiContextDocumentQuery[\s\S]*?skipAuthRedirect: true/,
    );
    assert.match(
        nexusApiSource,
        /useNexusWikiContextDocumentQuery[\s\S]*?retry: false/,
    );
});

test('request interceptor honors skipAuthRedirect before redirecting to login', () => {
    assert.match(requestSource, /skipAuthRedirect\?: boolean;/);
    assert.match(requestSource, /if \(res\.config\.skipAuthRedirect\)/);
    assert.match(requestSource, /if \(err\.config\?\.skipAuthRedirect\)/);
});
