import path from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    resolve: { alias: { '@': path.resolve(__dirname, 'src') } },
    test: {
        environment: 'jsdom',
        setupFiles: ['./src/ui/test/setup.ts'],
        include: ['src/api/workbenchApi.test.ts', 'src/views/project-space/space-skill/UploadSkillModal.validation.test.tsx', 'src/ui/LocalToolsHeaderButton.agent.test.tsx', 'src/api/spaceSkillApi.analysis.test.ts', 'src/api/favoriteMutations.test.tsx', 'src/views/admin/AgentHubList.test.tsx', 'src/views/admin/AgentHubDetail.test.tsx', 'src/views/admin/AgentManagementPage.integration.test.tsx', 'src/views/admin/CreateAgentModal.test.tsx', 'src/views/project-space/space-skill/SkillUpdateModal.test.tsx'],
        css: false,
    },
});
