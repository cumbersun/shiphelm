import { defineConfig } from 'vitest/config';
import base from './vitest.config';

export default defineConfig({
    ...base,
    test: { ...base.test, name: 'requirement-sidebar', include: ['src/api/workItemReleaseRefresh.test.tsx', 'src/api/requirementTypeSwitchApi.test.ts', 'src/views/requirement-lifecycle/RequirementTypeSwitchField.test.tsx', 'src/views/requirement-lifecycle/RequirementTypeSwitchDialog.test.tsx', 'src/views/requirement-lifecycle/requirementSidebarInteraction.test.tsx', 'src/views/requirement-lifecycle/requirementSidebarSelection.test.tsx', 'src/views/requirement-lifecycle/RequirementInfoSidebarField.test.tsx', 'src/views/requirement-lifecycle/RequirementInfoSidebarField.real.test.tsx', 'src/views/requirement-lifecycle/RequirementSitesSidebarField.test.tsx', 'src/views/requirement-lifecycle/RequirementSitesSidebarField.real.test.tsx', 'src/views/requirement-lifecycle/requirementCollaborationBusiness.test.tsx'] },
});
