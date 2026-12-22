import { defineConfig } from 'vitest/config';
import base from './vitest.config';

export default defineConfig({
    ...base,
    test: {
        ...base.test,
        name: 'project-list',
        include: [
            'src/views/project-space/project-manage/table/ProjectListInteraction.test.tsx',
            'src/components/advanced-entity/LegacyEntityViewToolbar.error.test.tsx',
        ],
    },
});
