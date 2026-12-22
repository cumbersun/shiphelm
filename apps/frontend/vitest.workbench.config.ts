import path from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    esbuild: { jsx: 'automatic' },
    resolve: { alias: { '@': path.resolve(__dirname, 'src') } },
    test: {
        environment: 'jsdom',
        include: ['src/views/workbench/board/workbenchInteractions.test.ts', 'src/views/workbench/board/WorkbenchBoardPage.test.tsx'],
        setupFiles: ['src/ui/test/setup.ts'],
    },
});
