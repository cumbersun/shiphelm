import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
const apiSource = readFileSync(new URL('../../api/codriveAgentApi.ts', import.meta.url), 'utf8');

test('cancel API targets the exact thread and run with an authenticated POST', () => {
    assert.match(apiSource, /export async function cancelRun/);
    assert.match(
        apiSource,
        /threads\/\$\{encodeURIComponent\(threadId\)\}\/runs\/\$\{encodeURIComponent\(runId\)\}\/cancel/,
    );
    assert.match(apiSource, /method: 'POST'/);
    assert.match(apiSource, /headers\['X-User-Id'\] = userId/);
});
