import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const projectDetailSource = readFileSync(
    new URL('../project-space/project-manage/detail/ProjectDetailDrawer.tsx', import.meta.url),
    'utf8',
);
const bugDetailSource = readFileSync(
    new URL('../project-space/bugs/ProjectSpaceBugDetailPage.tsx', import.meta.url),
    'utf8',
);

test('project detail forwards current platform roles into Agent context', () => {
    assert.match(
        projectDetailSource,
        /const currentUserRoles = useCurrentUserStore\(\s*\(state\) => state\.user\?\.roles,\s*\);/,
    );
    assert.match(
        projectDetailSource,
        /currentUserRoles,\s*\}\),/,
    );
});

test('bug detail forwards current platform roles into Agent context', () => {
    assert.match(
        bugDetailSource,
        /const currentUserRoles = useCurrentUserStore\(\s*\(state\) => state\.user\?\.roles,\s*\);/,
    );
    assert.match(
        bugDetailSource,
        /\.\.\.buildAgentRoleSnapshot\(currentUserRoles\),/,
    );
});
