import { defineConfig } from 'vitest/config';
import base from './vitest.config';
export default defineConfig({ ...base, test: { ...base.test, name: 'ui-alignment', include: [
    'src/ui/PropertySelect.test.tsx',
    'src/ui/ListRowActions.test.tsx',
    'src/ui/usePropertySelectionDraft.test.tsx',
    'src/components/advanced-entity/RequirementSortPopover.test.tsx',
    'src/components/advanced-entity/RequirementGroupPopover.test.tsx',
    'src/components/advanced-entity/LegacyEntityViewToolbar.error.test.tsx',
    'src/views/project-space/project-manage/table/ProjectListInteraction.test.tsx',
    'src/views/project-space/project-manage/detail/sidebar/projectSingleSelection.test.tsx',
    'src/views/project-space/project-manage/detail/sidebar/ProjectCoreMemberEditor.test.tsx',
    'src/views/project-space/project-manage/detail/sidebar/sidebarFieldSave.test.tsx',
    'src/views/project-space/project-manage/detail/sidebar/sidebarConsistency.test.tsx',
    'src/views/project-space/feedback/FeedbackDetailInlineField.test.tsx',
] } });
