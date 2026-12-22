import path from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    esbuild: { jsx: 'automatic' },
    resolve: { alias: { '@': path.resolve(__dirname, 'src') } },
    test: {
        environment: 'jsdom',
        include: ['src/views/requirement-lifecycle/BoardPageV5.acceptance.spec.tsx'],
        setupFiles: ['src/ui/test/setup.ts'],
    },
});
