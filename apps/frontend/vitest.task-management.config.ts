import path from 'node:path';
import { defineConfig } from 'vitest/config';
export default defineConfig({
    esbuild: { jsx: 'automatic' },
    resolve: { alias: { '@': path.resolve(__dirname, 'src') } },
    test: { environment: 'jsdom', include: ['src/views/project-space/task-management/*.spec.tsx'], setupFiles: ['src/views/project-space/task-management/testSetup.tsx'] },
});
