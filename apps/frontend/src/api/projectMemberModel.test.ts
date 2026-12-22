/**
 * @file src/api/projectMemberModel.test.ts
 * @module api
 * @description 项目成员角色缓存合并契约测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import {
    collectProjectMemberRoleUserIds,
    fetchAllProjectMemberPages,
    mergePatchedProjectMemberGroup,
    PROJECT_MEMBERS_PAGE_SIZE,
    type ProjectMemberRoleGroupLike,
} from './projectMemberModel.ts';

const member = {
    roleKey: 'UI',
    roleName: 'UI',
    memberType: 'PARTICIPANT' as const,
    users: [{ userId: 'user-1' }],
};

test('keeps an empty role group when people are cleared with replace', () => {
    assert.deepEqual(mergePatchedProjectMemberGroup(
        [member],
        { ...member, users: [] },
        { roleKey: 'UI', memberType: 'PARTICIPANT', users: [], action: 'replace' },
    ), [{ ...member, users: [], user: undefined }]);
});

test('removes the role group only when the role is deleted', () => {
    assert.deepEqual(mergePatchedProjectMemberGroup(
        [member],
        { ...member, users: [] },
        { roleKey: 'UI', memberType: 'PARTICIPANT', users: [], action: 'delete' },
    ), []);
});

test('replaces legacy PM participant rows when PMO is cleared', () => {
    const legacyPm = {
        roleKey: 'PM',
        roleName: 'PMO',
        memberType: 'PARTICIPANT' as const,
        user: { userId: 'user-1' },
    };
    const clearedPmo: ProjectMemberRoleGroupLike = {
        roleKey: 'PMO',
        memberType: 'PARTICIPANT',
        users: [],
    };
    assert.deepEqual(mergePatchedProjectMemberGroup(
        [legacyPm],
        clearedPmo as typeof legacyPm,
        { roleKey: 'PMO', memberType: 'PARTICIPANT', users: [], action: 'replace' },
    ), [{ roleKey: 'PMO', memberType: 'PARTICIPANT', users: [], user: undefined }]);
    assert.deepEqual(
        collectProjectMemberRoleUserIds(
            [{ roleKey: 'PMO', memberType: 'PARTICIPANT', users: [] }],
            'PARTICIPANT',
            'PMO',
        ),
        [],
    );
    assert.deepEqual(
        collectProjectMemberRoleUserIds(
            [legacyPm, { roleKey: 'PMO', memberType: 'PARTICIPANT', users: [] }],
            'PARTICIPANT',
            'PMO',
        ),
        [],
    );
});

test('fetches all project member pages in batches of 100 and merges role groups', async () => {
    const requestedPages: Array<[number, number]> = [];
    const total = 201;
    const result = await fetchAllProjectMemberPages(async (page, pageSize) => {
        requestedPages.push([page, pageSize]);
        const start = (page - 1) * pageSize;
        const end = Math.min(start + pageSize, total);
        const pdUsers = Array.from({ length: end - start }, (_, index) => ({ userId: `pd-${start + index}` }));
        const members: ProjectMemberRoleGroupLike[] = [
            { roleKey: 'PD', memberType: 'PARTICIPANT', users: pdUsers },
        ];
        if (page === 1) {
            members.push({ roleKey: 'PMO', memberType: 'PARTICIPANT', users: [] });
        }
        return { members, total };
    });

    assert.equal(PROJECT_MEMBERS_PAGE_SIZE, 100);
    assert.deepEqual(requestedPages, [[1, 100], [2, 100], [3, 100]]);
    assert.equal(result.total, 201);
    assert.equal(result.members.length, 2);
    assert.equal(result.members.find((group) => group.roleKey === 'PD')?.users?.length, 201);
    assert.deepEqual(result.members.find((group) => group.roleKey === 'PMO')?.users, []);
});
