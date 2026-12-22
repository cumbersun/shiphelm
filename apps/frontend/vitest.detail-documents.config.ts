import { defineConfig } from 'vitest/config';
import base from './vitest.config';

export default defineConfig({
    ...base,
    test: {
        ...base.test,
        name: 'detail-documents',
        include: [
            'src/views/requirement-lifecycle/RequirementDocumentsPanelV5.test.tsx',
            'src/views/requirement-lifecycle/work-item-execution-v5/taskExecutionDesign.test.tsx',
            'src/views/project-space/project-manage/detail/components/ProjectDocumentsPanel.test.tsx',
            'src/views/project-space/bugs/ProjectSpaceBugDetailPage.test.tsx',
        ],
    },
});
