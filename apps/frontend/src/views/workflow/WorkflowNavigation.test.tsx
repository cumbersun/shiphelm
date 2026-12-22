import { describe, expect, it } from 'vitest';

import { getPageTitle, getSidebarSelectedKey, sidebarNav } from '../navigation';

describe('Workflow navigation', () => {
    it('places Workflow after AgentHub and keeps nested editor routes selected', () => {
        const items = sidebarNav.find((item) => item.key === 'group:capability')?.children ?? [];
        const agentIndex = items.findIndex((item) => item.key === '/agent-management');
        const workflowIndex = items.findIndex((item) => item.key === '/workflows');

        expect(workflowIndex).toBe(agentIndex + 1);
        expect(items[workflowIndex]?.label).toBe('Workflow');
        expect(getSidebarSelectedKey('/workflows/new')).toBe('/workflows');
        expect(getPageTitle('/workflows/new')).toBe('Workflow');
    });
});
