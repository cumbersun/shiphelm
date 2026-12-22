import { defineConfig } from 'vitest/config';
import base from './vitest.local-conversation.config';

// Keep the real Gate UI providers: mocked notifications cannot catch lifecycle failures.
export default defineConfig({
    ...base,
    test: { ...base.test, include: ['src/views/requirement-lifecycle/work-item-execution-v5/WorkItemExecutionViewV5.notifications.test.tsx'] },
});
