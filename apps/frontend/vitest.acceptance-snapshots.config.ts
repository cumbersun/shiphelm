import path from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    esbuild: { jsx: 'automatic' },
    resolve: { alias: { '@': path.resolve(__dirname, 'src') } },
    test: {
        environment: 'jsdom',
        include: [
            'src/api/requirementDetailAccess.spec.tsx',
            'src/components/richTextHtml.blob.spec.tsx',
            'src/views/requirement-lifecycle/RequirementDocumentsPanelV5.test.tsx',
        ],
        setupFiles: ['src/views/project-space/task-management/testSetup.tsx'],
    },
});
