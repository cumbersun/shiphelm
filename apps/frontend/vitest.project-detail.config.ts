import { defineConfig } from 'vitest/config';
import base from './vitest.config';

export default defineConfig({
    ...base,
    test: { ...base.test, name: 'project-detail', include: ['src/views/project-space/project-manage/detail/**/*.test.tsx'] },
});
