import { defineConfig } from 'vitest/config';
import base from './vitest.config';

export default defineConfig({
    ...base,
    test: {
        ...base.test,
        name: 'requirement-detail',
        setupFiles: ['./src/ui/test/setup.ts', './src/views/requirement-lifecycle/requirementDetailTestSetup.ts'],
        include: ['src/views/requirement-lifecycle/requirementTaskGroups.test.tsx', 'src/views/requirement-lifecycle/RequirementDocumentsPanelV5.test.tsx', 'src/views/requirement-lifecycle/requirementDetailDesign.test.tsx', 'src/views/requirement-lifecycle/requirementScheduleDrawer.test.tsx', 'src/views/requirement-lifecycle/postCompletionTaskWarnings.test.tsx'],
    },
});
