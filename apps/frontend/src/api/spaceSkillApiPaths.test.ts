import assert from 'node:assert/strict';
import test from 'node:test';
import { shouldRetrySkillDetailQuery, skillDetailPath } from './spaceSkillApiPaths';

test('uses global skill detail path when skill has no space', () => {
    assert.equal(
        skillDetailPath('00000000-0000-0000-0000-000000000902'),
        '/api/skill-management/skills/00000000-0000-0000-0000-000000000902',
    );
});

test('uses space skill detail path when list item has a spaceId', () => {
    assert.equal(
        skillDetailPath('00000000-0000-0000-0000-000000000902', '00000000-0000-0000-0000-000000000202'),
        '/api/spaces/00000000-0000-0000-0000-000000000202/skill-management/skills/00000000-0000-0000-0000-000000000902',
    );
});

test('does not retry skill detail failures', () => {
    assert.equal(shouldRetrySkillDetailQuery(), false);
});
