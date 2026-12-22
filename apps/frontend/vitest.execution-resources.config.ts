import path from 'node:path';
import { defineConfig } from 'vitest/config';

// Business components use the real Gate providers, not src/ui's primitive mocks.
export default defineConfig({
    resolve: { alias: { '@': path.resolve(__dirname, 'src') } },
    esbuild: { jsx: 'automatic' },
    test: {
        environment: 'jsdom',
        include: [
            'src/views/local-conversation/RequestTools.test.tsx',
            'src/views/local-conversation/Resources.test.tsx',
            'src/views/local-conversation/ExecutionWorkspace.test.tsx',
        ],
        css: false,
    },
});
