import { beforeEach, describe, expect, it } from 'vitest';
import {
    buildCommandPaletteHomeContent,
    buildScopedSearchPath,
    buildCommandTargetPath,
    buildQuickCreatePath,
    commandItemSecondaryContext,
    filterCommandItemsForSpace,
    mergeCommandTargets,
    pageToCommandItem,
    QUICK_CREATE_ITEMS,
    rankCommandItems,
    readCommandRecents,
    resolveSlashScope,
    writeCommandRecent,
    type CommandPaletteItem,
} from './commandPaletteModel';

const task: CommandPaletteItem = {
    key: 'task:task-1::space-1',
    kind: 'target',
    type: 'task',
    title: '联调搜索接口',
    targetId: 'task-1',
    requirementId: 'req-1',
    cardId: 'DEVELOPMENT',
    spaceId: 'space-1',
    score: 500,
};

describe('command palette model', () => {
    beforeEach(() => localStorage.clear());

    it('builds exact task and space-aware page destinations', () => {
        expect(buildCommandTargetPath(task, 'space-2')).toBe('/board/req-1?cardId=DEVELOPMENT&spaceId=space-1');
        expect(buildCommandTargetPath(pageToCommandItem({ key: '/project-space/bugs', title: 'BUG 管理', spaceAware: true }, 'space-1')))
            .toBe('/project-space/bugs?spaceId=space-1');
        expect(buildCommandTargetPath(pageToCommandItem({ key: '/admin/role-management', title: '角色管理', spaceAware: true }, 'space-1')))
            .toBe('/admin/role-management?spaceId=space-1');
        expect(buildCommandTargetPath(pageToCommandItem({ key: '/skills', title: 'SkillHub' }, 'space-1')))
            .toBe('/skills');
    });

    it('opens quick create actions through their list-page overlays', () => {
        expect(buildQuickCreatePath('create_requirement', 'space-1'))
            .toBe('/project-space/requirements-v2?spaceId=space-1&create=1');
        expect(buildQuickCreatePath('create_bug', 'space-1'))
            .toBe('/project-space/bugs?spaceId=space-1&create=1');
        expect(buildQuickCreatePath('create_requirement')).toBeNull();
    });

    it('boosts favorites while limiting results', () => {
        const other = { ...task, key: 'task:task-2::space-2', targetId: 'task-2', title: '联调另一个接口', spaceId: 'space-2' };
        const ranked = rankCommandItems([other, task], '联调', new Set([task.key]), new Set());
        expect(ranked[0]?.key).toBe(task.key);
        expect(ranked).toHaveLength(2);
    });

    it('keeps favorites in a pinned home section instead of mixing them into quick actions', () => {
        const favorite = { ...task, title: '收藏任务' };
        const recent = { ...task, key: 'task:recent::space-1', targetId: 'recent', title: '最近任务' };
        const content = buildCommandPaletteHomeContent([favorite], [QUICK_CREATE_ITEMS[0]!], [recent], []);

        expect(content.pinnedFavorites).toEqual([favorite]);
        expect(content.listItems.map((item) => item.key)).toEqual([
            QUICK_CREATE_ITEMS[0]!.key,
            recent.key,
        ]);
        expect(content.listItems).not.toContain(favorite);
    });

    it('keeps only current-space targets and global pages', () => {
        const otherSpaceTask = { ...task, key: 'task:task-2::space-2', targetId: 'task-2', spaceId: 'space-2' };
        const spaceTarget = { ...task, key: 'space:space-1', type: 'space' as const, targetId: 'space-1' };
        const globalPage = pageToCommandItem({ key: '/skills', title: 'SkillHub' }, 'space-1');
        const currentSpacePage = pageToCommandItem({ key: '/project-space/bugs', title: 'BUG 管理', spaceAware: true }, 'space-1');
        const otherSpacePage = pageToCommandItem({ key: '/project-space/bugs', title: 'BUG 管理', spaceAware: true }, 'space-2');
        const currentRolePage = pageToCommandItem({ key: '/admin/role-management', title: '角色管理', spaceAware: true }, 'space-1');
        const otherRolePage = pageToCommandItem({ key: '/admin/role-management', title: '角色管理', spaceAware: true }, 'space-2');

        expect(filterCommandItemsForSpace(
            [task, otherSpaceTask, spaceTarget, globalPage, currentSpacePage, otherSpacePage, currentRolePage, otherRolePage],
            'space-1',
        ).map((item) => item.key)).toEqual([task.key, globalPage.key, currentSpacePage.key, currentRolePage.key]);
    });

    it('matches a task by its parent requirement name', () => {
        const ranked = rankCommandItems(
            [{ ...task, title: '接口联调', requirementName: '支付改造' }],
            '支付改造',
            new Set(),
            new Set(),
        );
        expect(ranked.map((item) => item.key)).toEqual([task.key]);
    });

    it('omits space names from result metadata while keeping business context', () => {
        expect(commandItemSecondaryContext({
            ...task,
            spaceName: '默认空间',
            requirementName: '支付改造',
            projectName: '支付平台',
        })).toBe('支付改造');
        expect(commandItemSecondaryContext({
            ...task,
            spaceName: '默认空间',
            requirementName: undefined,
            projectName: undefined,
            subtitle: undefined,
        })).toBeUndefined();
    });

    it('keeps recent targets when remote search is unavailable and prefers enriched remote data', () => {
        const recent = { ...task, title: '本机最近任务' };
        expect(mergeCommandTargets([], [recent], [])).toEqual([recent]);

        const remote = { ...task, title: '服务端最新任务' };
        expect(mergeCommandTargets([], [recent], [remote])).toEqual([remote]);
    });

    it('stores at most twenty unique recent targets per user', () => {
        for (let index = 0; index < 25; index += 1) {
            writeCommandRecent('user-1', { ...task, key: `task:${index}`, targetId: String(index) });
        }
        writeCommandRecent('user-1', { ...task, key: 'task:20', targetId: '20', title: '再次访问' });
        const recents = readCommandRecents('user-1');
        expect(recents).toHaveLength(20);
        expect(recents[0]?.title).toBe('再次访问');
        expect(recents.filter((item) => item.key === 'task:20')).toHaveLength(1);
    });

    it('recognizes a slash scope only at the start and supports Chinese and English aliases', () => {
        expect(resolveSlashScope('/bug 登录')).toEqual({ scope: 'bug', keyword: '登录', command: '/bug' });
        expect(resolveSlashScope('  /需求 支付')).toEqual({ scope: 'requirement', keyword: '支付', command: '/需求' });
        expect(resolveSlashScope('支付 /bug')).toBeNull();
        expect(resolveSlashScope('/unknown 支付')).toBeNull();
        expect(resolveSlashScope('/视图 发布')).toMatchObject({ scope: 'query_view', keyword: '发布' });
        expect(resolveSlashScope('/资源日历 排期')).toMatchObject({ scope: 'resource_calendar_view', keyword: '排期' });
    });

    it('builds list-page handoff paths with scoped filters', () => {
        expect(buildScopedSearchPath({
            scope: 'bug',
            keyword: '登录',
            statuses: ['handling', 'reopened'],
            priorities: ['blocker'],
            personId: 'user-1',
        }, 'space-1')).toBe('/project-space/bugs?spaceId=space-1&q=%E7%99%BB%E5%BD%95&status=handling%2Creopened&severity=blocker&assigneeId=user-1&source=cmdk');
        expect(buildScopedSearchPath({
            scope: 'task', keyword: '', statuses: ['in_progress'], priorities: ['P0'], personId: 'me',
        }, 'space-1')).toBe('/?spaceId=space-1&workItemType=task&status=in_progress&priority=P0&assigneeId=me&source=cmdk');
        expect(buildScopedSearchPath({
            scope: 'query_view', keyword: '发布', statuses: [], priorities: [],
        }, 'space-1')).toBe('/project-space/view-management?spaceId=space-1&keyword=%E5%8F%91%E5%B8%83&source=cmdk');
        expect(buildScopedSearchPath({
            scope: 'resource_calendar_view', keyword: '排期', statuses: [], priorities: [],
        }, 'space-1')).toBe('/project-space/resource-calendar?spaceId=space-1&keyword=%E6%8E%92%E6%9C%9F&source=cmdk');
    });

});
