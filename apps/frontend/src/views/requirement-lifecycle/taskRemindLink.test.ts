import { describe, expect, it } from 'vitest';
import { resolveTaskRemindIntent, taskRemindPath } from './taskRemindLink';

describe('task remind links', () => {
    it('opens the task detail page and focuses the task node', () => {
        const path = taskRemindPath({
            requirementId: 'req-1',
            workItemId: 'work-1',
            spaceId: 'space-1',
            cardId: 'research_1',
            urgeId: 'urge-1',
            intent: 'open',
        });
        expect(path).toBe('/project-space/requirements/req-1/work-items/work-1?spaceId=space-1&cardId=research_1&urge=urge-1');
    });

    it('keeps completion on the requirement page and selects the task node', () => {
        const path = taskRemindPath({
            requirementId: 'req-1',
            workItemId: 'work-1',
            spaceId: 'space-1',
            cardId: 'research_1',
            urgeId: 'urge-1',
            intent: 'complete',
        });
        expect(path.startsWith('/project-space/requirements/req-1?')).toBe(true);
        expect(path).not.toContain('/work-items/');
        expect(path).not.toContain('requirements-v2');
        expect(path).toContain('intent=complete');
        expect(path).toContain('cardId=research_1');
        expect(path).toContain('workItemId=work-1');
    });

    it('does not auto-complete a task whose existing action finishes immediately', () => {
        expect(resolveTaskRemindIntent({ intent: 'complete', found: true, status: 'in_progress', completesWithoutConfirm: true })).toBe('focus');
        expect(resolveTaskRemindIntent({ intent: 'complete', found: true, status: 'in_progress', completesWithoutConfirm: false })).toBe('confirm');
        expect(resolveTaskRemindIntent({ intent: 'open', found: true, status: 'in_progress', completesWithoutConfirm: false })).toBe('open');
        expect(resolveTaskRemindIntent({ intent: 'complete', found: true, status: 'completed', completesWithoutConfirm: false })).toBe('focus');
    });
});
