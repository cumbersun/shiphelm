import { describe, expect, it } from 'vitest';
import { buildSidebarNavigationTarget, buildSpaceSwitchTarget } from './sidebarNavigationTarget';

describe('buildSidebarNavigationTarget', () => {
    it('preserves the selected workspace when opening topic statistics', () => {
        expect(buildSidebarNavigationTarget('/creative/topics-statistics', 'space 1')).toBe(
            '/creative/topics-statistics?spaceId=space%201',
        );
    });

    it('keeps space-aware project routes and leaves unrelated routes unchanged', () => {
        expect(buildSidebarNavigationTarget('/project-space/requirements-v2', 'space-1')).toBe(
            '/project-space/requirements-v2?spaceId=space-1',
        );
        expect(buildSidebarNavigationTarget('/skills', 'space-1')).toBe('/skills');
    });
});

describe('buildSpaceSwitchTarget', () => {
    it('returns to the matching list page when switching space on an entity detail page', () => {
        expect(buildSpaceSwitchTarget(
            '/project-space/requirements/req-1',
            '/project-space/requirements-v2',
            'space-2',
        )).toBe('/project-space/requirements-v2?spaceId=space-2');
        expect(buildSpaceSwitchTarget('/project-space/bugs/bug-1/detail', '/project-space/bugs', 'space-2')).toBe(
            '/project-space/bugs?spaceId=space-2',
        );
    });

    it('keeps the current list page and only swaps spaceId', () => {
        expect(buildSpaceSwitchTarget('/project-space/tasks', '/project-space/tasks', 'space-2')).toBe(
            '/project-space/tasks?spaceId=space-2',
        );
        expect(buildSpaceSwitchTarget('/admin/role-management', '/admin/role-management', 'space 2')).toBe(
            '/admin/role-management?spaceId=space%202',
        );
        expect(buildSpaceSwitchTarget('/creative/topics', '/creative/topics', 'space-2')).toBe(
            '/creative/topics?spaceId=space-2',
        );
    });

    it('does not navigate on pages unrelated to spaces', () => {
        expect(buildSpaceSwitchTarget('/skills', '/skills', 'space-2')).toBeNull();
    });
});
