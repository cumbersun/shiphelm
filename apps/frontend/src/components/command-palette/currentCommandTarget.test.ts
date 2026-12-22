import { describe, expect, it } from 'vitest';
import { resolveCurrentCommandTarget } from './currentCommandTarget';

describe('resolveCurrentCommandTarget', () => {
    it('prefers the top drawer object and recognizes detail routes', () => {
        expect(resolveCurrentCommandTarget('/project-space/requirements-v2', '?spaceId=space-1&requirementId=req-1'))
            .toEqual({ type: 'requirement', targetId: 'req-1' });
        expect(resolveCurrentCommandTarget('/project-space/bugs/bug-1', '?spaceId=space-1'))
            .toEqual({ type: 'bug', targetId: 'bug-1' });
        expect(resolveCurrentCommandTarget('/project-space/projects', '?spaceId=space-1&projectId=project-1'))
            .toEqual({ type: 'project', targetId: 'project-1' });
    });

    it('recognizes work items, query views and resource calendars', () => {
        expect(resolveCurrentCommandTarget('/project-space/requirements/req-1/work-items/task-1', '?spaceId=space-1'))
            .toEqual({ type: 'task', targetId: 'task-1' });
        expect(resolveCurrentCommandTarget('/project-space/view-management/view-1', '?spaceId=space-1'))
            .toEqual({ type: 'query_view', targetId: 'view-1' });
        expect(resolveCurrentCommandTarget('/project-space/resource-calendar/calendar-1', '?spaceId=space-1'))
            .toEqual({ type: 'resource_calendar_view', targetId: 'calendar-1' });
    });
});
