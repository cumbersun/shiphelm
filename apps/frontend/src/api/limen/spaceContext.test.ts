import assert from 'node:assert/strict';
import test from 'node:test';
import { createLimenStreamClient } from './client';
import { fetchLimenThreadFileContent } from './files';
import { fetchLimenUploadsConfig, uploadLimenFiles } from './uploads';

test('stream, upload and file reads use the same current space on every request', async () => {
    const originalWindow = Object.getOwnPropertyDescriptor(globalThis, 'window');
    const originalFetch = globalThis.fetch;
    const location = { origin: 'https://codrive.test', search: '?spaceId=space-one' };
    const requests: { url: string; headers: Headers; init?: RequestInit }[] = [];
    Object.defineProperty(globalThis, 'window', { configurable: true, value: { location } });
    globalThis.fetch = async (input, init) => {
        const url = input instanceof Request ? input.url : String(input);
        const headers = new Headers(input instanceof Request ? input.headers : init?.headers);
        requests.push({ url, headers, init });
        return Response.json(url.endsWith('/threads/search') ? [] : {
            file_ids: [], allowed_extensions: [], content: '', encoding: 'text', size: 0, truncated: false,
        });
    };
    try {
        const client = createLimenStreamClient();
        for (const space of ['space-one', 'space-two', '']) {
            location.search = space ? `?spaceId=${space}` : '';
            const start = requests.length;
            await client.threads.search({ metadata: {} });
            await uploadLimenFiles([new File(['synthetic'], 'fixture.txt')]);
            await fetchLimenUploadsConfig();
            await fetchLimenThreadFileContent('owned-thread', '/files/owned-file', 'owned-file');
            const current = requests.slice(start);
            assert.equal(current.length, 4);
            for (const request of current) {
                assert.equal(request.headers.get('X-Limen-Codrive-Space-Id'), space || null, request.url);
                assert.equal(request.headers.has('Authorization'), false);
            }
            const upload = current.find(request => request.url.endsWith('/uploads'))!;
            assert.equal(upload.init?.credentials, 'include');
            assert.ok(upload.init?.body instanceof FormData);
            assert.equal(upload.headers.has('Content-Type'), false, 'fetch owns the multipart boundary');
            assert.match(current[current.length - 1].url, /file_id=owned-file/);
        }
    } finally {
        globalThis.fetch = originalFetch;
        if (originalWindow) Object.defineProperty(globalThis, 'window', originalWindow);
        else Reflect.deleteProperty(globalThis, 'window');
    }
});
