import { defineConfig } from 'vitest/config';
import base from './vitest.config';
export default defineConfig({
    ...base,
    test: { ...base.test, name: 'task-execution', include: ['src/views/requirement-lifecycle/work-item-execution-v5/taskExecutionDesign.test.tsx', 'src/views/requirement-lifecycle/work-item-execution-v5/WorkItemExecutionViewV5.test.tsx', 'src/views/requirement-lifecycle/work-item-execution-v5/taskDescriptionEmpty.test.tsx'] },
});
